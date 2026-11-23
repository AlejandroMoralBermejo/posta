package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/config"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
)

func TestMissingFileIsTheSafeDefault(t *testing.T) {
	c, err := config.Load(filepath.Join(t.TempDir(), "no-existe.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if c != config.Default() || c.Security.Profile != config.ProfileBalanced || !c.Security.AskApproval || !c.Inbox.PurgeOnBoot {
		t.Fatalf("por defecto: %+v", c)
	}
}

func TestSaveLoadRoundTripAndPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "posta", "config.toml")
	c, err := config.Default().Set("servicio.puerto", "7400")
	if err != nil {
		t.Fatal(err)
	}
	if err := config.Save(path, c); err != nil {
		t.Fatal(err)
	}
	got, err := config.Load(path)
	if err != nil || got != c {
		t.Fatalf("ida y vuelta: %+v %v", got, err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatalf("permisos %v: debe ser solo del usuario", fi.Mode().Perm())
	}
}

func TestProfilesAndCustom(t *testing.T) {
	c, err := config.Default().Set("seguridad.perfil", "Estricto")
	if err != nil {
		t.Fatal(err)
	}
	if c.Security.AllowTrust || c.Security.AcceptPairing || !c.Security.AskApproval {
		t.Fatalf("estricto: %+v", c.Security)
	}
	// Cambiar un interruptor a mano: perfil personalizado.
	if c, _ = c.Set("seguridad.permitir_confiar", "sí"); c.Security.Profile != config.ProfileCustom {
		t.Fatalf("perfil tras cambio manual = %q", c.Security.Profile)
	}
	// Si vuelve a coincidir con un perfil, recupera su nombre.
	if c, _ = c.Set("seguridad.aceptar_emparejamientos", "on"); c.Security.Profile != config.ProfileBalanced {
		t.Fatalf("perfil al coincidir con equilibrado = %q", c.Security.Profile)
	}
	if c, _ = c.Set("seguridad.perfil", "relajado"); c.Security.OwnDevicesTaint {
		t.Fatalf("relajado: %+v", c.Security)
	}
}

func TestInvalidInputUsesCatalogCodes(t *testing.T) {
	c := config.Default()
	for key, value := range map[string]string{
		"servicio.puerto":            "99999",
		"seguridad.pedir_aprobacion": "quizá",
		"seguridad.perfil":           "anarquía",
		"seguridad.envoltorio":       "false", // el núcleo no es configurable: la clave no existe
	} {
		_, err := c.Set(key, value)
		errstest.AssertCode(t, err, errs.Invalid)
	}
	dir := t.TempDir()
	for name, body := range map[string]string{
		"roto.toml":        "[servicio\npuerto = ",
		"desconocida.toml": "[seguridad]\nguardian = false\n", // no se ignora en silencio
		"puerto.toml":      "[servicio]\npuerto = 0\n",
	} {
		p := filepath.Join(dir, name)
		_ = os.WriteFile(p, []byte(body), 0o600)
		c, err := config.Load(p)
		errstest.AssertCode(t, err, errs.Invalid)
		if c != config.Default() {
			t.Fatalf("%s: con un archivo inválido se usa la configuración segura por defecto", name)
		}
	}
}

func TestPartialFileKeepsDefaults(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	_ = os.WriteFile(p, []byte("[servicio]\npuerto = 8000\n"), 0o600)
	c, err := config.Load(p)
	if err != nil || c.Service.Port != 8000 || !c.Security.AskApproval || c.Security.Profile != config.ProfileBalanced {
		t.Fatalf("archivo parcial: %+v %v", c, err)
	}
}

func TestDirPerOS(t *testing.T) {
	env := map[string]string{"HOME": "/home/a", "APPDATA": `C:\Users\a\AppData\Roaming`}
	get := func(k string) string { return env[k] }
	cases := map[string]string{
		"linux":   filepath.Join("/home/a", ".config", "posta"),
		"darwin":  filepath.Join("/home/a", "Library", "Application Support", "posta"),
		"windows": filepath.Join(`C:\Users\a\AppData\Roaming`, "posta"),
	}
	for goos, want := range cases {
		if got, err := config.Dir(goos, get); err != nil || got != want {
			t.Errorf("%s: %q %v", goos, got, err)
		}
	}
}
