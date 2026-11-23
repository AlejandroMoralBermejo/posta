// Package config es la configuración de Posta (config.toml, issue #72).
//
// Todo es opcional: un archivo ausente o una clave que falta toman el valor
// por defecto, que es el seguro. La seguridad se personaliza con
// interruptores, pero hay un núcleo que NO es configurable (envoltorio,
// filtro de emparejamiento, bloqueo de la autoconfianza, protección de la
// configuración y de los hooks, saneado de texto): no tiene clave aquí.
package config

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
)

// FileName es el nombre del archivo.
const FileName = "config.toml"

// Perfiles de seguridad.
const (
	ProfileStrict   = "estricto"
	ProfileBalanced = "equilibrado"
	ProfileRelaxed  = "relajado"
	ProfileCustom   = "personalizado"
)

// Service es la sección [servicio].
type Service struct {
	Port      int  `toml:"puerto"`
	Autostart bool `toml:"arranque_automatico"`
}

// Identity es la sección [identidad].
type Identity struct {
	Alias string `toml:"alias"`
}

// Inbox es la sección [buzon].
type Inbox struct {
	PurgeOnBoot    bool   `toml:"purgar_al_reiniciar"`
	DefaultProject string `toml:"proyecto_por_defecto"`
}

// Security es la sección [seguridad].
type Security struct {
	Profile         string `toml:"perfil"`
	AskApproval     bool   `toml:"pedir_aprobacion"`
	OwnDevicesTaint bool   `toml:"mis_dispositivos_son_externos"`
	AllowTrust      bool   `toml:"permitir_confiar"`
	AcceptPairing   bool   `toml:"aceptar_emparejamientos"`
	Audit           bool   `toml:"auditoria"`
}

// Config es la configuración completa.
type Config struct {
	Service  Service  `toml:"servicio"`
	Identity Identity `toml:"identidad"`
	Inbox    Inbox    `toml:"buzon"`
	Security Security `toml:"seguridad"`
}

// DefaultPort es el puerto por defecto (el mismo que el transporte).
const DefaultPort = 7349

// Default es la configuración por defecto: perfil equilibrado.
func Default() Config {
	c := Config{
		Service: Service{Port: DefaultPort, Autostart: true},
		Inbox:   Inbox{PurgeOnBoot: true},
	}
	c.Security = profiles[ProfileBalanced]
	return c
}

// profiles fija los interruptores de cada perfil.
var profiles = map[string]Security{
	// Estricto: siempre se pregunta, sin /confiar y sin aceptar dispositivos nuevos.
	ProfileStrict: {Profile: ProfileStrict, AskApproval: true, OwnDevicesTaint: true, AllowTrust: false, AcceptPairing: false, Audit: true},
	// Equilibrado: el comportamiento original (ADR 0023).
	ProfileBalanced: {Profile: ProfileBalanced, AskApproval: true, OwnDevicesTaint: true, AllowTrust: true, AcceptPairing: true, Audit: true},
	// Relajado: lo que llega de tus propios dispositivos no contamina.
	ProfileRelaxed: {Profile: ProfileRelaxed, AskApproval: true, OwnDevicesTaint: false, AllowTrust: true, AcceptPairing: true, Audit: true},
}

// Profiles devuelve los nombres de los perfiles predefinidos.
func Profiles() []string { return []string{ProfileStrict, ProfileBalanced, ProfileRelaxed} }

// Dir resuelve el directorio de configuración por usuario:
// POSTA_CONFIG_DIR; si no, Linux $XDG_CONFIG_HOME/posta (o ~/.config/posta),
// macOS ~/Library/Application Support/posta, Windows %APPDATA%\posta.
func Dir(goos string, getenv func(string) string) (string, error) {
	if d := getenv("POSTA_CONFIG_DIR"); d != "" {
		return d, nil
	}
	home := getenv("HOME")
	switch goos {
	case "windows":
		if d := getenv("APPDATA"); d != "" {
			return filepath.Join(d, "posta"), nil
		}
		if home = getenv("USERPROFILE"); home != "" {
			return filepath.Join(home, "AppData", "Roaming", "posta"), nil
		}
	case "darwin":
		if home != "" {
			return filepath.Join(home, "Library", "Application Support", "posta"), nil
		}
	default:
		if d := getenv("XDG_CONFIG_HOME"); d != "" {
			return filepath.Join(d, "posta"), nil
		}
		if home != "" {
			return filepath.Join(home, ".config", "posta"), nil
		}
	}
	return "", errs.New(errs.Invalid, "no se pudo determinar el directorio de configuración; define POSTA_CONFIG_DIR")
}

