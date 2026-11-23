---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0009 — Un servicio residente por dispositivo

## Contexto

El buzón pasivo necesita que alguien escuche aunque no haya ninguna sesión de agente abierta. Varias sesiones en la misma máquina no deben competir por el nodo de red.

## Decisión

Cada dispositivo ejecuta **un servicio de usuario** que arranca con el sistema: es el nodo de red, recibe en el buzón, responde a solicitudes de contexto con el último traspaso guardado **sin despertar a ningún agente** y purga lo volátil al arrancar. Los agentes hablan con él por MCP. Arranque: `systemd --user` (Linux), Programador de tareas al iniciar sesión (Windows), LaunchAgent de `launchd` (macOS).

## Consecuencias

**Positivas**

- El buzón funciona sin agentes abiertos.
- Un único nodo por máquina.
- La purga al arrancar encaja de forma natural.

**Negativas / costes**

- Hay que instalar y mantener un servicio en tres sistemas operativos.
- macOS bloquea binarios sin firmar descargados (Gatekeeper); en v1 se instala desde código o Homebrew.

## Alternativas descartadas

- **Nodo de red solo mientras haya sesión abierta:** el buzón pasivo pierde su sentido.

## Referencias

- [Documento de diseño, sección 3](../diseno.md#3-decisiones-de-diseño) — decisión D9
