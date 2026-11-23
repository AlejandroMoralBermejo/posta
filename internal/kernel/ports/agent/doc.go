// Package agent define el puerto de integración con agentes (ADR 0006).
//
// Cada agente (Claude Code hoy; Codex, OpenCode… más adelante) tiene un
// adaptador en adapters/<agente> que sabe instalar Posta en su
// configuración y traducir sus eventos de sesión a los casos de uso del
// núcleo. Nada específico de un agente entra en el núcleo.
package agent

import "context"

// InstallOptions configura una instalación.
type InstallOptions struct {
	Binary    string // ruta absoluta del ejecutable de posta
	ConfigDir string // directorio de configuración del agente (vacío: el de por defecto)
	DryRun    bool   // describir los cambios sin aplicarlos
	SkipMCP   bool   // no registrar el servidor MCP
}

// Report describe lo que hizo (o haría) una instalación.
type Report struct {
	Changes []string
	Notes   []string
}

// Installer instala y desinstala Posta en un agente. Ambas operaciones son
// idempotentes y hacen copia de seguridad de lo que modifican.
type Installer interface {
	Name() string
	Install(ctx context.Context, opts InstallOptions) (Report, error)
	Uninstall(ctx context.Context, opts InstallOptions) (Report, error)
}
