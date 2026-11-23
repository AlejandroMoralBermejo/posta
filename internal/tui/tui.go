// Package tui es el panel de terminal de Posta (issues #28 y #74): buzón,
// dispositivos, auditoría, servicio, configuración y ayuda.
//
// Cada acción ejecuta EL MISMO comando de la CLI (Runner), con su
// validación y su auditoría: el panel no puede hacer nada que la CLI no
// permita. Las que cambian algo piden confirmación. /confiar no está aquí:
// la confianza es por sesión de agente y solo se concede desde ella
// (ADR 0023).
package tui

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/AlejandroMoralBermejo/posta/internal/config"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/plugins/audit"
	"github.com/AlejandroMoralBermejo/posta/plugins/inbox"
	"github.com/AlejandroMoralBermejo/posta/plugins/peers"
)

// Source es de donde el panel lee el estado.
type Source interface {
	Inbox(ctx context.Context) ([]inbox.Item, error)
	Peers(ctx context.Context) ([]peers.Record, error)
	Audit(ctx context.Context) ([]audit.Entry, error)
	Verify(ctx context.Context) (int, error)
	Config(ctx context.Context) ([]config.Entry, error)
	Status(ctx context.Context) string // estado del servicio y de la red, en texto
	Help() string                      // ayuda de la CLI
}

// Runner ejecuta un comando de la CLI y devuelve su salida. secret es la
// contraseña de Posta que el humano escribió en el panel ("" si la acción no
// la necesita).
type Runner func(ctx context.Context, secret string, args ...string) (string, error)

// Pestañas.
const (
	TabInbox = iota
	TabPeers
	TabAudit
	TabService
	TabConfig
	TabHelp
	tabCount
)

var tabNames = [tabCount]string{"Buzón", "Dispositivos", "Auditoría", "Servicio", "Configuración", "Ayuda"}

// Refresh es cada cuánto se recarga el estado.
const Refresh = 3 * time.Second

// Niveles de la pestaña de auditoría.
const (
	AuditGroups = iota
	AuditEntries
	AuditEntry
)

type dataMsg struct {
	inbox    []inbox.Item
	peers    []peers.Record
	audit    []audit.Entry
	config   []config.Entry
	status   string
	verified int
	broken   error
	err      error
}

type tickMsg struct{}

type actionMsg struct {
	label, out string
	err        error
}

// serviceAction es una entrada del menú de la pestaña Servicio.
type serviceAction struct {
	label, help, confirm string
	args                 []string
}

var serviceActions = []serviceAction{
	{label: "Levantar o reiniciar el servicio", help: "instala el arranque automático y arranca el servicio ahora",
		args: []string{"service", "install"}},
	{label: "Parar el servicio (bajar la red)", help: "deja de escuchar: no recibirás mensajes ni peticiones",
		args: []string{"service", "uninstall"}, confirm: "¿Parar el servicio? Dejarás de recibir mensajes hasta que lo levantes."},
	{label: "Comprobar la red", help: "este dispositivo y los demás de la red (Tailscale)",
		args: []string{"net", "status"}},
	{label: "Instalar Posta en Claude Code", help: "hooks del guardián, servidor MCP y comando /confiar",
		args: []string{"install", "claudecode"}},
	{label: "Desinstalar Posta de Claude Code", help: "quita los hooks (también el guardián) y el servidor MCP",
		args: []string{"uninstall", "claudecode"}, confirm: "¿Desinstalar de Claude Code? El guardián dejará de proteger sus sesiones."},
	{label: "Instalar Posta en OpenCode", help: "MCP, plugin (guardián y avisos) y /confiar; sustituye a Engram",
		args: []string{"install", "opencode"}},
	{label: "Desinstalar Posta de OpenCode", help: "quita el plugin (también el guardián), el MCP y /confiar",
		args: []string{"uninstall", "opencode"}, confirm: "¿Desinstalar de OpenCode? El guardián dejará de proteger sus sesiones."},
	{label: "Verificar la auditoría", help: "comprueba que nadie ha alterado el registro",
		args: []string{"audit", "verify"}},
}

