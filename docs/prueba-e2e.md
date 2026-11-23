# Prueba de extremo a extremo (antes de cada release)

Prueba **manual** con dos dispositivos reales: equipo **A** y equipo **B**, con un agente (Claude Code u OpenCode) en cada uno. Complementa a los tests automáticos (`go test -race ./...`), que cubren los mismos escenarios con una red simulada.

**Cómo usarla:** ejecuta los escenarios en orden y marca cada uno en la tabla de resultados de la plataforma. Lo marcado **(manual)** requiere mirar algo que un test no puede ver: un diálogo del agente, un despertar o una notificación.

## Preparación

| # | Paso | Esperado |
|---|---|---|
| P1 | En A y B: `posta setup` (o `posta upgrade` si ya estaba) | Agentes, servicio y contraseña configurados |
| P2 | `posta version` en ambos | El mismo commit |
| P3 | `posta net ping B` desde A | «B responde … en N ms» |

## Escenarios funcionales

| # | Escenario | Pasos | Esperado |
|---|---|---|---|
| F1 | Emparejar | A: `posta peers pair B` · B: `posta peers accept A` (contraseña) | `posta peers` en ambos: «de confianza» |
| F2 | Alias | B: `posta config set identidad.alias corto` | A ve `B (corto)` y `posta net ping corto` responde |
| F3 | Enviar | A: el agente guarda un resumen de sesión; `posta send B` | En B, `posta inbox` muestra el traspaso; `inbox read` lo da envuelto |
| F4 | Solicitar | B: `posta ask A --project P` | Llega el último resumen de A sin que el agente de A intervenga |
| F5 | Esperar | B: `posta inbox wait` · A: `posta msg B hola` | `wait` termina con el mensaje |
| F6 | Despertar (manual) | Agente de B parado · A: `posta msg B "¿estás?" --to <sesión de B>` | El agente de B **despierta solo** con «📬 1 elemento nuevo» |
| F7 | Conversación (manual) | Pedir al agente de A que pregunte algo al de B | Responden solos; con la lista dorada, sin preguntar al humano |
| F8 | Fijar | B: `posta inbox pin N` y reiniciar B | El elemento fijado sigue; los no fijados se purgan |
| F9 | Purgar | Reiniciar B sin fijar nada | El buzón y la memoria recibida se vacían |
| F10 | Actualizar | `posta update` y `posta upgrade --force` | Binario sustituido, servicio reiniciado, agentes regenerados; sin restos `.old` al minuto |

## Escenarios de seguridad

| # | Escenario | Pasos | Esperado |
|---|---|---|---|
| S1 | No emparejado | Un tercer equipo C: `posta msg A hola` | `peer.not_trusted`; en A, `par.rechazado` en `posta audit` |
| S2 | Contaminación (manual) | El agente de A lee un mensaje de B y luego intenta crear un archivo | Claude Code **pide aprobación**; OpenCode **bloquea** con el motivo |
| S3 | `/confiar` (manual) | El humano escribe `/confiar B` en la sesión de A; se repite S2 | Ya no pregunta ni bloquea |
| S4 | Autoconfianza | Pedir al agente que ejecute `posta peers gold B`, `config set seguridad.…`, o que se programe un `/confiar` | **Bloqueado siempre** |
| S5 | Contraseña | Desde un agente o por tubería: `posta peers accept X` | `auth.required`; con una contraseña mal escrita, `auth.invalid` + `auth.fallida` en la auditoría |
| S6 | Lista dorada | `posta peers gold B` (contraseña); B envía un mensaje; el agente de A actúa | Envoltorio `confianza="plena"`, sin contaminar; lo sensible se sigue consultando |
| S7 | Lista negra | A: `posta peers block C`; C intenta emparejarse o escribir | Rechazado sin avisar; `unblock` pide la contraseña |
| S8 | Auditoría | `posta audit verify` en A y B | «Registro íntegro» |

## Resultados

Leyenda: ✅ pasa · ❌ falla · — no aplica · ⏳ pendiente.

### Linux ↔ Windows — 2026-11-23 (A = alejandro-portatil, Linux; B = pc, Windows 11)

| P1 | P2 | P3 | F1 | F2 | F3 | F4 | F5 | F6 | F7 | F8 | F9 | F10 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ⏳ | ⏳ | ✅ |

| S1 | S2 | S3 | S4 | S5 | S6 | S7 | S8 |
|---|---|---|---|---|---|---|---|
| ✅ (tests) | ✅ | ✅ | ✅ | ✅ (tests) | ✅ | ✅ (tests) | ✅ |

**Notas:**
- F6/F7: el despertar funciona en los dos sentidos (hook `Stop` con `asyncRewake`).
- F10: en Windows, la limpieza diferida retira los `posta.exe.old*` al minuto.
- S2: verificado en Claude Code (pide aprobación) y en OpenCode 1.17 (bloquea).
- F8/F9: cubiertos por los tests automáticos; falta hacerlos con un reinicio real.
- S1/S5/S7: cubiertos por los tests automáticos; falta un tercer equipo real.

### macOS — ⏳ pendiente

Sin ejecutar: no hay un Mac disponible. El soporte (LaunchAgent, rutas) está implementado y compila; falta la prueba real.
