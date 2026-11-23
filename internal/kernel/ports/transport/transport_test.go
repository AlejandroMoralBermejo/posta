package transport_test

import (
	"fmt"
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
)

func TestSuggestSimilarDeviceNames(t *testing.T) {
	devs := []transport.Peer{{Name: "alejandro-portatil"}, {Name: "pc"}, {Name: "vpscontavo"}, {Name: "redmi-note-10-5g"}}
	cases := map[string]string{
		"portatil":   "[alejandro-portatil]",
		"PORTATIL":   "[alejandro-portatil]",
		"pcc":        "[pc]",
		"vps":        "[vpscontavo]",
		"impresora":  "[]",
		"pc":         "[]", // coincide exacto: no es una sugerencia
		"vpscontavi": "[vpscontavo]",
	}
	for name, want := range cases {
		if got := fmt.Sprint(transport.Suggest(devs, name)); got != want {
			t.Errorf("Suggest(%q) = %s, se esperaba %s", name, got, want)
		}
	}
	errstest.AssertCode(t, transport.NotFound(devs, "portatil"), errs.TransportPeerNotFound)
}
