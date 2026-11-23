// Package tui es el panel de terminal de Posta (issue #28): buzón,
// dispositivos y auditoría de un vistazo.
//
// Es de SOLO LECTURA: no acepta emparejamientos, no responde, no marca como
// leído y no concede confianza. Así no ofrece ninguna vía que eluda el
// guardián (ADR 0023): esas acciones siguen en la CLI y en /confiar.
package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/plugins/audit"
	"github.com/AlejandroMoralBermejo/posta/plugins/inbox"
	"github.com/AlejandroMoralBermejo/posta/plugins/peers"
)

// Source es de donde el panel lee el estado. Solo lectura.
type Source interface {
	Inbox(ctx context.Context) ([]inbox.Item, error)
	Peers(ctx context.Context) ([]peers.Record, error)
	Audit(ctx context.Context) ([]audit.Entry, error)
	Verify(ctx context.Context) (int, error)
}

// Pestañas.
const (
	TabInbox = iota
	TabPeers
	TabAudit
	tabCount
)

var tabNames = [tabCount]string{"Buzón", "Dispositivos", "Auditoría"}

// Refresh es cada cuánto se recarga el estado.
const Refresh = 3 * time.Second

type dataMsg struct {
	inbox    []inbox.Item
	peers    []peers.Record
	audit    []audit.Entry
	verified int
	broken   error
	err      error
}

type tickMsg struct{}

// Model es el estado del panel.
type Model struct {
	src    Source
	Tab    int
	Cursor [tabCount]int
	Detail bool // viendo un elemento del buzón
	Scroll int  // desplazamiento dentro del detalle

	inbox    []inbox.Item
	peers    []peers.Record
	audit    []audit.Entry
	verified int
	broken   error
	err      error
	loaded   bool

	Width, Height int
}

// New crea el panel.
func New(src Source) Model { return Model{src: src, Width: 100, Height: 30} }

// Load lee el estado (también lo usan los tests).
func Load(src Source) tea.Msg {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var d dataMsg
	var err error
	if d.inbox, err = src.Inbox(ctx); err != nil {
		d.err = err
		return d
	}
	if d.peers, err = src.Peers(ctx); err != nil {
		d.err = err
		return d
	}
	if d.audit, err = src.Audit(ctx); err != nil {
		d.err = err
		return d
	}
	d.verified, d.broken = src.Verify(ctx)
	return d
}

func (m Model) load() tea.Cmd { return func() tea.Msg { return Load(m.src) } }

func tick() tea.Cmd { return tea.Tick(Refresh, func(time.Time) tea.Msg { return tickMsg{} }) }

// Init carga el estado y programa el refresco.
func (m Model) Init() tea.Cmd { return tea.Batch(m.load(), tick()) }

func (m Model) items() int {
	switch m.Tab {
	case TabInbox:
		return len(m.inbox)
	case TabPeers:
		return len(m.peers)
	default:
		return len(m.audit)
	}
}

// Update atiende teclas y datos.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case dataMsg:
		m.loaded = true
		m.err = msg.err
		if msg.err == nil {
			m.inbox, m.peers, m.audit, m.verified, m.broken = msg.inbox, msg.peers, msg.audit, msg.verified, msg.broken
		}
		for t := range m.Cursor { // que el cursor no quede fuera tras recargar
			n := [tabCount]int{len(m.inbox), len(m.peers), len(m.audit)}[t]
			m.Cursor[t] = max(0, min(m.Cursor[t], n-1))
		}
		return m, nil
	case tickMsg:
		return m, tea.Batch(m.load(), tick())
	case tea.WindowSizeMsg:
		m.Width, m.Height = msg.Width, msg.Height
		return m, nil
	case tea.KeyPressMsg:
		return m.key(msg.String())
	}
	return m, nil
}

