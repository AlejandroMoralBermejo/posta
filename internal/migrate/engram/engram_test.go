package engram_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/sqlitestore"
	"github.com/AlejandroMoralBermejo/posta/internal/migrate/engram"
)

var ctx = context.Background()

// engramFixture crea una base con el esquema relevante de Engram 3.x y
// datos sintéticos.
func engramFixture(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "ruta con espacios")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "engram.db")
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	stmts := []string{
		`CREATE TABLE sessions (id TEXT PRIMARY KEY, project TEXT, directory TEXT, started_at TEXT, ended_at TEXT, summary TEXT, ownership_mode TEXT)`,
		`CREATE TABLE observations (id INTEGER PRIMARY KEY, sync_id TEXT, session_id TEXT, type TEXT, title TEXT, content TEXT, tool_name TEXT,
			project TEXT, scope TEXT, topic_key TEXT, revision_count INTEGER, created_at TEXT, updated_at TEXT, deleted_at TEXT, pinned BOOLEAN, review_after TEXT)`,
		`CREATE TABLE observation_versions (id INTEGER PRIMARY KEY, observation_id INTEGER, title TEXT, content TEXT, version INTEGER, created_at DATETIME)`,
		`CREATE TABLE user_prompts (id INTEGER PRIMARY KEY, sync_id TEXT, session_id TEXT, content TEXT, project TEXT, created_at TEXT)`,
		`CREATE TABLE memory_relations (id INTEGER PRIMARY KEY, sync_id TEXT, source_id TEXT, target_id TEXT, relation TEXT, reason TEXT)`,
		`INSERT INTO sessions VALUES ('s1', 'posta', '/home/x/posta', '2026-04-07 06:54:52', '2026-04-07 08:15:23', '', 'shared')`,
		`INSERT INTO sessions VALUES ('s2', 'turing', NULL, '2026-05-01 10:00:00', NULL, NULL, NULL)`,
		`INSERT INTO observations VALUES (1, 'obs-a', 's1', 'decision', 'Elegir SQLite', 'modernc sin CGO', NULL, 'posta', 'project', 'arch/db', 3, '2026-04-07 07:00:00', '2026-04-08 09:30:00', NULL, 0, '2026-10-07')`,
		`INSERT INTO observations VALUES (2, 'obs-b', 's1', '', '', '## Hallazgo importante
detalle', NULL, 'posta', 'personal', '', 1, '2026-04-07 07:10:00', '2026-04-07 07:10:00', NULL, 0, NULL)`,
		`INSERT INTO observations VALUES (3, 'obs-c', 's2', 'bugfix', 'Borrada', '', NULL, 'turing', 'project', NULL, 1, '2026-05-01 10:05:00', '2026-05-01 10:05:00', '2026-05-02 08:00:00', 0, NULL)`,
		`INSERT INTO observation_versions VALUES (1, 1, 'Elegir BD', 'pendiente', 1, '2026-04-07 07:00:00')`,
		`INSERT INTO observation_versions VALUES (2, 1, 'Elegir SQLite', 'quizá modernc', 2, '2026-04-07 18:00:00')`,
		`INSERT INTO user_prompts VALUES (1, 'p1', 's1', 'hola', 'posta', '2026-04-07 06:55:00')`,
		`INSERT INTO memory_relations VALUES (1, 'r1', 'obs-a', 'obs-b', 'related', 'mismo tema')`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	return path
}

