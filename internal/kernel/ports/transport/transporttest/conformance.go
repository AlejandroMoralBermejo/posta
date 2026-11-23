// Package transporttest es la batería de conformidad del puerto de
// transporte.
package transporttest

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
)

// Pair son dos dispositivos conectados ("alfa" y "beta") y los controles
// de la red de prueba.
type Pair struct {
	A, B transport.Transport
	// WaitServing bloquea hasta que B atiende peticiones.
	WaitServing func(t *testing.T)
	// StopB deja a B sin servir peticiones (apagado o sin Posta).
	StopB func()
	// NetworkDown hace que la red local de A no esté disponible.
	NetworkDown func()
}

// Factory construye un par nuevo para cada caso. B debe llamarse "beta" y
// pertenecer al usuario "ana@example.com".
type Factory func(t *testing.T) Pair

// Run ejecuta la batería.
func Run(t *testing.T, f Factory) {
	t.Run("SendReachesHandlerWithSenderIdentity", func(t *testing.T) { identity(t, f) })
	t.Run("ErrorCodesTravelBack", func(t *testing.T) { errorCodes(t, f) })
	t.Run("ResolveByNameOrAddress", func(t *testing.T) { resolve(t, f) })
	t.Run("UnreachablePeer", func(t *testing.T) { unreachable(t, f) })
	t.Run("NetworkDown", func(t *testing.T) { down(t, f) })
	t.Run("InvalidKindIsRejectedLocally", func(t *testing.T) { invalidKind(t, f) })
}

func serve(t *testing.T, p Pair, h transport.Handler) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = p.B.Serve(ctx, h); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	p.WaitServing(t)
}

func beta(t *testing.T, p Pair) transport.Peer {
	t.Helper()
	b, err := p.A.Resolve(context.Background(), "beta")
	if err != nil {
		t.Fatalf("Resolve(beta): %v", err)
	}
	return b
}

func identity(t *testing.T, f Factory) {
	p := f(t)
	ctx := context.Background()
	self, err := p.A.Self(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got transport.Peer
	var gotKind string
	serve(t, p, func(_ context.Context, from transport.Peer, req transport.Request) (transport.Response, error) {
		got, gotKind = from, req.Kind
		return transport.Response{Payload: append([]byte(`{"eco":`), append(req.Payload, '}')...)}, nil
	})
	resp, err := p.A.Send(ctx, beta(t, p), transport.Request{Kind: "net.ping.v1", Payload: []byte(`"hola"`)})
	if err != nil {
		t.Fatal(err)
	}
	if string(resp.Payload) != `{"eco":"hola"}` {
		t.Fatalf("respuesta = %s", resp.Payload)
	}
	if got.ID != self.ID || got.Name != self.Name || got.User != self.User || gotKind != "net.ping.v1" {
		t.Fatalf("identidad del remitente = %+v (tipo %s), se esperaba %+v", got, gotKind, self)
	}
}

func errorCodes(t *testing.T, f Factory) {
	p := f(t)
	serve(t, p, func(_ context.Context, _ transport.Peer, req transport.Request) (transport.Response, error) {
		if req.Kind == "x.coded.v1" {
			return transport.Response{}, errs.New(errs.StorageNotFound, "no está")
		}
		return transport.Response{}, errors.New("fallo sin código")
	})
	b := beta(t, p)
	_, err := p.A.Send(context.Background(), b, transport.Request{Kind: "x.coded.v1"})
	errstest.AssertCode(t, err, errs.StorageNotFound)
	if n := strings.Count(err.Error(), errs.StorageNotFound.String()); n != 1 {
		t.Fatalf("el código aparece %d veces en el error remoto: %q", n, err)
	}
	_, err = p.A.Send(context.Background(), b, transport.Request{Kind: "x.plain.v1"})
	errstest.AssertCode(t, err, errs.TransportRemoteError)
}

func resolve(t *testing.T, f Factory) {
	p := f(t)
	ctx := context.Background()
	b := beta(t, p)
	if b.User != "ana@example.com" || b.Addr == "" || b.ID == "" {
		t.Fatalf("Resolve(beta) incompleto: %+v", b)
	}
	for _, name := range []string{"BETA", b.Addr, b.DNSName} {
		if got, err := p.A.Resolve(ctx, name); err != nil || got.ID != b.ID {
			t.Errorf("Resolve(%q) = %+v, %v", name, got, err)
		}
	}
	_, err := p.A.Resolve(ctx, "no-existe")
	errstest.AssertCode(t, err, errs.TransportPeerNotFound)
	devices, err := p.A.Devices(ctx)
	if err != nil || len(devices) == 0 {
		t.Fatalf("Devices = %v, %v", devices, err)
	}
}

func unreachable(t *testing.T, f Factory) {
	p := f(t)
	b := beta(t, p)
	p.StopB()
	_, err := p.A.Send(context.Background(), b, transport.Request{Kind: "net.ping.v1"})
	errstest.AssertCode(t, err, errs.TransportUnreachable)
}

func down(t *testing.T, f Factory) {
	p := f(t)
	p.NetworkDown()
	_, err := p.A.Self(context.Background())
	errstest.AssertCode(t, err, errs.TransportUnavailable)
	_, err = p.A.Devices(context.Background())
	errstest.AssertCode(t, err, errs.TransportUnavailable)
}

func invalidKind(t *testing.T, f Factory) {
	p := f(t)
	_, err := p.A.Send(context.Background(), beta(t, p), transport.Request{Kind: "sin-version"})
	errstest.AssertCode(t, err, errs.Invalid)
}
