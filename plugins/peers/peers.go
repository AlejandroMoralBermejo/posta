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
}

// Option configura el servicio.
type Option func(*Service)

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
		if transport.Match(transport.Peer{ID: r.ID, Name: r.Name, DNSName: r.DNSName, Addr: r.Addr}, name) {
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
	resp, err := s.net.Send(ctx, to, transport.Request{Kind: KindPairRequest, Payload: []byte("{}")})
	if err != nil {
		return Record{}, err
	}
	var a ack
	_ = json.Unmarshal(resp.Payload, &a)
	r := record(to)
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
		transport.Request{Kind: KindPairAccept, Payload: []byte("{}")})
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

// Revoke retira la confianza de inmediato.
func (s *Service) Revoke(ctx context.Context, name string) (Record, error) {
	r, err := s.find(ctx, name)
	if err != nil {
		return Record{}, err
	}
	r.State, r.RemoteAccepted = StateRevoked, false
	if r, err = s.upsert(ctx, r); err != nil {
		return Record{}, err
	}
	s.publish(ctx, events.ParRevocadoV1, r)
	return r, nil
}

// ---- servidor -------------------------------------------------------------------

type ack struct {
	Status string `json:"status"`
}

func reply(status string) (transport.Response, error) {
	b, _ := json.Marshal(ack{Status: status})
	return transport.Response{Payload: b}, nil
}

// HandlePairRequest registra una solicitud entrante como pendiente.
func (s *Service) HandlePairRequest(ctx context.Context, from transport.Peer) (transport.Response, error) {
	cur, ok, err := s.store.Get(ctx, from.ID)
	if err != nil {
		return transport.Response{}, err
	}
	if ok && cur.State == StateTrusted {
		cur.RemoteAccepted = true // el otro también confía: emparejamiento completo
		if _, err := s.upsert(ctx, cur); err != nil {
			return transport.Response{}, err
		}
		return reply("trusted")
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
	if _, err := s.upsert(ctx, r); err != nil {
		return transport.Response{}, err
	}
	return reply("pending")
}

// HandlePairAccept anota que el otro dispositivo aceptó la solicitud.
func (s *Service) HandlePairAccept(ctx context.Context, from transport.Peer) (transport.Response, error) {
	cur, ok, err := s.store.Get(ctx, from.ID)
	if err != nil {
		return transport.Response{}, err
	}
	if !ok || cur.State != StateTrusted {
		return transport.Response{}, errs.New(errs.PeerNotTrusted, "no se pidió emparejamiento con este dispositivo")
	}
	cur.RemoteAccepted = true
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
			return s.HandlePairRequest(ctx, from)
		case KindPairAccept:
			return s.HandlePairAccept(ctx, from)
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
