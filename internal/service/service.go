// Package service instala el servicio residente para que arranque con la
// sesión del usuario, sin permisos de administrador (ADR 0009, ADR 0018):
//
//   - Linux: unidad de usuario de systemd (Restart=on-failure).
//   - macOS: LaunchAgent (KeepAlive si falla).
//   - Windows: valor en HKCU\...\Run que lanza un script sin ventana que
//     relanza el servicio si termina.
//
// Todas las órdenes externas pasan por Runner, para poder probarlas.
package service

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
)

// Label identifica el servicio (nombre de unidad, etiqueta de launchd, valor del registro).
const Label = "io.github.alejandromoralbermejo.posta"

// Runner ejecuta una orden externa y devuelve su salida combinada.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// ExecRunner ejecuta órdenes de verdad.
func ExecRunner(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

// Options describe la instalación.
type Options struct {
	Binary  string // ruta absoluta de posta
	DataDir string // directorio de datos (log y script)
	Home    string // directorio personal
	Config  string // $XDG_CONFIG_HOME (Linux), vacío para el de por defecto
	UID     string // id numérico del usuario (macOS)
	DryRun  bool
	Run     Runner
	// Start lanza un proceso sin esperar a que termine (Windows).
	Start func(name string, args ...string) error
}

// Report describe lo que hizo (o haría) una operación.
type Report struct {
	Changes []string
	Notes   []string
}

// Manager instala y desinstala el servicio en un sistema concreto.
type Manager interface {
	Install(ctx context.Context) (Report, error)
	Uninstall(ctx context.Context) (Report, error)
	// Installed indica si el arranque automático está configurado.
	Installed(ctx context.Context) (bool, error)
}

// New devuelve el gestor para goos.
func New(goos string, o Options) (Manager, error) {
	if o.Run == nil {
		o.Run = ExecRunner
	}
	if !isAbs(goos, o.Binary) {
		return nil, errs.Newf(errs.Invalid, "se necesita la ruta absoluta del ejecutable, no %q", o.Binary)
	}
	switch goos {
	case "linux":
		return systemd{o}, nil
	case "darwin":
		return launchd{o}, nil
	case "windows":
		return runKey{o}, nil
	}
	return nil, errs.Newf(errs.Invalid, "sistema %q no soportado", goos)
}

// isAbs aplica las reglas de rutas del sistema destino (C:\… en Windows).
func isAbs(goos, p string) bool {
	if goos == "windows" {
		return len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') || strings.HasPrefix(p, `\\`)
	}
	return strings.HasPrefix(p, "/")
}

func (o Options) logPath() string { return filepath.Join(o.DataDir, "daemon.log") }

func (o Options) run(ctx context.Context, rep *Report, name string, args ...string) error {
	line := name + " " + strings.Join(args, " ")
	if o.DryRun {
		rep.Changes = append(rep.Changes, line)
		return nil
	}
	if out, err := o.Run(ctx, name, args...); err != nil {
		return errs.Wrap(errs.Internal, err, line+": "+strings.TrimSpace(string(out)))
	}
	rep.Changes = append(rep.Changes, line)
	return nil
}

func (o Options) write(rep *Report, path, content string, mode os.FileMode) error {
	rep.Changes = append(rep.Changes, "escribir "+path)
	if o.DryRun {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return errs.Wrap(errs.Internal, err, "crear "+filepath.Dir(path))
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		return errs.Wrap(errs.Internal, err, "escribir "+path)
	}
	return nil
}

func (o Options) remove(rep *Report, path string) {
	if _, err := os.Stat(path); err != nil {
		return
	}
	rep.Changes = append(rep.Changes, "borrar "+path)
	if !o.DryRun {
		_ = os.Remove(path)
	}
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

// ---- Linux: systemd --user ---------------------------------------------------------

type systemd struct{ o Options }

const unitName = "posta.service"

func (s systemd) unitPath() string {
	dir := s.o.Config
	if dir == "" {
		dir = filepath.Join(s.o.Home, ".config")
	}
	return filepath.Join(dir, "systemd", "user", unitName)
}

// Unit es el contenido de la unidad de systemd.
func (s systemd) Unit() string {
	return fmt.Sprintf(`[Unit]
Description=Posta — memoria y coordinación entre agentes
After=network-online.target

[Service]
ExecStart="%s" daemon --log "%s"
Restart=on-failure
RestartSec=10

[Install]
WantedBy=default.target
`, s.o.Binary, s.o.logPath())
}

func (s systemd) Install(ctx context.Context) (Report, error) {
	var rep Report
	if err := s.o.write(&rep, s.unitPath(), s.Unit(), 0o644); err != nil {
		return rep, err
	}
	if err := s.o.run(ctx, &rep, "systemctl", "--user", "daemon-reload"); err != nil {
		return rep, err
	}
	// restart además de enable --now: si ya estaba en marcha, usa el binario nuevo.
	if err := s.o.run(ctx, &rep, "systemctl", "--user", "enable", unitName); err != nil {
		return rep, err
	}
	return rep, s.o.run(ctx, &rep, "systemctl", "--user", "restart", unitName)
}

func (s systemd) Uninstall(ctx context.Context) (Report, error) {
	var rep Report
	if exists(s.unitPath()) || s.o.DryRun {
		_ = s.o.run(ctx, &rep, "systemctl", "--user", "disable", "--now", unitName)
	}
	s.o.remove(&rep, s.unitPath())
	return rep, s.o.run(ctx, &rep, "systemctl", "--user", "daemon-reload")
}

func (s systemd) Installed(context.Context) (bool, error) { return exists(s.unitPath()), nil }

// ---- macOS: LaunchAgent -------------------------------------------------------------

type launchd struct{ o Options }

func (l launchd) plistPath() string {
	return filepath.Join(l.o.Home, "Library", "LaunchAgents", Label+".plist")
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

// Plist es el contenido del LaunchAgent.
func (l launchd) Plist() string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key>
  <array>
    <string>%s</string>
    <string>daemon</string>
    <string>--log</string>
    <string>%s</string>
  </array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
  <key>ThrottleInterval</key><integer>10</integer>
</dict>
</plist>
`, Label, xmlEscape(l.o.Binary), xmlEscape(l.o.logPath()))
}

func (l launchd) domain() string { return "gui/" + l.o.UID }

func (l launchd) Install(ctx context.Context) (Report, error) {
	var rep Report
	if l.o.UID == "" {
		return rep, errs.New(errs.Invalid, "falta el id de usuario para launchd")
	}
	if err := l.o.write(&rep, l.plistPath(), l.Plist(), 0o644); err != nil {
		return rep, err
	}
	_ = l.o.run(ctx, &rep, "launchctl", "bootout", l.domain()+"/"+Label) // si ya estaba cargado
	return rep, l.o.run(ctx, &rep, "launchctl", "bootstrap", l.domain(), l.plistPath())
}

func (l launchd) Uninstall(ctx context.Context) (Report, error) {
	var rep Report
	if l.o.UID != "" {
		_ = l.o.run(ctx, &rep, "launchctl", "bootout", l.domain()+"/"+Label)
	}
	l.o.remove(&rep, l.plistPath())
	return rep, nil
}

func (l launchd) Installed(context.Context) (bool, error) { return exists(l.plistPath()), nil }

// ---- Windows: HKCU\...\Run + script sin ventana --------------------------------------

type runKey struct{ o Options }

const runKeyPath = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`

// RunValueName es el nombre del valor en la clave Run.
const RunValueName = "Posta"

func (w runKey) scriptPath() string { return filepath.Join(w.o.DataDir, "posta-daemon.vbs") }

// Script lanza el servicio sin ventana y lo relanza si termina (por ejemplo,
// si Tailscale aún no estaba listo al iniciar sesión).
func (w runKey) Script() string {
	q := func(s string) string { return `""` + s + `""` }
	return fmt.Sprintf("' Posta: servicio residente sin ventana (lo crea `posta service install`).\r\n"+
		"Set sh = CreateObject(\"WScript.Shell\")\r\n"+
		"Do\r\n"+
		"  sh.Run \"%s daemon --log %s\", 0, True\r\n"+
		"  WScript.Sleep 10000\r\n"+
		"Loop\r\n", q(w.o.Binary), q(w.o.logPath()))
}

func (w runKey) command() string { return `wscript.exe "` + w.scriptPath() + `"` }

func (w runKey) Install(ctx context.Context) (Report, error) {
	var rep Report
	// Parar el supervisor y el servicio anteriores: si no, cada instalación
	// añade otro bucle que relanza el servicio (issue #68).
	_ = w.o.run(ctx, &rep, "powershell.exe", "-NoProfile", "-Command", StopScript)
	if err := w.o.write(&rep, w.scriptPath(), w.Script(), 0o600); err != nil {
		return rep, err
	}
	if err := w.o.run(ctx, &rep, "reg", "add", runKeyPath, "/v", RunValueName, "/t", "REG_SZ", "/d", w.command(), "/f"); err != nil {
		return rep, err
	}
	// Arrancar ahora, sin esperar al próximo inicio de sesión.
	rep.Changes = append(rep.Changes, "arrancar ahora: "+w.command())
	if !w.o.DryRun && w.o.Start != nil {
		if err := w.o.Start("wscript.exe", w.scriptPath()); err != nil {
			rep.Notes = append(rep.Notes, "no se pudo arrancar ahora; arrancará al iniciar sesión: "+err.Error())
		}
	}
	return rep, nil
}

func (w runKey) Uninstall(ctx context.Context) (Report, error) {
	var rep Report
	_ = w.o.run(ctx, &rep, "reg", "delete", runKeyPath, "/v", RunValueName, "/f")
	// Primero el script (si no, su bucle relanzaría el servicio) y después el servicio.
	_ = w.o.run(ctx, &rep, "powershell.exe", "-NoProfile", "-Command", StopScript)
	w.o.remove(&rep, w.scriptPath())
	return rep, nil
}

// StopScript cierra el script de Posta y el servicio que lanzó.
const StopScript = "Get-CimInstance Win32_Process -Filter \"Name='wscript.exe'\" | " +
	"Where-Object { $_.CommandLine -like '*posta-daemon.vbs*' } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force }; " +
	"Get-CimInstance Win32_Process -Filter \"Name='posta.exe'\" | " +
	"Where-Object { $_.CommandLine -like '* daemon *' } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force }"

func (w runKey) Installed(ctx context.Context) (bool, error) {
	_, err := w.o.Run(ctx, "reg", "query", runKeyPath, "/v", RunValueName)
	return err == nil, nil
}
