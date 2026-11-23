// Package archtest impone las fronteras de la arquitectura de microkernel
// (ADR 0011, ADR 0013) y valida los ADRs. Sus comprobaciones se ejecutan
// como tests normales (`go test ./...`) en los tres sistemas operativos.
//
// Cada violación lleva un código de un catálogo cerrado; los tests
// comprueban códigos, nunca mensajes.
package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"sort"
	"strings"
)

// Códigos de violación (catálogo cerrado).
const (
	CodeKernelImportsPlugin   = "ARCH-KERNEL-IMPORTS-PLUGIN"
	CodeKernelImportsAdapter  = "ARCH-KERNEL-IMPORTS-ADAPTER"
	CodePluginImportsPlugin   = "ARCH-PLUGIN-IMPORTS-PLUGIN"
	CodePluginImportsAdapter  = "ARCH-PLUGIN-IMPORTS-ADAPTER"
	CodeAdapterImportsPlugin  = "ARCH-ADAPTER-IMPORTS-PLUGIN"
	CodeAdapterImportsAdapter = "ARCH-ADAPTER-IMPORTS-ADAPTER"
	CodeImportsCmd            = "ARCH-IMPORTS-CMD"
	CodeKernelNamesComponent  = "ARCH-KERNEL-NAMES-COMPONENT"
	CodeADRBadFilename        = "ADR-BAD-FILENAME"
	CodeADRNoFrontMatter      = "ADR-NO-FRONT-MATTER"
	CodeADRBadStatus          = "ADR-BAD-STATUS"
	CodeADRBadSupersedes      = "ADR-BAD-SUPERSEDES"
	CodeADRNotIndexed         = "ADR-NOT-INDEXED"
)

// Violation es una infracción detectada.
type Violation struct {
	Code   string
	Detail string
}

func (v Violation) String() string { return v.Code + ": " + v.Detail }

// Package es la información mínima de `go list -json` que necesitamos.
type Package struct {
	ImportPath   string
	Imports      []string
	TestImports  []string
	XTestImports []string
}

type kind int

const (
	kindOther kind = iota
	kindKernel
	kindPlugin
	kindAdapter
	kindCmd
)

// classify devuelve el tipo de componente de una ruta de importación y,
// para plugins y adaptadores, su nombre (primer segmento tras el prefijo).
func classify(module, path string) (kind, string) {
	rel, ok := strings.CutPrefix(path, module+"/")
	if !ok {
		return kindOther, ""
	}
	seg := strings.Split(rel, "/")
	switch {
	case len(seg) >= 2 && seg[0] == "internal" && seg[1] == "kernel":
		return kindKernel, "kernel"
	case seg[0] == "plugins" && len(seg) >= 2:
		return kindPlugin, seg[1]
	case seg[0] == "adapters" && len(seg) >= 2:
		return kindAdapter, seg[1]
	case seg[0] == "cmd":
		return kindCmd, ""
	}
	return kindOther, ""
}

// ImportViolations aplica las reglas de dependencia:
//   - el núcleo no importa plugins ni adaptadores;
//   - un plugin no importa otros plugins ni adaptadores;
//   - un adaptador no importa plugins ni otros adaptadores;
//   - nadie importa cmd/.
//
// Se revisan también los imports de los tests.
func ImportViolations(module string, pkgs []Package) []Violation {
	var out []Violation
	for _, p := range pkgs {
		fromKind, fromName := classify(module, p.ImportPath)
		seen := map[string]bool{}
		for _, list := range [][]string{p.Imports, p.TestImports, p.XTestImports} {
			for _, imp := range list {
				if seen[imp] {
					continue
				}
				seen[imp] = true
				toKind, toName := classify(module, imp)
				code := ""
				switch {
				case toKind == kindCmd && fromKind != kindCmd:
					code = CodeImportsCmd
				case fromKind == kindKernel && toKind == kindPlugin:
					code = CodeKernelImportsPlugin
				case fromKind == kindKernel && toKind == kindAdapter:
					code = CodeKernelImportsAdapter
				case fromKind == kindPlugin && toKind == kindPlugin && toName != fromName:
					code = CodePluginImportsPlugin
				case fromKind == kindPlugin && toKind == kindAdapter:
					code = CodePluginImportsAdapter
				case fromKind == kindAdapter && toKind == kindPlugin:
					code = CodeAdapterImportsPlugin
				case fromKind == kindAdapter && toKind == kindAdapter && toName != fromName:
					code = CodeAdapterImportsAdapter
				}
				if code != "" {
					out = append(out, Violation{code, fmt.Sprintf("%s importa %s", p.ImportPath, imp)})
				}
			}
		}
	}
	return out
}

