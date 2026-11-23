package auth_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/auth"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
)

func TestSetAndVerify(t *testing.T) {
	path := filepath.Join(t.TempDir(), auth.FileName)
	errstest.AssertCode(t, auth.Verify(path, "loquesea1"), errs.AuthRequired)
	errstest.AssertCode(t, auth.Set(path, "corta"), errs.Invalid)
	if err := auth.Set(path, "correcto caballo batería"); err != nil {
		t.Fatal(err)
	}
	if err := auth.Verify(path, "correcto caballo batería"); err != nil {
		t.Fatalf("contraseña correcta rechazada: %v", err)
	}
	errstest.AssertCode(t, auth.Verify(path, "Correcto caballo batería"), errs.AuthInvalid)
	// Solo se guarda el hash: la contraseña no aparece en el archivo.
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "caballo") || !strings.Contains(string(b), "argon2id") {
		t.Fatalf("el archivo no debe contener la contraseña:\n%s", b)
	}
	if fi, _ := os.Stat(path); os.PathSeparator == '/' && fi.Mode().Perm()&0o077 != 0 {
		t.Fatalf("permisos %v", fi.Mode().Perm())
	}
	// Dos hashes de la misma contraseña son distintos (sal aleatoria).
	other := filepath.Join(t.TempDir(), auth.FileName)
	_ = auth.Set(other, "correcto caballo batería")
	b2, _ := os.ReadFile(other)
	if string(b) == string(b2) {
		t.Fatal("la sal debe ser aleatoria")
	}
}

func TestDamagedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), auth.FileName)
	_ = os.WriteFile(path, []byte("{roto"), 0o600)
	errstest.AssertCode(t, auth.Verify(path, "loquesea1"), errs.IntegrityBroken)
}
