package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/AlejandroMoralBermejo/posta/internal/auth"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/agent"
)

// Module es la ruta del módulo de Posta. El repositorio es privado: Go lo
// descarga con las credenciales de git del usuario (GOPRIVATE), sin
// depender de ningún otro programa.
const Module = "github.com/AlejandroMoralBermejo/posta"

// runCommand ejecuta un programa (lo sustituyen los tests).
func runCommand(ctx context.Context, dir string, env []string, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	return cmd.CombinedOutput()
}

func (e *env) command(ctx context.Context, dir string, env []string, name string, args ...string) ([]byte, error) {
	if e.sys.Command != nil {
		return e.sys.Command(ctx, dir, env, name, args...)
	}
	return runCommand(ctx, dir, env, name, args...)
}

// buildRevision es el commit con el que se compiló este binario ("" si no
// se sabe) y si tenía cambios sin publicar.
func (e *env) buildRevision() (rev string, modified bool) {
	if r := e.sys.Getenv("POSTA_BUILD_REVISION"); r != "" { // solo para los tests
		return r, false
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "", false
	}
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			modified = s.Value == "true"
		}
	}
	if rev == "" {
		rev = pseudoHash(info.Main.Version) // instalado con go install
	}
	return rev, modified
}

// pseudoHash extrae el commit de una pseudo-versión de Go
// (v0.0.0-20261123201920-3828c6ac6c81 → 3828c6ac6c81).
func pseudoHash(v string) string {
	if i := strings.LastIndex(v, "-"); i >= 0 && len(v)-i-1 >= 12 {
		return v[i+1:]
	}
	return ""
}

func short(rev string) string {
	if len(rev) > 7 {
		return rev[:7]
	}
	return rev
}

// versionString es la versión legible: «0.1.0 (3828c6a)».
func (e *env) versionString() string {
	rev, modified := e.buildRevision()
	switch {
	case rev == "":
		return kernel.Version
	case modified:
		return fmt.Sprintf("%s (%s, con cambios locales)", kernel.Version, short(rev))
	}
	return fmt.Sprintf("%s (%s)", kernel.Version, short(rev))
}

// goEnv es el entorno para que Go descargue el módulo privado.
func (e *env) goEnv() []string {
	priv := "github.com/AlejandroMoralBermejo"
	if cur := e.sys.Getenv("GOPRIVATE"); cur != "" && !strings.Contains(cur, priv) {
		priv = cur + "," + priv
	}
	return []string{"GOPRIVATE=" + priv, "GOFLAGS=-mod=mod", "CGO_ENABLED=0"}
}

// latest pregunta a Go cuál es la última versión publicada en la rama o
// etiqueta ref.
func (e *env) latest(ctx context.Context, ref string) (version, rev string, err error) {
	dir, err := os.MkdirTemp("", "posta-update-")
	if err != nil {
		return "", "", errs.Wrap(errs.Internal, err, "directorio temporal")
	}
	defer func() { _ = os.RemoveAll(dir) }()
	out, err := e.command(ctx, dir, e.goEnv(), "go", "list", "-m", "-json", Module+"@"+ref)
	if err != nil {
		return "", "", errs.Wrap(errs.TransportUnavailable, err, "consultar la última versión (¿Go instalado y acceso al repositorio?): "+strings.TrimSpace(string(out)))
	}
	var m struct{ Version string }
	if err := json.Unmarshal(out, &m); err != nil || m.Version == "" {
		return "", "", errs.Wrap(errs.Internal, err, "respuesta inesperada de go list")
	}
	return m.Version, pseudoHash(m.Version), nil
}

func sameRev(a, b string) bool {
	n := min(len(a), len(b))
	return n >= 7 && strings.EqualFold(a[:n], b[:n])
}

func (e *env) updateCmd(ctx context.Context, args []string) error {
	f := newFlags("update")
	ref := f.String("ref", "latest", "")
	if _, err := f.parse(args); err != nil {
		return err
	}
	version, rev, err := e.latest(ctx, *ref)
	if err != nil {
		return err
	}
	cur, _ := e.buildRevision()
	fmt.Fprintf(e.sys.Out, "Instalada: %s\nÚltima:    %s\n", e.versionString(), version)
	if sameRev(cur, rev) {
		fmt.Fprintln(e.sys.Out, "✓ Posta está al día.")
		return nil
	}
	fmt.Fprintln(e.sys.Out, "Hay una versión nueva: posta upgrade")
	return nil
}

