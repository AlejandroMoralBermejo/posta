// Package guard es el guardián de contaminación (capa 3 de seguridad,
// ADR 0010). Es propiedad del núcleo: ningún plugin puede desactivarlo.
//
// Una sesión de agente queda CONTAMINADA cuando recibe contenido de otro
// dispositivo. Mientras lo está, toda acción que no sea de solo lectura
// exige aprobación humana, salvo que el humano haya confiado (/confiar) en
// TODOS los orígenes de la contaminación para esa sesión. La confianza solo
// la concede el humano (el adaptador del agente la captura de su prompt
// real); el agente nunca puede concedérsela.
//
// Fallo cerrado: si el guardián no puede decidir, la respuesta es «pedir
// aprobación», nunca «permitir».
package guard

import (
	"context"
	"database/sql"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite" // driver "sqlite"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
)

// Decision es lo que el guardián responde a una acción.
type Decision string

const (
	Allow Decision = "allow" // permitir
	Ask   Decision = "ask"   // pedir aprobación al humano
	Deny  Decision = "deny"  // bloquear siempre
)

// Action describe lo que el agente quiere hacer. La clasifica el adaptador
// del agente (qué herramientas son de solo lectura depende del agente).
type Action struct {
	Tool             string // nombre de la herramienta, para el motivo
	ReadOnly         bool   // no modifica nada ni envía nada fuera
	TrustCommand     bool   // intenta conceder confianza (p. ej. `posta guard trust`): SIEMPRE bloqueado
	ProtectedTarget  bool   // toca el estado del guardián o la configuración de hooks
	ProtectedSummary string // qué protegido toca (para el motivo)
}

// Verdict es la decisión con su motivo.
type Verdict struct {
	Decision Decision
	Reason   string
	Origins  []string // orígenes de la contaminación sin confianza
}

// Guard mantiene el estado de contaminación y confianza por sesión.
type Guard struct {
	db       *sql.DB
	now      func() time.Time
	approval bool
}

// SetApproval activa o desactiva pedir aprobación en sesiones contaminadas
// (configuración seguridad.pedir_aprobacion). Lo protegido y la
// autoconfianza siguen bloqueados siempre: no dependen de esto.
func (g *Guard) SetApproval(on bool) { g.approval = on }

// Open abre (o crea) el estado del guardián (guard.db).
func Open(path string, now func() time.Time) (*Guard, error) {
	if now == nil {
		now = time.Now
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, errs.Wrap(errs.StorageFailure, err, "abrir "+path)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`
CREATE TABLE IF NOT EXISTS taints (session TEXT NOT NULL, origin TEXT NOT NULL, at INTEGER NOT NULL, PRIMARY KEY (session, origin));
CREATE TABLE IF NOT EXISTS trusts (session TEXT NOT NULL, origin TEXT NOT NULL, at INTEGER NOT NULL, PRIMARY KEY (session, origin));`); err != nil {
		_ = db.Close()
		return nil, errs.Wrap(errs.StorageFailure, err, "esquema del guardián")
	}
	return &Guard{db: db, now: now, approval: true}, nil
}

// Close cierra el estado.
func (g *Guard) Close() error { return g.db.Close() }

func norm(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func (g *Guard) mark(ctx context.Context, table, session, origin string) error {
	session, origin = strings.TrimSpace(session), norm(origin)
	if session == "" || origin == "" {
		return errs.New(errs.Invalid, "faltan la sesión o el origen")
	}
	if _, err := g.db.ExecContext(ctx, "INSERT OR IGNORE INTO "+table+" (session, origin, at) VALUES (?, ?, ?)",
		session, origin, g.now().UnixNano()); err != nil {
		return errs.Wrap(errs.StorageFailure, err, "guardar el estado del guardián")
	}
	return nil
}

// Taint marca la sesión como contaminada por contenido de origin.
func (g *Guard) Taint(ctx context.Context, session, origin string) error {
	return g.mark(ctx, "taints", session, origin)
}

// Trust registra que el HUMANO confía en origin para esta sesión. Solo debe
// llamarlo el adaptador al capturar el prompt real del humano.
func (g *Guard) Trust(ctx context.Context, session, origin string) error {
	return g.mark(ctx, "trusts", session, origin)
}

// Clear olvida la sesión (al cerrarla: la confianza caduca con ella).
func (g *Guard) Clear(ctx context.Context, session string) error {
	for _, t := range []string{"taints", "trusts"} {
		if _, err := g.db.ExecContext(ctx, "DELETE FROM "+t+" WHERE session = ?", session); err != nil {
			return errs.Wrap(errs.StorageFailure, err, "limpiar el guardián")
		}
	}
	return nil
}

func (g *Guard) origins(ctx context.Context, table, session string) (map[string]bool, error) {
	rows, err := g.db.QueryContext(ctx, "SELECT origin FROM "+table+" WHERE session = ?", session)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var o string
		if err := rows.Scan(&o); err != nil {
			return nil, err
		}
		out[o] = true
	}
	return out, rows.Err()
}

// Status devuelve los orígenes de contaminación y de confianza de la sesión.
func (g *Guard) Status(ctx context.Context, session string) (tainted, trusted []string, err error) {
	t, err := g.origins(ctx, "taints", session)
	if err != nil {
		return nil, nil, errs.Wrap(errs.StorageFailure, err, "leer el guardián")
	}
	tr, err := g.origins(ctx, "trusts", session)
	if err != nil {
		return nil, nil, errs.Wrap(errs.StorageFailure, err, "leer el guardián")
	}
	return keys(t), keys(tr), nil
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Decide evalúa una acción. Nunca devuelve Allow si no puede leer el
// estado (fallo cerrado).
func (g *Guard) Decide(ctx context.Context, session string, a Action) Verdict {
	if a.TrustCommand {
		return Verdict{Decision: Deny, Reason: "solo el humano puede conceder confianza (/confiar en su propio mensaje)"}
	}
	tainted, trusted, err := g.Status(ctx, session)
	if err != nil {
		return Verdict{Decision: Ask, Reason: "el guardián no pudo leer su estado; por seguridad se pide aprobación"}
	}
	if len(tainted) == 0 {
		return Verdict{Decision: Allow}
	}
	if a.ProtectedTarget {
		return Verdict{Decision: Deny, Reason: "la sesión tiene contenido de otro dispositivo; no puede tocar " + a.ProtectedSummary}
	}
	if a.ReadOnly {
		return Verdict{Decision: Allow}
	}
	if !g.approval {
		return Verdict{Decision: Allow, Reason: "aprobación desactivada en la configuración (seguridad.pedir_aprobacion)"}
	}
	ok := map[string]bool{}
	for _, t := range trusted {
		ok[t] = true
	}
	var pending []string
	for _, o := range tainted {
		if !ok[o] {
			pending = append(pending, o)
		}
	}
	if len(pending) == 0 {
		return Verdict{Decision: Allow, Reason: "confianza concedida por el humano a " + strings.Join(tainted, ", ")}
	}
	return Verdict{Decision: Ask, Origins: pending,
		Reason: "Posta: esta sesión ha recibido contenido de " + strings.Join(pending, ", ") +
			" (información externa). Aprueba solo si esta acción es lo que TÚ quieres. Para confiar en ese dispositivo en esta sesión: /confiar " + pending[0]}
}
