package daemon_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/daemon"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/events"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage/storagefake"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport/transportfake"
	"github.com/AlejandroMoralBermejo/posta/plugins/peers"
)

var ctx = context.Background()

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func TestDaemonPurgesPreviousBootAndServesWithTrustGate(t *testing.T) {
	store := storagefake.New(nil)
	recv := func(title, boot string) storage.Observation {
		o, err := store.Save(ctx, storage.NewObservation{Title: title, Content: "c", Project: "p", Origin: "pc", BootID: boot, Volatile: true})
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	old := recv("del arranque anterior", "boot-1")
	current := recv("de este arranque", "boot-2")

	n := transportfake.NewNetwork()
	me := n.Join(transport.Peer{ID: "n-me", Name: "portatil", User: "ana@example.com", Addr: "100.64.0.1"})
	pc := n.Join(transport.Peer{ID: "n-pc", Name: "pc", User: "ana@example.com", Addr: "100.64.0.2"})
	vps := n.Join(transport.Peer{ID: "n-vps", Name: "vps", User: "fran@example.com", Addr: "100.64.0.3"})

	bus := events.NewBus(nil)
	var started []daemon.Started
	_ = bus.Subscribe(events.NodoArrancadoV1, "test", func(_ context.Context, e events.Event) error {
		started = append(started, e.Payload.(daemon.Started))
		return nil
	})
	peerSvc := peers.New(peers.NewMemoryStore(), me)
	var log syncBuf
	dctx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		done <- daemon.Run(dctx, daemon.Config{Store: store, Bus: bus, Net: me, Peers: peerSvc, BootID: "boot-2", Version: "test", Log: &log})
	}()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Run: %v", err)
		}
	}()
	for !n.Serving("n-me") {
		select {
		case err := <-done:
			t.Fatalf("el servicio terminó al arrancar: %v", err)
		default:
			runtime.Gosched()
		}
	}

	if _, err := store.Get(ctx, old.ID); err == nil {
		t.Fatal("lo recibido en el arranque anterior no se purgó")
	}
	if _, err := store.Get(ctx, current.ID); err != nil {
		t.Fatal("se purgó lo recibido en este arranque")
	}
	if fmt.Sprint(started) != "[{boot-2 1}]" {
		t.Fatalf("nodo.arrancado.v1 = %v", started)
	}

	// Ping: cualquiera, con la identidad que ve el servicio.
	self, _ := vps.Resolve(ctx, "portatil")
	resp, err := vps.Send(ctx, self, transport.Request{Kind: daemon.PingKind, Payload: []byte("{}")})
	if err != nil {
		t.Fatal(err)
	}
	var r daemon.PingReply
	_ = json.Unmarshal(resp.Payload, &r)
	if r.Name != "portatil" || r.SeenAs != "vps" || r.SeenBy != "fran@example.com" || r.BootID != "boot-2" {
		t.Fatalf("ping = %+v", r)
	}
	// Lo protegido: el ajeno no pasa; el emparejado llega al enrutador.
	_, err = vps.Send(ctx, self, transport.Request{Kind: "inbox.deliver.v1"})
	errstest.AssertCode(t, err, errs.PeerNotTrusted)
	if _, err := pc.Send(ctx, self, transport.Request{Kind: "peers.pair_request.v1"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := peerSvc.Accept(ctx, "pc"); err != nil {
		t.Fatal(err)
	}
	_, err = pc.Send(ctx, self, transport.Request{Kind: "inbox.deliver.v1"})
	errstest.AssertCode(t, err, errs.TransportUnknownKind) // pasa el filtro; el buzón llega en M5

	if !strings.Contains(log.String(), "1 elementos recibidos en arranques anteriores purgados") {
		t.Fatalf("log: %s", log.String())
	}
}

func TestDaemonRequiresBootIDAndNetwork(t *testing.T) {
	n := transportfake.NewNetwork()
	me := n.Join(transport.Peer{ID: "n-me", Name: "portatil"})
	cfg := daemon.Config{Store: storagefake.New(nil), Bus: events.NewBus(nil), Net: me, Peers: peers.New(peers.NewMemoryStore(), me)}
	errstest.AssertCode(t, daemon.Run(ctx, cfg), errs.Invalid)
	cfg.BootID = "b"
	n.SetDown(true)
	errstest.AssertCode(t, daemon.Run(ctx, cfg), errs.TransportUnavailable)
}
