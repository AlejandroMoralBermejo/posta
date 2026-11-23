package cli_test

import (
	"strings"
	"testing"
	"time"
)

// El panel arranca con los datos reales y sale con «q» sin dejar el terminal a medias.
func TestTUIStartsAndQuits(t *testing.T) {
	h := newHarness(t)
	h.env["HOME"] = t.TempDir()
	done := make(chan struct{})
	var out string
	var code int
	go func() {
		defer close(done)
		out, _, code = h.run("q", "tui")
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("el panel no terminó con «q»")
	}
	// Sale limpio: devuelve el terminal a la pantalla normal y muestra el cursor.
	if code != 0 || !strings.Contains(out, "\x1b[?1049l") || !strings.Contains(out, "\x1b[?25h") {
		t.Fatalf("tui: código %d, salida %q", code, out)
	}
}
