// Package claudecode es el adaptador de Posta para Claude Code (ADR 0006).
//
//   - Install / Uninstall: añade o quita los hooks de sesión en
//     settings.json (con copia de seguridad) y registra el servidor MCP con
//     `claude mcp add --scope user`.
//   - Hooks: traducen SessionStart / SessionEnd de Claude Code a los casos de
//     uso de sesión del núcleo; SessionStart devuelve el contexto del
//     proyecto, que Claude Code inyecta en la conversación.
//
// Todo lo específico de Claude Code vive en este paquete.
package claudecode
