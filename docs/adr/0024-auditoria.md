---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0024 — Auditoría encadenada

## Contexto

La cuarta capa de seguridad del ADR 0010 es la **auditoría**: poder reconstruir qué pasó (quién se emparejó, quién fue rechazado, qué sesión recibió contenido externo, quién concedió `/confiar` y qué bloqueó el guardián) y saber si alguien ha manipulado ese registro.

## Decisión

- **Plugin `posta.auditoria`** (`plugins/audit`): se suscribe a los eventos de seguridad del catálogo:
  - `par.emparejado.v1`, `par.revocado.v1`;
  - `par.rechazado.v1`, nuevo: una petición protegida de un dispositivo sin confianza;
  - `guardian.contaminada.v1` (una vez por sesión y origen);
  - `guardian.confianza.v1` (cada `/confiar`);
  - `guardian.decision.v1` (cada ask o deny del guardián);
  - `nodo.arrancado.v1`.
- **No pide ninguna capacidad:** no lee memoria ni usa la red.
- **Registro de solo añadir** (`audit.db`). Cada entrada guarda el hash SHA-256 de la anterior junto con su propio contenido.
  - Borrar, modificar o reordenar entradas rompe la cadena.
  - `posta audit verify` lo detecta con `integrity.broken`.
  - Varios procesos escriben a la vez (hooks, servicio, CLI). Una transacción inmediata serializa la lectura del último hash y la inserción.
- **Un fallo de la auditoría no afecta al núcleo:**
  - el bus aísla a los suscriptores;
  - si `audit.db` no se puede abrir, todo sigue funcionando sin auditoría;
  - **nunca cambia una decisión del guardián**.
- `posta audit [--event E] [--since 24h] [--text T] [--limit N]` y `posta audit verify`.

## Consecuencias

**Positivas**

- Rastro verificable de todo lo relevante para la seguridad, incluidos los intentos de autoconcederse confianza (decisiones `deny`).

**Negativas / costes**

- **La cadena detecta la manipulación, pero no la impide.** Quien controle la cuenta del usuario puede reescribir la cadena entera. Para eso haría falta anclar el último hash fuera del equipo, por ejemplo en otro dispositivo emparejado: posible mejora en M7.
- Mientras la sesión está contaminada, el guardián impide que el agente toque los datos de Posta. `audit.db` está entre ellos.

## Referencias

- [ADR 0010](0010-seguridad-cuatro-capas.md), [ADR 0023](0023-guardian-de-contaminacion.md)
- Issue #18
