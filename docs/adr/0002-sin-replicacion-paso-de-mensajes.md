---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0002 — Sin replicación: contextos explícitos y paso de mensajes

## Contexto

Engram sincroniza replicando su base de datos (chunks por git o Engram Cloud). Su código de sincronización es muy complejo (unas 18.000 líneas entre almacenamiento y sync) y ha tenido fallos recurrentes: ediciones perdidas (#2307), borrados que resucitan (#2222). Resuelve conflictos por "último en aplicarse gana". El caso de uso real del Piloto no es mantener copias idénticas, sino traspasar trabajo entre máquinas y coordinar agentes.

## Decisión

Cada dispositivo es dueño de su memoria. Los contextos se **envían o solicitan explícitamente** (semántica de copia). Tras el traspaso, los agentes se coordinan **solo por mensajes**, sin estado compartido. Todos los dispositivos son pares simétricos y los agentes pueden trabajar a la vez.

## Consecuencias

**Positivas**

- Desaparecen los conflictos de sincronización: no hay nada que fusionar.
- Modelo idéntico a la colaboración humana: "te paso lo que sé y luego hablamos".
- Cada componente es dueño de su estado (modelo de actores).

**Negativas / costes**

- Un dispositivo no ve automáticamente lo que aprendió otro; hay que pedirlo o enviarlo.

## Alternativas descartadas

- **Replicación completa (estilo Engram sync/cloud):** complejidad y fallos documentados.
- **CRDT con cr-sqlite:** requiere CGO, rompe el ejecutable sin dependencias de C; proyecto poco mantenido.
- **Tablero de tareas compartido:** reintroduce estado compartido sin necesidad.

## Referencias

- [Documento de diseño, sección 3](../diseno.md#3-decisiones-de-diseño) — decisión D2
