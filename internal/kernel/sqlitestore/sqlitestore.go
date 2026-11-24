// Package sqlitestore implementa el puerto de almacenamiento sobre SQLite
// con búsqueda FTS5 (ADR 0007). Usa modernc.org/sqlite, sin CGO, así que
// compila igual en Linux, Windows y macOS.
//
// Esquema y migraciones: ver migrations. La versión se guarda en
// PRAGMA user_version.
package sqlitestore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite" // driver "sqlite"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage"
)

// migrations[i] lleva el esquema de la versión i a la i+1. Nunca se edita
// una migración publicada: se añade otra.
var migrations = []string{
	`
CREATE TABLE sessions (
  id         TEXT PRIMARY KEY,
  project    TEXT NOT NULL,
  agent      TEXT NOT NULL DEFAULT '',
  started_at INTEGER NOT NULL,
  ended_at   INTEGER,
  summary    TEXT NOT NULL DEFAULT ''
);

CREATE TABLE observations (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id TEXT REFERENCES sessions(id),
  type       TEXT NOT NULL,
  title      TEXT NOT NULL,
  content    TEXT NOT NULL,
  project    TEXT NOT NULL,
  scope      TEXT NOT NULL,
  topic_key  TEXT NOT NULL DEFAULT '',
  origin     TEXT NOT NULL,
  person     TEXT NOT NULL DEFAULT '',
  boot_id    TEXT NOT NULL DEFAULT '',
  volatile   INTEGER NOT NULL DEFAULT 0,
  pinned     INTEGER NOT NULL DEFAULT 0,
  revision   INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  deleted_at INTEGER
);
CREATE INDEX idx_observations_topic   ON observations(project, scope, origin, topic_key) WHERE deleted_at IS NULL AND topic_key <> '';
CREATE INDEX idx_observations_recent  ON observations(updated_at DESC, id DESC);
CREATE INDEX idx_observations_volatile ON observations(boot_id) WHERE volatile = 1;

CREATE TABLE observation_revisions (
  observation_id INTEGER NOT NULL REFERENCES observations(id) ON DELETE CASCADE,
  revision       INTEGER NOT NULL,
  title          TEXT NOT NULL,
  content        TEXT NOT NULL,
  at             INTEGER NOT NULL,
  PRIMARY KEY (observation_id, revision)
);

CREATE VIRTUAL TABLE observations_fts USING fts5(
  title, content,
  content = 'observations', content_rowid = 'id',
  tokenize = 'trigram remove_diacritics 1'
);
CREATE TRIGGER observations_ai AFTER INSERT ON observations BEGIN
  INSERT INTO observations_fts(rowid, title, content) VALUES (new.id, new.title, new.content);
END;
CREATE TRIGGER observations_ad AFTER DELETE ON observations BEGIN
  INSERT INTO observations_fts(observations_fts, rowid, title, content) VALUES ('delete', old.id, old.title, old.content);
END;
CREATE TRIGGER observations_au AFTER UPDATE OF title, content ON observations BEGIN
  INSERT INTO observations_fts(observations_fts, rowid, title, content) VALUES ('delete', old.id, old.title, old.content);
  INSERT INTO observations_fts(rowid, title, content) VALUES (new.id, new.title, new.content);
END;
`,
	// v2: clave de importación (idempotencia al migrar desde otros sistemas).
	`
ALTER TABLE observations ADD COLUMN import_key TEXT;
CREATE UNIQUE INDEX idx_observations_import_key ON observations(import_key) WHERE import_key IS NOT NULL;
`,
}

// SchemaVersion es la versión de esquema que deja Open.
var SchemaVersion = len(migrations)

// Option configura el almacenamiento.
type Option func(*Store)

// WithClock sustituye el reloj (para tests deterministas).
func WithClock(now func() time.Time) Option { return func(s *Store) { s.now = now } }

// Store es el almacenamiento SQLite.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

var (
	_ storage.Storage  = (*Store)(nil)
	_ storage.Importer = (*Store)(nil)
)

