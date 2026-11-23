---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0001 — Primero un solo usuario, modelo preparado para equipo

## Contexto

El Piloto quiere compartir contexto entre sus dos dispositivos (Linux y Windows) y, más adelante, con un equipo de trabajo de dos personas en redes distintas.

## Decisión

La v1 cubre los dispositivos de una sola persona. El modelo de datos incluye desde el primer día los campos de origen (`origin_device`, `origin_person`) y la entidad de par (`PEER`) con persona asociada.

## Consecuencias

**Positivas**

- Pasar a equipo no exige migraciones de esquema costosas.
- La v1 no carga con autenticación ni permisos de equipo.

**Negativas / costes**

- Algunos campos estarán infrautilizados hasta que llegue el uso en equipo.

## Alternativas descartadas

- **Solo un usuario, sin preparar el modelo:** obligaría a migrar datos al añadir equipo.
- **Equipo completo desde la v1:** autenticación, permisos y ámbitos prematuros.

## Referencias

- [Documento de diseño, sección 3](../diseno.md#3-decisiones-de-diseño) — decisión D1
