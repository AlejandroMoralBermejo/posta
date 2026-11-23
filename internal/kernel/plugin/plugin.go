// Package plugin es el registro de plugins del núcleo (ADR 0012).
//
// Cada plugin declara una ficha (Manifest). Al registrarlo, el núcleo
// valida la ficha, comprueba la versión mínima y concede los permisos
// derivados de las capacidades declaradas. La configuración solo puede
// restringirlos, nunca ampliarlos. El plugin recibe un Handle que limita
// cada operación a lo concedido (mínimo privilegio).
//
// El núcleo no conoce ningún plugin concreto: los recibe ya construidos.
package plugin

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/events"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
)

// Capability es un permiso que un plugin puede pedir. Catálogo cerrado.
type Capability struct{ id string }

func (c Capability) String() string { return c.id }

var capabilities = map[string]Capability{}

func capability(id string) Capability {
	c := Capability{id}
	capabilities[id] = c
	return c
}

// Catálogo de capacidades.
var (
	MemoryRead  = capability("memory.read")  // leer memorias y sesiones
	MemoryWrite = capability("memory.write") // guardar, borrar, fijar, purgar; gestionar sesiones
	NetListen   = capability("net.listen")   // escuchar conexiones de otros dispositivos
	NetDial     = capability("net.dial")     // conectar con otros dispositivos
)

