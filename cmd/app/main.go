// Command app es el ejecutable único: servicio residente, CLI y servidor MCP.
//
// "app" es un nombre provisional hasta resolver el nombre del proyecto (#5).
package main

import (
	"fmt"
	"os"

	"github.com/AlejandroMoralBermejo/Engram-mejorado/internal/kernel"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(kernel.Version)
		return
	}
	fmt.Fprintln(os.Stderr, "uso: app version")
	os.Exit(2)
}
