---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0008 — Transporte P2P sobre el Tailscale del sistema

## Contexto

Los dispositivos están en redes distintas y deben encontrarse, conectarse de forma cifrada y saber quién envía cada cosa. El Piloto prefiere P2P y propone Tailscale.

## Decisión

El servicio escucha en la IP Tailscale de la máquina e identifica al remitente con la LocalAPI de Tailscale (`WhoIs`). Requisito: Tailscale instalado y con sesión iniciada en cada dispositivo. El transporte queda detrás de un puerto (`transport`).

## Consecuencias

**Positivas**

- Tailscale resuelve descubrimiento, NAT, cifrado WireGuard e identidad no suplantable.
- No aparecen dispositivos duplicados en la red ni hacen falta claves extra.

**Negativas / costes**

- Dependencia del servicio de coordinación de Tailscale (alternativa autoalojada: Headscale).
- Ambos extremos deben estar encendidos para comunicarse (reintentos en #25).
- Pendiente de verificar `WhoIs` desde Go en Windows y macOS (#12).

## Alternativas descartadas

- **Servidor central propio o "buzón" en la nube:** infraestructura que mantener.
- **Git como transporte:** no es en tiempo real y deja el contenido en el remoto.
- **`tsnet` integrado:** cada máquina aparece dos veces en la red y requiere clave propia (queda como adaptador futuro, #29).

## Referencias

- [Documento de diseño, sección 3](../diseno.md#3-decisiones-de-diseño) — decisión D8
