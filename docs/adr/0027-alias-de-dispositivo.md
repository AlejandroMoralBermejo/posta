---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0027 — Alias de dispositivo

## Contexto

Los dispositivos se identifican por su nombre de Tailscale, verificado con WhoIs ([ADR 0008](0008-transporte-tailscale.md), [ADR 0017](0017-protocolo-de-emparejamiento.md)), por ejemplo `alejandro-portatil`. El Piloto quiere elegir un nombre corto con el que le vean sus pares. Riesgo: un alias que suplantara a otro dispositivo haría que `posta send pc` llegase al equipo equivocado.

## Decisión

- **`identidad.alias`** en `config.toml`: minúsculas, dígitos y guiones, de 1 a 32 caracteres.
- **El alias viaja:**
  - en `pair_request` y `pair_accept`, y en su respuesta;
  - en `peers.alias.v1`, detrás del filtro de confianza, que se envía a todos los pares de confianza al cambiar el alias (`config set identidad.alias`).
- **Quien lo recibe lo guarda junto al id verificado.** Nunca sustituye al nombre real: se muestra como `pc (sobremesa)`.
- **Antisuplantación:** un alias se ignora si no es válido, si coincide con el nombre de **cualquier** dispositivo de la red (también el propio) o con el nombre o alias de otro par, o si no se puede comprobar.
- **Resolución:** los comandos que envían a un dispositivo aceptan el alias de un par de confianza. **El nombre real en la red tiene siempre prioridad**: solo si no existe se busca como alias.

## Consecuencias

**Positivas**

- `posta msg sobremesa …` o `posta peers accept lap` funcionan sin escribir el nombre largo de Tailscale.

**Negativas / costes**

- **Se asigna por orden de llegada:** si dos pares piden el mismo alias, solo lo obtiene el primero; el otro queda sin alias.
- Un par que no estaba en línea al cambiar el alias no se entera hasta el siguiente emparejamiento o anuncio.

## Referencias

- [ADR 0026](0026-configuracion.md)
- Issue #76
