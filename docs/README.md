# Documentación

| Documento | Contenido |
|---|---|
| [diseno.md](diseno.md) | Documento de diseño: visión, decisiones, arquitectura, modelo de datos, flujos y seguridad. **Fuente de verdad.** |
| [presentacion/presentacion.html](presentacion/presentacion.html) | Presentación por niveles de zoom (7 lentes): de qué es el sistema hasta cada plugin. Se abre en el navegador; ← → para navegar |
| [instalacion.md](instalacion.md) | Instalar Posta desde el código en Linux, macOS o Windows y probar la red |
| [errores.md](errores.md) | Catálogo cerrado de códigos de error, salidas de CLI y errores MCP |
| [adr/](adr/) | Registros de decisiones de arquitectura (ADR), uno por decisión, con estado y "reemplaza a" |

## Reglas

- Todo cambio de diseño se refleja en `diseno.md` y en un ADR.
- Un ADR nunca se borra: si una decisión cambia, se crea uno nuevo que lo reemplaza y el anterior pasa a estado "Reemplazado".
