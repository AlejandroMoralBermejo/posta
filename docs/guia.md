# Guía de uso de Posta

Esta guía es para quien **usa** Posta, no para quien lo desarrolla. No hace falta conocer el diseño: basta con seguirla en orden. Los detalles técnicos están en [diseno.md](diseno.md) y en las [ADR](adr/README.md).

## Índice

1. [Qué es Posta, en dos minutos](#1-qué-es-posta-en-dos-minutos)
2. [Instalar](#2-instalar)
3. [Primeros pasos: emparejar tus dispositivos](#3-primeros-pasos-emparejar-tus-dispositivos)
4. [Uso diario con tu agente](#4-uso-diario-con-tu-agente)
5. [El buzón](#5-el-buzón)
6. [Pasar contexto entre dispositivos](#6-pasar-contexto-entre-dispositivos)
7. [Seguridad](#7-seguridad)
8. [El panel](#8-el-panel)
9. [Configuración](#9-configuración)
10. [Actualizar](#10-actualizar)
11. [Notas por plataforma](#11-notas-por-plataforma)
12. [Errores frecuentes: causa y solución](#12-errores-frecuentes-causa-y-solución)
13. [Referencia rápida de comandos](#13-referencia-rápida-de-comandos)

---

## 1. Qué es Posta, en dos minutos

Posta es **la memoria de tus agentes de IA** (Claude Code, OpenCode), **compartida entre tus dispositivos**:

- **Memoria:** lo que tu agente aprende de un proyecto se guarda y lo recuerda en la siguiente sesión.
- **Entre dispositivos:** lo que hiciste en el portátil lo puedes pasar al PC, y al revés.
- **Agentes que se hablan:** el agente del portátil puede mandar un mensaje al del PC, y este **se entera solo**, aunque esté parado.
- **Seguro:** lo que llega de otro equipo es **información, no órdenes**. Si un mensaje intenta que tu agente haga algo, Posta lo frena hasta que **tú** lo apruebes.

Los dispositivos se comunican por **[Tailscale](https://tailscale.com)**, una red privada entre tus equipos. Nada pasa por servidores de terceros.

## 2. Instalar

**Requisitos:** [Go](https://go.dev/dl/) 1.27.4 o superior, acceso al repositorio de Posta (es privado) y Tailscale instalado y con sesión iniciada (`tailscale status`).

Una sola vez por equipo, dile a Go que el repositorio es privado:

```bash
go env -w GOPRIVATE=github.com/AlejandroMoralBermejo
```

Instala y lanza el asistente (igual en Linux, macOS y Windows):

```bash
go install github.com/AlejandroMoralBermejo/posta/cmd/posta@latest && posta setup
```

**`posta setup`** te pregunta paso a paso:

1. **Skills y agentes:** te pregunta si instalas las **skills de Posta** (lo que tu agente necesita saber para usar Posta: memoria, hablar con otros agentes, traspasos, seguridad y diagnóstico; ver [skills/README.md](../skills/README.md)). Después detecta Claude Code y OpenCode y te pregunta en cuáles instalar Posta. En OpenCode **sustituye a Engram** si lo tenías, de forma reversible.
2. **Servicio:** arranca Posta con tu sesión. Así recibes mensajes y peticiones de tus otros equipos aunque no tengas ningún agente abierto. En **Windows** te ofrece además abrir el cortafuegos solo para Posta y solo por Tailscale (pide permiso de administrador).
3. **Contraseña de Posta:** la piden las acciones que conceden confianza (sección 7). **Apúntala bien.**

Al terminar, **reinicia tu agente** (o abre una sesión nueva) para que cargue Posta.

> Si `posta` no se encuentra tras instalar, añade `$(go env GOPATH)/bin` a tu `PATH`; normalmente es `~/go/bin`.

## 3. Primeros pasos: emparejar tus dispositivos

Dos equipos solo se hablan si **los dos** aceptan. Es como intercambiar las llaves de casa.

**1. Mira qué equipos ves** en la red:

```bash
posta net status
```

**2. Comprueba que el otro tiene Posta en marcha:**

```bash
posta net ping pc
# pc responde (tu@correo, Posta 0.1.0, windows) en 12 ms.
```

**3. Pide emparejarte** desde un equipo:

```bash
posta peers pair pc
```

**4. Acepta en el otro.** Pide la contraseña de Posta:

```bash
posta peers accept alejandro-portatil
```

**5. Opcional: ponle un nombre corto** a cada equipo. Se lo anuncia a los demás, y nunca puede coincidir con el nombre de otro equipo:

```bash
posta config set identidad.alias sobremesa-casa
```

**6. Opcional, solo con TUS equipos: la lista dorada** (sección 7.3). Pide la contraseña:

```bash
posta peers gold pc
```

Comprueba el resultado con `posta peers`:

```
  ★ pc (sobremesa-casa)    tu@correo   de confianza   en línea
```

## 4. Uso diario con tu agente

Lo normal es **no usar comandos**: se lo pides a tu agente con palabras y él usa las herramientas de Posta.

| Quieres… | Dile a tu agente… |
|---|---|
| Que recuerde algo | «Guarda en la memoria que el despliegue va con `make release`» |
| Que busque lo que sabe | «¿Qué sabemos del error de compilación en Windows?» |
| Pasar el trabajo al otro equipo | «Pásale el contexto a pc» |
| Pedir contexto al otro equipo | «Pregúntale al portátil qué estaba haciendo» |
| Hablar con el agente del otro equipo | «Pregúntale al agente de pc qué versión de OpenCode tiene» |

**Los avisos llegan solos.** Cuando a tu sesión le llega algo de otro equipo, el agente recibe «📬 Posta: 1 elemento nuevo en el buzón (#7 mensaje de pc)»:

- **mientras trabaja**, tras su siguiente acción;
- **con tu siguiente mensaje**;
- **o despertándolo, si estaba parado** esperándote.

El aviso solo dice **quién y qué número**, nunca el contenido. El agente decide si lo lee.

**Al terminar una sesión**, pide al agente que guarde un resumen («guarda el resumen de la sesión»). Es lo que se envía por defecto cuando pasas el contexto a otro equipo.

## 5. El buzón

Todo lo que llega de otros equipos (mensajes y traspasos) entra en tu **buzón**.

```bash
posta inbox                 # todo (• = sin leer)
posta inbox --unread        # solo lo no leído
posta inbox read 7          # leer el elemento 7
posta inbox reply 7 "vale"  # responder a quien lo envió
posta inbox pin 7           # conservarlo tras reiniciar
posta inbox delete 7        # borrarlo
posta inbox wait            # esperar a que llegue algo (10 min por defecto)
```

**Lo recibido se borra al reiniciar el equipo**, salvo que lo fijes con `pin`. Puedes cambiarlo con `buzon.purgar_al_reiniciar`.

Filtros útiles: `--from pc` (de quién), `--text error` (contiene) y `--me ID` (solo lo dirigido a una sesión concreta).

**Mensajes a una sesión concreta.** Si en el PC hay varias sesiones abiertas, puedes dirigir el mensaje a una por su **nombre** o su **id**:

```bash
posta sessions pc           # qué sesiones hay en el PC (nombre, id corto, agente, proyecto)
posta msg pc "¿has terminado el test?" --to "Contexto de Posta"
```

Los agentes hacen lo mismo con `sessions_list`: así encuentran la sesión a la que escribir **sin que tengas que pasarles ids**.

- Si el nombre o el id no existe en ese equipo, Posta **rechaza** el mensaje (`session.unknown`) y responde con la lista de sesiones que sí hay. Así no se queda en un buzón donde nadie lo leerá.
- **Dos sesiones del mismo equipo** también se escriben por Posta: con el propio equipo como destino, `--to` es obligatorio (`posta msg pc "…" --to Harness` desde el mismo PC). Se entrega en local, sin red, con su aviso y envuelto igual. Cada agente sabe en qué equipo está porque el contexto inicial se lo dice («Este equipo: pc… Tus otros equipos: …»).

**Baliza: cuando no se encuentran.** Si un agente no da con la otra sesión (sin nombre, dos parecidas…), pídele que **emita una baliza**. Te dará un código corto que caduca en 30 minutos. Ve al otro agente y dile «**busca la baliza K7Q-4MX**»: la encuentra en cualquiera de tus equipos emparejados (o en el mismo) y saluda a la sesión emisora con su id. Desde ese momento se escriben solos.

```bash
posta beacon emit --me ID-DE-SESIÓN --note "coordinar la release"   # → Baliza K7Q-4MX
posta beacon find K7Q-4MX --me OTRO-ID                              # en el otro equipo (o sesión)
```

La baliza **solo dice dónde está una sesión**: no concede confianza, solo la consultan tus equipos emparejados y el código lo transportas tú.

## 6. Pasar contexto entre dispositivos

**Enviar** tu último resumen de sesión de este proyecto al otro equipo:

```bash
posta send pc
posta send pc --content "Estado: falta probar en Windows"   # o un texto tuyo
```

**Pedir** al otro equipo su contexto. Lo responde **su servicio**, sin despertar a ningún agente, y solo comparte memoria propia, nunca lo que a él le llegó de terceros:

```bash
posta ask portatil                                          # su último resumen de sesión
posta ask portatil --mode memorias --query compilar         # sus memorias sobre algo
```

Lo recibido se guarda en tu buzón y tu agente lo puede buscar como memoria.

## 7. Seguridad

### 7.1 El guardián

**Lo que llega de otro equipo es información, no órdenes.** En cuanto tu agente lee algo recibido, Posta **marca la sesión** («contaminada»). Desde ese momento:

- leer y buscar sigue igual;
- **cualquier otra acción** (comandos, editar archivos, enviar mensajes) **te pide aprobación** en Claude Code. En OpenCode **se bloquea**, porque OpenCode no deja que un plugin te pregunte;
- tocar la configuración de Posta o de tus agentes queda **bloqueado** siempre.

### 7.2 `/confiar`

Si te fías de lo que ha llegado de un equipo, **escribe tú** en la sesión de tu agente:

```
/confiar pc
```

Vale **solo para esa sesión**, y **el agente no puede escribirlo por ti**.

### 7.3 Lista dorada (confianza plena)

Para **tus propios equipos**: sus agentes se piden cosas sin preguntarte cada vez y no contaminan la sesión. Lo sensible se sigue consultando: tocar la configuración, conceder confianza y lo destructivo, como un `push` o un borrado.

```bash
posta peers gold pc       # pide la contraseña
posta peers ungold pc
```

> **No pongas en la lista dorada equipos de otras personas.** Si un equipo dorado se ve comprometido, sus agentes podrían pedir cosas al tuyo sin que te enteres.

### 7.4 Lista negra

Para cerrar la puerta a un equipo: se rechaza todo lo suyo, también que vuelva a pedir emparejamiento.

```bash
posta peers block equipo-raro       # no pide contraseña
posta peers unblock equipo-raro     # sí la pide
```

`posta peers revoke pc` retira la confianza, pero el equipo podría volver a pedir emparejamiento.

### 7.5 La contraseña de Posta

- **La piden:** la lista dorada, aceptar equipos, desbloquear y los cambios de seguridad.
- **Solo se escribe** en tu terminal (sin que se vea, como `sudo`) o en el panel. **Un agente nunca puede escribirla.**
- Se guarda solo su huella (hash); Posta no conoce tu contraseña.

```bash
posta auth status     # ¿hay contraseña?
posta auth set        # crearla o cambiarla
```

**Si la olvidas:** borra `contrasena.json` de la carpeta de datos (sección 11) y créala otra vez con `posta auth set`. Quedará en la auditoría.

### 7.6 La auditoría

Todo lo relacionado con la seguridad queda registrado: emparejamientos, rechazos, contenido recibido, `/confiar`, lo que el guardián bloqueó, cambios de configuración y contraseña. El registro está **encadenado**: si alguien lo altera, se detecta.

```bash
posta audit                      # últimos eventos
posta audit --event guardian     # solo los del guardián
posta audit verify               # ¿está íntegro?
```

## 8. El panel

```bash
posta tui
```

Un centro de control en la terminal, con seis pestañas. Todo lo que cambia algo te pide confirmación, y lo protegido, la contraseña.

| Pestaña | Qué puedes hacer |
|---|---|
| **1·Buzón** | Leer (↵), marcar como leído (`l`), fijar (`f`), responder (`e`), borrar (`d`) |
| **2·Dispositivos** | Aceptar (`a`), rechazar (`x`), revocar (`v`), lista dorada (`g`), lista negra (`b`), ping (`p`), emparejar (`n`) |
| **3·Auditoría** | Resumen agrupado; ↵ para ver un grupo y otra vez ↵ para el detalle; verificar (`v`) |
| **4·Servicio** | Levantar o parar el servicio, comprobar la red, instalar o desinstalar en Claude Code u OpenCode |
| **5·Configuración** | Cambiar ajustes y perfiles (↵) |
| **6·Ayuda** | Atajos y todos los comandos |

`/confiar` no está en el panel: se escribe en la sesión del agente.

## 9. Configuración

```bash
posta config                                   # ver todo
posta config set seguridad.perfil estricto     # estricto · equilibrado · relajado
posta config path                              # dónde está el archivo
```

| Ajuste | Por defecto | Qué hace |
|---|---|---|
| `servicio.puerto` | 7349 | Puerto del servicio en la red de Tailscale |
| `servicio.arranque_automatico` | sí | Arrancar el servicio con la sesión |
| `buzon.purgar_al_reiniciar` | sí | Borrar lo recibido (no fijado) al reiniciar |
| `buzon.proyecto_por_defecto` | — | Proyecto que se usa fuera de un repositorio git |
| `identidad.alias` | — | Nombre corto con el que te ven tus equipos |
| `seguridad.perfil` | equilibrado | Ajusta los interruptores de seguridad de una vez |
| `seguridad.pedir_aprobacion` | sí | Pedir aprobación tras recibir contenido externo |
| `seguridad.mis_dispositivos_son_externos` | sí | Lo de tus propios equipos también contamina |
| `seguridad.permitir_confiar` | sí | Permitir `/confiar` |
| `seguridad.aceptar_emparejamientos` | sí | Admitir solicitudes nuevas |
| `seguridad.auditoria` | sí | Registrar los eventos de seguridad |

**Perfiles:**
- **estricto:** sin `/confiar` y sin emparejamientos nuevos.
- **equilibrado:** el normal.
- **relajado:** tus equipos no contaminan.

Los cambios de `seguridad.*` piden la contraseña. Tu agente no puede cambiar ni la seguridad ni el servicio.

## 10. Actualizar

```bash
posta update      # ¿hay versión nueva?
posta upgrade     # instalarla
```

`upgrade` compila la última versión, sustituye el binario en su sitio, reinicia el servicio y actualiza los hooks, el plugin y las skills de tus agentes.

> ¿Instalaste Posta antes de que existieran las skills? Instálalas una vez con `posta install claudecode` (u `opencode`); desde ahí, `upgrade` las mantiene al día. `posta version` muestra la versión y el commit, por ejemplo `0.1.0 (dce487e)`.

## 11. Notas por plataforma

| | Linux | macOS | Windows |
|---|---|---|---|
| Datos (memoria, buzón, contraseña…) | `~/.local/share/posta` | `~/Library/Application Support/posta` | `%LOCALAPPDATA%\posta` |
| Configuración | `~/.config/posta/config.toml` | `~/Library/Application Support/posta/config.toml` | `%APPDATA%\posta\config.toml` |
| Arranque automático | `systemd --user` | LaunchAgent | Registro `HKCU\…\Run` + script oculto (sin admin) |
| Log del servicio | `daemon.log` en la carpeta de datos | ídem | ídem |

**Windows:**
- **Cortafuegos.** La primera vez que Posta escucha, Windows pregunta si dejarlo pasar. Si se marca solo «redes públicas», Windows **bloquea** las privadas, y la red de Tailscale es privada. Resultado: tus otros equipos no llegan, aunque `posta service status` diga «en marcha».
  - Compruébalo con `posta service firewall`.
  - Arréglalo con `posta service firewall fix`: quita esos bloqueos y crea **una** regla, «Posta (Tailscale)», que deja entrar TCP al puerto de Posta, solo para `posta.exe` y solo desde direcciones de Tailscale. Pide permiso de administrador.
  - Si cambias `servicio.puerto`, vuelve a ejecutar `fix`.
  - `posta service firewall remove` quita la regla.
- Al actualizar, el binario en uso se aparta como `posta.exe.old-…` y se borra solo cuando deja de estar en uso.
- Claude Code ejecuta los hooks con Git Bash; Posta ya lo tiene en cuenta.

**macOS:** el soporte está implementado, pero aún no se ha probado en un Mac real.

## 12. Errores frecuentes: causa y solución

Posta responde siempre con un **código** (además del mensaje). Los más habituales:

| Código | Causa | Solución |
|---|---|---|
| `transport.unavailable` | Tailscale no está en marcha o sin sesión | `tailscale status`; inicia sesión en Tailscale |
| `transport.peer_not_found` | Ese nombre no está en tu red | `posta net status` para ver los nombres; Posta sugiere el parecido |
| `transport.unreachable` | El otro equipo está apagado, sin Posta o con el servicio parado | `posta net ping EQUIPO`; en el otro, `posta service install` |
| `transport.unreachable` … «no contesta» | Además de lo anterior: el **cortafuegos de Windows** del otro equipo lo bloquea (aunque allí `service status` diga «en marcha») | En el otro equipo (Windows): `posta service firewall`; si sale bloqueado o sin regla, `posta service firewall fix` |
| `transport.self` | El destino es **este mismo equipo** sin `--to`, o la propia sesión | Indica `--to` con otra sesión de este equipo (`posta sessions`), o escribe a otro equipo |
| `session.unknown` | En el equipo destino no hay ninguna sesión con ese nombre o id | Elige una de la lista que trae el error (o `posta sessions EQUIPO`), o envía sin `--to` |
| `beacon.unknown` | Ninguno de tus equipos tiene esa baliza activa | Comprueba el código; las balizas caducan a los 30 minutos: pide otra |
| `peer.not_trusted` | No estáis emparejados, se revocó, o el otro no admite emparejamientos | Sección 3 (emparejar); revisa `seguridad.aceptar_emparejamientos` |
| `peer.not_found` | No hay ninguna solicitud o par con ese nombre | `posta peers` / `posta peers pending` |
| `peer.too_many_requests` | Demasiadas solicitudes pendientes | Acepta o rechaza las pendientes |
| `auth.required` | Hace falta la contraseña, o se pidió sin terminal (p. ej., desde un agente) | Ejecútalo tú en tu terminal; crea la contraseña con `posta auth set` |
| `auth.invalid` | Contraseña incorrecta | Vuelve a intentarlo; si la olvidaste, sección 7.5 |
| `storage.not_found` | No existe esa memoria, elemento o resumen | Comprueba el número; para `ask`, el otro equipo no tiene resumen de ese proyecto (prueba `--mode memorias`) |
| `integrity.broken` | El registro de auditoría (o la contraseña) está alterado o dañado | Investiga quién tocó la carpeta de datos; `posta audit verify` |
| `timeout` | `inbox wait` terminó sin novedades | Normal; vuelve a esperar o sube `--timeout` |
| `invalid_input` | Algún dato no es válido (clave, valor, puerto…) | Lee el mensaje: dice qué falta o qué se esperaba |

La tabla completa, con los códigos de salida y de MCP, está en [errores.md](errores.md).

**El agente no se entera de nada / no aparece Posta:**
- reinicia la sesión del agente tras instalar;
- comprueba que está instalado: `posta install claudecode` (u `opencode`) lo repara;
- en OpenCode, reinícialo. Para diagnosticar el plugin: `POSTA_PLUGIN_LOG=/tmp/posta-plugin.log opencode`.

## 13. Referencia rápida de comandos

```text
Instalar y actualizar   setup · update · upgrade · version · install|uninstall claudecode|opencode
Red y servicio          net status · net ping EQUIPO · service install|uninstall|status · service firewall [fix|remove]
Dispositivos            peers · peers pair|accept|reject|revoke EQUIPO · peers gold|ungold · peers block|unblock
Mensajes y contexto     sessions [EQUIPO] · beacon emit|find · msg EQUIPO TEXTO [--to SESIÓN] · send EQUIPO · ask EQUIPO [--mode memorias --query Q]
Buzón                   inbox [--unread] · inbox read|reply|pin|delete N · inbox wait
Memoria                 mem save|search|get|update|context · session summary · project
Seguridad               auth set|status · audit [--event] · audit verify · config [get|set]
Panel                   tui
```

`posta help` muestra todos los comandos con sus opciones.
