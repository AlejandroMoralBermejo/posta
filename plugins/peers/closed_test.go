package peers_test

import (
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport/transportfake"
	"github.com/AlejandroMoralBermejo/posta/plugins/peers"
)

func TestClosedPairingRejectsNewRequestsOnly(t *testing.T) {
	n := transportfake.NewNetwork()
	node := n.Join(transport.Peer{ID: "n-pc", Name: "pc", User: "ana@example.com"})
	open := false
	svc := peers.New(peers.NewMemoryStore(), node, peers.WithPairingOpen(func() bool { return open }))
	stranger := transport.Peer{ID: "n-vps", Name: "vps", User: "fran@example.com"}

	_, err := svc.HandlePairRequest(ctx, stranger)
	errstest.AssertCode(t, err, errs.PeerNotTrusted)
	if pending, _ := svc.Pending(ctx); len(pending) != 0 {
		t.Fatalf("con los emparejamientos cerrados no debe quedar ninguna solicitud: %+v", pending)
	}

	// Se reabre (la configuración se relee en cada solicitud).
	open = true
	if _, err := svc.HandlePairRequest(ctx, stranger); err != nil {
		t.Fatal(err)
	}
	if pending, _ := svc.Pending(ctx); len(pending) != 1 {
		t.Fatalf("solicitud tras reabrir: %+v", pending)
	}
}
