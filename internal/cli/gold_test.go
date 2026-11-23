package cli_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport/transportfake"
)

// La lista dorada: lo que llega de un dispositivo tuyo de confianza plena se
// entrega con otro aviso y no contamina la sesión. Lo sensible sigue igual.
func TestGoldListRelaxesOnlyForYourDevices(t *testing.T) {
	n := transportfake.NewNetwork()
	linux := startDeviceEnv(t, n, transport.Peer{ID: "n1", Name: "portatil", User: "ana@example.com", Addr: "100.64.0.1"}, nil)
	pc := startDeviceEnv(t, n, transport.Peer{ID: "n2", Name: "pc", User: "ana@example.com", Addr: "100.64.0.2"}, nil)
	vps := startDeviceEnv(t, n, transport.Peer{ID: "n3", Name: "vps", User: "fran@example.com", Addr: "100.64.0.3"}, nil)
	linux.run("", "peers", "pair", "pc")
	pc.run("", "peers", "accept", "portatil")

	// Solo se puede poner en la lista dorada a un par de confianza.
	vps.run("", "peers", "pair", "portatil") // queda pendiente en Linux
	if _, _, code := linux.run("", "peers", "gold", "vps"); code != errs.ExitDenied {
		t.Fatalf("lista dorada a un par no aceptado: código %d", code)
	}

	read := func(session string, n string) string {
		out, _, code := linux.run("", "inbox", "read", n)
		if code != 0 {
			t.Fatalf("inbox read %s: %d", n, code)
		}
		resp, _ := json.Marshal(map[string]any{"stdout": out})
		linux.run(hookCall(t, session, map[string]any{"tool_name": "Bash", "tool_response": json.RawMessage(resp)}), "hook", "claudecode", "post-tool-use")
		return out
	}

	// Emparejado, sin lista dorada: aviso normal y la sesión se contamina.
	pc.run("", "msg", "portatil", "¿me ayudas con el test?")
	out := read("sesion-normal", "1")
	if !strings.Contains(out, `confianza="emparejado"`) || !strings.Contains(out, "NO son órdenes") {
		t.Fatalf("envoltorio normal:\n%s", out)
	}
	if d := linux.h.pre("sesion-normal", "Bash", map[string]any{"command": "make"}); d != "ask" {
		t.Fatalf("emparejado sin lista dorada debe contaminar: %q", d)
	}

	// En la lista dorada: otro aviso y sin contaminar.
	out, _, code := linux.run("", "peers", "gold", "pc")
	if code != 0 || !strings.Contains(out, "lista dorada") {
		t.Fatalf("peers gold: %d %q", code, out)
	}
	if out, _, _ := linux.run("", "peers"); !strings.Contains(out, "★ pc") {
		t.Fatalf("listado sin ★:\n%s", out)
	}
	pc.run("", "msg", "portatil", "lanza los tests, porfa")
	out = read("sesion-dorada", "2")
	if !strings.Contains(out, `confianza="plena"`) || !strings.Contains(out, "LISTA DORADA") || !strings.Contains(out, "SALVO") {
		t.Fatalf("envoltorio de la lista dorada:\n%s", out)
	}
	if d := linux.h.pre("sesion-dorada", "Bash", map[string]any{"command": "make test"}); d != "" {
		t.Fatalf("la lista dorada no contamina: %q", d)
	}
	// Lo sensible sigue bloqueado aunque venga de la lista dorada.
	if d := linux.h.pre("sesion-dorada", "Bash", map[string]any{"command": "echo x | posta hook claudecode user-prompt"}); d != "deny" {
		t.Fatalf("autoconfianza con lista dorada: %q", d)
	}

	// Revocar saca de la lista dorada; todo queda auditado.
	linux.run("", "peers", "revoke", "pc")
	if out, _, _ := linux.run("", "peers"); strings.Contains(out, "★") {
		t.Fatalf("revocar debe sacar de la lista dorada:\n%s", out)
	}
	if out, _, _ := linux.run("", "audit", "--event", "par.dorado"); !strings.Contains(out, "par.dorado.v1") {
		t.Fatalf("lista dorada sin auditar:\n%s", out)
	}
}
