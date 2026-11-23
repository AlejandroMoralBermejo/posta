// Package kernel es el núcleo del sistema (ADR 0011): memoria, eventos,
// registro de plugins, permisos y guardián de seguridad.
//
// Regla: este paquete nunca importa ni nombra a un plugin ni a un adaptador.
package kernel

// Version es la versión del núcleo. Los plugins declaran la versión mínima
// que necesitan (ADR 0012).
const Version = "0.0.0"
