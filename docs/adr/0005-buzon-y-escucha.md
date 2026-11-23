---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0005 — Buzón pasivo con escucha activada por el humano

## Contexto

Los agentes de programación funcionan por turnos y no escuchan mientras están inactivos. Hay que decidir cómo se enteran de que ha llegado algo.

## Decisión

Por defecto lo recibido espera en un **buzón pasivo**. El humano activa la **escucha**: el agente lanza en segundo plano un comando bloqueante `inbox wait` que termina al llegar algo, y Claude Code reactiva al agente cuando ese proceso termina. Alternativa de respaldo: herramienta MCP bloqueante con tiempo límite.

## Consecuencias

**Positivas**

- Ningún dispositivo remoto despierta a un agente por su cuenta.
- El agente sigue trabajando mientras escucha.

**Negativas / costes**

- La escucha depende de que el agente soporte procesos en segundo plano (Claude Code sí; otros agentes, por verificar).
- La herramienta MCP bloqueante congela al agente y tiene límites de tiempo.

## Alternativas descartadas

- **Aviso automático en cualquier sesión abierta:** menos control humano.
- **Lanzar agentes automáticamente desde el servicio:** riesgo alto; se pospone hasta tener permisos finos (#26).

## Referencias

- [Documento de diseño, sección 3](../diseno.md#3-decisiones-de-diseño) — decisión D5
