package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/agent"
)

// Installer implementa agent.Installer para OpenCode.
type Installer struct {
	Getenv func(string) string
	Now    func() time.Time
}

var _ agent.Installer = Installer{}

func (Installer) Name() string { return "opencode" }

// ConfigDir: --config-dir; si no, $XDG_CONFIG_HOME/opencode o ~/.config/opencode
// (también en Windows y macOS, como hace OpenCode).
func (i Installer) ConfigDir(opts agent.InstallOptions) (string, error) {
	if opts.ConfigDir != "" {
		return opts.ConfigDir, nil
	}
	if d := i.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "opencode"), nil
	}
	home := i.Getenv("HOME")
	if home == "" {
		home = i.Getenv("USERPROFILE")
	}
	if home == "" {
		return "", errs.New(errs.Invalid, "no se encuentra el directorio de OpenCode; usa --config-dir")
	}
	return filepath.Join(home, ".config", "opencode"), nil
}

// Rutas que maneja la instalación.
func pluginPath(dir string) string  { return filepath.Join(dir, "plugins", "posta.ts") }
func commandPath(dir string) string { return filepath.Join(dir, "commands", TrustCommandName+".md") }
func engramPlugin(dir string) string {
	return filepath.Join(dir, "plugins", "engram.ts")
}

// EngramDisabledSuffix es la extensión con la que se aparta el plugin de
// Engram (reversible: basta con quitarla).
const EngramDisabledSuffix = ".desactivado-por-posta"

// ProtectedPaths son los archivos de OpenCode que una sesión contaminada no
// puede tocar (de ahí salen el plugin, el MCP y el comando /confiar).
func (i Installer) ProtectedPaths() []string {
	dir, err := i.ConfigDir(agent.InstallOptions{})
	if err != nil {
		return nil
	}
	return []string{filepath.Join(dir, "opencode.json"), filepath.Join(dir, "plugins"), commandPath(dir)}
}

// Installed indica si el plugin de Posta está en la configuración de OpenCode.
func (i Installer) Installed(opts agent.InstallOptions) bool {
	dir, err := i.ConfigDir(opts)
	return err == nil && exists(pluginPath(dir))
}

func (i Installer) Install(_ context.Context, opts agent.InstallOptions) (agent.Report, error) {
	if opts.Binary == "" || !filepath.IsAbs(opts.Binary) {
		return agent.Report{}, errs.Newf(errs.Invalid, "se necesita la ruta absoluta del ejecutable, no %q", opts.Binary)
	}
	dir, err := i.ConfigDir(opts)
	if err != nil {
		return agent.Report{}, err
	}
	rep, err := i.editConfig(filepath.Join(dir, "opencode.json"), opts.DryRun, func(c map[string]any) {
		mcp, _ := c["mcp"].(map[string]any)
		if mcp == nil {
			mcp = map[string]any{}
			c["mcp"] = mcp
		}
		if !opts.SkipMCP {
			mcp[ServerName] = map[string]any{"type": "local", "command": []any{opts.Binary, "mcp"}, "enabled": true}
		}
		if e, ok := mcp["engram"].(map[string]any); ok && e["enabled"] != false {
			e["enabled"] = false // Posta sustituye a Engram (reversible)
		}
	})
	if err != nil {
		return rep, err
	}
	for _, f := range []struct{ path, body, what string }{
		{pluginPath(dir), PluginSource(opts.Binary), "plugin de Posta"},
		{commandPath(dir), TrustCommandFile, "comando /" + TrustCommandName},
	} {
		if cur, _ := os.ReadFile(f.path); string(cur) == f.body {
			continue
		}
		rep.Changes = append(rep.Changes, f.path+": "+f.what)
		if opts.DryRun {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
			return rep, errs.Wrap(errs.Internal, err, "crear "+filepath.Dir(f.path))
		}
		if err := os.WriteFile(f.path, []byte(f.body), 0o600); err != nil {
			return rep, errs.Wrap(errs.Internal, err, "escribir "+f.path)
		}
	}
	if eng := engramPlugin(dir); exists(eng) {
		rep.Changes = append(rep.Changes, eng+": plugin de Engram desactivado (renombrado a "+filepath.Base(eng)+EngramDisabledSuffix+")")
		if !opts.DryRun {
			if err := os.Rename(eng, eng+EngramDisabledSuffix); err != nil {
				return rep, errs.Wrap(errs.Internal, err, "desactivar el plugin de Engram")
			}
		}
	}
	rep.Notes = append(rep.Notes, "reinicia OpenCode para cargar el plugin")
	return rep, nil
}

