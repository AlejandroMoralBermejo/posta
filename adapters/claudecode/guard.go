package claudecode

import (
	"encoding/json"
	"io"
	"regexp"
	"sort"
	"strings"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/guard"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/untrusted"
)

// Herramientas de Claude Code que no modifican nada ni envían nada fuera.
// Lista EXPLÍCITA: lo que no está aquí pide aprobación en una sesión
// contaminada. Bash nunca es de solo lectura: no se puede saber qué hará un
// comando sin ejecutarlo (`rg --pre`, `find -exec`, `git diff --ext-diff`…).
var readOnlyTools = map[string]bool{
	"Read": true, "Glob": true, "Grep": true, "LS": true, "NotebookRead": true,
	"TodoWrite": true, "ToolSearch": true, "AskUserQuestion": true,
	"BashOutput": true, "TaskOutput": true, "TaskList": true, "TaskGet": true,
	"ExitPlanMode": true, "EnterPlanMode": true,
}

// Herramientas de Posta (MCP) de solo lectura.
var readOnlyPosta = map[string]bool{
	"mem_search": true, "mem_get_observation": true, "mem_context": true, "mem_current_project": true,
	"inbox_list": true, "inbox_read": true, "inbox_wait": true,
}

// Herramientas que pueden hacer llegar un mensaje a la conversación como si
// fuera del usuario, con el texto exacto que elija el agente (tareas
// programadas, mensajes entre sesiones, invocar comandos). Con ellas podría
// escribirse un «/confiar» a sí mismo. (Los informes de subagentes también
// llegan como mensaje, pero con su propio marco: nunca son «/confiar X»
// exacto, que es lo único que acepta el hook.)
var promptInjectors = map[string]bool{
	"CronCreate": true, "ScheduleWakeup": true, "SendMessage": true, "RemoteTrigger": true,
	"Skill": true, "SlashCommand": true,
}

// Herramientas que ejecutan comandos.
var shells = map[string]bool{"Bash": true, "PowerShell": true}

// TrustCommandName es el comando con el que el humano concede confianza.
const TrustCommandName = "confiar"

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

// forgedHook reconoce la invocación de los hooks que alteran la confianza o
// la contaminación. Los demás (session-start, pre/post-tool-use) son
// inofensivos a mano, y mencionar «hook claudecode» en código o
// documentación no es invocarlo.
var forgedHook = regexp.MustCompile(`hook\s+claudecode\s+["']?(user-prompt|session-end)\b`)

func normPath(s string) string { return strings.ToLower(strings.ReplaceAll(s, `\`, "/")) }

// Classify traduce una llamada a herramienta de Claude Code en una acción
// para el guardián. protected son rutas (directorios o archivos) que una
// sesión contaminada no puede tocar: la configuración de Claude Code, el
// comando /confiar y los datos de Posta.
func Classify(in GuardInput, protected []string) guard.Action {
	a := guard.Action{Tool: in.ToolName}
	input := normPath(inputText(in.ToolInput))
	switch {
	case shells[in.ToolName] && forgedHook.MatchString(input):
		// Ejecutar a mano el hook que concede confianza (user-prompt) o el
		// que borra la contaminación (session-end) sería falsificarlos.
		a.TrustCommand = true
	case promptInjectors[in.ToolName] && strings.Contains(input, TrustCommandName):
		a.TrustCommand = true
	}
	// En las herramientas de archivos lo que cuenta es la ruta de destino,
	// no el contenido: escribir código o documentación que MENCIONA una ruta
	// protegida no es tocarla. En el resto (comandos, etc.) cuenta todo.
	targets := input
	if fileTools[in.ToolName] {
		targets = normPath(pathFields(in.ToolInput))
	}
	for _, p := range protected {
		if p = normPath(strings.TrimSpace(p)); p != "" && strings.Contains(targets, p) {
			a.ProtectedTarget, a.ProtectedSummary = true, p
			break
		}
	}
	if t := postaTool(in.ToolName); t != "" {
		a.ReadOnly = readOnlyPosta[t]
	} else {
		a.ReadOnly = readOnlyTools[in.ToolName]
	}
	return a
}

// fileTools son las herramientas cuyo objetivo es una ruta.
var fileTools = map[string]bool{
	"Read": true, "Write": true, "Edit": true, "MultiEdit": true,
	"NotebookEdit": true, "NotebookRead": true, "Glob": true, "Grep": true, "LS": true,
}

// pathFields junta los campos de ruta de la entrada de una herramienta de
// archivos.
func pathFields(raw json.RawMessage) string {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return string(raw) // ilegible: se mira todo (seguro)
	}
	var b strings.Builder
	for _, k := range []string{"file_path", "notebook_path", "path"} {
		if s, ok := m[k].(string); ok {
			b.WriteString(s)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// inputText junta los textos de la entrada de una herramienta (ya
// decodificados: sin los escapes de JSON).
func inputText(raw json.RawMessage) string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	var b strings.Builder
	walkStrings(v, func(s string) { b.WriteString(s); b.WriteByte('\n') })
	return b.String()
}

// openingTag reconoce la etiqueta de apertura del envoltorio de contenido
// externo. Dentro del contenido la etiqueta está neutralizada, así que lo
// que encaja aquí lo puso Posta (o, como mucho, contamina de más: seguro).
var (
	openingTag = regexp.MustCompile(`<` + regexp.QuoteMeta(untrusted.Tag) + `\s[^>]*>`)
	tagAttr    = regexp.MustCompile(`([a-z]+)="([^"]*)"`)
)

// Source es el origen de un bloque de contenido externo.
type Source struct {
	Device string // dispositivo (atributo origen)
	User   string // cuenta propietaria (atributo usuario)
}

// TaintSources devuelve los orígenes (dispositivo y cuenta) del contenido
// externo que aparece en la respuesta de una herramienta.
func TaintSources(response json.RawMessage) []Source {
	var v any
	if json.Unmarshal(response, &v) != nil {
		v = string(response)
	}
	set := map[Source]bool{}
	walkStrings(v, func(s string) {
		for _, tag := range openingTag.FindAllString(s, -1) {
			var src Source
			for _, a := range tagAttr.FindAllStringSubmatch(tag, -1) {
				switch a[1] {
				case "origen":
					src.Device = strings.ToLower(strings.TrimSpace(a[2]))
				case "usuario":
					src.User = strings.ToLower(strings.TrimSpace(a[2]))
				}
			}
			if src.Device != "" {
				set[src] = true
			}
		}
	})
	out := make([]Source, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Device+out[i].User < out[j].Device+out[j].User })
	return out
}

// Taints devuelve los dispositivos de origen del contenido externo que
// aparece en la respuesta de una herramienta.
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

func walkStrings(v any, f func(string)) {
	switch x := v.(type) {
	case string:
		f(x)
	case []any:
		for _, e := range x {
			walkStrings(e, f)
		}
	case map[string]any:
		for _, e := range x {
			walkStrings(e, f)
		}
	}
}

var trustPrompt = regexp.MustCompile(`^/` + TrustCommandName + `(?:\s+(\S+))?\s*$`)

// TrustPrompt reconoce «/confiar DISPOSITIVO» escrito por el humano. ok es
// true si el mensaje es el comando (device puede venir vacío).
func TrustPrompt(prompt string) (device string, ok bool) {
	m := trustPrompt.FindStringSubmatch(strings.TrimSpace(prompt))
	if m == nil {
		return "", false
	}
	return strings.ToLower(m[1]), true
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
