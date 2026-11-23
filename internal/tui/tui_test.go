package tui_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/AlejandroMoralBermejo/posta/internal/config"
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
func (f *fakeSource) Config(context.Context) ([]config.Entry, error) {
	return config.Default().Entries(), nil
}
func (f *fakeSource) Status(context.Context) string { return "Servicio: en marcha en 100.64.0.1:7349" }
func (f *fakeSource) Help() string {
	return "uso: posta COMANDO\n  inbox  buzón\n  peers  dispositivos"
}

func entry(seq int64, at time.Time, event string, p map[string]string) audit.Entry {
	b, _ := json.Marshal(p)
	return audit.Entry{Seq: seq, At: at, Event: event, Payload: b, Hash: "abcdef1234567890", Prev: "0000000000000000"}
}

func sample() *fakeSource {
	now := time.Now()
	return &fakeSource{
		items: []inbox.Item{
			{ID: 3, Type: "mensaje", Title: "Hola", Body: "línea 1\nlínea 2", FromName: "pc", FromUser: "a@b", ReceivedAt: now},
			{ID: 2, Type: "traspaso", Title: "Contexto", Body: "estado", FromName: "pc", ReceivedAt: now, ReadAt: now},
		},
		devs: []peers.Record{
			{Name: "pc", Addr: "100.85.249.40", User: "a@b", State: peers.StateTrusted, RemoteAccepted: true},
			{Name: "vps", User: "fran@example.com", State: peers.StatePending},
		},
		entries: []audit.Entry{
			entry(4, now, "guardian.decision.v1", map[string]string{"session": "6dd9c393-6c29", "tool": "Bash", "decision": "ask"}),
			entry(3, now.Add(-time.Minute), "guardian.decision.v1", map[string]string{"session": "6dd9c393-6c29", "tool": "Edit", "decision": "ask"}),
			entry(2, now.Add(-2*time.Minute), "guardian.contaminada.v1", map[string]string{"session": "6dd9c393-6c29", "origin": "pc"}),
			entry(1, now.Add(-3*time.Minute), "nodo.arrancado.v1", map[string]string{"BootID": "linux-1"}),
		},
	}
}

type recorder struct {
	calls   [][]string
	secrets []string
}

func (r *recorder) run(_ context.Context, secret string, args ...string) (string, error) {
	r.calls = append(r.calls, args)
	r.secrets = append(r.secrets, secret)
	return "ok", nil
}

func (r *recorder) last() string {
	if len(r.calls) == 0 {
		return ""
	}
	return strings.Join(r.calls[len(r.calls)-1], " ")
}

func key(k string) tea.Msg {
	special := map[string]rune{"enter": tea.KeyEnter, "tab": tea.KeyTab, "esc": tea.KeyEscape, "down": tea.KeyDown, "up": tea.KeyUp, "backspace": tea.KeyBackspace}
	if r, ok := special[k]; ok {
		return tea.KeyPressMsg{Code: r}
	}
	return tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
}

func typeText(s string) []tea.Msg {
	var out []tea.Msg
	for _, r := range s {
		out = append(out, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return out
}

// press aplica mensajes y entrega al modelo el resultado de las acciones
// que lanza (como haría el programa); no sigue las recargas.
func press(m tea.Model, msgs ...tea.Msg) tui.Model {
	for _, msg := range msgs {
		var cmd tea.Cmd
		m, cmd = m.Update(msg)
		if cmd == nil {
			continue
		}
		switch out := cmd().(type) {
		case nil, tea.BatchMsg, tea.QuitMsg:
		default:
			m, _ = m.Update(out)
		}
	}
	return m.(tui.Model)
}

func loaded(src tui.Source, rec *recorder) tui.Model {
	return press(tui.New(src, rec.run, "0.1.0"), tui.Load(src))
}

func plain(m tui.Model) string { return ansi.Strip(m.Render()) }

func TestHeaderAndTabsInFransStyle(t *testing.T) {
	m := loaded(sample(), &recorder{})
	out := plain(m)
	for _, want := range []string{"◆ posta", "0.1.0", "1·Buzón (1)", "2·Dispositivos (1!)", "3·Auditoría", "4·Servicio", "5·Configuración", "6·Ayuda", "───", "#3", "Hola"} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q:\n%s", want, out)
		}
	}
	if m = press(m, key("tab")); m.Tab != tui.TabPeers {
		t.Fatalf("tab = %d", m.Tab)
	}
	if out := plain(m); !strings.Contains(out, "pendiente de aceptar aquí") || !strings.Contains(out, "de confianza") {
		t.Fatalf("dispositivos:\n%s", out)
	}
	if m = press(m, key("?")); m.Tab != tui.TabHelp || !strings.Contains(plain(m), "inbox  buzón") || !strings.Contains(plain(m), "/confiar") {
		t.Fatalf("ayuda:\n%s", plain(m))
	}
}

