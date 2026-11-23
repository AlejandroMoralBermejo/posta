package memory_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/events"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/memory"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage/storagefake"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage/storagetest"
)

var ctx = context.Background()

func newService(t *testing.T) (*memory.Service, *[]string) {
	t.Helper()
	clock := storagetest.NewClock()
	bus := events.NewBus(nil)
	var seen []string
	for _, n := range events.Catalog() {
		_ = bus.Subscribe(n, "test", func(_ context.Context, e events.Event) error {
			seen = append(seen, e.Name.String())
			return nil
		})
	}
	n := 0
	svc := memory.New(storagefake.New(clock.Now), bus, memory.WithClock(clock.Now),
		memory.WithIDs(func() string { n++; return fmt.Sprintf("s%d", n) }))
	return svc, &seen
}

func TestSaveAndDeletePublishEvents(t *testing.T) {
	svc, seen := newService(t)
	o, err := svc.Save(ctx, storage.NewObservation{Title: "t", Content: "c", Project: "posta"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, o.ID); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(*seen) != "[memoria.guardada.v1 memoria.borrada.v1]" {
		t.Fatalf("eventos = %v", *seen)
	}
	_, err = svc.Save(ctx, storage.NewObservation{Title: "", Content: "c", Project: "posta"})
	errstest.AssertCode(t, err, errs.StorageInvalid)
	if len(*seen) != 2 {
		t.Fatalf("un guardado fallido publicó un evento: %v", *seen)
	}
}

func TestSessionLifecycleWithSummary(t *testing.T) {
	svc, seen := newService(t)
	sess, err := svc.StartSession(ctx, storage.Session{Project: "posta", Agent: "claude-code"})
	if err != nil || sess.ID != "s1" {
		t.Fatalf("StartSession = %+v, %v", sess, err)
	}
	o, err := svc.SessionSummary(ctx, sess.ID, "", "## Objetivo\nprobar")
	if err != nil {
		t.Fatal(err)
	}
	if o.Type != memory.TypeSessionSummary || o.Project != "posta" || o.SessionID != "s1" {
		t.Fatalf("resumen mal guardado: %+v", o)
	}
	if fmt.Sprint(*seen) != "[sesion.iniciada.v1 memoria.guardada.v1 sesion.cerrada.v1]" {
		t.Fatalf("eventos = %v", *seen)
	}
	// Un segundo resumen de una sesión ya cerrada se guarda sin intentar cerrarla otra vez.
	if _, err := svc.SessionSummary(ctx, sess.ID, "", "más"); err != nil {
		t.Fatalf("segundo resumen: %v", err)
	}
	_, err = svc.EndSession(ctx, sess.ID, "")
	errstest.AssertCode(t, err, errs.StorageConflict)
	_, err = svc.SessionSummary(ctx, "nope", "", "x")
	errstest.AssertCode(t, err, errs.StorageNotFound)
	_, err = svc.StartSession(ctx, storage.Session{})
	errstest.AssertCode(t, err, errs.StorageInvalid)
}

func TestRecentContextSeparatesSummaries(t *testing.T) {
	svc, _ := newService(t)
	for i := 1; i <= 4; i++ {
		_, _ = svc.Save(ctx, storage.NewObservation{Title: fmt.Sprintf("m%d", i), Content: "c", Project: "posta"})
		_, _ = svc.SessionSummary(ctx, "", "posta", fmt.Sprintf("resumen %d", i))
	}
	_, _ = svc.Save(ctx, storage.NewObservation{Title: "ajena", Content: "c", Project: "otro"})

	c, err := svc.RecentContext(ctx, "posta", 2)
	if err != nil {
		t.Fatal(err)
	}
	var sums, rec []string
	for _, o := range c.Summaries {
		sums = append(sums, o.Content)
	}
	for _, o := range c.Recent {
		rec = append(rec, o.Title)
	}
	if fmt.Sprint(sums) != "[resumen 4 resumen 3 resumen 2]" || fmt.Sprint(rec) != "[m4 m3]" {
		t.Fatalf("contexto: resúmenes=%v recientes=%v", sums, rec)
	}
	_, err = svc.RecentContext(ctx, "", 0)
	errstest.AssertCode(t, err, errs.Invalid)
}
