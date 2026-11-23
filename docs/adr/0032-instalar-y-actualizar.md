---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0032 — Instalar y actualizar (estilo gentle-ai, repositorio privado)

## Contexto

Actualizar Posta exigía, en cada equipo, `git pull`, compilar a mano, `posta service install` y reinstalar los agentes. El Piloto pidió un comando para actualizar y una instalación «como gentle-ai», que instala con una línea (`install.sh` descarga la release y verifica su suma) y actualiza con `update`/`upgrade`.

Hay dos restricciones:
- el repositorio es **privado**, así que un `curl … | bash` anónimo no funciona;
- el Piloto **no quiere depender todavía del CLI de GitHub** (`gh`).

## Decisión

- **Fuente: el propio repositorio, a través de Go.** `go install …@latest` con `GOPRIVATE` descarga el módulo privado con las credenciales de git del usuario. Es el mecanismo que `gentle-ai` usa en Windows, y Go y el acceso al repositorio ya están en los equipos.
- **Instalar con una línea:** `go install …/cmd/posta@latest && posta setup`, tras fijar una vez `go env -w GOPRIVATE=github.com/AlejandroMoralBermejo`. Sin `CGO_ENABLED` (Posta no usa C) ni flags: el primer `posta upgrade` recompila optimizado.
- **`posta setup`**, el asistente:
  - detecta Claude Code y OpenCode;
  - pregunta en cuáles instalar Posta;
  - instala el servicio residente;
  - pide crear la contraseña (ADR 0031), que solo puede escribirse en una terminal;
  - indica el siguiente paso (emparejar). `--yes` acepta todo.
- **`posta update`:** compara el commit de este binario (información de compilación de Go, o la pseudo-versión) con el último del repositorio (`go list -m …@latest`).
- **`posta upgrade [--ref]`:**
  - compila la versión con `-trimpath -ldflags="-s -w"` (17 MB en lugar de 25);
  - **sustituye este ejecutable en su sitio**: de forma atómica en Unix; en Windows aparta el que está en uso como `.old`;
  - con el binario nuevo, reinicia el servicio y regenera los hooks y el plugin de los agentes **que ya tenían Posta**. El plugin de OpenCode va dentro del binario.
- **`posta version`** muestra también el commit: `0.1.0 (3828c6a)`.

## Consecuencias

**Positivas**

- Actualizar los dos equipos se reduce a `posta upgrade`. Nada se publica ni hay infraestructura que mantener.

**Negativas / costes**

- Requiere **Go** en cada equipo. Para un tercero sin Go, o un repositorio público, harían falta releases con binarios (issue #80): el mismo `upgrade` podrá descargarlos cuando existan.
- No hay verificación de firma propia. Con `GOPRIVATE`, Go **no** consulta la base de sumas pública (`sum.golang.org`), y el `go.sum` no cubre al propio módulo. La integridad depende del transporte autenticado de git (HTTPS o SSH contra GitHub). Las releases con sumas o firmas (issue #80) añadirían esa verificación.

## Referencias

- [ADR 0031](0031-contrasena-y-lista-negra.md)
- Issues #80, #87
