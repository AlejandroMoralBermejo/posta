package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReplaceExecutableAndCleanup(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "posta")
	_ = os.WriteFile(exe, []byte("viejo"), 0o755)
	newBin := filepath.Join(dir, "nuevo")
	_ = os.WriteFile(newBin, []byte("nuevo"), 0o755)
	// Restos de actualizaciones anteriores.
	_ = os.WriteFile(exe+".old", []byte("x"), 0o755)
	_ = os.WriteFile(exe+".old-123", []byte("x"), 0o755)
	if err := replaceExecutable(exe, newBin); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "nuevo" {
		t.Fatalf("binario = %q", b)
	}
	cleanupOldExecutables(exe)
	if m, _ := filepath.Glob(exe + ".old*"); len(m) != 0 {
		t.Fatalf("restos sin limpiar: %v", m)
	}
}