// confirmState es una acción a la espera de «s».
type confirmState struct {
	prompt, label string
	args          []string
	secret        bool // tras confirmar, pide la contraseña de Posta
}

// inputState es un texto que se está escribiendo.
type inputState struct {
	prompt, label, value string
	build                func(string) []string
	masked               bool     // contraseña: no se muestra
	secretArgs           []string // con masked: el comando que la necesita
}

// Model es el estado del panel.
type Model struct {
	src     Source
	run     Runner
	version string
	th      theme

	Tab    int
	Cursor [tabCount]int
	Detail bool // viendo un elemento del buzón
	Scroll int  // desplazamiento en un detalle o en la ayuda

	AuditLevel  int
	AuditGroup  int
	AuditCursor int

	Confirm   *confirmState
	Input     *inputState
	Status    string
	StatusErr bool
	Running   bool

	inbox    []inbox.Item
	peers    []peers.Record
	audit    []audit.Entry
	groups   []Group
	config   []config.Entry
	status   string
	verified int
	broken   error
	err      error
	loaded   bool

	Width, Height int
}

// New crea el panel.
func New(src Source, run Runner, version string) Model {
	return Model{src: src, run: run, version: version, th: newTheme(true), Width: 100, Height: 32}
}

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
	if d.config, err = src.Config(ctx); err != nil {
		d.err = err
		return d
	}
	d.verified, d.broken = src.Verify(ctx)
	d.status = src.Status(ctx)
	return d
}

func (m Model) load() tea.Cmd { return func() tea.Msg { return Load(m.src) } }

func tick() tea.Cmd { return tea.Tick(Refresh, func(time.Time) tea.Msg { return tickMsg{} }) }

// Init carga el estado, pregunta el color de fondo y programa el refresco.
func (m Model) Init() tea.Cmd { return tea.Batch(m.load(), tick(), tea.RequestBackgroundColor) }

func (m Model) count(tab int) int {
	switch tab {
	case TabInbox:
		return len(m.inbox)
	case TabPeers:
		return len(m.peers)
	case TabAudit:
		switch m.AuditLevel {
		case AuditGroups:
			return len(m.groups)
		case AuditEntries:
			if m.AuditGroup < len(m.groups) {
				return len(m.groups[m.AuditGroup].Entries)
			}
		}
		return 0
	case TabService:
		return len(serviceActions)
	case TabConfig:
		return len(m.config)
	}
	return 0
}

// Update atiende teclas, datos y resultados de acciones.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case dataMsg:
		m.loaded = true
		m.err = msg.err
		if msg.err == nil {
			m.inbox, m.peers, m.audit, m.config = msg.inbox, msg.peers, msg.audit, msg.config
			m.status, m.verified, m.broken = msg.status, msg.verified, msg.broken
			m.groups = GroupAudit(m.audit)
		}
		m.clamp()
		return m, nil
	case tickMsg:
		if m.Running || m.Confirm != nil || m.Input != nil {
			return m, tick() // no recargar a mitad de una acción
		}
		return m, tea.Batch(m.load(), tick())
	case actionMsg:
		m.Running = false
		m.StatusErr = msg.err != nil
		if msg.err != nil {
			code, _ := errs.CodeOf(msg.err)
			m.Status = msg.label + ": " + code.String() + " — " + oneLine(message(msg.err), 160)
		} else {
			m.Status = msg.label + ": " + firstLine(msg.out, "hecho")
		}
		return m, m.load()
	case tea.BackgroundColorMsg:
		m.th = newTheme(msg.IsDark())
		return m, nil
	case tea.WindowSizeMsg:
		m.Width, m.Height = msg.Width, msg.Height
		return m, nil
	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		if m.Input != nil {
			return m.inputKey(msg)
		}
		if m.Confirm != nil {
			return m.confirmKey(msg.String())
		}
		return m.key(msg.String())
	}
	return m, nil
}

