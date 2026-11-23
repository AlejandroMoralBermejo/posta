// Package engram importa la memoria de Engram (Gentleman-Programming/engram)
// a Posta (issue #47).
//
// La base de Engram nunca se modifica: se abre en solo lectura y se copia a
// una instantánea consistente con VACUUM INTO (Engram puede estar
// escribiendo a la vez). La importación es idempotente: la clave de cada
// memoria es su sync_id.
//
// Decisiones del Piloto: las relaciones (mem_judge) y los prompts se
// archivan en JSON; review_after, directory, ownership_mode, embeddings y la
// maquinaria de sincronización se descartan.
package engram

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // driver "sqlite"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage"
)

// Options configura la importación.
type Options struct {
	DBPath     string // engram.db
	ArchiveDir string // destino de relations.json y prompts.json
	TempDir    string // dónde crear la instantánea (se borra al terminar)
	DryRun     bool   // contar sin escribir nada
}

// Report resume la importación.
type Report struct {
	Sessions            int // sesiones nuevas (o que se importarían)
	SessionsSkipped     int // ya existían
	Observations        int
	ObservationsSkipped int
	Deleted             int // memorias importadas como borradas
	Revisions           int // versiones anteriores importadas
	FixedTitles         int // títulos vacíos completados
	FixedContents       int // contenidos vacíos completados
	Relations           int // archivadas
	Prompts             int // archivados
}

// Placeholders para datos vacíos.
const (
	EmptyTitle   = "(sin título)"
	EmptyContent = "(sin contenido)"
)

// Import lee la base de Engram y la importa en target.
func Import(ctx context.Context, opts Options, target storage.Importer) (Report, error) {
	var rep Report
	if _, err := os.Stat(opts.DBPath); err != nil {
		return rep, errs.Wrap(errs.StorageNotFound, err, "base de Engram")
	}
	snapshot, cleanup, err := takeSnapshot(ctx, opts.DBPath, opts.TempDir)
	if err != nil {
		return rep, err
	}
	defer cleanup()
	db, err := sql.Open("sqlite", snapshot)
	if err != nil {
		return rep, errs.Wrap(errs.StorageFailure, err, "abrir instantánea")
	}
	defer func() { _ = db.Close() }()

	if err := importSessions(ctx, db, target, opts.DryRun, &rep); err != nil {
		return rep, err
	}
	if err := importObservations(ctx, db, target, opts.DryRun, &rep); err != nil {
		return rep, err
	}
	if rep.Relations, err = archive(ctx, db, "memory_relations", filepath.Join(opts.ArchiveDir, "relations.json"), opts.DryRun); err != nil {
		return rep, err
	}
	if rep.Prompts, err = archive(ctx, db, "user_prompts", filepath.Join(opts.ArchiveDir, "prompts.json"), opts.DryRun); err != nil {
		return rep, err
	}
	return rep, nil
}

