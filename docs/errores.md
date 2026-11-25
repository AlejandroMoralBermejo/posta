# Catálogo de códigos de error

Fuente: `internal/kernel/errs`. Un `errs.Code` solo se puede crear dentro de ese paquete, así que **todo código usado está en el catálogo por construcción**. Un test comprueba que esta tabla y el catálogo coinciden.

Reglas:
- Los tests comprueban **códigos** (`errstest.AssertCode`), nunca mensajes.
- Los códigos son estables: no se renombran. Si cambia el significado, se crea uno nuevo.
- Formato: `dominio.nombre_en_snake`.

## Códigos

| Código | Significado | Salida CLI | Error MCP |
|---|---|---|---|
| `internal` | Error interno inesperado | 1 | -32603 |
| `invalid_input` | Entrada inválida | 4 | -32602 |
| `timeout` | Se agotó el tiempo de espera sin novedades | 7 | -32004 |
| `canceled` | El humano canceló la operación (por ejemplo, en la ventana de permisos del sistema) | 6 | -32003 |
| `storage.not_found` | La memoria o sesión no existe | 3 | -32001 |
| `storage.invalid_input` | Datos de memoria o sesión inválidos | 4 | -32602 |
| `storage.conflict` | La operación choca con el estado actual (por ejemplo, sesión ya cerrada) | 5 | -32009 |
| `storage.failure` | Fallo del almacenamiento subyacente | 1 | -32603 |
| `integrity.broken` | El registro no supera la verificación de integridad (alterado o dañado) | 5 | -32009 |
| `auth.required` | Hace falta la contraseña de Posta, escrita por el humano en una terminal | 6 | -32003 |
| `auth.invalid` | La contraseña de Posta no es correcta | 6 | -32003 |
| `event.unknown` | El evento no existe en el catálogo | 4 | -32602 |
| `event.handler_failed` | Un suscriptor falló al procesar un evento | 1 | -32603 |
| `plugin.invalid_manifest` | La ficha del plugin es inválida | 4 | -32602 |
| `plugin.duplicate_id` | Ya hay un plugin registrado con ese id | 5 | -32009 |
| `plugin.version_incompatible` | El plugin requiere una versión del núcleo más nueva | 5 | -32009 |
| `plugin.unknown_capability` | El plugin pide una capacidad que no existe | 4 | -32602 |
| `plugin.capability_denied` | El plugin no tiene concedida esa capacidad | 6 | -32003 |
| `plugin.no_provider` | Ningún plugin activo proporciona ese servicio | 7 | -32004 |
| `transport.unavailable` | La red entre dispositivos no está disponible o no tiene sesión iniciada | 7 | -32004 |
| `transport.unidentified` | No se pudo identificar al remitente en la red | 6 | -32003 |
| `transport.peer_not_found` | No hay ningún dispositivo con ese nombre en la red | 3 | -32001 |
| `transport.unreachable` | El dispositivo no responde (apagado, sin Posta o sin red) | 7 | -32004 |
| `transport.self` | El destino es este mismo dispositivo sin una sesión concreta (o tu propia sesión) | 4 | -32602 |
| `session.unknown` | No hay ninguna sesión con ese id o nombre en el dispositivo de destino | 3 | -32001 |
| `beacon.unknown` | Ninguno de tus dispositivos tiene una baliza activa con ese código | 3 | -32001 |
| `transport.unknown_kind` | El dispositivo remoto no atiende ese tipo de petición | 4 | -32602 |
| `peer.not_trusted` | El dispositivo no está emparejado o se revocó su confianza | 6 | -32003 |
| `peer.not_found` | No hay ningún par ni solicitud con ese nombre | 3 | -32001 |
| `peer.self` | Un dispositivo no puede emparejarse consigo mismo | 4 | -32602 |
| `peer.too_many_requests` | Hay demasiadas solicitudes de emparejamiento pendientes | 7 | -32004 |
| `transport.remote_error` | El dispositivo remoto devolvió un error sin código conocido | 1 | -32603 |

## Códigos de salida de la CLI

| Salida | Significado |
|---|---|
| 0 | Correcto |
| 1 | Error interno |
| 2 | Uso incorrecto del comando |
| 3 | No encontrado |
| 4 | Entrada inválida |
| 5 | Conflicto (estado, versión, duplicado) |
| 6 | Denegado (permisos, confianza, guardián) |
| 7 | No disponible (red caída, dispositivo apagado, servicio ausente) |

## Errores MCP

Siguen JSON-RPC 2.0: `-32602` parámetros inválidos, `-32603` error interno y el rango de aplicación `-32000` a `-32099` (`-32001` no encontrado, `-32003` denegado, `-32004` no disponible, `-32009` conflicto). El código de Posta viaja además en `error.data.code`.

Los códigos de los milestones siguientes (`peer.*`, `guard.*`…) se añaden con las issues que los usan.
