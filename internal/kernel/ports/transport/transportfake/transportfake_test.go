package transportfake_test

import (
	"runtime"
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport/transportfake"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport/transporttest"
)

func TestConformance(t *testing.T) {
	transporttest.Run(t, func(t *testing.T) transporttest.Pair {
		n := transportfake.NewNetwork()
		a := n.Join(transport.Peer{ID: "n-alfa", Name: "alfa", DNSName: "alfa.tail.ts.net.", User: "ana@example.com", Addr: "100.64.0.1"})
		b := n.Join(transport.Peer{ID: "n-beta", Name: "beta", DNSName: "beta.tail.ts.net.", User: "ana@example.com", Addr: "100.64.0.2"})
		return transporttest.Pair{
			A: a, B: b,
			WaitServing: func(t *testing.T) {
				for !n.Serving("n-beta") {
					runtime.Gosched() // espera activa a que Serve registre el handler (sin pausas fijas)
				}
			},
			StopB:       func() { n.SetOnline("n-beta", false) },
			NetworkDown: func() { n.SetDown(true) },
		}
	})
}
