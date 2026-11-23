---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0015 — SDK oficial de MCP y herramientas compatibles con Engram

## Contexto

Posta expone su memoria a los agentes por MCP (stdio) y por una CLI (#10). Hay que elegir:
- la librería MCP para Go;
- los nombres de las herramientas;
- dónde vive la lógica que comparten MCP y CLI.

La auditoría del uso real de Engram en esta máquina (de abril a noviembre de 2026, 700 sesiones de Claude Code) contó estas llamadas por herramienta:

| Herramienta | Llamadas |
|---|---|
| `mem_save` | 1534 |
| `mem_search` | 616 |
| `mem_get_observation` | 428 |
| `mem_session_summary` | 115 |
| `mem_judge_many` | 48 |
| `mem_context` | 41 |
| `mem_update` | 22 |
| `mem_judge` | 7 |
| `mem_current_project` | 2 |

Las otras 14 herramientas de Engram no se usaron nunca.

## Decisión

- **SDK:** `github.com/modelcontextprotocol/go-sdk` (oficial, v1.8.0). Engram usa `mark3labs/mcp-go`.
- **Nombres:** los mismos que en Engram para las herramientas usadas:
  - `mem_save`
  - `mem_search` (devuelve vistas previas de 300 caracteres)
  - `mem_get_observation`
  - `mem_update`
  - `mem_context`
  - `mem_session_summary`
  - `mem_current_project`
  - `mem_session_start` y `mem_session_end` (para los hooks)

  Las instrucciones existentes (CLAUDE.md, skills, protocolos de Codex y OpenCode) siguen funcionando sin cambios al migrar.
- **Una sola lógica:** los casos de uso viven en `internal/kernel/memory`, que también publica los eventos del núcleo. `internal/mcpserver` e `internal/cli` son capas finas sobre ellos.
- **Errores de herramienta:** resultado con `isError` y un texto que empieza por el código del catálogo (`storage.not_found: …`). Los errores de protocolo siguen JSON-RPC.
- **Proyecto:**
  - Por defecto se usa el nombre del remoto `origin` de git en minúsculas; si no hay, la carpeta raíz del repositorio; si no, la carpeta actual. Es la misma convención que Engram, para que las memorias migradas sigan asociadas.
  - `POSTA_PROJECT` y `--project` lo sustituyen.

## Consecuencias

**Positivas**

- La migración desde Engram no exige reescribir instrucciones.
- El SDK oficial trae transportes en memoria, que permiten probar el servidor con un cliente MCP real en los tests.

**Negativas / costes**

- `mem_judge` y `mem_judge_many` (55 llamadas) quedan fuera por ahora. Gestionar las relaciones entre memorias se decide en la migración.
- Si Engram y Posta están instalados a la vez, ambos ofrecen `mem_*`. Claude Code los distingue por servidor (`mcp__posta__…` frente a `mcp__plugin_engram_engram__…`), pero conviene no tener los dos activos.

## Alternativas descartadas

- **`mark3labs/mcp-go`:** funciona, pero no es el SDK oficial.
- **Nombres propios** (`posta_save`…): obligarían a cambiar todos los protocolos y skills existentes.

## Referencias

- Issue #10
- Auditoría de uso de Engram (memoria de Engram: `migration/engram-usage-audit`)
