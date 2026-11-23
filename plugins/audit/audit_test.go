package audit_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/events"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/plugin"
	"github.com/AlejandroMoralBermejo/posta/plugins/audit"
)

var ctx = context.Background()

func open(t *testing.T) (*audit.Log, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit.db")
	l, err := audit.Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l, path
}

func ev(name events.Name, payload any) events.Event {
	return events.Event{Name: name, At: time.Now(), Origin: "local", Payload: payload}
}

func TestChainVerifiesAndDetectsTampering(t *testing.T) {
	l, path := open(t)
	_, _ = l.Append(ctx, ev(events.ParEmparejadoV1, map[string]string{"name": "pc"}))
	_, _ = l.Append(ctx, ev(events.GuardianContaminadaV1, map[string]string{"session": "s1", "origin": "pc"}))
	_, _ = l.Append(ctx, ev(events.GuardianConfianzaV1, map[string]string{"session": "s1", "origin": "pc"}))
	if n, err := l.Verify(ctx); err != nil || n != 3 {
		t.Fatalf("Verify = %d, %v", n, err)
	}

	// Alguien edita la base a mano: cambiar, borrar o reordenar rompe la cadena.
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	tamper := []string{
		`UPDATE entries SET payload = '{"session":"s1","origin":"vps"}' WHERE seq = 3`,
		`DELETE FROM entries WHERE seq = 2`,
	}
	for _, q := range tamper {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
		_, err := l.Verify(ctx)
		errstest.AssertCode(t, err, errs.IntegrityBroken)
	}
}

func TestListFilters(t *testing.T) {
	l, _ := open(t)
	_, _ = l.Append(ctx, ev(events.ParRechazadoV1, map[string]string{"name": "vps"}))
	_, _ = l.Append(ctx, ev(events.GuardianDecisionV1, map[string]string{"decision": "deny", "tool": "Edit"}))
	_, _ = l.Append(ctx, ev(events.GuardianDecisionV1, map[string]string{"decision": "ask", "tool": "Bash"}))
	if got, _ := l.List(ctx, audit.Filter{Event: "guardian"}); len(got) != 2 {
		t.Fatalf("filtro por evento: %d", len(got))
	}
	if got, _ := l.List(ctx, audit.Filter{Text: "VPS"}); len(got) != 1 || got[0].Event != "par.rechazado.v1" {
		t.Fatalf("filtro por texto: %+v", got)
	}
	if got, _ := l.List(ctx, audit.Filter{Limit: 1}); len(got) != 1 || got[0].Seq != 3 {
		t.Fatalf("límite (las más recientes): %+v", got)
	}
	if got, _ := l.List(ctx, audit.Filter{Since: time.Now().Add(time.Hour)}); len(got) != 0 {
		t.Fatalf("filtro por fecha: %d", len(got))
	}
}

func TestConcurrentWritersKeepTheChain(t *testing.T) {
	_, path := open(t)
	var wg sync.WaitGroup
	for range 4 { // varios procesos (hooks, servicio) escribiendo a la vez
		wg.Add(1)
		go func() {
			defer wg.Done()
			l, err := audit.Open(path, nil)
			if err != nil {
				t.Error(err)
				return
			}
			defer func() { _ = l.Close() }()
			for range 10 {
				if _, err := l.Append(ctx, ev(events.GuardianDecisionV1, map[string]string{"decision": "ask"})); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	l, _ := audit.Open(path, nil)
	defer func() { _ = l.Close() }()
	if n, err := l.Verify(ctx); err != nil || n != 40 {
		t.Fatalf("Verify tras escrituras concurrentes = %d, %v", n, err)
	}
}

func TestPluginHasNoCapabilitiesAndCannotBreakTheKernel(t *testing.T) {
	l, _ := open(t)
	var handlerErrs []error
	bus := events.NewBus(func(_ string, _ events.Event, err error) { handlerErrs = append(handlerErrs, err) })
	reg, err := plugin.NewRegistry(kernel.Version, bus, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(audit.Plugin{Log: l}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if granted, _ := reg.Granted(audit.ID); len(granted) != 0 {
		t.Fatalf("el plugin de auditoría no necesita capacidades: %v", granted)
	}
	if err := bus.Publish(ctx, ev(events.ParRevocadoV1, map[string]string{"name": "pc"})); err != nil {
		t.Fatal(err)
	}
	if got, _ := l.List(ctx, audit.Filter{}); len(got) != 1 {
		t.Fatalf("el evento no quedó auditado: %+v", got)
	}
	// El registro se rompe (disco, permisos…): el publicador no se entera.
	_ = l.Close()
	if err := bus.Publish(ctx, ev(events.GuardianConfianzaV1, nil)); err != nil {
		t.Fatalf("un fallo de la auditoría llegó al núcleo: %v", err)
	}
	if len(handlerErrs) != 1 {
		t.Fatalf("el fallo debe notificarse por el canal de errores del bus: %v", handlerErrs)
	}
	errstest.AssertCode(t, handlerErrs[0], errs.EventHandlerFailed)
}
