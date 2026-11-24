package cli_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/AlejandroMoralBermejo/posta/internal/cli"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
	"github.com/AlejandroMoralBermejo/posta/internal/service"
)

// fakeWindowsFirewall simula PowerShell y el cortafuegos de Windows.
type fakeWindowsFirewall struct {
	rules    string // salida del script de consulta
	cancel   bool   // el humano pulsa «No» en la ventana de permisos
	elevated []string
}

func psDecode(arg string) string {
	b, _ := base64.StdEncoding.DecodeString(arg)
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	return string(utf16.Decode(u))
}

func (f *fakeWindowsFirewall) run(_ context.Context, _ string, _ []string, name string, args ...string) ([]byte, error) {
	if name != "powershell.exe" {
		return nil, errors.New("programa inesperado " + name)
	}
	script := psDecode(args[len(args)-1])
	if !strings.Contains(script, "-Verb RunAs") {
		return []byte(f.rules), nil
	}
	if f.cancel {
		return []byte("The operation was canceled by the user."), errors.New("exit status 1")
	}
	f.elevated = append(f.elevated, script)
	if strings.Contains(script, "Start-Process") { // tras el UAC: queda solo la regla de Posta
		f.rules = "RULE|" + service.FirewallRuleName + "|Allow|True|7349|Posta (Tailscale)\n"
	}
	return nil, nil
}

func (h *harness) runWindows(f *fakeWindowsFirewall, args ...string) (string, string, int) {
	h.t.Helper()
	var out, errOut bytes.Buffer
	code := cli.Run(context.Background(), args, cli.IO{
		In: strings.NewReader(""), Out: &out, Err: &errOut,
		Getenv:     func(k string) string { return h.env[k] },
		Getwd:      func() (string, error) { return h.t.TempDir(), nil },
		Executable: func() (string, error) { return filepath.Join(h.bin, "posta"), nil },
		Registrar:  h.reg,
		Network:    func(int) transport.Transport { return h.net },
		BootID:     func() (string, error) { return "boot-test", nil },
		Service:    func(service.Options) (service.Manager, error) { return h.svc, nil },
		Command:    f.run,
	})
	return out.String(), errOut.String(), code
}

const dialogPublicOnly = "RULE|TCP Query User{5CB2}|Allow|True|Any|posta.exe\nRULE|TCP Query User{5CB3}|Block|True|Any|posta.exe\n"

// El caso del PC de sobremesa (#98): bloqueado por el diálogo de Windows,
// detectado sin administrador y arreglado con fix (UAC).
func TestWindowsFirewallBlockedIsDetectedAndFixed(t *testing.T) {
	cli.SetHostOS(t, "windows")
	h := newHarness(t)
	h.env["POSTA_PORT"] = "7349"
	f := &fakeWindowsFirewall{rules: dialogPublicOnly}

	if out, _, code := h.runWindows(f, "service", "status"); code != 0 || !strings.Contains(out, "Cortafuegos de Windows: BLOQUEADO") {
		t.Fatalf("status no avisa del bloqueo: %d %q", code, out)
	}
	if out, _, _ := h.runWindows(f, "service", "install"); !strings.Contains(out, "posta service firewall fix") {
		t.Fatalf("install no avisa del cortafuegos: %q", out)
	}
	if len(f.elevated) != 0 {
		t.Fatal("ni status ni install pueden cambiar el cortafuegos")
	}
	out, stderr, code := h.runWindows(f, "service", "firewall", "fix")
	if code != 0 || !strings.Contains(out, "se quitará la regla de bloqueo «posta.exe»") || !strings.Contains(out, "✓ Cortafuegos de Windows: permitido") {
		t.Fatalf("fix: %d %q %q", code, out, stderr)
	}
	if len(f.elevated) != 1 {
		t.Fatalf("fix debe pedir UAC una vez: %d", len(f.elevated))
	}
	if out, _, _ := h.runWindows(f, "service", "firewall"); !strings.Contains(out, "permitido (TCP 7349, solo desde Tailscale)") {
		t.Fatalf("tras fix: %q", out)
	}
}

func TestWindowsFirewallUACCanceled(t *testing.T) {
	cli.SetHostOS(t, "windows")
	h := newHarness(t)
	f := &fakeWindowsFirewall{rules: dialogPublicOnly, cancel: true}
	_, stderr, code := h.runWindows(f, "service", "firewall", "fix")
	if code != errs.ExitDenied || !strings.Contains(stderr, "canceled") {
		t.Fatalf("cancelar el UAC: %d %q", code, stderr)
	}
}

func TestFirewallDoesNotApplyOutsideWindows(t *testing.T) {
	cli.SetHostOS(t, "linux")
	h := newHarness(t)
	f := &fakeWindowsFirewall{}
	if out, _, code := h.runWindows(f, "service", "firewall", "fix"); code != 0 || !strings.Contains(out, "no aplica") {
		t.Fatalf("%d %q", code, out)
	}
	if out, _, _ := h.runWindows(f, "service", "status"); strings.Contains(out, "Cortafuegos") {
		t.Fatalf("status en Linux no habla del cortafuegos: %q", out)
	}
}

// Cambiar el cortafuegos es del humano (UAC aparte); mirarlo, no.
func TestAgentsCannotChangeTheFirewall(t *testing.T) {
	h := newHarness(t)
	h.env["HOME"] = t.TempDir()
	for _, cmd := range []string{"posta service firewall fix", "posta.exe service firewall remove"} {
		if d := h.pre("s", "Bash", map[string]any{"command": cmd}); d != "deny" {
			t.Errorf("%q = %q, se esperaba deny", cmd, d)
		}
	}
	if d := h.pre("s", "Bash", map[string]any{"command": "posta service firewall"}); d != "" {
		t.Errorf("leer el cortafuegos no concede nada: %q", d)
	}
}
