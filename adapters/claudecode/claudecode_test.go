package claudecode_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AlejandroMoralBermejo/posta/adapters/claudecode"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/events"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/memory"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/agent"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage/storagefake"
)

var ctx = context.Background()

// fakeRegistrar registra las llamadas a `claude mcp`.
type fakeRegistrar struct {
	calls   []string
	missing bool // Remove falla, como cuando el servidor no estaba registrado
}

func (f *fakeRegistrar) Add(_ context.Context, name, binary string) error {
	f.calls = append(f.calls, "add "+name+" "+binary)
	return nil
}

func (f *fakeRegistrar) Remove(_ context.Context, name string) error {
	f.calls = append(f.calls, "remove "+name)
	if f.missing {
		return errors.New("no existe")
	}
	return nil
}

func installer(dir string, reg *fakeRegistrar) (claudecode.Installer, agent.InstallOptions) {
	i := claudecode.Installer{
		Registrar: reg,
		Getenv:    func(string) string { return "" },
		Now:       func() time.Time { return time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC) },
	}
	bin := filepath.Join(dir, "bin", "posta")
	return i, agent.InstallOptions{Binary: bin, ConfigDir: dir}
}

func readSettings(t *testing.T, dir string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func commands(settings map[string]any, event string) []string {
	var out []string
	hooks, _ := settings["hooks"].(map[string]any)
	groups, _ := hooks[event].([]any)
	for _, g := range groups {
		for _, h := range g.(map[string]any)["hooks"].([]any) {
			out = append(out, h.(map[string]any)["command"].(string))
		}
	}
	return out
}

func backups(t *testing.T, dir string) int {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(dir, "settings.json.posta-backup-*"))
	return len(m)
}

