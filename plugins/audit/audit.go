// Package audit es el plugin de auditoría (capa 4 de seguridad, ADR 0010).
//
// Se suscribe a los eventos de seguridad y los guarda en un registro de solo
// añadir con hash encadenado: cada entrada incluye el hash de la anterior,
// así que borrar, cambiar o reordenar entradas rompe la cadena y Verify lo
// detecta. No pide ninguna capacidad: no lee memoria ni usa la red.
//
// Un fallo del plugin no afecta al núcleo: el bus aísla a los suscriptores.
package audit

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // driver "sqlite"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/events"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/plugin"
)

// ID es el identificador del plugin.
const ID = "posta.auditoria"

// Version del plugin.
const Version = "0.1.0"

// Events son los eventos de seguridad que se auditan.
var Events = []events.Name{
	events.ParEmparejadoV1, events.ParRevocadoV1, events.ParRechazadoV1, events.ParDoradoV1, events.ParBloqueadoV1,
	events.AuthEstablecidaV1, events.AuthFallidaV1,
	events.GuardianContaminadaV1, events.GuardianConfianzaV1, events.GuardianDecisionV1,
	events.NodoArrancadoV1, events.ConfigCambiadaV1,
}

// genesis es el «hash anterior» de la primera entrada.
const genesis = "0000000000000000000000000000000000000000000000000000000000000000"

// Entry es una entrada del registro.
type Entry struct {
	Seq     int64           `json:"seq"`
	At      time.Time       `json:"at"`
	Event   string          `json:"event"`
	Origin  string          `json:"origin"`
	Payload json.RawMessage `json:"payload"`
	Prev    string          `json:"prev"`
	Hash    string          `json:"hash"`
}

