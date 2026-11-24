// Package inbox es el buzón de Posta (ADR 0004, ADR 0005): recibe traspasos
// y mensajes de dispositivos emparejados, los guarda como volátiles
// (desaparecen al reiniciar el ordenador) y los entrega al agente siempre
// envueltos como información externa (untrusted.Wrap).
//
// Los traspasos se guardan además como memoria volátil, para que mem_search
// los encuentre mientras el equipo esté encendido; fijarlos los convierte en
// memoria permanente.
package inbox

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/untrusted"
)

// KindDeliver es la petición que entrega algo al buzón de otro dispositivo.
const KindDeliver = "inbox.deliver.v1"

// Tipos de contenido.
const (
	TypeHandoff = "traspaso"
	TypeMessage = "mensaje"
)

// MaxBody limita el tamaño de lo recibido.
const MaxBody = 256 << 10

// Delivery es lo que viaja entre dispositivos.
type Delivery struct {
	Type    string `json:"type"`               // traspaso | mensaje
	Title   string `json:"title"`              // asunto
	Body    string `json:"body"`               // contenido
	Project string `json:"project,omitempty"`  // proyecto del remitente (traspasos)
	ReplyTo int64  `json:"reply_to,omitempty"` // id del mensaje al que responde (en el buzón del destinatario)
	// Direcciones de sesión de agente (varios agentes por dispositivo):
	To          string `json:"to,omitempty"`           // sesión destino: su nombre o su id (vacío: cualquiera)
	FromSession string `json:"from_session,omitempty"` // id de la sesión que envía
	// MsgID identifica la entrega: si se repite (un reintento), no se duplica.
	MsgID string `json:"msg_id,omitempty"`
}

// Item es un elemento del buzón.
type Item struct {
	ID          int64
	Type        string
	Title       string
	Body        string
	Project     string
	ReplyTo     int64
	To          string // sesión destino (nombre o id); vacío: cualquiera del dispositivo
	FromSession string // id de la sesión que lo envió
	MsgID       string // id de la entrega (idempotencia)
	FromID      string
	FromName    string
	FromUser    string
	BootID      string
	ReceivedAt  time.Time
	ReadAt      time.Time // cero si no se ha leído
	Pinned      bool
	MemoryID    int64 // memoria volátil asociada (traspasos)
}

// Memory es lo que el buzón usa de la memoria.
type Memory interface {
	Save(ctx context.Context, in storage.NewObservation) (storage.Observation, error)
	Pin(ctx context.Context, id int64) error
}

// Namer devuelve el nombre actual de una sesión de agente (o "" si no se
// conoce). Lo aporta el adaptador del agente (en Claude Code, el título de
// la sesión); el buzón no sabe de agentes concretos.
type Namer func(ctx context.Context, sessionID string) string

// Service es el buzón de este dispositivo.
type Service struct {
	store    Store
	memory   Memory
	boot     func() (string, error)
	now      func() time.Time
	namer    Namer
	resolver Resolver
	sessions Sessions
	gold     func(fromID string) bool
}

// SetGold indica cómo saber si un dispositivo (por su id verificado) está en
// la lista dorada del usuario.
func (s *Service) SetGold(g func(fromID string) bool) { s.gold = g }

// SetNamer configura cómo resolver el nombre de una sesión (para --me).
func (s *Service) SetNamer(n Namer) { s.namer = n }

// Resolver convierte una dirección (id o nombre de sesión) en el id de una
// sesión de ESTE dispositivo, o "" si no hay ninguna. Lo aporta el
// adaptador del agente.
type Resolver func(ctx context.Context, addr string) string

// SetResolver configura la deducción del remitente al responder.
func (s *Service) SetResolver(r Resolver) { s.resolver = r }

