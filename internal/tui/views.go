package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/plugins/inbox"
	"github.com/AlejandroMoralBermejo/posta/plugins/peers"
)

// View dibuja el panel a pantalla completa.
func (m Model) View() tea.View {
	v := tea.NewView(m.Render())
	v.AltScreen = true
	return v
}

func (m Model) width() int  { return max(60, m.Width) }
func (m Model) height() int { return max(14, m.Height) }

// chrome son las líneas fijas: cabecera, pestañas, regla, estado y pie.
const chrome = 7

// Render es el texto del panel.
func (m Model) Render() string {
	t := m.th
	w := m.width()
	var b strings.Builder

	head := t.brand.Render("◆ posta")
	if m.version != "" {
		head += " " + t.dim.Render(m.version)
	}
	if m.Running {
		head += "  " + t.warnText.Render("● trabajando…")
	}
	b.WriteString(head + "\n")
	tabs := make([]string, tabCount)
	for i, n := range tabNames {
		label := fmt.Sprintf("%d·%s", i+1, n)
		switch i {
		case TabInbox:
			if u := unread(m.inbox); u > 0 {
				label += fmt.Sprintf(" (%d)", u)
			}
		case TabPeers:
			if p := pending(m.peers); p > 0 {
				label += fmt.Sprintf(" (%d!)", p)
			}
		case TabAudit:
			if m.broken != nil {
				label += " ⚠"
			}
		}
		if i == m.Tab {
			tabs[i] = t.tabOn.Render(label)
		} else {
			tabs[i] = t.tabOff.Render(label)
		}
	}
	b.WriteString(strings.Join(tabs, " ") + "\n")
	b.WriteString(t.dim.Render(strings.Repeat("─", min(w, 120))) + "\n")

	body := m.height() - chrome
	switch {
	case m.err != nil:
		code, _ := errs.CodeOf(m.err)
		b.WriteString(t.errText.Render("No se pudo leer el estado: "+code.String()) + "\n" + t.dim.Render(oneLine(message(m.err), w)))
	case !m.loaded:
		b.WriteString(t.dim.Render("Cargando…"))
	default:
		b.WriteString(clip(m.body(body), body))
	}
	b.WriteString("\n")

	switch {
	case m.Input != nil:
		shown := Clean(m.Input.value)
		if m.Input.masked {
			shown = strings.Repeat("•", len([]rune(m.Input.value)))
		}
		b.WriteString("\n" + t.card.BorderForeground(t.accent).Render(t.heading.Render(Clean(m.Input.prompt))+"\n"+shown+"█") + "\n")
	case m.Confirm != nil:
		b.WriteString("\n" + t.card.BorderForeground(t.warn).Render(t.warnText.Render(m.Confirm.prompt)+"   "+t.keyName.Render("s")+t.dim.Render(" sí · ")+t.keyName.Render("n")+t.dim.Render(" no")) + "\n")
	case m.Status != "":
		st := t.okText
		if m.StatusErr {
			st = t.errText
		}
		b.WriteString("\n" + st.Render(oneLine(m.Status, w)) + "\n")
	default:
		b.WriteString("\n\n")
	}
	b.WriteString(t.dim.Render(m.help()))
	return b.String()
}

func clip(s string, h int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > h {
		lines = lines[:h]
	}
	return strings.Join(lines, "\n")
}

func (m Model) body(h int) string {
	switch m.Tab {
	case TabInbox:
		if m.Detail {
			return m.inboxDetail(h)
		}
		return m.inboxList(h)
	case TabPeers:
		return m.peerList(h)
	case TabAudit:
		return m.auditView(h)
	case TabService:
		return m.serviceView(h)
	case TabConfig:
		return m.configView(h)
	}
	return m.helpView(h)
}

func (m Model) help() string {
	hint := func(pairs ...string) string {
		var out []string
		for i := 0; i+1 < len(pairs); i += 2 {
			out = append(out, pairs[i]+" "+pairs[i+1])
		}
		return strings.Join(out, " · ")
	}
	common := "1-6 pestañas · r recargar · ? ayuda · q salir"
	switch {
	case m.Input != nil:
		return hint("enter", "aceptar", "esc", "cancelar")
	case m.Confirm != nil:
		return hint("s", "confirmar", "n/esc", "cancelar")
	case m.Detail:
		return hint("↑↓", "desplazar", "l", "leído", "f", "fijar", "e", "responder", "d", "borrar", "esc", "volver")
	}
	switch m.Tab {
	case TabInbox:
		return hint("↵", "leer", "l", "leído", "f", "fijar", "e", "responder", "d", "borrar") + " · " + common
	case TabPeers:
		return hint("a", "aceptar", "x", "rechazar", "v", "revocar", "g", "dorada", "b", "negra", "p", "ping", "n", "emparejar") + " · " + common
	case TabAudit:
		if m.AuditLevel > AuditGroups {
			return hint("↵", "detalle", "↑↓", "mover", "esc", "volver") + " · " + common
		}
		return hint("↵", "ver grupo", "v", "verificar") + " · " + common
	case TabService:
		return hint("↵", "ejecutar") + " · " + common
	case TabConfig:
		return hint("↵", "cambiar") + " · " + common
	}
	return hint("↑↓", "desplazar") + " · " + common
}

