package cli

import (
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
)

// DataDir resuelve el directorio de datos por usuario (ADR 0014):
// POSTA_DATA_DIR; si no, Linux $XDG_DATA_HOME/posta (o ~/.local/share/posta),
// macOS ~/Library/Application Support/posta, Windows %LOCALAPPDATA%\posta.
func DataDir(goos string, getenv func(string) string) (string, error) {
	if d := getenv("POSTA_DATA_DIR"); d != "" {
		return d, nil
	}
	home := getenv("HOME")
	switch goos {
	case "windows":
		if d := getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, "posta"), nil
		}
		home = getenv("USERPROFILE")
		if home != "" {
			return filepath.Join(home, "AppData", "Local", "posta"), nil
		}
	case "darwin":
		if home != "" {
			return filepath.Join(home, "Library", "Application Support", "posta"), nil
		}
	default:
		if d := getenv("XDG_DATA_HOME"); d != "" {
			return filepath.Join(d, "posta"), nil
		}
		if home != "" {
			return filepath.Join(home, ".local", "share", "posta"), nil
		}
	}
	return "", errs.New(errs.Invalid, "no se pudo determinar el directorio de datos; define POSTA_DATA_DIR")
}

// ProjectName normaliza un nombre de proyecto: el último segmento de una
// URL o ruta, sin ".git", en minúsculas. Es la misma convención que Engram,
// para que las memorias migradas sigan asociadas a su proyecto.
func ProjectName(s string) string {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "/"))
	if i := strings.LastIndexAny(s, `/\:`); i >= 0 {
		s = s[i+1:]
	}
	return strings.ToLower(strings.TrimSuffix(s, ".git"))
}

// DetectProject: POSTA_PROJECT; si no, el nombre del remoto "origin" de git;
// si no, la carpeta raíz del repositorio; si no, fallback (proyecto por
// defecto de la configuración) o, si está vacío, la carpeta actual.
func DetectProject(dir string, getenv func(string) string, fallback ...string) string {
	if p := getenv("POSTA_PROJECT"); p != "" {
		return ProjectName(p)
	}
	if out, err := exec.Command("git", "-C", dir, "remote", "get-url", "origin").Output(); err == nil && len(out) > 0 {
		return ProjectName(string(out))
	}
	if out, err := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel").Output(); err == nil && len(out) > 0 {
		return ProjectName(string(out))
	}
	if len(fallback) > 0 && strings.TrimSpace(fallback[0]) != "" {
		return ProjectName(fallback[0])
	}
	return ProjectName(dir)
}
