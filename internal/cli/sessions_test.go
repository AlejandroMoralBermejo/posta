package cli_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport/transportfake"
)

// Issue #100: el escenario del PC. «desktop» y «Harness» están en el mismo
// PC; «desktop» se escribe a sí mismo, y después escribe al portátil a una
// sesión que allí no existe.
func pairedPortatilAndPC(t *testing.T) (linux, pc device) {
	t.Helper()
	n := transportfake.NewNetwork()
	linux = startDeviceEnv(t, n, transport.Peer{ID: "n1", Name: "portatil", User: "ana@example.com", Addr: "100.64.0.1"},
		map[string]string{"POSTA_CONFIG_DIR": t.TempDir()})
	pc = startDeviceEnv(t, n, transport.Peer{ID: "n2", Name: "pc", DNSName: "pc.tailnet.ts.net.", User: "ana@example.com", Addr: "100.64.0.2"},
		map[string]string{"POSTA_CONFIG_DIR": t.TempDir()})
	if _, _, code := linux.run("", "peers", "pair", "pc"); code != 0 {
		t.Fatal("pair")
	}
	if _, _, code := pc.run("", "peers", "accept", "portatil"); code != 0 {
		t.Fatal("accept")
	}
	return linux, pc
}

const desktopID = "2357d829-daa0-4969-a7cc-1948c4d4270a"

// A: el agente sabe en qué equipo está, y escribir a su equipo sin sesión
// concreta lo explica (con to=, se entrega en local: beacon_test.go).
func TestAgentKnowsItsDeviceAndCannotMessageItself(t *testing.T) {
	_, pc := pairedPortatilAndPC(t)
	ctx := registerSession(t, pc, desktopID, "desktop")
	if !strings.Contains(ctx, "Este equipo: pc") || !strings.Contains(ctx, "Tus otros equipos: portatil") {
		t.Fatalf("el contexto inicial no dice en qué equipo está:\n%s", ctx)
	}
	if _, stderr, code := pc.run("", "config", "set", "identidad.alias", "sobremesa-casa"); code != 0 {
		t.Fatal("alias:", stderr)
	}
	for _, name := range []string{"pc", "PC", "pc.tailnet.ts.net", "100.64.0.2", "sobremesa-casa"} {
		_, stderr, code := pc.run("", "msg", name, "hola", "--me", desktopID)
		if code != errs.ExitInvalid || !strings.Contains(stderr, "transport.self") || !strings.Contains(stderr, "portatil") {
			t.Errorf("msg %s desde el propio pc: %d %q", name, code, stderr)
		}
	}
	if out, _, _ := pc.run("", "inbox"); !strings.Contains(out, "vacío") && strings.Contains(out, "#1") {
		t.Fatalf("no debía entregarse nada: %q", out)
	}
}

// B: un mensaje a una sesión que no existe en el destino se rechaza con la
// lista de las que sí hay (antes se aceptaba y nadie lo leía).
func TestMessageToUnknownSessionIsRejectedWithTheDirectory(t *testing.T) {
	linux, pc := pairedPortatilAndPC(t)
	registerSession(t, linux, "4d4b0e06-4278-46af-a5d6-62faa9412cb1", "claude linux")

	_, stderr, code := pc.run("", "msg", "portatil", "¿qué parte llevas?", "--to", "Harness", "--me", desktopID)
	if code != errs.ExitNotFound || !strings.Contains(stderr, "session.unknown") || !strings.Contains(stderr, "«claude linux» 4d4b0e06") {
		t.Fatalf("sesión inexistente: %d %q", code, stderr)
	}
	if out, _, _ := linux.run("", "inbox", "list", "--json"); strings.Contains(out, "qué parte llevas") || strings.Contains(out, `"id":1`) {
		t.Fatalf("no debía guardarse: %q", out)
	}
	// Por nombre, por id abreviado y sin to= sí llega.
	for _, to := range []string{"claude linux", "4d4b0e06", ""} {
		args := []string{"msg", "portatil", "hola", "--me", desktopID}
		if to != "" {
			args = append(args, "--to", to)
		}
		if _, stderr, code := pc.run("", args...); code != 0 {
			t.Errorf("to=%q: %d %q", to, code, stderr)
		}
	}
}

// C: un agente puede ver las sesiones de otro equipo (y las del suyo).
func TestSessionsDirectory(t *testing.T) {
	linux, pc := pairedPortatilAndPC(t)
	registerSession(t, pc, desktopID, "desktop")

	var res struct {
		Device   string `json:"device"`
		Sessions []struct {
			ID, Name, Agent, Project string
			Open                     bool
		} `json:"sessions"`
	}
	out, stderr, code := linux.run("", "sessions", "pc", "--json")
	if code != 0 {
		t.Fatalf("sessions pc: %d %q", code, stderr)
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatal(err, out)
	}
	if res.Device != "pc" || len(res.Sessions) != 1 || res.Sessions[0].ID != desktopID || res.Sessions[0].Name != "desktop" ||
		res.Sessions[0].Agent != "claude-code" || !res.Sessions[0].Open {
		t.Fatalf("directorio de pc: %+v", res)
	}
	// Sin equipo, o nombrando el propio: el de este equipo.
	for _, args := range [][]string{{"sessions"}, {"sessions", "pc"}} {
		if out, _, code := pc.run("", args...); code != 0 || !strings.Contains(out, "«desktop» 2357d829") {
			t.Fatalf("%v en el pc: %d %q", args, code, out)
		}
	}
	if out, _, _ := linux.run("", "sessions"); !strings.Contains(out, "sin sesiones") {
		t.Fatalf("el portátil no tiene sesiones: %q", out)
	}
}

// Ver sesiones no concede nada: el guardián lo deja pasar.
func TestSessionsListIsReadOnlyForTheGuard(t *testing.T) {
	h := newHarness(t)
	h.env["HOME"] = t.TempDir()
	if d := h.pre("s", "mcp__posta__sessions_list", map[string]any{"device": "pc"}); d != "" {
		t.Fatalf("sessions_list = %q", d)
	}
}