func (e Entry) digest() string {
	h := sha256.New()
	for _, part := range []string{e.Prev, strconv.FormatInt(e.Seq, 10), e.At.UTC().Format(time.RFC3339Nano), e.Event, e.Origin, string(e.Payload)} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Log es el registro encadenado (audit.db).
type Log struct {
	db  *sql.DB
	now func() time.Time
}

// Open abre (o crea) el registro.
func Open(path string, now func() time.Time) (*Log, error) {
	if now == nil {
		now = time.Now
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, errs.Wrap(errs.StorageFailure, err, "abrir "+path)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS entries (
		seq INTEGER PRIMARY KEY, at TEXT NOT NULL, event TEXT NOT NULL, origin TEXT NOT NULL,
		payload TEXT NOT NULL, prev TEXT NOT NULL, hash TEXT NOT NULL)`); err != nil {
		_ = db.Close()
		return nil, errs.Wrap(errs.StorageFailure, err, "esquema de auditoría")
	}
	return &Log{db: db, now: now}, nil
}

// Close cierra el registro.
func (l *Log) Close() error { return l.db.Close() }

// Append añade un evento al final de la cadena. Varios procesos pueden
// escribir a la vez: la transacción inmediata serializa la lectura del
// último hash y la inserción.
func (l *Log) Append(ctx context.Context, ev events.Event) (Entry, error) {
	payload, err := json.Marshal(ev.Payload)
	if err != nil {
		return Entry{}, errs.Wrap(errs.Invalid, err, "contenido del evento")
	}
	at := ev.At
	if at.IsZero() {
		at = l.now()
	}
	conn, err := l.db.Conn(ctx)
	if err != nil {
		return Entry{}, errs.Wrap(errs.StorageFailure, err, "auditoría")
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return Entry{}, errs.Wrap(errs.StorageFailure, err, "auditoría")
	}
	e := Entry{At: at.UTC(), Event: ev.Name.String(), Origin: ev.Origin, Payload: payload, Prev: genesis}
	var last sql.NullString
	var seq sql.NullInt64
	if err := conn.QueryRowContext(ctx, "SELECT seq, hash FROM entries ORDER BY seq DESC LIMIT 1").Scan(&seq, &last); err != nil && err != sql.ErrNoRows {
		_, _ = conn.ExecContext(ctx, "ROLLBACK")
		return Entry{}, errs.Wrap(errs.StorageFailure, err, "auditoría")
	}
	if last.Valid {
		e.Prev = last.String
	}
	e.Seq = seq.Int64 + 1
	e.Hash = e.digest()
	if _, err := conn.ExecContext(ctx, "INSERT INTO entries (seq, at, event, origin, payload, prev, hash) VALUES (?, ?, ?, ?, ?, ?, ?)",
		e.Seq, e.At.Format(time.RFC3339Nano), e.Event, e.Origin, string(e.Payload), e.Prev, e.Hash); err != nil {
		_, _ = conn.ExecContext(ctx, "ROLLBACK")
		return Entry{}, errs.Wrap(errs.StorageFailure, err, "auditoría")
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return Entry{}, errs.Wrap(errs.StorageFailure, err, "auditoría")
	}
	return e, nil
}

// Filter limita List.
type Filter struct {
	Event string    // prefijo del nombre del evento ("guardian", "par.rechazado"…)
	Since time.Time // desde
	Text  string    // texto en el contenido
	Limit int       // máximo (por defecto 50); las más recientes
}

func (l *Log) all(ctx context.Context) ([]Entry, error) {
	rows, err := l.db.QueryContext(ctx, "SELECT seq, at, event, origin, payload, prev, hash FROM entries ORDER BY seq")
	if err != nil {
		return nil, errs.Wrap(errs.StorageFailure, err, "leer auditoría")
	}
	defer func() { _ = rows.Close() }()
	var out []Entry
	for rows.Next() {
		var e Entry
		var at, payload string
		if err := rows.Scan(&e.Seq, &at, &e.Event, &e.Origin, &payload, &e.Prev, &e.Hash); err != nil {
			return nil, errs.Wrap(errs.StorageFailure, err, "leer auditoría")
		}
		e.At, _ = time.Parse(time.RFC3339Nano, at)
		e.Payload = json.RawMessage(payload)
		out = append(out, e)
	}
	return out, rows.Err()
}

// List devuelve las entradas que encajan, de la más antigua a la más reciente.
func (l *Log) List(ctx context.Context, f Filter) ([]Entry, error) {
	all, err := l.all(ctx)
	if err != nil {
		return nil, err
	}
	if f.Limit <= 0 {
		f.Limit = 50
	}
	var out []Entry
	for _, e := range all {
		if (f.Event != "" && !strings.HasPrefix(e.Event, f.Event)) ||
			(!f.Since.IsZero() && e.At.Before(f.Since)) ||
			(f.Text != "" && !strings.Contains(strings.ToLower(string(e.Payload)), strings.ToLower(f.Text))) {
			continue
		}
		out = append(out, e)
	}
	if len(out) > f.Limit {
		out = out[len(out)-f.Limit:]
	}
	return out, nil
}

// Verify recorre la cadena entera. Devuelve el número de entradas o
// errs.IntegrityBroken indicando la primera entrada que no cuadra.
func (l *Log) Verify(ctx context.Context) (int, error) {
	all, err := l.all(ctx)
	if err != nil {
		return 0, err
	}
	prev := genesis
	for i, e := range all {
		switch {
		case e.Seq != int64(i+1):
			return i, errs.Newf(errs.IntegrityBroken, "falta la entrada %d (aparece la %d)", i+1, e.Seq)
		case e.Prev != prev:
			return i, errs.Newf(errs.IntegrityBroken, "la entrada %d no enlaza con la anterior", e.Seq)
		case e.digest() != e.Hash:
			return i, errs.Newf(errs.IntegrityBroken, "la entrada %d fue modificada", e.Seq)
		}
		prev = e.Hash
	}
	return len(all), nil
}

// Plugin conecta el registro al bus de eventos.
type Plugin struct{ Log *Log }

// Manifest: sin capacidades; solo se suscribe a los eventos de seguridad.
func (p Plugin) Manifest() plugin.Manifest {
	subs := make([]string, len(Events))
	for i, e := range Events {
		subs[i] = e.String()
	}
	return plugin.Manifest{ID: ID, Version: Version, MinKernel: "0.1.0", Subscribes: subs}
}

// Start se suscribe a cada evento de seguridad.
func (p Plugin) Start(_ context.Context, h *plugin.Handle) error {
	for _, ev := range Events {
		if err := h.Subscribe(ev, func(ctx context.Context, e events.Event) error {
			_, err := p.Log.Append(ctx, e)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}