func firstLine(s, def string) string {
	for _, l := range strings.Split(Clean(s), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return oneLine(l, 160)
		}
	}
	return def
}

func (m *Model) clamp() {
	for t := range m.Cursor {
		if t == TabHelp {
			continue
		}
		n := m.count(t)
		if t == TabAudit {
			n = len(m.groups)
		}
		m.Cursor[t] = max(0, min(m.Cursor[t], n-1))
	}
	if m.AuditGroup >= len(m.groups) {
		m.AuditLevel, m.AuditGroup, m.AuditCursor = AuditGroups, 0, 0
	}
	if m.Detail && len(m.inbox) == 0 {
		m.Detail = false
	}
}

// exec lanza un comando de la CLI en segundo plano.
func (m Model) exec(label string, args []string) (Model, tea.Cmd) {
	return m.execSecret(label, args, "")
}

// execSecret lanza un comando que necesita la contraseña de Posta.
func (m Model) execSecret(label string, args []string, secret string) (Model, tea.Cmd) {
	m.Running, m.Status, m.StatusErr = true, label+"…", false
	run := m.run
	return m, func() tea.Msg {
		if run == nil {
			return actionMsg{label: label, err: errs.New(errs.Internal, "el panel no puede ejecutar acciones")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		out, err := run(ctx, secret, args...)
		return actionMsg{label: label, out: out, err: err}
	}
}

// askSecret pide confirmación y, después, la contraseña de Posta.
func (m Model) askSecret(prompt, label string, args []string) (tea.Model, tea.Cmd) {
	m.Confirm = &confirmState{prompt: prompt + " (pedirá la contraseña de Posta)", label: label, args: args, secret: true}
	return m, nil
}

// ask pide confirmación (si hace falta) y ejecuta.
func (m Model) ask(prompt, label string, args []string) (tea.Model, tea.Cmd) {
	if prompt == "" {
		return m.exec(label, args)
	}
	m.Confirm = &confirmState{prompt: prompt, label: label, args: args}
	return m, nil
}

func (m Model) confirmKey(k string) (tea.Model, tea.Cmd) {
	c := m.Confirm
	switch k {
	case "s", "S", "y", "Y", "enter":
		m.Confirm = nil
		if c.secret {
			m.Input = &inputState{prompt: "Contraseña de Posta:", label: c.label, masked: true, secretArgs: c.args}
			return m, nil
		}
		return m.exec(c.label, c.args)
	case "n", "N", "esc", "q":
		m.Confirm = nil
		m.Status, m.StatusErr = "Cancelado.", false
	}
	return m, nil
}

func (m Model) inputKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	in := *m.Input
	switch msg.String() {
	case "esc":
		m.Input = nil
		m.Status, m.StatusErr = "Cancelado.", false
		return m, nil
	case "enter":
		m.Input = nil
		if in.masked {
			if in.value == "" {
				m.Status, m.StatusErr = "Cancelado (sin contraseña).", false
				return m, nil
			}
			return m.execSecret(in.label, in.secretArgs, in.value)
		}
		v := strings.TrimSpace(in.value)
		if v == "" {
			m.Status, m.StatusErr = "Cancelado (vacío).", false
			return m, nil
		}
		return m.exec(in.label, in.build(v))
	case "backspace":
		if r := []rune(in.value); len(r) > 0 {
			in.value = string(r[:len(r)-1])
		}
	default:
		if msg.Text != "" && len([]rune(in.value)) < 2000 {
			if in.masked {
				in.value += msg.Text // la contraseña se guarda tal cual (no se muestra)
			} else {
				in.value += Clean(strings.ReplaceAll(msg.Text, "\n", " "))
			}
		}
	}
	m.Input = &in
	return m, nil
}

func (m Model) key(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "q":
		return m, tea.Quit
	case "r":
		m.Status = ""
		return m, m.load()
	case "?":
		m.Tab, m.Detail = TabHelp, false
		return m, nil
	}
	if m.Detail {
		return m.detailKey(k)
	}
	if m.Tab == TabAudit && m.AuditLevel > AuditGroups {
		return m.auditKey(k)
	}
	switch k {
	case "tab", "right":
		m.Tab = (m.Tab + 1) % tabCount
		return m, nil
	case "shift+tab", "left":
		m.Tab = (m.Tab + tabCount - 1) % tabCount
		return m, nil
	case "1", "2", "3", "4", "5", "6":
		m.Tab = int(k[0] - '1')
		return m, nil
	case "down", "j":
		if m.Tab == TabHelp {
			m.Cursor[TabHelp]++
		} else {
			m.Cursor[m.Tab] = min(m.Cursor[m.Tab]+1, max(0, m.count(m.Tab)-1))
		}
		return m, nil
	case "up", "k":
		m.Cursor[m.Tab] = max(0, m.Cursor[m.Tab]-1)
		return m, nil
	}
	switch m.Tab {
	case TabInbox:
		return m.inboxKey(k)
	case TabPeers:
		return m.peerKey(k)
	case TabAudit:
		return m.auditKey(k)
	case TabService:
		if k == "enter" {
			a := serviceActions[m.Cursor[TabService]]
			return m.ask(a.confirm, a.label, a.args)
		}
	case TabConfig:
		return m.configKey(k)
	}
	return m, nil
}

