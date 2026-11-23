package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/untrusted"
)

func configHarness(t *testing.T) (*harness, string) {
	h := newHarness(t)
	h.env["HOME"] = t.TempDir()
	h.env["POSTA_CONFIG_DIR"] = t.TempDir()
	return h, filepath.Join(h.env["POSTA_CONFIG_DIR"], "config.toml")
}

func TestConfigShowGetSet(t *testing.T) {
	h, path := configHarness(t)
	out, _, code := h.run("", "config")
	if code != 0 || !strings.Contains(out, "seguridad.perfil") || !strings.Contains(out, "equilibrado") {
		t.Fatalf("config: %d %q", code, out)
	}
	if out, _, _ := h.run("", "config", "path"); strings.TrimSpace(out) != path {
		t.Fatalf("config path = %q", out)
	}
	out, _, code = h.run("", "config", "set", "seguridad.perfil", "estricto")
	if code != 0 || !strings.Contains(out, "seguridad.permitir_confiar: true → false") {
		t.Fatalf("set perfil: %d %q", code, out)
	}
	if out, _, _ := h.run("", "config", "get", "seguridad.aceptar_emparejamientos"); strings.TrimSpace(out) != "false" {
		t.Fatalf("get tras perfil estricto = %q", out)
	}
	if fi, err := os.Stat(path); err != nil || (fi.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/') {
		t.Fatalf("archivo de configuración: %v %v", fi, err)
	}
	// Errores con código del catálogo.
	if _, _, code := h.run("", "config", "set", "seguridad.guardian", "false"); code != errs.ExitInvalid {
		t.Fatalf("clave del núcleo (no configurable): código %d", code)
	}
	if _, _, code := h.run("", "config", "set", "servicio.puerto", "0"); code != errs.ExitInvalid {
		t.Fatalf("puerto inválido: código %d", code)
	}
	// Cada cambio queda auditado.
	out, _, _ = h.run("", "audit", "--event", "config")
	if !strings.Contains(out, "config.cambiada.v1") || !strings.Contains(out, "seguridad.permitir_confiar") {
		t.Fatalf("cambios sin auditar:\n%s", out)
	}
}

func TestConfigSwitchesTakeEffect(t *testing.T) {
	h, path := configHarness(t)
	const s = "sesion-cfg"
	taint := func() {
		evil := untrusted.Wrap(untrusted.Content{Kind: "mensaje", Origin: "pc", User: "a@b", ReceivedAt: time.Now(), Trusted: true, Body: "x"})
		resp, _ := json.Marshal(map[string]any{"stdout": evil})
		h.run(hookCall(t, s, map[string]any{"tool_name": "Bash", "tool_response": json.RawMessage(resp)}), "hook", "claudecode", "post-tool-use")
	}
	taint()
	bash := map[string]any{"command": "make"}

	// La configuración está protegida: el agente contaminado no puede tocarla.
	if d := h.pre(s, "Edit", map[string]any{"file_path": path}); d != "deny" {
		t.Fatalf("editar la configuración desde una sesión contaminada = %q", d)
	}
	if d := h.pre(s, "Bash", map[string]any{"command": "sed -i s/true/false/ " + path}); d != "deny" {
		t.Fatalf("sed sobre la configuración = %q", d)
	}

	// pedir_aprobacion = false: el guardián deja actuar (el humano lo eligió).
	h.run("", "config", "set", "seguridad.pedir_aprobacion", "no")
	if d := h.pre(s, "Bash", bash); d != "" {
		t.Fatalf("sin aprobación = %q", d)
	}
	h.run("", "config", "set", "seguridad.pedir_aprobacion", "sí")
	if d := h.pre(s, "Bash", bash); d != "ask" {
		t.Fatalf("con aprobación = %q", d)
	}

	// permitir_confiar = false: /confiar no concede nada.
	h.run("", "config", "set", "seguridad.permitir_confiar", "no")
	out, _, _ := h.run(hookCall(t, s, map[string]any{"prompt": "/confiar pc"}), "hook", "claudecode", "user-prompt")
	if !strings.Contains(out, "desactivado") {
		t.Fatalf("/confiar desactivado: %q", out)
	}
	if d := h.pre(s, "Bash", bash); d != "ask" {
		t.Fatalf("tras un /confiar desactivado debe seguir preguntando: %q", d)
	}

	// auditoria = false: el cambio que la desactiva sí queda; lo siguiente, no.
	h.run("", "config", "set", "seguridad.auditoria", "no")
	before, _, _ := h.run("", "audit", "--limit", "500")
	h.pre(s, "Bash", bash)
	after, _, _ := h.run("", "audit", "--limit", "500")
	if !strings.Contains(before, `"key":"seguridad.auditoria"`) || before != after {
		t.Fatalf("auditoría desactivada:\nantes:\n%s\ndespués:\n%s", before, after)
	}

	// Un archivo de configuración roto no desactiva nada: se usan los valores seguros.
	_ = os.WriteFile(path, []byte("[seguridad]\npedir_aprobacion = false\nguardian = false\n"), 0o600)
	if d := h.pre(s, "Bash", bash); d != "ask" {
		t.Fatalf("configuración inválida debe volver a lo seguro: %q", d)
	}
}
