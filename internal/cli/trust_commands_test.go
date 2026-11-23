package cli_test

import "testing"

// Lo que concede confianza o baja la seguridad solo lo hace el humano: un
// agente no puede ejecutarlo ni con la sesión limpia.
func TestAgentsCannotGrantTrustOrLowerSecurityFromTheShell(t *testing.T) {
	h := newHarness(t)
	h.env["HOME"] = t.TempDir()
	for _, cmd := range []string{
		"posta peers gold pc",
		"posta peers accept vps",
		"posta config set seguridad.pedir_aprobacion no",
		"~/.local/bin/posta config set seguridad.perfil relajado",
		"posta config set servicio.arranque_automatico no",
	} {
		if d := h.pre("limpia", "Bash", map[string]any{"command": cmd}); d != "deny" {
			t.Errorf("%q = %q, se esperaba deny", cmd, d)
		}
		if d := h.oc2("limpia", cmd); d != "deny" {
			t.Errorf("OpenCode %q = %q, se esperaba deny", cmd, d)
		}
	}
	for _, cmd := range []string{"posta peers", "posta config", "posta config get seguridad.perfil", "posta peers pair pc", "posta peers ungold pc",
		"posta config set identidad.alias sobremesa", "posta config set buzon.proyecto_por_defecto posta"} {
		if d := h.pre("limpia", "Bash", map[string]any{"command": cmd}); d != "" {
			t.Errorf("%q no concede nada: %q", cmd, d)
		}
	}
}

func (h *harness) oc2(session, cmd string) string {
	h.t.Helper()
	r, _ := h.oc("pre-tool-use", map[string]any{"session_id": session, "tool_name": "bash", "tool_input": map[string]any{"command": cmd}})
	return r.Decision
}