func TestInstallIsIdempotentAndPreservesOtherSettings(t *testing.T) {
	dir := t.TempDir()
	existing := `{"theme":"dark","hooks":{"SessionStart":[{"matcher":"startup","hooks":[{"type":"command","command":"engram-hook start"}]}],"Stop":[{"hooks":[{"type":"command","command":"otro"}]}]}}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}
	reg := &fakeRegistrar{missing: true}
	inst, opts := installer(dir, reg)

	if _, err := inst.Install(ctx, opts); err != nil {
		t.Fatal(err)
	}
	s := readSettings(t, dir)
	// El hook Stop ajeno se conserva (Posta añade el suyo detrás).
	if stop := commands(s, "Stop"); s["theme"] != "dark" || len(stop) != 2 || stop[0] != "otro" {
		t.Fatalf("se perdieron ajustes ajenos: %v", s)
	}
	start := commands(s, "SessionStart")
	if len(start) != 2 || start[0] != "engram-hook start" || start[1] != claudecode.HookCommand(opts.Binary, "session-start") {
		t.Fatalf("SessionStart = %v", start)
	}
	if end := commands(s, "SessionEnd"); len(end) != 1 {
		t.Fatalf("SessionEnd = %v", end)
	}
	if backups(t, dir) != 1 {
		t.Fatal("falta la copia de seguridad")
	}
	if fmt.Sprint(reg.calls) != fmt.Sprintf("[remove posta add posta %s]", opts.Binary) {
		t.Fatalf("llamadas a claude mcp: %v", reg.calls)
	}

	// Segunda instalación: no duplica hooks ni crea otra copia.
	rep, err := inst.Install(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := commands(readSettings(t, dir), "SessionStart"); len(got) != 2 {
		t.Fatalf("hooks duplicados: %v", got)
	}
	if backups(t, dir) != 1 || !strings.Contains(fmt.Sprint(rep.Notes), "sin cambios") {
		t.Fatalf("la reinstalación modificó el archivo: %+v", rep)
	}
}

func TestUninstallRemovesOnlyPostaHooks(t *testing.T) {
	dir := t.TempDir()
	existing := `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"engram-hook start"}]}]}}`
	_ = os.WriteFile(filepath.Join(dir, "settings.json"), []byte(existing), 0o600)
	reg := &fakeRegistrar{}
	inst, opts := installer(dir, reg)
	if _, err := inst.Install(ctx, opts); err != nil {
		t.Fatal(err)
	}
	if _, err := inst.Uninstall(ctx, opts); err != nil {
		t.Fatal(err)
	}
	s := readSettings(t, dir)
	if got := commands(s, "SessionStart"); fmt.Sprint(got) != "[engram-hook start]" {
		t.Fatalf("SessionStart tras desinstalar = %v", got)
	}
	if _, ok := s["hooks"].(map[string]any)["SessionEnd"]; ok {
		t.Fatal("quedó un SessionEnd vacío")
	}
	if reg.calls[len(reg.calls)-1] != "remove posta" {
		t.Fatalf("no se quitó el servidor MCP: %v", reg.calls)
	}
}

func TestInstallOnMissingSettingsCreatesFileWithoutBackup(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nuevo")
	inst, opts := installer(dir, &fakeRegistrar{})
	if _, err := inst.Install(ctx, opts); err != nil {
		t.Fatal(err)
	}
	if len(commands(readSettings(t, dir), "SessionStart")) != 1 || backups(t, dir) != 0 {
		t.Fatal("instalación desde cero incorrecta")
	}
}

func TestDryRunChangesNothing(t *testing.T) {
	dir := t.TempDir()
	reg := &fakeRegistrar{}
	inst, opts := installer(dir, reg)
	opts.DryRun = true
	rep, err := inst.Install(ctx, opts)
	if err != nil || len(rep.Changes) != 3 { // settings, comando /confiar, MCP
		t.Fatalf("dry-run: %+v %v", rep, err)
	}
	_, errCmd := os.Stat(filepath.Join(dir, "commands", "confiar.md"))
	if _, err := os.Stat(filepath.Join(dir, "settings.json")); !os.IsNotExist(err) || !os.IsNotExist(errCmd) || len(reg.calls) != 0 {
		t.Fatal("dry-run modificó algo")
	}
}

func TestInvalidInputsAreRejected(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "settings.json"), []byte("{roto"), 0o600)
	inst, opts := installer(dir, &fakeRegistrar{})
	_, err := inst.Install(ctx, opts)
	errstest.AssertCode(t, err, errs.Invalid)
	if b, _ := os.ReadFile(filepath.Join(dir, "settings.json")); string(b) != "{roto" {
		t.Fatal("se modificó un settings.json inválido")
	}
	opts.Binary = "posta"
	_, err = inst.Install(ctx, opts)
	errstest.AssertCode(t, err, errs.Invalid)
}

// Issue #53: en Windows, Claude Code ejecuta los hooks con Git Bash, que
// elimina las barras invertidas de una ruta sin comillas.
func TestHookCommandWorksInGitBashAndPowerShell(t *testing.T) {
	cases := map[string]string{
		`C:\Users\aleja\AppData\Local\posta\bin\posta.exe`: `C:/Users/aleja/AppData/Local/posta/bin/posta.exe hook claudecode session-start`,
		`C:\Program Files\posta\posta.exe`:                 `"C:/Program Files/posta/posta.exe" hook claudecode session-start`,
		`/home/alejandro/.local/bin/posta`:                 `/home/alejandro/.local/bin/posta hook claudecode session-start`,
		`/Users/ana/mis cosas/posta`:                       `"/Users/ana/mis cosas/posta" hook claudecode session-start`,
	}
	for bin, want := range cases {
		got := claudecode.HookCommand(bin, "session-start")
		if got != want {
			t.Errorf("HookCommand(%q) = %s, se esperaba %s", bin, got, want)
		}
		if strings.Contains(got, `\`) {
			t.Errorf("HookCommand(%q) conserva barras invertidas, que Git Bash eliminaría: %s", bin, got)
		}
	}
}

func TestSessionHooks(t *testing.T) {
	svc := memory.New(storagefake.New(nil), events.NewBus(nil))
	_, _ = svc.Save(ctx, storage.NewObservation{Title: "Cómo compilar", Content: "make", Project: "posta"})
	_, _ = svc.SessionSummary(ctx, "", "posta", "## Objetivo\nterminar M2")

	in, err := claudecode.ParseHookInput(strings.NewReader(`{"session_id":"abc","cwd":"/x","hook_event_name":"SessionStart","source":"startup"}`))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := claudecode.SessionStart(ctx, svc, in, "posta", "", &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"«posta»", "terminar M2", "Cómo compilar"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("el contexto no incluye %q:\n%s", want, out.String())
		}
	}
	// resume / compact: la sesión ya existe y no es un error.
	if err := claudecode.SessionStart(ctx, svc, in, "posta", "", &bytes.Buffer{}); err != nil {
		t.Fatalf("segundo SessionStart: %v", err)
	}
	if err := claudecode.SessionEnd(ctx, svc, in); err != nil {
		t.Fatal(err)
	}
	if err := claudecode.SessionEnd(ctx, svc, in); err != nil {
		t.Fatalf("SessionEnd repetido debe ser inocuo: %v", err)
	}
	if err := claudecode.SessionEnd(ctx, svc, claudecode.HookInput{SessionID: "desconocida"}); err != nil {
		t.Fatalf("SessionEnd de sesión desconocida debe ser inocuo: %v", err)
	}
	_, err = claudecode.ParseHookInput(strings.NewReader(`{"cwd":"/x"}`))
	errstest.AssertCode(t, err, errs.Invalid)
}

func writeTranscript(t *testing.T, lines ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "sesion.jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestTranscriptNamePrefersUserTitle(t *testing.T) {
	long := `{"type":"assistant","message":"` + strings.Repeat("x", 200000) + ` title"}`
	p := writeTranscript(t,
		`{"type":"ai-title","aiTitle":"Primer título","sessionId":"s"}`,
		long,
		`{"type":"ai-title","aiTitle":"Engram compartido entre dispositivos","sessionId":"s"}`)
	if got := claudecode.TranscriptName(p); got != "Engram compartido entre dispositivos" {
		t.Fatalf("título = %q", got)
	}
	p = writeTranscript(t,
		`{"type":"custom-title","customTitle":"Mi nombre","sessionId":"s"}`,
		`{"type":"ai-title","aiTitle":"Generado después","sessionId":"s"}`)
	if got := claudecode.TranscriptName(p); got != "Mi nombre" {
		t.Fatalf("el nombre puesto por el usuario debe ganar: %q", got)
	}
	if claudecode.TranscriptName(filepath.Join(t.TempDir(), "no")) != "" {
		t.Fatal("un registro inexistente debe dar nombre vacío")
	}
}

func TestSessionsRegistry(t *testing.T) {
	s, err := claudecode.OpenSessions(filepath.Join(t.TempDir(), "claudecode.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	p := writeTranscript(t, `{"type":"ai-title","aiTitle":"Sesión A","sessionId":"a"}`)
	if err := s.Record(ctx, claudecode.HookInput{SessionID: "a", TranscriptPath: p}); err != nil {
		t.Fatal(err)
	}
	if got := s.Name(ctx, "a"); got != "Sesión A" {
		t.Fatalf("Name = %q", got)
	}
	if s.Name(ctx, "desconocida") != "" {
		t.Fatal("sesión desconocida debe dar nombre vacío")
	}
}

func TestResolveSessionByIDPrefixOrName(t *testing.T) {
	s, err := claudecode.OpenSessions(filepath.Join(t.TempDir(), "claudecode.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	record := func(id, title string) {
		p := writeTranscript(t, `{"type":"ai-title","aiTitle":"`+title+`","sessionId":"`+id+`"}`)
		if err := s.Record(ctx, claudecode.HookInput{SessionID: id, TranscriptPath: p}); err != nil {
			t.Fatal(err)
		}
	}
	record("aaaaaaaa-1111", "Contexto de Posta")
	record("bbbbbbbb-2222", "Otra tarea")
	record("cccccccc-3333", "Contexto de Posta") // mismo nombre, más reciente

	cases := map[string]string{
		"aaaaaaaa-1111":     "aaaaaaaa-1111",
		"BBBBBBBB":          "bbbbbbbb-2222",
		"contexto de posta": "cccccccc-3333",
		"aaaa":              "",
		"Nadie":             "",
		"":                  "",
	}
	for addr, want := range cases {
		if got := s.Resolve(ctx, addr); got != want {
			t.Errorf("Resolve(%q) = %q, se esperaba %q", addr, got, want)
		}
	}
}
