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

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}
