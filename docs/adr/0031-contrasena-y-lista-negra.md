---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0031 — Contraseña de Posta y lista negra

## Contexto

El guardián impide que los agentes **con Posta instalado** concedan confianza o bajen la seguridad (ADR 0030). Quedan tres vías sin cubrir:
- un agente o script **sin** los hooks de Posta (Codex, Gemini CLI, un script cualquiera);
- un plugin que no llegó a cargar, que es un fallo abierto;
- un agente que simula una terminal con `script -c` para «confirmar».

El Piloto propuso una contraseña para estas acciones y una lista negra.

## Decisión

- **Contraseña de Posta**, que piden:
  - poner un dispositivo en la lista dorada;
  - aceptar dispositivos;
  - sacar a un dispositivo de la lista negra;
  - los cambios `seguridad.*`;
  - cambiar la propia contraseña.
- **Solo se guarda su hash** (`contrasena.json`, argon2id con 19 MiB, 2 pasadas y sal aleatoria; permisos 0600). **No se cifra la contraseña**: cifrarla exigiría guardar también la clave, y quien leyera el archivo tendría ambas.
- **Solo la escribe el humano:** en la CLI, sin eco y **solo desde una terminal real** (nunca por argumento ni por tubería); en el panel, en un modal que no la muestra. Sin terminal, la respuesta es `auth.required`.
- **Fallos:** la respuesta es `auth.invalid`, con 1 s de espera contra la fuerza bruta y registro `auth.fallida.v1` en la auditoría. Crearla o cambiarla registra `auth.establecida.v1`.
- **`posta install`** recuerda crearla si no existe (`posta auth set`).
- **Lista negra:** `peers block|unblock` y la tecla `b` del panel.
  - Rechaza sin avisar las solicitudes de emparejamiento y todo lo demás del dispositivo. Vale también para uno aún desconocido.
  - **Bloquear no pide contraseña**, porque endurece la seguridad; **desbloquear sí**.
  - Se audita como `par.bloqueado.v1`.
- **Los agentes no pueden** bloquear ni desbloquear dispositivos, ni crear la contraseña. Un agente engañado podría aislar al Piloto bloqueando su PC, o fijar una contraseña antes que él. El guardián los bloquea siempre (patrones de la CLI).

## Consecuencias

**Positivas**

- Defensa en profundidad **en la propia CLI**: no depende de que el agente tenga instalados los hooks de Posta.

**Negativas / costes**

- No protege frente a quien controle **toda la cuenta** del usuario (podría sustituir el binario ni borrar el archivo). Es el mismo límite que la cadena de auditoría.
- Si se olvida la contraseña, hay que borrar `contrasena.json` a mano y crearla de nuevo. Queda en la auditoría.
- Un paso más al aceptar dispositivos o tocar la seguridad, que es justo lo que se busca.

## Referencias

- [ADR 0026](0026-configuracion.md), [ADR 0030](0030-lista-dorada.md)
- Issue #85
