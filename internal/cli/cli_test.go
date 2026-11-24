package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/AlejandroMoralBermejo/posta/internal/auth"
	"github.com/AlejandroMoralBermejo/posta/internal/cli"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport/transportfake"
	"github.com/AlejandroMoralBermejo/posta/internal/mcpserver"
	"github.com/AlejandroMoralBermejo/posta/internal/service"
	"github.com/AlejandroMoralBermejo/posta/plugins/inbox"
)

type harness struct {
	password string // lo que «escribe» el humano cuando se le pide la contraseña
	t        *testing.T
	env      map[string]string
	reg      *recRegistrar
	bin      string
	net      transport.Transport
	svc      *fakeManager
	svcOpts  service.Options
}

type fakeManager struct{ installed bool }

func (f *fakeManager) Install(context.Context) (service.Report, error) {
	f.installed = true
	return service.Report{Changes: []string{"instalar"}}, nil
}
func (f *fakeManager) Uninstall(context.Context) (service.Report, error) {
	f.installed = false
	return service.Report{Changes: []string{"desinstalar"}}, nil
}
func (f *fakeManager) Installed(context.Context) (bool, error) { return f.installed, nil }

type recRegistrar struct{ calls []string }

func (r *recRegistrar) Add(_ context.Context, name, bin string) error {
	r.calls = append(r.calls, "add "+name+" "+bin)
	return nil
}
func (r *recRegistrar) Remove(_ context.Context, name string) error {
	r.calls = append(r.calls, "remove "+name)
	return nil
}

// testPassword es la contraseña de Posta de los dispositivos de prueba.
const testPassword = "contraseña-de-prueba"

func newHarness(t *testing.T) *harness {
	h := &harness{t: t, reg: &recRegistrar{}, bin: t.TempDir(), svc: &fakeManager{}, password: testPassword, env: map[string]string{
		"POSTA_DATA_DIR":        t.TempDir(),
		"POSTA_PROJECT":         "posta",
		"POSTA_AUTH_FAIL_DELAY": "0s",
	}}
	if err := auth.Set(filepath.Join(h.env["POSTA_DATA_DIR"], auth.FileName), testPassword); err != nil {
		t.Fatal(err)
	}
	return h
}

// run ejecuta la CLI en proceso y devuelve salida, errores y código.
func (h *harness) run(stdin string, args ...string) (string, string, int) {
	h.t.Helper()
	var out, errOut bytes.Buffer
	code := cli.Run(context.Background(), args, cli.IO{
		In: strings.NewReader(stdin), Out: &out, Err: &errOut,
		Getenv:     func(k string) string { return h.env[k] },
		Getwd:      func() (string, error) { return h.t.TempDir(), nil },
		Executable: func() (string, error) { return filepath.Join(h.bin, "posta"), nil },
		Registrar:  h.reg,
		Network:    func(int) transport.Transport { return h.net },
		BootID:     func() (string, error) { return "boot-test", nil },
		Service: func(o service.Options) (service.Manager, error) {
			h.svcOpts = o
			return h.svc, nil
		},
		Password: func(string) (string, error) {
			if h.password == "" {
				return "", errs.New(errs.AuthRequired, "sin terminal")
			}
			return h.password, nil
		},
	})
	return out.String(), errOut.String(), code
}

func (h *harness) json(v any, args ...string) {
	h.t.Helper()
	out, stderr, code := h.run("", append(args, "--json")...)
	if code != 0 {
		h.t.Fatalf("%v: código %d: %s", args, code, stderr)
	}
	if err := json.Unmarshal([]byte(out), v); err != nil {
		h.t.Fatalf("%v: salida no es JSON: %v\n%s", args, err, out)
	}
}

func TestSaveSearchGetUpdateFromCLI(t *testing.T) {
	h := newHarness(t)
	var saved mcpserver.Observation
	h.json(&saved, "mem", "save", "--title", "Compilar en Windows", "--content", "make cross", "--type", "config", "--topic", "build/windows")
	if saved.ID == 0 || saved.Project != "posta" || saved.Type != "config" {
		t.Fatalf("save: %+v", saved)
	}

	var found mcpserver.SearchOut
	h.json(&found, "mem", "search", "windows", "--limit", "5")
	if len(found.Results) != 1 || found.Results[0].ID != saved.ID {
		t.Fatalf("search: %+v", found)
	}

	// --content - lee de la entrada estándar.
	out, stderr, code := h.run("contenido desde stdin", "mem", "update", "1", "--content", "-")
	if code != 0 || !strings.Contains(out, "revisión 2") {
		t.Fatalf("update: %d %q %q", code, out, stderr)
	}
	var got mcpserver.Observation
	h.json(&got, "mem", "get", "1")
	if got.Content != "contenido desde stdin" || got.Revision != 2 {
		t.Fatalf("get: %+v", got)
	}
}

