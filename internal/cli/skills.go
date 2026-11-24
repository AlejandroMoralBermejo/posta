package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/agent"
	"github.com/AlejandroMoralBermejo/posta/skills"
)

// skillsDir es la carpeta de skills de un agente: ~/.claude/skills (o la de
// --config-dir) para Claude Code y ~/.config/opencode/skills para OpenCode.
func (e *env) skillsDir(agentName string, opts agent.InstallOptions) (string, error) {
	switch agentName {
	case "claudecode":
		p, err := e.installer().SettingsPath(opts)
		if err != nil {
			return "", err
		}
		return filepath.Join(filepath.Dir(p), "skills"), nil
	case "opencode":
		d, err := e.openCodeInstaller().ConfigDir(opts)
		if err != nil {
			return "", err
		}
		return filepath.Join(d, "skills"), nil
	}
	return "", errs.Newf(errs.Invalid, "agente desconocido %q", agentName)
}

// installSkills escribe las skills de Posta (y quita las de Posta que ya no
// existen en esta versión). No toca las skills ajenas.
func installSkills(dir string, dryRun bool) (agent.Report, error) {
	var rep agent.Report
	current := map[string]bool{}
	for _, s := range skills.All() {
		current[s.Name] = true
		path := filepath.Join(dir, s.Name, "SKILL.md")
		if cur, err := os.ReadFile(path); err == nil && bytes.Equal(cur, s.Content) {
			continue
		}
		rep.Changes = append(rep.Changes, path+": skill "+s.Name)
		if dryRun {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return rep, errs.Wrap(errs.Internal, err, "crear "+filepath.Dir(path))
		}
		if err := os.WriteFile(path, s.Content, 0o600); err != nil {
			return rep, errs.Wrap(errs.Internal, err, "escribir "+path)
		}
	}
	old, _ := filepath.Glob(filepath.Join(dir, skills.Prefix+"*"))
	for _, d := range old {
		if !current[filepath.Base(d)] {
			rep.Changes = append(rep.Changes, d+": skill retirada")
			if !dryRun {
				_ = os.RemoveAll(d)
			}
		}
	}
	return rep, nil
}

// removeSkills quita las skills de Posta.
func removeSkills(dir string, dryRun bool) agent.Report {
	var rep agent.Report
	old, _ := filepath.Glob(filepath.Join(dir, skills.Prefix+"*"))
	for _, d := range old {
		if !strings.HasPrefix(filepath.Base(d), skills.Prefix) {
			continue
		}
		rep.Changes = append(rep.Changes, d+": eliminada")
		if !dryRun {
			_ = os.RemoveAll(d)
		}
	}
	return rep
}

// skillsInstalled indica si las skills de Posta están instaladas para un agente.
func (e *env) skillsInstalled(agentName string) bool {
	dir, err := e.skillsDir(agentName, agent.InstallOptions{})
	if err != nil {
		return false
	}
	m, _ := filepath.Glob(filepath.Join(dir, skills.Prefix+"*", "SKILL.md"))
	return len(m) > 0
}
