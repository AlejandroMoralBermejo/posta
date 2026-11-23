# Posta

**Sistema Distribuido de Custodia, Transmisión y Coordinación del Conocimiento Contextual entre Agentes Cognitivos — Posta**

Memoria persistente para agentes de programación que permite **pasar contexto entre dispositivos** (Linux, Windows, macOS) y **coordinar agentes que trabajan a la vez**, sobre Tailscale.

> Implementación propia inspirada en [Engram](https://github.com/Gentleman-Programming/engram) (MIT), no un fork. "Engram" es marca registrada de su autor.

## Documentación

- [Documento de diseño](docs/diseno.md) — fuente de verdad.
- [ADRs](docs/adr/README.md) — decisiones con su porqué.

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