// Open abre (o crea) la base de datos en path y aplica las migraciones pendientes.
func Open(path string, opts ...Option) (*Store, error) {
	dsn := path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, errs.Wrap(errs.StorageFailure, err, "abrir "+path)
	}
	// SQLite admite un único escritor; una conexión evita SQLITE_BUSY dentro del proceso.
	db.SetMaxOpenConns(1)
	s := &Store{db: db, now: time.Now}
	for _, o := range opts {
		o(s)
	}
	if err := s.migrate(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) migrate(ctx context.Context) error {
	var version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return errs.Wrap(errs.StorageFailure, err, "leer user_version")
	}
	if version > len(migrations) {
		return errs.Newf(errs.StorageConflict, "la base de datos tiene el esquema v%d, más nuevo que este programa (v%d)", version, len(migrations))
	}
	for v := version; v < len(migrations); v++ {
		err := s.tx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, migrations[v]); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", v+1))
			return err
		})
		if err != nil {
			return errs.Wrap(errs.StorageFailure, err, fmt.Sprintf("migración v%d", v+1))
		}
	}
	return nil
}

func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (s *Store) nowNanos() int64 { return s.now().UTC().UnixNano() }

func fromNanos(n int64) time.Time { return time.Unix(0, n).UTC() }

// failure envuelve errores de SQLite que no llevan ya un código.
func failure(err error, what string) error {
	if err == nil {
		return nil
	}
	var e *errs.Error
	if errors.As(err, &e) {
		return err
	}
	return errs.Wrap(errs.StorageFailure, err, what)
}

// ---- Sesiones -------------------------------------------------------------

func (s *Store) StartSession(ctx context.Context, in storage.Session) error {
	if in.ID == "" {
		return errs.New(errs.StorageInvalid, "falta el id de sesión")
	}
	return failure(s.tx(ctx, func(tx *sql.Tx) error {
		var exists int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM sessions WHERE id = ?", in.ID).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			return errs.Newf(errs.StorageConflict, "la sesión %q ya existe", in.ID)
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO sessions (id, project, agent, started_at) VALUES (?, ?, ?, ?)",
			in.ID, in.Project, in.Agent, s.nowNanos())
		return err
	}), "iniciar sesión")
}

func (s *Store) EndSession(ctx context.Context, id, summary string) error {
	return failure(s.tx(ctx, func(tx *sql.Tx) error {
		var ended sql.NullInt64
		err := tx.QueryRowContext(ctx, "SELECT ended_at FROM sessions WHERE id = ?", id).Scan(&ended)
		if errors.Is(err, sql.ErrNoRows) {
			return errs.Newf(errs.StorageNotFound, "sesión %q", id)
		}
		if err != nil {
			return err
		}
		if ended.Valid {
			return errs.Newf(errs.StorageConflict, "la sesión %q ya está cerrada", id)
		}
		_, err = tx.ExecContext(ctx, "UPDATE sessions SET ended_at = ?, summary = ? WHERE id = ?", s.nowNanos(), summary, id)
		return err
	}), "cerrar sesión")
}

func (s *Store) Session(ctx context.Context, id string) (storage.Session, error) {
	var out storage.Session
	var started int64
	var ended sql.NullInt64
	err := s.db.QueryRowContext(ctx, "SELECT id, project, agent, started_at, ended_at, summary FROM sessions WHERE id = ?", id).
		Scan(&out.ID, &out.Project, &out.Agent, &started, &ended, &out.Summary)
	if errors.Is(err, sql.ErrNoRows) {
		return storage.Session{}, errs.Newf(errs.StorageNotFound, "sesión %q", id)
	}
	if err != nil {
		return storage.Session{}, failure(err, "leer sesión")
	}
	out.StartedAt = fromNanos(started)
	if ended.Valid {
		out.EndedAt = fromNanos(ended.Int64)
	}
	return out, nil
}

