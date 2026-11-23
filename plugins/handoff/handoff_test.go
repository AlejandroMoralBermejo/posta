package handoff_test

import (
	"context"
	"runtime"
	"strings"
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage/storagefake"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage/storagetest"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport/transportfake"
	"github.com/AlejandroMoralBermejo/posta/plugins/handoff"
)

var ctx = context.Background()

func memory(t *testing.T) *storagefake.Store {
	t.Helper()
	m := storagefake.New(storagetest.NewClock().Now)
	save := func(in storage.NewObservation) {
		if _, err := m.Save(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	save(storage.NewObservation{Type: "session_summary", Title: "Resumen viejo", Content: "antiguo", Project: "posta"})
	save(storage.NewObservation{Type: "decision", Title: "Compilar con make cross", Content: "CGO_ENABLED=0", Project: "posta"})
	save(storage.NewObservation{Type: "session_summary", Title: "Resumen nuevo", Content: "## Objetivo\nterminar M5", Project: "posta"})
	// Lo recibido de otros nunca se reenvía.
	save(storage.NewObservation{Type: "session_summary", Title: "Resumen ajeno", Content: "de pc", Project: "posta", Origin: "pc", BootID: "b", Volatile: true})
	save(storage.NewObservation{Type: "bugfix", Title: "Compilar en Windows falla", Content: "ajeno", Project: "posta", Origin: "pc"})
	return m
}

func TestBuildSummaryReturnsLatestOwnSummary(t *testing.T) {
	p, err := handoff.Build(ctx, memory(t), handoff.Request{Version: handoff.SchemaVersion, Project: "posta"})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Items) != 1 || p.Items[0].Title != "Resumen nuevo" || p.Mode != handoff.ModeSummary || !strings.Contains(p.Text(), "terminar M5") {
		t.Fatalf("paquete: %+v", p)
	}
}

func TestBuildMemoriesFiltersByQueryAndOrigin(t *testing.T) {
	p, err := handoff.Build(ctx, memory(t), handoff.Request{Version: handoff.SchemaVersion, Project: "posta", Mode: handoff.ModeMemories, Query: "compilar"})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Items) != 1 || p.Items[0].Title != "Compilar con make cross" {
		t.Fatalf("memorias: %+v", p.Items)
	}
	all, _ := handoff.Build(ctx, memory(t), handoff.Request{Version: handoff.SchemaVersion, Project: "posta", Mode: handoff.ModeMemories, Limit: 1})
	if len(all.Items) != 1 {
		t.Fatalf("límite: %+v", all.Items)
	}
}

func TestBuildErrors(t *testing.T) {
	m := memory(t)
	cases := []struct {
		r    handoff.Request
		want errs.Code
	}{
		{handoff.Request{Version: 2, Project: "posta"}, errs.Invalid},
		{handoff.Request{Version: handoff.SchemaVersion}, errs.Invalid},
		{handoff.Request{Version: handoff.SchemaVersion, Project: "posta", Mode: "todo"}, errs.Invalid},
		{handoff.Request{Version: handoff.SchemaVersion, Project: "vacio"}, errs.StorageNotFound},
	}
	for _, tc := range cases {
		_, err := handoff.Build(ctx, m, tc.r)
		errstest.AssertCode(t, err, tc.want)
	}
}

func TestAskOverTheNetwork(t *testing.T) {
	n := transportfake.NewNetwork()
	asker := n.Join(transport.Peer{ID: "n1", Name: "pc", Addr: "100.64.0.2"})
	owner := n.Join(transport.Peer{ID: "n2", Name: "portatil", Addr: "100.64.0.1"})
	resp := handoff.NewResponder(memory(t))
	sctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { _ = owner.Serve(sctx, resp.Handle); close(done) }()
	defer func() { cancel(); <-done }()
	for !n.Serving("n2") {
		runtime.Gosched()
	}
	from, p, err := handoff.Ask(ctx, asker, "portatil", handoff.Request{Project: "posta"})
	if err != nil || from.Name != "portatil" || p.Items[0].Title != "Resumen nuevo" {
		t.Fatalf("Ask = %+v %+v %v", from, p, err)
	}
	_, _, err = handoff.Ask(ctx, asker, "portatil", handoff.Request{Project: "otro"})
	errstest.AssertCode(t, err, errs.StorageNotFound)
}