// takeSnapshot copia la base (incluido el WAL) a un archivo nuevo y
// consistente, abriendo el original en solo lectura.
func takeSnapshot(ctx context.Context, src, tempDir string) (string, func(), error) {
	dir, err := os.MkdirTemp(tempDir, "engram-snapshot-")
	if err != nil {
		return "", nil, errs.Wrap(errs.StorageFailure, err, "directorio temporal")
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	dst := filepath.Join(dir, "engram.db")
	source, err := sql.Open("sqlite", readOnlyURI(src))
	if err != nil {
		cleanup()
		return "", nil, errs.Wrap(errs.StorageFailure, err, "abrir Engram en solo lectura")
	}
	defer func() { _ = source.Close() }()
	if _, err := source.ExecContext(ctx, "VACUUM INTO ?", dst); err != nil {
		cleanup()
		return "", nil, errs.Wrap(errs.StorageFailure, err, "instantánea de Engram")
	}
	return dst, cleanup, nil
}

// readOnlyURI construye la URI SQLite de solo lectura, válida también en
// Windows (file:///C:/...) y con espacios en la ruta.
func readOnlyURI(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	p := filepath.ToSlash(abs)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String() + "?mode=ro&_pragma=busy_timeout(5000)"
}

// parseTime acepta los formatos de fecha que usa Engram (UTC).
func parseTime(s sql.NullString) time.Time {
	if !s.Valid || s.String == "" {
		return time.Time{}
	}
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05.999999999"} {
		if t, err := time.ParseInLocation(layout, s.String, time.UTC); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func str(s sql.NullString) string { return s.String }

func importSessions(ctx context.Context, db *sql.DB, target storage.Importer, dry bool, rep *Report) error {
	rows, err := db.QueryContext(ctx, "SELECT id, project, started_at, ended_at, summary FROM sessions ORDER BY started_at")
	if err != nil {
		return errs.Wrap(errs.StorageFailure, err, "leer sesiones de Engram")
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var project, started, ended, summary sql.NullString
		if err := rows.Scan(&id, &project, &started, &ended, &summary); err != nil {
			return errs.Wrap(errs.StorageFailure, err, "leer sesión")
		}
		if dry {
			rep.Sessions++
			continue
		}
		ok, err := target.ImportSession(ctx, storage.Session{
			ID: id, Project: str(project), StartedAt: parseTime(started), EndedAt: parseTime(ended), Summary: str(summary),
		})
		if err != nil {
			return fmt.Errorf("sesión %s: %w", id, err)
		}
		if ok {
			rep.Sessions++
		} else {
			rep.SessionsSkipped++
		}
	}
	return rows.Err()
}

func loadVersions(ctx context.Context, db *sql.DB) (map[int64][]storage.Revision, error) {
	out := map[int64][]storage.Revision{}
	rows, err := db.QueryContext(ctx, "SELECT observation_id, version, title, content, created_at FROM observation_versions ORDER BY observation_id, version")
	if err != nil {
		return nil, errs.Wrap(errs.StorageFailure, err, "leer versiones de Engram")
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var obsID int64
		var version int
		var title, content, at sql.NullString
		if err := rows.Scan(&obsID, &version, &title, &content, &at); err != nil {
			return nil, errs.Wrap(errs.StorageFailure, err, "leer versión")
		}
		out[obsID] = append(out[obsID], storage.Revision{Revision: version, Title: str(title), Content: str(content), At: parseTime(at)})
	}
	return out, rows.Err()
}

// fixTitle completa un título vacío con la primera línea del contenido.
func fixTitle(title, content string) (string, bool) {
	if strings.TrimSpace(title) != "" {
		return strings.TrimSpace(title), false
	}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(strings.TrimLeft(line, "#*- "))
		if line != "" {
			if r := []rune(line); len(r) > 80 {
				line = string(r[:80]) + "…"
			}
			return line, true
		}
	}
	return EmptyTitle, true
}

func importObservations(ctx context.Context, db *sql.DB, target storage.Importer, dry bool, rep *Report) error {
	versions, err := loadVersions(ctx, db)
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, `SELECT id, sync_id, session_id, type, title, content, project, scope, topic_key,
		revision_count, created_at, updated_at, deleted_at FROM observations ORDER BY id`)
	if err != nil {
		return errs.Wrap(errs.StorageFailure, err, "leer memorias de Engram")
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int64
		var revision sql.NullInt64
		var syncID, session, typ, title, content, project, scope, topic, created, updated, deleted sql.NullString
		if err := rows.Scan(&id, &syncID, &session, &typ, &title, &content, &project, &scope, &topic,
			&revision, &created, &updated, &deleted); err != nil {
			return errs.Wrap(errs.StorageFailure, err, "leer memoria")
		}
		o := storage.Observation{
			SessionID: str(session), Type: str(typ), Content: str(content), Project: str(project),
			Scope: str(scope), TopicKey: strings.TrimSpace(str(topic)), Origin: storage.OriginLocal,
			Revision: int(revision.Int64), CreatedAt: parseTime(created), UpdatedAt: parseTime(updated),
		}
		var fixed bool
		if o.Title, fixed = fixTitle(str(title), o.Content); fixed {
			rep.FixedTitles++
		}
		if strings.TrimSpace(o.Content) == "" {
			o.Content = EmptyContent
			rep.FixedContents++
		}
		if o.Type == "" {
			o.Type = "note"
		}
		if o.Scope != storage.ScopePersonal {
			o.Scope = storage.ScopeProject
		}
		if o.UpdatedAt.IsZero() {
			o.UpdatedAt = o.CreatedAt
		}
		key := str(syncID)
		if key == "" {
			key = fmt.Sprintf("engram-id-%d", id)
		}
		in := storage.ImportedObservation{Key: "engram:" + key, Observation: o, DeletedAt: parseTime(deleted), Revisions: versions[id]}
		if dry {
			rep.Observations++
			rep.Revisions += len(in.Revisions)
			if !in.DeletedAt.IsZero() {
				rep.Deleted++
			}
			continue
		}
		ok, err := target.ImportObservation(ctx, in)
		if err != nil {
			return fmt.Errorf("memoria %d: %w", id, err)
		}
		if !ok {
			rep.ObservationsSkipped++
			continue
		}
		rep.Observations++
		rep.Revisions += len(in.Revisions)
		if !in.DeletedAt.IsZero() {
			rep.Deleted++
		}
	}
	return rows.Err()
}

// archive vuelca una tabla completa a un JSON (lista de objetos columna→valor).
// Si la tabla no existe en esa versión de Engram, archiva 0 filas.
func archive(ctx context.Context, db *sql.DB, table, path string, dry bool) (int, error) {
	var exists int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?", table).Scan(&exists); err != nil || exists == 0 {
		return 0, nil
	}
	rows, err := db.QueryContext(ctx, "SELECT * FROM "+table+" ORDER BY rowid")
	if err != nil {
		return 0, errs.Wrap(errs.StorageFailure, err, "leer "+table)
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		return 0, errs.Wrap(errs.StorageFailure, err, "columnas de "+table)
	}
	out := []map[string]any{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return 0, errs.Wrap(errs.StorageFailure, err, "leer "+table)
		}
		row := map[string]any{}
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				vals[i] = string(b)
			}
			row[c] = vals[i]
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return 0, errs.Wrap(errs.StorageFailure, err, "leer "+table)
	}
	if dry {
		return len(out), nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return 0, errs.Wrap(errs.StorageFailure, err, "crear "+filepath.Dir(path))
	}
	b, _ := json.MarshalIndent(out, "", "  ")
	if err := os.WriteFile(path, append(b, '\n'), 0o600); err != nil {
		return 0, errs.Wrap(errs.StorageFailure, err, "escribir "+path)
	}
	return len(out), nil
}
