package claudecode

import (
	"encoding/json"
	"io"
	"sort"
	"strings"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/guard"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/untrusted"
)

// TrustCommandName es el comando con el que el humano concede confianza.
const TrustCommandName = "confiar"

// Policy son las herramientas de Claude Code para el guardián (la
// clasificación es común a todos los agentes: guard.Policy).
var Policy = guard.Policy{
	// Lista EXPLÍCITA de solo lectura: lo que no está aquí pide aprobación en
	// una sesión contaminada. Bash nunca lo es: no se puede saber qué hará un
	// comando sin ejecutarlo (`rg --pre`, `find -exec`, `git diff --ext-diff`…).
	ReadOnly: map[string]bool{
		"Read": true, "Glob": true, "Grep": true, "LS": true, "NotebookRead": true,
		"TodoWrite": true, "ToolSearch": true, "AskUserQuestion": true,
		"BashOutput": true, "TaskOutput": true, "TaskList": true, "TaskGet": true,
		"ExitPlanMode": true, "EnterPlanMode": true,
	},
	Shells: map[string]bool{"Bash": true, "PowerShell": true},
	FileTools: map[string]bool{
		"Read": true, "Write": true, "Edit": true, "MultiEdit": true,
		"NotebookEdit": true, "NotebookRead": true, "Glob": true, "Grep": true, "LS": true,
	},
	PathFields: []string{"file_path", "notebook_path", "path"},
	// Pueden hacer llegar a la conversación un mensaje con el texto exacto que
	// elija el agente: con ellas podría escribirse un «/confiar». (Los informes
	// de subagentes llegan con su propio marco: nunca son «/confiar X» exacto.)
	PromptInjectors: map[string]bool{
		"CronCreate": true, "ScheduleWakeup": true, "SendMessage": true, "RemoteTrigger": true,
		"Skill": true, "SlashCommand": true,
	},
	OwnTool: postaTool,
	OwnReadOnly: map[string]bool{
		"mem_search": true, "mem_get_observation": true, "mem_context": true, "mem_current_project": true,
		"inbox_list": true, "inbox_read": true, "inbox_wait": true, "sessions_list": true, "beacon_emit": true,
	},
	TrustWord: TrustCommandName,
}

// GuardInput es la parte de la entrada de un hook que usa el guardián.
type GuardInput struct {
	ToolName     string          `json:"tool_name"`
	ToolInput    json.RawMessage `json:"tool_input"`
	ToolResponse json.RawMessage `json:"tool_response"`
	Prompt       string          `json:"prompt"`
}

// postaTool devuelve el nombre de una herramienta MCP de Posta
// (mcp__posta__x o mcp__plugin_…_posta__x) o "".
func postaTool(name string) string {
	parts := strings.SplitN(name, "__", 3)
	if len(parts) != 3 || parts[0] != "mcp" {
		return ""
	}
	if parts[1] == ServerName || strings.HasSuffix(parts[1], "_"+ServerName) {
		return parts[2]
	}
	return ""
}

// Classify traduce una llamada a herramienta de Claude Code en una acción
// para el guardián.
func Classify(in GuardInput, protected []string) guard.Action {
	return Policy.Classify(in.ToolName, in.ToolInput, protected)
}

// Source es el origen de un bloque de contenido externo.
type Source = untrusted.Source

// TaintSources devuelve los orígenes (dispositivo y cuenta) del contenido
// externo que aparece en la respuesta de una herramienta.
func TaintSources(response json.RawMessage) []Source { return untrusted.Sources(response) }

// Taints devuelve los dispositivos de origen del contenido externo.
func Taints(response json.RawMessage) []string {
	set := map[string]bool{}
	for _, s := range TaintSources(response) {
		set[s.Device] = true
	}
	out := make([]string, 0, len(set))
	for d := range set {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

// TrustPrompt reconoce «/confiar DISPOSITIVO» escrito por el humano. ok es
// true si el mensaje es el comando (device puede venir vacío).
func TrustPrompt(prompt string) (device string, ok bool) {
	return guard.TrustPrompt(TrustCommandName, prompt)
}

// WritePreToolUse escribe la decisión para Claude Code. Allow no escribe
// NADA: así se aplican los permisos normales del usuario (responder «allow»
// los saltaría).
func WritePreToolUse(w io.Writer, v guard.Verdict) error {
	if v.Decision == guard.Allow {
		return nil
	}
	return json.NewEncoder(w).Encode(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName":            "PreToolUse",
		"permissionDecision":       string(v.Decision),
		"permissionDecisionReason": v.Reason,
	}})
}

// WritePromptContext añade contexto a la conversación desde UserPromptSubmit.
func WritePromptContext(w io.Writer, text string) error {
	return WriteContext(w, "UserPromptSubmit", text)
}

// WriteContext añade contexto a la conversación desde un hook (event es el
// nombre del evento de Claude Code: PostToolUse, UserPromptSubmit…).
func WriteContext(w io.Writer, event, text string) error {
	return json.NewEncoder(w).Encode(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName":     event,
		"additionalContext": text,
	}})
}

// TrustCommandFile es el comando /confiar de Claude Code. Existe para que
// Claude Code lo acepte (un comando desconocido no llega a los hooks); el
// trabajo lo hace el hook UserPromptSubmit, que ve el texto tal como lo
// escribió el humano. El modelo no puede invocarlo.
const TrustCommandFile = `---
description: Posta — confiar en un dispositivo durante esta sesión
argument-hint: DISPOSITIVO
disable-model-invocation: true
---
El usuario ha escrito «/confiar $ARGUMENTS». Posta ya lo ha registrado mediante su hook; no ejecutes nada.
Responde en una línea con lo que indique el contexto de Posta para este mensaje.
`