func TestSessionSummaryAndContextFromCLI(t *testing.T) {
	h := newHarness(t)
	id, _, code := h.run("", "session", "start", "--agent", "claude-code")
	id = strings.TrimSpace(id)
	if code != 0 || id == "" {
		t.Fatalf("session start: %d %q", code, id)
	}
	if _, stderr, code := h.run("## Objetivo\nprobar", "session", "summary", "--session", id, "--content", "-"); code != 0 {
		t.Fatalf("session summary: %s", stderr)
	}
	var c mcpserver.ContextOut
	h.json(&c, "mem", "context")
	if len(c.Summaries) != 1 || !strings.Contains(c.Summaries[0].Content, "probar") {
		t.Fatalf("context: %+v", c)
	}
	_, _, code = h.run("", "session", "end", id)
	if code != errs.ExitConflict {
		t.Fatalf("cerrar sesión ya cerrada: código %d, se esperaba %d", code, errs.ExitConflict)
	}
}

func TestExitCodes(t *testing.T) {
	h := newHarness(t)
	cases := []struct {
		args []string
		want int
	}{
		{[]string{"version"}, errs.ExitOK},
		{[]string{}, errs.ExitUsage},
		{[]string{"nada"}, errs.ExitUsage},
		{[]string{"mem", "get"}, errs.ExitUsage},
		{[]string{"mem", "get", "abc"}, errs.ExitUsage},
		{[]string{"mem", "get", "999"}, errs.ExitNotFound},
		{[]string{"mem", "save", "--title", "", "--content", "c"}, errs.ExitInvalid},
		{[]string{"mem", "update", "1", "--title", "x"}, errs.ExitNotFound},
	}
	for _, tc := range cases {
		if _, stderr, code := h.run("", tc.args...); code != tc.want {
			t.Errorf("%v: código %d, se esperaba %d (%s)", tc.args, code, tc.want, stderr)
		}
	}
}

func TestDataDirResolution(t *testing.T) {
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	cases := []struct {
		goos string
		get  func(string) string
		want string
	}{
		{"linux", env("POSTA_DATA_DIR", "/x", "HOME", "/h"), "/x"},
		{"linux", env("XDG_DATA_HOME", "/xdg", "HOME", "/h"), filepath.Join("/xdg", "posta")},
		{"linux", env("HOME", "/h"), filepath.Join("/h", ".local", "share", "posta")},
		{"darwin", env("HOME", "/Users/a"), filepath.Join("/Users/a", "Library", "Application Support", "posta")},
		{"windows", env("LOCALAPPDATA", `C:\L`), filepath.Join(`C:\L`, "posta")},
	}
	for _, tc := range cases {
		got, err := cli.DataDir(tc.goos, tc.get)
		if err != nil || got != tc.want {
			t.Errorf("%s: %q, %v; se esperaba %q", tc.goos, got, err, tc.want)
		}
	}
	if _, err := cli.DataDir("linux", env()); err == nil {
		t.Error("sin HOME ni POSTA_DATA_DIR debe fallar")
	}
}

func TestProjectName(t *testing.T) {
	cases := map[string]string{
		"https://github.com/AlejandroMoralBermejo/posta.git\n": "posta",
		"git@github.com:hagalink/haga-harness.git":             "haga-harness",
		"/home/a/Personal/proyectos/Engram-mejorado":           "engram-mejorado",
		`C:\Users\a\proyectos\Turing`:                          "turing",
		"Posta":                                                "posta",
	}
	for in, want := range cases {
		if got := cli.ProjectName(in); got != want {
			t.Errorf("ProjectName(%q) = %q, se esperaba %q", in, got, want)
		}
	}
}

