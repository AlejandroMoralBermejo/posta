// Command posta es el ejecutable único: servicio residente, CLI y servidor MCP.
//
// Posta — Sistema Distribuido de Custodia, Transmisión y Coordinación del
// Conocimiento Contextual entre Agentes Cognitivos (ADR 0014).
package main

import (
	"fmt"
	"os"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(kernel.Version)
		return
	}
	fmt.Fprintln(os.Stderr, "uso: posta version")
	os.Exit(2)
}
