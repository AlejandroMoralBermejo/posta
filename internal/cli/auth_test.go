package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/auth"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport/transportfake"
)

// Las acciones que conceden confianza o bajan la seguridad piden la
// contraseña de Posta; sin ella (o sin terminal) no se hacen.
func TestProtectedActionsNeedThePassword(t *testing.T) {
	n := transportfake.NewNetwork()
	linux := startDeviceEnv(t, n, transport.Peer{ID: "n1", Name: "portatil", User: "ana@example.com", Addr: "100.64.0.1"}, nil)
	pc := startDeviceEnv(t, n, transport.Peer{ID: "n2", Name: "pc", User: "ana@example.com", Addr: "100.64.0.2"}, nil)
	pc.run("", "peers", "pair", "portatil")

	// Contraseña incorrecta: no se acepta y queda auditado.
	linux.h.password = "no-es-esta"
	if _, stderr, code := linux.run("", "peers", "accept", "pc"); code != errs.ExitDenied || !strings.Contains(stderr, "auth.invalid") {
		t.Fatalf("aceptar con contraseña incorrecta: %d %q", code, stderr)
	}
	if out, _, _ := linux.run("", "peers"); !strings.Contains(out, "pendiente") {
		t.Fatalf("no debe haberse aceptado:\n%s", out)
	}
	if out, _, _ := linux.run("", "audit", "--event", "auth"); !strings.Contains(out, "auth.fallida.v1") {
		t.Fatalf("intento fallido sin auditar:\n%s", out)
	}
	// Sin terminal (como un agente): auth.required.
	linux.h.password = ""
	if _, stderr, code := linux.run("", "config", "set", "seguridad.perfil", "relajado"); code != errs.ExitDenied || !strings.Contains(stderr, "auth.required") {
		t.Fatalf("cambio de seguridad sin contraseña: %d %q", code, stderr)
	}
	// Lo que no es de seguridad no la pide.
	if _, stderr, code := linux.run("", "config", "set", "servicio.puerto", "7400"); code != 0 {
		t.Fatalf("cambio que no es de seguridad: %d %q", code, stderr)
	}
	// Con la contraseña correcta, sí.
	linux.h.password = testPassword
	for _, args := range [][]string{{"peers", "accept", "pc"}, {"peers", "gold", "pc"}, {"config", "set", "seguridad.perfil", "relajado"}} {
		if _, stderr, code := linux.run("", args...); code != 0 {
			t.Fatalf("%v con la contraseña correcta: %d %q", args, code, stderr)
		}
	}
}

func TestAuthSetStatusAndChange(t *testing.T) {
	h := newHarness(t)
	h.env["HOME"] = t.TempDir()
	path := filepath.Join(h.env["POSTA_DATA_DIR"], auth.FileName)
	_ = os.Remove(path)
	if out, _, _ := h.run("", "auth"); !strings.Contains(out, "sin crear") {
		t.Fatalf("status sin contraseña: %q", out)
	}
	// Sin contraseña creada, las acciones protegidas lo explican.
	if _, stderr, code := h.run("", "config", "set", "seguridad.auditoria", "no"); code != errs.ExitDenied || !strings.Contains(stderr, "posta auth set") {
		t.Fatalf("sin contraseña creada: %d %q", code, stderr)
	}
	h.password = "corta"
	if _, _, code := h.run("", "auth", "set"); code != errs.ExitInvalid {
		t.Fatalf("contraseña corta: %d", code)
	}
	h.password = "una contraseña larga"
	if out, stderr, code := h.run("", "auth", "set"); code != 0 || !strings.Contains(out, "argon2id") {
		t.Fatalf("auth set: %d %q %q", code, out, stderr)
	}
	// Cambiarla exige la actual.
	h.password = "otra distinta"
	if _, _, code := h.run("", "auth", "set"); code != errs.ExitDenied {
		t.Fatalf("cambiar sin la actual: %d", code)
	}
	if out, _, _ := h.run("", "audit", "--event", "auth"); !strings.Contains(out, "auth.establecida.v1") {
		t.Fatalf("auth set sin auditar:\n%s", out)
	}
}

func TestBlacklist(t *testing.T) {
	n := transportfake.NewNetwork()
	linux := startDeviceEnv(t, n, transport.Peer{ID: "n1", Name: "portatil", User: "ana@example.com", Addr: "100.64.0.1"}, nil)
	vps := startDeviceEnv(t, n, transport.Peer{ID: "n3", Name: "vps", User: "fran@example.com", Addr: "100.64.0.3"}, nil)

	// Bloquear no pide contraseña (endurece) y vale para quien aún no conocíamos.
	linux.h.password = ""
	if out, stderr, code := linux.run("", "peers", "block", "vps"); code != 0 || !strings.Contains(out, "lista negra") {
		t.Fatalf("block: %d %q %q", code, out, stderr)
	}
	// Sus solicitudes se rechazan y no quedan pendientes.
	if _, _, code := vps.run("", "peers", "pair", "portatil"); code == 0 {
		t.Fatal("un dispositivo bloqueado no puede pedir emparejamiento")
	}
	if out, _, _ := linux.run("", "peers", "pending"); strings.Contains(out, "vps") {
		t.Fatalf("no debe quedar pendiente:\n%s", out)
	}
	if _, _, code := vps.run("", "msg", "portatil", "hola"); code == 0 {
		t.Fatal("un dispositivo bloqueado no puede escribir")
	}
	// Desbloquear sí pide contraseña.
	if _, _, code := linux.run("", "peers", "unblock", "vps"); code != errs.ExitDenied {
		t.Fatalf("unblock sin contraseña: %d", code)
	}
	linux.h.password = testPassword
	if _, stderr, code := linux.run("", "peers", "unblock", "vps"); code != 0 {
		t.Fatalf("unblock: %d %q", code, stderr)
	}
	if out, _, _ := linux.run("", "audit", "--event", "par.bloqueado"); strings.Count(out, "par.bloqueado.v1") != 2 {
		t.Fatalf("lista negra sin auditar:\n%s", out)
	}
}

// Un agente no puede ejecutar la lista negra ni crear la contraseña.
func TestAgentsCannotBlockOrSetThePassword(t *testing.T) {
	h := newHarness(t)
	h.env["HOME"] = t.TempDir()
	for _, cmd := range []string{"posta peers block pc", "posta peers unblock vps", "posta auth set"} {
		if d := h.pre("s", "Bash", map[string]any{"command": cmd}); d != "deny" {
			t.Errorf("%q = %q, se esperaba deny", cmd, d)
		}
	}
	if d := h.pre("s", "Bash", map[string]any{"command": "posta auth status"}); d != "" {
		t.Errorf("auth status no concede nada: %q", d)
	}
}