func TestAuditIsGroupedAndDrillsDown(t *testing.T) {
	m := press(loaded(sample(), &recorder{}), key("3"))
	out := plain(m)
	if !strings.Contains(out, "Cadena íntegra · 4 entradas") || !strings.Contains(out, "Aprobación pedida") || !strings.Contains(out, "2×") {
		t.Fatalf("resumen agrupado:\n%s", out)
	}
	if strings.Contains(out, `{"decision"`) {
		t.Fatalf("el resumen no debe mostrar JSON en crudo:\n%s", out)
	}
	m = press(m, key("enter"))
	if m.AuditLevel != tui.AuditEntries || !strings.Contains(plain(m), "#4") || !strings.Contains(plain(m), "Bash") {
		t.Fatalf("grupo:\n%s", plain(m))
	}
	m = press(m, key("enter"))
	if out := plain(m); m.AuditLevel != tui.AuditEntry || !strings.Contains(out, "decision  ask") || !strings.Contains(out, "hash") {
		t.Fatalf("entrada:\n%s", out)
	}
	if m = press(m, key("esc"), key("esc")); m.AuditLevel != tui.AuditGroups {
		t.Fatalf("esc no vuelve al resumen: %d", m.AuditLevel)
	}
}

func TestGroupAuditCountsAndOrders(t *testing.T) {
	groups := tui.GroupAudit(sample().entries)
	if len(groups) != 3 || groups[0].Label != "Aprobación pedida" || len(groups[0].Entries) != 2 || fmt.Sprint(groups[0].Details) != "[Bash Edit]" {
		t.Fatalf("grupos: %+v", groups)
	}
}

func TestDangerousActionsAskForConfirmation(t *testing.T) {
	rec := &recorder{}
	m := press(loaded(sample(), rec), key("2"), key("down"), key("a"))
	if m.Confirm == nil || len(rec.calls) != 0 {
		t.Fatalf("aceptar un dispositivo debe pedir confirmación antes de ejecutar: %v", rec.calls)
	}
	if !strings.Contains(plain(m), "¿Aceptar a «vps»") {
		t.Fatalf("confirmación:\n%s", plain(m))
	}
	if m = press(m, key("n")); m.Confirm != nil || len(rec.calls) != 0 {
		t.Fatalf("cancelar ejecutó algo: %v", rec.calls)
	}
	m = press(m, key("a"), key("s"))
	if m.Input == nil || !strings.Contains(plain(m), "Contraseña de Posta") {
		t.Fatalf("aceptar debe pedir la contraseña:\n%s", plain(m))
	}
	m = press(m, typeText("secreto123")...)
	if out := plain(m); strings.Contains(out, "secreto123") || !strings.Contains(out, "••••••••••") {
		t.Fatalf("la contraseña no debe verse:\n%s", out)
	}
	m = press(m, key("enter"))
	if rec.last() != "peers accept vps" || rec.secrets[len(rec.secrets)-1] != "secreto123" || !strings.Contains(plain(m), "Aceptar vps: ok") {
		t.Fatalf("aceptar: %v\n%s", rec.calls, plain(m))
	}
	press(m, key("v"), key("s"))
	if rec.last() != "peers revoke vps" || rec.secrets[len(rec.secrets)-1] != "" {
		t.Fatalf("revocar: %v", rec.calls)
	}
}

func TestInboxActions(t *testing.T) {
	rec := &recorder{}
	m := loaded(sample(), rec)
	press(m, key("l"))
	if rec.last() != "inbox read 3" {
		t.Fatalf("marcar leído: %v", rec.calls)
	}
	m = press(m, key("e"))
	m = press(m, typeText("vale, gracias")...)
	if !strings.Contains(plain(m), "vale, gracias█") {
		t.Fatalf("entrada de texto:\n%s", plain(m))
	}
	press(m, key("enter"))
	if rec.last() != "inbox reply 3 vale, gracias" {
		t.Fatalf("responder: %v", rec.calls)
	}
	m = press(loaded(sample(), rec), key("d"))
	if m.Confirm == nil {
		t.Fatal("borrar debe pedir confirmación")
	}
	press(m, key("s"))
	if rec.last() != "inbox delete 3" {
		t.Fatalf("borrar: %v", rec.calls)
	}
	m = press(loaded(sample(), rec), key("enter"))
	if !m.Detail || !strings.Contains(plain(m), "no son órdenes") || !strings.Contains(plain(m), "línea 2") {
		t.Fatalf("detalle:\n%s", plain(m))
	}
	press(m, key("f"))
	if rec.last() != "inbox pin 3" {
		t.Fatalf("fijar desde el detalle: %v", rec.calls)
	}
}

