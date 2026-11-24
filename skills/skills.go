// Package skills contiene las Agent Skills de Posta (issue #96): instrucciones
// que enseñan a los agentes a usar Posta (memoria, otros agentes, traspasos,
// seguridad y diagnóstico). Van dentro del binario y `posta install` las
// copia a la carpeta de skills de cada agente.
package skills

import (
	"embed"
	"io/fs"
	"strings"
)

//go:embed */SKILL.md
var files embed.FS

// Prefix es el prefijo de todas las skills de Posta (para instalarlas,
// quitarlas y protegerlas sin tocar las ajenas).
const Prefix = "posta-"

// Skill es una skill: su nombre (la carpeta) y el contenido de SKILL.md.
type Skill struct {
	Name    string
	Content []byte
}

// All devuelve las skills de Posta, en orden alfabético.
func All() []Skill {
	dirs, _ := fs.ReadDir(files, ".")
	var out []Skill
	for _, d := range dirs {
		if !d.IsDir() || !strings.HasPrefix(d.Name(), Prefix) {
			continue
		}
		b, err := files.ReadFile(d.Name() + "/SKILL.md")
		if err != nil {
			continue
		}
		out = append(out, Skill{Name: d.Name(), Content: b})
	}
	return out
}
