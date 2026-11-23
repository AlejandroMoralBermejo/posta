package sqlitestore_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage/storagetest"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/sqlitestore"
)

func openAt(t *testing.T, path string, now func() time.Time) *sqlitestore.Store {
	t.Helper()
	s, err := sqlitestore.Open(path, sqlitestore.WithClock(now))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestConformance(t *testing.T) {
	storagetest.Run(t, func(t *testing.T, now func() time.Time) storage.Storage {
		return openAt(t, filepath.Join(t.TempDir(), "posta.db"), now)
	})
}

func TestDataSurvivesReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "posta.db")
	clock := storagetest.NewClock()

	s := openAt(t, path, clock.Now)
	o, err := s.Save(ctx, storage.NewObservation{Title: "persistente", Content: "sigue ahí", Project: "posta", TopicKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s = openAt(t, path, clock.Now) // reabrir: la migración no se repite
	defer func() { _ = s.Close() }()
	got, err := s.Get(ctx, o.ID)
	if err != nil || got.Title != "persistente" {
		t.Fatalf("tras reabrir: %+v, %v", got, err)
	}
	res, err := s.Search(ctx, storage.Query{Text: "sigue"})
	if err != nil || len(res) != 1 {
		t.Fatalf("el índice de búsqueda no sobrevivió: %v, %v", res, err)
	}
}

func TestNewerSchemaIsRejected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "posta.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA user_version = 999"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	_, err = sqlitestore.Open(path)
	errstest.AssertCode(t, err, errs.StorageConflict)
}
