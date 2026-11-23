---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0016 — Protocolo de red entre dispositivos

## Contexto

El ADR 0008 eligió el Tailscale del sistema como transporte. Faltaba concretar cómo se habla por él (#12): el puerto, el formato, cómo se identifica al remitente, cómo viajan los errores y qué dependencia se usa.

## Decisión

- **Contrato del núcleo:** `ports/transport.Transport`, con estas operaciones:
  - `Self`
  - `Devices` (todos los dispositivos de la red, de confianza o no)
  - `Resolve` (por nombre corto, nombre completo o IP)
  - `Serve`
  - `Send`

  Lo comprueba la batería `transporttest`, que pasan tanto la red en memoria `transportfake` como el plugin real.
- **Protocolo:** HTTP/1.1 sobre la red Tailscale. Cada petición es `POST /posta/v1/<tipo>` con el cuerpo en JSON (máximo 8 MiB). El tipo sigue el formato `dominio.accion.vN`, por ejemplo `net.ping.v1`.
- **Puerto:** **7349** por defecto. Se cambia con `POSTA_PORT` o `--port`.
- **Escucha solo en la IP de Tailscale** de la máquina, nunca en `0.0.0.0`.
- **Identidad:** el servidor llama a `WhoIs` con la dirección de la conexión entrante y entrega al handler el nodo y el usuario. Una conexión que no se puede identificar se rechaza con `transport.unidentified` antes de llegar al handler.
  - El transporte solo garantiza *quién* envía. *Si se le hace caso* lo decide el emparejamiento (ADR 0010, #13).
- **Errores:** viajan como `{"code","message"}`, con el código del catálogo, y el otro extremo los reconstruye con ese mismo código.
  - Un error interno sin código viaja como `transport.remote_error` con un mensaje genérico, para que no se filtren rutas ni datos.
- **Dependencia:** el cliente oficial `tailscale.com/client/local` (v1.104), que resuelve el acceso a la LocalAPI en cada sistema: socket Unix en Linux y macOS, tubería con nombre en Windows.
- **Neutralidad:** el núcleo dice "dispositivos" y "red", nunca "Tailscale". Lo impuso el test de neutralidad, que detectó `Peers()` y un mensaje con "Tailscale".

## Consecuencias

**Positivas**

- La identidad del remitente no se puede suplantar, porque la da la red.
- HTTP se puede depurar con `curl`.
- Al no escuchar en la red local, Posta no queda expuesto fuera de Tailscale.

**Negativas / costes**

- **Go 1.27.4 o superior:** lo exige `tailscale.com` v1.104.
- **Binario más grande:** pasa de 17,7 a 21,9 MiB.
- En Windows, el cortafuegos puede pedir permiso la primera vez que Posta escucha.
- Sin respuesta, un dispositivo tarda hasta 15 segundos en darse por inalcanzable, porque algunos cortafuegos descartan las conexiones en silencio.

## Alternativas descartadas

- **gRPC:** añade generación de código y es más difícil de depurar, sin aportar nada a peticiones pequeñas.
- **Implementar a mano el acceso a la LocalAPI:** obligaría a mantener tres mecanismos, uno por sistema.
- **Escuchar en todas las interfaces y filtrar por IP:** expone el puerto en la red local.

## Referencias

- [ADR 0008](0008-transporte-tailscale.md), [ADR 0010](0010-seguridad-cuatro-capas.md)
- Issue #12; guía de prueba: [docs/instalacion.md](../instalacion.md)
