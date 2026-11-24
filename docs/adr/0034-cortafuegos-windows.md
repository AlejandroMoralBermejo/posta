---
status: accepted
date: 2026-11-24
supersedes: null
---

# ADR 0034 — Cortafuegos de Windows

## Contexto

La primera vez que `posta.exe` escucha, Windows pregunta si dejarlo pasar por su cortafuegos.

Si el usuario marca solo «redes públicas», Windows crea un permiso para las públicas y **bloqueos** para las privadas. Windows clasifica la red de Tailscale como privada, y en Windows un bloqueo gana a un permiso. El resultado es que los demás equipos reciben un timeout.

Además, `service status` daba «en marcha»: el ping que se hace a sí mismo no pasa por el filtro de entrada. Así pasó en el PC de sobremesa (#98).

Abrir el cortafuegos exige permisos de administrador, y Posta funciona sin ellos (ADR 0018).

## Decisión

- **`posta service firewall`** lee las reglas de entrada de `posta.exe` y la de Posta. Leer no necesita administrador. Responde con uno de tres estados: permitido, BLOQUEADO (con qué reglas) o sin regla.
- **`posta service firewall fix`** se ejecuta elevado: Windows muestra su ventana de permisos (UAC) y decide el humano. Si acepta:
  - quita los **bloqueos de entrada** de `posta.exe`;
  - (re)crea **una** regla con nombre fijo (`Posta-Tailscale`, «Posta (Tailscale)»): entrada, TCP, el puerto de Posta, solo `posta.exe` y solo desde `100.64.0.0/10` y `fd7a:115c:a1e0::/48`.
  - Si se cancela el UAC, devuelve el código `canceled`.
- **`posta service firewall remove`** quita esa regla.
- **Integración:**
  - `service status` muestra el estado del cortafuegos en Windows;
  - `service install` avisa si no está bien;
  - `setup` ofrece arreglarlo **antes** de que aparezca el diálogo de Windows;
  - cambiar el puerto del servicio recuerda que hay que volver a ejecutar `fix`.
- **Diagnóstico desde el otro lado:** si un envío se queda sin respuesta (timeout, no un rechazo), el error `transport.unreachable` añade la pista de mirar el cortafuegos del otro equipo.
- **Guardián:** `service firewall fix|remove` son solo del humano, igual que los ajustes del servicio. Mirar el cortafuegos sí se permite al agente.

## Consecuencias

- Un solo comando arregla el caso típico, y abre solo lo que Posta necesita: nada fuera de Tailscale ni a otros puertos.
- Los scripts van codificados (`-EncodedCommand`), sin problemas de comillas en rutas como `O'Neil`.
- El permiso de las redes públicas que creó el diálogo se deja como está. Posta solo escucha en la IP de Tailscale, así que no expone nada más.
- Los tests simulan PowerShell. La prueba real se hace en el PC de sobremesa.

## Alternativas descartadas

- **Crear la regla sin preguntar en `service install`:** necesitaría administrador siempre y rompería el ADR 0018.
- **`netsh advfirewall`:** también funciona, pero los cmdlets `NetSecurity` permiten filtrar por programa y leer sin administrador de forma más fiable.
- **Filtrar por la interfaz (`-InterfaceAlias Tailscale`):** el nombre del adaptador puede cambiar. Los rangos de direcciones de Tailscale no cambian.

## Referencias

- Issue #98; ADR 0016 (protocolo de red), ADR 0018 (servicio sin administrador).