// upgradeCmd compila la última versión, sustituye este ejecutable en su
// sitio y deja todo apuntando a él: reinicia el servicio y regenera los
// hooks y el plugin de los agentes que ya tenían Posta.
func (e *env) upgradeCmd(ctx context.Context, args []string) error {
	f := newFlags("upgrade")
	ref := f.String("ref", "latest", "")
	force := f.Bool("force", false, "")
	if _, err := f.parse(args); err != nil {
		return err
	}
	version, rev, err := e.latest(ctx, *ref)
	if err != nil {
		return err
	}
	cur, _ := e.buildRevision()
	if sameRev(cur, rev) && !*force {
		fmt.Fprintf(e.sys.Out, "✓ Posta ya está al día (%s).\n", e.versionString())
		return nil
	}
	exe, err := e.sys.Executable()
	if err != nil {
		return errs.Wrap(errs.Internal, err, "ruta del ejecutable")
	}
	bin, err := os.MkdirTemp("", "posta-upgrade-")
	if err != nil {
		return errs.Wrap(errs.Internal, err, "directorio temporal")
	}
	defer func() { _ = os.RemoveAll(bin) }()
	fmt.Fprintf(e.sys.Out, "Compilando %s…\n", version)
	out, err := e.command(ctx, bin, append(e.goEnv(), "GOBIN="+bin), "go", "install", "-trimpath", "-ldflags=-s -w", Module+"/cmd/posta@"+version)
	if err != nil {
		return errs.Wrap(errs.Internal, err, "compilar: "+strings.TrimSpace(string(out)))
	}
	name := "posta"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := replaceExecutable(exe, filepath.Join(bin, name)); err != nil {
		return err
	}
	fmt.Fprintf(e.sys.Out, "✓ %s actualizado a %s\n", exe, version)
	// El servicio y los agentes, con el binario nuevo (el plugin de OpenCode
	// va dentro del binario: hay que regenerarlo).
	steps := [][]string{{"service", "install"}}
	for _, a := range e.installedAgents() {
		step := []string{"install", a}
		if !e.skillsInstalled(a) {
			step = append(step, "--no-skills") // respeta la elección de no instalarlas
		}
		steps = append(steps, step)
	}
	for _, s := range steps {
		out, err := e.command(ctx, "", nil, exe, s...)
		if err != nil {
			fmt.Fprintf(e.sys.Err, "posta: «posta %s» falló tras actualizar: %v\n%s", strings.Join(s, " "), err, out)
			continue
		}
		fmt.Fprintf(e.sys.Out, "✓ posta %s\n", strings.Join(s, " "))
	}
	return nil
}

// replaceExecutable pone new en el lugar de exe. En Windows el ejecutable en
// uso no se puede sobrescribir, pero sí renombrar: se aparta como .old.
func replaceExecutable(exe, newPath string) error {
	data, err := os.ReadFile(newPath)
	if err != nil {
		return errs.Wrap(errs.Internal, err, "leer el binario nuevo")
	}
	tmp := exe + ".new"
	if err := os.WriteFile(tmp, data, 0o755); err != nil { //nolint:gosec // es un ejecutable
		return errs.Wrap(errs.Internal, err, "escribir el binario nuevo")
	}
	if runtime.GOOS == "windows" {
		// El ejecutable en uso (servicio, MCP, hooks, panel) no se puede
		// sobrescribir ni borrar, pero sí renombrar. Nombre único: un .old
		// anterior puede seguir en uso y no dejaría reutilizar el nombre.
		cleanupOldExecutables(exe)
		old := fmt.Sprintf("%s.old-%d", exe, time.Now().UnixNano())
		if err := os.Rename(exe, old); err != nil && !os.IsNotExist(err) {
			return errs.Wrap(errs.Internal, err, "apartar el binario en uso")
		}
	}
	if err := os.Rename(tmp, exe); err != nil {
		return errs.Wrap(errs.Internal, err, "sustituir el binario")
	}
	return nil
}

// cleanupOldExecutables borra los binarios apartados por actualizaciones
// anteriores (exe.old, exe.old-*). Los que siguen en uso no se pueden borrar
// en Windows: se reintentará la próxima vez.
func cleanupOldExecutables(exe string) {
	matches, _ := filepath.Glob(exe + ".old*")
	for _, m := range matches {
		_ = os.Remove(m)
	}
}

// installedAgents son los agentes que ya tienen Posta.
func (e *env) installedAgents() []string {
	var out []string
	if e.installer().Installed(agent.InstallOptions{}) {
		out = append(out, "claudecode")
	}
	if e.openCodeInstaller().Installed(agent.InstallOptions{}) {
		out = append(out, "opencode")
	}
	return out
}