// Load lee la configuración. Un archivo ausente es la configuración por
// defecto; uno inválido es un error (nunca se ignora en silencio: podría
// estar desactivando algo sin que lo sepas).
func Load(path string) (Config, error) {
	c := Default()
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, errs.Wrap(errs.StorageFailure, err, "leer "+path)
	}
	md, err := toml.Decode(string(b), &c)
	if err != nil {
		return Default(), errs.Wrap(errs.Invalid, err, path+" no es TOML válido")
	}
	if und := md.Undecoded(); len(und) > 0 {
		return Default(), errs.Newf(errs.Invalid, "%s: clave desconocida %q", path, und[0].String())
	}
	if err := c.validate(); err != nil {
		return Default(), err
	}
	return c, nil
}

func (c Config) validate() error {
	if c.Service.Port < 1 || c.Service.Port > 65535 {
		return errs.Newf(errs.Invalid, "servicio.puerto %d fuera de rango (1-65535)", c.Service.Port)
	}
	if c.Identity.Alias != "" && !aliasPattern.MatchString(c.Identity.Alias) {
		return errs.Newf(errs.Invalid, "identidad.alias %q: solo minúsculas, dígitos y guiones (1-32), empezando por letra o dígito", c.Identity.Alias)
	}
	if _, ok := profiles[c.Security.Profile]; !ok && c.Security.Profile != ProfileCustom {
		return errs.Newf(errs.Invalid, "seguridad.perfil %q: se espera %s o %s", c.Security.Profile, strings.Join(Profiles(), ", "), ProfileCustom)
	}
	return nil
}

// Save escribe la configuración de forma atómica, solo legible por el usuario.
func Save(path string, c Config) error {
	if err := c.validate(); err != nil {
		return err
	}
	var b bytes.Buffer
	b.WriteString("# Posta — configuración. Edítala con `posta config set` o desde `posta tui`.\n")
	b.WriteString("# El agente no puede modificar este archivo (lo protege el guardián).\n\n")
	if err := toml.NewEncoder(&b).Encode(c); err != nil {
		return errs.Wrap(errs.Internal, err, "codificar la configuración")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return errs.Wrap(errs.StorageFailure, err, "crear "+filepath.Dir(path))
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b.Bytes(), 0o600); err != nil {
		return errs.Wrap(errs.StorageFailure, err, "escribir "+tmp)
	}
	if err := os.Rename(tmp, path); err != nil {
		return errs.Wrap(errs.StorageFailure, err, "reemplazar "+path)
	}
	return nil
}

// Key describe una clave configurable.
type Key struct {
	Name string // sección.clave
	Help string
	get  func(*Config) string
	set  func(*Config, string) error
}

func boolKey(name, help string, field func(*Config) *bool, security bool) Key {
	return Key{Name: name, Help: help,
		get: func(c *Config) string { return strconv.FormatBool(*field(c)) },
		set: func(c *Config, v string) error {
			b, err := parseBool(v)
			if err != nil {
				return errs.Newf(errs.Invalid, "%s: %q no es sí/no", name, v)
			}
			*field(c) = b
			if security {
				c.Security.Profile = ProfileCustom
				if p, ok := matchProfile(c.Security); ok {
					c.Security.Profile = p
				}
			}
			return nil
		}}
}

func parseBool(v string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "si", "sí", "yes", "on", "1", "activar", "activado":
		return true, nil
	case "false", "no", "off", "0", "desactivar", "desactivado":
		return false, nil
	}
	return false, errors.New("no es booleano")
}

func matchProfile(s Security) (string, bool) {
	for name, p := range profiles {
		p.Profile = s.Profile
		if p == s {
			return name, true
		}
	}
	return "", false
}