// Reply responde a un elemento del buzón: al mismo dispositivo y, si el
// original venía de una sesión concreta, a esa sesión. Si me está vacío y
// el original iba dirigido a una sesión de este dispositivo (por id o por
// nombre), se usa el id de esa sesión como remitente.
func (s *Service) Reply(ctx context.Context, net transport.Transport, id int64, text, me string) (transport.Peer, int64, string, error) {
	it, err := s.store.Get(ctx, id)
	if err != nil {
		return transport.Peer{}, 0, "", err
	}
	if me == "" && it.To != "" && s.resolver != nil {
		me = s.resolver(ctx, it.To)
	}
	title := it.Title
	if !strings.HasPrefix(title, "Re: ") {
		title = "Re: " + title
	}
	p, rid, err := Send(ctx, net, it.FromName, Delivery{Type: TypeMessage, Title: title, Body: text, To: it.FromSession, FromSession: me})
	return p, rid, me, err
}

// Filter selecciona elementos del buzón.
type Filter struct {
	Unread bool   // solo sin leer
	Me     string // id de MI sesión: solo lo dirigido a ella (por id o por su nombre)
	From   string // dispositivo o sesión de origen
	Text   string // contiene este texto (título o contenido)
}

// minIDPrefix es la longitud mínima de un id abreviado (como en git).
const minIDPrefix = 8

func sameID(full, given string) bool {
	given = strings.TrimSpace(given)
	return given != "" && (strings.EqualFold(full, given) || (len(given) >= minIDPrefix && strings.HasPrefix(strings.ToLower(full), strings.ToLower(given))))
}

// matcher prepara el filtro (resuelve el nombre de mi sesión una vez).
func (s *Service) matcher(ctx context.Context, f Filter) func(Item) bool {
	myName := ""
	if f.Me != "" && s.namer != nil {
		myName = strings.TrimSpace(s.namer(ctx, f.Me))
	}
	text := strings.ToLower(strings.TrimSpace(f.Text))
	return func(it Item) bool {
		if f.Unread && !it.ReadAt.IsZero() {
			return false
		}
		if f.Me != "" {
			forMe := it.To != "" && (sameID(f.Me, it.To) || (myName != "" && strings.EqualFold(it.To, myName)))
			if !forMe {
				return false
			}
		}
		if f.From != "" && !strings.EqualFold(it.FromName, f.From) && !sameID(it.FromSession, f.From) {
			return false
		}
		if text != "" && !strings.Contains(strings.ToLower(it.Title+"\n"+it.Body), text) {
			return false
		}
		return true
	}
}

// Find devuelve los elementos que cumplen el filtro (más recientes primero).
func (s *Service) Find(ctx context.Context, f Filter) ([]Item, error) {
	items, err := s.store.List(ctx, f.Unread)
	if err != nil {
		return nil, err
	}
	match := s.matcher(ctx, f)
	var out []Item
	for _, it := range items {
		if match(it) {
			out = append(out, it)
		}
	}
	return out, nil
}

// New crea el buzón. boot devuelve el id de arranque actual.
func New(store Store, memory Memory, boot func() (string, error), now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{store: store, memory: memory, boot: boot, now: now}
}

func validate(d Delivery) (Delivery, error) {
	d.Title = strings.TrimSpace(d.Title)
	switch {
	case d.Type != TypeHandoff && d.Type != TypeMessage:
		return d, errs.Newf(errs.Invalid, "tipo %q: se espera %q o %q", d.Type, TypeHandoff, TypeMessage)
	case strings.TrimSpace(d.Body) == "":
		return d, errs.New(errs.Invalid, "contenido vacío")
	case len(d.Body) > MaxBody:
		return d, errs.Newf(errs.Invalid, "contenido de más de %d bytes", MaxBody)
	}
	if d.Title == "" {
		if d.Type == TypeHandoff {
			d.Title = "Traspaso"
		} else {
			d.Title = "Mensaje"
		}
	}
	return d, nil
}