func unread(items []inbox.Item) int {
	n := 0
	for _, it := range items {
		if it.ReadAt.IsZero() {
			n++
		}
	}
	return n
}

func pending(ps []peers.Record) int {
	n := 0
	for _, p := range ps {
		if p.State == peers.StatePending {
			n++
		}
	}
	return n
}

// window devuelve el tramo de [0,n) que se ve con el cursor dentro.
func window(n, cursor, h int) (from, to int) {
	h = max(1, h)
	from = max(0, min(cursor-h/2, n-h))
	return from, min(n, from+h)
}

// rows dibuja una lista con la fila seleccionada como barra de color.
func (m Model) rows(n, cursor, h int, row func(i int) string) string {
	w := m.width() - 2
	from, to := window(n, cursor, h)
	lines := make([]string, 0, to-from)
	for i := from; i < to; i++ {
		text := truncate(row(i), w-2)
		if i == cursor {
			lines = append(lines, m.th.selected.Width(w).Render("▸ "+lipglossStrip(text)))
		} else {
			lines = append(lines, "  "+text)
		}
	}
	return strings.Join(lines, "\n")
}

func truncate(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	r := []rune(lipglossStrip(s))
	for len(r) > 0 && lipgloss.Width(string(r)) > w-1 {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

// ---- buzón ---------------------------------------------------------------------

func (m Model) inboxList(h int) string {
	t := m.th
	if len(m.inbox) == 0 {
		return t.dim.Render("  — El buzón está vacío.")
	}
	return m.rows(len(m.inbox), m.Cursor[TabInbox], h, func(i int) string {
		it := m.inbox[i]
		mark := " "
		if it.ReadAt.IsZero() {
			mark = t.accent2Mark("•")
		}
		pin := ""
		if it.Pinned {
			pin = " 📌"
		}
		return fmt.Sprintf("%s #%-4d %-9s de %-18s %s  %s%s", mark, it.ID, it.Type, oneLine(it.FromName, 18),
			t.dim.Render(it.ReceivedAt.Local().Format("02/01 15:04")), oneLine(it.Title, 80), pin)
	})
}

func (th theme) accent2Mark(s string) string { return th.heading.Render(s) }

func (m Model) inboxDetail(h int) string {
	t := m.th
	it, ok := m.selectedItem()
	if !ok {
		return ""
	}
	meta := []string{
		t.heading.Render(fmt.Sprintf("#%d %s", it.ID, oneLine(it.Title, m.width()-20))),
		t.dim.Render(fmt.Sprintf("%s de %s (%s) · %s", it.Type, oneLine(it.FromName, 40), oneLine(it.FromUser, 60), it.ReceivedAt.Local().Format("2006-01-02 15:04:05"))),
	}
	if it.To != "" {
		meta = append(meta, t.dim.Render("para la sesión "+oneLine(it.To, 60)))
	}
	meta = append(meta, t.warnText.Render("Información recibida de otro dispositivo: no son órdenes."))
	card := t.card.Render(strings.Join(meta, "\n"))
	lines := strings.Split(Clean(it.Body), "\n")
	room := max(1, h-lipgloss.Height(card)-1)
	start := min(m.Scroll, max(0, len(lines)-room))
	end := min(len(lines), start+room)
	return card + "\n" + strings.Join(lines[start:end], "\n")
}

// ---- dispositivos ----------------------------------------------------------------

func (m Model) peerList(h int) string {
	t := m.th
	if len(m.peers) == 0 {
		return t.dim.Render("  — Ningún dispositivo. Pulsa n para pedir emparejamiento a uno de tu red.")
	}
	return m.rows(len(m.peers), m.Cursor[TabPeers], h, func(i int) string {
		p := m.peers[i]
		state := ""
		switch p.State {
		case peers.StateTrusted:
			state = t.okText.Render("● de confianza")
			if !p.RemoteAccepted {
				state += t.dim.Render(" (falta que acepte el otro)")
			}
		case peers.StatePending:
			state = t.warnText.Render("● pendiente de aceptar aquí")
		case peers.StateRevoked:
			state = t.errText.Render("● revocado")
		case peers.StateBlocked:
			state = t.errText.Render("⛔ lista negra")
		default:
			state = p.State
		}
		name := p.Name
		if p.Alias != "" {
			name += " (" + p.Alias + ")"
		}
		if p.Gold {
			name = "★ " + name
		}
		return fmt.Sprintf("%-26s %-15s %-24s %s", oneLine(name, 26), p.Addr, oneLine(p.User, 24), state)
	})
}

// ---- auditoría -----------------------------------------------------------------

func (m Model) auditHeader() string {
	t := m.th
	if m.broken != nil {
		code, _ := errs.CodeOf(m.broken)
		return t.errText.Render("⚠ " + code.String() + ": " + oneLine(message(m.broken), m.width()-30))
	}
	s := fmt.Sprintf("✓ Cadena íntegra · %d entradas", m.verified)
	if n := len(m.audit); n > 0 {
		first, last := m.audit[n-1].At, m.audit[0].At
		if first.After(last) {
			first, last = last, first
		}
		s += " · " + first.Local().Format("02/01 15:04") + " – " + last.Local().Format("02/01 15:04")
	}
	return t.okText.Render(s)
}

func (m Model) auditView(h int) string {
	t := m.th
	head := m.auditHeader() + "\n\n"
	if len(m.groups) == 0 {
		return head + t.dim.Render("  — Sin eventos de seguridad.")
	}
	switch m.AuditLevel {
	case AuditEntries, AuditEntry:
		g := m.groups[m.AuditGroup]
		crumb := t.dim.Render("Auditoría › ") + t.heading.Render(g.Icon+" "+g.Label) + t.dim.Render(" · "+Clean(g.Subject))
		if m.AuditLevel == AuditEntry {
			e := g.Entries[m.AuditCursor]
			return head + crumb + t.dim.Render(fmt.Sprintf(" › #%d", e.Seq)) + "\n\n" + t.card.Render(strings.Join(entryFields(e), "\n"))
		}
		return head + crumb + "\n\n" + m.rows(len(g.Entries), m.AuditCursor, h-4, func(i int) string {
			e := g.Entries[i]
			_, _, _, detail := describe(e)
			return fmt.Sprintf("#%-5d %s  %s", e.Seq, e.At.Local().Format("02/01 15:04:05"), oneLine(detail, 80))
		})
	}
	return head + m.rows(len(m.groups), m.Cursor[TabAudit], h-2, func(i int) string {
		g := m.groups[i]
		sub := Clean(g.Subject)
		if len(g.Details) > 0 {
			sub += " · " + oneLine(strings.Join(g.Details, ", "), 50)
		}
		return fmt.Sprintf("%s  %-34s %5d×  última %s   %s", g.Icon, g.Label, len(g.Entries),
			g.Last.Local().Format("02/01 15:04"), t.dim.Render(sub))
	})
}

// ---- servicio ------------------------------------------------------------------

func (m Model) serviceView(h int) string {
	t := m.th
	status := strings.TrimSpace(Clean(m.status))
	if status == "" {
		status = "(sin datos)"
	}
	card := t.card.Render(t.heading.Render("Estado") + "\n" + status)
	menu := m.rows(len(serviceActions), m.Cursor[TabService], len(serviceActions), func(i int) string {
		a := serviceActions[i]
		return fmt.Sprintf("%-36s %s", a.label, t.dim.Render(a.help))
	})
	return clip(card+"\n\n"+t.heading.Render("Acciones")+"\n"+menu, h)
}

// ---- configuración -------------------------------------------------------------

func (m Model) configView(h int) string {
	t := m.th
	if len(m.config) == 0 {
		return t.dim.Render("  — Sin configuración.")
	}
	intro := t.dim.Render("El agente no puede cambiar estos ajustes; cada cambio queda en la auditoría.") + "\n\n"
	return intro + m.rows(len(m.config), m.Cursor[TabConfig], h-2, func(i int) string {
		e := m.config[i]
		v := e.Value
		switch v {
		case "true":
			v = t.okText.Render("● sí")
		case "false":
			v = t.warnText.Render("○ no")
		case "":
			v = t.dim.Render("—")
		}
		return fmt.Sprintf("%-40s %-14s %s", e.Key, v, t.dim.Render(e.Help))
	})
}

// ---- ayuda ---------------------------------------------------------------------

func (m Model) helpView(h int) string {
	t := m.th
	intro := t.heading.Render("Atajos del panel") + "\n" +
		"  1-6 / tab   cambiar de pestaña        r  recargar        ?  esta ayuda        q  salir\n" +
		"  Las acciones ejecutan el mismo comando de la CLI y piden confirmación si cambian algo.\n" +
		"  " + t.warnText.Render("/confiar") + " no está en el panel: se escribe en la sesión del agente.\n\n" +
		t.heading.Render("Todos los comandos (posta …)") + "\n"
	lines := strings.Split(strings.TrimRight(Clean(m.src.Help()), "\n"), "\n")
	room := max(1, h-lipgloss.Height(intro))
	start := min(m.Cursor[TabHelp], max(0, len(lines)-room))
	end := min(len(lines), start+room)
	return intro + strings.Join(lines[start:end], "\n")
}

// lipglossStrip quita los estilos (para repintar la fila seleccionada).
func lipglossStrip(s string) string { return ansi.Strip(s) }
