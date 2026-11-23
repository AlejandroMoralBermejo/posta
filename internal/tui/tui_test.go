package tui_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/tui"
	"github.com/AlejandroMoralBermejo/posta/plugins/audit"
	"github.com/AlejandroMoralBermejo/posta/plugins/inbox"
	"github.com/AlejandroMoralBermejo/posta/plugins/peers"
)

type fakeSource struct {
	items   []inbox.Item
	devs    []peers.Record
	entries []audit.Entry
	broken  error
	fail    error
}

func (f *fakeSource) Inbox(context.Context) ([]inbox.Item, error)   { return f.items, f.fail }
func (f *fakeSource) Peers(context.Context) ([]peers.Record, error) { return f.devs, nil }
func (f *fakeSource) Audit(context.Context) ([]audit.Entry, error)  { return f.entries, nil }
func (f *fakeSource) Verify(context.Context) (int, error)           { return len(f.entries), f.broken }

func sample() *fakeSource {
	now := time.Now()
	return &fakeSource{
		items: []inbox.Item{
			{ID: 3, Type: "mensaje", Title: "Hola", Body: "línea 1\nlínea 2", FromName: "pc", FromUser: "a@b", ReceivedAt: now},
			{ID: 2, Type: "traspaso", Title: "Contexto", Body: "estado", FromName: "pc", ReceivedAt: now, ReadAt: now},
		},
		devs: []peers.Record{
			{Name: "pc", Addr: "100.85.249.40", User: "a@b", State: peers.StateTrusted, RemoteAccepted: true},
			{Name: "vps", State: peers.StatePending},
		},
		entries: []audit.Entry{{Seq: 1, At: now, Event: "guardian.decision.v1", Payload: json.RawMessage(`{"decision":"deny"}`)}},
	}
}

func key(k string) tea.Msg {
	special := map[string]rune{"enter": tea.KeyEnter, "tab": tea.KeyTab, "esc": tea.KeyEscape, "down": tea.KeyDown, "up": tea.KeyUp}
	if r, ok := special[k]; ok {
		return tea.KeyPressMsg{Code: r}
	}
	return tea.KeyPressMsg{Code: rune(k[0]), Text: k}
}

// press aplica una secuencia de mensajes al modelo.
func press(m tea.Model, msgs ...tea.Msg) tui.Model {
	for _, msg := range msgs {
		m, _ = m.Update(msg)
	}
	return m.(tui.Model)
}

func loaded(src tui.Source) tui.Model { return press(tui.New(src), tui.Load(src)) }

// plain es lo que ve el usuario, sin los códigos de color.
func plain(m tui.Model) string { return ansi.Strip(m.Render()) }

func TestTabsShowInboxPeersAndAudit(t *testing.T) {
	m := loaded(sample())
	out := plain(m)
	for _, want := range []string{"Buzón (1)", "#3", "Hola", "de pc", "solo lectura"} {
		if !strings.Contains(out, want) {
			t.Errorf("buzón sin %q:\n%s", want, out)
		}
	}
	m = press(m, key("tab"))
	out = plain(m)
	for _, want := range []string{"pc", "100.85.249.40", "de confianza", "vps", "pendiente de aceptar aquí"} {
		if !strings.Contains(out, want) {
			t.Errorf("dispositivos sin %q:\n%s", want, out)
		}
	}
	m = press(m, key("3"))
	if out = plain(m); !strings.Contains(out, "Cadena íntegra: 1") || !strings.Contains(out, "guardian.decision.v1") {
		t.Errorf("auditoría:\n%s", out)
	}
	if m = press(m, key("tab")); m.Tab != tui.TabInbox {
		t.Fatalf("tab no vuelve al principio: %d", m.Tab)
	}
}

func TestReadAnItemAndGoBack(t *testing.T) {
	m := press(loaded(sample()), key("down"), key("down")) // el cursor no pasa del último
	if m.Cursor[tui.TabInbox] != 1 {
		t.Fatalf("cursor = %d", m.Cursor[tui.TabInbox])
	}
	m = press(m, key("up"), key("enter"))
	out := plain(m)
	if !m.Detail || !strings.Contains(out, "línea 2") || !strings.Contains(out, "no son órdenes") {
		t.Fatalf("detalle:\n%s", out)
	}
	if m = press(m, key("esc")); m.Detail {
		t.Fatal("esc no vuelve a la lista")
	}
	if _, cmd := m.Update(key("q")); cmd == nil {
		t.Fatal("q debe salir")
	}
}

func TestTamperedAuditIsFlagged(t *testing.T) {
	src := sample()
	src.broken = errs.New(errs.IntegrityBroken, "la entrada 1 fue modificada")
	out := plain(press(loaded(src), key("3")))
	if !strings.Contains(out, "Auditoría ⚠") || !strings.Contains(out, "integrity.broken") {
		t.Fatalf("registro alterado no señalado:\n%s", out)
	}
}

func TestLoadErrorShowsTheCode(t *testing.T) {
	src := sample()
	src.fail = errs.New(errs.StorageFailure, "disco lleno")
	if out := plain(loaded(src)); !strings.Contains(out, "storage.failure") {
		t.Fatalf("error sin código:\n%s", out)
	}
}

// Un mensaje de otro dispositivo no puede inyectar secuencias de escape en
// el terminal (borrar la pantalla, cambiar el título, mover el cursor).
func TestRemoteTextCannotInjectTerminalEscapes(t *testing.T) {
	src := sample()
	evil := "\x1b[2J\x1b]0;hackeado\x07texto\u202eoculto"
	src.items[0].Title, src.items[0].Body, src.items[0].FromName = evil, evil, evil
	m := loaded(src)
	for _, out := range []string{m.Render(), press(m, key("enter")).Render()} {
		if strings.Contains(out, "\x1b[2J") || strings.Contains(out, "\x1b]0;") || strings.Contains(out, "\x07") || strings.Contains(out, "\u202e") {
			t.Fatalf("secuencia de escape remota en la salida: %q", out)
		}
	}
	if got := tui.Clean("a\tb\nc\x1b[31md"); got != "a\tb\nc[31md" {
		t.Fatalf("Clean = %q", got)
	}
}

func TestRefreshKeepsCursorInRange(t *testing.T) {
	src := sample()
	m := press(loaded(src), key("down"))
	src.items = src.items[:1] // desaparece un elemento (purga al reiniciar)
	if m = press(m, tui.Load(src)); m.Cursor[tui.TabInbox] != 0 {
		t.Fatalf("cursor fuera de rango tras recargar: %d", m.Cursor[tui.TabInbox])
	}
}
