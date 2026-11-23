---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0011 — Arquitectura de microkernel

## Contexto

En Engram, la funcionalidad periférica (sincronización) está entretejida en el núcleo y no se puede quitar sin cirugía. El Piloto quiere que el proyecto crezca de forma consistente y que modificar algo sea fácil.

## Decisión

El **núcleo** solo contiene lo esencial: memoria, búsqueda, eventos con versión, registro de plugins, concesión de permisos y guardián de seguridad. Todo lo demás son **plugins**. El núcleo emite eventos (`memoria.guardada.v1`, `sesion.cerrada.v1`…) pero no sabe quién escucha. Las fronteras las imponen el compilador y CI, no la convención.

## Consecuencias

**Positivas**

- Quitar o cambiar un plugin no afecta al núcleo ni a otros plugins.
- Cada pieza se prueba de forma aislada.

**Negativas / costes**

- Diseñar contratos y eventos requiere más disciplina al principio.
- La comunicación por eventos es más indirecta que una llamada directa.

## Alternativas descartadas

- **Monolito por capas:** tiende a acoplar funcionalidades, como en Engram.
- **Fronteras solo por convención:** fallan con el tiempo (ejemplo en Turing: `incident.module.ts` importa infraestructura de `alerts`).

## Referencias

- [Documento de diseño, sección 3](../diseno.md#3-decisiones-de-diseño) — decisión D11
