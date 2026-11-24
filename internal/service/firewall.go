package service

import (
	"context"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
)

// El cortafuegos de Windows (issue #98).
//
// La primera vez que posta.exe escucha, Windows pregunta si dejarlo pasar. Si
// el usuario marca solo «redes públicas», Windows crea además reglas de
// BLOQUEO para las privadas, y la red de Tailscale es privada: Posta queda
// sordo para los demás equipos, aunque un ping a sí mismo funcione.
//
// Leer las reglas no necesita administrador; cambiarlas sí, así que el
// arreglo se lanza elevado y Windows muestra su ventana de permisos (UAC).

// FirewallRuleName es el nombre (fijo, para ser idempotente) de la regla de Posta.
const FirewallRuleName = "Posta-Tailscale"

// TailscaleRanges son las direcciones de las que Tailscale asigna IPs: la
// regla de Posta solo admite conexiones desde ellas.
var TailscaleRanges = []string{"100.64.0.0/10", "fd7a:115c:a1e0::/48"}

// FirewallRule es una regla de entrada que afecta a Posta.
type FirewallRule struct {
	Name    string
	Display string
	Action  string // Allow | Block
	Enabled bool
	Ports   string // LocalPort ("7349", "Any", …)
}

// FirewallState es lo que el cortafuegos de Windows hace con Posta.
type FirewallState struct {
	Rules []FirewallRule
	Port  int
}

// Blocking son las reglas activas que bloquean posta.exe.
func (s FirewallState) Blocking() []FirewallRule {
	var out []FirewallRule
	for _, r := range s.Rules {
		if r.Enabled && strings.EqualFold(r.Action, "Block") {
			out = append(out, r)
		}
	}
	return out
}

// Allowed indica si la regla de Posta existe, está activa y abre el puerto.
func (s FirewallState) Allowed() bool {
	for _, r := range s.Rules {
		if r.Name == FirewallRuleName && r.Enabled && strings.EqualFold(r.Action, "Allow") && hasPort(r.Ports, s.Port) {
			return true
		}
	}
	return false
}

// OK: los demás equipos pueden llegar a Posta.
func (s FirewallState) OK() bool { return s.Allowed() && len(s.Blocking()) == 0 }

// Summary describe el estado en una línea, con lo que hay que hacer.
func (s FirewallState) Summary() string {
	if b := s.Blocking(); len(b) > 0 {
		names := make([]string, len(b))
		for i, r := range b {
			names[i] = "«" + r.Display + "»"
		}
		return fmt.Sprintf("BLOQUEADO por %s: tus otros dispositivos no pueden llegar. Arréglalo con: posta service firewall fix", strings.Join(names, ", "))
	}
	if !s.Allowed() {
		for _, r := range s.Rules {
			if r.Name == FirewallRuleName {
				return fmt.Sprintf("la regla de Posta no abre el puerto %d (¿cambiaste servicio.puerto?). Actualízala con: posta service firewall fix", s.Port)
			}
		}
		return "sin regla para Posta: Windows puede bloquear a tus otros dispositivos. Créala con: posta service firewall fix"
	}
	return fmt.Sprintf("permitido (TCP %d, solo desde Tailscale)", s.Port)
}

func hasPort(ports string, port int) bool {
	for _, p := range strings.Split(ports, ",") {
		if strings.TrimSpace(p) == strconv.Itoa(port) {
			return true
		}
	}
	return false
}

// psQuote escribe s como cadena literal de PowerShell.
func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// FirewallCheckScript lista las reglas de entrada de binary y la de Posta,
// una por línea: RULE|nombre|acción|activa|puertos|nombre visible.
func FirewallCheckScript(binary string) string {
	return "$p = " + psQuote(binary) + "\n" +
		"$r = @(Get-NetFirewallApplicationFilter | Where-Object { $_.Program -ieq $p } | Get-NetFirewallRule)\n" +
		"$r += @(Get-NetFirewallRule -Name " + psQuote(FirewallRuleName) + " -ErrorAction SilentlyContinue)\n" +
		"$r | Where-Object { $_.Direction -eq 'Inbound' } | Sort-Object Name -Unique | ForEach-Object {\n" +
		"  $ports = (($_ | Get-NetFirewallPortFilter).LocalPort) -join ','\n" +
		"  'RULE|{0}|{1}|{2}|{3}|{4}' -f $_.Name, $_.Action, $_.Enabled, $ports, $_.DisplayName\n" +
		"}\n"
}

