---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0017 — Protocolo de emparejamiento

## Contexto

El ADR 0010 exige emparejamiento explícito (capa 1). La red Tailscale del Piloto incluye dispositivos de otro usuario: el VPS compartido de un compañero. El Piloto decidió (pregunta 16) que **todos** los dispositivos se aprueben a mano, también los suyos. La issue #13 proponía un código de un solo uso.

## Decisión

- **Sin código de verificación.** En Bluetooth el código confirma que hablas con el aparato correcto. Aquí eso ya lo garantiza la red: `WhoIs` no se puede suplantar (ADR 0016).
- **Flujo:**
  1. En A: `posta peers pair B`. A envía `peers.pair_request.v1`. Si B lo recibe, **A confía en B**: la intención es suya.
  2. B guarda a A como **pendiente**. En B: `posta peers accept A`, y B confía en A.
  3. B avisa a A con `peers.pair_accept.v1`. Si A no está escuchando, repetir `pair` en A completa el emparejamiento, porque B responde «ya confío en ti».
- **Clave:** el **id estable del nodo**, no el nombre, que puede cambiar.
- **Filtro en el servidor:**
  - Sin confianza solo pasan `net.ping.v1` y las peticiones de emparejamiento. Lo demás se rechaza con `peer.not_trusted`.
  - Un `pair_accept` que no se pidió no concede nada.
- **Límites y efectos:**
  - Como máximo **20 solicitudes pendientes** (`peer.too_many_requests`), para que nadie pueda llenar la lista.
  - **Revocar** surte efecto en la siguiente petición.
  - Los eventos `par.emparejado.v1` y `par.revocado.v1` entran en el catálogo del núcleo: la confianza es seguridad, y la seguridad es del núcleo.
- **Estado:** en `peers.db` (SQLite, permisos 0600), separado de la memoria. SQLite gestiona la concurrencia entre `posta net serve` y la CLI.

## Consecuencias

**Positivas**

- Un paso por dispositivo, sin códigos que copiar.
- Un dispositivo de otro usuario puede pedir emparejamiento, pero no hace nada más hasta que el Piloto lo acepta.

**Negativas / costes**

- Mientras no exista el servicio residente (#14), el aviso de aceptación solo llega si el otro dispositivo tiene `posta net serve` en marcha. Si no, hay que repetir `pair`.

## Alternativas descartadas

- **Código de un solo uso:** no añade seguridad sobre una identidad que ya no se puede suplantar, y obliga a copiar códigos entre máquinas.
- **Confianza automática para los dispositivos del mismo usuario de Tailscale:** la descartó el Piloto (pregunta 16).

## Referencias

- [ADR 0010](0010-seguridad-cuatro-capas.md), [ADR 0016](0016-protocolo-de-red.md)
- Issue #13