func (i Installer) Uninstall(_ context.Context, opts agent.InstallOptions) (agent.Report, error) {
	dir, err := i.ConfigDir(opts)
	if err != nil {
		return agent.Report{}, err
	}
	rep, err := i.editConfig(filepath.Join(dir, "opencode.json"), opts.DryRun, func(c map[string]any) {
		if mcp, _ := c["mcp"].(map[string]any); mcp != nil {
			delete(mcp, ServerName)
		}
	})
	if err != nil {
		return rep, err
	}
	for _, p := range []string{pluginPath(dir), commandPath(dir)} {
		if exists(p) {
			rep.Changes = append(rep.Changes, p+": eliminado")
			if !opts.DryRun {
				_ = os.Remove(p)
			}
		}
	}
	if exists(engramPlugin(dir) + EngramDisabledSuffix) {
		rep.Notes = append(rep.Notes, "Engram sigue desactivado: para volver a él, quita "+EngramDisabledSuffix+" de su plugin y pon enabled: true en mcp.engram")
	}
	return rep, nil
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// editConfig lee opencode.json, aplica edit y, si cambió, guarda una copia de
// seguridad y escribe el resultado de forma atómica. Un archivo que no es
// JSON (p. ej. con comentarios) no se toca.
func (i Installer) editConfig(path string, dryRun bool, edit func(map[string]any)) (agent.Report, error) {
	var rep agent.Report
	orig, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return rep, errs.Wrap(errs.Internal, err, "leer "+path)
	}
	cfg := map[string]any{"$schema": "https://opencode.ai/config.json"}
	if len(bytes.TrimSpace(orig)) > 0 {
		cfg = map[string]any{}
		if err := json.Unmarshal(orig, &cfg); err != nil {
			return rep, errs.Wrap(errs.Invalid, err, path+" no es JSON válido (¿tiene comentarios?); no se modifica")
		}
	}
	before, _ := json.Marshal(cfg)
	edit(cfg)
	after, _ := json.Marshal(cfg)
	if bytes.Equal(before, after) {
		rep.Notes = append(rep.Notes, path+": sin cambios")
		return rep, nil
	}
	rep.Changes = append(rep.Changes, path+": servidor MCP de Posta (Engram desactivado si estaba)")
	if dryRun {
		return rep, nil
	}
	if len(orig) > 0 {
		backup := fmt.Sprintf("%s.posta-backup-%s", path, i.Now().UTC().Format("20060102T150405Z"))
		if err := os.WriteFile(backup, orig, 0o600); err != nil {
			return rep, errs.Wrap(errs.Internal, err, "copia de seguridad")
		}
		rep.Notes = append(rep.Notes, "copia de seguridad: "+backup)
	}
	out, _ := json.MarshalIndent(cfg, "", "  ")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return rep, errs.Wrap(errs.Internal, err, "crear directorio")
	}
	tmp := path + ".posta-tmp"
	if err := os.WriteFile(tmp, append(out, '\n'), 0o600); err != nil {
		return rep, errs.Wrap(errs.Internal, err, "escribir")
	}
	if err := os.Rename(tmp, path); err != nil {
		return rep, errs.Wrap(errs.Internal, err, "reemplazar "+path)
	}
	return rep, nil
}
