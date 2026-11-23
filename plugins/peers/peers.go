// Package peers implementa el emparejamiento entre dispositivos (capa 1 de
// seguridad, ADR 0010; decisión del Piloto: aprobación explícita para todos
// los dispositivos, también los propios).
//
// Flujo:
//  1. En A: `posta peers pair B`. A envía peers.pair_request.v1 a B y, si B
//     lo recibe, A confía en B (la intención es suya).
//  2. B guarda la solicitud como pendiente. En B: `posta peers accept A`.
//     B confía en A y avisa a A con peers.pair_accept.v1.
//
// No hay código de verificación: la identidad la garantiza la red (WhoIs) y
// no se puede suplantar. La clave de un par es el id estable del nodo, no su
// nombre.
//
// Gate envuelve el servidor: sin confianza solo pasan el ping y las
// solicitudes de emparejamiento; lo demás se rechaza con peer.not_trusted.
package peers

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/events"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/plugin"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
)

// Tipos de petición del protocolo de emparejamiento.
const (
	KindPairRequest = "peers.pair_request.v1"
	KindPairAccept  = "peers.pair_accept.v1"
	// KindAlias anuncia el alias de un dispositivo a sus pares de confianza.
	KindAlias = "peers.alias.v1"
)

// MaxPending limita las solicitudes pendientes (nadie puede llenar la lista).
const MaxPending = 20

// Service gestiona los pares de este dispositivo.
type Service struct {
	store   Store
	net     transport.Transport
	now     func() time.Time
	publish func(ctx context.Context, name events.Name, payload any)
	// pairingOpen: si devuelve false, no se admiten solicitudes nuevas.
	pairingOpen func() bool
	alias       func() string
}

var aliasPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// ValidAlias indica si un alias tiene la forma permitida: minúsculas,
// dígitos y guiones, de 1 a 32 caracteres.
func ValidAlias(a string) bool { return aliasPattern.MatchString(a) }

type hello struct {
	Alias string `json:"alias,omitempty"`
}

func (s *Service) ownAlias() string {
	if s.alias == nil {
		return ""
	}
	if a := strings.ToLower(strings.TrimSpace(s.alias())); ValidAlias(a) {
		return a
	}
	return ""
}

func (s *Service) helloPayload() []byte {
	b, _ := json.Marshal(hello{Alias: s.ownAlias()})
	return b
}

func readAlias(payload []byte) string {
	var h hello
	_ = json.Unmarshal(payload, &h)
	return strings.ToLower(strings.TrimSpace(h.Alias))
}

// acceptAlias decide qué alias se guarda para el par r. Un alias nunca
// puede hacerse pasar por otro: si no es válido o coincide con el nombre de
// cualquier dispositivo de la red, o con el nombre o alias de otro par, se
// ignora. Así «posta send pc» siempre va al dispositivo que se llama pc.
func (s *Service) acceptAlias(ctx context.Context, r Record, alias string) string {
	if alias == "" || !ValidAlias(alias) || strings.EqualFold(alias, r.Name) {
		return ""
	}
	all, err := s.store.List(ctx)
	if err != nil {
		return ""
	}
	for _, o := range all {
		if o.ID != r.ID && (strings.EqualFold(o.Name, alias) || strings.EqualFold(o.Alias, alias)) {
			return ""
		}
	}
	if s.net != nil {
		devs, err := s.net.Devices(ctx)
		if err != nil {
			return "" // sin poder comprobarlo, no se acepta (seguro)
		}
		if self, err := s.net.Self(ctx); err == nil {
			devs = append(devs, self) // tampoco puede llamarse como este dispositivo
		} else {
			return ""
		}
		for _, d := range devs {
			if d.ID != r.ID && (strings.EqualFold(d.Name, alias) || strings.EqualFold(strings.Split(d.DNSName, ".")[0], alias)) {
				return ""
			}
		}
	}
	return alias
}