// RecentSessions devuelve las sesiones empezadas desde since, las más
// recientes primero (como mucho limit). Las importadas (Engram) son antiguas
// y quedan fuera de la ventana.
func (s *Store) RecentSessions(ctx context.Context, since time.Time, limit int) ([]storage.Session, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, project, agent, started_at, ended_at, summary FROM sessions
		WHERE started_at >= ? ORDER BY started_at DESC LIMIT ?`, since.UnixNano(), limit)
	if err != nil {
		return nil, failure(err, "listar sesiones")
	}
	defer func() { _ = rows.Close() }()
	var out []storage.Session
	for rows.Next() {
		var x storage.Session
		var started int64
		var ended sql.NullInt64
		if err := rows.Scan(&x.ID, &x.Project, &x.Agent, &started, &ended, &x.Summary); err != nil {
			return nil, failure(err, "leer sesión")
		}
		x.StartedAt = fromNanos(started)
		if ended.Valid {
			x.EndedAt = fromNanos(ended.Int64)
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// ---- Memorias -------------------------------------------------------------

const obsColumns = `id, COALESCE(session_id, ''), type, title, content, project, scope, topic_key,
  origin, person, boot_id, volatile, pinned, revision, created_at, updated_at`

type scanner interface{ Scan(dest ...any) error }

func scanObs(row scanner) (storage.Observation, error) {
	var o storage.Observation
	var created, updated int64
	err := row.Scan(&o.ID, &o.SessionID, &o.Type, &o.Title, &o.Content, &o.Project, &o.Scope, &o.TopicKey,
		&o.Origin, &o.Person, &o.BootID, &o.Volatile, &o.Pinned, &o.Revision, &created, &updated)
	o.CreatedAt, o.UpdatedAt = fromNanos(created), fromNanos(updated)
	return o, err
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (s *Store) Save(ctx context.Context, in storage.NewObservation) (storage.Observation, error) {
	in, err := storage.Normalize(in)
	if err != nil {
		return storage.Observation{}, err
	}
	var id int64
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if in.SessionID != "" {
			var n int
			if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM sessions WHERE id = ?", in.SessionID).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				return errs.Newf(errs.StorageNotFound, "sesión %q", in.SessionID)
			}
		}
		now := s.nowNanos()
		if in.TopicKey != "" {
			cur, err := scanObs(tx.QueryRowContext(ctx, "SELECT "+obsColumns+` FROM observations
				WHERE deleted_at IS NULL AND project = ? AND scope = ? AND origin = ? AND topic_key = ?`,
				in.Project, in.Scope, in.Origin, in.TopicKey))
			if err == nil {
				id = cur.ID
				if _, err := tx.ExecContext(ctx, "INSERT INTO observation_revisions (observation_id, revision, title, content, at) VALUES (?, ?, ?, ?, ?)",
					cur.ID, cur.Revision, cur.Title, cur.Content, cur.UpdatedAt.UnixNano()); err != nil {
					return err
				}
				_, err = tx.ExecContext(ctx, `UPDATE observations SET session_id = ?, type = ?, title = ?, content = ?,
					person = ?, boot_id = ?, volatile = ?, revision = revision + 1, updated_at = ? WHERE id = ?`,
					nullable(in.SessionID), in.Type, in.Title, in.Content, in.Person, in.BootID, in.Volatile, now, cur.ID)
				return err
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO observations
			(session_id, type, title, content, project, scope, topic_key, origin, person, boot_id, volatile, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			nullable(in.SessionID), in.Type, in.Title, in.Content, in.Project, in.Scope, in.TopicKey,
			in.Origin, in.Person, in.BootID, in.Volatile, now, now)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return storage.Observation{}, failure(err, "guardar memoria")
	}
	return s.Get(ctx, id)
}

func (s *Store) Get(ctx context.Context, id int64) (storage.Observation, error) {
	o, err := scanObs(s.db.QueryRowContext(ctx, "SELECT "+obsColumns+" FROM observations WHERE id = ? AND deleted_at IS NULL", id))
	if errors.Is(err, sql.ErrNoRows) {
		return storage.Observation{}, errs.Newf(errs.StorageNotFound, "memoria %d", id)
	}
	return o, failure(err, "leer memoria")
}

func (s *Store) Update(ctx context.Context, id int64, p storage.Patch) (storage.Observation, error) {
	err := s.tx(ctx, func(tx *sql.Tx) error {
		cur, err := scanObs(tx.QueryRowContext(ctx, "SELECT "+obsColumns+" FROM observations WHERE id = ? AND deleted_at IS NULL", id))
		if errors.Is(err, sql.ErrNoRows) {
			return errs.Newf(errs.StorageNotFound, "memoria %d", id)
		}
		if err != nil {
			return err
		}
		next, textChanged, err := storage.ApplyPatch(cur, p)
		if err != nil {
			return err
		}
		if textChanged {
			if _, err := tx.ExecContext(ctx, "INSERT INTO observation_revisions (observation_id, revision, title, content, at) VALUES (?, ?, ?, ?, ?)",
				cur.ID, cur.Revision, cur.Title, cur.Content, cur.UpdatedAt.UnixNano()); err != nil {
				return err
			}
			next.Revision++
		}
		_, err = tx.ExecContext(ctx, "UPDATE observations SET title = ?, content = ?, type = ?, revision = ?, updated_at = ? WHERE id = ?",
			next.Title, next.Content, next.Type, next.Revision, s.nowNanos(), id)
		return err
	})
	if err != nil {
		return storage.Observation{}, failure(err, "actualizar memoria")
	}
	return s.Get(ctx, id)
}

func (s *Store) Revisions(ctx context.Context, id int64) ([]storage.Revision, error) {
	if _, err := s.Get(ctx, id); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT revision, title, content, at FROM observation_revisions WHERE observation_id = ? ORDER BY revision", id)
	if err != nil {
		return nil, failure(err, "leer revisiones")
	}
	defer func() { _ = rows.Close() }()
	var out []storage.Revision
	for rows.Next() {
		var r storage.Revision
		var at int64
		if err := rows.Scan(&r.Revision, &r.Title, &r.Content, &at); err != nil {
			return nil, failure(err, "leer revisiones")
		}
		r.At = fromNanos(at)
		out = append(out, r)
	}
	return out, failure(rows.Err(), "leer revisiones")
}

func (s *Store) Delete(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, "UPDATE observations SET deleted_at = ? WHERE id = ? AND deleted_at IS NULL", s.nowNanos(), id)
	if err != nil {
		return failure(err, "borrar memoria")
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errs.Newf(errs.StorageNotFound, "memoria %d", id)
	}
	return nil
}

// ftsPhrase cita una palabra para la sintaxis de consulta de FTS5.
func ftsPhrase(w string) string { return `"` + strings.ReplaceAll(w, `"`, `""`) + `"` }

func (s *Store) Search(ctx context.Context, q storage.Query) ([]storage.Observation, error) {
	q = storage.NormalizeQuery(q)
	where := []string{"deleted_at IS NULL"}
	var args []any
	var fts []string
	for _, w := range storage.Words(q.Text) {
		if len([]rune(w)) >= 3 {
			fts = append(fts, ftsPhrase(w))
		} else {
			// El tokenizador trigram no indexa palabras de menos de 3 letras.
			where = append(where, "instr(lower(title || ' ' || content), lower(?)) > 0")
			args = append(args, w)
		}
	}
	if len(fts) > 0 {
		where = append(where, "id IN (SELECT rowid FROM observations_fts WHERE observations_fts MATCH ?)")
		args = append(args, strings.Join(fts, " AND "))
	}
	if q.Project != "" {
		where = append(where, "project = ?")
		args = append(args, q.Project)
	}
	if q.Type != "" {
		where = append(where, "type = ?")
		args = append(args, q.Type)
	}
	args = append(args, q.Limit)
	rows, err := s.db.QueryContext(ctx, "SELECT "+obsColumns+" FROM observations WHERE "+strings.Join(where, " AND ")+
		" ORDER BY updated_at DESC, id DESC LIMIT ?", args...)
	if err != nil {
		return nil, failure(err, "buscar")
	}
	defer func() { _ = rows.Close() }()
	var out []storage.Observation
	for rows.Next() {
		o, err := scanObs(rows)
		if err != nil {
			return nil, failure(err, "buscar")
		}
		out = append(out, o)
	}
	return out, failure(rows.Err(), "buscar")
}

func (s *Store) RenameProject(ctx context.Context, from, to string) (int, error) {
	if err := storage.ValidateRename(from, to); err != nil {
		return 0, err
	}
	var moved int64
	err := s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE observations SET project = ? WHERE project = ?", to, from)
		if err != nil {
			return err
		}
		moved, _ = res.RowsAffected()
		_, err = tx.ExecContext(ctx, "UPDATE sessions SET project = ? WHERE project = ?", to, from)
		return err
	})
	return int(moved), failure(err, "renombrar proyecto")
}