// Capabilities devuelve el catálogo, ordenado.
func Capabilities() []Capability {
	out := make([]Capability, 0, len(capabilities))
	for _, c := range capabilities {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
	return out
}

// Manifest es la ficha de un plugin.
type Manifest struct {
	ID           string   // con espacio de nombres, p. ej. "posta.buzon"
	Version      string   // semver MAJOR.MINOR.PATCH
	MinKernel    string   // versión mínima del núcleo (semver)
	Capabilities []string // ids del catálogo de capacidades
	Subscribes   []string // nombres del catálogo de eventos (p. ej. "sesion.cerrada.v1")
	Publishes    []string // eventos del catálogo que el plugin puede publicar
}

// Plugin es una pieza enchufable.
type Plugin interface {
	Manifest() Manifest
	// Start se llama una vez, tras registrar todos los plugins, con el
	// Handle que limita lo que el plugin puede hacer.
	Start(ctx context.Context, h *Handle) error
}

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9]*(\.[a-z][a-z0-9_-]*)+$`)

// ReservedNamespace no puede usarse en ids de plugin: es del núcleo.
const ReservedNamespace = "kernel"

// Registry guarda los plugins registrados.
type Registry struct {
	kernel   semver
	bus      *events.Bus
	store    storage.Storage
	restrict map[string][]string

	mu      sync.Mutex
	order   []string
	entries map[string]*entry

	// Servicios que un plugin proporciona a los demás a través del núcleo.
	providers providers
}

type providers struct {
	mu        sync.Mutex
	transport transport.Transport
	by        string
}

type entry struct {
	plugin Plugin
	handle *Handle
}

// Option configura el registro.
type Option func(*Registry)

// WithRestrictions limita las capacidades de plugins concretos (id → ids de
// capacidad permitidos). Solo restringe: lo no declarado por el plugin
// nunca se concede.
func WithRestrictions(r map[string][]string) Option {
	return func(reg *Registry) { reg.restrict = r }
}

// NewRegistry crea un registro para un núcleo de la versión dada.
func NewRegistry(kernelVersion string, bus *events.Bus, store storage.Storage, opts ...Option) (*Registry, error) {
	v, err := parseSemver(kernelVersion)
	if err != nil {
		return nil, errs.Wrap(errs.Invalid, err, "versión del núcleo")
	}
	r := &Registry{kernel: v, bus: bus, store: store, entries: map[string]*entry{}}
	for _, o := range opts {
		o(r)
	}
	return r, nil
}

// Register valida la ficha del plugin, concede sus permisos y lo guarda.
func (r *Registry) Register(p Plugin) error {
	m := p.Manifest()
	if !idPattern.MatchString(m.ID) {
		return errs.Newf(errs.PluginInvalidManifest, "id %q: se espera espacio.nombre en minúsculas", m.ID)
	}
	if m.ID == ReservedNamespace || strings.HasPrefix(m.ID, ReservedNamespace+".") {
		return errs.Newf(errs.PluginInvalidManifest, "id %q: el espacio %q es del núcleo", m.ID, ReservedNamespace)
	}
	if _, err := parseSemver(m.Version); err != nil {
		return errs.Wrap(errs.PluginInvalidManifest, err, m.ID+": Version")
	}
	minK, err := parseSemver(m.MinKernel)
	if err != nil {
		return errs.Wrap(errs.PluginInvalidManifest, err, m.ID+": MinKernel")
	}
	if r.kernel.less(minK) {
		return errs.Newf(errs.PluginVersionIncompatible, "%s necesita núcleo %s; este es %s", m.ID, minK, r.kernel)
	}
	declared := map[Capability]bool{}
	for _, id := range m.Capabilities {
		c, ok := capabilities[id]
		if !ok {
			return errs.Newf(errs.PluginUnknownCapability, "%s pide %q", m.ID, id)
		}
		declared[c] = true
	}
	subs := map[events.Name]bool{}
	for _, id := range m.Subscribes {
		n, err := events.Lookup(id)
		if err != nil {
			return err
		}
		subs[n] = true
	}
	pubs := map[events.Name]bool{}
	for _, id := range m.Publishes {
		n, err := events.Lookup(id)
		if err != nil {
			return err
		}
		pubs[n] = true
	}

	granted := declared
	if allowed, ok := r.restrict[m.ID]; ok {
		granted = map[Capability]bool{}
		for _, id := range allowed {
			if c, ok := capabilities[id]; ok && declared[c] {
				granted[c] = true
			}
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.entries[m.ID]; dup {
		return errs.Newf(errs.PluginDuplicateID, "%s", m.ID)
	}
	h := &Handle{id: m.ID, granted: granted, subs: subs, pubs: pubs, bus: r.bus, providers: &r.providers}
	h.memory = &Memory{h: h, store: r.store}
	r.entries[m.ID] = &entry{plugin: p, handle: h}
	r.order = append(r.order, m.ID)
	return nil
}

// Start arranca los plugins en orden de registro. Se detiene en el primer
// error.
func (r *Registry) Start(ctx context.Context) error {
	r.mu.Lock()
	ids := append([]string(nil), r.order...)
	r.mu.Unlock()
	for _, id := range ids {
		e := r.entries[id]
		if err := e.plugin.Start(ctx, e.handle); err != nil {
			return fmt.Errorf("arrancar %s: %w", id, err)
		}
	}
	return nil
}

// Granted devuelve las capacidades concedidas a un plugin registrado.
func (r *Registry) Granted(id string) ([]Capability, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.entries[id]
	if !ok {
		return nil, false
	}
	var out []Capability
	for c := range e.handle.granted {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
	return out, true
}

// ---- Handle -----------------------------------------------------------------

// Handle es lo único que un plugin recibe del núcleo.
type Handle struct {
	id      string
	granted map[Capability]bool
	subs    map[events.Name]bool
	pubs    map[events.Name]bool
	bus     *events.Bus
	memory  *Memory

	providers *providers
}

// ProvideTransport ofrece un transporte al resto de plugins. Requiere
// net.listen. Solo puede haber un proveedor.
func (h *Handle) ProvideTransport(t transport.Transport) error {
	if err := h.Require(NetListen); err != nil {
		return err
	}
	h.providers.mu.Lock()
	defer h.providers.mu.Unlock()
	if h.providers.transport != nil {
		return errs.Newf(errs.PluginDuplicateID, "%s ya proporciona el transporte", h.providers.by)
	}
	h.providers.transport, h.providers.by = t, h.id
	return nil
}

// Transport devuelve el transporte proporcionado por otro plugin. Requiere
// net.dial; si ningún plugin lo proporciona, plugin.no_provider.
func (h *Handle) Transport() (transport.Transport, error) {
	if err := h.Require(NetDial); err != nil {
		return nil, err
	}
	h.providers.mu.Lock()
	defer h.providers.mu.Unlock()
	if h.providers.transport == nil {
		return nil, errs.New(errs.PluginNoProvider, "ningún plugin proporciona transporte")
	}
	return h.providers.transport, nil
}

// ID devuelve el id del plugin.
func (h *Handle) ID() string { return h.id }

// Has indica si el plugin tiene concedida la capacidad.
func (h *Handle) Has(c Capability) bool { return h.granted[c] }

// Require devuelve plugin.capability_denied si la capacidad no está concedida.
func (h *Handle) Require(c Capability) error {
	if !h.granted[c] {
		return errs.Newf(errs.PluginCapabilityDenied, "%s no tiene %s", h.id, c)
	}
	return nil
}

// Subscribe suscribe al plugin a un evento declarado en su ficha.
func (h *Handle) Subscribe(name events.Name, fn events.Handler) error {
	if !h.subs[name] {
		return errs.Newf(errs.PluginCapabilityDenied, "%s no declaró la suscripción a %s", h.id, name)
	}
	return h.bus.Subscribe(name, h.id, fn)
}

// Publish publica un evento declarado en la ficha del plugin.
func (h *Handle) Publish(ctx context.Context, e events.Event) error {
	if !h.pubs[e.Name] {
		return errs.Newf(errs.PluginCapabilityDenied, "%s no declaró la publicación de %s", h.id, e.Name)
	}
	if e.Origin == "" {
		e.Origin = h.id
	}
	return h.bus.Publish(ctx, e)
}

// Memory devuelve el acceso a la memoria, limitado a las capacidades concedidas.
func (h *Handle) Memory() *Memory { return h.memory }

// Memory envuelve el almacenamiento: cada operación comprueba su capacidad.
type Memory struct {
	h     *Handle
	store storage.Storage
}

func (m *Memory) Get(ctx context.Context, id int64) (storage.Observation, error) {
	if err := m.h.Require(MemoryRead); err != nil {
		return storage.Observation{}, err
	}
	return m.store.Get(ctx, id)
}

func (m *Memory) Search(ctx context.Context, q storage.Query) ([]storage.Observation, error) {
	if err := m.h.Require(MemoryRead); err != nil {
		return nil, err
	}
	return m.store.Search(ctx, q)
}

func (m *Memory) Revisions(ctx context.Context, id int64) ([]storage.Revision, error) {
	if err := m.h.Require(MemoryRead); err != nil {
		return nil, err
	}
	return m.store.Revisions(ctx, id)
}

func (m *Memory) Session(ctx context.Context, id string) (storage.Session, error) {
	if err := m.h.Require(MemoryRead); err != nil {
		return storage.Session{}, err
	}
	return m.store.Session(ctx, id)
}

func (m *Memory) Save(ctx context.Context, in storage.NewObservation) (storage.Observation, error) {
	if err := m.h.Require(MemoryWrite); err != nil {
		return storage.Observation{}, err
	}
	return m.store.Save(ctx, in)
}

func (m *Memory) Update(ctx context.Context, id int64, p storage.Patch) (storage.Observation, error) {
	if err := m.h.Require(MemoryWrite); err != nil {
		return storage.Observation{}, err
	}
	return m.store.Update(ctx, id, p)
}

func (m *Memory) Delete(ctx context.Context, id int64) error {
	if err := m.h.Require(MemoryWrite); err != nil {
		return err
	}
	return m.store.Delete(ctx, id)
}

func (m *Memory) Pin(ctx context.Context, id int64) error {
	if err := m.h.Require(MemoryWrite); err != nil {
		return err
	}
	return m.store.Pin(ctx, id)
}

func (m *Memory) PurgeVolatile(ctx context.Context, currentBoot string) (int, error) {
	if err := m.h.Require(MemoryWrite); err != nil {
		return 0, err
	}
	return m.store.PurgeVolatile(ctx, currentBoot)
}

func (m *Memory) StartSession(ctx context.Context, s storage.Session) error {
	if err := m.h.Require(MemoryWrite); err != nil {
		return err
	}
	return m.store.StartSession(ctx, s)
}

func (m *Memory) EndSession(ctx context.Context, id, summary string) error {
	if err := m.h.Require(MemoryWrite); err != nil {
		return err
	}
	return m.store.EndSession(ctx, id, summary)
}

// ---- semver -----------------------------------------------------------------

type semver [3]int

func parseSemver(s string) (semver, error) {
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return semver{}, fmt.Errorf("%q no es MAJOR.MINOR.PATCH", s)
	}
	var v semver
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || (len(p) > 1 && p[0] == '0') {
			return semver{}, fmt.Errorf("%q no es MAJOR.MINOR.PATCH", s)
		}
		v[i] = n
	}
	return v, nil
}

func (v semver) less(o semver) bool {
	for i := range v {
		if v[i] != o[i] {
			return v[i] < o[i]
		}
	}
	return false
}

func (v semver) String() string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }
