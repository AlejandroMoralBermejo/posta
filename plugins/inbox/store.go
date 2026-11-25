package inbox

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

// Store guarda el buzón.
type Store interface {
	Add(ctx context.Context, it Item) (Item, error)
	Get(ctx context.Context, id int64) (Item, error)
	FindByMsgID(ctx context.Context, fromID, msgID string) (Item, bool, error)
	List(ctx context.Context, unreadOnly bool) ([]Item, error)
	MarkRead(ctx context.Context, id int64, at time.Time) error
	SetPinned(ctx context.Context, id, memoryID int64) error
	Purge(ctx context.Context, currentBoot string) (int, error)
	Delete(ctx context.Context, id int64) error
	Close() error
}

// ---- SQLite -------------------------------------------------------------------

// SQLiteStore guarda el buzón en su propia base (inbox.db).
type SQLiteStore struct{ db *sql.DB }

// OpenSQLite abre (o crea) la base del buzón.
func OpenSQLite(path string) (*SQLiteStore, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, errs.Wrap(errs.StorageFailure, err, "abrir "+path)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS items (
		id INTEGER PRIMARY KEY AUTOINCREMENT, type TEXT NOT NULL, title TEXT NOT NULL, body TEXT NOT NULL,
		project TEXT NOT NULL DEFAULT '', reply_to INTEGER NOT NULL DEFAULT 0,
		from_id TEXT NOT NULL, from_name TEXT NOT NULL, from_user TEXT NOT NULL, boot_id TEXT NOT NULL,
		received_at INTEGER NOT NULL, read_at INTEGER, pinned INTEGER NOT NULL DEFAULT 0, memory_id INTEGER NOT NULL DEFAULT 0)`); err != nil {
		_ = db.Close()
		return nil, errs.Wrap(errs.StorageFailure, err, "esquema del buzón")
	}
	if _, err := db.Exec(beaconSchema); err != nil {
		_ = db.Close()
		return nil, errs.Wrap(errs.StorageFailure, err, "esquema de las balizas")
	}
	// Migraciones: columnas añadidas después de la primera versión.
	for col, ddl := range map[string]string{
		"to_addr":      "ALTER TABLE items ADD COLUMN to_addr TEXT NOT NULL DEFAULT ''",
		"from_session": "ALTER TABLE items ADD COLUMN from_session TEXT NOT NULL DEFAULT ''",
		"msg_id":       "ALTER TABLE items ADD COLUMN msg_id TEXT NOT NULL DEFAULT ''",
	} {
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('items') WHERE name = ?", col).Scan(&n); err != nil {
			_ = db.Close()
			return nil, errs.Wrap(errs.StorageFailure, err, "migrar el buzón")
		}
		if n == 0 {
			if _, err := db.Exec(ddl); err != nil {
				_ = db.Close()
				return nil, errs.Wrap(errs.StorageFailure, err, "migrar el buzón")
			}
		}
	}
	return &SQLiteStore{db: db}, nil
}

const cols = "id, type, title, body, project, reply_to, to_addr, from_session, msg_id, from_id, from_name, from_user, boot_id, received_at, read_at, pinned, memory_id"

func scan(row interface{ Scan(...any) error }) (Item, error) {
	var it Item
	var received int64
	var read sql.NullInt64
	err := row.Scan(&it.ID, &it.Type, &it.Title, &it.Body, &it.Project, &it.ReplyTo, &it.To, &it.FromSession, &it.MsgID, &it.FromID, &it.FromName,
		&it.FromUser, &it.BootID, &received, &read, &it.Pinned, &it.MemoryID)
	it.ReceivedAt = time.Unix(0, received).UTC()
	if read.Valid {
		it.ReadAt = time.Unix(0, read.Int64).UTC()
	}
	return it, err
}

func (s *SQLiteStore) Add(ctx context.Context, it Item) (Item, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO items (type, title, body, project, reply_to, to_addr, from_session, msg_id, from_id, from_name, from_user,
		boot_id, received_at, memory_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		it.Type, it.Title, it.Body, it.Project, it.ReplyTo, it.To, it.FromSession, it.MsgID, it.FromID, it.FromName, it.FromUser, it.BootID,
		it.ReceivedAt.UnixNano(), it.MemoryID)
	if err != nil {
		return Item{}, errs.Wrap(errs.StorageFailure, err, "guardar en el buzón")
	}
	it.ID, _ = res.LastInsertId()
	return it, nil
}

func (s *SQLiteStore) Get(ctx context.Context, id int64) (Item, error) {
	it, err := scan(s.db.QueryRowContext(ctx, "SELECT "+cols+" FROM items WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Item{}, errs.Newf(errs.StorageNotFound, "elemento %d del buzón", id)
	}
	if err != nil {
		return Item{}, errs.Wrap(errs.StorageFailure, err, "leer el buzón")
	}
	return it, nil
}

func (s *SQLiteStore) FindByMsgID(ctx context.Context, fromID, msgID string) (Item, bool, error) {
	it, err := scan(s.db.QueryRowContext(ctx, "SELECT "+cols+" FROM items WHERE from_id = ? AND msg_id = ? AND msg_id <> ''", fromID, msgID))
	if errors.Is(err, sql.ErrNoRows) {
		return Item{}, false, nil
	}
	if err != nil {
		return Item{}, false, errs.Wrap(errs.StorageFailure, err, "leer el buzón")
	}
	return it, true, nil
}

func (s *SQLiteStore) List(ctx context.Context, unreadOnly bool) ([]Item, error) {
	q := "SELECT " + cols + " FROM items"
	if unreadOnly {
		q += " WHERE read_at IS NULL"
	}
	rows, err := s.db.QueryContext(ctx, q+" ORDER BY received_at DESC, id DESC")
	if err != nil {
		return nil, errs.Wrap(errs.StorageFailure, err, "listar el buzón")
	}
	defer func() { _ = rows.Close() }()
	var out []Item
	for rows.Next() {
		it, err := scan(rows)
		if err != nil {
			return nil, errs.Wrap(errs.StorageFailure, err, "listar el buzón")
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) exec(ctx context.Context, id int64, q string, args ...any) error {
	res, err := s.db.ExecContext(ctx, q, args...)
	if err != nil {
		return errs.Wrap(errs.StorageFailure, err, "actualizar el buzón")
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errs.Newf(errs.StorageNotFound, "elemento %d del buzón", id)
	}
	return nil
}

func (s *SQLiteStore) MarkRead(ctx context.Context, id int64, at time.Time) error {
	return s.exec(ctx, id, "UPDATE items SET read_at = ? WHERE id = ?", at.UnixNano(), id)
}

func (s *SQLiteStore) SetPinned(ctx context.Context, id, memoryID int64) error {
	return s.exec(ctx, id, "UPDATE items SET pinned = 1, memory_id = ? WHERE id = ?", memoryID, id)
}

func (s *SQLiteStore) Purge(ctx context.Context, currentBoot string) (int, error) {
	res, err := s.db.ExecContext(ctx, "DELETE FROM items WHERE boot_id <> ? AND pinned = 0", currentBoot)
	if err != nil {
		return 0, errs.Wrap(errs.StorageFailure, err, "purgar el buzón")
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func (s *SQLiteStore) Delete(ctx context.Context, id int64) error {
	return s.exec(ctx, id, "DELETE FROM items WHERE id = ?", id)
}

func (s *SQLiteStore) Close() error { return s.db.Close() }

// ---- memoria (tests) -------------------------------------------------------------

// MemoryStore guarda el buzón en memoria.
type MemoryStore struct {
	mu      sync.Mutex
	next    int64
	m       map[int64]Item
	beacons []memBeacon
}

// NewMemoryStore crea un buzón vacío en memoria.
func NewMemoryStore() *MemoryStore { return &MemoryStore{m: map[int64]Item{}} }

func (s *MemoryStore) Add(_ context.Context, it Item) (Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	it.ID = s.next
	s.m[it.ID] = it
	return it, nil
}

func (s *MemoryStore) Get(_ context.Context, id int64) (Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.m[id]
	if !ok {
		return Item{}, errs.Newf(errs.StorageNotFound, "elemento %d del buzón", id)
	}
	return it, nil
}

func (s *MemoryStore) FindByMsgID(_ context.Context, fromID, msgID string) (Item, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, it := range s.m {
		if it.MsgID != "" && it.FromID == fromID && it.MsgID == msgID {
			return it, true, nil
		}
	}
	return Item{}, false, nil
}

func (s *MemoryStore) List(_ context.Context, unreadOnly bool) ([]Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Item
	for _, it := range s.m {
		if !unreadOnly || it.ReadAt.IsZero() {
			out = append(out, it)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].ReceivedAt.Equal(out[j].ReceivedAt) {
			return out[i].ReceivedAt.After(out[j].ReceivedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

func (s *MemoryStore) update(id int64, f func(*Item)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.m[id]
	if !ok {
		return errs.Newf(errs.StorageNotFound, "elemento %d del buzón", id)
	}
	f(&it)
	s.m[id] = it
	return nil
}

func (s *MemoryStore) MarkRead(_ context.Context, id int64, at time.Time) error {
	return s.update(id, func(it *Item) { it.ReadAt = at })
}

func (s *MemoryStore) SetPinned(_ context.Context, id, memoryID int64) error {
	return s.update(id, func(it *Item) { it.Pinned, it.MemoryID = true, memoryID })
}

func (s *MemoryStore) Purge(_ context.Context, currentBoot string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for id, it := range s.m {
		if it.BootID != currentBoot && !it.Pinned {
			delete(s.m, id)
			n++
		}
	}
	return n, nil
}

func (s *MemoryStore) Delete(_ context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.m[id]; !ok {
		return errs.Newf(errs.StorageNotFound, "elemento #%d", id)
	}
	delete(s.m, id)
	return nil
}

func (s *MemoryStore) Close() error { return nil }
