package claudecode_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/AlejandroMoralBermejo/posta/adapters/claudecode"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/untrusted"
)

// En las herramientas de archivos cuenta la ruta de destino, no lo que se
// escribe: mencionar una ruta protegida en código no es tocarla.
func TestFileToolsAreJudgedByTheirTargetPath(t *testing.T) {
	settings := "/home/a/" + ".claude/" + "settings.json"
	mention := call("Write", map[string]string{"file_path": "/repo/internal/cli/cli.go", "content": `out := []string{"` + settings + `"}`})
	if claudecode.Classify(mention, protected).ProtectedTarget {
		t.Fatal("escribir código que menciona la ruta no es tocarla")
	}
	edit := call("Edit", map[string]string{"file_path": settings, "old_string": "a", "new_string": "b"})
	if !claudecode.Classify(edit, protected).ProtectedTarget {
		t.Fatal("editar el archivo protegido sí es tocarlo")
	}
	// En los comandos cuenta todo el texto: un comando que la menciona puede tocarla.
	if !claudecode.Classify(call("Bash", map[string]string{"command": "rm " + settings}), protected).ProtectedTarget {
		t.Fatal("un comando que menciona la ruta protegida debe contar")
	}
}

func TestTaintSourcesIncludeTheOwnerAccount(t *testing.T) {
	wrapped := untrusted.Wrap(untrusted.Content{Kind: "mensaje", Origin: "pc", User: "Ana@Example.com", ReceivedAt: time.Now(), Trusted: true, Body: "hola"})
	resp, _ := json.Marshal(map[string]string{"stdout": wrapped})
	got := claudecode.TaintSources(resp)
	if len(got) != 1 || got[0].Device != "pc" || got[0].User != "ana@example.com" {
		t.Fatalf("TaintSources = %+v", got)
	}
}
