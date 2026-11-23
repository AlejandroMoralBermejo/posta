package claudecode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/agent"
)

// ServerName es el nombre del servidor MCP en Claude Code.
const ServerName = "posta"

// hookMarker identifica los hooks de Posta dentro de settings.json.
const hookMarker = " hook claudecode "

// Eventos de Claude Code que Posta escucha y subcomando que los atiende.
var hookEvents = []struct{ event, sub string }{
	{"SessionStart", "session-start"},
	{"SessionEnd", "session-end"},
	{"PreToolUse", "pre-tool-use"},   // guardián: decide antes de cada herramienta
	{"PostToolUse", "post-tool-use"}, // guardián: detecta contenido externo; avisos del buzón
	{"UserPromptSubmit", "user-prompt"},
	{"Stop", "stop"}, // vigila el buzón con la sesión en espera y la despierta si llega algo
}

// StopWatchSeconds es cuánto vigila el buzón el hook Stop (Claude Code lo
// corta al agotar su timeout; el siguiente turno lo vuelve a armar).
const StopWatchSeconds = 3600

// Registrar registra el servidor MCP en Claude Code.
type Registrar interface {
	Add(ctx context.Context, name, binary string) error
	Remove(ctx context.Context, name string) error
}

// CLIRegistrar usa el comando `claude mcp` (ámbito de usuario).
type CLIRegistrar struct{}

func (CLIRegistrar) Add(ctx context.Context, name, binary string) error {
	return runClaude(ctx, "mcp", "add", "--scope", "user", name, "--", binary, "mcp")
}

func (CLIRegistrar) Remove(ctx context.Context, name string) error {
	return runClaude(ctx, "mcp", "remove", "--scope", "user", name)
}

func runClaude(ctx context.Context, args ...string) error {
	out, err := exec.CommandContext(ctx, "claude", args...).CombinedOutput()
	if err != nil {
		return errs.Wrap(errs.Internal, err, "claude "+strings.Join(args, " ")+": "+strings.TrimSpace(string(out)))
	}
	return nil
}

// Installer implementa agent.Installer para Claude Code.
type Installer struct {
	Registrar Registrar
	Getenv    func(string) string
	Now       func() time.Time
}

var _ agent.Installer = Installer{}

func (Installer) Name() string { return "claudecode" }

// SettingsPath: <ConfigDir>/settings.json; por defecto $CLAUDE_CONFIG_DIR o ~/.claude.
func (i Installer) SettingsPath(opts agent.InstallOptions) (string, error) {
	dir := opts.ConfigDir
	if dir == "" {
		dir = i.Getenv("CLAUDE_CONFIG_DIR")
	}
	if dir == "" {
		home := i.Getenv("HOME")
		if home == "" {
			home = i.Getenv("USERPROFILE")
		}
		if home == "" {
			return "", errs.New(errs.Invalid, "no se encuentra el directorio de Claude Code; usa --config-dir")
		}
		dir = filepath.Join(home, ".claude")
	}
	return filepath.Join(dir, "settings.json"), nil
}

