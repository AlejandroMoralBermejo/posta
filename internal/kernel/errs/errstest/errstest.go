// Package errstest ofrece ayudas de test para comprobar códigos de error.
package errstest

import (
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
)

// AssertCode falla el test si err no lleva el código want.
func AssertCode(t testing.TB, err error, want errs.Code) {
	t.Helper()
	if err == nil {
		t.Fatalf("se esperaba un error con código %s, no hubo error", want)
	}
	got, ok := errs.CodeOf(err)
	if !ok {
		t.Fatalf("se esperaba código %s, el error no tiene código: %v", want, err)
	}
	if got != want {
		t.Fatalf("código = %s, se esperaba %s (%v)", got, want, err)
	}
}
