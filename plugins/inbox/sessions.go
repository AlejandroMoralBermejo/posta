package inbox

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
)

// Directorio de sesiones (issue #100): qué sesiones de agente hay en un
// dispositivo, para que un agente encuentre a quién escribir sin que el
// humano le pase ids, y para rechazar lo dirigido a sesiones que no existen.

// KindSessions pide el directorio de sesiones de un dispositivo.
const KindSessions = "sessions.list.v1"

// SessionInfo describe una sesión de agente de un dispositivo. Nunca lleva
// el contenido de la sesión.
type SessionInfo struct {
	ID       string    `json:"id"`
	Name     string    `json:"name,omitempty"`
	Agent    string    `json:"agent,omitempty"`
	Project  string    `json:"project,omitempty"`
	LastSeen time.Time `json:"last_seen"`
	Open     bool      `json:"open"`
}

// Short es el id abreviado (8 caracteres, como en git).
func (s SessionInfo) Short() string {
	if len(s.ID) > 8 {
		return s.ID[:8]
	}
	return s.ID
}

// Label describe la sesión en una línea.
func (s SessionInfo) Label() string {
	var b strings.Builder
	if s.Name != "" {
		fmt.Fprintf(&b, "«%s» ", s.Name)
	}
	b.WriteString(s.Short())
	var meta []string
	for _, m := range []string{s.Agent, s.Project} {
		if m != "" {
			meta = append(meta, m)
		}
	}
	if s.Open {
		meta = append(meta, "abierta")
	}
	if len(meta) > 0 {
		b.WriteString(" (" + strings.Join(meta, ", ") + ")")
	}
	return b.String()
}

// Sessions devuelve las sesiones recientes de ESTE dispositivo.
type Sessions func(ctx context.Context) []SessionInfo

// SetSessions configura el directorio de sesiones de este dispositivo. Con
// él, lo dirigido (to) a una sesión que no se puede resolver se rechaza.
func (s *Service) SetSessions(d Sessions) { s.sessions = d }

// LocalSessions devuelve las sesiones de este dispositivo.
func (s *Service) LocalSessions(ctx context.Context) []SessionInfo {
	if s.sessions == nil {
		return nil
	}
	return s.sessions(ctx)
}

// checkAddressee rechaza lo dirigido a una sesión que no existe aquí: si no,
// se guardaría en un buzón donde nadie lo va a leer.
func (s *Service) checkAddressee(ctx context.Context, to string) error {
	if to == "" || s.sessions == nil || s.resolver == nil || s.resolver(ctx, to) != "" {
		return nil
	}
	list := s.sessions(ctx)
	if len(list) == 0 {
		return errs.Newf(errs.SessionUnknown, "no hay ninguna sesión «%s» en este equipo (no tiene sesiones de agente recientes); envía sin to= para que lo lea cualquier sesión", to)
	}
	labels := make([]string, 0, len(list))
	for _, x := range list {
		labels = append(labels, x.Label())
	}
	return errs.Newf(errs.SessionUnknown, "no hay ninguna sesión «%s» en este equipo. Sesiones recientes: %s. Usa to= con su nombre o id, o envía sin to= para cualquier sesión",
		to, strings.Join(labels, "; "))
}

// HandleSessions atiende sessions.list.v1. Debe ir detrás del filtro de confianza.
func (s *Service) HandleSessions(ctx context.Context, _ transport.Peer, _ transport.Request) (transport.Response, error) {
	list := s.LocalSessions(ctx)
	if list == nil {
		list = []SessionInfo{}
	}
	b, err := json.Marshal(map[string]any{"sessions": list})
	if err != nil {
		return transport.Response{}, errs.Wrap(errs.Internal, err, "directorio de sesiones")
	}
	return transport.Response{Payload: b}, nil
}

// ListSessions pide el directorio de sesiones de un dispositivo.
func ListSessions(ctx context.Context, net transport.Transport, device string) (transport.Peer, []SessionInfo, error) {
	p, err := net.Resolve(ctx, device)
	if err != nil {
		return p, nil, err
	}
	resp, err := net.Send(ctx, p, transport.Request{Kind: KindSessions, Payload: []byte("{}")})
	if err != nil {
		return p, nil, err
	}
	var out struct {
		Sessions []SessionInfo `json:"sessions"`
	}
	if err := json.Unmarshal(resp.Payload, &out); err != nil {
		return p, nil, errs.Wrap(errs.TransportRemoteError, err, "directorio de sesiones mal formado")
	}
	return p, out.Sessions, nil
}
