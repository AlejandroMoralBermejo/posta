package peers_test

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/events"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport/transportfake"
	"github.com/AlejandroMoralBermejo/posta/plugins/peers"
)

var ctx = context.Background()

// device es un dispositivo simulado con su servicio de pares sirviendo.
type device struct {
	svc    *peers.Service
	events *[]string
}

var open = map[string]bool{"net.ping.v1": true}

// protected es una petición que solo deben atender los pares de confianza.
const protected = "inbox.deliver.v1"

func join(t *testing.T, n *transportfake.Network, p transport.Peer) device {
	t.Helper()
	node := n.Join(p)
	var evs []string
	svc := peers.New(peers.NewMemoryStore(), node, peers.WithPublisher(func(_ context.Context, name events.Name, payload any) {
		switch p := payload.(type) {
		case peers.Record:
			evs = append(evs, name.String()+":"+p.Name)
		case peers.Rejected:
			evs = append(evs, name.String()+":"+p.Name+":"+p.Kind)
		}
	}))
	sctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		_ = node.Serve(sctx, svc.Gate(open, func(context.Context, transport.Peer, transport.Request) (transport.Response, error) {
			return transport.Response{Payload: []byte(`"entregado"`)}, nil
		}))
		close(done)
	}()
	t.Cleanup(func() { cancel(); <-done })
	for !n.Serving(p.ID) {
		runtime.Gosched()
	}
	return device{svc: svc, events: &evs}
}

func setup(t *testing.T) (*transportfake.Network, device, device, transport.Transport) {
	n := transportfake.NewNetwork()
	linux := join(t, n, transport.Peer{ID: "n-linux", Name: "alejandro-portatil", User: "ana@example.com", Addr: "100.64.0.1"})
	pc := join(t, n, transport.Peer{ID: "n-pc", Name: "pc", User: "ana@example.com", Addr: "100.64.0.2"})
	// Un tercer dispositivo de otro usuario en la misma red (como el VPS de un compañero).
	vps := n.Join(transport.Peer{ID: "n-vps", Name: "vps", User: "fran@example.com", Addr: "100.64.0.3"})
	return n, linux, pc, vps
}

// send envía una petición a "pc", el dispositivo que se prueba.
func send(t *testing.T, from transport.Transport, kind string) error {
	t.Helper()
	p, err := from.Resolve(ctx, "pc")
	if err != nil {
		t.Fatal(err)
	}
	_, err = from.Send(ctx, p, transport.Request{Kind: kind, Payload: []byte("{}")})
	return err
}

func state(t *testing.T, d device, name string) string {
	t.Helper()
	all, _ := d.svc.List(ctx)
	for _, r := range all {
		if r.Name == name {
			return fmt.Sprintf("%s/%v", r.State, r.RemoteAccepted)
		}
	}
	return "-"
}

func TestPairPendingAcceptFlow(t *testing.T) {
	n, linux, pc, _ := setup(t)
	linuxNet := n.Join(transport.Peer{ID: "n-linux", Name: "alejandro-portatil", User: "ana@example.com", Addr: "100.64.0.1"})

	if _, err := linux.svc.Pair(ctx, "pc"); err != nil {
		t.Fatal(err)
	}
	if got := state(t, linux, "pc"); got != "trusted/false" {
		t.Fatalf("en Linux, pc = %s", got)
	}
	pending, _ := pc.svc.Pending(ctx)
	if len(pending) != 1 || pending[0].Name != "alejandro-portatil" || pending[0].User != "ana@example.com" {
		t.Fatalf("pendientes en pc = %+v", pending)
	}
	// Antes de aceptar, pc rechaza lo protegido que venga de Linux.
	errstest.AssertCode(t, send(t, linuxNet, protected), errs.PeerNotTrusted)

	rec, notified, err := pc.svc.Accept(ctx, "ALEJANDRO-PORTATIL")
	if err != nil || rec.State != peers.StateTrusted || !notified {
		t.Fatalf("Accept = %+v, notificado=%v, %v", rec, notified, err)
	}
	if got := state(t, linux, "pc"); got != "trusted/true" {
		t.Fatalf("Linux no se enteró de la aceptación: %s", got)
	}
	if err := send(t, linuxNet, protected); err != nil {
		t.Fatalf("tras aceptar, lo protegido debe pasar: %v", err)
	}
	// El intento previo sin confianza quedó registrado como rechazo.
	if fmt.Sprint(*pc.events) != "[par.rechazado.v1:alejandro-portatil:inbox.deliver.v1 par.emparejado.v1:alejandro-portatil]" ||
		fmt.Sprint(*linux.events) != "[par.emparejado.v1:pc]" {
		t.Fatalf("eventos: linux=%v pc=%v", *linux.events, *pc.events)
	}
}

