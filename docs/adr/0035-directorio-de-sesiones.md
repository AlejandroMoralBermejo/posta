---
status: accepted
date: 2026-11-24
supersedes: null
---

# ADR 0035 — Identidad del equipo y directorio de sesiones

> Enmendada por [ADR 0036](0036-baliza-y-entrega-local.md): ahora sí se entrega entre sesiones del mismo equipo, siempre con `to`.

## Contexto

Prueba real del 24-11: dos sesiones de Claude Code **en el mismo PC** («desktop» y «Harness»).

1. «desktop» se envió un mensaje a **su propio equipo** («pc») y recibió `transport.peer_not_found`. El error no decía que «pc» era él mismo, así que no entendió por qué fallaba.
2. Las sesiones se hablaban **por la terminal de Orca**, por donde no viaja ningún id. La sesión que recibía pedía al usuario que pasara los ids y los mensajes a mano.
3. Al corregirle el equipo, «desktop» envió la respuesta al **portátil**, para una sesión que allí no existía. El portátil la aceptó, y ese mensaje no lo leerá nadie. Parecía que los avisos fallaban.

## Decisión

- **El agente sabe en qué equipo está.** El contexto inicial, en Claude Code y en OpenCode, añade «Este equipo: X (alias …). Tus otros equipos: …» y recuerda que `msg_send` es solo para otros equipos.
- **Escribirse a sí mismo da `transport.self`.** El destino se compara con el nombre, el nombre completo de la red, la IP y el alias propio. El error explica que es el mismo equipo y lista los otros.
  - **No** se entregan mensajes al propio equipo (decisión del usuario): coordinar sesiones de una misma máquina no es el propósito de Posta.
  - La comprobación está en la composición (`aliasNet`), así que la usan igual la CLI y la MCP.
- **Una sesión inexistente se rechaza.** Si un mensaje trae `to` y el equipo que lo recibe no lo resuelve a una de sus sesiones (por id, prefijo de 8 o más caracteres o nombre), responde `session.unknown` con la lista de sus sesiones recientes. Sin `to`, el mensaje sigue llegando a cualquier sesión.
- **Directorio de sesiones:**
  - qué ofrece: `posta sessions [EQUIPO]`, la herramienta MCP `sessions_list` y la petición de red `sessions.list.v1`;
  - qué devuelve por cada sesión: id, nombre, agente, proyecto, última actividad y si está abierta. **Nunca su contenido**;
  - en qué orden y cuántas: las sesiones con actividad en los últimos 7 días, como mucho 20;
  - fuentes: el registro de Claude Code (que da los nombres) y las sesiones de los demás agentes del almacén de memoria;
  - acceso: la petición va detrás del filtro de confianza, así que solo la atienden los dispositivos emparejados;
  - para el guardián es de solo lectura.

## Consecuencias

- Un agente puede pasar de «escríbele a desktop» a `sessions_list(pc)` + `msg_send(to=desktop)` sin intervención humana.
- Los errores llevan la información para corregirse solo: tu equipo y los otros, o las sesiones que hay.
- Un mensaje dirigido ya no puede perderse en silencio. A cambio, una sesión tiene que estar registrada por su hook de inicio para poder recibirlo.
- Los dispositivos emparejados ven los **nombres** de tus sesiones recientes (su título y el proyecto).

## Alternativas descartadas

- **Entregar en el propio equipo:** el usuario lo descartó. El fallo real era que el agente no sabía dónde estaba.
- **Aceptar y avisar en vez de rechazar:** el remitente no se entera, y el mensaje sigue sin destinatario.
- **Descubrir sesiones preguntando a cada agente:** más lento y depende de que el otro agente esté despierto. El directorio lo responde el servicio.

## Referencias

- Issue #100; ADR 0021 (mensajes entre sesiones), ADR 0027 (alias), ADR 0028 (avisos).
