# Posta

**Sistema Distribuido de Custodia, Transmisión y Coordinación del Conocimiento Contextual entre Agentes Cognitivos — Posta**

Memoria persistente para agentes de programación que permite **pasar contexto entre dispositivos** (Linux, Windows, macOS) y **coordinar agentes que trabajan a la vez**, sobre Tailscale.

> Implementación propia inspirada en [Engram](https://github.com/Gentleman-Programming/engram) (MIT), no un fork. "Engram" es marca registrada de su autor.

## Documentación

- [Documento de diseño](docs/diseno.md) — fuente de verdad.
- [ADRs](docs/adr/README.md) — decisiones con su porqué.

## Uso

```bash
posta mem save --title "Cómo compilar en Windows" --content "make cross" --type config --topic build/windows
posta mem search windows
posta mem get 1
posta mem context
posta session start --agent claude-code
posta session summary --session <id> --content -   # lee el resumen de stdin
posta mcp                                           # servidor MCP por stdio para agentes
```

Herramientas MCP (mismos nombres que Engram, ADR 0015): `mem_save`, `mem_search`, `mem_get_observation`, `mem_update`, `mem_context`, `mem_session_summary`, `mem_session_start`, `mem_session_end`, `mem_current_project`.

Datos: `POSTA_DATA_DIR`, o por defecto `~/.local/share/posta` (Linux), `~/Library/Application Support/posta` (macOS), `%LOCALAPPDATA%\posta` (Windows). Proyecto: remoto `origin` de git, o `POSTA_PROJECT` / `--project`. Códigos de salida: [docs/errores.md](docs/errores.md).

## Integración con Claude Code

```bash
posta install claudecode --dry-run   # ver qué cambiaría
posta install claudecode             # hooks SessionStart/SessionEnd + servidor MCP (ámbito de usuario)
posta uninstall claudecode
```

- Hooks en `~/.claude/settings.json` (o `$CLAUDE_CONFIG_DIR`), con copia de seguridad `settings.json.posta-backup-<fecha>`. Es idempotente y respeta los hooks ajenos.
- Servidor MCP registrado con `claude mcp add --scope user posta -- <ruta>/posta mcp`.
- Al empezar una sesión, el agente recibe el último resumen y las memorias recientes del proyecto. Un hook que falla nunca interrumpe la sesión: avisa por stderr.

## Migrar desde Engram

```bash
posta import engram --dry-run   # cuenta lo que importaría
posta import engram             # importa (idempotente: repetir no duplica)
```

Lee `~/.engram/engram.db` (o `$ENGRAM_DATA_DIR`, o `--db`) **sin modificarlo**: toma una instantánea de solo lectura (`VACUUM INTO`). Conserva fechas, revisiones, borrados y versiones anteriores. Las relaciones (`mem_judge`) y los prompts se archivan en `<datos>/engram-archive/*.json`.

## Desarrollo

Requisitos: Go 1.26+. Todo se compila con `CGO_ENABLED=0` (sin dependencias de C).

| Comando | Qué hace |
|---|---|
| `make build` | Compila el binario en `dist/` |
| `make test` | Ejecuta los tests |
| `make lint` | `go vet` + `golangci-lint` |
| `make fmt` | Formatea el código |
| `make tidy` | Ordena `go.mod` |
| `make cross` | Compila para linux, windows y darwin (amd64 y arm64) |

En Windows sin `make`, los equivalentes son `go build ./cmd/posta`, `go test ./...` y `go vet ./...`.

## Estructura

```
cmd/posta/               → ejecutable único: servicio, CLI y MCP
internal/kernel/         → núcleo
internal/kernel/ports/   → contratos: storage, transport, agent
plugins/                 → handoff, inbox, peers, tailscale, audit
adapters/claudecode/     → adaptador para Claude Code
docs/                    → diseño y ADRs
```

## Licencia

MIT. Si se copia código de Engram (MIT), se conserva su aviso de copyright junto al código copiado.
