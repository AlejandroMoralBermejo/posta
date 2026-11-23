---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0010 — Seguridad en cuatro capas frente a inyección de instrucciones

## Contexto

Lo que llega por el buzón entra en el contexto del agente, y con la escucha activada el agente reacciona solo. La inyección de instrucciones ataca precisamente el criterio del modelo, así que "el agente pregunta antes" no es una barrera fiable.

## Decisión

1. **Quién escribe:** emparejamiento explícito y lista de confianza sobre la identidad de Tailscale.
2. **Cómo llega:** todo lo recibido se presenta envuelto como información externa con su origen, nunca como órdenes.
3. **Guardián de contaminación (propiedad del núcleo):** al recibir contenido remoto, la sesión queda contaminada y un hook `PreToolUse` exige aprobación humana para cualquier acción que no sea de solo lectura. Excepción: `/confiar <dispositivo>`, activable **solo** desde el prompt real del humano (hook `UserPromptSubmit`), por sesión y por dispositivo; el guardián impide que el agente toque el estado de confianza.
4. **Auditoría:** registro de cada recepción y de las acciones que provocó.

## Consecuencias

**Positivas**

- El segundo factor lo impone el código: un agente engañado no puede actuar sin aprobación.
- Trazabilidad completa de lo ocurrido.

**Negativas / costes**

- Más aprobaciones manuales mientras se trabaja con contenido remoto.

## Alternativas descartadas

- **Confiar en que el agente pregunte:** se puede engañar al modelo.
- **Aceptar a cualquier dispositivo de la red Tailscale:** cualquiera podría escribir al agente.
- **Aprobación solo para acciones destructivas:** una edición maliciosa podría colarse.

## Referencias

- [Documento de diseño, sección 3](../diseno.md#3-decisiones-de-diseño) — decisión D10
