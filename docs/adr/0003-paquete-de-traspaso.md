---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0003 — La unidad de contexto es el paquete de traspaso

## Contexto

Hay que decidir qué viaja entre dispositivos. El agente receptor necesita ponerse al día rápido para seguir con el trabajo.

## Decisión

Lo que viaja es un **paquete de traspaso** redactado por el agente de origen: objetivo, estado actual, decisiones, siguientes pasos, archivos relevantes y referencias a memorias de apoyo. Modos secundarios: sesión completa y memorias filtradas.

## Consecuencias

**Positivas**

- El receptor se pone al día leyendo un documento, no cien memorias.
- Encaja con el formato de resumen de sesión que ya usa Engram (objetivo, descubrimientos, logros, siguientes pasos, archivos).

**Negativas / costes**

- Redactar el paquete consume tiempo y tokens del agente de origen.

## Alternativas descartadas

- **Sesión completa como modo principal:** arrastra ruido.
- **Solo memorias filtradas:** alguien tiene que decidir el filtro.

## Referencias

- [Documento de diseño, sección 3](../diseno.md#3-decisiones-de-diseño) — decisión D3