func (m Model) selectedItem() (inbox.Item, bool) {
	if len(m.inbox) == 0 {
		return inbox.Item{}, false
	}
	return m.inbox[m.Cursor[TabInbox]], true
}

func (m Model) inboxKey(k string) (tea.Model, tea.Cmd) {
	it, ok := m.selectedItem()
	if !ok {
		return m, nil
	}
	id := strconv.FormatInt(it.ID, 10)
	switch k {
	case "enter":
		m.Detail, m.Scroll = true, 0
	case "l":
		return m.exec("Marcar #"+id+" como leído", []string{"inbox", "read", id})
	case "f":
		return m.exec("Fijar #"+id, []string{"inbox", "pin", id})
	case "e":
		m.Input = &inputState{prompt: "Respuesta a #" + id + " (" + Clean(it.FromName) + "):", label: "Responder a #" + id,
			build: func(v string) []string { return []string{"inbox", "reply", id, v} }}
	case "d":
		return m.ask("¿Borrar #"+id+" «"+oneLine(it.Title, 40)+"» del buzón?", "Borrar #"+id, []string{"inbox", "delete", id})
	}
	return m, nil
}

func (m Model) detailKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "esc", "backspace", "left":
		m.Detail, m.Scroll = false, 0
	case "down", "j":
		m.Scroll++
	case "up", "k":
		m.Scroll = max(0, m.Scroll-1)
	default:
		if k == "enter" {
			return m, nil
		}
		return m.inboxKey(k) // las acciones también valen desde el detalle
	}
	return m, nil
}

func (m Model) peerKey(k string) (tea.Model, tea.Cmd) {
	if k == "n" {
		m.Input = &inputState{prompt: "Dispositivo con el que emparejar (nombre en la red):", label: "Pedir emparejamiento",
			build: func(v string) []string { return []string{"peers", "pair", v} }}
		return m, nil
	}
	if len(m.peers) == 0 {
		return m, nil
	}
	p := m.peers[m.Cursor[TabPeers]]
	name := Clean(p.Name)
	switch k {
	case "a":
		return m.askSecret("¿Aceptar a «"+name+"» ("+Clean(p.User)+")? Podrá enviarte mensajes y pedirte contexto.", "Aceptar "+name, []string{"peers", "accept", p.Name})
	case "b":
		if p.State == peers.StateBlocked {
			return m.askSecret("¿Sacar a «"+name+"» de la lista negra? Podrá volver a pedir emparejamiento.", "Desbloquear "+name, []string{"peers", "unblock", p.Name})
		}
		return m.ask("¿Poner a «"+name+"» en la lista negra? Se rechazará todo lo suyo, sin avisar.", "Bloquear "+name, []string{"peers", "block", p.Name})
	case "x":
		return m.ask("¿Rechazar la solicitud de «"+name+"»?", "Rechazar "+name, []string{"peers", "reject", p.Name})
	case "v":
		return m.ask("¿Revocar la confianza en «"+name+"»? Dejará de poder escribirte al momento.", "Revocar "+name, []string{"peers", "revoke", p.Name})
	case "p":
		return m.exec("Ping a "+name, []string{"net", "ping", p.Name})
	case "g":
		if p.Gold {
			return m.ask("¿Quitar a «"+name+"» de la lista dorada? Volverá a preguntarte antes de actuar sobre lo que envíe.", "Quitar "+name+" de la lista dorada", []string{"peers", "ungold", p.Name})
		}
		return m.askSecret("¿Poner a «"+name+"» en la lista dorada? Sus agentes podrán pedir cosas sin que el tuyo te pregunte (salvo lo sensible). Úsalo solo con TUS dispositivos.", "Lista dorada: "+name, []string{"peers", "gold", p.Name})
	}
	return m, nil
}

