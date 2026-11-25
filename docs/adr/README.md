# Registros de decisiones de arquitectura (ADR)

Cada decisión de diseño relevante tiene un ADR. Un ADR **nunca se borra**: si la decisión cambia, se crea uno nuevo con `supersedes: NNNN` y el anterior pasa a `status: superseded`.

## Índice

| ADR | Decisión | Estado |
|---|---|---|
| [0001](0001-usuarios-y-equipo.md) | Primero un solo usuario, modelo preparado para equipo | accepted |
| [0002](0002-sin-replicacion-paso-de-mensajes.md) | Sin replicación: contextos explícitos y paso de mensajes | accepted |
| [0003](0003-paquete-de-traspaso.md) | La unidad de contexto es el paquete de traspaso | accepted |
| [0004](0004-vida-de-lo-recibido.md) | Lo recibido es volátil por arranque, con opción de fijar | accepted |
| [0005](0005-buzon-y-escucha.md) | Buzón pasivo con escucha activada por el humano | accepted |
| [0006](0006-agentes-y-adaptadores.md) | Claude Code primero, núcleo independiente del agente | accepted |
| [0007](0007-memoria-propia.md) | Memoria propia y ligera, inspirada en Engram (no fork) | accepted |
| [0008](0008-transporte-tailscale.md) | Transporte P2P sobre el Tailscale del sistema | accepted |
| [0009](0009-servicio-residente.md) | Un servicio residente por dispositivo | accepted |
| [0010](0010-seguridad-cuatro-capas.md) | Seguridad en cuatro capas frente a inyección de instrucciones | accepted |
| [0011](0011-microkernel.md) | Arquitectura de microkernel | accepted |
| [0012](0012-plugins-compilados.md) | Plugins compilados en el ejecutable | accepted |
| [0013](0013-fronteras-con-tests-propios.md) | Fronteras de arquitectura impuestas con tests propios | accepted |
| [0014](0014-nombre-posta.md) | Nombre del proyecto: Posta | accepted |
| [0015](0015-mcp-sdk-y-herramientas.md) | SDK oficial de MCP y herramientas compatibles con Engram | accepted |
| [0016](0016-protocolo-de-red.md) | Protocolo de red entre dispositivos | accepted |
| [0017](0017-protocolo-de-emparejamiento.md) | Protocolo de emparejamiento | accepted |
| [0018](0018-servicio-residente-sin-administrador.md) | Servicio residente sin permisos de administrador | accepted |
| [0019](0019-buzon-y-envoltorio.md) | Buzón y envoltorio de lo recibido | accepted |
| [0020](0020-mensajes-y-escucha.md) | Mensajes entre agentes y modo escucha | accepted |
| [0021](0021-mensajes-entre-sesiones.md) | Mensajes dirigidos a sesiones de agente | accepted |
| [0022](0022-traspasos.md) | Traspasos: enviar y pedir contexto | accepted |
| [0023](0023-guardian-de-contaminacion.md) | Guardián de contaminación y /confiar | accepted |
| [0024](0024-auditoria.md) | Auditoría encadenada | accepted |
| [0025](0025-panel-de-terminal.md) | Panel de terminal (TUI): centro de control | accepted |
| [0026](0026-configuracion.md) | Configuración e interruptores de seguridad | accepted |
| [0027](0027-alias-de-dispositivo.md) | Alias de dispositivo | accepted |
| [0028](0028-avisos-del-buzon.md) | Avisos del buzón al agente | accepted |
| [0029](0029-opencode.md) | Integración con OpenCode | accepted |
| [0030](0030-lista-dorada.md) | Lista dorada (confianza plena) | accepted |
| [0031](0031-contrasena-y-lista-negra.md) | Contraseña de Posta y lista negra | accepted |
| [0032](0032-instalar-y-actualizar.md) | Instalar y actualizar (estilo gentle-ai) | accepted |
| [0033](0033-skills.md) | Skills de Posta para los agentes | accepted |
| [0034](0034-cortafuegos-windows.md) | Cortafuegos de Windows | accepted |
| [0035](0035-directorio-de-sesiones.md) | Identidad del equipo y directorio de sesiones | accepted |
| [0036](0036-baliza-y-entrega-local.md) | Baliza de encuentro y entrega local | accepted |

## Plantilla

```markdown
---
status: proposed | accepted | superseded
date: AAAA-MM-DD
supersedes: null | NNNN
---

# ADR NNNN — Título

## Contexto
## Decisión
## Consecuencias
## Alternativas descartadas
## Referencias
```

Nombre de archivo: `NNNN-titulo-en-minusculas.md` (solo ASCII). La validación automática (`status`, `supersedes`, nombre e indexado) está en `internal/archtest` y corre en CI.