func TestInstallAndHooksFromCLI(t *testing.T) {
	h := newHarness(t)
	cfg := t.TempDir()
	out, stderr, code := h.run("", "install", "claudecode", "--config-dir", cfg)
	if code != 0 || !strings.Contains(out, "hooks de sesión") || len(h.reg.calls) != 2 {
		t.Fatalf("install: %d %q %q %v", code, out, stderr, h.reg.calls)
	}
	settings, _ := os.ReadFile(filepath.Join(cfg, "settings.json"))
	if !strings.Contains(string(settings), "hook claudecode session-start") {
		t.Fatalf("settings.json sin el hook:\n%s", settings)
	}

	// SessionStart: devuelve contexto aunque el proyecto esté vacío.
	payload := `{"session_id":"s-123","cwd":"/tmp","hook_event_name":"SessionStart","source":"startup"}`
	out, stderr, code = h.run(payload, "hook", "claudecode", "session-start")
	if code != 0 || !strings.Contains(out, "«posta»") || stderr != "" {
		t.Fatalf("hook session-start: %d %q %q", code, out, stderr)
	}
	_, _, code = h.run(`{"session_id":"s-123"}`, "hook", "claudecode", "session-end")
	if code != 0 {
		t.Fatalf("hook session-end: %d", code)
	}
	// Un hook con entrada inválida no rompe la sesión del agente: código 0 y aviso en stderr.
	_, stderr, code = h.run("basura", "hook", "claudecode", "session-start")
	if code != 0 || !strings.Contains(stderr, "invalid_input") {
		t.Fatalf("hook inválido: %d %q", code, stderr)
	}
	if _, _, code := h.run("", "install", "codex"); code != errs.ExitUsage {
		t.Fatalf("agente desconocido: código %d", code)
	}
}

func TestDataFileIsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permisos POSIX; en Windows rige la ACL del perfil del usuario")
	}
	h := newHarness(t)
	if _, stderr, code := h.run("", "mem", "save", "--title", "t", "--content", "c"); code != 0 {
		t.Fatal(stderr)
	}
	info, err := os.Stat(filepath.Join(h.env["POSTA_DATA_DIR"], "posta.db"))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("permisos de posta.db = %o, se esperaba 600", perm)
	}
}

func TestProjectRenameFromCLI(t *testing.T) {
	h := newHarness(t)
	h.env["POSTA_PROJECT"] = "engram-mejorado"
	if _, stderr, code := h.run("", "mem", "save", "--title", "vieja", "--content", "c"); code != 0 {
		t.Fatal(stderr)
	}
	out, stderr, code := h.run("", "project", "rename", "Engram-mejorado", "posta")
	if code != 0 || !strings.Contains(out, "1 memorias") {
		t.Fatalf("rename: %d %q %q", code, out, stderr)
	}
	h.env["POSTA_PROJECT"] = "posta"
	var found mcpserver.SearchOut
	h.json(&found, "mem", "search", "vieja")
	if len(found.Results) != 1 {
		t.Fatalf("la memoria no está en el proyecto nuevo: %+v", found)
	}
	if _, _, code := h.run("", "project", "rename", "solo-uno"); code != errs.ExitUsage {
		t.Fatalf("rename sin destino: código %d", code)
	}
	if _, _, code := h.run("", "project", "rename", "a", "A"); code != errs.ExitInvalid {
		t.Fatalf("rename al mismo nombre: código %d", code)
	}
}

func TestNetStatusAndPingFromCLI(t *testing.T) {
	n := transportfake.NewNetwork()
	me := n.Join(transport.Peer{ID: "n1", Name: "alejandro-portatil", User: "ana@example.com", Addr: "100.64.0.1"})
	pc := n.Join(transport.Peer{ID: "n2", Name: "pc", User: "ana@example.com", Addr: "100.64.0.2"})

	// El "pc" atiende pings con el mismo comando que se usaría en Windows.
	server := newHarness(t)
	server.net = pc
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		var log lockedBuffer // la red simulada ejecuta los handlers en el goroutine de quien envía
		dataDir := t.TempDir()
		cli.Run(ctx, []string{"net", "serve"}, cli.IO{In: strings.NewReader(""), Out: &log, Err: &log,
			Getenv: func(k string) string {
				if k == "POSTA_DATA_DIR" {
					return dataDir
				}
				return ""
			}, Getwd: os.Getwd,
			Network: func(int) transport.Transport { return pc },
			BootID:  func() (string, error) { return "boot-pc", nil }})
		close(done)
	}()
	defer func() { cancel(); <-done }()
	waitServing(t, n, "n2", done)

	h := newHarness(t)
	h.net = me
	out, stderr, code := h.run("", "net", "status")
	if code != 0 || !strings.Contains(out, "alejandro-portatil") || !strings.Contains(out, "pc") {
		t.Fatalf("net status: %d %q %q", code, out, stderr)
	}
	out, stderr, code = h.run("", "net", "ping", "PC")
	if code != 0 || !strings.Contains(out, "pc responde") || !strings.Contains(out, "Te ve como: alejandro-portatil") {
		t.Fatalf("net ping: %d %q %q", code, out, stderr)
	}
	if _, _, code := h.run("", "net", "ping", "nadie"); code != errs.ExitNotFound {
		t.Fatalf("ping a dispositivo inexistente: código %d", code)
	}
	n.SetDown(true)
	if _, _, code := h.run("", "net", "status"); code != errs.ExitUnavailable {
		t.Fatalf("red caída: código %d, se esperaba %d", code, errs.ExitUnavailable)
	}
}