func TestUntrustedDeviceIsRejectedButCanPingAndRequest(t *testing.T) {
	_, _, pc, vps := setup(t)
	errstest.AssertCode(t, send(t, vps, protected), errs.PeerNotTrusted)
	if err := send(t, vps, "net.ping.v1"); err != nil {
		t.Fatalf("el ping debe pasar sin confianza: %v", err)
	}
	if err := send(t, vps, peers.KindPairRequest); err != nil {
		t.Fatalf("pedir emparejamiento debe pasar sin confianza: %v", err)
	}
	if got := state(t, pc, "vps"); got != "pending/false" {
		t.Fatalf("la solicitud del vps debe quedar pendiente, no aceptada: %s", got)
	}
	// Seguir pendiente no da acceso.
	errstest.AssertCode(t, send(t, vps, protected), errs.PeerNotTrusted)
	// pair_accept sin haberlo pedido no concede nada.
	errstest.AssertCode(t, send(t, vps, peers.KindPairAccept), errs.PeerNotTrusted)
}

func TestRevokeIsImmediateAndRejectWorks(t *testing.T) {
	n, linux, pc, vps := setup(t)
	linuxNet := n.Join(transport.Peer{ID: "n-linux", Name: "alejandro-portatil", User: "ana@example.com", Addr: "100.64.0.1"})
	_, _ = linux.svc.Pair(ctx, "pc")
	_, _, _ = pc.svc.Accept(ctx, "alejandro-portatil")

	if _, err := pc.svc.Revoke(ctx, "alejandro-portatil"); err != nil {
		t.Fatal(err)
	}
	errstest.AssertCode(t, send(t, linuxNet, protected), errs.PeerNotTrusted)
	if got := fmt.Sprint(*pc.events); got != "[par.emparejado.v1:alejandro-portatil par.revocado.v1:alejandro-portatil par.rechazado.v1:alejandro-portatil:inbox.deliver.v1]" {
		t.Fatalf("eventos = %s", got)
	}

	_ = send(t, vps, peers.KindPairRequest)
	if _, err := pc.svc.Reject(ctx, "vps"); err != nil {
		t.Fatal(err)
	}
	if got := state(t, pc, "vps"); got != "revoked/false" {
		t.Fatalf("vps tras rechazar = %s", got)
	}
	_, err := pc.svc.Reject(ctx, "vps")
	errstest.AssertCode(t, err, errs.PeerNotFound)
	_, _, err = pc.svc.Accept(ctx, "nadie")
	errstest.AssertCode(t, err, errs.PeerNotFound)
}

func TestPairErrors(t *testing.T) {
	n, linux, _, _ := setup(t)
	_, err := linux.svc.Pair(ctx, "alejandro-portatil")
	errstest.AssertCode(t, err, errs.TransportPeerNotFound) // uno mismo no aparece entre los dispositivos
	_, err = linux.svc.Pair(ctx, "no-existe")
	errstest.AssertCode(t, err, errs.TransportPeerNotFound)

	n.SetOnline("n-pc", false)
	_, err = linux.svc.Pair(ctx, "pc")
	errstest.AssertCode(t, err, errs.TransportUnreachable)
	if got := state(t, linux, "pc"); got != "-" {
		t.Fatalf("una solicitud que no llegó no debe crear confianza: %s", got)
	}
}

func TestPendingRequestsAreLimited(t *testing.T) {
	n, _, pc, _ := setup(t)
	for i := 0; i < peers.MaxPending; i++ {
		spam := n.Join(transport.Peer{ID: fmt.Sprintf("spam-%d", i), Name: fmt.Sprintf("spam%d", i), Addr: "100.64.1.1"})
		if err := send(t, spam, peers.KindPairRequest); err != nil {
			t.Fatal(err)
		}
	}
	extra := n.Join(transport.Peer{ID: "spam-extra", Name: "extra", Addr: "100.64.1.2"})
	errstest.AssertCode(t, send(t, extra, peers.KindPairRequest), errs.PeerTooManyRequests)
	if p, _ := pc.svc.Pending(ctx); len(p) != peers.MaxPending {
		t.Fatalf("pendientes = %d", len(p))
	}
}

func TestSQLiteStorePersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "peers.db")
	s, err := peers.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	rec := peers.Record{ID: "n1", Name: "pc", User: "ana@example.com", State: peers.StateTrusted, RemoteAccepted: true}
	if err := s.Put(ctx, rec); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	s, err = peers.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	got, ok, err := s.Get(ctx, "n1")
	if err != nil || !ok || got.State != peers.StateTrusted || !got.RemoteAccepted || got.Name != "pc" {
		t.Fatalf("tras reabrir: %+v %v %v", got, ok, err)
	}
	all, _ := s.List(ctx)
	if len(all) != 1 {
		t.Fatalf("List = %v", all)
	}
}
