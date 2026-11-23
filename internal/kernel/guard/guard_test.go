package guard_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/guard"
)

var ctx = context.Background()

func open(t *testing.T) *guard.Guard {
	t.Helper()
	g, err := guard.Open(filepath.Join(t.TempDir(), "guard.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	return g
}

var (
	write     = guard.Action{Tool: "Bash"}
	read      = guard.Action{Tool: "Read", ReadOnly: true}
	trustCmd  = guard.Action{Tool: "Bash", TrustCommand: true}
	protected = guard.Action{Tool: "Edit", ProtectedTarget: true, ProtectedSummary: "la configuración de hooks"}
)

func TestCleanSessionAllowsEverythingButTheTrustCommand(t *testing.T) {
	g := open(t)
	for _, a := range []guard.Action{write, read, protected} {
		if v := g.Decide(ctx, "s1", a); v.Decision != guard.Allow {
			t.Errorf("%+v en sesión limpia = %+v", a, v)
		}
	}
	if v := g.Decide(ctx, "s1", trustCmd); v.Decision != guard.Deny {
		t.Fatalf("el comando de confianza debe estar bloqueado siempre: %+v", v)
	}
}

func TestTaintedSessionAsksForNonReadOnlyActions(t *testing.T) {
	g := open(t)
	if err := g.Taint(ctx, "s1", "PC"); err != nil {
		t.Fatal(err)
	}
	if v := g.Decide(ctx, "s1", write); v.Decision != guard.Ask || len(v.Origins) != 1 || v.Origins[0] != "pc" {
		t.Fatalf("escritura en sesión contaminada = %+v", v)
	}
	if v := g.Decide(ctx, "s1", read); v.Decision != guard.Allow {
		t.Fatalf("lectura en sesión contaminada = %+v", v)
	}
	if v := g.Decide(ctx, "s1", protected); v.Decision != guard.Deny {
		t.Fatalf("objetivo protegido en sesión contaminada = %+v", v)
	}
	// La contaminación es por sesión: otra sesión sigue limpia.
	if v := g.Decide(ctx, "s2", write); v.Decision != guard.Allow {
		t.Fatalf("otra sesión = %+v", v)
	}
}

func TestTrustMustCoverEveryOriginAndExpiresWithTheSession(t *testing.T) {
	g := open(t)
	_ = g.Taint(ctx, "s1", "pc")
	_ = g.Taint(ctx, "s1", "vps")
	_ = g.Trust(ctx, "s1", "pc")
	if v := g.Decide(ctx, "s1", write); v.Decision != guard.Ask || len(v.Origins) != 1 || v.Origins[0] != "vps" {
		t.Fatalf("confianza parcial = %+v", v)
	}
	_ = g.Trust(ctx, "s1", "VPS")
	if v := g.Decide(ctx, "s1", write); v.Decision != guard.Allow {
		t.Fatalf("confianza total = %+v", v)
	}
	// La confianza no abre lo protegido ni el comando de confianza.
	if v := g.Decide(ctx, "s1", protected); v.Decision != guard.Deny {
		t.Fatalf("protegido con confianza = %+v", v)
	}
	// La confianza de una sesión no vale para otra.
	_ = g.Taint(ctx, "s2", "pc")
	if v := g.Decide(ctx, "s2", write); v.Decision != guard.Ask {
		t.Fatalf("confianza de otra sesión = %+v", v)
	}
	if err := g.Clear(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	if tainted, trusted, _ := g.Status(ctx, "s1"); len(tainted)+len(trusted) != 0 {
		t.Fatalf("Clear no olvidó la sesión: %v %v", tainted, trusted)
	}
}

func TestFailsClosedWhenStateIsUnreadable(t *testing.T) {
	g := open(t)
	_ = g.Taint(ctx, "s1", "pc")
	_ = g.Close() // el estado deja de estar disponible
	if v := g.Decide(ctx, "s1", write); v.Decision != guard.Ask {
		t.Fatalf("con el estado roto debe pedir aprobación, no permitir: %+v", v)
	}
	if v := g.Decide(ctx, "limpia", write); v.Decision != guard.Ask {
		t.Fatalf("con el estado roto ni siquiera una sesión «limpia» se permite: %+v", v)
	}
}

func TestInvalidMarks(t *testing.T) {
	g := open(t)
	errstest.AssertCode(t, g.Taint(ctx, "", "pc"), errs.Invalid)
	errstest.AssertCode(t, g.Trust(ctx, "s1", " "), errs.Invalid)
}