func TestPeersPairingFromCLI(t *testing.T) {
	n := transportfake.NewNetwork()
	me := n.Join(transport.Peer{ID: "n1", Name: "alejandro-portatil", User: "ana@example.com", Addr: "100.64.0.1"})
	pc := n.Join(transport.Peer{ID: "n2", Name: "pc", User: "ana@example.com", Addr: "100.64.0.2"})

	// "pc" atiende con `posta net serve`, con sus propios datos.
	pcEnv := map[string]string{"POSTA_DATA_DIR": t.TempDir(), "POSTA_AUTH_FAIL_DELAY": "0s"}
	if err := auth.Set(filepath.Join(pcEnv["POSTA_DATA_DIR"], auth.FileName), testPassword); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	pcIO := func(stdin string, out, errOut *bytes.Buffer) cli.IO {
		return cli.IO{In: strings.NewReader(stdin), Out: out, Err: errOut,
			Getenv: func(k string) string { return pcEnv[k] }, Getwd: os.Getwd,
			Network:  func(int) transport.Transport { return pc },
			BootID:   func() (string, error) { return "boot-pc", nil },
			Password: func(string) (string, error) { return testPassword, nil }}
	}
	go func() {
		var out, errOut bytes.Buffer
		cli.Run(ctx, []string{"net", "serve"}, pcIO("", &out, &errOut))
		close(done)
	}()
	defer func() { cancel(); <-done }()
	waitServing(t, n, "n2", done)

	h := newHarness(t)
	h.net = me
	out, stderr, code := h.run("", "peers", "pair", "pc")
	if code != 0 || !strings.Contains(out, "posta peers accept alejandro-portatil") {
		t.Fatalf("pair: %d %q %q", code, out, stderr)
	}

	runPC := func(args ...string) (string, int) {
		var out, errOut bytes.Buffer
		code := cli.Run(context.Background(), args, pcIO("", &out, &errOut))
		return out.String() + errOut.String(), code
	}
	if out, code := runPC("peers", "pending"); code != 0 || !strings.Contains(out, "alejandro-portatil") {
		t.Fatalf("pending en pc: %d %q", code, out)
	}
	if out, code := runPC("peers", "accept", "alejandro-portatil"); code != 0 || !strings.Contains(out, "de confianza") || !strings.Contains(out, "No se pudo avisar") {
		t.Fatalf("accept en pc: %d %q", code, out)
	}
	// Linux no escuchaba cuando pc aceptó (aún no hay servicio residente): sigue esperando…
	out, _, _ = h.run("", "peers")
	if !strings.Contains(out, "falta que acepte en pc") {
		t.Fatalf("lista en Linux antes de repetir pair: %q", out)
	}
	// …y repetir pair completa el emparejamiento.
	out, _, _ = h.run("", "peers", "pair", "pc")
	if !strings.Contains(out, "ya te había aceptado") {
		t.Fatalf("pair repetido: %q", out)
	}
	out, _, _ = h.run("", "peers")
	if !strings.Contains(out, "de confianza") || strings.Contains(out, "falta que acepte") {
		t.Fatalf("lista en Linux tras completar: %q", out)
	}
	if out, code := runPC("peers", "revoke", "alejandro-portatil"); code != 0 || !strings.Contains(out, "ya no es de confianza") {
		t.Fatalf("revoke: %d %q", code, out)
	}
	if _, code := runPC("peers", "accept", "nadie"); code != errs.ExitNotFound {
		t.Fatalf("accept de desconocido: código %d", code)
	}
	if _, _, code := h.run("", "peers", "pair"); code != errs.ExitUsage {
		t.Fatalf("pair sin nombre: código %d", code)
	}
}

