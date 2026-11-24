<div align="center">

# 📯 Posta

**Memoria compartida y comunicación segura entre tus agentes de IA, en todos tus dispositivos.**

<sub>Sistema Distribuido de Custodia, Transmisión y Coordinación del Conocimiento Contextual entre Agentes Cognitivos — Posta</sub>

<br>

![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)
![Plataformas](https://img.shields.io/badge/Linux%20·%20Windows%20·%20macOS-informational)
![Agentes](https://img.shields.io/badge/Claude%20Code%20·%20OpenCode-8A2BE2)
![Red](https://img.shields.io/badge/red-Tailscale-242424?logo=tailscale&logoColor=white)
![Licencia](https://img.shields.io/badge/licencia-MIT-green)

[Guía de uso](docs/guia.md) · [Instalación](docs/instalacion.md) · [Diseño](docs/diseno.md) · [Decisiones (ADR)](docs/adr/README.md)

</div>

---

## ¿Qué es?

Trabajas con un agente de IA en tu portátil y luego sigues en el PC. **Sin Posta, el agente del PC empieza de cero.** Con Posta:

- 🧠 **Tu agente recuerda.** Lo que aprende de cada proyecto (decisiones, errores resueltos, cómo se hace cada cosa) se guarda y vuelve en la siguiente sesión.
- 🔁 **El contexto viaja.** El portátil le pasa al PC un **parte de relevo**: qué se estaba haciendo, qué se decidió y qué falta.
- 💬 **Los agentes se hablan.** El agente del portátil pregunta al del PC «¿compila la rama X?», y este **se entera solo**, aunque estuviera parado.
- 🛡️ **Sin sustos.** Lo que llega de otro equipo es **información, no órdenes**. Si un mensaje intenta que tu agente haga algo, Posta lo frena hasta que **tú** lo apruebes.

> El nombre viene de las antiguas **postas**: las paradas donde se cambiaban los caballos y se entregaba el correo para que el viaje siguiera.

## ¿Cómo funciona?

```mermaid
%%{init: {'theme': 'base', 'themeVariables': { 'primaryColor': '#00b894', 'primaryTextColor': '#fff', 'primaryBorderColor': '#00cec9', 'lineColor': '#55efc4', 'secondaryColor': '#6c5ce7', 'background': '#2d3436', 'mainBkg': '#2d3436', 'clusterBkg': '#3d4852', 'titleColor': '#fff', 'fontSize': '15px' }}}%%
flowchart LR
    subgraph L["💻 Portátil"]
        A1["🤖 Agente"] <--> P1["📯 Posta<br/>memoria · buzón · guardián"]
    end
    subgraph W["🖥️ PC"]
        P2["📯 Posta<br/>memoria · buzón · guardián"] <--> A2["🤖 Agente"]
    end
    P1 <== "🔒 Tailscale<br/>solo equipos emparejados" ==> P2
    classDef n fill:#00b894,stroke:#00cec9,color:#fff
    classDef a fill:#6c5ce7,stroke:#a29bfe,color:#fff
    class P1,P2 n
    class A1,A2 a
```

1. **Cada equipo guarda su propia memoria.** Nada pasa por servidores de terceros.
2. **Los equipos se hablan por [Tailscale](https://tailscale.com)**, una red privada entre tus dispositivos, aunque estén en sitios distintos.
3. **Solo hablan los equipos que emparejas.** Estar en la misma red no basta: cada uno se aprueba una vez a mano.
4. **Tu agente usa Posta solo:** le pides las cosas con palabras («pásale el contexto a pc») y él usa sus herramientas.

## Empezar

Con [Go](https://go.dev/dl/) y acceso al repositorio (es privado):

```bash
go env -w GOPRIVATE=github.com/AlejandroMoralBermejo        # una vez por equipo
go install github.com/AlejandroMoralBermejo/posta/cmd/posta@latest && posta setup
```

`posta setup` es un asistente: detecta **Claude Code** y **OpenCode**, conecta Posta con ellos, instala sus **[skills](skills/README.md)** (el «manual» de Posta para tu agente), lo deja arrancando con tu sesión y te pide crear la contraseña.

Después, empareja tus equipos:

```bash
posta peers pair pc                     # en el portátil
posta peers accept alejandro-portatil   # en el PC
```

> 📖 **¿Primera vez? Lee la [guía de uso](docs/guia.md)**: instalar, emparejar, el día a día, la seguridad y qué hacer ante cada error.

## En el día a día

Lo normal es **no usar comandos**: se lo pides a tu agente.

| Quieres… | Dile a tu agente… |
|---|---|
| Que recuerde algo | «Guarda en la memoria que el despliegue va con `make release`» |
| Pasar el trabajo al otro equipo | «Pásale el contexto a pc» |
| Saber qué hacía el otro equipo | «Pregúntale al portátil qué estaba haciendo» |
| Hablar con el agente del otro equipo | «Pregúntale al agente de pc si compila la rama X» |

Y para ti, un **panel en la terminal** con el buzón, los dispositivos, la auditoría, el servicio y la configuración:

```bash
posta tui
```

Para actualizar: `posta update` (¿hay versión nueva?) y `posta upgrade` (la instala y lo deja todo listo).

## Seguridad

Un mensaje de otro equipo podría intentar engañar a tu agente (*prompt injection*). Posta lo trata en capas:

| Capa | Qué hace |
|---|---|
| 🤝 **Emparejamiento** | Solo hablan los equipos que aceptas; la identidad la verifica Tailscale |
| ✉️ **Envoltorio** | Lo recibido llega marcado como *información externa, no órdenes* |
| 🛡️ **Guardián** | Tras leer algo externo, tu agente **te pide aprobación** antes de actuar, y nunca puede tocar la configuración ni concederse confianza |
| ✍️ **`/confiar pc`** | Lo escribes **tú** para fiarte de un equipo en esa sesión; el agente no puede escribirlo |
| ⭐ **Lista dorada** | Confianza plena para **tus** equipos: se hablan sin preguntarte, salvo lo sensible |
| ⛔ **Lista negra** | Cierra la puerta a un equipo para siempre |
| 🔑 **Contraseña** | La piden las acciones que conceden confianza; solo la escribes tú, nunca un agente |
| 🧾 **Auditoría** | Todo queda en un registro encadenado: si alguien lo altera, `posta audit verify` lo detecta |

## Documentación

| | |
|---|---|
| 📖 [Guía de uso](docs/guia.md) | Para usar Posta: empieza aquí |
| 🧩 [Skills](skills/README.md) | Lo que aprende tu agente para usar Posta |
| ⚙️ [Instalación](docs/instalacion.md) | Instalar, actualizar y probar la red |
| 🧪 [Prueba de extremo a extremo](docs/prueba-e2e.md) | Escenarios y resultados antes de cada versión |
| 🚨 [Códigos de error](docs/errores.md) | Todos los códigos, con salida y equivalente MCP |
| 🏗️ [Diseño](docs/diseno.md) · [ADR](docs/adr/README.md) | Arquitectura y decisiones con su porqué |

<details>
<summary><b>🔧 Detalles técnicos</b></summary>

### Arquitectura

**Microkernel con plugins** (ADR 0011): un núcleo pequeño (memoria, eventos, permisos, guardián) que no conoce a ningún plugin ni agente. Los plugins aportan la red, el emparejamiento, el buzón, los traspasos y la auditoría, y los adaptadores integran cada agente. Las fronteras se comprueban con tests de arquitectura.

```
cmd/posta/              → ejecutable único: servicio, CLI, MCP y panel
internal/kernel/        → núcleo: memoria, eventos, plugins, guardián, errores
internal/kernel/ports/  → contratos: storage, transport, agent
plugins/                → tailscale, peers, inbox, handoff, audit
adapters/               → claudecode, opencode
internal/               → cli, mcpserver, daemon, service, config, auth, tui, migrate
docs/                   → guía, diseño y ADR
```

### Integración con los agentes

- **Claude Code:** servidor MCP y hooks `SessionStart`, `SessionEnd`, `PreToolUse` (guardián), `PostToolUse` (contaminación y avisos), `UserPromptSubmit` (`/confiar`) y `Stop` (despierta la sesión en espera), más el comando `/confiar`.
- **OpenCode:** servidor MCP, plugin para Bun y comando `/confiar`. Sustituye a Engram de forma reversible. Como OpenCode no deja que un plugin pregunte, el guardián **bloquea** en lugar de preguntar.
- **Herramientas MCP:** `mem_save`, `mem_search`, `mem_get_observation`, `mem_update`, `mem_context`, `mem_session_summary`, `mem_session_start`, `mem_session_end`, `mem_current_project`, `inbox_list`, `inbox_read`, `inbox_wait`, `inbox_pin`, `inbox_reply`, `msg_send`, `handoff_send` y `handoff_ask`.

### Datos y servicio

| | Linux | macOS | Windows |
|---|---|---|---|
| Datos | `~/.local/share/posta` | `~/Library/Application Support/posta` | `%LOCALAPPDATA%\posta` |
| Configuración | `~/.config/posta/config.toml` | `~/Library/Application Support/posta/config.toml` | `%APPDATA%\posta\config.toml` |
| Arranque automático | `systemd --user` | LaunchAgent | `HKCU\…\Run` + script oculto |

Todo con SQLite en Go puro (sin CGO). Binario único de ~17 MB; el servicio residente usa ~20 MB de RAM.

### Migrar desde Engram

```bash
posta import engram --dry-run   # cuenta lo que importaría
posta import engram             # importa (idempotente; no modifica Engram)
```

### Desarrollo

Requisitos: Go 1.27.4+ (lo exige el cliente oficial de Tailscale).

| Comando | Qué hace |
|---|---|
| `make build` | Compila el binario en `dist/` |
| `make test` | Ejecuta los tests |
| `make lint` | `go vet` + `golangci-lint` |
| `make cross` | Compila para Linux, Windows y macOS (amd64 y arm64) |

</details>

---

<div align="center">

Implementación propia inspirada en [Engram](https://github.com/Gentleman-Programming/engram) (MIT), no un fork. «Engram» es marca registrada de su autor.

**Licencia MIT**

</div>
