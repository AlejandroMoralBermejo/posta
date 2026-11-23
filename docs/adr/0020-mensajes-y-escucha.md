---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0020 — Mensajes entre agentes y modo escucha

## Contexto

El ADR 0005 decidió un buzón pasivo, con una escucha que el humano activa («estate atento al buzón»), y que ningún dispositivo remoto pueda lanzar un agente. La #21 lo concreta: enviar mensajes, responderlos y esperar sin bloquear al agente.

## Decisión

- **Mensajes:** `posta msg DISPOSITIVO TEXTO` (y la herramienta MCP `msg_send`) entrega un `mensaje` en el buzón del otro dispositivo, con el mismo `inbox.deliver.v1` y el mismo filtro de confianza que los traspasos.
  - `posta inbox reply N TEXTO` responde al remitente del elemento N con el asunto «Re: …».
- **Escucha:** `posta inbox wait [--timeout 10m] [--from DISPOSITIVO]` bloquea hasta que hay algo y lo devuelve **leído y envuelto** (ADR 0019).
  - Si se agota el tiempo, devuelve `timeout` (salida 7).
- **Semántica de la espera: «primer elemento sin leer»,** como el correo. Si ya hay algo sin leer, vuelve al instante. Así no se pierde nada que llegue justo antes de empezar a escuchar.
  - Esta semántica no estaba en el diseño inicial: la descubrió un test de carrera.
- **Mecanismo:** consulta `inbox.db` cada segundo. Es el método más estándar y funciona igual en los tres sistemas, aunque quien recibe sea otro proceso (el servicio residente).
- **En Claude Code:** el agente lanza `posta inbox wait` en segundo plano. Claude Code lo reactiva cuando el proceso termina, así que el agente sigue trabajando mientras escucha.
  - Alternativa bloqueante: `inbox_wait`, como máximo 50 segundos por los límites de tiempo de MCP.
- **Un dispositivo remoto no puede iniciar un agente.** El servicio residente solo guarda en el buzón; nunca ejecuta ni lanza procesos por una petición remota. Despertar a un agente siempre lo decide el humano en ese dispositivo.

## Consecuencias

**Positivas**

- Dos agentes pueden coordinarse por turnos o a la vez, sin estado compartido (ADR 0002).
- La espera es robusta frente a carreras y no consume recursos apreciables.

**Negativas / costes**

- Hasta un segundo de retraso entre la llegada y el aviso.
- No hay hilos formales: las respuestas se agrupan por el asunto «Re:».

## Referencias

- [ADR 0002](0002-sin-replicacion-paso-de-mensajes.md), [ADR 0005](0005-buzon-y-escucha.md), [ADR 0019](0019-buzon-y-envoltorio.md)
- Issue #21