// waitServing espera a que el dispositivo atienda peticiones; si el servidor
// termina antes (por un error al arrancar), falla en lugar de colgarse.
func waitServing(t *testing.T, n *transportfake.Network, id string, done <-chan struct{}) {
	t.Helper()
	for !n.Serving(id) {
		select {
		case <-done:
			t.Fatalf("el servidor de %s terminó antes de empezar a escuchar", id)
		default:
			runtime.Gosched()
		}
	}
}

func TestServiceInstallAndStatusFromCLI(t *testing.T) {
	n := transportfake.NewNetwork()
	me := n.Join(transport.Peer{ID: "n1", Name: "portatil", User: "ana@example.com", Addr: "100.64.0.1"})
	h := newHarness(t)
	h.net = me

	out, _, code := h.run("", "service", "status")
	if code != 0 || !strings.Contains(out, "no instalado") || !strings.Contains(out, "no responde") {
		t.Fatalf("status inicial: %d %q", code, out)
	}
	out, stderr, code := h.run("", "service", "install")
	if code != 0 || !h.svc.installed || !strings.Contains(out, "daemon.log") {
		t.Fatalf("install: %d %q %q", code, out, stderr)
	}
	if h.svcOpts.DataDir != h.env["POSTA_DATA_DIR"] || !filepath.IsAbs(h.svcOpts.Binary) {
		t.Fatalf("opciones del servicio: %+v", h.svcOpts)
	}

	// Con el servicio en marcha, status lo ve responder.
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		var log lockedBuffer // la red simulada ejecuta los handlers en el goroutine de quien envía
		cli.Run(ctx, []string{"daemon"}, cli.IO{In: strings.NewReader(""), Out: &log, Err: &log,
			Getenv: func(k string) string { return h.env[k] }, Getwd: os.Getwd,
			Network: func(int) transport.Transport { return me },
			BootID:  func() (string, error) { return "boot-x", nil }})
		close(done)
	}()
	defer func() { cancel(); <-done }()
	waitServing(t, n, "n1", done)
	out, _, _ = h.run("", "service", "status")
	if !strings.Contains(out, "instalado") || !strings.Contains(out, "en marcha") || !strings.Contains(out, "arranque boot-x") {
		t.Fatalf("status con servicio: %q", out)
	}
	if out, _, code := h.run("", "service", "uninstall"); code != 0 || h.svc.installed || !strings.Contains(out, "desinstalar") {
		t.Fatalf("uninstall: %d %q", code, out)
	}
}

func TestInboxDeliveryFromCLI(t *testing.T) {
	n := transportfake.NewNetwork()
	me := n.Join(transport.Peer{ID: "n1", Name: "portatil", User: "ana@example.com", Addr: "100.64.0.1"})
	pc := n.Join(transport.Peer{ID: "n2", Name: "pc", User: "ana@example.com", Addr: "100.64.0.2"})
	h := newHarness(t)
	h.net = me

	// Servicio residente del portátil.
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		var log lockedBuffer // la red simulada ejecuta los handlers en el goroutine de quien envía
		cli.Run(ctx, []string{"daemon"}, cli.IO{In: strings.NewReader(""), Out: &log, Err: &log,
			Getenv: func(k string) string { return h.env[k] }, Getwd: os.Getwd,
			Network: func(int) transport.Transport { return me },
			BootID:  func() (string, error) { return "boot-test", nil }})
		close(done)
	}()
	defer func() { cancel(); <-done }()
	waitServing(t, n, "n1", done)

	// pc aún no está emparejado: no puede entregar.
	_, _, err := inbox.Send(context.Background(), pc, "portatil", inbox.Delivery{Type: inbox.TypeMessage, Body: "hola"})
	errstest.AssertCode(t, err, errs.PeerNotTrusted)

	// Emparejar (pc pide, el portátil acepta) y entregar un traspaso.
	self, _ := pc.Resolve(context.Background(), "portatil")
	if _, err := pc.Send(context.Background(), self, transport.Request{Kind: "peers.pair_request.v1"}); err != nil {
		t.Fatal(err)
	}
	if _, _, code := h.run("", "peers", "accept", "pc"); code != 0 {
		t.Fatal("accept falló")
	}
	if _, _, err := inbox.Send(context.Background(), pc, "portatil", inbox.Delivery{Type: inbox.TypeHandoff, Title: "Compilar", Body: "estado: falla el test X", Project: "posta"}); err != nil {
		t.Fatal(err)
	}

	out, _, code := h.run("", "inbox")
	if code != 0 || !strings.Contains(out, "traspaso") || !strings.Contains(out, "de pc") || !strings.Contains(out, "•") {
		t.Fatalf("inbox: %d %q", code, out)
	}
	out, _, _ = h.run("", "inbox", "read", "1")
	if !strings.Contains(out, "<posta-externo") || !strings.Contains(out, "falla el test X") {
		t.Fatalf("inbox read: %q", out)
	}
	var found mcpserver.SearchOut
	h.json(&found, "mem", "search", "falla")
	if len(found.Results) != 1 || found.Results[0].Origin != "pc" {
		t.Fatalf("el traspaso no se encuentra en la memoria: %+v", found)
	}
	if out, _, code := h.run("", "inbox", "pin", "1"); code != 0 || !strings.Contains(out, "fijado") {
		t.Fatalf("inbox pin: %d %q", code, out)
	}
	if _, _, code := h.run("", "inbox", "read", "99"); code != errs.ExitNotFound {
		t.Fatalf("read inexistente: código %d", code)
	}
}

