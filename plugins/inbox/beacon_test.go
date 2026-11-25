package inbox_test

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage/storagefake"
	"github.com/AlejandroMoralBermejo/posta/plugins/inbox"
)

// Issue #102: la baliza es un código corto, sin caracteres confusos, que
// caduca y que se sustituye al emitir otra desde la misma sesión.
func TestBeaconLifecycle(t *testing.T) {
	for name, open := range map[string]func(t *testing.T) inbox.Store{
		"sqlite": func(t *testing.T) inbox.Store {
			s, err := inbox.OpenSQLite(filepath.Join(t.TempDir(), "inbox.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.Close() })
			return s
		},
		"memoria": func(*testing.T) inbox.Store { return inbox.NewMemoryStore() },
	} {
		t.Run(name, func(t *testing.T) {
			clock := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
			svc := inbox.New(open(t), storagefake.New(nil), func() (string, error) { return "boot", nil }, func() time.Time { return clock })
			svc.SetNamer(func(_ context.Context, id string) string { return map[string]string{"sesion-a": "desktop"}[id] })

			if _, err := svc.EmitBeacon(ctx, " ", ""); !hasCode(err, errs.Invalid) {
				t.Fatalf("sin me: %v", err)
			}
			b, err := svc.EmitBeacon(ctx, "sesion-a", "quiero hablar con Harness")
			if err != nil {
				t.Fatal(err)
			}
			if !regexp.MustCompile(`^[2-9A-HJKMNP-Z]{3}-[2-9A-HJKMNP-Z]{3}$`).MatchString(b.Code) {
				t.Fatalf("código %q: se esperan 6 caracteres sin 0/O/1/I/L", b.Code)
			}
			if b.Name != "desktop" || b.Session != "sesion-a" || !b.Expires.Equal(clock.Add(inbox.BeaconTTL)) {
				t.Fatalf("baliza: %+v", b)
			}
			// Se encuentra aunque se dicte en minúsculas y con espacios.
			got, err := svc.LookupBeacon(ctx, " "+strings.ToLower(strings.ReplaceAll(b.Code, "-", " "))+" ")
			if err != nil || got.Session != "sesion-a" || got.Note != "quiero hablar con Harness" || got.Code != b.Code {
				t.Fatalf("buscar: %+v %v", got, err)
			}
			if _, err := svc.LookupBeacon(ctx, "ABC"); !hasCode(err, errs.Invalid) {
				t.Fatalf("código corto: %v", err)
			}
			// Emitir otra desde la misma sesión sustituye a la anterior.
			b2, err := svc.EmitBeacon(ctx, "sesion-a", "")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.LookupBeacon(ctx, b.Code); b2.Code != b.Code && !hasCode(err, errs.BeaconUnknown) {
				t.Fatalf("la anterior sigue activa: %v", err)
			}
			if _, err := svc.LookupBeacon(ctx, b2.Code); err != nil {
				t.Fatal(err)
			}
			// Caduca a los 30 minutos.
			clock = clock.Add(inbox.BeaconTTL + time.Second)
			if _, err := svc.LookupBeacon(ctx, b2.Code); !hasCode(err, errs.BeaconUnknown) {
				t.Fatalf("caducada: %v", err)
			}
		})
	}
}

func hasCode(err error, want errs.Code) bool {
	code, ok := errs.CodeOf(err)
	return ok && code == want
}
