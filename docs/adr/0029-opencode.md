---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0029 — Integración con OpenCode

## Contexto

El Piloto usa OpenCode 1.17.15, todavía con Engram. La API de plugins de esa versión, verificada en su código fuente y probada en vivo, difiere de los hooks de Claude Code en cuatro puntos:

- **Un plugin no puede pedir aprobación al humano.** `permission.ask` está declarado, pero nunca se invoca. Un plugin solo puede **bloquear**, lanzando un error en `tool.execute.before`.
- **Los subagentes crean sesiones hijas** (`parentID`) con su propio `sessionID`.
- **Lo que un plugin añade al prompt de sistema no llega al modelo.** Comprobado en vivo: el modelo no ve el texto ni al principio ni al final. El mensaje del usuario (`chat.message`) sí se puede modificar.
- `command.execute.before` ve el comando que escribe el humano (`/confiar`). Los subagentes no pasan por ahí.

## Decisión

- **`adapters/opencode`** y **`posta install opencode`**:
  - añade el MCP `posta` en `opencode.json`;
  - crea el plugin `plugins/posta.ts` y el comando `commands/confiar.md`;
  - **sustituye a Engram de forma reversible**: `mcp.engram.enabled = false` y su plugin pasa a `engram.ts.desactivado-por-posta`;
  - hace copia de seguridad, es idempotente y no toca un `opencode.json` con comentarios.
- **El plugin solo traduce eventos.** Todo lo hace `posta hook opencode <evento>`.
- **Guardián común:** la clasificación pasa al núcleo (`guard.Policy`), y cada agente declara sus herramientas. En OpenCode:
  - lo que en Claude Code sería «pedir aprobación» **se bloquea con el motivo**, y `/confiar DISPOSITIVO` lo levanta para la sesión;
  - **fallo cerrado**: si Posta no responde o no da un «allow» explícito, se bloquea. Si no puede revisar la salida de una herramienta, la descarta;
  - las **sesiones hijas usan la sesión raíz**: heredan su contaminación y su confianza;
  - las rutas protegidas incluyen `opencode.json`, `plugins/` y `/confiar` (también desde Claude Code), y en el sentido inverso.
- **Contexto y avisos en el mensaje del usuario**, entre `[Posta]` y `[/Posta]`: el contexto de la sesión en el primero, y los avisos del buzón y la respuesta de `/confiar` en los siguientes. Los avisos también se añaden a la salida de las herramientas.
- **`me` automático:** el plugin rellena `me` con el id de la sesión en `posta_msg_send`, `posta_inbox_reply` y `posta_handoff_send`. En `inbox_list` e `inbox_wait`, `me` es un filtro y no se toca.
- **Despertar en espera:** con `session.idle`, el plugin lanza el vigilante (`hook opencode wait`). Si llega algo, envía el aviso a la sesión con `client.session.prompt`. El vigilante termina si muere su proceso padre.
- **Diagnóstico:** `POSTA_PLUGIN_LOG=/ruta` registra los eventos del plugin.

## Consecuencias

**Positivas**

- Claude Code y OpenCode comparten memoria, buzón, guardián y auditoría.
- Verificado en vivo: el contexto llega, y tras leer un mensaje el `bash` de escritura queda bloqueado y auditado.

**Negativas / costes**

- En OpenCode, tras recibir contenido externo, toda acción de escritura se **bloquea** (no se pregunta) hasta que escribas `/confiar`.
- El bloque `[Posta]` aparece en el historial como parte del mensaje del usuario.
- **Sin verificar en vivo:** el despertar con `client.session.prompt` en la interfaz interactiva.
- La primera ejecución tras reinstalar el plugin puede tardar, porque OpenCode lo recompila.

## Referencias

- [ADR 0023](0023-guardian-de-contaminacion.md), [ADR 0028](0028-avisos-del-buzon.md)
- Issue #81