// Receive guarda lo que llega de un dispositivo (ya filtrado por confianza).
func (s *Service) Receive(ctx context.Context, from transport.Peer, d Delivery) (Item, error) {
	d, err := validate(d)
	if err != nil {
		return Item{}, err
	}
	if err := s.checkAddressee(ctx, strings.TrimSpace(d.To)); err != nil {
		return Item{}, err
	}
	if d.MsgID != "" {
		if existing, ok, err := s.store.FindByMsgID(ctx, from.ID, d.MsgID); err != nil {
			return Item{}, err
		} else if ok {
			return existing, nil // reintento de una entrega ya recibida
		}
	}
	boot, err := s.boot()
	if err != nil {
		return Item{}, errs.Wrap(errs.Internal, err, "id de arranque")
	}
	it := Item{MsgID: d.MsgID, Type: d.Type, Title: d.Title, Body: d.Body, Project: d.Project, ReplyTo: d.ReplyTo,
		To: strings.TrimSpace(d.To), FromSession: strings.TrimSpace(d.FromSession), FromID: from.ID, FromName: from.Name, FromUser: from.User, BootID: boot, ReceivedAt: s.now().UTC()}
	if d.Type == TypeHandoff && d.Project != "" {
		o, err := s.memory.Save(ctx, storage.NewObservation{
			Type: "handoff", Title: "Traspaso de " + from.Name + ": " + d.Title, Content: d.Body, Project: d.Project,
			Origin: from.Name, Person: from.User, BootID: boot, Volatile: true,
		})
		if err != nil {
			return Item{}, err
		}
		it.MemoryID = o.ID
	}
	return s.store.Add(ctx, it)
}

// Handle atiende inbox.deliver.v1. Debe ir detrás del filtro de confianza.
func (s *Service) Handle(ctx context.Context, from transport.Peer, req transport.Request) (transport.Response, error) {
	var d Delivery
	if err := json.Unmarshal(req.Payload, &d); err != nil {
		return transport.Response{}, errs.Wrap(errs.Invalid, err, "entrega mal formada")
	}
	it, err := s.Receive(ctx, from, d)
	if err != nil {
		return transport.Response{}, err
	}
	b, _ := json.Marshal(map[string]int64{"id": it.ID})
	return transport.Response{Payload: b}, nil
}

// Get devuelve un elemento sin marcarlo como leído (sin envolver: solo para
// metadatos como el remitente; el contenido se entrega con Read).
func (s *Service) Get(ctx context.Context, id int64) (Item, error) { return s.store.Get(ctx, id) }

// List devuelve el buzón (más recientes primero).
func (s *Service) List(ctx context.Context, unreadOnly bool) ([]Item, error) {
	return s.store.List(ctx, unreadOnly)
}

// Read devuelve un elemento envuelto como información externa y lo marca
// como leído. Es la ÚNICA forma de obtener el contenido para un agente.
func (s *Service) Read(ctx context.Context, id int64) (Item, string, error) {
	it, err := s.store.Get(ctx, id)
	if err != nil {
		return Item{}, "", err
	}
	if it.ReadAt.IsZero() {
		it.ReadAt = s.now().UTC()
		if err := s.store.MarkRead(ctx, id, it.ReadAt); err != nil {
			return Item{}, "", err
		}
	}
	return it, WrapItem(it, s.gold != nil && s.gold(it.FromID)), nil
}

// Wrap envuelve un elemento para entregarlo a un agente.
func Wrap(it Item) string { return WrapItem(it, false) }

// WrapItem envuelve un elemento; gold: viene de la lista dorada.
func WrapItem(it Item, gold bool) string {
	body := it.Body
	if it.ReplyTo != 0 {
		body = "(responde a tu mensaje #" + itoa(it.ReplyTo) + ")\n" + body
	}
	head := "Asunto: " + it.Title + "\n"
	if it.FromSession != "" {
		head += "De la sesión: " + it.FromSession + "\n"
	}
	if it.To != "" {
		head += "Para: " + it.To + "\n"
	}
	return untrusted.Wrap(untrusted.Content{Kind: it.Type, Origin: it.FromName, User: it.FromUser,
		ReceivedAt: it.ReceivedAt, Trusted: true, Gold: gold, Body: head + "\n" + body})
}

func newMsgID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

