---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0025 — Panel de terminal (TUI) de solo lectura

## Contexto

Para ver el buzón, los dispositivos y la auditoría hacían falta varios comandos. La #28 pedía una vista unificada y dejaba abierta la elección entre una TUI y un panel web local. Su condición era no ofrecer vías que eludan el guardián.

## Decisión

- **TUI con Bubble Tea v2** (`charm.land/bubbletea/v2`) y Lip Gloss v2: `posta tui`.
  - **Frente a un panel web:** no abre ningún puerto, ni siquiera en localhost, que sería otra superficie de ataque y otro origen que proteger.
  - No necesita navegador y funciona igual en Linux, Windows y macOS.
  - Es la opción estándar en Go.
- **Pestañas:**
  - buzón, con los no leídos y el detalle de cada elemento;
  - dispositivos, con su estado de confianza;
  - auditoría, con las más recientes primero y el estado de la cadena: **⚠ si `verify` falla**.
- Se recarga cada 3 s.
- **Solo lectura:**
  - no acepta emparejamientos, no responde ni marca como leído (el detalle usa `Get`, no `Read`);
  - **no concede confianza**: no hay ninguna vía alternativa a `/confiar` ni al guardián;
  - las acciones siguen en la CLI.
- **Texto remoto saneado:** se eliminan los caracteres de control y los bidireccionales de todo lo que viene de otro dispositivo. Así un mensaje no puede inyectar secuencias de escape en el terminal (borrar la pantalla, cambiar el título).
- **Lee los almacenes locales directamente**, como la CLI. La #28 mencionaba un socket del servicio residente, pero el servicio no expone una API local, y crearla solo para leer añadiría superficie sin ganar nada.

## Consecuencias

**Positivas**

- Una vista del estado de seguridad y del buzón sin coste ni riesgo nuevo.
- Los tests prueban el modelo (`Update`/`View`) sin terminal, y la CLI comprueba que sale dejando el terminal limpio.

**Negativas / costes**

- Primera dependencia de interfaz (Bubble Tea, Lip Gloss), que aumenta el tamaño del binario.
- Sin acciones: para aceptar un emparejamiento o responder hay que salir a la CLI. Añadirlas exigiría confirmación explícita (iteración futura).

## Referencias

- [ADR 0023](0023-guardian-de-contaminacion.md), [ADR 0024](0024-auditoria.md)
- Issue #28