func (s *Store) Pin(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, "UPDATE observations SET pinned = 1, volatile = 0 WHERE id = ? AND deleted_at IS NULL", id)
	if err != nil {
		return failure(err, "fijar memoria")
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errs.Newf(errs.StorageNotFound, "memoria %d", id)
	}
	return nil
}

func (s *Store) PurgeVolatile(ctx context.Context, currentBoot string) (int, error) {
	var purged int64
	err := s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM observations WHERE volatile = 1 AND pinned = 0 AND boot_id <> ? AND deleted_at IS NULL", currentBoot)
		if err != nil {
			return err
		}
		purged, _ = res.RowsAffected()
		// Las ya borradas (soft) también se eliminan, sin contarlas.
		_, err = tx.ExecContext(ctx, "DELETE FROM observations WHERE volatile = 1 AND pinned = 0 AND boot_id <> ? AND deleted_at IS NOT NULL", currentBoot)
		return err
	})
	return int(purged), failure(err, "purgar volátiles")
}

// ---- Importación ----------------------------------------------------------

func nanosOrNull(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC().UnixNano()
}

// ImportSession inserta una sesión con sus fechas originales si no existe.
func (s *Store) ImportSession(ctx context.Context, in storage.Session) (bool, error) {
	if in.ID == "" || in.StartedAt.IsZero() {
		return false, errs.New(errs.StorageInvalid, "sesión importada sin id o sin fecha de inicio")
	}
	res, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO sessions (id, project, agent, started_at, ended_at, summary)
		VALUES (?, ?, ?, ?, ?, ?)`, in.ID, in.Project, in.Agent, in.StartedAt.UTC().UnixNano(), nanosOrNull(in.EndedAt), in.Summary)
	if err != nil {
		return false, failure(err, "importar sesión")
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ImportObservation inserta una memoria con su historia si su clave no existe.
func (s *Store) ImportObservation(ctx context.Context, in storage.ImportedObservation) (bool, error) {
	o := in.Observation
	if in.Key == "" || o.Title == "" || o.Content == "" || o.Project == "" || o.CreatedAt.IsZero() || o.UpdatedAt.IsZero() {
		return false, errs.Newf(errs.StorageInvalid, "memoria importada incompleta (clave %q)", in.Key)
	}
	if o.Scope != storage.ScopeProject && o.Scope != storage.ScopePersonal {
		return false, errs.Newf(errs.StorageInvalid, "ámbito %q no válido", o.Scope)
	}
	if o.Origin == "" {
		o.Origin = storage.OriginLocal
	}
	if o.Revision < 1 {
		o.Revision = 1
	}
	inserted := false
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM observations WHERE import_key = ?", in.Key).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return nil
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO observations
			(session_id, type, title, content, project, scope, topic_key, origin, person, boot_id, volatile, pinned,
			 revision, created_at, updated_at, deleted_at, import_key)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			nullable(o.SessionID), o.Type, o.Title, o.Content, o.Project, o.Scope, o.TopicKey, o.Origin, o.Person,
			o.BootID, o.Volatile, o.Pinned, o.Revision, o.CreatedAt.UTC().UnixNano(), o.UpdatedAt.UTC().UnixNano(),
			nanosOrNull(in.DeletedAt), in.Key)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		for _, r := range in.Revisions {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO observation_revisions (observation_id, revision, title, content, at)
				VALUES (?, ?, ?, ?, ?)`, id, r.Revision, r.Title, r.Content, r.At.UTC().UnixNano()); err != nil {
				return err
			}
		}
		inserted = true
		return nil
	})
	return inserted, failure(err, "importar memoria")
}

// Close cierra la base de datos.
func (s *Store) Close() error { return failure(s.db.Close(), "cerrar") }
