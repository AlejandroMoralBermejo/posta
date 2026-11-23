// Package handoff implementa las solicitudes de contexto entre dispositivos
// (ADR 0003, ADR 0009): «dame tu último contexto de este proyecto».
//
// La responde el servicio residente del otro dispositivo con lo que tiene
// guardado, SIN despertar a ningún agente. Solo comparte memoria propia
// (origen local): nunca reenvía lo que a él le llegó de terceros.
//
// Enviar un traspaso no está aquí: es una entrega al buzón de tipo
// «traspaso» (plugin inbox).
package handoff

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
)

// KindRequest es la solicitud de contexto.
const KindRequest = "handoff.request.v1"

// SchemaVersion es la versión del formato del paquete.
const SchemaVersion = 1

// Modos de solicitud.
const (
	ModeSummary  = "resumen"  // último resumen de sesión del proyecto
	ModeMemories = "memorias" // memorias propias que encajan con una búsqueda
)

// MaxMemories limita las memorias de una respuesta.
const MaxMemories = 20

// sessionSummaryType es el tipo de memoria de los resúmenes de sesión.
const sessionSummaryType = "session_summary"

// Request es lo que pide el solicitante.
type Request struct {
	Version int    `json:"v"`
	Project string `json:"project"`
	Mode    string `json:"mode,omitempty"`  // resumen (por defecto) | memorias
	Query   string `json:"query,omitempty"` // búsqueda (modo memorias)
	Limit   int    `json:"limit,omitempty"` // modo memorias, máximo MaxMemories
}

// Item es una memoria dentro de un paquete.
type Item struct {
	Title     string    `json:"title"`
	Type      string    `json:"type"`
	Content   string    `json:"content"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Packet es el contexto que devuelve el otro dispositivo.
type Packet struct {
	Version int    `json:"v"`
	Project string `json:"project"`
	Mode    string `json:"mode"`
	Items   []Item `json:"items"`
}

// Text convierte el paquete en el texto de un traspaso.
func (p Packet) Text() string {
	var b strings.Builder
	for i, it := range p.Items {
		if i > 0 {
			b.WriteString("\n\n---\n\n")
		}
		b.WriteString("## " + it.Title + " (" + it.Type + ", " + it.UpdatedAt.UTC().Format(time.RFC3339) + ")\n\n")
		b.WriteString(it.Content)
	}
	return b.String()
}

// Memory es lo que el respondedor usa de la memoria local.
type Memory interface {
	Search(ctx context.Context, q storage.Query) ([]storage.Observation, error)
}

func normalize(r Request) (Request, error) {
	r.Project = strings.TrimSpace(r.Project)
	if r.Mode == "" {
		r.Mode = ModeSummary
	}
	switch {
	case r.Version != SchemaVersion:
		return r, errs.Newf(errs.Invalid, "versión de paquete %d no soportada (se espera %d)", r.Version, SchemaVersion)
	case r.Project == "":
		return r, errs.New(errs.Invalid, "falta el proyecto")
	case r.Mode != ModeSummary && r.Mode != ModeMemories:
		return r, errs.Newf(errs.Invalid, "modo %q: se espera %q o %q", r.Mode, ModeSummary, ModeMemories)
	}
	if r.Limit <= 0 || r.Limit > MaxMemories {
		r.Limit = MaxMemories
	}
	return r, nil
}

// Build prepara el paquete a partir de la memoria local.
func Build(ctx context.Context, mem Memory, r Request) (Packet, error) {
	r, err := normalize(r)
	if err != nil {
		return Packet{}, err
	}
	q := storage.Query{Project: r.Project, Limit: storage.MaxLimit}
	if r.Mode == ModeSummary {
		q.Type = sessionSummaryType
	} else {
		q.Text = r.Query
	}
	found, err := mem.Search(ctx, q)
	if err != nil {
		return Packet{}, err
	}
	p := Packet{Version: SchemaVersion, Project: r.Project, Mode: r.Mode, Items: []Item{}}
	for _, o := range found {
		if o.Origin != storage.OriginLocal || o.Volatile {
			continue // solo memoria propia: no se reenvía lo recibido de otros
		}
		if r.Mode == ModeMemories && o.Type == sessionSummaryType {
			continue
		}
		p.Items = append(p.Items, Item{Title: o.Title, Type: o.Type, Content: o.Content, UpdatedAt: o.UpdatedAt})
		if (r.Mode == ModeSummary && len(p.Items) == 1) || len(p.Items) >= r.Limit {
			break
		}
	}
	if len(p.Items) == 0 {
		return Packet{}, errs.Newf(errs.StorageNotFound, "no hay %s del proyecto %q en este dispositivo", map[string]string{ModeSummary: "resumen de sesión", ModeMemories: "memorias"}[r.Mode], r.Project)
	}
	return p, nil
}

// Responder atiende handoff.request.v1 (detrás del filtro de confianza).
type Responder struct{ mem Memory }

// NewResponder crea el respondedor.
func NewResponder(mem Memory) *Responder { return &Responder{mem: mem} }

// Handle responde con el paquete; no lanza agentes ni escribe nada.
func (r *Responder) Handle(ctx context.Context, _ transport.Peer, req transport.Request) (transport.Response, error) {
	var q Request
	if err := json.Unmarshal(req.Payload, &q); err != nil {
		return transport.Response{}, errs.Wrap(errs.Invalid, err, "solicitud mal formada")
	}
	p, err := Build(ctx, r.mem, q)
	if err != nil {
		return transport.Response{}, err
	}
	b, _ := json.Marshal(p)
	return transport.Response{Payload: b}, nil
}

// Ask pide contexto a otro dispositivo.
func Ask(ctx context.Context, net transport.Transport, device string, r Request) (transport.Peer, Packet, error) {
	r.Version = SchemaVersion
	r, err := normalize(r)
	if err != nil {
		return transport.Peer{}, Packet{}, err
	}
	to, err := net.Resolve(ctx, device)
	if err != nil {
		return transport.Peer{}, Packet{}, err
	}
	b, _ := json.Marshal(r)
	resp, err := net.Send(ctx, to, transport.Request{Kind: KindRequest, Payload: b})
	if err != nil {
		return to, Packet{}, err
	}
	var p Packet
	if err := json.Unmarshal(resp.Payload, &p); err != nil || p.Version != SchemaVersion {
		return to, Packet{}, errs.Wrap(errs.TransportRemoteError, err, "paquete de contexto inválido")
	}
	return to, p, nil
}
