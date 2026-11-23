---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0028 — Avisos del buzón al agente

## Contexto

Hasta ahora el agente solo se enteraba de un mensaje si estaba escuchando (`inbox wait`) o si el humano se lo decía. El Piloto pidió que el agente se entere solo, también cuando está parado esperando.

La documentación de Claude Code (hooks.md, consultada el 2026-11-23) ofrece:
- `additionalContext` en `PostToolUse` y `UserPromptSubmit`: llega mientras el agente trabaja o cuando el humano escribe.
- **`asyncRewake`**: un hook en segundo plano que, al salir con código 2, *«despierta a Claude inmediatamente incluso con la sesión inactiva»*. Su stderr le llega como recordatorio del sistema.

Se descartaron dos alternativas:
- los *channels*, en vista previa y que exigen arrancar con un flag;
- el socket interno de mensajería entre sesiones, cuyo formato no está documentado.

## Decisión

- **Mientras trabaja** (`PostToolUse`) y **cuando el humano escribe** (`UserPromptSubmit`): si hay elementos nuevos para la sesión, se añade un aviso.
  - Para la sesión significa dirigidos a ella por id o nombre, o a cualquiera del dispositivo.
  - Se avisa una sola vez de cada elemento: el último avisado se guarda por sesión en `claudecode.db`.
- **Con la sesión en espera:** el hook **`Stop`** se instala con `async` y `asyncRewake`, y vigila el buzón hasta una hora.
  - Si llega algo, sale con código 2 y el aviso: Claude despierta.
  - Cada turno lo vuelve a armar, y un vigilante nuevo sustituye al anterior (archivo de relevo por sesión).
  - `SessionEnd` lo detiene.
- **El aviso solo lleva metadatos** (número, tipo y dispositivo), **nunca el contenido**:
  - no contamina la sesión y no abre una vía de inyección;
  - el contenido solo se entrega envuelto al leerlo, y entonces actúa el guardián (ADR 0023).
- `POSTA_NOTIFY_WAIT` y `POSTA_NOTIFY_POLL` ajustan la espera y el sondeo (para los tests).

## Consecuencias

**Positivas**

- El Piloto ya no tiene que decirle al agente que mire el buzón.

**Negativas / costes**

- Pasada la hora sin mensajes, el vigilante termina. Lo que llegue después se avisa en el siguiente turno, no al instante.
- Un proceso ligero por sesión en espera, que sondea cada 2 s.
- **No se ha probado en vivo** que `asyncRewake` despierte a una sesión interactiva inactiva: está documentado, pero falta la prueba real (`claude -p` mata los hooks asíncronos).
- OpenCode necesitará su propio mecanismo (plugin, evento `session.idle`).

## Referencias

- [ADR 0019](0019-buzon-y-envoltorio.md), [ADR 0021](0021-mensajes-entre-sesiones.md), [ADR 0023](0023-guardian-de-contaminacion.md)
- https://code.claude.com/docs/en/hooks.md
