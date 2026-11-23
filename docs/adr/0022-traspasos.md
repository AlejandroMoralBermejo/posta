---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0022 — Traspasos: enviar y pedir contexto

## Contexto

El ADR 0003 eligió como unidad de contexto el **paquete de traspaso**, el «parte de relevo». El ADR 0009 pidió que el servicio residente responda a las solicitudes **sin despertar a ningún agente**. La #19 lo concreta.

## Decisión

- **Enviar** (`posta send DISPOSITIVO`, MCP `handoff_send`):
  - Es una entrega al buzón de tipo `traspaso` (ADR 0019): mismo filtro de confianza, mismo envoltorio y memoria volátil buscable en destino.
  - Sin `--content`, se envía **el último resumen de sesión propio** del proyecto.
  - Admite `--to` y `--me` (ADR 0021).
- **Pedir** (`posta ask DISPOSITIVO`, MCP `handoff_ask`): petición `handoff.request.v1` con `{v, project, mode, query, limit}`, detrás del filtro de confianza.
  - Responde el **servicio residente** del otro equipo con un paquete `{v, project, mode, items}`.
  - Modos:
    - `resumen` (por defecto): el último resumen de sesión.
    - `memorias`: hasta 20 memorias que encajen con `--query`.
  - Solo comparte **memoria propia** (origen local, no volátil). **Nunca reenvía lo que le llegó de terceros.**
  - Quien pregunta guarda el paquete en su buzón como traspaso y lo muestra envuelto.
- **Versionado:** el paquete lleva `v` (versión 1). Una versión distinta se rechaza con `invalid_input`.
- **Idempotencia:** cada entrega lleva `msg_id` aleatorio. Un reintento con el mismo `msg_id` del mismo remitente devuelve lo ya guardado, sin duplicar el buzón ni la memoria.

## Consecuencias

**Positivas**

- El caso de uso original: «programo en Linux, sigo en Windows» con `posta send pc`, o desde Windows `posta ask portatil`.
- Pedir contexto no requiere que haya ningún agente abierto en el otro equipo.

**Negativas / costes**

- El contexto pedido es el último **resumen de sesión**: si el agente de origen no lo guardó, hay poco que compartir. El modo `memorias` cubre ese caso.
- No hay «sesión completa» como modo aparte. El resumen más las memorias cubren el caso con menos ruido (ADR 0003).

## Referencias

- [ADR 0003](0003-paquete-de-traspaso.md), [ADR 0009](0009-servicio-residente.md), [ADR 0019](0019-buzon-y-envoltorio.md), [ADR 0021](0021-mensajes-entre-sesiones.md)
- Issue #19
