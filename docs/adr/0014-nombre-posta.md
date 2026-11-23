---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0014 — Nombre del proyecto: Posta

## Contexto

El proyecto nació como "Engram-mejorado", pero "Engram" es marca registrada de su autor (ADR 0007), así que no se puede usar. El Piloto quería un nombre largo, descriptivo y culto, terminado en un nombre corto.

Criterios:
- sin marcas registradas conocidas;
- corto para usar como comando;
- pronunciable en español y en inglés;
- relacionado con el traspaso entre agentes.

## Decisión

**Sistema Distribuido de Custodia, Transmisión y Coordinación del Conocimiento Contextual entre Agentes Cognitivos — Posta**

- **Nombre corto, comando y repositorio:** `posta`. Una posta era la parada donde se cambiaban los caballos y se entregaba el correo, que es lo mismo que hace un traspaso entre máquinas.
- **Nombre largo:** cada término nombra una parte del diseño:
  - *custodia*: la memoria (ADR 0007);
  - *transmisión*: el traspaso (ADR 0003);
  - *coordinación*: los mensajes (ADR 0002);
  - *conocimiento contextual*: el contexto;
  - *distribuido*: los pares sobre Tailscale (ADR 0008).

### Candidatos evaluados (en GitHub, 2026-11-23)

| Candidato | Repos con el nombre exacto | Observaciones |
|---|---|---|
| **posta** | 3 | Ninguno del mismo dominio. Elegido |
| relevo | 69 | Hay uno del mismo dominio (`herdr-relevo`, agentes de programación) |
| testigo | 24 | Varios son librerías de testing; en inglés se confunde con "test" |
| mnemo | 14 | Choca con `mnemosyne` (memoria para IA, unas 3.700 estrellas) |
| baton | 80 | Muy usado, entre otros por una herramienta Go de American Express |

### Plan de renombrado

| Elemento | Valor |
|---|---|
| Repositorio | `github.com/AlejandroMoralBermejo/posta` (GitHub redirige el nombre anterior) |
| Módulo Go | `github.com/AlejandroMoralBermejo/posta` |
| Binario | `posta` (`cmd/posta/`) |
| Servicio Linux | `posta.service` (`systemd --user`) |
| Tarea de Windows | `Posta` (Programador de tareas, al iniciar sesión) |
| LaunchAgent de macOS | `io.github.alejandromoralbermejo.posta` |
| Datos por usuario | Linux `$XDG_DATA_HOME/posta` (`~/.local/share/posta`) · macOS `~/Library/Application Support/posta` · Windows `%LOCALAPPDATA%\posta` |
| Ids de plugins del proyecto | prefijo `posta.` (por ejemplo, `posta.inbox`) |

## Consecuencias

**Positivas**

- No hay conflicto con la marca Engram.
- El comando es corto y fácil de escribir.
- El nombre largo explica qué hace el sistema.

**Negativas / costes**

- No se ha consultado ningún registro oficial de marcas (EUIPO, OEPM, USPTO). Pendiente si el proyecto se publica.
- El nombre largo no es un acrónimo: se cita completo o se usa "Posta".

## Alternativas descartadas

- **Mantener "Engram-mejorado":** usa una marca registrada.
- **Acrónimos POSTA** ("Persistencia, Orquestación y Seguridad de Traspasos entre Agentes"): el Piloto prefirió un nombre largo y culto sin la restricción de las iniciales.

## Referencias

- [ADR 0007 — Memoria propia](0007-memoria-propia.md)
- Issue #5
