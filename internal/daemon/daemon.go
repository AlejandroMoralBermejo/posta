// Package daemon es el servicio residente de Posta (ADR 0009): un proceso
// por dispositivo que arranca con la sesión del usuario, purga lo recibido
// en arranques anteriores y atiende a los demás dispositivos con el filtro
// de confianza aplicado.
package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"runtime"
	"time"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/events"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
	"github.com/AlejandroMoralBermejo/posta/plugins/handoff"
	"github.com/AlejandroMoralBermejo/posta/plugins/inbox"
	"github.com/AlejandroMoralBermejo/posta/plugins/peers"
)

// PingKind es la petición de prueba de red; la atiende cualquier dispositivo.
const PingKind = "net.ping.v1"

// PingReply es la respuesta a un ping: quién responde y cómo ve al remitente.
type PingReply struct {
	Name   string `json:"name"`
	User   string `json:"user"`
	OS     string `json:"os"`
	Posta  string `json:"posta"`
	BootID string `json:"boot_id,omitempty"`
	SeenAs string `json:"seen_as"`
	SeenBy string `json:"seen_as_user"`
}

// Started es el contenido del evento nodo.arrancado.v1.
type Started struct {
	BootID string
	Purged int
}

// Config reúne las piezas que el servicio compone.
type Config struct {
	Store   storage.Storage
	Bus     *events.Bus
	Net     transport.Transport
	Peers   *peers.Service
	Inbox   *inbox.Service     // opcional
	Handoff *handoff.Responder // opcional
	BootID  string
	// KeepReceived: no purgar lo recibido al reiniciar
	// (configuración buzon.purgar_al_reiniciar = false).
	KeepReceived bool
	Version      string
	Log          io.Writer
	Now          func() time.Time
}

func (c Config) logf(format string, args ...any) {
	if c.Log != nil {
		fmt.Fprintf(c.Log, "%s %s\n", c.Now().UTC().Format(time.RFC3339), fmt.Sprintf(format, args...))
	}
}

// Run arranca el servicio y bloquea hasta que ctx termina.
func Run(ctx context.Context, c Config) error {
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.BootID == "" {
		return errs.New(errs.Invalid, "falta el id de arranque")
	}
	var purged int
	var err error
	if !c.KeepReceived {
		if purged, err = c.Store.PurgeVolatile(ctx, c.BootID); err != nil {
			return err
		}
	}
	if c.Inbox != nil && !c.KeepReceived {
		n, err := c.Inbox.Purge(ctx, c.BootID)
		if err != nil {
			return err
		}
		purged += n
	}
	c.logf("arranque %s: %d elementos recibidos en arranques anteriores purgados", c.BootID, purged)
	_ = c.Bus.Publish(ctx, events.Event{Name: events.NodoArrancadoV1, At: c.Now().UTC(), Origin: storage.OriginLocal,
		Payload: Started{BootID: c.BootID, Purged: purged}})

	self, err := c.Net.Self(ctx)
	if err != nil {
		return err
	}
	ready := transport.OnReady(ctx, func() {
		c.logf("Posta %s escuchando como %s (%s) en %s", c.Version, self.Name, self.User, self.Addr)
	})
	open := map[string]bool{PingKind: true}
	return c.Net.Serve(ready, c.Peers.Gate(open, c.route(self)))
}

// route atiende las peticiones que ya pasaron el filtro de confianza.
// Los tipos de M5 (traspasos, buzón, mensajes) se añadirán aquí.
func (c Config) route(self transport.Peer) transport.Handler {
	return func(ctx context.Context, from transport.Peer, req transport.Request) (transport.Response, error) {
		switch req.Kind {
		case PingKind:
			if from.ID != self.ID { // los pings a uno mismo (estado del servicio) no se registran
				c.logf("ping de %s (%s)", from.Name, from.User)
			}
			b, _ := json.Marshal(PingReply{Name: self.Name, User: self.User, OS: runtime.GOOS, Posta: c.Version,
				BootID: c.BootID, SeenAs: from.Name, SeenBy: from.User})
			return transport.Response{Payload: b}, nil
		case handoff.KindRequest:
			if c.Handoff != nil {
				c.logf("solicitud de contexto de %s (%s)", from.Name, from.User)
				return c.Handoff.Handle(ctx, from, req)
			}
		case inbox.KindSessions:
			if c.Inbox != nil {
				c.logf("directorio de sesiones pedido por %s (%s)", from.Name, from.User)
				return c.Inbox.HandleSessions(ctx, from, req)
			}
		case inbox.KindBeaconFind:
			if c.Inbox != nil {
				c.logf("búsqueda de baliza de %s (%s)", from.Name, from.User)
				return c.Inbox.HandleBeacon(ctx, from, req)
			}
		case inbox.KindDeliver:
			if c.Inbox != nil {
				c.logf("entrega en el buzón de %s (%s)", from.Name, from.User)
				return c.Inbox.Handle(ctx, from, req)
			}
		}
		return transport.Response{}, errs.New(errs.TransportUnknownKind, req.Kind)
	}
}
