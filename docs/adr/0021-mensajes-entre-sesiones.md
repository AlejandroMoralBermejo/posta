---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0021 — Mensajes dirigidos a sesiones de agente

## Contexto

Hasta ahora un mensaje iba a un **dispositivo**. Con varias sesiones de Claude abiertas a la vez en el mismo equipo, todas veían lo mismo.

El Piloto definió el flujo:
1. Él indica al agente la sesión de destino por su **nombre** («avisa a la sesión *Engram compartido entre dispositivos* de Windows…»).
2. Los agentes intercambian sus **ids internos**.
3. A partir de ahí se dirigen por id.

También pidió **filtrar** el buzón por destinatario, por origen y por texto.

## Decisión

- **Id del agente = id interno de la sesión de Claude Code.** Es único, y el agente lo recibe al empezar: el contexto inicial dice «Tu id de agente (sesión): …».
- **Cada mensaje lleva** `from_session` (id de quien envía) y `to` (nombre de la sesión de destino o su id).
  - Sin `to`, el mensaje es para cualquier sesión del dispositivo, como antes.
- **Nombre de una sesión:** lo resuelve el **adaptador de Claude Code**.
  - El hook de inicio guarda en `claudecode.db` la relación sesión → registro de conversación.
  - El nombre se lee del registro: el puesto por el usuario (`custom-title`) gana sobre el generado (`ai-title`).
  - El buzón solo recibe una función «nombre de esta sesión», así que el núcleo y el buzón no saben nada de Claude.
- **Filtros** (`posta inbox` / `inbox wait` / MCP `inbox_list` / `inbox_wait`):
  - `--me ID`: lo dirigido a esa sesión, por id, por **id abreviado de 8 o más caracteres** (como en git) o por su nombre actual.
  - `--from`: dispositivo o sesión de origen.
  - `--text`: contiene un texto.
- **Respuestas:** `posta inbox reply N` (y la herramienta MCP `inbox_reply`) responde **al id** de la sesión que escribió.
  - Si no se indica `--me`, Posta lo **deduce**: si el mensaje original iba a una sesión de este dispositivo (por id o por nombre), usa el id de esa sesión. Esto se añadió en la #62 tras la prueba real: el agente de Windows respondió sin `--me`.
- **Migración:** `inbox.db` añade las columnas nuevas si faltan, sin perder datos.

## Consecuencias

**Positivas**

- Varias conversaciones simultáneas por dispositivo, sin mezclarse.
- El primer contacto es humano: el nombre que ve el Piloto. Después todo funciona por id, aunque la sesión cambie de nombre.

**Negativas / costes**

- **Solo las sesiones que han pasado por el hook de inicio tienen nombre resoluble.** Una sesión abierta antes de instalar esta versión debe reiniciarse, o hacer `/clear` o reanudar.
- **El formato de `custom-title` no está verificado:** no había ninguna sesión renombrada en esta máquina. El de `ai-title`, sí.
- Si dos sesiones del mismo dispositivo se llaman igual, un mensaje dirigido por nombre llega a ambas. Por eso, después del primer contacto, se usa el id.

## Referencias

- [ADR 0006](0006-agentes-y-adaptadores.md), [ADR 0020](0020-mensajes-y-escucha.md)
- Issue #60
