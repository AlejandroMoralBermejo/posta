package untrusted

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
)

// openingTag reconoce la etiqueta de apertura del envoltorio. Dentro del
// contenido la etiqueta está neutralizada, así que lo que encaja aquí lo
// puso Posta (o, como mucho, se detecta de más: seguro).
var (
	openingTag = regexp.MustCompile(`<` + regexp.QuoteMeta(Tag) + `\s[^>]*>`)
	tagAttr    = regexp.MustCompile(`([a-z]+)="([^"]*)"`)
)

// Source es el origen de un bloque de contenido externo.
type Source struct {
	Device string // dispositivo (atributo origen)
	User   string // cuenta propietaria (atributo usuario)
}

// Sources devuelve los orígenes del contenido envuelto que aparece en un
// texto o en cualquier texto de un valor JSON (la respuesta de una
// herramienta de un agente).
func Sources(response []byte) []Source {
	var v any
	if json.Unmarshal(response, &v) != nil {
		v = string(response)
	}
	set := map[Source]bool{}
	walk(v, func(s string) {
		for _, tag := range openingTag.FindAllString(s, -1) {
			var src Source
			for _, a := range tagAttr.FindAllStringSubmatch(tag, -1) {
				switch a[1] {
				case "origen":
					src.Device = strings.ToLower(strings.TrimSpace(a[2]))
				case "usuario":
					src.User = strings.ToLower(strings.TrimSpace(a[2]))
				}
			}
			if src.Device != "" {
				set[src] = true
			}
		}
	})
	out := make([]Source, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Device+out[i].User < out[j].Device+out[j].User })
	return out
}

func walk(v any, f func(string)) {
	switch x := v.(type) {
	case string:
		f(x)
	case []any:
		for _, e := range x {
			walk(e, f)
		}
	case map[string]any:
		for _, e := range x {
			walk(e, f)
		}
	}
}
