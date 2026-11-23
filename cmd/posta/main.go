// Command posta es el ejecutable único: servicio residente, CLI y servidor MCP.
//
// Posta — Sistema Distribuido de Custodia, Transmisión y Coordinación del
// Conocimiento Contextual entre Agentes Cognitivos (ADR 0014).
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/AlejandroMoralBermejo/posta/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.Run(ctx, os.Args[1:], cli.System())
	stop()
	os.Exit(code)
}
