package cli_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/cli"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
	"github.com/AlejandroMoralBermejo/posta/internal/service"
)

// fakeGo simula `go list` / `go install` y registra lo que se ejecuta.
type fakeGo struct {
	latest string     // pseudo-versión que devuelve go list
	calls  [][]string // [dir-env-name args...]
	env    [][]string
}

func (f *fakeGo) run(_ context.Context, _ string, env []string, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, append([]string{name}, args...))
	f.env = append(f.env, env)
	switch {
	case name == "go" && len(args) > 0 && args[0] == "list":
		return []byte(`{"Path":"` + cli.Module + `","Version":"` + f.latest + `"}`), nil
	case name == "go" && len(args) > 0 && args[0] == "install":
		for _, kv := range env {
			if bin, ok := strings.CutPrefix(kv, "GOBIN="); ok {
				exe := "posta"
				if runtime.GOOS == "windows" {
					exe += ".exe"
				}
				return nil, os.WriteFile(filepath.Join(bin, exe), []byte("binario nuevo "+f.latest), 0o755)
			}
		}
	}
	return []byte("ok"), nil
}

func (h *harness) runWith(f *fakeGo, args ...string) (string, string, int) {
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

func TestUpdateReportsWhetherThereIsANewVersion(t *testing.T) {
	h := newHarness(t)
	h.env["POSTA_BUILD_REVISION"] = "3828c6ac6c81583252c490d4f976cd1256320269"
	f := &fakeGo{latest: "v0.0.0-20261123201920-3828c6ac6c81"}
	if out, _, code := h.runWith(f, "update"); code != 0 || !strings.Contains(out, "al día") {
		t.Fatalf("misma versión: %d %q", code, out)
	}
	// Repositorio privado: Go lo descarga con GOPRIVATE (sin otros programas).
	if !strings.Contains(strings.Join(f.env[0], " "), "GOPRIVATE=github.com/AlejandroMoralBermejo") {
		t.Fatalf("falta GOPRIVATE: %v", f.env[0])
	}
	f.latest = "v0.0.0-20261124090000-abcdef123456"
	if out, _, _ := h.runWith(f, "update"); !strings.Contains(out, "posta upgrade") {
		t.Fatalf("versión nueva: %q", out)
	}
}

func TestUpgradeReplacesTheBinaryAndRefreshesEverything(t *testing.T) {
	h := newHarness(t)
	h.env["HOME"] = t.TempDir()
	h.env["POSTA_BUILD_REVISION"] = "3828c6ac6c81"
	exe := filepath.Join(h.bin, "posta")
	_ = os.WriteFile(exe, []byte("binario viejo"), 0o755)
	// Claude Code ya tiene Posta: tras actualizar hay que regenerar sus hooks.
	_, _, _ = h.run("", "install", "claudecode", "--no-mcp")

	f := &fakeGo{latest: "v0.0.0-20261123201920-3828c6ac6c81"}
	if out, _, _ := h.runWith(f, "upgrade"); !strings.Contains(out, "ya está al día") || len(f.calls) != 1 {
		t.Fatalf("al día no debe compilar: %q %v", out, f.calls)
	}

	f = &fakeGo{latest: "v0.0.0-20261124090000-abcdef123456"}
	out, stderr, code := h.runWith(f, "upgrade")
	if code != 0 {
		t.Fatalf("upgrade: %d %q %q", code, out, stderr)
	}
	if b, _ := os.ReadFile(exe); string(b) != "binario nuevo v0.0.0-20261124090000-abcdef123456" {
		t.Fatalf("el binario no se sustituyó: %q", b)
	}
	got := map[string]bool{}
	for _, c := range f.calls {
		got[strings.Join(c, " ")] = true
	}
	install := "go install -trimpath -ldflags=-s -w " + cli.Module + "/cmd/posta@v0.0.0-20261124090000-abcdef123456"
	for _, want := range []string{install, exe + " service install", exe + " install claudecode"} {
		if !got[want] {
			t.Errorf("falta «%s» en %v", want, f.calls)
		}
	}
	if got[exe+" install opencode"] {
		t.Error("OpenCode no tenía Posta: no debe instalarse al actualizar")
	}
}

func TestSetupWizard(t *testing.T) {
	h := newHarness(t)
	home := t.TempDir()
	h.env["HOME"] = home
	_ = os.MkdirAll(filepath.Join(home, ".claude"), 0o700)             // hay Claude Code
	_ = os.MkdirAll(filepath.Join(home, ".config", "opencode"), 0o700) // y OpenCode
	_ = os.Remove(filepath.Join(h.env["POSTA_DATA_DIR"], "contrasena.json"))
	h.password = "contraseña del asistente"
	out, stderr, code := h.run("", "setup", "--yes")
	if code != 0 {
		t.Fatalf("setup: %d %q %q", code, out, stderr)
	}
	for _, want := range []string{"Claude Code", "OpenCode", "Contraseña de Posta guardada", "posta peers pair"} {
		if !strings.Contains(out, want) {
			t.Errorf("setup sin %q:\n%s", want, out)
		}
	}
	if !h.svc.installed {
		t.Error("el asistente debe instalar el servicio")
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "opencode", "plugins", "posta.ts")); err != nil {
		t.Error("el asistente debe instalar Posta en OpenCode")
	}
}