// Keys es el catálogo de claves configurables, en orden de presentación.
var Keys = []Key{
	{Name: "servicio.puerto", Help: "puerto en el que escucha el servicio (en la IP de Tailscale)",
		get: func(c *Config) string { return strconv.Itoa(c.Service.Port) },
		set: func(c *Config, v string) error {
			p, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil || p < 1 || p > 65535 {
				return errs.Newf(errs.Invalid, "servicio.puerto: %q no es un puerto (1-65535)", v)
			}
			c.Service.Port = p
			return nil
		}},
	boolKey("servicio.arranque_automatico", "arrancar el servicio al iniciar sesión", func(c *Config) *bool { return &c.Service.Autostart }, false),
	boolKey("buzon.purgar_al_reiniciar", "borrar lo recibido (no fijado) al reiniciar el equipo", func(c *Config) *bool { return &c.Inbox.PurgeOnBoot }, false),
	{Name: "buzon.proyecto_por_defecto", Help: "proyecto que se usa fuera de un repositorio git",
		get: func(c *Config) string { return c.Inbox.DefaultProject },
		set: func(c *Config, v string) error { c.Inbox.DefaultProject = strings.TrimSpace(v); return nil }},
	{Name: "seguridad.perfil", Help: "estricto · equilibrado · relajado (ajusta todos los interruptores de seguridad)",
		get: func(c *Config) string { return c.Security.Profile },
		set: func(c *Config, v string) error {
			p, ok := profiles[strings.ToLower(strings.TrimSpace(v))]
			if !ok {
				return errs.Newf(errs.Invalid, "seguridad.perfil: %q; se espera %s", v, strings.Join(Profiles(), ", "))
			}
			c.Security = p
			return nil
		}},
	boolKey("seguridad.pedir_aprobacion", "pedir aprobación para actuar tras recibir contenido externo", func(c *Config) *bool { return &c.Security.AskApproval }, true),
	boolKey("seguridad.mis_dispositivos_son_externos", "lo que llega de tus propios dispositivos también contamina", func(c *Config) *bool { return &c.Security.OwnDevicesTaint }, true),
	boolKey("seguridad.permitir_confiar", "permitir /confiar en las sesiones de agente", func(c *Config) *bool { return &c.Security.AllowTrust }, true),
	boolKey("seguridad.aceptar_emparejamientos", "admitir solicitudes de emparejamiento nuevas", func(c *Config) *bool { return &c.Security.AcceptPairing }, true),
	boolKey("seguridad.auditoria", "registrar los eventos de seguridad", func(c *Config) *bool { return &c.Security.Audit }, true),
	{Name: "identidad.alias", Help: "nombre corto con el que te ven tus pares (vacío: el de la red)",
		get: func(c *Config) string { return c.Identity.Alias },
		set: func(c *Config, v string) error { c.Identity.Alias = strings.ToLower(strings.TrimSpace(v)); return nil }},
}

// aliasPattern es la forma de un alias (la misma que valida el emparejamiento).
var aliasPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// Lookup busca una clave.
func Lookup(name string) (Key, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, k := range Keys {
		if k.Name == name {
			return k, nil
		}
	}
	names := make([]string, len(Keys))
	for i, k := range Keys {
		names[i] = k.Name
	}
	sort.Strings(names)
	return Key{}, errs.Newf(errs.Invalid, "clave desconocida %q; claves: %s", name, strings.Join(names, ", "))
}

// Get devuelve el valor de una clave como texto.
func (c Config) Get(name string) (string, error) {
	k, err := Lookup(name)
	if err != nil {
		return "", err
	}
	return k.get(&c), nil
}

// Set cambia una clave y devuelve la nueva configuración.
func (c Config) Set(name, value string) (Config, error) {
	k, err := Lookup(name)
	if err != nil {
		return c, err
	}
	if err := k.set(&c, value); err != nil {
		return c, err
	}
	return c, c.validate()
}

// Entry es una clave con su valor, para mostrarla.
type Entry struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Help  string `json:"help"`
}

// Entries devuelve todas las claves con su valor.
func (c Config) Entries() []Entry {
	out := make([]Entry, len(Keys))
	for i, k := range Keys {
		out[i] = Entry{Key: k.Name, Value: k.get(&c), Help: k.Help}
	}
	return out
}
