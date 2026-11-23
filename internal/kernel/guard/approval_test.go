package guard_test

import (
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/guard"
)

// Desactivar la aprobación no abre lo protegido ni la autoconfianza: eso es
// núcleo y no depende de la configuración.
func TestApprovalSwitchNeverOpensTheCore(t *testing.T) {
	g := open(t)
	_ = g.Taint(ctx, "s1", "pc")
	g.SetApproval(false)
	if v := g.Decide(ctx, "s1", write); v.Decision != guard.Allow {
		t.Fatalf("sin aprobación, escribir = %+v", v)
	}
	if v := g.Decide(ctx, "s1", protected); v.Decision != guard.Deny {
		t.Fatalf("sin aprobación, lo protegido sigue bloqueado: %+v", v)
	}
	if v := g.Decide(ctx, "s1", trustCmd); v.Decision != guard.Deny {
		t.Fatalf("sin aprobación, la autoconfianza sigue bloqueada: %+v", v)
	}
	g.SetApproval(true)
	if v := g.Decide(ctx, "s1", write); v.Decision != guard.Ask {
		t.Fatalf("con aprobación = %+v", v)
	}
}
