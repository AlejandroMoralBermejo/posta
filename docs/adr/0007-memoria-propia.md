---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0007 — Memoria propia y ligera, inspirada en Engram (no fork)

## Contexto

Engram tiene unas 85.000 líneas de Go (sin tests). Su sincronización está entretejida en la ruta de escritura del núcleo: cada escritura llama a `enqueueSyncMutationTx`, y `store.go` la menciona unas 1.800 veces. De Engram solo necesitamos lo sencillo: sesiones, memorias, búsqueda FTS5 y actualización por tema. Además, "Engram" es marca registrada.

## Decisión

Implementamos un **almacenamiento propio** en SQLite + FTS5 detrás de un puerto (`storage`). Engram se usa como manual de referencia (MIT); si se copia alguna pieza, se conserva su aviso de copyright.

## Consecuencias

**Positivas**

- Código pequeño (estimado en 1.500–3.000 líneas) y bajo nuestro control.
- Sin la complejidad de sincronización que descartamos en el ADR 0002.
- Un adaptador de Engram sigue siendo posible en el futuro (#31).

**Negativas / costes**

- Hay que escribir y probar el almacenamiento nosotros.
- Hay que redescubrir casos límite que Engram ya resolvió (escrituras en Windows, accesos concurrentes).

## Alternativas descartadas

- **Fork con limpieza:** extraer la sincronización es cirugía en el núcleo; obliga a renombrar.
- **Usar Engram instalado como dependencia:** obliga a instalarlo en cada dispositivo y depender de sus cambios.

## Referencias

- [Documento de diseño, sección 3](../diseno.md#3-decisiones-de-diseño) — decisión D7
