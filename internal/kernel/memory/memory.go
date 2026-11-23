// Package memory contiene los casos de uso de memoria del núcleo: guardar,
// buscar, recuperar contexto y gestionar sesiones. La CLI y el servidor MCP
// usan estos mismos casos de uso; aquí se publican los eventos del núcleo.
package memory

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/events"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage"
)

// TypeSessionSummary es el tipo de las memorias que resumen una sesión.
const TypeSessionSummary = "session_summary"

// Service implementa los casos de uso.
type Service struct {
	store storage.Storage
	bus   *events.Bus
	now   func() time.Time
	newID func() string
}

// Option configura el servicio.
type Option func(*Service)

// WithClock sustituye el reloj de los eventos.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

// WithIDs sustituye el generador de ids de sesión.
func WithIDs(newID func() string) Option { return func(s *Service) { s.newID = newID } }

// New crea el servicio.
func New(store storage.Storage, bus *events.Bus, opts ...Option) *Service {
	s := &Service{store: store, bus: bus, now: time.Now, newID: randomID}
	for _, o := range opts {
		o(s)
	}
	return s
}

func randomID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Service) publish(ctx context.Context, name events.Name, payload any) {
	// Publish solo falla con un evento fuera del catálogo, imposible aquí.
	_ = s.bus.Publish(ctx, events.Event{Name: name, At: s.now().UTC(), Origin: storage.OriginLocal, Payload: payload})
}

// Save guarda (o actualiza por tema) una memoria y publica memoria.guardada.v1.
func (s *Service) Save(ctx context.Context, in storage.NewObservation) (storage.Observation, error) {
	o, err := s.store.Save(ctx, in)
	if err != nil {
		return storage.Observation{}, err
	}
	s.publish(ctx, events.MemoriaGuardadaV1, o)
	return o, nil
}

// Update cambia una memoria por id y publica memoria.guardada.v1.
func (s *Service) Update(ctx context.Context, id int64, p storage.Patch) (storage.Observation, error) {
	o, err := s.store.Update(ctx, id, p)
	if err != nil {
		return storage.Observation{}, err
	}
	s.publish(ctx, events.MemoriaGuardadaV1, o)
	return o, nil
}

// RenameProject reasigna (o fusiona) un proyecto.
func (s *Service) RenameProject(ctx context.Context, from, to string) (int, error) {
	return s.store.RenameProject(ctx, from, to)
}

// Get devuelve una memoria.
func (s *Service) Get(ctx context.Context, id int64) (storage.Observation, error) {
	return s.store.Get(ctx, id)
}

// Search busca memorias.
func (s *Service) Search(ctx context.Context, q storage.Query) ([]storage.Observation, error) {
	return s.store.Search(ctx, q)
}

// Delete borra una memoria y publica memoria.borrada.v1.
func (s *Service) Delete(ctx context.Context, id int64) error {
	if err := s.store.Delete(ctx, id); err != nil {
		return err
	}
	s.publish(ctx, events.MemoriaBorradaV1, id)
	return nil
}

// Context es lo que un agente necesita al empezar a trabajar en un proyecto.
type Context struct {
	Summaries []storage.Observation // últimos resúmenes de sesión
	Recent    []storage.Observation // memorias recientes (sin los resúmenes)
}

// RecentContext devuelve los últimos resúmenes de sesión y las memorias más
// recientes de un proyecto.
func (s *Service) RecentContext(ctx context.Context, project string, limit int) (Context, error) {
	if project == "" {
		return Context{}, errs.New(errs.Invalid, "falta el proyecto")
	}
	if limit <= 0 {
		limit = 10
	}
	summaries, err := s.store.Search(ctx, storage.Query{Project: project, Type: TypeSessionSummary, Limit: 3})
	if err != nil {
		return Context{}, err
	}
	all, err := s.store.Search(ctx, storage.Query{Project: project, Limit: limit + len(summaries)})
	if err != nil {
		return Context{}, err
	}
	out := Context{Summaries: summaries}
	for _, o := range all {
		if o.Type != TypeSessionSummary && len(out.Recent) < limit {
			out.Recent = append(out.Recent, o)
		}
	}
	return out, nil
}

// StartSession abre una sesión (genera el id si falta) y publica sesion.iniciada.v1.
func (s *Service) StartSession(ctx context.Context, in storage.Session) (storage.Session, error) {
	if in.ID == "" {
		in.ID = s.newID()
	}
	if in.Project == "" {
		return storage.Session{}, errs.New(errs.StorageInvalid, "falta el proyecto de la sesión")
	}
	if err := s.store.StartSession(ctx, in); err != nil {
		return storage.Session{}, err
	}
	sess, err := s.store.Session(ctx, in.ID)
	if err != nil {
		return storage.Session{}, err
	}
	s.publish(ctx, events.SesionIniciadaV1, sess)
	return sess, nil
}

// EndSession cierra una sesión y publica sesion.cerrada.v1.
func (s *Service) EndSession(ctx context.Context, id, summary string) (storage.Session, error) {
	if err := s.store.EndSession(ctx, id, summary); err != nil {
		return storage.Session{}, err
	}
	sess, err := s.store.Session(ctx, id)
	if err != nil {
		return storage.Session{}, err
	}
	s.publish(ctx, events.SesionCerradaV1, sess)
	return sess, nil
}

// SessionSummary guarda el resumen de una sesión como memoria y, si la
// sesión está abierta, la cierra. Sin sesión, basta el proyecto.
func (s *Service) SessionSummary(ctx context.Context, sessionID, project, content string) (storage.Observation, error) {
	var sess storage.Session
	if sessionID != "" {
		var err error
		if sess, err = s.store.Session(ctx, sessionID); err != nil {
			return storage.Observation{}, err
		}
		project = sess.Project
	}
	o, err := s.Save(ctx, storage.NewObservation{
		SessionID: sessionID,
		Type:      TypeSessionSummary,
		Title:     "Resumen de sesión",
		Content:   content,
		Project:   project,
	})
	if err != nil {
		return storage.Observation{}, err
	}
	if sessionID != "" && sess.EndedAt.IsZero() {
		if _, err := s.EndSession(ctx, sessionID, content); err != nil {
			return o, err
		}
	}
	return o, nil
}
