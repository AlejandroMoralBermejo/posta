// Package storagefake es una implementación en memoria del puerto de
// almacenamiento, para tests. Pasa la misma batería de conformidad que el
// adaptador SQLite.
package storagefake

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage"
)

type record struct {
	obs       storage.Observation
	revisions []storage.Revision
	deleted   bool
}

// Store es el almacenamiento en memoria.
type Store struct {
	mu       sync.Mutex
	now      func() time.Time
	nextID   int64
	records  map[int64]*record
	sessions map[string]storage.Session
}

// New crea un almacenamiento vacío. now puede ser nil (usa time.Now).
func New(now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	return &Store{now: func() time.Time { return now().UTC() }, records: map[int64]*record{}, sessions: map[string]storage.Session{}}
}

var _ storage.Storage = (*Store)(nil)

func (s *Store) StartSession(_ context.Context, in storage.Session) error {
	if in.ID == "" {
		return errs.New(errs.StorageInvalid, "falta el id de sesión")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.sessions[in.ID]; ok {
		return errs.Newf(errs.StorageConflict, "la sesión %q ya existe", in.ID)
	}
	in.StartedAt, in.EndedAt, in.Summary = s.now(), time.Time{}, ""
	s.sessions[in.ID] = in
	return nil
}

func (s *Store) EndSession(_ context.Context, id, summary string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return errs.Newf(errs.StorageNotFound, "sesión %q", id)
	}
	if !sess.EndedAt.IsZero() {
		return errs.Newf(errs.StorageConflict, "la sesión %q ya está cerrada", id)
	}
	sess.EndedAt, sess.Summary = s.now(), summary
	s.sessions[id] = sess
	return nil
}

func (s *Store) Session(_ context.Context, id string) (storage.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return storage.Session{}, errs.Newf(errs.StorageNotFound, "sesión %q", id)
	}
	return sess, nil
}

func (s *Store) Save(_ context.Context, in storage.NewObservation) (storage.Observation, error) {
	in, err := storage.Normalize(in)
	if err != nil {
		return storage.Observation{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if in.SessionID != "" {
		if _, ok := s.sessions[in.SessionID]; !ok {
			return storage.Observation{}, errs.Newf(errs.StorageNotFound, "sesión %q", in.SessionID)
		}
	}
	now := s.now()
	if in.TopicKey != "" {
		for _, r := range s.records {
			o := r.obs
			if !r.deleted && o.TopicKey == in.TopicKey && o.Project == in.Project && o.Scope == in.Scope && o.Origin == in.Origin {
				r.revisions = append(r.revisions, storage.Revision{Revision: o.Revision, Title: o.Title, Content: o.Content, At: o.UpdatedAt})
				o.SessionID, o.Type, o.Title, o.Content = in.SessionID, in.Type, in.Title, in.Content
				o.Person, o.BootID, o.Volatile = in.Person, in.BootID, in.Volatile
				o.Revision++
				o.UpdatedAt = now
				r.obs = o
				return o, nil
			}
		}
	}
	s.nextID++
	o := storage.Observation{
		ID: s.nextID, SessionID: in.SessionID, Type: in.Type, Title: in.Title, Content: in.Content,
		Project: in.Project, Scope: in.Scope, TopicKey: in.TopicKey, Origin: in.Origin, Person: in.Person,
		BootID: in.BootID, Volatile: in.Volatile, Revision: 1, CreatedAt: now, UpdatedAt: now,
	}
	s.records[o.ID] = &record{obs: o}
	return o, nil
}

func (s *Store) live(id int64) (*record, error) {
	r, ok := s.records[id]
	if !ok || r.deleted {
		return nil, errs.Newf(errs.StorageNotFound, "memoria %d", id)
	}
	return r, nil
}

func (s *Store) Get(_ context.Context, id int64) (storage.Observation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.live(id)
	if err != nil {
		return storage.Observation{}, err
	}
	return r.obs, nil
}

func (s *Store) Update(_ context.Context, id int64, p storage.Patch) (storage.Observation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.live(id)
	if err != nil {
		return storage.Observation{}, err
	}
	next, textChanged, err := storage.ApplyPatch(r.obs, p)
	if err != nil {
		return storage.Observation{}, err
	}
	if textChanged {
		r.revisions = append(r.revisions, storage.Revision{Revision: r.obs.Revision, Title: r.obs.Title, Content: r.obs.Content, At: r.obs.UpdatedAt})
		next.Revision++
	}
	next.UpdatedAt = s.now()
	r.obs = next
	return next, nil
}

func (s *Store) Revisions(_ context.Context, id int64) ([]storage.Revision, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.live(id)
	if err != nil {
		return nil, err
	}
	return append([]storage.Revision(nil), r.revisions...), nil
}

func (s *Store) Delete(_ context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.live(id)
	if err != nil {
		return err
	}
	r.deleted = true
	return nil
}

func (s *Store) Search(_ context.Context, q storage.Query) ([]storage.Observation, error) {
	q = storage.NormalizeQuery(q)
	words := storage.Words(Fold(q.Text))
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []storage.Observation
	for _, r := range s.records {
		o := r.obs
		if r.deleted || (q.Project != "" && o.Project != q.Project) || (q.Type != "" && o.Type != q.Type) {
			continue
		}
		hay := Fold(o.Title + " " + o.Content)
		match := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				match = false
				break
			}
		}
		if match {
			out = append(out, o)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		}
		return out[i].ID > out[j].ID
	})
	if len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

func (s *Store) RenameProject(_ context.Context, from, to string) (int, error) {
	if err := storage.ValidateRename(from, to); err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, r := range s.records {
		if r.obs.Project == from {
			r.obs.Project = to
			n++
		}
	}
	for id, sess := range s.sessions {
		if sess.Project == from {
			sess.Project = to
			s.sessions[id] = sess
		}
	}
	return n, nil
}

func (s *Store) Pin(_ context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.live(id)
	if err != nil {
		return err
	}
	r.obs.Pinned, r.obs.Volatile = true, false
	return nil
}

func (s *Store) PurgeVolatile(_ context.Context, currentBoot string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for id, r := range s.records {
		if r.obs.Volatile && !r.obs.Pinned && r.obs.BootID != currentBoot {
			delete(s.records, id)
			if !r.deleted {
				n++
			}
		}
	}
	return n, nil
}

func (s *Store) Close() error { return nil }

var folder = strings.NewReplacer(
	"á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n",
	"à", "a", "è", "e", "ì", "i", "ò", "o", "ù", "u", "ç", "c",
)

// Fold pasa a minúsculas y quita las tildes más comunes, como hace la
// búsqueda de SQLite (FTS5 trigram con remove_diacritics).
func Fold(s string) string { return folder.Replace(strings.ToLower(s)) }
