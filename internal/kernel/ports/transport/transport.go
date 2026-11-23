// Package transport define el puerto de transporte entre dispositivos
// (ADR 0008). La implementación v1 usa el Tailscale del sistema; las
// pruebas usan transportfake. Ambas pasan la batería transporttest.
//
// El transporte solo mueve peticiones y garantiza la IDENTIDAD del
// remitente. La CONFIANZA (quién puede hablar con quién) la decide otro
// plugin (emparejamiento, ADR 0010).
package transport

import (
	"context"
	"errors"
	"regexp"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
)

// Peer es un dispositivo de la red.
type Peer struct {
	ID      string // id estable del nodo en la red
	Name    string // nombre corto ("pc", "alejandro-portatil")
	DNSName string // nombre completo en la red
	User    string // cuenta propietaria del dispositivo
	Addr    string // dirección en la red (IPv4)
	OS      string
	Online  bool
}

// Request es una petición entre dispositivos. Kind identifica el tipo con
// versión (por ejemplo "net.ping.v1"); Payload es JSON.
type Request struct {
	Kind    string
	Payload []byte
}

// Response es la respuesta a una petición.
type Response struct {
	Payload []byte
}

// Handler atiende una petición entrante. from es la identidad garantizada
// por la red. Un error con código del catálogo viaja hasta el remitente con
// ese mismo código.
type Handler func(ctx context.Context, from Peer, req Request) (Response, error)

// Transport es el contrato de transporte.
type Transport interface {
	// Self devuelve este dispositivo. transport.unavailable si la red no está activa.
	Self(ctx context.Context) (Peer, error)
	// Devices lista los demás dispositivos de la red (de confianza o no).
	Devices(ctx context.Context) ([]Peer, error)
	// Resolve encuentra un dispositivo por nombre corto, nombre completo o dirección.
	Resolve(ctx context.Context, name string) (Peer, error)
	// Serve atiende peticiones hasta que ctx termina.
	Serve(ctx context.Context, h Handler) error
	// Send envía una petición y espera la respuesta.
	Send(ctx context.Context, to Peer, req Request) (Response, error)
}

var kindPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*\.v[1-9][0-9]*$`)

// ValidKind comprueba el formato de un tipo de petición (dominio.accion.vN).
func ValidKind(kind string) error {
	if !kindPattern.MatchString(kind) {
		return errs.Newf(errs.Invalid, "tipo de petición %q: se espera dominio.accion.vN", kind)
	}
	return nil
}

// Match indica si name designa a p (nombre corto, nombre completo con o sin
// punto final, o dirección), sin distinguir mayúsculas.
func Match(p Peer, name string) bool {
	n := lower(name)
	return n != "" && (n == lower(p.Name) || n == lower(p.DNSName) || n+"." == lower(p.DNSName) || n == p.Addr || n == lower(p.ID))
}

// Suggest propone nombres de dispositivos parecidos a name: los que lo
// contienen o están contenidos en él, o están a pocas ediciones (2; 1 si
// alguno de los nombres tiene menos de 4 letras).
func Suggest(devs []Peer, name string) []string {
	n := lower(name)
	var out []string
	for _, d := range devs {
		c := lower(d.Name)
		if n == "" || c == "" || c == n {
			continue
		}
		maxEdits := 2
		if min(len(c), len(n)) < 4 {
			maxEdits = 1 // con nombres cortos, 2 ediciones lo hacen parecido todo
		}
		if contains(c, n) || contains(n, c) || editDistance(c, n) <= maxEdits {
			out = append(out, d.Name)
		}
	}
	return out
}

// NotFound construye el error de dispositivo no encontrado con sugerencias.
func NotFound(devs []Peer, name string) error {
	if s := Suggest(devs, name); len(s) > 0 {
		return errs.Newf(errs.TransportPeerNotFound, "%q no está en la red; ¿quisiste decir %s?", name, joinOr(s))
	}
	return errs.Newf(errs.TransportPeerNotFound, "%q no está en la red", name)
}

func joinOr(s []string) string {
	q := make([]string, len(s))
	for i, x := range s {
		q[i] = "«" + x + "»"
	}
	if len(q) == 1 {
		return q[0]
	}
	out := q[0]
	for _, x := range q[1 : len(q)-1] {
		out += ", " + x
	}
	return out + " o " + q[len(q)-1]
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// editDistance es la distancia de Levenshtein (sobre bytes).
func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// RemoteMessage devuelve el texto de un error para enviarlo a otro
// dispositivo SIN el código (el código viaja aparte), para que el receptor
// no lo muestre dos veces.
func RemoteMessage(err error) string {
	var e *errs.Error
	if errorsAs(err, &e) && e.Msg != "" {
		return e.Msg
	}
	return err.Error()
}

type readyKey struct{}

// OnReady devuelve un contexto que hace que Serve llame a f en cuanto esté
// escuchando de verdad (no antes: un segundo servicio que no consigue el
// puerto no debe anunciarse).
func OnReady(ctx context.Context, f func()) context.Context {
	return context.WithValue(ctx, readyKey{}, f)
}

// Ready lo llaman las implementaciones de Serve al empezar a escuchar.
func Ready(ctx context.Context) {
	if f, ok := ctx.Value(readyKey{}).(func()); ok && f != nil {
		f()
	}
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

var errorsAs = errors.As
