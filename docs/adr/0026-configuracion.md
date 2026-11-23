---
status: accepted
date: 2026-11-23
supersedes: null
---

# ADR 0026 — Configuración e interruptores de seguridad

## Contexto

Posta se configuraba solo con variables de entorno. El Piloto quiere personalizarlo todo, también la seguridad, desde la CLI y desde el panel. Riesgo: una configuración que el agente pueda editar le permitiría bajarse la seguridad a sí mismo.

## Decisión

- **`config.toml`** (TOML, el estándar de las herramientas de terminal):
  - Linux: `$XDG_CONFIG_HOME/posta` o `~/.config/posta`;
  - macOS: `~/Library/Application Support/posta`;
  - Windows: `%APPDATA%\posta`;
  - o `POSTA_CONFIG_DIR`.

  Se gestiona con `posta config [show|path|get|set]`.
- **Claves:**

  | Clave | Defecto | Efecto |
  |---|---|---|
  | `servicio.puerto` | 7349 | Puerto del servicio (`POSTA_PORT` tiene prioridad) |
  | `servicio.arranque_automatico` | sí | Al cambiarla instala o quita el arranque automático |
  | `buzon.purgar_al_reiniciar` | sí | Si no, lo recibido sobrevive al reinicio |
  | `buzon.proyecto_por_defecto` | — | Proyecto fuera de un repositorio git |
  | `seguridad.perfil` | equilibrado | estricto / equilibrado / relajado; ajusta los interruptores |
  | `seguridad.pedir_aprobacion` | sí | Pedir aprobación tras recibir contenido externo |
  | `seguridad.mis_dispositivos_son_externos` | sí | Si no, lo de dispositivos de tu misma cuenta no contamina |
  | `seguridad.permitir_confiar` | sí | Si no, `/confiar` no concede nada |
  | `seguridad.aceptar_emparejamientos` | sí | Si no, se rechazan las solicitudes nuevas |
  | `seguridad.auditoria` | sí | Registrar los eventos de seguridad |

  - Perfil **estricto**: sin `/confiar` y sin emparejamientos nuevos.
  - Perfil **relajado**: tus dispositivos no contaminan.
  - Cambiar un interruptor a mano deja el perfil en `personalizado`.
- **Núcleo NO configurable** (no tiene clave):
  - el envoltorio;
  - el filtro de emparejamiento;
  - el bloqueo de la autoconfianza;
  - la protección de la configuración, de los hooks y de los datos;
  - el saneado de texto.

  Apagar la aprobación no abre lo protegido.
- **Protección:** el directorio de configuración es una ruta protegida del guardián, así que el agente contaminado no puede editarla. Cada cambio publica `config.cambiada.v1` en la auditoría, incluido el que desactiva la auditoría: el bus se crea con la configuración anterior.
- **Fallo seguro:**
  - un archivo inválido o con claves desconocidas **no se ignora**: se usan los valores por defecto y se avisa;
  - `config set` no sobrescribe un archivo que no entiende;
  - si no se puede averiguar tu cuenta, todo contamina.
- La configuración se relee en cada uso, así que los cambios valen al momento. El puerto es la excepción: se aplica al reiniciar el servicio.
- **Precisión del guardián:** en las herramientas de archivos, las rutas protegidas se comparan con la **ruta de destino**, no con el contenido. Escribir código que menciona una ruta no es tocarla. En los comandos sigue contando todo el texto.

## Consecuencias

**Positivas**

- Personalización completa sin abrir una vía para que el agente se baje la seguridad.

**Negativas / costes**

- Los modos permisivos son responsabilidad de quien los activa. El perfil relajado confía en todos tus dispositivos: si uno se compromete, el agente actuaría sin preguntar.
- Una dependencia más (BurntSushi/toml).
- El alias del dispositivo queda para una issue aparte, porque cambia el protocolo de emparejamiento.

## Referencias

- [ADR 0023](0023-guardian-de-contaminacion.md), [ADR 0024](0024-auditoria.md)
- Issue #72