func (m Model) auditKey(k string) (tea.Model, tea.Cmd) {
	switch m.AuditLevel {
	case AuditGroups:
		if k == "enter" && len(m.groups) > 0 {
			m.AuditLevel, m.AuditGroup, m.AuditCursor = AuditEntries, m.Cursor[TabAudit], 0
		}
		if k == "v" {
			return m.exec("Verificar la auditoría", []string{"audit", "verify"})
		}
	case AuditEntries:
		switch k {
		case "enter":
			m.AuditLevel = AuditEntry
		case "esc", "backspace", "left":
			m.AuditLevel = AuditGroups
		case "down", "j":
			m.AuditCursor = min(m.AuditCursor+1, max(0, len(m.groups[m.AuditGroup].Entries)-1))
		case "up", "k":
			m.AuditCursor = max(0, m.AuditCursor-1)
		}
	case AuditEntry:
		if k == "esc" || k == "backspace" || k == "left" {
			m.AuditLevel = AuditEntries
		}
	}
	return m, nil
}

func (m Model) configKey(k string) (tea.Model, tea.Cmd) {
	if k != "enter" || len(m.config) == 0 {
		return m, nil
	}
	e := m.config[m.Cursor[TabConfig]]
	ask := m.ask
	if strings.HasPrefix(e.Key, "seguridad.") {
		ask = m.askSecret // los cambios de seguridad piden la contraseña de Posta
	}
	switch {
	case e.Key == "seguridad.perfil":
		next := nextProfile(e.Value)
		return ask("¿Cambiar el perfil de seguridad a «"+next+"»? Ajusta todos los interruptores.", "Perfil "+next, []string{"config", "set", e.Key, next})
	case e.Value == "true" || e.Value == "false":
		next := "false"
		if e.Value == "false" {
			next = "true"
		}
		return ask("¿Cambiar "+e.Key+" a "+yesNo(next)+"?", e.Key+" → "+yesNo(next), []string{"config", "set", e.Key, next})
	default:
		key := e.Key
		m.Input = &inputState{prompt: key + " (ahora: " + e.Value + "):", label: "Cambiar " + key, value: e.Value,
			build: func(v string) []string { return []string{"config", "set", key, v} }}
	}
	return m, nil
}

func nextProfile(cur string) string {
	ps := config.Profiles()
	for i, p := range ps {
		if p == cur {
			return ps[(i+1)%len(ps)]
		}
	}
	return config.ProfileBalanced
}

func yesNo(v string) string {
	if v == "true" {
		return "sí"
	}
	return "no"
}

// Clean quita los caracteres de control de un texto recibido de otro
// dispositivo: un mensaje no puede mover el cursor, borrar la pantalla ni
// cambiar el título del terminal con secuencias de escape.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) || r == '‮' || r == '‭' || r == '⁦' || r == '⁧' || r == '⁨' || r == '⁩' {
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
