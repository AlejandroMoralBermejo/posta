---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0025 — Panel de terminal (TUI)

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

## Actualización (#74): centro de control

El Piloto pidió acciones, configuración y ayuda dentro del panel. Esto **sustituye la decisión de solo lectura**:

- **Pestañas:**
  - Buzón: leer, marcar leído, fijar, responder, borrar.
  - Dispositivos: aceptar, rechazar, revocar, emparejar, ping.
  - Auditoría: **agrupada** por suceso y sesión; Intro baja al grupo y después a cada entrada.
  - Servicio: estado, levantar, parar («bajar la red»), red, instalar o desinstalar en Claude Code, verificar la auditoría.
  - Configuración: interruptores y perfiles (ADR 0026).
  - Ayuda: atajos y todos los comandos.
- **Cada acción ejecuta el mismo comando de la CLI**, en el mismo proceso, con su validación, su auditoría y sus códigos de error. El panel no puede hacer nada que la CLI no permita.
- Lo que cambia algo pide confirmación (`s`/`n`): aceptar, rechazar o revocar dispositivos, borrar, parar el servicio, desinstalar, perfiles e interruptores.
- `/confiar` sigue fuera: la confianza es por sesión de agente y solo se concede desde ella.
- **Estilo de `claudeops-tui`** (Fran):
  - paleta adaptativa clara y oscura, según el color de fondo del terminal;
  - «◆ posta», pestañas en píldora y línea separadora;
  - tarjetas redondeadas y fila seleccionada como barra de color;
  - una línea de atajos según el contexto.

## Referencias

- [ADR 0023](0023-guardian-de-contaminacion.md), [ADR 0024](0024-auditoria.md)
- Issues #28, #74