// Pin conserva un elemento tras reiniciar: los traspasos pasan a memoria
// permanente; los mensajes se guardan como memoria nueva.
// Delete borra un elemento del buzón. Su copia volátil en la memoria (si no
// está fijado) se purga igualmente al reiniciar.
func (s *Service) Delete(ctx context.Context, id int64) error { return s.store.Delete(ctx, id) }

func (s *Service) Pin(ctx context.Context, id int64, project string) (Item, error) {
	it, err := s.store.Get(ctx, id)
	if err != nil {
		return Item{}, err
	}
	switch {
	case it.MemoryID != 0:
		if err := s.memory.Pin(ctx, it.MemoryID); err != nil {
			return Item{}, err
		}
	default:
		if it.Project != "" {
			project = it.Project
		}
		if project == "" {
			return Item{}, errs.New(errs.Invalid, "falta el proyecto en el que guardar el mensaje")
		}
		o, err := s.memory.Save(ctx, storage.NewObservation{Type: it.Type, Title: it.Title + " (de " + it.FromName + ")",
			Content: it.Body, Project: project, Origin: it.FromName, Person: it.FromUser})
		if err != nil {
			return Item{}, err
		}
		it.MemoryID = o.ID
	}
	it.Pinned = true
	return it, s.store.SetPinned(ctx, id, it.MemoryID)
}

// Purge borra lo recibido en arranques anteriores (salvo lo fijado).
func (s *Service) Purge(ctx context.Context, currentBoot string) (int, error) {
	return s.store.Purge(ctx, currentBoot)
}

// WaitOptions filtra la espera.
type WaitOptions struct {
	// After, si no es 0, espera elementos con id mayor. Si es 0, devuelve el
	// primer elemento SIN LEER (aunque ya estuviera antes de empezar a
	// esperar): así no se pierde nada que llegue justo antes de escuchar.
	After  int64
	Filter Filter        // destinatario (--me), origen y texto
	Poll   time.Duration // cada cuánto se consulta el buzón (por defecto 1 s)
}

// Wait bloquea hasta que hay un elemento que cumple el filtro y lo devuelve
// leído y envuelto. Si ctx termina antes, devuelve errs.Timeout.
// Consulta la base del buzón periódicamente: así funciona igual en los tres
// sistemas aunque quien recibe sea otro proceso (el servicio residente).
func (s *Service) Wait(ctx context.Context, o WaitOptions) (Item, string, error) {
	if o.Poll <= 0 {
		o.Poll = time.Second
	}
	o.Filter.Unread = false // la novedad la decide After o «sin leer», abajo
	filter := s.matcher(ctx, o.Filter)
	match := func(it Item) bool {
		if !filter(it) {
			return false
		}
		if o.After != 0 {
			return it.ID > o.After
		}
		return it.ReadAt.IsZero()
	}
	tick := time.NewTicker(o.Poll)
	defer tick.Stop()
	for {
		items, err := s.store.List(ctx, false)
		if err != nil {
			if ctx.Err() != nil {
				return Item{}, "", errs.New(errs.Timeout, "no llegó nada nuevo al buzón")
			}
			return Item{}, "", err
		}
		for i := len(items) - 1; i >= 0; i-- { // el más antiguo primero
			if match(items[i]) {
				return s.Read(ctx, items[i].ID)
			}
		}
		select {
		case <-ctx.Done():
			return Item{}, "", errs.New(errs.Timeout, "no llegó nada nuevo al buzón")
		case <-tick.C:
		}
	}
}

// Send entrega algo en el buzón de otro dispositivo.
func Send(ctx context.Context, net transport.Transport, to string, d Delivery) (transport.Peer, int64, error) {
	d, err := validate(d)
	if err != nil {
		return transport.Peer{}, 0, err
	}
	p, err := net.Resolve(ctx, to)
	if err != nil {
		return transport.Peer{}, 0, err
	}
	if d.MsgID == "" {
		d.MsgID = newMsgID()
	}
	b, _ := json.Marshal(d)
	resp, err := net.Send(ctx, p, transport.Request{Kind: KindDeliver, Payload: b})
	if err != nil {
		return p, 0, err
	}
	var r struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(resp.Payload, &r)
	return p, r.ID, nil
}
