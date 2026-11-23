---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0012 — Plugins compilados en el ejecutable

## Contexto

Con un microkernel hay que decidir cómo se enchufa un plugin. Todos los plugins de la v1 los escribimos nosotros y deben funcionar en Linux, Windows y macOS.

## Decisión

Cada plugin es un paquete Go registrado al arrancar con `Register(kernel)` y una **ficha declarada en código**: identificador con espacio de nombres, versión, versión mínima del núcleo, capacidades solicitadas y eventos suscritos. Los permisos se derivan de las capacidades; un plugin nunca se los concede a sí mismo. Reglas tomadas de Haga-harness: test de neutralidad del núcleo, implementación falsa y batería de conformidad por puerto, catálogo cerrado de errores.

## Consecuencias

**Positivas**

- Un solo ejecutable, con comprobación de tipos y sin protocolo interno.
- Activar o desactivar plugins existentes no requiere recompilar.

**Negativas / costes**

- Añadir un plugin nuevo requiere recompilar.

## Alternativas descartadas

- **Paquete `plugin` nativo de Go:** no funciona en Windows.
- **Plugins como procesos separados (estilo HashiCorp go-plugin):** complejidad sin beneficio hoy; queda para terceros (#30).

## Referencias

- [Documento de diseño, sección 3](../diseno.md#3-decisiones-de-diseño) — decisión D12
