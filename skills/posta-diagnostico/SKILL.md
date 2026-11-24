---
name: posta-diagnostico
description: >
  Diagnosticar y resolver problemas de Posta: mensajes que no llegan, dispositivos que no responden,
  avisos que no aparecen, errores con código (transport.*, peer.*, auth.*, storage.*, integrity.*).
  Úsala cuando el usuario diga «no me llega nada», «no responde el otro equipo», «Posta no funciona»,
  o cuando una herramienta de Posta devuelva un error.
license: MIT
metadata:
  author: AlejandroMoralBermejo
  version: "1.0"
---

## Orden de diagnóstico

Ejecuta de arriba abajo y para en el primero que falle (todos son de solo lectura):

```bash
posta version                 # versión y commit (iguales en los dos equipos)
posta service status          # ¿está el servicio en marcha y responde? (en Windows, también el cortafuegos)
posta net status              # ¿Tailscale activo? ¿se ve el otro equipo?
posta net ping EQUIPO         # ¿el otro tiene Posta en marcha?
posta peers                   # ¿estáis emparejados (de confianza)?
posta inbox --unread          # ¿llegó algo?
posta audit --limit 20        # ¿se rechazó o bloqueó algo?
```

## Errores y solución

| Código | Causa | Solución (quién) |
|---|---|---|
| `transport.unavailable` | Tailscale parado o sin sesión | Que el usuario inicie Tailscale (`tailscale status`) |
| `transport.peer_not_found` | Nombre que no está en la red | `posta net status` para ver nombres; usa el sugerido o el alias |
| `transport.unreachable` | El otro equipo apagado, sin Posta o con el servicio parado (o reiniciándose por una actualización) | Reintentar en un momento; en el otro equipo, `posta service install` |
| `transport.unreachable` … «no contesta» | Lo anterior o, si el otro equipo es **Windows**, su cortafuegos descarta las conexiones (allí `service status` puede decir «en marcha» igualmente) | Pide al usuario que en ese equipo mire `posta service firewall` y, si sale bloqueado, ejecute **él** `posta service firewall fix` (pide permiso de administrador; tú no puedes) |
| `peer.not_trusted` | No emparejados, revocado, en lista negra, o el otro no admite emparejamientos | El usuario empareja: `posta peers pair` / `accept` (contraseña) |
| `peer.not_found` | No hay par ni solicitud con ese nombre | `posta peers`, `posta peers pending` |
| `auth.required` | Acción que pide la contraseña de Posta, o se intentó sin terminal (desde un agente) | La ejecuta **el usuario** en su terminal; si no existe, `posta auth set` |
| `auth.invalid` | Contraseña incorrecta | El usuario la reintenta; si la olvidó, ver la guía (docs/guia.md §7.5) |
| `storage.not_found` | No existe esa memoria, elemento o resumen | Comprueba el número; en `handoff_ask`, prueba `mode="memorias"` |
| `integrity.broken` | Auditoría o contraseña alteradas o dañadas | Avisar al usuario: algo tocó la carpeta de datos |
| `timeout` | `inbox_wait` sin novedades | Normal |
| `invalid_input` | Dato no válido | El mensaje dice qué se esperaba |

## Síntomas frecuentes

- **«El agente no se entera de los mensajes»**: reiniciar la sesión del agente tras instalar o actualizar; reparar con `posta install claudecode` (u `opencode`).
- **«Antes funcionaba y tras actualizar no»**: comprobar `posta version` en los dos equipos; `posta upgrade` en el que vaya atrasado.
- **«Una acción mía queda bloqueada»**: no es un fallo, es el guardián → `posta-seguridad`.

No cambies configuración, confianza ni dispositivos para «arreglar» algo: indícale al usuario el comando y que lo ejecute él.
