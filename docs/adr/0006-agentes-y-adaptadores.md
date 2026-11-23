---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0006 — Claude Code primero, núcleo independiente del agente

## Contexto

El Piloto usa Claude Code, pero quiere que en el futuro funcione con cualquier agente (Codex, OpenCode, Gemini CLI…), incluso con agentes distintos en cada extremo.

## Decisión

La v1 integra Claude Code. El núcleo solo expone **MCP y CLI**. Todo lo específico de un agente (hooks, escucha en segundo plano, skills) vive en un adaptador (`adapters/claudecode/`). Ningún concepto de un agente concreto entra en el núcleo ni en el formato de red.

## Consecuencias

**Positivas**

- Añadir un agente consiste en escribir un adaptador, sin tocar el núcleo.
- Agentes distintos pueden comunicarse porque el formato es común.

**Negativas / costes**

- Algunas capacidades (guardián vía hooks, escucha) dependen de lo que ofrezca cada agente.

## Alternativas descartadas

- **Acoplar el núcleo a Claude Code:** más rápido al principio, pero cierra la puerta a otros agentes.

## Referencias

- [Documento de diseño, sección 3](../diseno.md#3-decisiones-de-diseño) — decisión D6
