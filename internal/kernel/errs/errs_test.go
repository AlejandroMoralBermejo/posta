package errs_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
)

func TestCodeSurvivesWrappingAndErrorsIs(t *testing.T) {
	cause := errors.New("disco lleno")
	err := fmt.Errorf("guardando: %w", errs.Wrap(errs.StorageFailure, cause, "insert"))

	errstest.AssertCode(t, err, errs.StorageFailure)
	if !errors.Is(err, errs.New(errs.StorageFailure, "")) {
		t.Fatal("errors.Is por código debería ser true")
	}
	if errors.Is(err, errs.New(errs.StorageNotFound, "")) {
		t.Fatal("errors.Is con otro código debería ser false")
	}
	if !errors.Is(err, cause) {
		t.Fatal("la causa debe seguir accesible con errors.Is")
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.StorageFailure {
		t.Fatal("errors.As debe devolver el *errs.Error")
	}
}

func TestErrorWithoutCodeIsInternal(t *testing.T) {
	code, ok := errs.CodeOf(errors.New("plano"))
	if ok || code != errs.Internal {
		t.Fatalf("CodeOf = %s, %v; se esperaba internal, false", code, ok)
	}
	if got := errs.ExitCode(errors.New("plano")); got != errs.ExitInternal {
		t.Fatalf("ExitCode = %d", got)
	}
}

func TestZeroCodeIsNormalizedToInternal(t *testing.T) {
	errstest.AssertCode(t, errs.New(errs.Code{}, "sin código"), errs.Internal)
}

func TestExitAndMCPMapping(t *testing.T) {
	cases := []struct {
		code errs.Code
		exit int
		mcp  int
	}{
		{errs.StorageNotFound, errs.ExitNotFound, errs.MCPNotFound},
		{errs.StorageInvalid, errs.ExitInvalid, errs.MCPInvalidParams},
		{errs.PluginVersionIncompatible, errs.ExitConflict, errs.MCPConflict},
		{errs.PluginCapabilityDenied, errs.ExitDenied, errs.MCPDenied},
		{errs.Internal, errs.ExitInternal, errs.MCPInternal},
	}
	for _, tc := range cases {
		err := errs.New(tc.code, "x")
		if got := errs.ExitCode(err); got != tc.exit {
			t.Errorf("%s: exit = %d, se esperaba %d", tc.code, got, tc.exit)
		}
		if got := errs.MCPCode(err); got != tc.mcp {
			t.Errorf("%s: mcp = %d, se esperaba %d", tc.code, got, tc.mcp)
		}
	}
	if errs.ExitCode(nil) != errs.ExitOK {
		t.Error("ExitCode(nil) debe ser 0")
	}
}

var idFormat = regexp.MustCompile(`^[a-z]+(_[a-z]+)*(\.[a-z]+(_[a-z]+)*)?$`)

func TestCatalogIsWellFormed(t *testing.T) {
	seen := map[string]bool{}
	for _, info := range errs.Catalog() {
		id := info.Code.String()
		if seen[id] {
			t.Errorf("código duplicado: %s", id)
		}
		seen[id] = true
		if !idFormat.MatchString(id) {
			t.Errorf("%s: formato inválido (esperado dominio.nombre_en_snake)", id)
		}
		if info.Description == "" || info.Exit == errs.ExitOK || info.MCP == 0 {
			t.Errorf("%s: falta descripción, código de salida o código MCP", id)
		}
		if got, ok := errs.Lookup(id); !ok || got.Code != info.Code {
			t.Errorf("%s: Lookup no lo encuentra", id)
		}
	}
}

// Cada código del catálogo está documentado en docs/errores.md, y la
// documentación no lista códigos que no existen.
func TestCatalogMatchesDocumentation(t *testing.T) {
	out, err := exec.Command("go", "env", "GOMOD").Output()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := os.ReadFile(filepath.Join(filepath.Dir(strings.TrimSpace(string(out))), "docs", "errores.md"))
	if err != nil {
		t.Fatal(err)
	}
	documented := map[string]bool{}
	for _, m := range regexp.MustCompile("(?m)^\\| `([a-z_.]+)` \\|").FindAllStringSubmatch(string(doc), -1) {
		documented[m[1]] = true
	}
	for _, info := range errs.Catalog() {
		if !documented[info.Code.String()] {
			t.Errorf("%s no está documentado en docs/errores.md", info.Code)
		}
		delete(documented, info.Code.String())
	}
	for id := range documented {
		t.Errorf("docs/errores.md documenta %s, que no existe en el catálogo", id)
	}
}
