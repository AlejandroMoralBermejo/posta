// Package mcpserver expone los casos de uso de memoria como herramientas
// MCP (transporte stdio). Los nombres de las herramientas coinciden con los
// de Engram (mem_save, mem_search…) para que la migración sea transparente
// para instrucciones y hooks existentes (ADR 0015).
//
// Los errores de una herramienta se devuelven como resultado con IsError y
// un texto que empieza por el código del catálogo ("storage.not_found: …").
package mcpserver

import (
	"context"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/memory"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage"
)

// PreviewRunes es la longitud de las vistas previas de mem_search.
const PreviewRunes = 300

// Observation es la forma pública de una memoria.
type Observation struct {
	ID        int64  `json:"id"`
	Type      string `json:"type"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	Project   string `json:"project"`
	Scope     string `json:"scope"`
	TopicKey  string `json:"topic_key,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	Origin    string `json:"origin"`
	Revision  int    `json:"revision"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	Truncated bool   `json:"truncated,omitempty"`
}

// FromStorage convierte una memoria; con preview>0 recorta el contenido.
func FromStorage(o storage.Observation, preview int) Observation {
	out := Observation{
		ID: o.ID, Type: o.Type, Title: o.Title, Content: o.Content, Project: o.Project, Scope: o.Scope,
		TopicKey: o.TopicKey, SessionID: o.SessionID, Origin: o.Origin, Revision: o.Revision,
		CreatedAt: o.CreatedAt.Format(time.RFC3339), UpdatedAt: o.UpdatedAt.Format(time.RFC3339),
	}
	if r := []rune(o.Content); preview > 0 && len(r) > preview {
		out.Content, out.Truncated = string(r[:preview])+"…", true
	}
	return out
}

func list(os []storage.Observation, preview int) []Observation {
	out := make([]Observation, 0, len(os))
	for _, o := range os {
		out = append(out, FromStorage(o, preview))
	}
	return out
}

// Entradas y salidas de las herramientas.
type (
	SaveIn struct {
		Title     string `json:"title" jsonschema:"título corto y buscable (verbo + qué)"`
		Content   string `json:"content" jsonschema:"contenido: qué, por qué, dónde, aprendido"`
		Type      string `json:"type,omitempty" jsonschema:"tipo libre: decision, bugfix, discovery, architecture, config, pattern, preference…"`
		Project   string `json:"project,omitempty" jsonschema:"proyecto; por defecto el del directorio actual"`
		Scope     string `json:"scope,omitempty" jsonschema:"project (por defecto) o personal"`
		TopicKey  string `json:"topic_key,omitempty" jsonschema:"clave estable de tema: si existe, actualiza esa memoria y guarda la versión anterior"`
		SessionID string `json:"session_id,omitempty" jsonschema:"sesión a la que pertenece"`
	}
	SearchIn struct {
		Query   string `json:"query,omitempty" jsonschema:"palabras a buscar (todas deben aparecer; sin distinguir mayúsculas ni tildes)"`
		Project string `json:"project,omitempty" jsonschema:"proyecto; por defecto el del directorio actual"`
		Type    string `json:"type,omitempty" jsonschema:"filtrar por tipo"`
		Limit   int    `json:"limit,omitempty" jsonschema:"máximo de resultados (por defecto 20, máximo 100)"`
	}
	SearchOut struct {
		Results []Observation `json:"results"`
	}
	GetIn struct {
		ID int64 `json:"id" jsonschema:"id de la memoria"`
	}
	UpdateIn struct {
		ID      int64   `json:"id" jsonschema:"id de la memoria"`
		Title   *string `json:"title,omitempty" jsonschema:"nuevo título"`
		Content *string `json:"content,omitempty" jsonschema:"nuevo contenido"`
		Type    *string `json:"type,omitempty" jsonschema:"nuevo tipo"`
	}
	ContextIn struct {
		Project string `json:"project,omitempty" jsonschema:"proyecto; por defecto el del directorio actual"`
		Limit   int    `json:"limit,omitempty" jsonschema:"memorias recientes (por defecto 10)"`
	}
	ContextOut struct {
		Project   string        `json:"project"`
		Summaries []Observation `json:"session_summaries"`
		Recent    []Observation `json:"recent"`
	}
	SummaryIn struct {
		Content   string `json:"content" jsonschema:"resumen: objetivo, descubrimientos, logros, siguientes pasos, archivos"`
		Project   string `json:"project,omitempty" jsonschema:"proyecto; por defecto el del directorio actual"`
		SessionID string `json:"session_id,omitempty" jsonschema:"sesión que se resume; si está abierta, se cierra"`
	}
	SessionStartIn struct {
		ID      string `json:"id,omitempty" jsonschema:"id de sesión; se genera si falta"`
		Project string `json:"project,omitempty" jsonschema:"proyecto; por defecto el del directorio actual"`
		Agent   string `json:"agent,omitempty" jsonschema:"agente (por ejemplo claude-code)"`
	}
	SessionEndIn struct {
		ID      string `json:"id" jsonschema:"id de sesión"`
		Summary string `json:"summary,omitempty" jsonschema:"resumen breve"`
	}
	SessionOut struct {
		ID        string `json:"id"`
		Project   string `json:"project"`
		Agent     string `json:"agent,omitempty"`
		StartedAt string `json:"started_at"`
		EndedAt   string `json:"ended_at,omitempty"`
	}
	CurrentProjectOut struct {
		Project string `json:"project"`
	}
)

func session(s storage.Session) SessionOut {
	out := SessionOut{ID: s.ID, Project: s.Project, Agent: s.Agent, StartedAt: s.StartedAt.Format(time.RFC3339)}
	if !s.EndedAt.IsZero() {
		out.EndedAt = s.EndedAt.Format(time.RFC3339)
	}
	return out
}

// New crea el servidor MCP. defaultProject se usa cuando una herramienta no
// recibe proyecto.
func New(svc *memory.Service, defaultProject, version string) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "posta", Version: version}, nil)
	proj := func(p string) string {
		if p != "" {
			return p
		}
		return defaultProject
	}

	mcp.AddTool(s, &mcp.Tool{Name: "mem_save", Description: "Guarda una memoria. Con topic_key, actualiza la memoria de ese tema y conserva la versión anterior."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in SaveIn) (*mcp.CallToolResult, Observation, error) {
			o, err := svc.Save(ctx, storage.NewObservation{Title: in.Title, Content: in.Content, Type: in.Type,
				Project: proj(in.Project), Scope: in.Scope, TopicKey: in.TopicKey, SessionID: in.SessionID})
			return nil, FromStorage(o, 0), err
		})
	mcp.AddTool(s, &mcp.Tool{Name: "mem_search", Description: "Busca memorias del proyecto. Devuelve vistas previas; usa mem_get_observation para el contenido completo."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in SearchIn) (*mcp.CallToolResult, SearchOut, error) {
			res, err := svc.Search(ctx, storage.Query{Text: in.Query, Project: proj(in.Project), Type: in.Type, Limit: in.Limit})
			return nil, SearchOut{Results: list(res, PreviewRunes)}, err
		})
	mcp.AddTool(s, &mcp.Tool{Name: "mem_get_observation", Description: "Devuelve una memoria completa por id."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in GetIn) (*mcp.CallToolResult, Observation, error) {
			o, err := svc.Get(ctx, in.ID)
			return nil, FromStorage(o, 0), err
		})
	mcp.AddTool(s, &mcp.Tool{Name: "mem_update", Description: "Actualiza el título, el contenido o el tipo de una memoria por id. Guarda la versión anterior."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in UpdateIn) (*mcp.CallToolResult, Observation, error) {
			o, err := svc.Update(ctx, in.ID, storage.Patch{Title: in.Title, Content: in.Content, Type: in.Type})
			return nil, FromStorage(o, 0), err
		})
	mcp.AddTool(s, &mcp.Tool{Name: "mem_context", Description: "Contexto reciente del proyecto: últimos resúmenes de sesión y memorias recientes."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in ContextIn) (*mcp.CallToolResult, ContextOut, error) {
			p := proj(in.Project)
			c, err := svc.RecentContext(ctx, p, in.Limit)
			return nil, ContextOut{Project: p, Summaries: list(c.Summaries, 0), Recent: list(c.Recent, PreviewRunes)}, err
		})
	mcp.AddTool(s, &mcp.Tool{Name: "mem_session_summary", Description: "Guarda el resumen de la sesión (objetivo, descubrimientos, logros, siguientes pasos, archivos). Si la sesión está abierta, la cierra."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in SummaryIn) (*mcp.CallToolResult, Observation, error) {
			o, err := svc.SessionSummary(ctx, in.SessionID, proj(in.Project), in.Content)
			return nil, FromStorage(o, 0), err
		})
	mcp.AddTool(s, &mcp.Tool{Name: "mem_session_start", Description: "Abre una sesión de trabajo."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in SessionStartIn) (*mcp.CallToolResult, SessionOut, error) {
			sess, err := svc.StartSession(ctx, storage.Session{ID: in.ID, Project: proj(in.Project), Agent: in.Agent})
			return nil, session(sess), err
		})
	mcp.AddTool(s, &mcp.Tool{Name: "mem_session_end", Description: "Cierra una sesión de trabajo."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in SessionEndIn) (*mcp.CallToolResult, SessionOut, error) {
			sess, err := svc.EndSession(ctx, in.ID, in.Summary)
			return nil, session(sess), err
		})
	mcp.AddTool(s, &mcp.Tool{Name: "mem_current_project", Description: "Devuelve el proyecto detectado para esta sesión."},
		func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, CurrentProjectOut, error) {
			if defaultProject == "" {
				return nil, CurrentProjectOut{}, errs.New(errs.Invalid, "no se pudo detectar el proyecto")
			}
			return nil, CurrentProjectOut{Project: defaultProject}, nil
		})
	return s
}

// Tools lista los nombres de las herramientas, en el orden en que se registran.
var Tools = []string{
	"mem_save", "mem_search", "mem_get_observation", "mem_update", "mem_context",
	"mem_session_summary", "mem_session_start", "mem_session_end", "mem_current_project",
}
