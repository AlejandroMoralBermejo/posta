---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0004 — Lo recibido es volátil por arranque, con opción de fijar

## Contexto

El Piloto quiere que lo recibido exista mientras el equipo está encendido y desaparezca al apagarlo. En el origen, la memoria propia es permanente hasta que el usuario decida limpiarla. El apagado no es fiable: cortes de luz, cuelgues y reinicios forzados de Windows no ejecutan ninguna limpieza.

## Decisión

Todo lo recibido se guarda con el `boot_id` del arranque en que llegó y su origen, marcado como volátil. Al arrancar, el servicio **purga** lo volátil de arranques anteriores. La acción **fijar** convierte un elemento recibido en memoria permanente.

## Consecuencias

**Positivas**

- Mismo resultado para el usuario que "limpiar al apagar", pero robusto ante apagados bruscos.
- El conocimiento valioso recibido no se pierde si se fija.

**Negativas / costes**

- Si el servicio no arranca, lo volátil persiste hasta el siguiente arranque correcto.

## Alternativas descartadas

- **Limpiar al apagar:** no se ejecuta en apagados bruscos.
- **Recibido siempre permanente:** acumula contexto ajeno indefinidamente.
- **Recibido siempre efímero, sin fijar:** se pierde conocimiento útil.

## Referencias

- [Documento de diseño, sección 3](../diseno.md#3-decisiones-de-diseño) — decisión D4
