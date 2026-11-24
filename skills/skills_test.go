package skills_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/AlejandroMoralBermejo/posta/skills"
)

// Cada skill cumple lo que exige Claude Code (code.claude.com/docs, skills):
// frontmatter YAML desde la primera línea, name = carpeta, description
// (≤ 1536 caracteres) y SKILL.md de menos de 500 líneas.
func TestSkillsAreWellFormed(t *testing.T) {
	all := skills.All()
	want := []string{"posta-agentes", "posta-diagnostico", "posta-memoria", "posta-seguridad", "posta-traspaso"}
	if len(all) != len(want) {
		t.Fatalf("skills = %d, se esperaban %d", len(all), len(want))
	}
	for i, s := range all {
		if s.Name != want[i] {
			t.Errorf("skill %d = %s, se esperaba %s", i, s.Name, want[i])
		}
		text := string(s.Content)
		if !strings.HasPrefix(text, "---\n") {
			t.Errorf("%s: el frontmatter debe empezar en la primera línea", s.Name)
			continue
		}
		end := strings.Index(text[4:], "\n---\n")
		if end < 0 {
			t.Errorf("%s: frontmatter sin cerrar", s.Name)
			continue
		}
		front := text[4 : 4+end]
		if !strings.Contains(front, "name: "+s.Name+"\n") {
			t.Errorf("%s: name debe coincidir con la carpeta", s.Name)
		}
		i := strings.Index(front, "description:")
		if i < 0 {
			t.Errorf("%s: falta description", s.Name)
			continue
		}
		desc := strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(front[i:], "description:")), ">") // > = texto plegado de YAML
		if j := strings.Index(desc, "\nlicense:"); j > 0 {
			desc = desc[:j]
		}
		if n := utf8.RuneCountInString(desc); n > 1536 {
			t.Errorf("%s: description de %d caracteres (máximo 1536)", s.Name, n)
		}
		if strings.ContainsAny(desc, "<>") {
			t.Errorf("%s: evita < y > en la description (Claude Code los muestra escapados)", s.Name)
		}
		if lines := strings.Count(text, "\n"); lines >= 500 {
			t.Errorf("%s: %d líneas (máximo recomendado 500)", s.Name, lines)
		}
		if !strings.Contains(desc, "Úsala") {
			t.Errorf("%s: la description debe decir cuándo usarla", s.Name)
		}
	}
}
