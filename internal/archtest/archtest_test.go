package archtest

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const module = "github.com/AlejandroMoralBermejo/Engram-mejorado"

// repoRoot devuelve la raíz del módulo (donde está go.mod).
func repoRoot(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("go", "env", "GOMOD").Output()
	if err != nil {
		t.Fatalf("go env GOMOD: %v", err)
	}
	return filepath.Dir(strings.TrimSpace(string(out)))
}

func codes(vs []Violation) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = v.Code
	}
	slices.Sort(out)
	return out
}

func failOn(t *testing.T, vs []Violation) {
	t.Helper()
	for _, v := range vs {
		t.Error(v)
	}
}

// --- Reglas de importación -------------------------------------------------

func TestRepositoryRespectsImportRules(t *testing.T) {
	cmd := exec.Command("go", "list", "-json", "./...")
	cmd.Dir = repoRoot(t)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	var pkgs []Package
	dec := json.NewDecoder(strings.NewReader(string(out)))
	for {
		var p Package
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		pkgs = append(pkgs, p)
	}
	if len(pkgs) == 0 {
		t.Fatal("go list no devolvió paquetes")
	}
	failOn(t, ImportViolations(module, pkgs))
}

func TestImportRulesDetectViolations(t *testing.T) {
	m := module
	cases := []struct {
		name string
		pkg  Package
		want []string
	}{
		{"núcleo importa plugin", Package{ImportPath: m + "/internal/kernel", Imports: []string{m + "/plugins/inbox"}}, []string{CodeKernelImportsPlugin}},
		{"subpaquete del núcleo importa adaptador", Package{ImportPath: m + "/internal/kernel/ports/agent", TestImports: []string{m + "/adapters/claudecode"}}, []string{CodeKernelImportsAdapter}},
		{"plugin importa otro plugin", Package{ImportPath: m + "/plugins/handoff", Imports: []string{m + "/plugins/inbox/store"}}, []string{CodePluginImportsPlugin}},
		{"plugin importa adaptador", Package{ImportPath: m + "/plugins/inbox", XTestImports: []string{m + "/adapters/claudecode"}}, []string{CodePluginImportsAdapter}},
		{"adaptador importa plugin", Package{ImportPath: m + "/adapters/claudecode", Imports: []string{m + "/plugins/peers"}}, []string{CodeAdapterImportsPlugin}},
		{"adaptador importa otro adaptador", Package{ImportPath: m + "/adapters/codex", Imports: []string{m + "/adapters/claudecode"}}, []string{CodeAdapterImportsAdapter}},
		{"plugin importa cmd", Package{ImportPath: m + "/plugins/audit", Imports: []string{m + "/cmd/app"}}, []string{CodeImportsCmd}},
		{"plugin importa su propio subpaquete", Package{ImportPath: m + "/plugins/inbox", Imports: []string{m + "/plugins/inbox/store"}}, nil},
		{"plugin importa puertos del núcleo", Package{ImportPath: m + "/plugins/inbox", Imports: []string{m + "/internal/kernel/ports/storage"}}, nil},
		{"cmd importa todo", Package{ImportPath: m + "/cmd/app", Imports: []string{m + "/plugins/inbox", m + "/adapters/claudecode", m + "/internal/kernel"}}, nil},
		{"dependencia externa", Package{ImportPath: m + "/internal/kernel", Imports: []string{"database/sql", "modernc.org/sqlite"}}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := codes(ImportViolations(module, []Package{tc.pkg}))
			want := slices.Clone(tc.want)
			slices.Sort(want)
			if !slices.Equal(got, want) { // nil y vacío son iguales para slices.Equal
				t.Fatalf("códigos = %v, se esperaba %v", got, want)
			}
		})
	}
}

// --- Neutralidad del núcleo ------------------------------------------------

// componentNames lista los nombres de plugins y adaptadores existentes.
func componentNames(t *testing.T, root string) []string {
	t.Helper()
	var names []string
	for _, dir := range []string{"plugins", "adapters"} {
		entries, err := os.ReadDir(filepath.Join(root, dir))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.IsDir() {
				names = append(names, e.Name())
			}
		}
	}
	return names
}

func TestKernelDoesNotNameComponents(t *testing.T) {
	root := repoRoot(t)
	names := componentNames(t, root)
	if len(names) == 0 {
		t.Fatal("no se encontraron plugins ni adaptadores")
	}
	files := map[string][]byte{}
	err := filepath.WalkDir(filepath.Join(root, "internal", "kernel"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
			return err
		}
		b, err := os.ReadFile(p)
		files[p] = b
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	vs, err := NeutralityViolations(files, names)
	if err != nil {
		t.Fatal(err)
	}
	failOn(t, vs)
}

func TestNeutralityDetectsComponentNames(t *testing.T) {
	src := map[string][]byte{
		"k.go": []byte(`package kernel
// El buzón (inbox) se menciona en un comentario: permitido.
var inboxStore int
const via = "tailscale"
var clean = "memoria"
`),
	}
	vs, err := NeutralityViolations(src, []string{"inbox", "tailscale"})
	if err != nil {
		t.Fatal(err)
	}
	got := codes(vs)
	want := []string{CodeKernelNamesComponent, CodeKernelNamesComponent}
	if !slices.Equal(got, want) {
		t.Fatalf("códigos = %v, se esperaba %v (%v)", got, want, vs)
	}
}

// --- ADRs -------------------------------------------------------------------

func TestADRsAreValid(t *testing.T) {
	dir := filepath.Join(repoRoot(t), "docs", "adr")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	var index string
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case e.Name() == "README.md":
			index = string(b)
		case strings.HasSuffix(e.Name(), ".md"):
			files[e.Name()] = strings.ReplaceAll(string(b), "\r\n", "\n")
		}
	}
	if len(files) == 0 {
		t.Fatal("no hay ADRs")
	}
	failOn(t, ADRViolations(files, index))
}

func TestADRValidationDetectsErrors(t *testing.T) {
	ok := "---\nstatus: accepted\nsupersedes: null\n---\n# ADR\n"
	files := map[string]string{
		"0001-valido.md":         ok,
		"0002-reemplaza.md":      "---\nstatus: accepted\nsupersedes: 0001\n---\n",
		"0003-estado-malo.md":    "---\nstatus: aprobado\nsupersedes: null\n---\n",
		"0004-sin-front.md":      "# ADR sin front matter\n",
		"0005-reemplaza-nada.md": "---\nstatus: accepted\nsupersedes: 0099\n---\n",
		"0006-no-indexado.md":    ok,
		"Diseño Malo.md":         ok,
	}
	index := "(0001-valido.md) (0002-reemplaza.md) (0003-estado-malo.md) (0004-sin-front.md) (0005-reemplaza-nada.md)"
	got := codes(ADRViolations(files, index))
	want := []string{CodeADRBadFilename, CodeADRBadStatus, CodeADRBadSupersedes, CodeADRNoFrontMatter, CodeADRNotIndexed}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("códigos = %v, se esperaba %v", got, want)
	}
}
