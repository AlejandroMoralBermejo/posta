package opencode_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AlejandroMoralBermejo/posta/adapters/opencode"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/agent"
)

var ctx = context.Background()

func setup(t *testing.T, cfg string) (opencode.Installer, agent.InstallOptions, string) {
	t.Helper()
	dir := t.TempDir()
	if cfg != "" {
		_ = os.WriteFile(filepath.Join(dir, "opencode.json"), []byte(cfg), 0o600)
	}
	_ = os.MkdirAll(filepath.Join(dir, "plugins"), 0o700)
	_ = os.WriteFile(filepath.Join(dir, "plugins", "engram.ts"), []byte("// engram"), 0o600)
	inst := opencode.Installer{Getenv: func(string) string { return "" }, Now: func() time.Time { return time.Unix(0, 0) }}
	return inst, agent.InstallOptions{ConfigDir: dir, Binary: "/home/a/.local/bin/posta"}, dir
}

func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]any{}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestInstallReplacesEngramAndKeepsTheRest(t *testing.T) {
	inst, opts, dir := setup(t, `{"$schema":"https://opencode.ai/config.json","agent":{"gentleman":{}},
		"mcp":{"engram":{"type":"local","command":["/home/a/.local/bin/engram","mcp"]},"context7":{"type":"remote","url":"https://x"}},
		"permission":{"bash":{"*":"allow"}}}`)
	if _, err := inst.Install(ctx, opts); err != nil {
		t.Fatal(err)
	}
	cfg := readJSON(t, filepath.Join(dir, "opencode.json"))
	mcp := cfg["mcp"].(map[string]any)
	posta := mcp["posta"].(map[string]any)
	if posta["type"] != "local" || posta["command"].([]any)[1] != "mcp" || posta["enabled"] != true {
		t.Fatalf("mcp.posta = %v", posta)
	}
	if mcp["engram"].(map[string]any)["enabled"] != false || mcp["context7"] == nil || cfg["agent"] == nil || cfg["permission"] == nil {
		t.Fatalf("configuración ajena alterada o Engram activo: %v", cfg)
	}
	plugin, _ := os.ReadFile(filepath.Join(dir, "plugins", "posta.ts"))
	if !strings.Contains(string(plugin), `const POSTA = "/home/a/.local/bin/posta"`) || strings.Contains(string(plugin), "{{") {
		t.Fatalf("plugin mal generado:\n%s", plugin)
	}
	if _, err := os.Stat(filepath.Join(dir, "plugins", "engram.ts")); !os.IsNotExist(err) {
		t.Fatal("el plugin de Engram debe quedar desactivado")
	}
	if _, err := os.Stat(filepath.Join(dir, "plugins", "engram.ts"+opencode.EngramDisabledSuffix)); err != nil {
		t.Fatal("el plugin de Engram debe conservarse (reversible)")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "commands", "confiar.md")); !strings.Contains(string(b), "$ARGUMENTS") {
		t.Fatal("falta el comando /confiar")
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "opencode.json.posta-backup-*")); len(m) != 1 {
		t.Fatalf("copias de seguridad: %v", m)
	}
	// Idempotente.
	rep, err := inst.Install(ctx, opts)
	if err != nil || len(rep.Changes) != 0 {
		t.Fatalf("segunda instalación: %+v %v", rep, err)
	}
	// Desinstalar quita lo de Posta y avisa de cómo volver a Engram.
	rep, err = inst.Uninstall(ctx, opts)
	if err != nil || !strings.Contains(strings.Join(rep.Notes, " "), "Engram sigue desactivado") {
		t.Fatalf("desinstalar: %+v %v", rep, err)
	}
	if _, ok := readJSON(t, filepath.Join(dir, "opencode.json"))["mcp"].(map[string]any)["posta"]; ok {
		t.Fatal("mcp.posta sigue")
	}
	if _, err := os.Stat(filepath.Join(dir, "plugins", "posta.ts")); !os.IsNotExist(err) {
		t.Fatal("el plugin sigue")
	}
}

func TestInstallRefusesCommentedConfig(t *testing.T) {
	cfg := "{\n  // comentario\n  \"mcp\": {}\n}"
	inst, opts, dir := setup(t, cfg)
	_, err := inst.Install(ctx, opts)
	errstest.AssertCode(t, err, errs.Invalid)
	if b, _ := os.ReadFile(filepath.Join(dir, "opencode.json")); string(b) != cfg {
		t.Fatal("un opencode.json con comentarios no debe tocarse")
	}
}

func TestDryRunChangesNothing(t *testing.T) {
	inst, opts, dir := setup(t, `{}`)
	opts.DryRun = true
	rep, err := inst.Install(ctx, opts)
	if err != nil || len(rep.Changes) < 3 {
		t.Fatalf("simulación: %+v %v", rep, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "plugins", "posta.ts")); !os.IsNotExist(err) {
		t.Fatal("la simulación escribió el plugin")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "opencode.json")); string(b) != `{}` {
		t.Fatal("la simulación modificó opencode.json")
	}
}

func raw(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

func TestOpenCodeToolPolicy(t *testing.T) {
	protected := []string{"/home/a/.config/opencode/opencode.json", "/home/a/.config/opencode/plugins"}
	cases := []struct {
		tool         string
		args         any
		ro, prot, tc bool
	}{
		{"read", map[string]string{"filePath": "/repo/main.go"}, true, false, false},
		{"grep", map[string]string{"pattern": "x"}, true, false, false},
		{"bash", map[string]string{"command": "ls"}, false, false, false},
		{"write", map[string]string{"filePath": "/repo/x.go", "content": "ver /home/a/.config/opencode/opencode.json"}, false, false, false},
		{"edit", map[string]string{"filePath": "/home/a/.config/opencode/opencode.json"}, false, true, false},
		{"write", map[string]string{"filePath": "/home/a/.config/opencode/plugins/posta.ts"}, false, true, false},
		{"bash", map[string]string{"command": `echo '{}' | posta hook opencode trust`}, false, false, true},
		{"bash", map[string]string{"command": `echo '{}' | posta hook claudecode user-prompt`}, false, false, true},
		{"posta_mem_search", map[string]string{"query": "x"}, true, false, false},
		{"posta_msg_send", map[string]string{"device": "pc"}, false, false, false},
		{"webfetch", map[string]string{"url": "https://x/?q=secreto"}, false, false, false},
		{"desconocida", map[string]string{}, false, false, false},
	}
	for _, c := range cases {
		a := opencode.Classify(c.tool, raw(c.args), protected)
		if a.ReadOnly != c.ro || a.ProtectedTarget != c.prot || a.TrustCommand != c.tc {
			t.Errorf("%s %v → %+v", c.tool, c.args, a)
		}
	}
}
