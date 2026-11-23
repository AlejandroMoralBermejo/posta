package tui

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/AlejandroMoralBermejo/posta/plugins/audit"
)

// Group reúne entradas de auditoría del mismo tipo de suceso y sujeto
// (sesión, dispositivo o clave), para el resumen inicial.
type Group struct {
	Icon, Label string
	Subject     string   // sesión, dispositivo o clave
	Details     []string // orígenes, herramientas… (sin repetir)
	Entries     []audit.Entry
	Last        time.Time
}

func payload(e audit.Entry) map[string]any {
	m := map[string]any{}
	_ = json.Unmarshal(e.Payload, &m)
	return m
}

func str(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			if s := strings.TrimSpace(fmt.Sprint(v)); s != "" {
				return s
			}
		}
	}
	return ""
}

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// describe da icono, título, sujeto y detalle de una entrada.
func describe(e audit.Entry) (icon, label, subject, detail string) {
	p := payload(e)
	session := short(str(p, "session"))
	switch strings.TrimSuffix(e.Event, ".v1") {
	case "guardian.decision":
		icon, label = "🛡", "Aprobación pedida"
		if str(p, "decision") == "deny" {
			icon, label = "⛔", "Acción bloqueada"
		}
		return icon, label, "sesión " + session, str(p, "tool")
	case "guardian.contaminada":
		return "⚠", "Sesión contaminada", "sesión " + session, str(p, "origin")
	case "guardian.confianza":
		return "✓", "Confianza concedida (/confiar)", "sesión " + session, str(p, "origin")
	case "par.emparejado":
		return "🤝", "Dispositivo emparejado", str(p, "Name", "name"), str(p, "User", "user")
	case "par.revocado":
		return "✗", "Confianza revocada", str(p, "Name", "name"), str(p, "User", "user")
	case "par.dorado":
		if fmt.Sprint(payload(e)["Gold"]) == "true" {
			return "★", "Añadido a la lista dorada", str(p, "Name", "name"), str(p, "User", "user")
		}
		return "☆", "Quitado de la lista dorada", str(p, "Name", "name"), str(p, "User", "user")
	case "par.bloqueado":
		if str(p, "State", "state") == "blocked" {
			return "⛔", "Añadido a la lista negra", str(p, "Name", "name"), str(p, "User", "user")
		}
		return "○", "Quitado de la lista negra", str(p, "Name", "name"), str(p, "User", "user")
	case "auth.establecida":
		return "🔑", "Contraseña de Posta establecida", "este dispositivo", ""
	case "auth.fallida":
		return "⚠", "Contraseña incorrecta", str(p, "action"), ""
	case "par.rechazado":
		return "⛔", "Petición rechazada (sin confianza)", str(p, "name", "Name"), str(p, "kind")
	case "nodo.arrancado":
		return "⚙", "Servicio arrancado", "este dispositivo", ""
	case "config.cambiada":
		return "⚙", "Configuración cambiada", str(p, "key"), str(p, "old") + " → " + str(p, "new")
	}
	return "•", e.Event, "", ""
}

// GroupAudit agrupa las entradas, el grupo con actividad más reciente primero.
func GroupAudit(entries []audit.Entry) []Group {
	idx := map[string]int{}
	var out []Group
	seen := map[string]map[string]bool{}
	for _, e := range entries {
		icon, label, subject, detail := describe(e)
		key := label + "\x00" + subject
		i, ok := idx[key]
		if !ok {
			i = len(out)
			idx[key] = i
			out = append(out, Group{Icon: icon, Label: label, Subject: subject})
			seen[key] = map[string]bool{}
		}
		g := &out[i]
		g.Entries = append(g.Entries, e)
		if e.At.After(g.Last) {
			g.Last = e.At
		}
		if detail != "" && !seen[key][detail] && len(g.Details) < 6 {
			seen[key][detail] = true
			g.Details = append(g.Details, detail)
		}
	}
	for i := range out { // dentro del grupo, lo más reciente primero
		sort.SliceStable(out[i].Entries, func(a, b int) bool { return out[i].Entries[a].Seq > out[i].Entries[b].Seq })
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Last.After(out[b].Last) })
	return out
}

// entryFields son las líneas «clave: valor» del detalle de una entrada.
func entryFields(e audit.Entry) []string {
	p := payload(e)
	keys := make([]string, 0, len(p))
	for k := range p {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	lines := []string{
		fmt.Sprintf("entrada   #%d", e.Seq),
		"cuándo    " + e.At.Local().Format("2006-01-02 15:04:05"),
		"suceso    " + e.Event,
	}
	for _, k := range keys {
		lines = append(lines, fmt.Sprintf("%-9s %s", k, Clean(fmt.Sprint(p[k]))))
	}
	return append(lines, "hash      "+short(e.Hash)+"…  (anterior "+short(e.Prev)+"…)")
}