// ParseFirewall interpreta la salida de FirewallCheckScript.
func ParseFirewall(out string, port int) FirewallState {
	s := FirewallState{Port: port}
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(strings.TrimSpace(line), "|", 6)
		if len(f) != 6 || f[0] != "RULE" {
			continue
		}
		s.Rules = append(s.Rules, FirewallRule{Name: f[1], Action: f[2], Enabled: strings.EqualFold(f[3], "True"), Ports: f[4], Display: f[5]})
	}
	return s
}

// FirewallFixScript quita las reglas que bloquean binary y (re)crea la de
// Posta: entrada, TCP, el puerto, solo binary y solo desde Tailscale.
func FirewallFixScript(binary string, port int) string {
	ranges := make([]string, len(TailscaleRanges))
	for i, r := range TailscaleRanges {
		ranges[i] = psQuote(r)
	}
	return "$ErrorActionPreference = 'Stop'\n" +
		"$p = " + psQuote(binary) + "\n" +
		"Get-NetFirewallApplicationFilter | Where-Object { $_.Program -ieq $p } | Get-NetFirewallRule |\n" +
		"  Where-Object { $_.Direction -eq 'Inbound' -and $_.Action -eq 'Block' } | Remove-NetFirewallRule\n" +
		FirewallRemoveScript() +
		"New-NetFirewallRule -Name " + psQuote(FirewallRuleName) + " -DisplayName 'Posta (Tailscale)' " +
		"-Description 'Posta: conexiones de tus otros dispositivos, solo por Tailscale (posta service firewall).' " +
		"-Direction Inbound -Action Allow -Protocol TCP -LocalPort " + strconv.Itoa(port) + " -Program $p " +
		"-RemoteAddress " + strings.Join(ranges, ",") + " -Profile Any | Out-Null\n"
}

// FirewallRemoveScript quita la regla de Posta (si existe).
func FirewallRemoveScript() string {
	return "Get-NetFirewallRule -Name " + psQuote(FirewallRuleName) + " -ErrorAction SilentlyContinue | Remove-NetFirewallRule\n"
}

// encodeCommand codifica un script para -EncodedCommand (UTF-16LE en base64):
// así no hay comillas que escapar entre procesos.
func encodeCommand(script string) string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, 0, 2*len(u))
	for _, c := range u {
		b = append(b, byte(c), byte(c>>8))
	}
	return base64.StdEncoding.EncodeToString(b)
}

// psArgs son los argumentos de powershell.exe para ejecutar script.
func psArgs(script string) []string {
	return []string{"-NoProfile", "-NonInteractive", "-EncodedCommand", encodeCommand(script)}
}

// elevatedArgs ejecuta script como administrador: Windows muestra su ventana
// de permisos (UAC) y el humano decide. Devuelve el código del script.
func elevatedArgs(script string) []string {
	launcher := "$pr = Start-Process powershell.exe -Verb RunAs -Wait -PassThru -WindowStyle Hidden " +
		"-ArgumentList '-NoProfile','-NonInteractive','-EncodedCommand','" + encodeCommand(script) + "'\n" +
		"exit $pr.ExitCode\n"
	return psArgs(launcher)
}

// Firewall consulta y cambia el cortafuegos de Windows para Posta.
type Firewall struct {
	Binary string
	Port   int
	Run    Runner
}

// Status lee las reglas (sin administrador).
func (f Firewall) Status(ctx context.Context) (FirewallState, error) {
	out, err := f.Run(ctx, "powershell.exe", psArgs(FirewallCheckScript(f.Binary))...)
	if err != nil {
		return FirewallState{}, errs.Wrap(errs.Internal, err, "leer el cortafuegos de Windows: "+strings.TrimSpace(string(out)))
	}
	return ParseFirewall(string(out), f.Port), nil
}

// Fix quita los bloqueos y crea la regla de Posta (pide UAC).
func (f Firewall) Fix(ctx context.Context) error {
	return f.elevated(ctx, FirewallFixScript(f.Binary, f.Port))
}

// Remove quita la regla de Posta (pide UAC).
func (f Firewall) Remove(ctx context.Context) error {
	return f.elevated(ctx, "$ErrorActionPreference = 'Stop'\n"+FirewallRemoveScript())
}

func (f Firewall) elevated(ctx context.Context, script string) error {
	out, err := f.Run(ctx, "powershell.exe", elevatedArgs(script)...)
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if strings.Contains(strings.ToLower(msg), "cancel") {
			return errs.New(errs.Canceled, "cancelado en la ventana de permisos de Windows: no se ha cambiado nada")
		}
		return errs.Wrap(errs.Internal, err, "cambiar el cortafuegos de Windows: "+msg)
	}
	return nil
}
