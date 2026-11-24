package service

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
)

// Lo que deja el diálogo de Windows si se marca solo «redes públicas»: un
// permiso para las públicas y bloqueos para las privadas (TCP y UDP).
const promptPublicOnly = `RULE|TCP Query User{5CB29B48}|Allow|True|Any|posta.exe
RULE|TCP Query User{5CB29B48-9733}|Block|True|Any|posta.exe
RULE|UDP Query User{FE1A7B53-8DB7}|Block|True|Any|posta.exe
`

func TestFirewallState(t *testing.T) {
	ours := "RULE|" + FirewallRuleName + "|Allow|True|7349|Posta (Tailscale)\n"
	for _, tc := range []struct {
		name, out string
		ok        bool
		summary   string
	}{
		{"bloqueado por el diálogo", promptPublicOnly, false, "BLOQUEADO por «posta.exe», «posta.exe»"},
		{"sin regla", "", false, "sin regla para Posta"},
		{"regla de Posta", ours, true, "permitido (TCP 7349"},
		{"regla de Posta + bloqueo: gana el bloqueo", ours + promptPublicOnly, false, "BLOQUEADO"},
		{"otro puerto", "RULE|" + FirewallRuleName + "|Allow|True|7350|Posta (Tailscale)\n", false, "no abre el puerto 7349"},
		{"desactivada", "RULE|" + FirewallRuleName + "|Allow|False|7349|Posta (Tailscale)\n", false, "no abre el puerto"},
		{"bloqueo desactivado no cuenta", ours + "RULE|x|Block|False|Any|viejo\r\n", true, "permitido"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := ParseFirewall(tc.out, 7349)
			if st.OK() != tc.ok || !strings.Contains(st.Summary(), tc.summary) {
				t.Fatalf("OK=%v %q", st.OK(), st.Summary())
			}
		})
	}
}

// La regla abre lo mínimo: TCP, el puerto, solo posta.exe y solo Tailscale.
func TestFirewallFixScriptOpensOnlyWhatPostaNeeds(t *testing.T) {
	bin := `C:\Users\O'Neil\AppData\Local\posta\bin\posta.exe`
	s := FirewallFixScript(bin, 7349)
	for _, want := range []string{
		`$p = 'C:\Users\O''Neil\AppData\Local\posta\bin\posta.exe'`,
		"-Name 'Posta-Tailscale'", "-Direction Inbound", "-Action Allow", "-Protocol TCP", "-LocalPort 7349",
		"-Program $p", "-RemoteAddress '100.64.0.0/10','fd7a:115c:a1e0::/48'",
		// Solo se quitan los BLOQUEOS de entrada de posta.exe.
		"$_.Direction -eq 'Inbound' -and $_.Action -eq 'Block'",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("falta %q en:\n%s", want, s)
		}
	}
	if strings.Contains(s, "Any -RemoteAddress Any") || strings.Contains(s, "-RemoteAddress Any") {
		t.Fatal("la regla no puede abrirse a cualquier dirección")
	}
}

func decode(t *testing.T, args []string) string {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(args[len(args)-1])
	if err != nil {
		t.Fatal(err)
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	return string(utf16.Decode(u))
}

// El arreglo se lanza elevado (UAC) con el script codificado: ni comillas que
// escapar ni nada que el usuario no vea en la ventana de permisos.
func TestFirewallFixRunsElevated(t *testing.T) {
	var got []string
	fw := Firewall{Binary: `C:\posta.exe`, Port: 7349, Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
		got = append([]string{name}, args...)
		return nil, nil
	}}
	if err := fw.Fix(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got[0] != "powershell.exe" {
		t.Fatalf("programa: %v", got)
	}
	launcher := decode(t, got)
	if !strings.Contains(launcher, "-Verb RunAs") || !strings.Contains(launcher, "exit $pr.ExitCode") {
		t.Fatalf("no se eleva: %s", launcher)
	}
	inner := launcher[strings.Index(launcher, "'-EncodedCommand','")+len("'-EncodedCommand','"):]
	inner = inner[:strings.Index(inner, "'")]
	if s := decode(t, []string{inner}); s != FirewallFixScript(`C:\posta.exe`, 7349) {
		t.Fatalf("el script elevado no es el de arreglo:\n%s", s)
	}
}

func TestFirewallUACCanceled(t *testing.T) {
	fw := Firewall{Binary: `C:\posta.exe`, Port: 7349, Run: func(context.Context, string, ...string) ([]byte, error) {
		return []byte("Start-Process : This command cannot be run due to the error: The operation was canceled by the user."), errors.New("exit status 1")
	}}
	errstest.AssertCode(t, fw.Fix(context.Background()), errs.Canceled)
	errstest.AssertCode(t, fw.Remove(context.Background()), errs.Canceled)
}