// Announce envía el alias actual a todos los pares de confianza (lo mejor
// posible: los que no respondan lo recibirán al emparejarse de nuevo).
// Devuelve a cuántos llegó.
func (s *Service) Announce(ctx context.Context) (int, error) {
	all, err := s.store.List(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range all {
		if r.State != StateTrusted {
			continue
		}
		to := transport.Peer{ID: r.ID, Name: r.Name, DNSName: r.DNSName, User: r.User, Addr: r.Addr}
		if _, err := s.net.Send(ctx, to, transport.Request{Kind: KindAlias, Payload: s.helloPayload()}); err == nil {
			n++
		}
	}
	return n, nil
}

// HandleAlias guarda el alias que anuncia un par de confianza.
func (s *Service) HandleAlias(ctx context.Context, from transport.Peer, req transport.Request) (transport.Response, error) {
	cur, ok, err := s.store.Get(ctx, from.ID)
	if err != nil {
		return transport.Response{}, err
	}
	if !ok || cur.State != StateTrusted {
		return transport.Response{}, errs.New(errs.PeerNotTrusted, "solo los pares de confianza anuncian alias")
	}
	cur.Alias = s.acceptAlias(ctx, cur, readAlias(req.Payload))
	if _, err := s.upsert(ctx, cur); err != nil {
		return transport.Response{}, err
	}
	return reply("ok")
}

// ResolveAlias devuelve el nombre real del par de confianza con ese alias,
// o "" si no hay ninguno.
func (s *Service) ResolveAlias(ctx context.Context, alias string) string {
	all, err := s.store.List(ctx)
	if err != nil {
		return ""
	}
	for _, r := range all {
		if r.State == StateTrusted && r.Alias != "" && strings.EqualFold(r.Alias, strings.TrimSpace(alias)) {
			return r.Name
		}
	}
	return ""
}

// Option configura el servicio.
type Option func(*Service)

// WithAlias indica el alias de este dispositivo, que se anuncia al
// emparejarse y con Announce (configuración identidad.alias).
func WithAlias(alias func() string) Option { return func(s *Service) { s.alias = alias } }

// WithPairingOpen indica si se admiten solicitudes de emparejamiento nuevas
// (configuración seguridad.aceptar_emparejamientos). Por defecto, sí.
func WithPairingOpen(open func() bool) Option { return func(s *Service) { s.pairingOpen = open } }

// Rejected es el contenido de par.rechazado.v1.
type Rejected struct {
	Name string `json:"name"`
	User string `json:"user"`
	Kind string `json:"kind"`
}

// WithClock sustituye el reloj.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

// WithPublisher publica eventos de confianza (par.emparejado.v1, par.revocado.v1).
func WithPublisher(p func(ctx context.Context, name events.Name, payload any)) Option {
	return func(s *Service) { s.publish = p }
}

// New crea el servicio.
func New(store Store, net transport.Transport, opts ...Option) *Service {
	s := &Service{store: store, net: net, now: time.Now, publish: func(context.Context, events.Name, any) {}}
	for _, o := range opts {
		o(s)
	}
	return s
}

func record(p transport.Peer) Record {
	return Record{ID: p.ID, Name: p.Name, DNSName: p.DNSName, User: p.User, Addr: p.Addr}
}

// upsert guarda un par conservando su fecha de alta.
func (s *Service) upsert(ctx context.Context, r Record) (Record, error) {
	now := s.now().UTC()
	if old, ok, err := s.store.Get(ctx, r.ID); err != nil {
		return r, err
	} else if ok {
		r.CreatedAt = old.CreatedAt
	} else {
		r.CreatedAt = now
	}
	r.UpdatedAt = now
	return r, s.store.Put(ctx, r)
}

// IsTrusted indica si el dispositivo (por su id estable) es de confianza.
func (s *Service) IsTrusted(ctx context.Context, id string) (bool, error) {
	r, ok, err := s.store.Get(ctx, id)
	return ok && r.State == StateTrusted, err
}

// List devuelve todos los pares conocidos.
func (s *Service) List(ctx context.Context) ([]Record, error) { return s.store.List(ctx) }

// Pending devuelve las solicitudes por aceptar.
func (s *Service) Pending(ctx context.Context) ([]Record, error) {
	all, err := s.store.List(ctx)
	var out []Record
	for _, r := range all {
		if r.State == StatePending {
			out = append(out, r)
		}
	}
	return out, err
}

// find busca un par conocido por nombre, nombre completo, dirección o id.
func (s *Service) find(ctx context.Context, name string) (Record, error) {
	all, err := s.store.List(ctx)
	if err != nil {
		return Record{}, err
	}
	for _, r := range all {
		if transport.Match(transport.Peer{ID: r.ID, Name: r.Name, DNSName: r.DNSName, Addr: r.Addr}, name) ||
			(r.Alias != "" && strings.EqualFold(r.Alias, strings.TrimSpace(name))) {
			return r, nil
		}
	}
	return Record{}, errs.Newf(errs.PeerNotFound, "%q", name)
}

// Pair pide emparejarse con otro dispositivo. Si la solicitud llega, este
// dispositivo pasa a confiar en él.
func (s *Service) Pair(ctx context.Context, name string) (Record, error) {
	to, err := s.net.Resolve(ctx, name)
	if err != nil {
		return Record{}, err
	}
	self, err := s.net.Self(ctx)
	if err != nil {
		return Record{}, err
	}
	if to.ID == self.ID {
		return Record{}, errs.New(errs.PeerIsSelf, name)
	}
	resp, err := s.net.Send(ctx, to, transport.Request{Kind: KindPairRequest, Payload: s.helloPayload()})
	if err != nil {
		return Record{}, err
	}
	var a ack
	_ = json.Unmarshal(resp.Payload, &a)
	r := record(to)
	r.Alias = s.acceptAlias(ctx, r, strings.ToLower(strings.TrimSpace(a.Alias)))
	r.State = StateTrusted
	// "trusted": el otro ya nos había aceptado (p. ej. aceptó mientras este
	// dispositivo no escuchaba): el emparejamiento queda completo.
	r.RemoteAccepted = a.Status == "trusted"
	r, err = s.upsert(ctx, r)
	if err != nil {
		return Record{}, err
	}
	s.publish(ctx, events.ParEmparejadoV1, r)
	return r, nil
}

// Accept acepta una solicitud pendiente y avisa al otro dispositivo (si no
// responde, la confianza local queda igualmente establecida).
func (s *Service) Accept(ctx context.Context, name string) (Record, bool, error) {
	r, err := s.find(ctx, name)
	if err != nil {
		return Record{}, false, err
	}
	if r.State != StatePending && r.State != StateTrusted {
		return Record{}, false, errs.Newf(errs.PeerNotFound, "%s no tiene ninguna solicitud pendiente (estado %s)", r.Name, r.State)
	}
	r.State = StateTrusted
	if r, err = s.upsert(ctx, r); err != nil {
		return Record{}, false, err
	}
	s.publish(ctx, events.ParEmparejadoV1, r)
	_, sendErr := s.net.Send(ctx, transport.Peer{ID: r.ID, Name: r.Name, DNSName: r.DNSName, User: r.User, Addr: r.Addr},
		transport.Request{Kind: KindPairAccept, Payload: s.helloPayload()})
	return r, sendErr == nil, nil
}

// Reject descarta una solicitud pendiente.
func (s *Service) Reject(ctx context.Context, name string) (Record, error) {
	r, err := s.find(ctx, name)
	if err != nil {
		return Record{}, err
	}
	if r.State != StatePending {
		return Record{}, errs.Newf(errs.PeerNotFound, "%s no tiene ninguna solicitud pendiente", r.Name)
	}
	r.State = StateRevoked
	return s.upsert(ctx, r)
}

// SetGold pone o quita un par de confianza en la lista dorada. Solo pares de
// confianza: la lista dorada es un nivel MÁS de confianza, no un atajo.
func (s *Service) SetGold(ctx context.Context, name string, gold bool) (Record, error) {
	r, err := s.find(ctx, name)
	if err != nil {
		return Record{}, err
	}
	if gold && r.State != StateTrusted {
		return Record{}, errs.Newf(errs.PeerNotTrusted, "%s no es de confianza: emparéjalo antes de ponerlo en la lista dorada", r.Name)
	}
	if r.Gold == gold {
		return r, nil
	}
	r.Gold = gold
	if r, err = s.upsert(ctx, r); err != nil {
		return Record{}, err
	}
	s.publish(ctx, events.ParDoradoV1, r)
	return r, nil
}

// IsGold indica si el dispositivo (por su id estable) es de confianza y está
// en la lista dorada.
func (s *Service) IsGold(ctx context.Context, id string) bool {
	r, ok, err := s.store.Get(ctx, id)
	return err == nil && ok && r.State == StateTrusted && r.Gold
}

// GoldNames devuelve los nombres de los pares de confianza de la lista dorada.
func (s *Service) GoldNames(ctx context.Context) []string {
	all, err := s.store.List(ctx)
	if err != nil {
		return nil
	}
	var out []string
	for _, r := range all {
		if r.State == StateTrusted && r.Gold {
			out = append(out, strings.ToLower(r.Name))
		}
	}
	return out
}

// Block pone un dispositivo en la lista negra: se rechazan sus solicitudes de
// emparejamiento y todo lo demás, sin avisar. Vale también para dispositivos
// que aún no se conocen (se buscan en la red).
func (s *Service) Block(ctx context.Context, name string) (Record, error) {
	r, err := s.find(ctx, name)
	if err != nil {
		if s.net == nil {
			return Record{}, err
		}
		to, rerr := s.net.Resolve(ctx, name)
		if rerr != nil {
			return Record{}, rerr
		}
		r = record(to)
	}
	r.State, r.RemoteAccepted, r.Gold = StateBlocked, false, false
	if r, err = s.upsert(ctx, r); err != nil {
		return Record{}, err
	}
	s.publish(ctx, events.ParBloqueadoV1, r)
	return r, nil
}

// Unblock saca de la lista negra: queda como revocado (sin confianza; podrá
// volver a pedir emparejamiento).
func (s *Service) Unblock(ctx context.Context, name string) (Record, error) {
	r, err := s.find(ctx, name)
	if err != nil {
		return Record{}, err
	}
	if r.State != StateBlocked {
		return Record{}, errs.Newf(errs.PeerNotFound, "%s no está en la lista negra", r.Name)
	}
	r.State = StateRevoked
	if r, err = s.upsert(ctx, r); err != nil {
		return Record{}, err
	}
	s.publish(ctx, events.ParBloqueadoV1, r)
	return r, nil
}

// Revoke retira la confianza de inmediato.
func (s *Service) Revoke(ctx context.Context, name string) (Record, error) {
	r, err := s.find(ctx, name)
	if err != nil {
		return Record{}, err
	}
	r.State, r.RemoteAccepted, r.Gold = StateRevoked, false, false // revocar también saca de la lista dorada
	if r, err = s.upsert(ctx, r); err != nil {
		return Record{}, err
	}
	s.publish(ctx, events.ParRevocadoV1, r)
	return r, nil
}

// ---- servidor -------------------------------------------------------------------

type ack struct {
	Status string `json:"status"`
	Alias  string `json:"alias,omitempty"` // alias de quien responde
}

func reply(status string) (transport.Response, error) {
	b, _ := json.Marshal(ack{Status: status})
	return transport.Response{Payload: b}, nil
}

func (s *Service) replyWithAlias(status string) (transport.Response, error) {
	b, _ := json.Marshal(ack{Status: status, Alias: s.ownAlias()})
	return transport.Response{Payload: b}, nil
}

// HandlePairRequest registra una solicitud entrante como pendiente.
func (s *Service) HandlePairRequest(ctx context.Context, from transport.Peer, payload ...[]byte) (transport.Response, error) {
	alias := ""
	if len(payload) > 0 {
		alias = readAlias(payload[0])
	}
	cur, ok, err := s.store.Get(ctx, from.ID)
	if err != nil {
		return transport.Response{}, err
	}
	if ok && cur.State == StateBlocked {
		s.publish(ctx, events.ParRechazadoV1, Rejected{Name: from.Name, User: from.User, Kind: KindPairRequest})
		return transport.Response{}, errs.New(errs.PeerNotTrusted, "")
	}
	if ok && cur.State == StateTrusted {
		cur.RemoteAccepted = true // el otro también confía: emparejamiento completo
		cur.Alias = s.acceptAlias(ctx, cur, alias)
		if _, err := s.upsert(ctx, cur); err != nil {
			return transport.Response{}, err
		}
		return s.replyWithAlias("trusted")
	}
	if s.pairingOpen != nil && !s.pairingOpen() {
		s.publish(ctx, events.ParRechazadoV1, Rejected{Name: from.Name, User: from.User, Kind: KindPairRequest})
		return transport.Response{}, errs.New(errs.PeerNotTrusted, "este dispositivo no admite emparejamientos nuevos")
	}
	pending, err := s.Pending(ctx)
	if err != nil {
		return transport.Response{}, err
	}
	alreadyPending := ok && cur.State == StatePending
	if len(pending) >= MaxPending && !alreadyPending {
		return transport.Response{}, errs.New(errs.PeerTooManyRequests, "")
	}
	r := record(from)
	r.State = StatePending
	r.Alias = s.acceptAlias(ctx, r, alias)
	if _, err := s.upsert(ctx, r); err != nil {
		return transport.Response{}, err
	}
	return s.replyWithAlias("pending")
}

// HandlePairAccept anota que el otro dispositivo aceptó la solicitud.
func (s *Service) HandlePairAccept(ctx context.Context, from transport.Peer, payload ...[]byte) (transport.Response, error) {
	cur, ok, err := s.store.Get(ctx, from.ID)
	if err != nil {
		return transport.Response{}, err
	}
	if !ok || cur.State != StateTrusted {
		return transport.Response{}, errs.New(errs.PeerNotTrusted, "no se pidió emparejamiento con este dispositivo")
	}
	cur.RemoteAccepted = true
	if len(payload) > 0 {
		cur.Alias = s.acceptAlias(ctx, cur, readAlias(payload[0]))
	}
	if _, err := s.upsert(ctx, cur); err != nil {
		return transport.Response{}, err
	}
	return reply("ok")
}

// Gate devuelve un handler que aplica la confianza: las peticiones de
// emparejamiento y las de kinds abiertos (p. ej. net.ping.v1) pasan siempre;
// las demás solo si el remitente es de confianza. next atiende el resto.
func (s *Service) Gate(open map[string]bool, next transport.Handler) transport.Handler {
	return func(ctx context.Context, from transport.Peer, req transport.Request) (transport.Response, error) {
		switch req.Kind {
		case KindPairRequest:
			return s.HandlePairRequest(ctx, from, req.Payload)
		case KindPairAccept:
			return s.HandlePairAccept(ctx, from, req.Payload)
		}
		if !open[req.Kind] {
			ok, err := s.IsTrusted(ctx, from.ID)
			if err != nil {
				return transport.Response{}, err
			}
			if !ok {
				s.publish(ctx, events.ParRechazadoV1, Rejected{Name: from.Name, User: from.User, Kind: req.Kind})
				return transport.Response{}, errs.Newf(errs.PeerNotTrusted, "%s (%s) no está emparejado; en %s: posta peers pair", from.Name, from.User, from.Name)
			}
		}
		if req.Kind == KindAlias { // detrás del filtro: solo pares de confianza
			return s.HandleAlias(ctx, from, req)
		}
		return next(ctx, from, req)
	}
}

// ---- plugin ---------------------------------------------------------------------

// Plugin registra el emparejamiento en el núcleo.
type Plugin struct{ Store Store }

var _ plugin.Plugin = Plugin{}

func (Plugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		ID: "posta.peers", Version: "0.1.0", MinKernel: "0.1.0",
		Capabilities: []string{"net.dial"},
		Publishes:    []string{"par.emparejado.v1", "par.revocado.v1"},
	}
}

// Start comprueba que hay transporte disponible a través del núcleo.
func (Plugin) Start(_ context.Context, h *plugin.Handle) error {
	_, err := h.Transport()
	return err
}