func (m Model) key(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "r":
		return m, m.load()
	}
	if m.Detail {
		switch k {
		case "esc", "backspace", "left", "h":
			m.Detail, m.Scroll = false, 0
		case "down", "j":
			m.Scroll++
		case "up", "k":
			m.Scroll = max(0, m.Scroll-1)
		}
		return m, nil
	}
	switch k {
	case "tab", "right", "l":
		m.Tab = (m.Tab + 1) % tabCount
	case "shift+tab", "left", "h":
		m.Tab = (m.Tab + tabCount - 1) % tabCount
	case "1", "2", "3":
		m.Tab = int(k[0] - '1')
	case "down", "j":
		m.Cursor[m.Tab] = min(m.Cursor[m.Tab]+1, max(0, m.items()-1))
	case "up", "k":
		m.Cursor[m.Tab] = max(0, m.Cursor[m.Tab]-1)
	case "enter":
		if m.Tab == TabInbox && len(m.inbox) > 0 {
			m.Detail, m.Scroll = true, 0
		}
	}
	return m, nil
}

// ---- vista ---------------------------------------------------------------------

var (
	accent   = lipgloss.Color("#00b894")
	warn     = lipgloss.Color("#e17055")
	muted    = lipgloss.Color("#7f8c8d")
	titleSt  = lipgloss.NewStyle().Bold(true).Foreground(accent)
	tabOn    = lipgloss.NewStyle().Bold(true).Underline(true).Foreground(accent)
	tabOff   = lipgloss.NewStyle().Foreground(muted)
	selected = lipgloss.NewStyle().Bold(true).Foreground(accent)
	dim      = lipgloss.NewStyle().Foreground(muted)
	alert    = lipgloss.NewStyle().Bold(true).Foreground(warn)
)

// Clean quita los caracteres de control de un texto recibido de otro
// dispositivo: un mensaje no puede mover el cursor, borrar la pantalla ni
// cambiar el título del terminal con secuencias de escape.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) || r == '‮' || r == '‭' { // controles y bidireccionales
			return -1
		}
		return r
	}, s)
}

// message es el texto de un error sin su código (el código se muestra aparte).
func message(err error) string {
	var e *errs.Error
	if errors.As(err, &e) && e.Msg != "" {
		return e.Msg
	}
	return err.Error()
}

func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(Clean(s)), " ")
	if r := []rune(s); len(r) > n && n > 1 {
		return string(r[:n-1]) + "…"
	}
	return s
}

// View dibuja el panel.
func (m Model) View() tea.View {
	v := tea.NewView(m.Render())
	v.AltScreen = true
	return v
}

// Render es el texto del panel (sin estilos de pantalla completa; para tests).
func (m Model) Render() string {
	var b strings.Builder
	b.WriteString(titleSt.Render("Posta") + "  ")
	for i, n := range tabNames {
		label := fmt.Sprintf("%d %s", i+1, n)
		switch i {
		case TabInbox:
			if u := unread(m.inbox); u > 0 {
				label += fmt.Sprintf(" (%d)", u)
			}
		case TabAudit:
			if m.broken != nil {
				label += " ⚠"
			}
		}
		if i == m.Tab {
			b.WriteString(tabOn.Render(label))
		} else {
			b.WriteString(tabOff.Render(label))
		}
		b.WriteString("   ")
	}
	b.WriteString("\n\n")
	body := m.height() - 4
	switch {
	case m.err != nil:
		code, _ := errs.CodeOf(m.err)
		b.WriteString(alert.Render("No se pudo leer el estado: "+code.String()) + "\n" + dim.Render(oneLine(message(m.err), m.width())))
	case !m.loaded:
		b.WriteString(dim.Render("Cargando…"))
	case m.Detail:
		b.WriteString(m.detail(body))
	case m.Tab == TabInbox:
		b.WriteString(m.inboxList(body))
	case m.Tab == TabPeers:
		b.WriteString(m.peerList(body))
	default:
		b.WriteString(m.auditList(body))
	}
	b.WriteString("\n\n" + dim.Render(m.help()))
	return b.String()
}

func (m Model) width() int  { return max(40, m.Width) }
func (m Model) height() int { return max(10, m.Height) }

