package service_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
	"github.com/AlejandroMoralBermejo/posta/internal/service"
)

var ctx = context.Background()

type recorder struct {
	calls []string
	fail  map[string]bool // orden (nombre + primer argumento) que falla
}

func (r *recorder) run(_ context.Context, name string, args ...string) ([]byte, error) {
	line := name + " " + strings.Join(args, " ")
	r.calls = append(r.calls, line)
	if len(args) > 0 && r.fail[name+" "+args[0]] {
		return []byte("no existe"), errors.New("exit status 1")
	}
	return nil, nil
}

func options(t *testing.T, rec *recorder) service.Options {
	home := t.TempDir()
	return service.Options{
		Binary:  filepath.Join(home, "bin", "posta"),
		DataDir: filepath.Join(home, "datos con espacios"),
		Home:    home,
		UID:     "501",
		Run:     rec.run,
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSystemdUserUnit(t *testing.T) {
	rec := &recorder{}
	o := options(t, rec)
	m, err := service.New("linux", o)
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := m.Installed(ctx); ok {
		t.Fatal("instalado antes de instalar")
	}
	if _, err := m.Install(ctx); err != nil {
		t.Fatal(err)
	}
	unit := read(t, filepath.Join(o.Home, ".config", "systemd", "user", "posta.service"))
	for _, want := range []string{`ExecStart="` + o.Binary + `" daemon --log "` + filepath.Join(o.DataDir, "daemon.log") + `"`, "Restart=on-failure", "WantedBy=default.target"} {
		if !strings.Contains(unit, want) {
			t.Errorf("la unidad no contiene %q:\n%s", want, unit)
		}
	}
	want := "[systemctl --user daemon-reload systemctl --user enable posta.service systemctl --user restart posta.service]"
	if got := "[" + strings.Join(rec.calls, " ") + "]"; got != want {
		t.Fatalf("órdenes = %s", got)
	}
	if ok, _ := m.Installed(ctx); !ok {
		t.Fatal("no figura como instalado")
	}
	rec.calls = nil
	if _, err := m.Uninstall(ctx); err != nil {
		t.Fatal(err)
	}
	if ok, _ := m.Installed(ctx); ok || !strings.Contains(strings.Join(rec.calls, "|"), "disable --now posta.service") {
		t.Fatalf("desinstalación incompleta: %v", rec.calls)
	}
}

func TestLaunchAgent(t *testing.T) {
	rec := &recorder{fail: map[string]bool{"launchctl bootout": true}} // no estaba cargado: no es un error
	o := options(t, rec)
	o.Binary = filepath.Join(o.Home, "bin", "po&sta")
	m, _ := service.New("darwin", o)
	if _, err := m.Install(ctx); err != nil {
		t.Fatal(err)
	}
	plist := read(t, filepath.Join(o.Home, "Library", "LaunchAgents", service.Label+".plist"))
	for _, want := range []string{"<string>" + filepath.Join(o.Home, "bin", "po&amp;sta") + "</string>", "<string>daemon</string>", "<key>RunAtLoad</key><true/>", "<key>SuccessfulExit</key><false/>"} {
		if !strings.Contains(plist, want) {
			t.Errorf("el plist no contiene %q", want)
		}
	}
	if last := rec.calls[len(rec.calls)-1]; last != "launchctl bootstrap gui/501 "+filepath.Join(o.Home, "Library", "LaunchAgents", service.Label+".plist") {
		t.Fatalf("última orden = %s", last)
	}
	o.UID = ""
	m, _ = service.New("darwin", o)
	_, err := m.Install(ctx)
	errstest.AssertCode(t, err, errs.Invalid)
}

func TestWindowsRunKey(t *testing.T) {
	rec := &recorder{}
	o := options(t, rec)
	o.Binary = `C:\Users\aleja\AppData\Local\posta\bin\posta.exe`
	o.DataDir = filepath.Join(o.Home, "posta")
	var started []string
	o.Start = func(name string, args ...string) error {
		started = append(started, name+" "+strings.Join(args, " "))
		return nil
	}
	m, _ := service.New("windows", o)
	if _, err := m.Install(ctx); err != nil {
		t.Fatal(err)
	}
	script := read(t, filepath.Join(o.DataDir, "posta-daemon.vbs"))
	for _, want := range []string{`""C:\Users\aleja\AppData\Local\posta\bin\posta.exe"" daemon --log`, ", 0, True", "Loop"} {
		if !strings.Contains(script, want) {
			t.Errorf("el script no contiene %q:\n%s", want, script)
		}
	}
	if !strings.Contains(rec.calls[0], "posta-daemon.vbs") || !strings.Contains(rec.calls[0], "Stop-Process") {
		t.Fatalf("la instalación debe parar antes el supervisor anterior: %v", rec.calls)
	}
	reg := rec.calls[1]
	if !strings.HasPrefix(reg, `reg add HKCU\Software\Microsoft\Windows\CurrentVersion\Run /v Posta /t REG_SZ /d wscript.exe "`) {
		t.Fatalf("registro = %s", reg)
	}
	if len(started) != 1 || !strings.HasPrefix(started[0], "wscript.exe ") {
		t.Fatalf("no arrancó ahora: %v", started)
	}
	rec.calls = nil
	_, _ = m.Uninstall(ctx)
	if !strings.Contains(rec.calls[1], "posta-daemon.vbs") || !strings.HasPrefix(rec.calls[0], "reg delete") {
		t.Fatalf("desinstalación: %v", rec.calls)
	}
}

func TestDryRunTouchesNothing(t *testing.T) {
	rec := &recorder{}
	o := options(t, rec)
	o.DryRun = true
	for _, goos := range []string{"linux", "darwin", "windows"} {
		o := o
		if goos == "windows" {
			o.Binary = `C:\posta\posta.exe`
		}
		m, err := service.New(goos, o)
		if err != nil {
			t.Fatalf("%s: %v", goos, err)
		}
		rep, err := m.Install(ctx)
		if err != nil || len(rep.Changes) == 0 {
			t.Fatalf("%s dry-run: %+v %v", goos, rep, err)
		}
	}
	if len(rec.calls) != 0 {
		t.Fatalf("el dry-run ejecutó órdenes: %v", rec.calls)
	}
	if entries, _ := os.ReadDir(o.Home); len(entries) != 0 {
		t.Fatalf("el dry-run escribió archivos: %v", entries)
	}
}

func TestInvalidOptions(t *testing.T) {
	_, err := service.New("linux", service.Options{Binary: "posta"})
	errstest.AssertCode(t, err, errs.Invalid)
	_, err = service.New("windows", service.Options{Binary: `posta.exe`})
	errstest.AssertCode(t, err, errs.Invalid)
	if _, err := service.New("windows", service.Options{Binary: `C:\x\posta.exe`}); err != nil {
		t.Fatalf("ruta absoluta de Windows rechazada: %v", err)
	}
	_, err = service.New("plan9", service.Options{Binary: "/x/posta"})
	errstest.AssertCode(t, err, errs.Invalid)
}
