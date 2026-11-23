# Instalar Posta y probar la red

Guía para instalar Posta desde el código en **Linux, macOS o Windows** y comprobar que dos dispositivos se ven por Tailscale.

## Requisitos

- **Go 1.27.4 o superior** (`go version`).
- **Git.**
- **Tailscale instalado y con sesión iniciada.** `tailscale status` debe mostrar el dispositivo conectado.

## Instalar (una línea)

El repositorio es privado: Go lo descarga con **tu acceso de git** al repositorio (`GOPRIVATE`), sin otros programas. Después, `posta setup` configura tus agentes (Claude Code, OpenCode), el servicio y la contraseña.

**Linux / macOS:**

```bash
GOPRIVATE=github.com/AlejandroMoralBermejo CGO_ENABLED=0 go install -trimpath -ldflags="-s -w" github.com/AlejandroMoralBermejo/posta/cmd/posta@latest && "$(go env GOPATH)/bin/posta" setup
```

**Windows (PowerShell):**

```powershell
$env:GOPRIVATE="github.com/AlejandroMoralBermejo"; $env:CGO_ENABLED="0"; go install -trimpath -ldflags="-s -w" github.com/AlejandroMoralBermejo/posta/cmd/posta@latest; & "$(go env GOPATH)\bin\posta.exe" setup
```

`go install` deja el binario en `$(go env GOPATH)/bin` (normalmente `~/go/bin`): añádelo a tu `PATH` si no lo está.

## Actualizar

```bash
posta update     # ¿hay una versión nueva?
posta upgrade    # compila la última, sustituye este binario, reinicia el servicio y regenera los hooks y el plugin de tus agentes
```

## Instalar desde el código (desarrollo)

```bash
git clone https://github.com/AlejandroMoralBermejo/posta.git
cd posta
```

**Linux / macOS:**

```bash
CGO_ENABLED=0 go build -trimpath -o ~/.local/bin/posta ./cmd/posta
posta version
```

**Windows (PowerShell):**

```powershell
$dir = "$env:LOCALAPPDATA\posta\bin"
New-Item -ItemType Directory -Force $dir | Out-Null
$env:CGO_ENABLED = "0"; go build -trimpath -o "$dir\posta.exe" ./cmd/posta
# Añadir al PATH del usuario (una vez; abre una terminal nueva después)
[Environment]::SetEnvironmentVariable("Path", [Environment]::GetEnvironmentVariable("Path", "User") + ";$dir", "User")
posta version
```

## Probar la red entre dos dispositivos

En el dispositivo que **responde** (por ejemplo, el PC con Windows):

```bash
posta net status   # debe mostrar este dispositivo y el resto de la red
posta net serve    # se queda escuchando; Ctrl+C para parar
```

> **Windows:** la primera vez, el cortafuegos puede preguntar si Posta puede aceptar conexiones. Permítelo en **redes privadas**. Posta solo escucha en la IP de Tailscale, nunca en la red local.

En el **otro** dispositivo:

```bash
posta net ping pc
# pc responde (alejandro…, Posta 0.1.0, windows) en 35 ms.
# Te ve como: alejandro-portatil (alejandro…)
```

| Resultado | Significado |
|---|---|
| `pc responde …` | Funciona: la red y la identificación del remitente (`WhoIs`) van bien en los dos sistemas |
| `transport.unreachable` (salida 7) | `posta net serve` no está en marcha en el otro lado, o el cortafuegos lo bloquea |
| `transport.peer_not_found` (salida 3) | Ese nombre no está en la red; revisa `posta net status` |
| `transport.unavailable` (salida 7) | Tailscale no está en marcha o no tiene sesión iniciada en este dispositivo |

## Servicio residente (arranque automático)

Para que Posta esté siempre escuchando, sin tener `posta net serve` abierto:

```bash
posta service install --dry-run   # ver qué haría
posta service install             # instalar y arrancar ya
posta service status              # ¿instalado? ¿responde?
posta service uninstall
```

| Sistema | Qué instala (sin administrador) |
|---|---|
| Linux | Unidad `systemd --user` `posta.service`; se relanza si falla |
| macOS | LaunchAgent `io.github.alejandromoralbermejo.posta` |
| Windows | Valor `Posta` en `HKCU\…\Run` que lanza el servicio **sin ventana** y lo relanza si termina |

El log queda en el directorio de datos (`daemon.log`). Lo recibido de otros dispositivos se borra al **reiniciar el ordenador**, no al reiniciar Posta.

> **macOS — Gatekeeper:** compilado desde el código no hay problema. Si descargas un binario y macOS lo bloquea: `xattr -d com.apple.quarantine ~/.local/bin/posta`.

## Emparejar dos dispositivos

El dispositivo que **recibe** la solicitud debe tener el servicio en marcha (`posta service install`, o `posta net serve` en una terminal).

```bash
# En el portátil:
posta peers pair pc
# Solicitud enviada a pc. Ahora, en pc: posta peers accept alejandro-portatil

# En el PC (con `posta net serve` en otra terminal):
posta peers pending
posta peers accept alejandro-portatil

# De vuelta en el portátil (si no estaba escuchando cuando pc aceptó):
posta peers pair pc      # → "pc ya te había aceptado: emparejamiento completo"
posta peers              # pc: de confianza
```

Un dispositivo no emparejado puede hacer ping y pedir emparejamiento, pero cualquier otra petición se rechaza con `peer.not_trusted` (salida 6). `posta peers revoke DISPOSITIVO` retira la confianza al momento.

## Conectar con Claude Code (opcional)

```bash
posta install claudecode --dry-run   # ver qué cambiaría
posta install claudecode
```

Si el dispositivo usa Engram: `posta import engram` trae su memoria sin modificarla. Después, `claude plugin disable engram@engram` (reversible con `enable`).
