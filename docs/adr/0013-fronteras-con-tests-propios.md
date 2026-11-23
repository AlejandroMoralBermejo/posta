---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0013 — Fronteras de arquitectura impuestas con tests propios

## Contexto

El ADR 0011 exige que las fronteras del microkernel las imponga el código, no la convención (lección de Turing). Reglas: el núcleo no importa plugins ni adaptadores; un plugin no importa otros plugins ni adaptadores; un adaptador no importa plugins ni otros adaptadores; nadie importa `cmd/`. Además, el núcleo no debe **nombrar** a ningún plugin (test de neutralidad, tomado de Haga-harness). La issue #4 proponía evaluar `depguard` frente a `go-arch-lint`.

## Decisión

Las reglas se implementan como **tests Go propios** en `internal/archtest`, que se ejecutan con `go test ./...` en Linux, Windows y macOS:

- `ImportViolations`: analiza la salida de `go list -json ./...` (incluidos los imports de tests).
- `NeutralityViolations`: recorre el AST de `internal/kernel` y falla si un identificador o una cadena contiene el nombre de un plugin o adaptador (los nombres se descubren de `plugins/*` y `adapters/*`; los comentarios se ignoran).
- `ADRViolations`: valida nombre de archivo, `status`, `supersedes` e indexado de cada ADR.

Cada violación lleva un código de un catálogo cerrado (`ARCH-*`, `ADR-*`) y los tests de las reglas comprueban códigos, no mensajes. `golangci-lint` se mantiene para el lint general.

## Consecuencias

**Positivas**

- Expresa con exactitud "un plugin puede importar sus propios subpaquetes pero no los de otro plugin", sin una regla por plugin.
- Sin herramientas ni configuración externas; funciona igual en los tres sistemas y en local con `go test`.
- Los casos negativos se prueban con datos sintéticos.

**Negativas / costes**

- Mantenemos unas 200 líneas de código de comprobación.

## Alternativas descartadas

- **depguard (vía golangci-lint):** sus reglas se aplican por patrón de archivo; para prohibir "otro plugin" permitiendo el propio hace falta una regla por plugin que hay que actualizar a mano.
- **go-arch-lint:** declarativo y potente, pero añade una herramienta y un formato de configuración más para un conjunto de reglas pequeño.

## Referencias

- [ADR 0011 — Microkernel](0011-microkernel.md)
- [Documento de diseño, sección 4.2](../diseno.md#42-reglas-de-dependencia)
- Código: `internal/archtest/`
