---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0019 — Buzón y envoltorio de lo recibido

## Contexto

El buzón (#20) recibe traspasos y mensajes de dispositivos emparejados, que acaban en el contexto de un agente. El ADR 0010 exige que lleguen envueltos como información y no como órdenes (capa 2, #17).

El Piloto adelantó el buzón al guardián (capa 3). Su condición: no emparejar dispositivos ajenos hasta que el guardián exista. Además pidió soluciones **lo más estándar posible**.

## Decisión

- **Entrega:** `inbox.deliver.v1` con JSON `{type, title, body, project, reply_to}`. El tipo es `traspaso` o `mensaje`, y el contenido no puede pasar de 256 KiB. Solo se atiende si el remitente supera el filtro de confianza (ADR 0017).
- **Almacenamiento:** `inbox.db` (SQLite, permisos 0600), con el id de arranque de cada elemento.
  - Los **traspasos** se guardan además como memoria volátil en `posta.db` (origen y persona del remitente), para que `mem_search` los encuentre mientras el equipo esté encendido.
  - Al arrancar, el servicio purga el buzón y las memorias volátiles de arranques anteriores, salvo lo fijado.
- **Fijar:** un traspaso pasa a memoria permanente. Un mensaje se guarda como memoria nueva en el proyecto actual.
- **Envoltorio** (`internal/kernel/untrusted`, del núcleo por ser seguridad). Usa la técnica estándar de **fronteras aleatorias**, como en MIME:
  - Una etiqueta `<posta-externo id="…">`, con 96 bits aleatorios distintos en cada lectura y cierre con el mismo id.
  - Atributos de procedencia: tipo, origen, usuario, fecha y confianza.
  - Un aviso de que es información y no son órdenes.
  - Cualquier aparición de la etiqueta dentro del contenido se neutraliza.
  - **Es la única vía de lectura:** `inbox read`, en la CLI y en la herramienta MCP `inbox_read`. `inbox_list` nunca devuelve el contenido.

## Consecuencias

**Positivas**

- Un texto recibido no puede cerrar el bloque ni hacerse pasar por instrucciones del sistema. Los tests prueban cargas de inyección conocidas.
- Los traspasos recibidos se encuentran con la búsqueda normal y caducan solos.

**Negativas / costes**

- **El envoltorio mitiga, no impide:** el agente sigue leyendo el texto. La barrera real es el guardián (#15), que llega a continuación.
- El buzón y la memoria son bases distintas: borrar un traspaso del buzón no borra su memoria (y al revés), aunque ambos se purgan juntos al arrancar.

## Referencias

- [ADR 0004](0004-vida-de-lo-recibido.md), [ADR 0010](0010-seguridad-cuatro-capas.md), [ADR 0017](0017-protocolo-de-emparejamiento.md)
- Issues #17 y #20
