package claudecode

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite" // driver "sqlite"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
)

// Sessions recuerda, para cada sesión de Claude Code, dónde está su registro
// de conversación (transcript). De ahí sale el nombre de la sesión, que
// permite dirigir mensajes a «la sesión X» de otro dispositivo.
type Sessions struct{ db *sql.DB }

// OpenSessions abre (o crea) claudecode.db.
func OpenSessions(path string) (*Sessions, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, errs.Wrap(errs.StorageFailure, err, "abrir "+path)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS sessions (
		id TEXT PRIMARY KEY, transcript TEXT NOT NULL, cwd TEXT NOT NULL DEFAULT '', seen_at INTEGER NOT NULL)`); err != nil {
		_ = db.Close()
		return nil, errs.Wrap(errs.StorageFailure, err, "esquema de sesiones")
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS notified (session TEXT PRIMARY KEY, last_id INTEGER NOT NULL)`); err != nil {
		_ = db.Close()
		return nil, errs.Wrap(errs.StorageFailure, err, "esquema de avisos")
	}
	return &Sessions{db: db}, nil
}

// LastNotified es el último elemento del buzón del que se avisó a la sesión.
func (s *Sessions) LastNotified(ctx context.Context, session string) int64 {
	var id int64
	_ = s.db.QueryRowContext(ctx, "SELECT last_id FROM notified WHERE session = ?", session).Scan(&id)
	return id
}

// SetNotified anota hasta qué elemento se avisó a la sesión.
func (s *Sessions) SetNotified(ctx context.Context, session string, id int64) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO notified (session, last_id) VALUES (?, ?)
		ON CONFLICT(session) DO UPDATE SET last_id = max(last_id, excluded.last_id)`, session, id)
	if err != nil {
		return errs.Wrap(errs.StorageFailure, err, "anotar aviso")
	}
	return nil
}

// Record guarda (o actualiza) la sesión.
func (s *Sessions) Record(ctx context.Context, in HookInput) error {
	if in.SessionID == "" || in.TranscriptPath == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions (id, transcript, cwd, seen_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET transcript = excluded.transcript, cwd = excluded.cwd, seen_at = excluded.seen_at`,
		in.SessionID, in.TranscriptPath, in.Cwd, time.Now().UnixNano())
	if err != nil {
		return errs.Wrap(errs.StorageFailure, err, "registrar sesión")
	}
	return nil
}

// Name devuelve el nombre actual de la sesión: el que puso el usuario
// (custom-title) o, si no hay, el que generó Claude (ai-title). "" si no se
// conoce la sesión o su registro no existe.
func (s *Sessions) Name(ctx context.Context, sessionID string) string {
	var path string
	err := s.db.QueryRowContext(ctx, "SELECT transcript FROM sessions WHERE id = ?", sessionID).Scan(&path)
	if errors.Is(err, sql.ErrNoRows) || err != nil {
		return ""
	}
	return TranscriptName(path)
}

// recentWindow limita la búsqueda por nombre a sesiones vistas recientemente.
const recentWindow = 30 * 24 * time.Hour

// Resolve convierte una dirección (id, prefijo de 8+ caracteres o nombre de
// sesión) en el id de una sesión registrada en ESTE dispositivo. Si varias
// sesiones se llaman igual, gana la vista más recientemente. "" si ninguna.
func (s *Sessions) Resolve(ctx context.Context, addr string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return ""
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id, transcript FROM sessions WHERE seen_at >= ? ORDER BY seen_at DESC",
		time.Now().Add(-recentWindow).UnixNano())
	if err != nil {
		return ""
	}
	defer func() { _ = rows.Close() }()
	type sess struct{ id, transcript string }
	var all []sess
	for rows.Next() {
		var x sess
		if rows.Scan(&x.id, &x.transcript) == nil {
			all = append(all, x)
		}
	}
	low := strings.ToLower(addr)
	for _, x := range all { // primero por id
		if strings.EqualFold(x.id, addr) || (len(addr) >= 8 && strings.HasPrefix(strings.ToLower(x.id), low)) {
			return x.id
		}
	}
	for _, x := range all { // después por nombre (la más reciente primero)
		if strings.EqualFold(TranscriptName(x.transcript), addr) {
			return x.id
		}
	}
	return ""
}

// RecentSession es una sesión de este dispositivo para el directorio.
type RecentSession struct {
	ID   string
	Name string
	Cwd  string
	Seen time.Time // última actividad: la más reciente entre el registro y su transcript
}

// Recent devuelve las sesiones con actividad desde since, la más reciente
// primero (como mucho limit).
func (s *Sessions) Recent(ctx context.Context, since time.Time, limit int) []RecentSession {
	rows, err := s.db.QueryContext(ctx, "SELECT id, transcript, cwd, seen_at FROM sessions WHERE seen_at >= ? ORDER BY seen_at DESC",
		since.Add(-recentWindow).UnixNano())
	if err != nil {
		return nil
	}
	defer func() { _ = rows.Close() }()
	var out []RecentSession
	for rows.Next() {
		var x RecentSession
		var transcript string
		var seen int64
		if rows.Scan(&x.ID, &transcript, &x.Cwd, &seen) != nil {
			continue
		}
		x.Seen = time.Unix(0, seen)
		if fi, err := os.Stat(transcript); err == nil && fi.ModTime().After(x.Seen) {
			x.Seen = fi.ModTime()
		}
		if x.Seen.Before(since) {
			continue
		}
		x.Name = TranscriptName(transcript)
		out = append(out, x)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Seen.After(out[j].Seen) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// Close cierra la base.
func (s *Sessions) Close() error { return s.db.Close() }

// TranscriptName lee el nombre de la sesión de un registro de Claude Code
// (JSON por líneas). Gana el último custom-title; si no hay, el último
// ai-title.
func TranscriptName(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	var custom, ai string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20) // hay líneas largas (respuestas completas)
	for sc.Scan() {
		line := sc.Bytes()
		// Filtro barato antes de decodificar: solo las líneas de título.
		if !strings.Contains(string(line[:min(len(line), 64)]), "title") {
			continue
		}
		var rec struct {
			Type        string `json:"type"`
			CustomTitle string `json:"customTitle"`
			AITitle     string `json:"aiTitle"`
		}
		if json.Unmarshal(line, &rec) != nil {
			continue
		}
		switch {
		case rec.Type == "custom-title" && rec.CustomTitle != "":
			custom = rec.CustomTitle
		case rec.Type == "ai-title" && rec.AITitle != "":
			ai = rec.AITitle
		}
	}
	if custom != "" {
		return strings.TrimSpace(custom)
	}
	return strings.TrimSpace(ai)
}
