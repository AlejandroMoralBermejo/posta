package cli_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport/transportfake"
)

const harnessID = "9f1c2b3a-1111-4222-8333-944455556666"

// Issue #102 (A): «desktop» y «Harness» están en el mismo PC y se escriben
// por Posta, no por la terminal: entrega local, con aviso y envuelta.
func TestLocalDeliveryBetweenSessionsOfTheSameDevice(t *testing.T) {
	_, pc := pairedPortatilAndPC(t)
	ctx := registerSession(t, pc, desktopID, "desktop")
	registerSession(t, pc, harnessID, "Harness")
	if !strings.Contains(ctx, `msg_send(device="pc", to=`) {
		t.Fatalf("el contexto no dice cómo escribir a otra sesión del mismo equipo:\n%s", ctx)
	}

	out, stderr, code := pc.run("", "msg", "pc", "¿qué parte llevas?", "--to", "Harness", "--me", desktopID)
	if code != 0 || !strings.Contains(out, "pc → sesión «Harness»") {
		t.Fatalf("entrega local: %d %q %q", code, out, stderr)
	}
	if n := postTool(pc, harnessID); !strings.Contains(n, "#1 mensaje de pc") {
		t.Fatalf("Harness no recibe el aviso: %q", n)
	}
	if n := postTool(pc, desktopID); n != "" {
		t.Fatalf("el remitente no debe recibir aviso de lo suyo: %q", n)
	}
	read, _, _ := pc.run("", "inbox", "read", "1")
	if !strings.Contains(read, "¿qué parte llevas?") || !strings.Contains(read, "posta-externo") {
		t.Fatalf("lo local también se entrega envuelto: %q", read)
	}

	// Por alias, y respondiendo por el buzón, también vale.
	if _, stderr, code := pc.run("", "config", "set", "identidad.alias", "sobremesa-casa"); code != 0 {
		t.Fatal("alias:", stderr)
	}
	if _, stderr, code := pc.run("", "msg", "sobremesa-casa", "hola", "--to", desktopID, "--me", harnessID); code != 0 {
		t.Fatalf("por alias: %d %q", code, stderr)
	}
	if _, stderr, code := pc.run("", "inbox", "reply", "1", "la parte de tests", "--me", harnessID); code != 0 {
		t.Fatalf("responder en local: %d %q", code, stderr)
	}

	for _, c := range []struct {
		name string
		args []string
		code int
		want string
	}{
		{"sin to", []string{"msg", "pc", "hola", "--me", desktopID}, errs.ExitInvalid, "indica to="},
		{"a sí misma", []string{"msg", "pc", "hola", "--to", "desktop", "--me", desktopID}, errs.ExitInvalid, "tu propia sesión"},
		{"sesión inexistente", []string{"msg", "pc", "hola", "--to", "Orca", "--me", desktopID}, errs.ExitNotFound, "«Harness»"},
	} {
		if _, stderr, code := pc.run("", c.args...); code != c.code || !strings.Contains(stderr, c.want) {
			t.Errorf("%s: %d %q", c.name, code, stderr)
		}
	}
}

type beaconOut struct {
	Code       string `json:"code"`
	Session    string `json:"session"`
	Name       string `json:"name"`
	Note       string `json:"note"`
	Device     string `json:"device"`
	GreetingID int64  `json:"greeting_id"`
}

func emitBeacon(t *testing.T, d device, me, note string) string {
	t.Helper()
	out, stderr, code := d.run("", "beacon", "emit", "--me", me, "--note", note, "--json")
	var b beaconOut
	if code != 0 || json.Unmarshal([]byte(out), &b) != nil || b.Code == "" {
		t.Fatalf("beacon emit: %d %q %q", code, out, stderr)
	}
	return b.Code
}

func findBeacon(t *testing.T, d device, code, me string) beaconOut {
	t.Helper()
	out, stderr, exit := d.run("", "beacon", "find", code, "--me", me, "--json")
	var b beaconOut
	if exit != 0 || json.Unmarshal([]byte(out), &b) != nil {
		t.Fatalf("beacon find: %d %q %q", exit, out, stderr)
	}
	return b
}

