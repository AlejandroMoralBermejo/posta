package cli_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/cli"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport/transportfake"
)

// startDeviceWithAlias es como startDevice, pero con su propia configuración
// (y alias) preparada ANTES de arrancar el servicio.
func startDeviceWithAlias(t *testing.T, n *transportfake.Network, p transport.Peer, alias string) device {
	t.Helper()
	node := n.Join(p)
	h := newHarness(t)
	h.net = node
	h.env["POSTA_CONFIG_DIR"] = t.TempDir()
	if alias != "" {
		_ = os.WriteFile(filepath.Join(h.env["POSTA_CONFIG_DIR"], "config.toml"), []byte("[identidad]\nalias = \""+alias+"\"\n"), 0o600)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		var log lockedBuffer // la red simulada ejecuta los handlers en el goroutine de quien envía
		cli.Run(ctx, []string{"daemon"}, cli.IO{In: strings.NewReader(""), Out: &log, Err: &log,
			Getenv: func(k string) string { return h.env[k] }, Getwd: os.Getwd,
			Network: func(int) transport.Transport { return node },
			BootID:  func() (string, error) { return "boot-" + p.Name, nil }})
		close(done)
	}()
	t.Cleanup(func() { cancel(); <-done })
	waitServing(t, n, p.ID, done)
	return device{h: h, run: h.run}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func TestAliasesTravelWithPairingAndNeverImpersonate(t *testing.T) {
	n := transportfake.NewNetwork()
	linux := startDeviceWithAlias(t, n, transport.Peer{ID: "n1", Name: "portatil", User: "ana@example.com", Addr: "100.64.0.1"}, "lap")
	pc := startDeviceWithAlias(t, n, transport.Peer{ID: "n2", Name: "pc", User: "ana@example.com", Addr: "100.64.0.2"}, "sobremesa")
	// El VPS de otra persona intenta hacerse llamar «pc».
	vps := startDeviceWithAlias(t, n, transport.Peer{ID: "n3", Name: "vps", User: "fran@example.com", Addr: "100.64.0.3"}, "pc")

	if _, stderr, code := linux.run("", "peers", "pair", "pc"); code != 0 {
		t.Fatalf("pair: %s", stderr)
	}
	if _, stderr, code := pc.run("", "peers", "accept", "lap"); code != 0 { // se acepta por alias
		t.Fatalf("accept por alias: %s", stderr)
	}
	if out, _, _ := pc.run("", "peers"); !strings.Contains(out, "portatil (lap)") {
		t.Fatalf("pc no conoce el alias de Linux:\n%s", out)
	}
	if out, _, _ := linux.run("", "peers"); !strings.Contains(out, "pc (sobremesa)") {
		t.Fatalf("Linux no conoce el alias de pc:\n%s", out)
	}

	// Los comandos aceptan el alias como destino.
	if out, stderr, code := linux.run("", "msg", "sobremesa", "hola por alias"); code != 0 {
		t.Fatalf("msg por alias: %d %q %q", code, out, stderr)
	}
	if out, _, _ := pc.run("", "inbox"); !strings.Contains(out, "hola por alias") && !strings.Contains(out, "de portatil") {
		t.Fatalf("el mensaje no llegó:\n%s", out)
	}

	// El alias «pc» del VPS se ignora: coincide con otro dispositivo de la red.
	vps.run("", "peers", "pair", "pc")
	if out, _, _ := pc.run("", "peers"); strings.Contains(out, "vps (pc)") {
		t.Fatalf("un alias no puede suplantar a otro dispositivo:\n%s", out)
	}
	// Y «pc» sigue resolviendo al dispositivo que se llama pc.
	if _, stderr, code := linux.run("", "net", "ping", "pc"); code != 0 {
		t.Fatalf("ping a pc: %s", stderr)
	}

	// Cambiar el alias lo anuncia a los pares de confianza.
	out, stderr, code := linux.run("", "config", "set", "identidad.alias", "portatil-casa")
	if code != 0 || !strings.Contains(out, "anunciado a 1") {
		t.Fatalf("anunciar alias: %d %q %q", code, out, stderr)
	}
	if out, _, _ := pc.run("", "peers"); !strings.Contains(out, "portatil (portatil-casa)") {
		t.Fatalf("el alias nuevo no llegó:\n%s", out)
	}
	if _, _, code := linux.run("", "config", "set", "identidad.alias", "No Válido!"); code != errs.ExitInvalid {
		t.Fatalf("alias inválido: código %d", code)
	}
}
