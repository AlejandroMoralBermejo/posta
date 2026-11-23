package peers

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"sync"
	"time"

	_ "modernc.org/sqlite" // driver "sqlite"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
)

// Estados de un par.
const (
	StateTrusted = "trusted" // de confianza
	StatePending = "pending" // pidió emparejarse; falta aceptarlo aquí
	StateRevoked = "revoked" // se le retiró la confianza
	StateBlocked = "blocked" // lista negra: se rechaza todo lo suyo, también pedir emparejamiento
)

// Record es un dispositivo conocido por el emparejamiento.
type Record struct {
	ID             string // id estable del nodo en la red (clave)
	Name           string
	DNSName        string
	User           string
	Addr           string
	State          string
	RemoteAccepted bool   // el otro dispositivo confirmó que también confía en este
	Alias          string // nombre corto que el otro eligió (issue #76); nunca sustituye a Name
	Gold           bool   // en la lista dorada del usuario: confianza plena (issue #83)
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Store guarda los pares. SQLiteStore es la implementación real; MemoryStore,
// la de los tests.
type Store interface {
	Get(ctx context.Context, id string) (Record, bool, error)
	Put(ctx context.Context, r Record) error
	List(ctx context.Context) ([]Record, error)
	Close() error
}

// ---- SQLite -------------------------------------------------------------------

// SQLiteStore guarda los pares en su propia base (peers.db), independiente
// de la memoria del núcleo. SQLite resuelve la concurrencia entre el
// servicio y la CLI.
type SQLiteStore struct{ db *sql.DB }

// OpenSQLite abre (o crea) la base de pares.
func OpenSQLite(path string) (*SQLiteStore, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, errs.Wrap(errs.StorageFailure, err, "abrir "+path)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS peers (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, dns_name TEXT NOT NULL, user TEXT NOT NULL, addr TEXT NOT NULL,
		state TEXT NOT NULL, remote_accepted INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL)`); err != nil {
		_ = db.Close()
		return nil, errs.Wrap(errs.StorageFailure, err, "esquema de pares")
	}
	var hasGold int
	if err := db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('peers') WHERE name = 'gold'").Scan(&hasGold); err == nil && hasGold == 0 {
		if _, err := db.Exec("ALTER TABLE peers ADD COLUMN gold INTEGER NOT NULL DEFAULT 0"); err != nil {
			_ = db.Close()
			return nil, errs.Wrap(errs.StorageFailure, err, "migrar pares (lista dorada)")
		}
	}
	var hasAlias int
	if err := db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('peers') WHERE name = 'alias'").Scan(&hasAlias); err == nil && hasAlias == 0 {
		if _, err := db.Exec("ALTER TABLE peers ADD COLUMN alias TEXT NOT NULL DEFAULT ''"); err != nil {
			_ = db.Close()
			return nil, errs.Wrap(errs.StorageFailure, err, "migrar pares (alias)")
		}
	}
	return &SQLiteStore{db: db}, nil
}

const cols = "id, name, dns_name, user, addr, state, remote_accepted, created_at, updated_at, alias, gold"

func scan(row interface{ Scan(...any) error }) (Record, error) {
	var r Record
	var created, updated int64
	err := row.Scan(&r.ID, &r.Name, &r.DNSName, &r.User, &r.Addr, &r.State, &r.RemoteAccepted, &created, &updated, &r.Alias, &r.Gold)
	r.CreatedAt, r.UpdatedAt = time.Unix(0, created).UTC(), time.Unix(0, updated).UTC()
	return r, err
}

func (s *SQLiteStore) Get(ctx context.Context, id string) (Record, bool, error) {
	r, err := scan(s.db.QueryRowContext(ctx, "SELECT "+cols+" FROM peers WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, false, nil
	}
	if err != nil {
		return Record{}, false, errs.Wrap(errs.StorageFailure, err, "leer par")
	}
	return r, true, nil
}

func (s *SQLiteStore) Put(ctx context.Context, r Record) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO peers (`+cols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, dns_name=excluded.dns_name, user=excluded.user, addr=excluded.addr,
		state=excluded.state, remote_accepted=excluded.remote_accepted, updated_at=excluded.updated_at, alias=excluded.alias, gold=excluded.gold`,
		r.ID, r.Name, r.DNSName, r.User, r.Addr, r.State, r.RemoteAccepted, r.CreatedAt.UnixNano(), r.UpdatedAt.UnixNano(), r.Alias, r.Gold)
	if err != nil {
		return errs.Wrap(errs.StorageFailure, err, "guardar par")
	}
	return nil
}

func (s *SQLiteStore) List(ctx context.Context) ([]Record, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+cols+" FROM peers ORDER BY name")
	if err != nil {
		return nil, errs.Wrap(errs.StorageFailure, err, "listar pares")
	}
	defer func() { _ = rows.Close() }()
	var out []Record
	for rows.Next() {
		r, err := scan(rows)
		if err != nil {
			return nil, errs.Wrap(errs.StorageFailure, err, "listar pares")
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) Close() error { return s.db.Close() }

// ---- memoria (tests) -------------------------------------------------------------

// MemoryStore guarda los pares en memoria.
type MemoryStore struct {
	mu sync.Mutex
	m  map[string]Record
}

// NewMemoryStore crea un almacén vacío.
func NewMemoryStore() *MemoryStore { return &MemoryStore{m: map[string]Record{}} }

func (s *MemoryStore) Get(_ context.Context, id string) (Record, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.m[id]
	return r, ok, nil
}

func (s *MemoryStore) Put(_ context.Context, r Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.m[r.ID]; ok {
		r.CreatedAt = old.CreatedAt
	}
	s.m[r.ID] = r
	return nil
}

func (s *MemoryStore) List(context.Context) ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Record, 0, len(s.m))
	for _, r := range s.m {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (s *MemoryStore) Close() error { return nil }