// HookCommand es el comando que Claude Code ejecutará para un evento.
//
// En Windows, Claude Code ejecuta los hooks con Git Bash, que interpreta las
// barras invertidas sin comillas como escapes y las elimina (issue #53). Por
// eso la ruta se escribe con barras normales (C:/Users/…/posta.exe), que
// Windows, Git Bash y PowerShell aceptan sin comillas. Solo se entrecomilla
// si contiene espacios.
func HookCommand(binary, sub string) string {
	binary = strings.ReplaceAll(binary, `\`, "/")
	if strings.ContainsAny(binary, " \t") {
		binary = `"` + binary + `"`
	}
	return binary + hookMarker + sub
}

// Installed indica si los hooks de Posta están en la configuración.
func (i Installer) Installed(opts agent.InstallOptions) bool {
	path, err := i.SettingsPath(opts)
	if err != nil {
		return false
	}
	b, err := os.ReadFile(path)
	return err == nil && strings.Contains(string(b), strings.TrimSpace(hookMarker))
}

func (i Installer) Install(ctx context.Context, opts agent.InstallOptions) (agent.Report, error) {
	if opts.Binary == "" || !filepath.IsAbs(opts.Binary) {
		return agent.Report{}, errs.Newf(errs.Invalid, "se necesita la ruta absoluta del ejecutable, no %q", opts.Binary)
	}
	path, err := i.SettingsPath(opts)
	if err != nil {
		return agent.Report{}, err
	}
	rep, err := i.editSettings(path, opts.DryRun, func(s map[string]any) { setHooks(s, opts.Binary) })
	if err != nil {
		return rep, err
	}
	cmd := trustCommandPath(path)
	if cur, _ := os.ReadFile(cmd); string(cur) != TrustCommandFile {
		rep.Changes = append(rep.Changes, cmd+": comando /"+TrustCommandName)
		if !opts.DryRun {
			if err := os.MkdirAll(filepath.Dir(cmd), 0o700); err != nil {
				return rep, errs.Wrap(errs.Internal, err, "crear directorio de comandos")
			}
			if err := os.WriteFile(cmd, []byte(TrustCommandFile), 0o600); err != nil {
				return rep, errs.Wrap(errs.Internal, err, "escribir "+cmd)
			}
		}
	}
	if opts.SkipMCP {
		rep.Notes = append(rep.Notes, "servidor MCP no registrado (--no-mcp)")
		return rep, nil
	}
	if opts.DryRun {
		rep.Changes = append(rep.Changes, fmt.Sprintf("claude mcp add --scope user %s -- %s mcp", ServerName, opts.Binary))
		return rep, nil
	}
	_ = i.Registrar.Remove(ctx, ServerName) // idempotencia: si no existía, da igual
	if err := i.Registrar.Add(ctx, ServerName, opts.Binary); err != nil {
		return rep, err
	}
	rep.Changes = append(rep.Changes, "servidor MCP \""+ServerName+"\" registrado (ámbito de usuario)")
	return rep, nil
}

func (i Installer) Uninstall(ctx context.Context, opts agent.InstallOptions) (agent.Report, error) {
	path, err := i.SettingsPath(opts)
	if err != nil {
		return agent.Report{}, err
	}
	rep, err := i.editSettings(path, opts.DryRun, removeHooks)
	if err != nil {
		return rep, err
	}
	if cmd := trustCommandPath(path); fileExists(cmd) {
		rep.Changes = append(rep.Changes, cmd+": eliminado")
		if !opts.DryRun {
			_ = os.Remove(cmd)
		}
	}
	if opts.SkipMCP {
		return rep, nil
	}
	if opts.DryRun {
		rep.Changes = append(rep.Changes, "claude mcp remove --scope user "+ServerName)
		return rep, nil
	}
	if err := i.Registrar.Remove(ctx, ServerName); err != nil {
		rep.Notes = append(rep.Notes, "el servidor MCP no estaba registrado o no se pudo quitar: "+err.Error())
	} else {
		rep.Changes = append(rep.Changes, "servidor MCP \""+ServerName+"\" eliminado")
	}
	return rep, nil
}

// editSettings lee settings.json, aplica edit y, si cambió, guarda una copia
// de seguridad y escribe el resultado de forma atómica.
func (i Installer) editSettings(path string, dryRun bool, edit func(map[string]any)) (agent.Report, error) {
	var rep agent.Report
	orig, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return rep, errs.Wrap(errs.Internal, err, "leer "+path)
	}
	settings := map[string]any{}
	if len(bytes.TrimSpace(orig)) > 0 {
		if err := json.Unmarshal(orig, &settings); err != nil {
			return rep, errs.Wrap(errs.Invalid, err, path+" no es JSON válido; no se modifica")
		}
	}
	before, _ := json.Marshal(settings)
	edit(settings)
	after, _ := json.Marshal(settings)
	if bytes.Equal(before, after) {
		rep.Notes = append(rep.Notes, path+": sin cambios")
		return rep, nil
	}
	rep.Changes = append(rep.Changes, path+": hooks de sesión actualizados")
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
	out, _ := json.MarshalIndent(settings, "", "  ")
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

func isOurs(group any) bool {
	g, _ := group.(map[string]any)
	hooks, _ := g["hooks"].([]any)
	for _, h := range hooks {
		m, _ := h.(map[string]any)
		if cmd, _ := m["command"].(string); strings.Contains(cmd, hookMarker) {
			return true
		}
	}
	return false
}

// removeHooks quita los grupos de hooks de Posta y deja intactos los demás.
func removeHooks(settings map[string]any) {
	hooks, _ := settings["hooks"].(map[string]any)
	if hooks == nil {
		return
	}
	for _, he := range hookEvents {
		groups, _ := hooks[he.event].([]any)
		var kept []any
		for _, g := range groups {
			if !isOurs(g) {
				kept = append(kept, g)
			}
		}
		if len(kept) == 0 {
			delete(hooks, he.event)
		} else {
			hooks[he.event] = kept
		}
	}
	if len(hooks) == 0 {
		delete(settings, "hooks")
	}
}

func setHooks(settings map[string]any, binary string) {
	removeHooks(settings)
	hooks, _ := settings["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
		settings["hooks"] = hooks
	}
	for _, he := range hookEvents {
		groups, _ := hooks[he.event].([]any)
		h := map[string]any{
			"type":    "command",
			"command": HookCommand(binary, he.sub),
			"timeout": float64(10),
		}
		switch he.event {
		case "PreToolUse":
			h["onFailure"] = "block" // fallo cerrado: si el guardián no responde, no se ejecuta
		case "Stop":
			// En segundo plano; al salir con código 2 despierta a Claude aunque
			// la sesión esté inactiva (hooks.md, asyncRewake).
			h["async"], h["asyncRewake"], h["timeout"] = true, true, float64(StopWatchSeconds+60)
		}
		hooks[he.event] = append(groups, map[string]any{"hooks": []any{h}})
	}
}

func trustCommandPath(settings string) string {
	return filepath.Join(filepath.Dir(settings), "commands", TrustCommandName+".md")
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
