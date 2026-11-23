---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0018 — Servicio residente sin permisos de administrador

## Contexto

El ADR 0009 decidió un servicio por dispositivo que arranque con el sistema. Preveía el Programador de tareas en Windows. La #14 exige además dos cosas: que funcione **sin permisos de administrador** y que la purga de lo recibido dependa del arranque del **sistema**, no de hooks de apagado (ADR 0004).

## Decisión

- **`posta daemon`** (y su equivalente `posta net serve`) hace, en este orden:
  1. Purga lo volátil de arranques anteriores.
  2. Publica `nodo.arrancado.v1`.
  3. Atiende a los demás dispositivos con el filtro de confianza (ADR 0017).
- **Id de arranque del sistema operativo**, no del proceso. Lo recibido sobrevive a reinicios de Posta (actualizaciones, caídas) y desaparece al reiniciar el ordenador.

  | Sistema | Fuente |
  |---|---|
  | Linux | `/proc/sys/kernel/random/boot_id` |
  | macOS | `kern.boottime` |
  | Windows | Hora actual − `GetTickCount64`, redondeada al minuto |

- **Arranque automático** con `posta service install | uninstall | status`. Ninguno necesita administrador:

  | Sistema | Mecanismo | Si el servicio termina |
  |---|---|---|
  | Linux | Unidad `systemd --user` (`~/.config/systemd/user/posta.service`) | `Restart=on-failure` cada 10 s |
  | macOS | LaunchAgent (`~/Library/LaunchAgents/io.github.alejandromoralbermejo.posta.plist`) | `KeepAlive` si falla, cada 10 s |
  | Windows | Valor `Posta` en `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, que lanza `wscript.exe posta-daemon.vbs` | El script lo relanza cada 10 s, **sin ventana** |

  Si al iniciar sesión Tailscale aún no está listo, el servicio falla y se reintenta solo.
- **`status`** comprueba dos cosas: que el arranque automático está configurado y que el servicio **responde de verdad**, con un ping a sí mismo por la red.
- **Log** en `<datos>/daemon.log`, con permisos 0600.

## Consecuencias

**Positivas**

- No hace falta administrador en ningún sistema.
- Se recupera solo de caídas. Verificado en Linux matando el proceso con `kill -9`: systemd lo relanzó con el mismo id de arranque.

**Negativas / costes**

- En Windows, quitar el valor `Run` no detiene lo que ya está en marcha. `uninstall` lo cierra con PowerShell: primero el script, para que no lo relance, y después el servicio.
- **macOS:** un binario descargado de internet sin firmar queda bloqueado por **Gatekeeper**. Compilado desde el código (`go build`) no lleva la marca de cuarentena. Si se descarga, se puede quitar con `xattr -d com.apple.quarantine <ruta>/posta`. La firma con cuenta de desarrollador queda para la distribución pública.
- Todavía no hay prueba real en macOS.

## Alternativas descartadas

- **Programador de tareas de Windows (`schtasks /SC ONLOGON`):** puede exigir permisos de administrador, y un programa de consola lanzado así abre una ventana.
- **Compilar Posta como aplicación sin consola en Windows:** rompería la salida de la CLI.
- **Id de arranque del proceso:** cada actualización de Posta borraría lo recibido.

## Referencias

- [ADR 0004](0004-vida-de-lo-recibido.md), [ADR 0009](0009-servicio-residente.md), [ADR 0017](0017-protocolo-de-emparejamiento.md)
- Issue #14