// detectedAgents son los agentes presentes en este equipo (tengan o no Posta).
func (e *env) detectedAgents() []string {
	var out []string
	if p, err := e.installer().SettingsPath(agent.InstallOptions{}); err == nil && dirExists(filepath.Dir(p)) {
		out = append(out, "claudecode")
	}
	if d, err := e.openCodeInstaller().ConfigDir(agent.InstallOptions{}); err == nil && dirExists(d) {
		out = append(out, "opencode")
	}
	return out
}

func dirExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

var agentLabel = map[string]string{"claudecode": "Claude Code", "opencode": "OpenCode"}

// setupCmd es el asistente de instalación: agentes, servicio y contraseña.
func (e *env) setupCmd(ctx context.Context, args []string) error {
	f := newFlags("setup")
	yes := f.Bool("yes", false, "")
	if _, err := f.parse(args); err != nil {
		return err
	}
	in := bufio.NewReader(e.sys.In)
	ask := func(q string) bool {
		if *yes {
			fmt.Fprintf(e.sys.Out, "%s [S/n] s\n", q)
			return true
		}
		fmt.Fprintf(e.sys.Out, "%s [S/n] ", q)
		line, err := in.ReadString('\n')
		if err != nil && err != io.EOF {
			return false
		}
		a := strings.ToLower(strings.TrimSpace(line))
		return a == "" || a == "s" || a == "si" || a == "sí" || a == "y" || a == "yes"
	}
	fmt.Fprintf(e.sys.Out, "◆ Posta %s — instalación\n\n", e.versionString())
	agents := e.detectedAgents()
	if len(agents) == 0 {
		fmt.Fprintln(e.sys.Out, "· No he encontrado Claude Code ni OpenCode en este equipo (puedes instalarlos después con posta install …).")
	}
	withSkills := false
	if len(agents) > 0 {
		withSkills = ask("¿Instalar también las skills de Posta (memoria, hablar con otros agentes, traspasos, seguridad y diagnóstico)?")
	}
	for _, a := range agents {
		if ask("¿Instalar Posta en " + agentLabel[a] + "?") {
			args := []string{a}
			if !withSkills {
				args = append(args, "--no-skills")
			}
			if err := e.install(ctx, "install", args); err != nil {
				fmt.Fprintf(e.sys.Err, "posta: %s: %v\n", agentLabel[a], err)
			}
		}
	}
	if ask("¿Arrancar el servicio con la sesión (recibir mensajes y peticiones de tus otros dispositivos)?") {
		if err := e.service(ctx, []string{"install"}); err != nil {
			fmt.Fprintf(e.sys.Err, "posta: servicio: %v\n", err)
		}
	}
	// Antes de que Windows muestre su diálogo del cortafuegos (y alguien
	// marque solo «redes públicas»), crear la regla exacta que Posta necesita.
	if hostOS == "windows" {
		if bin, err := e.sys.Executable(); err == nil {
			if st, err := e.firewall(bin, e.defaultPort()).Status(ctx); err == nil && !st.OK() {
				fmt.Fprintln(e.sys.Out, "· Cortafuegos de Windows:", st.Summary())
				if ask("¿Dejar entrar a tus otros dispositivos por el cortafuegos de Windows (solo por Tailscale y solo al puerto de Posta)? Windows pedirá permiso de administrador.") {
					if err := e.service(ctx, []string{"firewall", "fix"}); err != nil {
						fmt.Fprintf(e.sys.Err, "posta: cortafuegos: %v\n", err)
					}
				}
			}
		}
	}
	if path, err := e.authPath(); err == nil && !auth.Exists(path) {
		fmt.Fprintln(e.sys.Out, "\nLa contraseña de Posta protege la lista dorada, aceptar dispositivos y los cambios de seguridad.")
		if err := e.authCmd(ctx, []string{"set"}); err != nil {
			fmt.Fprintf(e.sys.Out, "· No se ha creado (%v). Créala cuando quieras con: posta auth set\n", err)
		}
	}
	fmt.Fprintln(e.sys.Out, "\nListo. Siguiente paso: emparejar tus dispositivos → posta peers pair NOMBRE (y acéptalo en el otro con posta peers accept).")
	fmt.Fprintln(e.sys.Out, "Para actualizar en el futuro: posta update / posta upgrade. Panel: posta tui")
	return nil
}