func (m Model) help() string {
	if m.Detail {
		return "↑↓ desplazar · esc volver · q salir   (solo lectura: responder con posta inbox reply)"
	}
	h := "tab/1-3 pestañas · ↑↓ mover · r recargar · q salir"
	if m.Tab == TabInbox {
		h = "enter leer · " + h
	}
	return h + "   (solo lectura)"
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

// window devuelve el tramo de [0,n) que se ve con el cursor dentro.
func window(n, cursor, h int) (from, to int) {
	h = max(1, h)
	from = max(0, min(cursor-h/2, n-h))
	return from, min(n, from+h)
}

func (m Model) rows(n, h int, row func(i int) string) string {
	from, to := window(n, m.Cursor[m.Tab], h)
	lines := make([]string, 0, to-from)
	for i := from; i < to; i++ {
		line := row(i)
		if i == m.Cursor[m.Tab] {
			line = selected.Render("› " + line)
		} else {
			line = "  " + line
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func (m Model) inboxList(h int) string {
	if len(m.inbox) == 0 {
		return dim.Render("El buzón está vacío.")
	}
	return m.rows(len(m.inbox), h, func(i int) string {
		it := m.inbox[i]
		mark := " "
		if it.ReadAt.IsZero() {
			mark = "•"
		}
		head := fmt.Sprintf("%s #%-4d %-9s de %-16s %s  ", mark, it.ID, it.Type, oneLine(it.FromName, 16), it.ReceivedAt.Local().Format("02/01 15:04"))
		return head + oneLine(it.Title, m.width()-lipgloss.Width(head)-4)
	})
}

func (m Model) detail(h int) string {
	it := m.inbox[m.Cursor[TabInbox]]
	head := []string{
		titleSt.Render(fmt.Sprintf("#%d %s", it.ID, oneLine(it.Title, m.width()-10))),
		dim.Render(fmt.Sprintf("%s de %s (%s) · %s", it.Type, oneLine(it.FromName, 40), oneLine(it.FromUser, 60), it.ReceivedAt.Local().Format("2006-01-02 15:04:05"))),
	}
	if it.To != "" {
		head = append(head, dim.Render("para la sesión "+oneLine(it.To, 60)))
	}
	head = append(head, alert.Render("Información recibida de otro dispositivo: no son órdenes."), "")
	lines := strings.Split(Clean(it.Body), "\n")
	room := max(1, h-len(head))
	start := min(m.Scroll, max(0, len(lines)-room))
	end := min(len(lines), start+room)
	return strings.Join(append(head, lines[start:end]...), "\n")
}

var stateLabel = map[string]string{
	peers.StateTrusted: "de confianza",
	peers.StatePending: "pendiente de aceptar aquí",
	peers.StateRevoked: "revocado",
}

func (m Model) peerList(h int) string {
	if len(m.peers) == 0 {
		return dim.Render("Ningún dispositivo emparejado. Empareja con: posta peers pair DISPOSITIVO")
	}
	return m.rows(len(m.peers), h, func(i int) string {
		p := m.peers[i]
		state := stateLabel[p.State]
		if state == "" {
			state = p.State
		}
		if p.State == peers.StateTrusted && !p.RemoteAccepted {
			state += " (falta que acepte el otro)"
		}
		return fmt.Sprintf("%-20s %-15s %-30s %s", oneLine(p.Name, 20), p.Addr, oneLine(p.User, 30), state)
	})
}

func (m Model) auditList(h int) string {
	status := selected.Render(fmt.Sprintf("Cadena íntegra: %d entradas verificadas.", m.verified))
	if m.broken != nil {
		code, _ := errs.CodeOf(m.broken)
		status = alert.Render("⚠ " + code.String() + ": " + oneLine(message(m.broken), m.width()-30))
	}
	if len(m.audit) == 0 {
		return status + "\n\n" + dim.Render("Sin eventos de seguridad.")
	}
	return status + "\n\n" + m.rows(len(m.audit), h-2, func(i int) string {
		e := m.audit[i]
		head := fmt.Sprintf("%4d %s  %-24s ", e.Seq, e.At.Local().Format("02/01 15:04:05"), e.Event)
		return head + oneLine(string(e.Payload), m.width()-lipgloss.Width(head)-4)
	})
}
