package transportfake_test

import (
	"context"
	"testing"
	"time"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport/transportfake"
)

func TestReadyOnlyWhenServing(t *testing.T) {
	net := transportfake.NewNetwork()
	node := net.Join(transport.Peer{ID: "a", Name: "a"})
	noop := func(context.Context, transport.Peer, transport.Request) (transport.Response, error) {
		return transport.Response{}, nil
	}

	net.SetDown(true)
	called := false
	if err := node.Serve(transport.OnReady(context.Background(), func() { called = true }), noop); err == nil || called {
		t.Fatalf("sin red: err=%v, anunciado=%v (no debe anunciarse)", err, called)
	}

	net.SetDown(false)
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan struct{})
	go func() { _ = node.Serve(transport.OnReady(ctx, func() { close(ready) }), noop) }()
	select {
	case <-ready:
	case <-time.After(2 * time.Second):
		t.Fatal("Serve no avisó de que estaba escuchando")
	}
	cancel()
}