// NeutralityViolations falla si el código fuente del núcleo nombra a algún
// plugin o adaptador en identificadores o cadenas (los comentarios se
// ignoran). La comparación no distingue mayúsculas: `inboxStore` nombra al
// plugin `inbox`.
func NeutralityViolations(files map[string][]byte, names []string) ([]Violation, error) {
	fset := token.NewFileSet()
	var out []Violation
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, path := range paths {
		f, err := parser.ParseFile(fset, path, files[path], parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		check := func(text string, pos token.Pos) {
			low := strings.ToLower(text)
			for _, n := range names {
				if strings.Contains(low, strings.ToLower(n)) {
					out = append(out, Violation{CodeKernelNamesComponent,
						fmt.Sprintf("%s nombra %q en %q", fset.Position(pos), n, text)})
				}
			}
		}
		ast.Inspect(f, func(node ast.Node) bool {
			switch x := node.(type) {
			case *ast.Ident:
				check(x.Name, x.Pos())
			case *ast.BasicLit:
				if x.Kind == token.STRING {
					check(x.Value, x.Pos())
				}
			}
			return true
		})
	}
	return out, nil
}

var (
	adrFilename = regexp.MustCompile(`^(\d{4})-[a-z0-9]+(-[a-z0-9]+)*\.md$`)
	frontMatter = regexp.MustCompile(`(?s)\A---\n(.*?)\n---\n`)
	validStatus = map[string]bool{"proposed": true, "accepted": true, "superseded": true}
)

// ADRViolations valida los ADRs: nombre de archivo, front matter con
// `status` válido, `supersedes` nulo o apuntando a un ADR existente, y que
// el índice (README) enlace cada ADR. `files` mapea nombre de archivo a
// contenido; `index` es el contenido de docs/adr/README.md.
func ADRViolations(files map[string]string, index string) []Violation {
	var out []Violation
	numbers := map[string]bool{}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if m := adrFilename.FindStringSubmatch(name); m != nil {
			numbers[m[1]] = true
		}
	}
	for _, name := range names {
		m := adrFilename.FindStringSubmatch(name)
		if m == nil {
			out = append(out, Violation{CodeADRBadFilename, name})
			continue
		}
		fm := frontMatter.FindStringSubmatch(files[name])
		if fm == nil {
			out = append(out, Violation{CodeADRNoFrontMatter, name})
			continue
		}
		fields := map[string]string{}
		for _, line := range strings.Split(fm[1], "\n") {
			if k, v, ok := strings.Cut(line, ":"); ok {
				fields[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
		if !validStatus[fields["status"]] {
			out = append(out, Violation{CodeADRBadStatus, fmt.Sprintf("%s: %q", name, fields["status"])})
		}
		if s, ok := fields["supersedes"]; !ok || (s != "null" && (!numbers[s] || s == m[1])) {
			out = append(out, Violation{CodeADRBadSupersedes, fmt.Sprintf("%s: %q", name, s)})
		}
		if !strings.Contains(index, "("+name+")") {
			out = append(out, Violation{CodeADRNotIndexed, name})
		}
	}
	return out
}
