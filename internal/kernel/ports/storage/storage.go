// Package storage define el puerto de almacenamiento de memorias y sesiones
// (ADR 0007). No depende de ninguna tecnología concreta: las
// implementaciones (SQLite, la falsa en memoria) pasan la misma batería de
// conformidad (storagetest).
package storage

import (
	"context"
	"strings"
	"time"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
)

// Ámbitos de una memoria.
const (
	ScopeProject  = "project"
	ScopePersonal = "personal"
)

// OriginLocal es el origen de las memorias creadas en este dispositivo.
const OriginLocal = "local"

// Límites de búsqueda.
const (
	DefaultLimit = 20
	MaxLimit     = 100
)

// Session es un periodo de trabajo de un agente.
type Session struct {
	ID        string
	Project   string
	Agent     string
	StartedAt time.Time
	EndedAt   time.Time // cero mientras la sesión está abierta
	Summary   string
}

// NewObservation son los datos para guardar una memoria.
type NewObservation struct {
	SessionID string // opcional; si se indica, la sesión debe existir
	Type      string // por defecto "note"
	Title     string // obligatorio
	Content   string // obligatorio
	Project   string // obligatorio
	Scope     string // ScopeProject (por defecto) o ScopePersonal
	TopicKey  string // si no está vacío, actualiza la memoria del mismo tema
	Origin    string // OriginLocal (por defecto) o el id del par que la envió
	Person    string // persona de origen (modelo preparado para equipo, ADR 0001)
	BootID    string // arranque en el que se recibió (obligatorio si Volatile)
	Volatile  bool   // recibida: se purga en un arranque posterior (ADR 0004)
}

