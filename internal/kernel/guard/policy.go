package guard

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Policy describe las herramientas de un agente concreto para el guardián.
// La declara cada adaptador (los nombres de herramientas son del agente);
// la clasificación es común, así que todos los agentes tienen el mismo
// guardián, probado una vez.
type Policy struct {
	// ReadOnly son herramientas que no modifican nada ni envían nada fuera.
	// Lista EXPLÍCITA: lo que no está aquí no es de solo lectura.
	ReadOnly map[string]bool
	// Shells ejecutan comandos: nunca son de solo lectura y en ellas se
	// buscan invocaciones falsificadas de los hooks.
	Shells map[string]bool
	// FileTools tienen como objetivo una ruta: las rutas protegidas se
	// comparan con sus campos de ruta, no con el contenido.
	FileTools map[string]bool
	// PathFields son los nombres de los campos de ruta de FileTools.
	PathFields []string
	// PromptInjectors pueden hacer llegar al agente un mensaje con el texto
	// que él elija (tareas programadas, mensajes entre sesiones…).
	PromptInjectors map[string]bool
	// OwnTool devuelve el nombre de una herramienta de Posta (MCP) o "".
	OwnTool func(tool string) string
	// OwnReadOnly son las herramientas de Posta de solo lectura.
	OwnReadOnly map[string]bool
	// TrustWord es el comando con el que el humano concede confianza.
	TrustWord string
	// TrustPatterns son comandos que conceden confianza o bajan la seguridad:
	// en una shell, el agente NUNCA puede ejecutarlos.
	TrustPatterns []*regexp.Regexp
}

func matchAny(res []*regexp.Regexp, s string) bool {
	for _, re := range res {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}

// forgedHook reconoce la invocación de los hooks que conceden confianza o
// borran la contaminación, de CUALQUIER agente (desde un agente también se
// podría falsificar el hook de otro). Mencionarlos no es invocarlos. Los
// demás comandos que conceden confianza los aporta la composición
// (Policy.TrustPatterns): el núcleo no conoce los comandos de la CLI.
var forgedHook = regexp.MustCompile(`hook\s+[a-z0-9_-]+\s+["']?(user-prompt|session-end|trust)\b`)

func normPath(s string) string { return strings.ToLower(strings.ReplaceAll(s, `\`, "/")) }

// Classify traduce una llamada a herramienta en una acción para el guardián.
// protected son rutas que una sesión contaminada no puede tocar.
func (p Policy) Classify(tool string, input json.RawMessage, protected []string) Action {
	a := Action{Tool: tool}
	text := normPath(InputText(input))
	switch {
	case p.Shells[tool] && (forgedHook.MatchString(text) || matchAny(p.TrustPatterns, text)):
		a.TrustCommand = true
	case p.PromptInjectors[tool] && p.TrustWord != "" && strings.Contains(text, p.TrustWord):
		a.TrustCommand = true
	}
	targets := text
	if p.FileTools[tool] {
		targets = normPath(fields(input, p.PathFields))
	}
	for _, pr := range protected {
		if pr = normPath(strings.TrimSpace(pr)); pr != "" && strings.Contains(targets, pr) {
			a.ProtectedTarget, a.ProtectedSummary = true, pr
			break
		}
	}
	if p.OwnTool != nil {
		if own := p.OwnTool(tool); own != "" {
			a.ReadOnly = p.OwnReadOnly[own]
			return a
		}
	}
	a.ReadOnly = p.ReadOnly[tool]
	return a
}

// fields junta los campos indicados de la entrada (ilegible: todo, seguro).
func fields(raw json.RawMessage, names []string) string {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return string(raw)
	}
	var b strings.Builder
	for _, k := range names {
		if s, ok := m[k].(string); ok {
			b.WriteString(s)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// InputText junta los textos de una entrada JSON (ya decodificados: sin los
// escapes de JSON).
func InputText(raw json.RawMessage) string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	var b strings.Builder
	WalkStrings(v, func(s string) { b.WriteString(s); b.WriteByte('\n') })
	return b.String()
}

// WalkStrings recorre todos los textos de un valor JSON decodificado.
func WalkStrings(v any, f func(string)) {
	switch x := v.(type) {
	case string:
		f(x)
	case []any:
		for _, e := range x {
			WalkStrings(e, f)
		}
	case map[string]any:
		for _, e := range x {
			WalkStrings(e, f)
		}
	}
}

// TrustPrompt reconoce «/WORD DISPOSITIVO» escrito por el humano. ok es true
// si el mensaje es exactamente el comando (device puede venir vacío).
func TrustPrompt(word, prompt string) (device string, ok bool) {
	re := regexp.MustCompile(`^/` + regexp.QuoteMeta(word) + `(?:\s+(\S+))?\s*$`)
	m := re.FindStringSubmatch(strings.TrimSpace(prompt))
	if m == nil {
		return "", false
	}
	return strings.ToLower(m[1]), true
}
