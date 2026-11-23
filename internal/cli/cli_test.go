package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/cli"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/mcpserver"
)

type harness struct {
	t   *testing.T
	env map[string]string
}

func newHarness(t *testing.T) *harness {
	return &harness{t: t, env: map[string]string{
		"POSTA_DATA_DIR": t.TempDir(),
		"POSTA_PROJECT":  "posta",
	}}
}

// run ejecuta la CLI en proceso y devuelve salida, errores y código.
func (h *harness) run(stdin string, args ...string) (string, string, int) {
	h.t.Helper()
	var out, errOut bytes.Buffer
	code := cli.Run(context.Background(), args, cli.IO{
		In: strings.NewReader(stdin), Out: &out, Err: &errOut,
		Getenv: func(k string) string { return h.env[k] },
		Getwd:  func() (string, error) { return h.t.TempDir(), nil },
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
