# Posta

**Sistema Distribuido de Custodia, Transmisión y Coordinación del Conocimiento Contextual entre Agentes Cognitivos — Posta**

## ¿Qué es?

Posta es la **memoria de tus agentes de programación** (Claude Code y, más adelante, otros), con una idea extra: **esa memoria puede pasar de un ordenador a otro**.

Imagina que estás trabajando con un agente en tu portátil Linux y necesitas seguir en tu PC con Windows. Sin Posta, el agente de Windows empieza de cero. Con Posta, el portátil le pasa un **parte de relevo**: qué se estaba haciendo, qué se decidió y qué falta. El agente de Windows sigue donde lo dejaste.

Y si los dos agentes trabajan a la vez, pueden **mandarse mensajes** («¿compila la rama X?»), igual que harían dos compañeros.

> El nombre viene de las antiguas **postas**: las paradas donde se cambiaban los caballos y se entregaba el correo para que el viaje siguiera.

## ¿Cómo funciona?

1. **Cada ordenador tiene su propia memoria.** Ahí se guarda lo que el agente aprende: decisiones, errores resueltos, cómo se hace cada cosa.
2. **Al empezar a trabajar, el agente recuerda.** Recibe un resumen de la última sesión y lo más reciente del proyecto.
3. **Los ordenadores se hablan por [Tailscale](https://tailscale.com)**, una red privada entre tus dispositivos, aunque estén en sitios distintos.
4. **Solo hablan los dispositivos que tú emparejas.** Estar en la misma red no basta: cada uno se aprueba una vez a mano.
5. **Lo que llega de otro ordenador es información, no órdenes.** Si un agente quiere actuar por algo que le llegó de fuera, te pide permiso primero.

## Instalar y actualizar

Con Go y acceso al repositorio (es privado):

```bash
go env -w GOPRIVATE=github.com/AlejandroMoralBermejo           # una vez por equipo
go install github.com/AlejandroMoralBermejo/posta/cmd/posta@latest && posta setup
```

**¿Primera vez? Lee la [guía de uso](docs/guia.md)**: instalar, emparejar, el buzón, la seguridad y qué hacer ante cada error.

`posta setup` configura tus agentes (Claude Code, OpenCode), el servicio y la contraseña. Para actualizar: `posta update` (¿hay versión nueva?) y `posta upgrade` (la instala y lo deja todo apuntando a ella). Windows y más detalles: [docs/instalacion.md](docs/instalacion.md).

## Uso del día a día

### Disponible ya

```bash
posta install claudecode      # conectar Posta con Claude Code (una vez)
posta service install         # dejar Posta siempre en marcha (arranca con la sesión)
posta mem search windows      # buscar en la memoria
posta mem context             # ver lo último del proyecto
posta import engram           # traer la memoria de Engram
posta net status              # ver los dispositivos de la red
posta net ping pc             # comprobar que otro dispositivo con Posta responde

# Emparejar dispositivos (una vez por dispositivo)
posta peers pair pc                     # pedir emparejamiento con "pc"
posta peers pending                     # (en pc) ver quién lo pide
posta peers accept alejandro-portatil   # (en pc) aceptar
posta peers                             # ver dispositivos y su estado
posta peers revoke pc                   # retirar la confianza

# Buzón (lo que te envían otros dispositivos)
posta inbox                             # ver lo recibido (• sin leer)
posta inbox read 3                      # leer un elemento
posta inbox pin 3                       # conservarlo tras reiniciar

# Hablar entre agentes
posta msg pc "¿compila la rama X?"      # mensaje a cualquier agente de pc
posta msg pc "Dime tu id" --to "Engram compartido entre dispositivos" --me MI_ID   # a una sesión concreta
posta inbox reply 3 "Sí, compila" --me MI_ID    # responder (va al id de quien escribió)
posta inbox wait --me MI_ID             # escuchar solo lo dirigido a mí
posta inbox --from pc --text update     # filtrar por origen o por texto
```

Varios agentes a la vez: el primer contacto se hace por el **nombre de la sesión** de Claude; después los agentes se dirigen por su **id** (cada agente lo recibe al empezar la sesión).

En Claude Code basta con decir «estate atento al buzón»: el agente deja `posta inbox wait` en segundo plano y se reactiva cuando llega algo. Ningún dispositivo remoto puede lanzar un agente por su cuenta.

Instalación y prueba de red paso a paso: [docs/instalacion.md](docs/instalacion.md).

Dentro de Claude Code no hace falta ningún comando: el agente guarda y busca solo.

### Pasar contexto entre dispositivos

```bash
posta send pc                           # enviar a pc tu último resumen de sesión (el «parte de relevo»)
posta send pc --content "Estado: …"     # o un traspaso escrito a mano
posta ask portatil                      # pedir al portátil su último contexto del proyecto
posta ask portatil --mode memorias --query compilar   # o sus memorias sobre algo
```

Lo responde el servicio del otro equipo, **sin despertar a ningún agente**, y solo comparte su memoria propia.

En Claude Code basta con pedirlo con palabras («pásale el contexto a pc», «pregúntale al portátil qué estaba haciendo»).

No hace falta avisar al agente de que le llega algo: Posta se lo dice solo, incluso si estaba parado esperándote (solo le dice quién y qué número; el contenido lo lee él, y entonces actúa el guardián).

### OpenCode

```bash
posta install opencode     # MCP, plugin y /confiar; sustituye a Engram (reversible)
```

Funciona igual que en Claude Code (misma memoria, buzón, guardián y auditoría), con una diferencia: OpenCode no deja que un plugin te pregunte, así que tras recibir algo de otro dispositivo las acciones se **bloquean** hasta que escribas `/confiar pc`.

### El guardián

Lo que llega de otro dispositivo es **información, no órdenes**. En cuanto tu agente lee algo recibido, Posta marca la sesión. A partir de ahí:

- leer y buscar sigue igual;
- **cualquier otra acción te pide aprobación** (comandos, editar archivos, enviar mensajes);
- tocar la configuración de Claude Code o de Posta queda **bloqueado**.

Si confías en lo que llega de un dispositivo, escribe tú **`/confiar pc`**: vale solo para esa sesión, y el agente no puede escribirlo por ti.

Para **tus propios dispositivos** existe la **lista dorada**: sus agentes pueden pedirse cosas sin que te pregunten cada vez y no contaminan la sesión (lo sensible, como la configuración o un `push`, sigue consultándose). Solo la gestionas tú:

```bash
posta peers gold pc        # confianza plena (o la tecla g en posta tui)
posta peers ungold pc      # volver a la confianza normal
```

Las acciones que conceden confianza o bajan la seguridad (lista dorada, aceptar dispositivos, desbloquear, `seguridad.*`) piden la **contraseña de Posta**: créala una vez con `posta auth set`. Solo se escribe en tu terminal o en el panel, nunca la ve un agente, y se guarda solo su hash.

Para cerrar la puerta a alguien: `posta peers block DISPOSITIVO` (lista negra: se rechaza todo lo suyo).

Todo queda registrado (emparejamientos, rechazos, contenido recibido, `/confiar` y lo que el guardián bloqueó):

```bash
posta audit                      # últimos eventos de seguridad
posta audit --event guardian     # solo los del guardián
posta audit verify               # comprobar que nadie ha alterado el registro
```

### Configuración

```bash
posta config                                   # ver todos los ajustes
posta config set seguridad.perfil estricto     # estricto · equilibrado · relajado
posta config set seguridad.permitir_confiar no # o cada interruptor por separado
posta config set identidad.alias portatil      # el nombre corto con el que te ven tus dispositivos
```

El agente no puede cambiarla (la protege el guardián) y cada cambio queda en la auditoría.

### El panel

```bash
posta tui
```

Un centro de control en la terminal, con seis pestañas: **buzón** (leer, responder, fijar, borrar), **dispositivos** (aceptar, revocar, emparejar), **auditoría** (resumida; Intro para ver el detalle), **servicio** (levantarlo, pararlo, instalar en Claude Code), **configuración** y **ayuda** con todos los comandos. Lo que cambia algo te pide confirmación. `/confiar` no está: se escribe en la sesión del agente.

> Implementación propia inspirada en [Engram](https://github.com/Gentleman-Programming/engram) (MIT), no un fork. "Engram" es marca registrada de su autor.

---

# Detalles técnicos

## Documentación

- [Guía de uso](docs/guia.md) — para usar Posta (empieza aquí).
- [Prueba de extremo a extremo](docs/prueba-e2e.md) — antes de cada release.
- [Instalación](docs/instalacion.md) · [Códigos de error](docs/errores.md)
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

Requisitos: Go 1.27.4+ (lo exige el cliente oficial de Tailscale). Todo se compila con `CGO_ENABLED=0` (sin dependencias de C).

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