// device es un dispositivo simulado con su servicio residente en marcha.
type device struct {
	h   *harness
	run func(stdin string, args ...string) (string, string, int)
}

func startDevice(t *testing.T, n *transportfake.Network, p transport.Peer) device {
	t.Helper()
	node := n.Join(p)
	h := newHarness(t)
	h.net = node
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		var log lockedBuffer // la red simulada ejecuta los handlers en el goroutine de quien envía
		cli.Run(ctx, []string{"daemon"}, cli.IO{In: strings.NewReader(""), Out: &log, Err: &log,
			Getenv: func(k string) string { return h.env[k] }, Getwd: os.Getwd,
			Network: func(int) transport.Transport { return node },
			BootID:  func() (string, error) { return "boot-" + p.Name, nil }})
		close(done)
	}()
	t.Cleanup(func() { cancel(); <-done })
	waitServing(t, n, p.ID, done)
	return device{h: h, run: h.run}
}

func TestAgentsConverseThroughInbox(t *testing.T) {
	n := transportfake.NewNetwork()
	linux := startDevice(t, n, transport.Peer{ID: "n1", Name: "portatil", User: "ana@example.com", Addr: "100.64.0.1"})
	pc := startDevice(t, n, transport.Peer{ID: "n2", Name: "pc", User: "ana@example.com", Addr: "100.64.0.2"})

	// Emparejar en los dos sentidos.
	if out, _, code := linux.run("", "peers", "pair", "pc"); code != 0 {
		t.Fatalf("pair: %q", out)
	}
	if out, _, code := pc.run("", "peers", "accept", "portatil"); code != 0 {
		t.Fatalf("accept: %q", out)
	}

	// pc escucha; el portátil pregunta.
	type res struct {
		out  string
		code int
	}
	waiting := make(chan res, 1)
	go func() {
		out, _, code := pc.run("", "inbox", "wait", "--timeout", "20s", "--from", "portatil")
		waiting <- res{out, code}
	}()
	if out, stderr, code := linux.run("", "msg", "pc", "¿compila", "la", "rama", "X?", "--title", "Compilación"); code != 0 || !strings.Contains(out, "entregado") {
		t.Fatalf("msg: %d %q %q", code, out, stderr)
	}
	select {
	case r := <-waiting:
		if r.code != 0 || !strings.Contains(r.out, "Nuevo en el buzón") || !strings.Contains(r.out, "¿compila la rama X?") || !strings.Contains(r.out, "<posta-externo") {
			t.Fatalf("inbox wait: %d %q", r.code, r.out)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("inbox wait no se despertó con el mensaje")
	}

	// pc responde; el portátil lo ve con el asunto «Re:».
	if out, stderr, code := pc.run("", "inbox", "reply", "1", "Sí,", "compila"); code != 0 {
		t.Fatalf("reply: %d %q %q", code, out, stderr)
	}
	out, _, _ := linux.run("", "inbox")
	if !strings.Contains(out, "Re: Compilación") || !strings.Contains(out, "de pc") {
		t.Fatalf("el portátil no recibió la respuesta: %q", out)
	}

	// Leída la respuesta, no quedan novedades: wait termina con «tiempo agotado».
	if _, _, code := linux.run("", "inbox", "read", "1"); code != 0 {
		t.Fatal("no se pudo leer la respuesta")
	}
	if _, _, code := linux.run("", "inbox", "wait", "--timeout", "50ms"); code != errs.ExitUnavailable {
		t.Fatalf("wait sin novedades: código %d, se esperaba %d", code, errs.ExitUnavailable)
	}
	// Un dispositivo no emparejado no puede escribir.
	vps := n.Join(transport.Peer{ID: "n3", Name: "vps", User: "fran@example.com", Addr: "100.64.0.3"})
	_, _, err := inbox.Send(context.Background(), vps, "pc", inbox.Delivery{Type: inbox.TypeMessage, Body: "hola"})
	errstest.AssertCode(t, err, errs.PeerNotTrusted)
}

// El escenario del Piloto: el agente de Linux escribe a «la sesión X» de
// Windows; en Windows hay dos sesiones escuchando y solo la X lo recibe;
// se intercambian sus ids y siguen por id.
func TestSessionAddressedConversation(t *testing.T) {
	n := transportfake.NewNetwork()
	linux := startDevice(t, n, transport.Peer{ID: "n1", Name: "portatil", User: "ana@example.com", Addr: "100.64.0.1"})
	pc := startDevice(t, n, transport.Peer{ID: "n2", Name: "pc", User: "ana@example.com", Addr: "100.64.0.2"})
	if _, _, code := linux.run("", "peers", "pair", "pc"); code != 0 {
		t.Fatal("pair")
	}
	if _, _, code := pc.run("", "peers", "accept", "portatil"); code != 0 {
		t.Fatal("accept")
	}

	const linuxID, pcEngram, pcOther = "6dd9c393-6c29-43f7-aca5-03e0f3672bb5", "9a1f2b3c-0000-4000-8000-000000000001", "77777777-0000-4000-8000-000000000002"
	// Las sesiones de Claude Code se registran con su hook de inicio.
	registerSession(t, pc, pcEngram, "Engram compartido entre dispositivos")
	registerSession(t, pc, pcOther, "Otra tarea")
	registerSession(t, linux, linuxID, "Posta")

	type res struct {
		out  string
		code int
	}
	listen := func(d device, me, timeout string) chan res {
		ch := make(chan res, 1)
		go func() {
			out, _, code := d.run("", "inbox", "wait", "--me", me, "--timeout", timeout)
			ch <- res{out, code}
		}()
		return ch
	}
	engram := listen(pc, pcEngram, "20s")
	other := listen(pc, pcOther, "2s")

	if out, stderr, code := linux.run("", "msg", "pc", "Dime tu id y revisa la nueva update. Mi id es "+linuxID,
		"--to", "Engram compartido entre dispositivos", "--me", linuxID); code != 0 || !strings.Contains(out, "sesión «Engram compartido entre dispositivos»") {
		t.Fatalf("msg: %d %q %q", code, out, stderr)
	}
	select {
	case r := <-engram:
		if r.code != 0 || !strings.Contains(r.out, "revisa la nueva update") || !strings.Contains(r.out, "De la sesión: "+linuxID) {
			t.Fatalf("la sesión Engram no lo recibió: %d %q", r.code, r.out)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("la sesión Engram no se despertó")
	}
	if r := <-other; r.code != errs.ExitUnavailable {
		t.Fatalf("la otra sesión del PC recibió un mensaje que no era suyo: %d %q", r.code, r.out)
	}

	// Windows responde por id; Linux, escuchando solo lo suyo, lo recibe.
	back := listen(linux, linuxID, "20s")
	// Responde SIN --me (como hizo el agente real): Posta deduce su id.
	if out, stderr, code := pc.run("", "inbox", "reply", "1", "Tú eres "+linuxID+", yo soy "+pcEngram); code != 0 || !strings.Contains(out, "como sesión "+pcEngram) {
		t.Fatalf("reply: %d %q %q", code, out, stderr)
	}
	select {
	case r := <-back:
		if r.code != 0 || !strings.Contains(r.out, "yo soy "+pcEngram) || !strings.Contains(r.out, "Para: "+linuxID) || !strings.Contains(r.out, "De la sesión: "+pcEngram) {
			t.Fatalf("Linux no recibió la respuesta dirigida: %d %q", r.code, r.out)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Linux no se despertó con la respuesta")
	}
	// Filtros en el listado.
	if out, _, _ := pc.run("", "inbox", "--me", pcOther); !strings.Contains(out, "vacío") {
		t.Fatalf("inbox --me de la otra sesión debería estar vacío: %q", out)
	}
	if out, _, _ := pc.run("", "inbox", "--text", "update"); !strings.Contains(out, "→ Engram compartido") {
		t.Fatalf("inbox --text: %q", out)
	}
}

func TestHandoffSendAndAskBetweenDevices(t *testing.T) {
	n := transportfake.NewNetwork()
	linux := startDevice(t, n, transport.Peer{ID: "n1", Name: "portatil", User: "ana@example.com", Addr: "100.64.0.1"})
	pc := startDevice(t, n, transport.Peer{ID: "n2", Name: "pc", User: "ana@example.com", Addr: "100.64.0.2"})
	vps := startDevice(t, n, transport.Peer{ID: "n3", Name: "vps", User: "fran@example.com", Addr: "100.64.0.3"})
	if _, _, code := linux.run("", "peers", "pair", "pc"); code != 0 {
		t.Fatal("pair")
	}
	if _, _, code := pc.run("", "peers", "accept", "portatil"); code != 0 {
		t.Fatal("accept")
	}
	// En Linux hay trabajo del proyecto: memorias y un resumen de sesión.
	linux.run("", "mem", "save", "--title", "Compilar con make cross", "--content", "CGO_ENABLED=0", "--type", "config")
	if _, stderr, code := linux.run("## Objetivo\nterminar M5\n## Siguientes pasos\ncompilar en Windows", "session", "summary", "--content", "-"); code != 0 {
		t.Fatal(stderr)
	}

	// pc pide contexto: lo responde el servicio de Linux, sin agentes.
	out, stderr, code := pc.run("", "ask", "portatil")
	if code != 0 || !strings.Contains(out, "<posta-externo") || !strings.Contains(out, "compilar en Windows") {
		t.Fatalf("ask: %d %q %q", code, out, stderr)
	}
	var found mcpserver.SearchOut
	pc.h.json(&found, "mem", "search", "terminar")
	if len(found.Results) != 1 || found.Results[0].Origin != "portatil" {
		t.Fatalf("el contexto pedido no quedó como memoria buscable en pc: %+v", found)
	}
	out, _, code = pc.run("", "ask", "portatil", "--mode", "memorias", "--query", "make")
	if code != 0 || !strings.Contains(out, "Compilar con make cross") {
		t.Fatalf("ask memorias: %d %q", code, out)
	}

	// Linux envía su último resumen como traspaso (sin --content).
	if out, stderr, code := linux.run("", "send", "pc"); code != 0 || !strings.Contains(out, "Traspaso de posta entregado") {
		t.Fatalf("send: %d %q %q", code, out, stderr)
	}
	out, _, _ = pc.run("", "inbox", "--text", "terminar M5")
	if !strings.Contains(out, "Traspaso de posta") || !strings.Contains(out, "de portatil") {
		t.Fatalf("pc no recibió el traspaso: %q", out)
	}
	if out, _, code := linux.run("", "send", "pc", "--content", "Estado: falta probar en macOS", "--title", "Relevo"); code != 0 || !strings.Contains(out, "entregado") {
		t.Fatalf("send con contenido: %d %q", code, out)
	}

	// Un dispositivo no emparejado no puede pedir ni enviar.
	_, stderr, code = vps.run("", "ask", "portatil")
	if code != errs.ExitDenied || !strings.Contains(stderr, "peer.not_trusted") {
		t.Fatalf("ask desde no emparejado: %d %q", code, stderr)
	}
	if _, _, code := vps.run("", "send", "pc", "--content", "x"); code != errs.ExitDenied {
		t.Fatalf("send desde no emparejado: %d", code)
	}
	if _, _, code := pc.run("", "ask", "portatil", "--project", "vacio"); code != errs.ExitNotFound {
		t.Fatalf("ask de proyecto sin contexto: %d", code)
	}
}

// registerSession simula el hook de inicio de una sesión de Claude Code en d
// y devuelve el contexto inicial que recibe el agente.
func registerSession(t *testing.T, d device, id, title string) string {
	t.Helper()
	tr := filepath.Join(t.TempDir(), id+".jsonl")
	_ = os.WriteFile(tr, []byte(`{"type":"ai-title","aiTitle":"`+title+`","sessionId":"`+id+`"}`+"\n"), 0o600)
	payload := `{"session_id":"` + id + `","transcript_path":"` + filepath.ToSlash(tr) + `","cwd":"/tmp/proyecto","hook_event_name":"SessionStart","source":"startup"}`
	out, _, code := d.run(payload, "hook", "claudecode", "session-start")
	if code != 0 || !strings.Contains(out, "Tu id de agente (sesión): "+id) {
		t.Fatalf("hook de %s: %q", title, out)
	}
	return out
}
