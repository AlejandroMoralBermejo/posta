package events_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/events"
)

var at = time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)

func TestSubscribersReceiveEventsInSubscriptionOrder(t *testing.T) {
	bus := events.NewBus(nil)
	var got []string
	for _, name := range []string{"a", "b", "c"} {
		name := name
		if err := bus.Subscribe(events.MemoriaGuardadaV1, name, func(_ context.Context, e events.Event) error {
			got = append(got, name+":"+e.Payload.(string))
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := bus.Publish(context.Background(), events.Event{Name: events.MemoriaGuardadaV1, At: at, Payload: "x"}); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(got) != "[a:x b:x c:x]" {
		t.Fatalf("entregas = %v", got)
	}
}

func TestEventsOnlyReachTheirSubscribers(t *testing.T) {
	bus := events.NewBus(nil)
	var calls int
	_ = bus.Subscribe(events.SesionCerradaV1, "s", func(context.Context, events.Event) error { calls++; return nil })
	_ = bus.Publish(context.Background(), events.Event{Name: events.MemoriaGuardadaV1, At: at})
	if calls != 0 {
		t.Fatalf("un suscriptor de sesion.cerrada recibió memoria.guardada")
	}
}

func TestFailingSubscriberIsIsolatedAndReportedWithCode(t *testing.T) {
	var reported []error
	var who []string
	bus := events.NewBus(func(sub string, _ events.Event, err error) {
		who = append(who, sub)
		reported = append(reported, err)
	})
	var lastRan bool
	_ = bus.Subscribe(events.MemoriaGuardadaV1, "falla", func(context.Context, events.Event) error { return errors.New("boom") })
	_ = bus.Subscribe(events.MemoriaGuardadaV1, "panico", func(context.Context, events.Event) error { panic("ay") })
	_ = bus.Subscribe(events.MemoriaGuardadaV1, "sano", func(context.Context, events.Event) error { lastRan = true; return nil })

	if err := bus.Publish(context.Background(), events.Event{Name: events.MemoriaGuardadaV1, At: at}); err != nil {
		t.Fatalf("el publicador no debe recibir errores de suscriptores: %v", err)
	}
	if !lastRan {
		t.Fatal("el suscriptor sano no se ejecutó")
	}
	if fmt.Sprint(who) != "[falla panico]" {
		t.Fatalf("informados = %v", who)
	}
	for _, err := range reported {
		errstest.AssertCode(t, err, errs.EventHandlerFailed)
	}
}

func TestUnknownEventsAreRejectedWithCode(t *testing.T) {
	bus := events.NewBus(nil)
	errstest.AssertCode(t, bus.Subscribe(events.Name{}, "p", func(context.Context, events.Event) error { return nil }), errs.EventUnknown)
	errstest.AssertCode(t, bus.Publish(context.Background(), events.Event{}), errs.EventUnknown)
	_, err := events.Lookup("memoria.inventada.v1")
	errstest.AssertCode(t, err, errs.EventUnknown)
	errstest.AssertCode(t, bus.Subscribe(events.SesionCerradaV1, "p", nil), errs.Invalid)
}

func TestLookupResolvesCatalogNames(t *testing.T) {
	n, err := events.Lookup("sesion.cerrada.v1")
	if err != nil || n != events.SesionCerradaV1 {
		t.Fatalf("Lookup = %v, %v", n, err)
	}
}

func TestCatalogNamesAreVersioned(t *testing.T) {
	re := regexp.MustCompile(`^[a-z]+\.[a-z]+\.v[1-9][0-9]*$`)
	for _, n := range events.Catalog() {
		if !re.MatchString(n.String()) {
			t.Errorf("%q no sigue dominio.accion.vN", n)
		}
	}
	if len(events.Catalog()) < 5 {
		t.Fatalf("catálogo incompleto: %v", events.Catalog())
	}
}

// Con -race: suscripciones y publicaciones concurrentes no producen carreras
// y cada publicación llega a los suscriptores registrados antes de ella.
func TestConcurrentSubscribeAndPublish(t *testing.T) {
	bus := events.NewBus(nil)
	var delivered atomic.Int64
	if err := bus.Subscribe(events.NodoArrancadoV1, "base", func(context.Context, events.Event) error {
		delivered.Add(1)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	const publishers, perPublisher = 8, 50
	var wg sync.WaitGroup
	for i := 0; i < publishers; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < perPublisher; j++ {
				_ = bus.Publish(context.Background(), events.Event{Name: events.NodoArrancadoV1, At: at})
			}
		}()
		go func() {
			defer wg.Done()
			_ = bus.Subscribe(events.NodoArrancadoV1, "tarde", func(context.Context, events.Event) error { return nil })
		}()
	}
	wg.Wait()
	if got := delivered.Load(); got != publishers*perPublisher {
		t.Fatalf("entregas al suscriptor base = %d, se esperaban %d", got, publishers*perPublisher)
	}
}