func hashFiles(t *testing.T, path string) [32]byte {
	t.Helper()
	h := sha256.New()
	for _, p := range []string{path, path + "-wal"} {
		if b, err := os.ReadFile(p); err == nil {
			h.Write(b)
		}
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

func newTarget(t *testing.T) *sqlitestore.Store {
	t.Helper()
	s, err := sqlitestore.Open(filepath.Join(t.TempDir(), "posta.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func opts(t *testing.T, db string) engram.Options {
	return engram.Options{DBPath: db, ArchiveDir: filepath.Join(t.TempDir(), "engram-archive"), TempDir: t.TempDir()}
}

func TestImportPreservesHistoryAndIsIdempotent(t *testing.T) {
	src := engramFixture(t)
	before := hashFiles(t, src)
	target := newTarget(t)
	o := opts(t, src)

	rep, err := engram.Import(ctx, o, target)
	if err != nil {
		t.Fatal(err)
	}
	want := engram.Report{Sessions: 2, Observations: 3, Deleted: 1, Revisions: 2, FixedTitles: 1, FixedContents: 1, Relations: 1, Prompts: 1}
	if rep != want {
		t.Fatalf("informe = %+v, se esperaba %+v", rep, want)
	}
	if hashFiles(t, src) != before {
		t.Fatal("la base de Engram cambió")
	}

	res, err := target.Search(ctx, storage.Query{Project: "posta"})
	if err != nil || len(res) != 2 {
		t.Fatalf("memorias de posta: %d, %v", len(res), err)
	}
	var db storage.Observation
	for _, r := range res {
		if r.TopicKey == "arch/db" {
			db = r
		}
	}
	created := time.Date(2026, 4, 7, 7, 0, 0, 0, time.UTC)
	updated := time.Date(2026, 4, 8, 9, 30, 0, 0, time.UTC)
	if db.Revision != 3 || !db.CreatedAt.Equal(created) || !db.UpdatedAt.Equal(updated) || db.SessionID != "s1" || db.Origin != storage.OriginLocal {
		t.Fatalf("memoria importada sin su historia: %+v", db)
	}
	revs, _ := target.Revisions(ctx, db.ID)
	if len(revs) != 2 || revs[0].Title != "Elegir BD" {
		t.Fatalf("versiones: %+v", revs)
	}
	sess, err := target.Session(ctx, "s1")
	if err != nil || !sess.EndedAt.Equal(time.Date(2026, 4, 7, 8, 15, 23, 0, time.UTC)) {
		t.Fatalf("sesión: %+v %v", sess, err)
	}
	if res, _ := target.Search(ctx, storage.Query{Text: "hallazgo", Project: "posta"}); len(res) != 1 || res[0].Title != "Hallazgo importante" || res[0].Type != "note" || res[0].Scope != "personal" {
		t.Fatalf("título vacío no completado: %+v", res)
	}
	if res, _ := target.Search(ctx, storage.Query{Project: "turing"}); len(res) != 0 {
		t.Fatalf("una memoria borrada aparece en la búsqueda: %+v", res)
	}

	// Los upserts futuros por tema caen sobre la memoria importada.
	up, err := target.Save(ctx, storage.NewObservation{Title: "Elegir SQLite (v4)", Content: "confirmado", Project: "posta", TopicKey: "arch/db"})
	if err != nil || up.ID != db.ID || up.Revision != 4 {
		t.Fatalf("upsert sobre importada: %+v %v", up, err)
	}

	// Archivo JSON.
	var rel []map[string]any
	b, _ := os.ReadFile(filepath.Join(o.ArchiveDir, "relations.json"))
	if err := json.Unmarshal(b, &rel); err != nil || len(rel) != 1 || rel[0]["relation"] != "related" {
		t.Fatalf("relations.json: %v %v", rel, err)
	}

	// Segunda importación: nada nuevo.
	again, err := engram.Import(ctx, o, target)
	if err != nil {
		t.Fatal(err)
	}
	if again.Sessions != 0 || again.Observations != 0 || again.SessionsSkipped != 2 || again.ObservationsSkipped != 3 {
		t.Fatalf("la segunda importación no fue idempotente: %+v", again)
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	src := engramFixture(t)
	target := newTarget(t)
	o := opts(t, src)
	o.DryRun = true
	rep, err := engram.Import(ctx, o, target)
	if err != nil || rep.Observations != 3 || rep.Sessions != 2 {
		t.Fatalf("dry-run: %+v %v", rep, err)
	}
	if res, _ := target.Search(ctx, storage.Query{}); len(res) != 0 {
		t.Fatal("dry-run importó memorias")
	}
	if _, err := os.Stat(o.ArchiveDir); !os.IsNotExist(err) {
		t.Fatal("dry-run escribió el archivo")
	}
}

func TestMissingEngramDatabase(t *testing.T) {
	_, err := engram.Import(ctx, opts(t, filepath.Join(t.TempDir(), "no.db")), newTarget(t))
	errstest.AssertCode(t, err, errs.StorageNotFound)
}
