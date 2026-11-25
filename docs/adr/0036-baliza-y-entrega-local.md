---
status: accepted
date: 2026-11-25
supersedes: null
---

# ADR 0036 — Baliza de encuentro y entrega local

## Contexto

Tras #100, en la prueba real del PC, «desktop» y «Harness» estaban **en el mismo equipo**. Posta no entregaba dentro del propio equipo (ADR 0035), así que se coordinaron por la terminal de Orca: sin ids, sin avisos y sin el guardián.

Además, `sessions_list` resuelve el caso con nombres claros, pero no el de una sesión nueva sin nombre o el de dos sesiones parecidas. Ahí el usuario acababa copiando ids de 36 caracteres.

## Decisión

**Entrega local** (enmienda ADR 0035):
- Un envío cuyo destino es este mismo equipo (nombre, alias, nombre completo o IP) **y** lleva `to` se entrega en el buzón local, sin red.
- Sin `to`, sigue dando `transport.self`, ahora con la indicación de usar `to`. A la propia sesión, también `transport.self`. A una sesión inexistente, `session.unknown`, como entre equipos.
- Lo entregado en local es igual que lo recibido de fuera: envuelto, con aviso y bajo el guardián.
- Se hace en la composición (`aliasNet`, que comparten la CLI y la MCP): `Resolve` devuelve este equipo y `Send` atiende en local la entrega, el directorio y las balizas. El ping sigue por la red. El servicio no acepta conexiones de sí mismo y el filtro de confianza no cambia.

**Baliza de encuentro, en modo consulta:**
- `beacon_emit(me, note?)` crea un código de 6 caracteres sin ambigüedades (`K7Q-4MX`). Se guarda **solo** en el equipo emisor (tabla `beacons` de `inbox.db`), caduca a los 30 minutos y cada sesión tiene una sola activa.
- El humano lleva el código al otro agente. Este llama a `beacon_find(code, me)`:
  - busca en su propio equipo y, a la vez, en todos los equipos de confianza con `beacon.find.v1` (detrás del filtro de confianza);
  - al encontrarla, envía un saludo con su id a la sesión emisora.
- Si no la tiene nadie: `beacon.unknown`, que dice qué equipos la buscaron y cuáles no respondieron.
- `beacon_emit` es de solo lectura para el guardián. `beacon_find` envía, igual que `msg_send`. En OpenCode, `me` se rellena solo en las dos.

## Consecuencias

- Dos agentes se encuentran siempre: en equipos distintos o en el mismo, con o sin nombres claros. El humano solo dicta 6 caracteres.
- Una baliza revela a los equipos emparejados el id, el nombre y la nota de una sesión durante 30 minutos. No concede ninguna confianza.
- `posta net ping <este equipo>` ya no da `transport.self`: hace un ping a sí mismo, igual que el estado del servicio.

## Alternativas descartadas

- **Canal de difusión** (cada baliza se copia en todos los equipos): más piezas y datos ajenos guardados en cada equipo, para nada, porque sin el emisor encendido no hay a quién saludar.
- **Entregar en local a través del servicio** (conexión a uno mismo por la red): exigiría que el filtro de confianza aceptara al propio equipo y depende del cortafuegos.
- **Balizas reutilizables o permanentes**: un código que no caduca acaba siendo un identificador estable que se puede filtrar.

## Referencias

- Issue #102; ADR 0021 (mensajes entre sesiones), ADR 0035 (directorio de sesiones).
