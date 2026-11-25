package claudecode

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/memory"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage"
)

// AgentName identifica a Claude Code en las sesiones.
const AgentName = "claude-code"

// HookInput es lo que Claude Code envía por stdin a un hook.
type HookInput struct {
	SessionID      string `json:"session_id"`
	TranscriptPath string `json:"transcript_path"`
	Cwd            string `json:"cwd"`
	Event          string `json:"hook_event_name"`
	Source         string `json:"source"` // SessionStart: startup, resume, clear, compact
	Reason         string `json:"reason"` // SessionEnd
}

// ParseHookInput lee y valida la entrada de un hook.
func ParseHookInput(r io.Reader) (HookInput, error) {
	var in HookInput
	if err := json.NewDecoder(r).Decode(&in); err != nil {
		return in, errs.Wrap(errs.Invalid, err, "entrada del hook")
	}
	if in.SessionID == "" {
		return in, errs.New(errs.Invalid, "el hook no trae session_id")
	}
	return in, nil
}

// SessionStart abre (o reutiliza, en resume/compact) la sesión y escribe en
// out el contexto del proyecto, que Claude Code añade a la conversación.
//
// device describe este equipo y los otros (lo compone la CLI; "" si no se sabe).
func SessionStart(ctx context.Context, svc *memory.Service, in HookInput, project, device string, out io.Writer) error {
	if _, err := svc.StartSession(ctx, storage.Session{ID: in.SessionID, Project: project, Agent: AgentName}); err != nil {
		if code, _ := errs.CodeOf(err); code != errs.StorageConflict { // ya existía: resume / compact
			return err
		}
	}
	c, err := svc.RecentContext(ctx, project, 10)
	if err != nil {
		return err
	}
	fmt.Fprint(out, FormatContext(project, in.SessionID, device, c))
	return nil
}

// SessionEnd cierra la sesión. Que no exista o ya esté cerrada no es un error.
func SessionEnd(ctx context.Context, svc *memory.Service, in HookInput) error {
	if _, err := svc.EndSession(ctx, in.SessionID, ""); err != nil {
		if code, _ := errs.CodeOf(err); code != errs.StorageConflict && code != errs.StorageNotFound {
			return err
		}
	}
	return nil
}

// FormatContext es el texto que recibe el agente al empezar la sesión.
func FormatContext(project, sessionID, device string, c memory.Context) string {
	// Lo recibido de otros dispositivos no entra en el contexto inicial: solo
	// se ve, envuelto, al pedirlo (buzón o búsqueda).
	c.Summaries, c.Recent = ownOnly(c.Summaries), ownOnly(c.Recent)
	var b strings.Builder
	fmt.Fprintf(&b, "## Posta — memoria de «%s»\n\n", project)
	fmt.Fprintf(&b, "Tu id de agente (sesión): %s\n", sessionID)
	if device != "" {
		b.WriteString(device + "\n")
	}
	b.WriteString("Memoria: mem_search, mem_get_observation, mem_save, mem_session_summary.\n")
	b.WriteString("Otros agentes: sessions_list(device) para ver sus sesiones · msg_send(device, text, to=nombre o id de su sesión, me=tu id) · inbox_reply(id, text, me=tu id) · inbox_wait(me=tu id) para escuchar solo lo tuyo.\n")
	b.WriteString("¿No encuentras la otra sesión? beacon_emit(me=tu id) da un código que el usuario lleva al otro agente; él hace beacon_find(code, me=su id) y os conecta.\n")
	b.WriteString("Incluye SIEMPRE me=tu id al escribir: así el otro agente puede responderte por id.\n")
	if len(c.Summaries) > 0 {
		b.WriteString("\n### Última sesión\n\n")
		b.WriteString(strings.TrimSpace(c.Summaries[0].Content))
		b.WriteString("\n")
	}
	if len(c.Recent) > 0 {
		b.WriteString("\n### Memorias recientes\n\n")
		for _, o := range c.Recent {
			fmt.Fprintf(&b, "- #%d [%s] %s\n", o.ID, o.Type, o.Title)
		}
	}
	if len(c.Summaries) == 0 && len(c.Recent) == 0 {
		b.WriteString("\n(Aún no hay memorias de este proyecto.)\n")
	}
	return b.String()
}

func ownOnly(os []storage.Observation) []storage.Observation {
	out := os[:0:0]
	for _, o := range os {
		if o.Origin == "" || o.Origin == storage.OriginLocal {
			out = append(out, o)
		}
	}
	return out
}