// Issue #102 (B): el humano lleva el código de un agente a otro; el segundo
// lo encuentra en el otro equipo y le saluda con su id.
func TestBeaconConnectsSessionsAcrossDevices(t *testing.T) {
	linux, pc := pairedPortatilAndPC(t)
	const linuxID = "4d4b0e06-4278-46af-a5d6-62faa9412cb1"
	registerSession(t, linux, linuxID, "claude linux")
	registerSession(t, pc, desktopID, "desktop")

	code := emitBeacon(t, linux, linuxID, "coordinar la release")
	found := findBeacon(t, pc, strings.ToLower(code), desktopID)
	if found.Device != "portatil" || found.Session != linuxID || found.Name != "claude linux" || found.Note != "coordinar la release" || found.GreetingID == 0 {
		t.Fatalf("encontrada: %+v", found)
	}
	// El saludo llega a la sesión emisora, con el id de quien la buscó.
	if n := postTool(linux, linuxID); !strings.Contains(n, "mensaje de pc") {
		t.Fatalf("sin aviso del saludo: %q", n)
	}
	list, _, _ := linux.run("", "inbox", "list", "--json")
	if !strings.Contains(list, `"from_session": "`+desktopID+`"`) || !strings.Contains(list, `"to": "`+linuxID+`"`) {
		t.Fatalf("saludo: %s", list)
	}
	read, _, _ := linux.run("", "inbox", "read", "1")
	if !strings.Contains(read, "«desktop» (id "+desktopID+")") || !strings.Contains(read, `msg_send(device="pc", to="`+desktopID+`"`) {
		t.Fatalf("el saludo no dice cómo responder: %q", read)
	}
}

// También entre dos sesiones del mismo equipo.
func TestBeaconOnTheSameDevice(t *testing.T) {
	_, pc := pairedPortatilAndPC(t)
	registerSession(t, pc, desktopID, "desktop")
	registerSession(t, pc, harnessID, "Harness")

	code := emitBeacon(t, pc, harnessID, "")
	if found := findBeacon(t, pc, code, desktopID); found.Device != "pc" || found.Session != harnessID || found.GreetingID == 0 {
		t.Fatalf("encontrada en local: %+v", found)
	}
	if n := postTool(pc, harnessID); !strings.Contains(n, "mensaje de pc") {
		t.Fatalf("sin aviso del saludo local: %q", n)
	}
	// Buscar la propia baliza no tiene sentido.
	if _, stderr, exit := pc.run("", "beacon", "find", code, "--me", harnessID); exit != errs.ExitInvalid || !strings.Contains(stderr, "es tuya") {
		t.Fatalf("propia: %d %q", exit, stderr)
	}
}

// Solo responden los equipos emparejados; un código que nadie tiene da
// beacon.unknown.
func TestBeaconOnlyFromTrustedDevices(t *testing.T) {
	n := transportfake.NewNetwork()
	linux := startDeviceEnv(t, n, transport.Peer{ID: "n1", Name: "portatil", User: "ana@example.com", Addr: "100.64.0.1"}, nil)
	pc := startDeviceEnv(t, n, transport.Peer{ID: "n2", Name: "pc", User: "ana@example.com", Addr: "100.64.0.2"}, nil)
	vps := startDeviceEnv(t, n, transport.Peer{ID: "n3", Name: "vps", User: "otro@example.com", Addr: "100.64.0.3"}, nil)
	if _, _, code := linux.run("", "peers", "pair", "pc"); code != 0 {
		t.Fatal("pair")
	}
	if _, _, code := pc.run("", "peers", "accept", "portatil"); code != 0 {
		t.Fatal("accept")
	}
	registerSession(t, pc, desktopID, "desktop")
	registerSession(t, vps, harnessID, "intruso")

	code := emitBeacon(t, vps, harnessID, "")
	_, stderr, exit := pc.run("", "beacon", "find", code, "--me", desktopID)
	if exit != errs.ExitNotFound || !strings.Contains(stderr, "beacon.unknown") || !strings.Contains(stderr, "portatil") {
		t.Fatalf("baliza de un equipo no emparejado: %d %q", exit, stderr)
	}
	if _, stderr, exit := pc.run("", "beacon", "find", "K7Q", "--me", desktopID); exit != errs.ExitInvalid {
		t.Fatalf("código mal formado: %d %q", exit, stderr)
	}
	if _, stderr, exit := pc.run("", "beacon", "find", code); exit != errs.ExitInvalid || !strings.Contains(stderr, "falta me") {
		t.Fatalf("sin --me: %d %q", exit, stderr)
	}
}

// Emitir una baliza no envía nada: el guardián la deja pasar.
func TestBeaconEmitIsReadOnlyForTheGuard(t *testing.T) {
	h := newHarness(t)
	h.env["HOME"] = t.TempDir()
	if d := h.pre("s", "mcp__posta__beacon_emit", map[string]any{"me": "s"}); d != "" {
		t.Fatalf("beacon_emit = %q", d)
	}
}
