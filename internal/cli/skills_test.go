package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallCopiesSkillsAndUninstallRemovesThem(t *testing.T) {
	h := newHarness(t)
	h.env["HOME"] = t.TempDir()
	cfg := t.TempDir()
	skillsDir := filepath.Join(cfg, "skills")
	// Una skill ajena y una de Posta que ya no existe en esta versión.
	_ = os.MkdirAll(filepath.Join(skillsDir, "go-testing"), 0o700)
	_ = os.WriteFile(filepath.Join(skillsDir, "go-testing", "SKILL.md"), []byte("ajena"), 0o600)
	_ = os.MkdirAll(filepath.Join(skillsDir, "posta-vieja"), 0o700)

	out, stderr, code := h.run("", "install", "claudecode", "--config-dir", cfg, "--no-mcp")
	if code != 0 || !strings.Contains(out, "skill posta-seguridad") {
		t.Fatalf("install: %d %q %q", code, out, stderr)
	}
	for _, s := range []string{"posta-memoria", "posta-agentes", "posta-traspaso", "posta-seguridad", "posta-diagnostico"} {
		if _, err := os.Stat(filepath.Join(skillsDir, s, "SKILL.md")); err != nil {
			t.Errorf("falta la skill %s", s)
		}
	}
	if _, err := os.Stat(filepath.Join(skillsDir, "posta-vieja")); !os.IsNotExist(err) {
		t.Error("una skill de Posta retirada debe quitarse")
	}
	if b, _ := os.ReadFile(filepath.Join(skillsDir, "go-testing", "SKILL.md")); string(b) != "ajena" {
		t.Error("las skills ajenas no se tocan")
	}
	// Idempotente.
	if out, _, _ := h.run("", "install", "claudecode", "--config-dir", cfg, "--no-mcp"); strings.Contains(out, "skill posta-") {
		t.Fatalf("segunda instalación reescribe skills: %q", out)
	}
	// Desinstalar quita solo las de Posta.
	h.run("", "uninstall", "claudecode", "--config-dir", cfg, "--no-mcp")
	if m, _ := filepath.Glob(filepath.Join(skillsDir, "posta-*")); len(m) != 0 {
		t.Fatalf("quedan skills de Posta: %v", m)
	}
	if _, err := os.Stat(filepath.Join(skillsDir, "go-testing")); err != nil {
		t.Error("desinstalar no debe tocar skills ajenas")
	}
}

func TestNoSkillsFlagAndOpenCode(t *testing.T) {
	h := newHarness(t)
	h.env["HOME"] = t.TempDir()
	cfg := t.TempDir()
	h.run("", "install", "claudecode", "--config-dir", cfg, "--no-mcp", "--no-skills")
	if m, _ := filepath.Glob(filepath.Join(cfg, "skills", "posta-*")); len(m) != 0 {
		t.Fatalf("--no-skills instaló skills: %v", m)
	}
	oc := t.TempDir()
	if _, stderr, code := h.run("", "install", "opencode", "--config-dir", oc, "--no-mcp"); code != 0 {
		t.Fatalf("install opencode: %d %q", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(oc, "skills", "posta-agentes", "SKILL.md")); err != nil {
		t.Fatal("OpenCode también recibe las skills")
	}
}

// Una sesión contaminada no puede reescribir las skills de Posta.
func TestGuardProtectsPostaSkills(t *testing.T) {
	h := newHarness(t)
	home := t.TempDir()
	h.env["HOME"] = home
	h.run(hookCall(t, "s", map[string]any{"tool_name": "Bash", "tool_response": map[string]any{
		"stdout": `<posta-externo id="x" tipo="mensaje" origen="pc" usuario="a@b" recibido="2026-01-01T00:00:00Z" confianza="emparejado">hola</posta-externo id="x">`}}),
		"hook", "claudecode", "post-tool-use")
	seg := filepath.Join(home, ".claude", "skills", "posta-seguridad", "SKILL.md")
	if d := h.pre("s", "Edit", map[string]any{"file_path": seg}); d != "deny" {
		t.Fatalf("editar posta-seguridad con la sesión contaminada = %q", d)
	}
	ajena := filepath.Join(home, ".claude", "skills", "mi-skill", "SKILL.md")
	if d := h.pre("s", "Edit", map[string]any{"file_path": ajena}); d != "ask" {
		t.Fatalf("una skill ajena no es ruta protegida (pide aprobación como cualquier edición): %q", d)
	}
}
