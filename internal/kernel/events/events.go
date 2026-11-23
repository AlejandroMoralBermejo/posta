// Package events es el bus de eventos versionados del núcleo (ADR 0011).
//
// El núcleo emite eventos ("se guardó una memoria", "terminó una sesión")
// sin saber quién escucha. Los nombres forman un catálogo cerrado: un Name
// solo se crea dentro de este paquete. Un cambio incompatible crea una
// versión nueva (v2) sin eliminar la anterior durante una ventana de
// deprecación.
//
// Entrega: síncrona, en el orden de suscripción. Un suscriptor que falla o
// entra en pánico no interrumpe al publicador ni a los demás suscriptores;
// el fallo se notifica con código errs.EventHandlerFailed.
package events

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
)

// Name identifica un evento con su versión, por ejemplo "memoria.guardada.v1".
type Name struct{ id string }

func (n Name) String() string { return n.id }

var catalog = map[string]Name{}

//nolint:unparam // hoy todos los eventos son v1; las v2 llegarán con cambios incompatibles.
func def(base string, version int) Name {
	n := Name{fmt.Sprintf("%s.v%d", base, version)}
	if _, dup := catalog[n.id]; dup {
		panic("events: evento duplicado en el catálogo: " + n.id)
	}
	catalog[n.id] = n
	return n
}

// Catálogo de eventos del núcleo (docs/diseno.md §4.4).
var (
	MemoriaGuardadaV1 = def("memoria.guardada", 1)
	MemoriaBorradaV1  = def("memoria.borrada", 1)
	SesionIniciadaV1  = def("sesion.iniciada", 1)
	SesionCerradaV1   = def("sesion.cerrada", 1)
	NodoArrancadoV1   = def("nodo.arrancado", 1)
	// Confianza entre dispositivos (capa 1 de seguridad, ADR 0010).
	ParEmparejadoV1 = def("par.emparejado", 1)
	ParRevocadoV1   = def("par.revocado", 1)
	ParRechazadoV1  = def("par.rechazado", 1) // petición de un dispositivo sin confianza
	ParDoradoV1     = def("par.dorado", 1)    // un par entra o sale de la lista dorada
	ParBloqueadoV1  = def("par.bloqueado", 1) // un dispositivo entra o sale de la lista negra
	// Contraseña de Posta.
	AuthEstablecidaV1 = def("auth.establecida", 1) // se creó o cambió la contraseña
	AuthFallidaV1     = def("auth.fallida", 1)     // contraseña incorrecta en una acción protegida
	// Guardián de contaminación (capa 3, ADR 0023).
	GuardianContaminadaV1 = def("guardian.contaminada", 1) // una sesión recibió contenido externo
	GuardianConfianzaV1   = def("guardian.confianza", 1)   // el humano concedió /confiar
	GuardianDecisionV1    = def("guardian.decision", 1)    // el guardián pidió aprobación o bloqueó
	ConfigCambiadaV1      = def("config.cambiada", 1)      // el humano cambió la configuración
)

// Lookup resuelve un nombre textual (por ejemplo, de la ficha de un plugin).
func Lookup(id string) (Name, error) {
	if n, ok := catalog[id]; ok {
		return n, nil
	}
	return Name{}, errs.Newf(errs.EventUnknown, "%q", id)
}

// Catalog devuelve todos los eventos, ordenados.
func Catalog() []Name {
	out := make([]Name, 0, len(catalog))
	for _, n := range catalog {
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
	return out
}

// Event es un suceso publicado por el núcleo.
type Event struct {
	Name    Name
	At      time.Time
	Origin  string // dispositivo de origen ("local" o id del par)
	Payload any
}

// Handler procesa un evento. Debe ser rápido: la entrega es síncrona.
type Handler func(ctx context.Context, e Event) error

// ErrorFunc recibe los fallos de los suscriptores (con código
// errs.EventHandlerFailed). Normalmente escribe en el log.
type ErrorFunc func(subscriber string, e Event, err error)

type subscription struct {
	subscriber string
	handler    Handler
}

// Bus distribuye eventos a sus suscriptores. Es seguro para uso concurrente.
type Bus struct {
	mu      sync.RWMutex
	subs    map[Name][]subscription
	onError ErrorFunc
}

// NewBus crea un bus. onError puede ser nil.
func NewBus(onError ErrorFunc) *Bus {
	if onError == nil {
		onError = func(string, Event, error) {}
	}
	return &Bus{subs: map[Name][]subscription{}, onError: onError}
}

// Subscribe registra un handler para un evento del catálogo. subscriber
// identifica a quien se suscribe (el id del plugin) en los informes de error.
func (b *Bus) Subscribe(name Name, subscriber string, h Handler) error {
	if _, ok := catalog[name.id]; !ok {
		return errs.Newf(errs.EventUnknown, "suscripción de %q a un evento vacío", subscriber)
	}
	if h == nil {
		return errs.Newf(errs.Invalid, "handler nulo para %s", name)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.subs[name] = append(b.subs[name], subscription{subscriber, h})
	return nil
}

// Publish entrega el evento a sus suscriptores en orden. Solo devuelve error
// si el evento no pertenece al catálogo; los fallos de los suscriptores se
// notifican a ErrorFunc y nunca llegan al publicador.
func (b *Bus) Publish(ctx context.Context, e Event) error {
	if _, ok := catalog[e.Name.id]; !ok {
		return errs.New(errs.EventUnknown, "publicación de un evento vacío")
	}
	b.mu.RLock()
	subs := append([]subscription(nil), b.subs[e.Name]...)
	b.mu.RUnlock()
	for _, s := range subs {
		if err := deliver(ctx, s.handler, e); err != nil {
			b.onError(s.subscriber, e, errs.Wrap(errs.EventHandlerFailed, err, s.subscriber+" en "+e.Name.id))
		}
	}
	return nil
}

func deliver(ctx context.Context, h Handler, e Event) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("pánico: %v", r)
		}
	}()
	return h(ctx, e)
}
