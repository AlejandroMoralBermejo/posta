---
status: accepted
date: 2026-11-24
supersedes: null
---

# ADR 0033 — Skills de Posta para los agentes

## Contexto

Lo que el agente debe saber para usar Posta bien estaba repartido entre varios sitios:
- el contexto inicial de la sesión;
- el `CLAUDE.md` global del Piloto, con el protocolo de memoria heredado de Engram;
- explicaciones a mano durante las pruebas: usar siempre `me`, no rodear al guardián, pedir `/confiar` al humano…

El Piloto quiere que, quien instale Posta, reciba también las skills.

La documentación de Claude Code (skills y plugins, consultada el 2026-11-24) indica:
- las skills de usuario viven en `~/.claude/skills/<nombre>/SKILL.md`, sin prefijo; OpenCode usa el mismo formato en `~/.config/opencode/skills/`;
- también se pueden distribuir como **plugin** (marketplace), que funciona con repositorios privados mediante las credenciales de git. Pero un plugin con hooks **duplicaría** los hooks que `posta install` ya escribe en `settings.json` (se ejecutarían dos veces), las skills quedarían como `/posta:…` y los nombres MCP cambiarían.

## Decisión

- **Cinco skills** en `skills/` (visibles en el repositorio): `posta-memoria`, `posta-agentes`, `posta-traspaso`, `posta-seguridad` y `posta-diagnostico`.
  - Cada una tiene frontmatter con `name` igual a la carpeta y una `description` que dice qué hace y **cuándo usarla**.
  - Tienen menos de 500 líneas y ningún `<` ni `>` en la descripción. Un test comprueba el formato.
- **Van dentro del binario** (`go:embed`), y **`posta install <agente>`** las copia a la carpeta de skills del agente (`--no-skills` para no hacerlo):
  - quita las skills de Posta retiradas;
  - no toca las ajenas;
  - es idempotente.
  - `posta setup` pregunta si instalarlas, `posta uninstall` las quita y `posta upgrade` las actualiza **solo si ya estaban instaladas**, respetando la elección.
- **El guardián protege `…/skills/posta-*`**: una sesión contaminada no puede reescribir `posta-seguridad` para quitarse sus reglas.
- **Plugin de marketplace: no por ahora.** Se valorará al publicar como **alternativa** de instalación (moviendo los hooks al plugin), nunca como complemento.

## Consecuencias

**Positivas**

- Quien instala Posta recibe también el «manual» para su agente, en Claude Code y OpenCode, sin pasos extra y con el repositorio privado.
- El comportamiento ante el guardián y la confianza queda escrito y es portable.

**Negativas / costes**

- En las instalaciones previas, las skills se instalan una vez con `posta install <agente>`, porque `upgrade` respeta que no estuvieran.
- Si el Piloto conserva el protocolo de memoria en su `CLAUDE.md`, coincidirá en parte con `posta-memoria`.

## Referencias

- [ADR 0029](0029-opencode.md), [ADR 0032](0032-instalar-y-actualizar.md)
- Issue #96
