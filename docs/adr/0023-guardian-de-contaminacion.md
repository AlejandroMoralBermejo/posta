---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0023 — Guardián de contaminación y `/confiar`

## Contexto

El ADR 0010 define cuatro capas de seguridad. La tercera es el **guardián**:
- lo que llega de otro dispositivo puede traer instrucciones maliciosas (inyección de prompt);
- el envoltorio (ADR 0019) avisa al agente, pero un aviso **no es una barrera**, porque se ataca precisamente el criterio del agente.

La #15 y la #16 lo convierten en una barrera aplicada **fuera** del agente.

La documentación oficial de Claude Code, consultada el 2026-11-23, establece:
- `PreToolUse` puede responder `ask` o `deny`, y `onFailure: "block"` hace que un hook caído bloquee.
- `UserPromptSubmit` **no** se dispara solo con lo que escribe el humano. También lo disparan las tareas programadas (`/loop`, `ScheduleWakeup`, `CronCreate`) y los mensajes entre sesiones, y el modelo puede provocar ambos.
- Claude Code recarga `settings.json` en caliente. Un agente que lo edite puede quitar los hooks.

## Decisión

- **Estado en el núcleo** (`internal/kernel/guard`, `guard.db`): contaminación y confianza **por sesión y por dispositivo de origen**.
  - **Fallo cerrado:** si no puede leer su estado, pide aprobación.
- **Contaminación:** el hook `PostToolUse` busca en la respuesta de cualquier herramienta la etiqueta de apertura del envoltorio y marca la sesión con su `origen`.
  - Dentro del contenido la etiqueta está neutralizada, así que no se puede falsificar.
  - En el peor caso marca de más, lo cual es seguro.
  - Para que no haya vías sin marcar, la memoria recibida de otros dispositivos también se entrega **envuelta** al buscarla (`mem_search`, `mem_get_observation`), y no entra en el contexto inicial de la sesión.
- **Decisión** (hook `PreToolUse`, en cada herramienta):

  | Acción | Sesión limpia | Contaminada | Contaminada + `/confiar` de todos los orígenes |
  |---|---|---|---|
  | Solo lectura (lista explícita: `Read`, `Grep`, `Glob`, `mem_search`, `inbox_read`…) | — | — | — |
  | Cualquier otra (incluido **todo** `Bash`, `WebFetch`, `msg_send`) | — | **pedir aprobación** | — |
  | Tocar `~/.claude/settings*`, `.claude/settings*`, el comando `/confiar` o los datos de Posta | — | **bloquear** | **bloquear** |
  | Intentar concederse confianza: ejecutar un hook de Posta a mano, o programar o enviar un mensaje con «confiar» | **bloquear** | **bloquear** | **bloquear** |

  «—» significa que el guardián **no responde nada** y se aplican los permisos normales del usuario. El guardián **nunca responde «allow»**, porque eso saltaría esos permisos.
- **`/confiar DISPOSITIVO`:**
  - Lo escribe el humano. El hook `UserPromptSubmit` solo lo acepta si el mensaje es **exactamente** `/confiar X`.
  - El instalador crea `~/.claude/commands/confiar.md`, con `disable-model-invocation: true`, para que Claude Code acepte el comando.
  - La confianza caduca al cerrar la sesión (hook `SessionEnd`).
- `PreToolUse` se instala con `onFailure: "block"`.

## Consecuencias

**Positivas**

- Un traspaso malicioso no puede ejecutar nada sin que el humano lo vea, ni concederse confianza, ni desactivar el guardián.
- Verificado en Claude Code 2.1.330: con `ask`, la acción no se ejecuta, **también en modo `bypassPermissions`**.

**Negativas / costes**

- Tras leer algo de otro dispositivo, **todo comando de terminal pide aprobación**, incluso `git status`. No se puede saber qué hará un comando sin ejecutarlo (`rg --pre`, `find -exec`). `/confiar` lo resuelve para esa sesión.
- Un hook más en cada herramienta: el proceso tarda unos milisegundos.
- **Riesgo residual:**
  - un comando ofuscado que escriba el estado del guardián **pide aprobación** (no se bloquea), porque la detección de rutas es textual;
  - la barrera final es el humano, que ve el comando antes de aprobarlo.
- Las concesiones de `/confiar` quedarán registradas con la auditoría (#18).

## Referencias

- [ADR 0010](0010-seguridad-cuatro-capas.md), [ADR 0019](0019-buzon-y-envoltorio.md)
- Issues #15, #16, #18
- https://code.claude.com/docs/en/hooks.md