// Observation es una memoria guardada.
type Observation struct {
	ID        int64
	SessionID string
	Type      string
	Title     string
	Content   string
	Project   string
	Scope     string
	TopicKey  string
	Origin    string
	Person    string
	BootID    string
	Volatile  bool
	Pinned    bool
	Revision  int // empieza en 1; cada actualización por tema la incrementa
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Revision es una versión anterior de una memoria actualizada por tema.
type Revision struct {
	Revision int
	Title    string
	Content  string
	At       time.Time // cuándo se escribió esa versión
}

// Patch son los cambios de Update. Un campo nil no se toca.
type Patch struct {
	Title   *string
	Content *string
	Type    *string
}

// Query filtra una búsqueda. Text se divide en palabras y cada palabra debe
// aparecer en el título o el contenido (sin distinguir mayúsculas ni
// tildes). Text vacío lista las más recientes.
type Query struct {
	Text    string
	Project string
	Type    string
	Limit   int // por defecto DefaultLimit, máximo MaxLimit
}

// Storage es el contrato de almacenamiento.
//
// Reglas comunes (comprobadas por storagetest):
//   - Los resultados de Search se ordenan por UpdatedAt descendente y, a
//     igualdad, por ID descendente. No incluyen memorias borradas.
//   - La clave de tema es (Project, Scope, Origin, TopicKey): una memoria
//     recibida de otro dispositivo nunca sobrescribe una local.
//   - Los errores llevan códigos de errs (storage.*).
type Storage interface {
	StartSession(ctx context.Context, s Session) error
	EndSession(ctx context.Context, id, summary string) error
	Session(ctx context.Context, id string) (Session, error)

	Save(ctx context.Context, in NewObservation) (Observation, error)
	Get(ctx context.Context, id int64) (Observation, error)
	// Update cambia una memoria por id. Si cambia el título o el contenido,
	// guarda la versión anterior en el historial e incrementa Revision.
	Update(ctx context.Context, id int64, p Patch) (Observation, error)
	Revisions(ctx context.Context, id int64) ([]Revision, error)
	Delete(ctx context.Context, id int64) error
	Search(ctx context.Context, q Query) ([]Observation, error)

	// RenameProject reasigna todas las memorias y sesiones de un proyecto a
	// otro (si el destino existe, se fusionan) y devuelve cuántas memorias movió.
	RenameProject(ctx context.Context, from, to string) (int, error)

	// Pin convierte una memoria recibida en permanente.
	Pin(ctx context.Context, id int64) error
	// PurgeVolatile borra las memorias volátiles no fijadas de arranques
	// distintos de currentBoot y devuelve cuántas borró.
	PurgeVolatile(ctx context.Context, currentBoot string) (int, error)

	Close() error
}

// ImportedObservation es una memoria que viene de otro sistema con su
// historia: fechas originales, revisión, borrado y versiones anteriores.
type ImportedObservation struct {
	Key         string // clave estable en el sistema de origen (idempotencia)
	Observation Observation
	DeletedAt   time.Time // cero si no está borrada
	Revisions   []Revision
}

// Importer es una capacidad opcional de un almacenamiento: importar datos
// históricos sin pasar por el reloj ni por el upsert por tema. Ambas
// operaciones son idempotentes y devuelven false si el dato ya existía.
type Importer interface {
	ImportSession(ctx context.Context, s Session) (bool, error)
	ImportObservation(ctx context.Context, in ImportedObservation) (bool, error)
}

// Normalize valida y completa los valores por defecto de una memoria nueva.
// Las implementaciones la usan para comportarse igual.
func Normalize(in NewObservation) (NewObservation, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.Project = strings.TrimSpace(in.Project)
	in.TopicKey = strings.TrimSpace(in.TopicKey)
	if in.Type == "" {
		in.Type = "note"
	}
	if in.Scope == "" {
		in.Scope = ScopeProject
	}
	if in.Origin == "" {
		in.Origin = OriginLocal
	}
	switch {
	case in.Title == "":
		return in, errs.New(errs.StorageInvalid, "falta el título")
	case strings.TrimSpace(in.Content) == "":
		return in, errs.New(errs.StorageInvalid, "falta el contenido")
	case in.Project == "":
		return in, errs.New(errs.StorageInvalid, "falta el proyecto")
	case in.Scope != ScopeProject && in.Scope != ScopePersonal:
		return in, errs.Newf(errs.StorageInvalid, "ámbito %q no válido", in.Scope)
	case in.Volatile && in.BootID == "":
		return in, errs.New(errs.StorageInvalid, "una memoria volátil necesita boot_id")
	}
	return in, nil
}

// ApplyPatch valida un Patch y devuelve la memoria resultante y si cambió el
// texto (título o contenido). Las implementaciones la usan para comportarse igual.
func ApplyPatch(o Observation, p Patch) (Observation, bool, error) {
	if p.Title == nil && p.Content == nil && p.Type == nil {
		return o, false, errs.New(errs.StorageInvalid, "no hay cambios")
	}
	textChanged := false
	if p.Title != nil {
		t := strings.TrimSpace(*p.Title)
		if t == "" {
			return o, false, errs.New(errs.StorageInvalid, "falta el título")
		}
		textChanged = textChanged || t != o.Title
		o.Title = t
	}
	if p.Content != nil {
		if strings.TrimSpace(*p.Content) == "" {
			return o, false, errs.New(errs.StorageInvalid, "falta el contenido")
		}
		textChanged = textChanged || *p.Content != o.Content
		o.Content = *p.Content
	}
	if p.Type != nil && *p.Type != "" {
		o.Type = *p.Type
	}
	return o, textChanged, nil
}

// ValidateRename comprueba los nombres de RenameProject.
func ValidateRename(from, to string) error {
	if strings.TrimSpace(from) == "" || strings.TrimSpace(to) == "" {
		return errs.New(errs.StorageInvalid, "faltan los nombres de proyecto")
	}
	if from == to {
		return errs.New(errs.StorageInvalid, "el proyecto de origen y el de destino son el mismo")
	}
	return nil
}

// NormalizeQuery aplica los límites por defecto.
func NormalizeQuery(q Query) Query {
	if q.Limit <= 0 {
		q.Limit = DefaultLimit
	}
	if q.Limit > MaxLimit {
		q.Limit = MaxLimit
	}
	return q
}

// Words divide el texto de búsqueda en palabras.
func Words(text string) []string { return strings.Fields(text) }