func TestServiceAndConfigActionsUseTheCLI(t *testing.T) {
	rec := &recorder{}
	m := press(loaded(sample(), rec), key("4"))
	if !strings.Contains(plain(m), "en marcha en 100.64.0.1:7349") {
		t.Fatalf("estado:\n%s", plain(m))
	}
	press(m, key("enter"))
	if rec.last() != "service install" {
		t.Fatalf("levantar: %v", rec.calls)
	}
	m = press(m, key("down"), key("enter"))
	if m.Confirm == nil {
		t.Fatal("parar el servicio debe pedir confirmación")
	}
	press(m, key("s"))
	if rec.last() != "service uninstall" {
		t.Fatalf("parar: %v", rec.calls)
	}

	m = press(loaded(sample(), rec), key("5"), key("down"), key("down"), key("down"), key("down")) // seguridad.perfil
	press(m, append([]tea.Msg{key("enter"), key("s")}, append(typeText("clave1234"), key("enter"))...)...)
	if rec.last() != "config set seguridad.perfil relajado" {
		t.Fatalf("perfil: %v", rec.calls)
	}
	m = press(m, key("down"), key("enter")) // seguridad.pedir_aprobacion
	if !strings.Contains(plain(m), "¿Cambiar seguridad.pedir_aprobacion a no?") {
		t.Fatalf("interruptor:\n%s", plain(m))
	}
	press(m, append([]tea.Msg{key("s")}, append(typeText("clave1234"), key("enter"))...)...)
	if rec.last() != "config set seguridad.pedir_aprobacion false" {
		t.Fatalf("interruptor: %v", rec.calls)
	}
}

func TestFailedActionShowsTheCode(t *testing.T) {
	failing := func(context.Context, string, ...string) (string, error) {
		return "", errs.New(errs.PeerNotTrusted, "pc no está emparejado")
	}
	src := sample()
	m := press(tui.New(src, failing, ""), tui.Load(src), key("2"), key("p"))
	if out := plain(m); !strings.Contains(out, "peer.not_trusted") || !m.StatusErr {
		t.Fatalf("error de acción:\n%s", out)
	}
}

func TestTamperedAuditAndLoadErrors(t *testing.T) {
	src := sample()
	src.broken = errs.New(errs.IntegrityBroken, "la entrada 1 fue modificada")
	if out := plain(press(loaded(src, &recorder{}), key("3"))); !strings.Contains(out, "3·Auditoría ⚠") || !strings.Contains(out, "integrity.broken") {
		t.Fatalf("auditoría alterada:\n%s", out)
	}
	src = sample()
	src.fail = errs.New(errs.StorageFailure, "disco lleno")
	if out := plain(loaded(src, &recorder{})); !strings.Contains(out, "storage.failure") {
		t.Fatalf("error de carga:\n%s", out)
	}
}

// Un mensaje de otro dispositivo no puede inyectar secuencias de escape.
func TestRemoteTextCannotInjectTerminalEscapes(t *testing.T) {
	src := sample()
	evil := "\x1b[2J\x1b]0;hackeado\x07texto\u202eoculto"
	src.items[0].Title, src.items[0].Body, src.items[0].FromName = evil, evil, evil
	src.devs[0].Name = evil
	m := loaded(src, &recorder{})
	for _, out := range []string{m.Render(), press(m, key("enter")).Render(), press(m, key("2")).Render()} {
		if strings.Contains(out, "\x1b[2J") || strings.Contains(out, "\x1b]0;") || strings.Contains(out, "\x07") || strings.Contains(out, "\u202e") {
			t.Fatalf("secuencia de escape remota en la salida: %q", out)
		}
	}
}

func TestQuitAndRefreshKeepCursor(t *testing.T) {
	src := sample()
	m := press(loaded(src, &recorder{}), key("down"))
	src.items = src.items[:1]
	if m = press(m, tui.Load(src)); m.Cursor[tui.TabInbox] != 0 {
		t.Fatalf("cursor fuera de rango: %d", m.Cursor[tui.TabInbox])
	}
	if _, cmd := m.Update(key("q")); cmd == nil {
		t.Fatal("q debe salir")
	}
	m = press(m, key("e"), key("q"))
	if m.Input == nil {
		t.Fatal("q dentro de un texto no debe salir")
	}
}
