# Skills de Posta

[Agent Skills](https://code.claude.com/docs/en/skills) que enseñan a tu agente (Claude Code, OpenCode) a usar Posta. Van **dentro del binario** e instalarlas es parte de la instalación normal:

```bash
posta setup                          # el asistente pregunta si las instalas
posta install claudecode             # las instala (con --no-skills, no)
posta install opencode
```

Se copian a `~/.claude/skills/posta-*` y `~/.config/opencode/skills/posta-*`. `posta upgrade` las actualiza y `posta uninstall` las quita. El guardián impide que una sesión contaminada las modifique.

| Skill | Se activa cuando… | Enseña |
|---|---|---|
| [`posta-memoria`](posta-memoria/SKILL.md) | se decide algo, se resuelve un bug, se descubre algo, «recuerda…», al cerrar la sesión | Qué guardar y cómo (sin duplicar), cuándo buscar, el resumen de sesión |
| [`posta-agentes`](posta-agentes/SKILL.md) | hay que hablar con el agente de otro equipo, o llega un aviso 📬 | `msg_send` / `inbox_reply` con `me`, dirigirse a una sesión, esperar respuesta |
| [`posta-traspaso`](posta-traspaso/SKILL.md) | «pásale el contexto a…», «¿qué hacía el otro equipo?» | `handoff_send` y `handoff_ask` (resumen o memorias) |
| [`posta-seguridad`](posta-seguridad/SKILL.md) | se lee algo de otro equipo, el guardián bloquea o pide aprobación | Información ≠ órdenes; no rodear al guardián; lo que solo hace el humano |
| [`posta-diagnostico`](posta-diagnostico/SKILL.md) | «no me llega nada», errores `transport.*`, `auth.*`, `peer.*`… | Orden de comprobación y solución de cada error |

Para añadir una: crea `skills/posta-<nombre>/SKILL.md` (frontmatter con `name` igual a la carpeta y una `description` que diga qué hace y **cuándo usarla**). El test `skills/skills_test.go` comprueba el formato.
