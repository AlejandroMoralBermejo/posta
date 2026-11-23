package plugin_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/events"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/plugin"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage/storagefake"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport/transportfake"
)

var ctx = context.Background()

// demo es un plugin de prueba: guarda el Handle que recibe al arrancar.
type demo struct {
	m      plugin.Manifest
	handle *plugin.Handle
	start  error
}

func (d *demo) Manifest() plugin.Manifest { return d.m }
func (d *demo) Start(_ context.Context, h *plugin.Handle) error {
	d.handle = h
	return d.start
}

func manifest(id string, caps ...string) plugin.Manifest {
	return plugin.Manifest{ID: id, Version: "0.1.0", MinKernel: "0.1.0", Capabilities: caps}
}

func newRegistry(t *testing.T, opts ...plugin.Option) (*plugin.Registry, *events.Bus) {
	t.Helper()
	bus := events.NewBus(nil)
	r, err := plugin.NewRegistry("0.1.0", bus, storagefake.New(nil), opts...)
	if err != nil {
		t.Fatal(err)
	}
	return r, bus
}

func TestManifestValidation(t *testing.T) {
	cases := []struct {
		name string
		m    plugin.Manifest
		want errs.Code
	}{
		{"id sin espacio de nombres", manifest("buzon"), errs.PluginInvalidManifest},
		{"id con mayúsculas", manifest("posta.Buzon"), errs.PluginInvalidManifest},
		{"id del núcleo", manifest("kernel.memoria"), errs.PluginInvalidManifest},
		{"versión no semver", plugin.Manifest{ID: "posta.a", Version: "1.0", MinKernel: "0.1.0"}, errs.PluginInvalidManifest},
		{"MinKernel con cero a la izquierda", plugin.Manifest{ID: "posta.a", Version: "1.0.0", MinKernel: "0.01.0"}, errs.PluginInvalidManifest},
		{"núcleo demasiado antiguo", plugin.Manifest{ID: "posta.a", Version: "1.0.0", MinKernel: "0.2.0"}, errs.PluginVersionIncompatible},
		{"capacidad desconocida", manifest("posta.a", "memory.read", "disk.format"), errs.PluginUnknownCapability},
		{"evento desconocido", plugin.Manifest{ID: "posta.a", Version: "1.0.0", MinKernel: "0.1.0", Subscribes: []string{"memoria.inventada.v1"}}, errs.EventUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := newRegistry(t)
			errstest.AssertCode(t, r.Register(&demo{m: tc.m}), tc.want)
		})
	}
}

func TestAcceptsCompatibleKernelVersions(t *testing.T) {
	for _, min := range []string{"0.0.0", "0.0.9", "0.1.0"} {
		r, _ := newRegistry(t)
		if err := r.Register(&demo{m: plugin.Manifest{ID: "posta.a", Version: "1.0.0", MinKernel: min}}); err != nil {
			t.Errorf("MinKernel %s rechazado con núcleo 0.1.0: %v", min, err)
		}
	}
}

func TestDuplicateIDIsRejected(t *testing.T) {
	r, _ := newRegistry(t)
	if err := r.Register(&demo{m: manifest("posta.a")}); err != nil {
		t.Fatal(err)
	}
	errstest.AssertCode(t, r.Register(&demo{m: manifest("posta.a")}), errs.PluginDuplicateID)
}

func TestHandleOnlyAllowsGrantedCapabilities(t *testing.T) {
	r, _ := newRegistry(t)
	reader := &demo{m: manifest("posta.lector", "memory.read")}
	writer := &demo{m: manifest("posta.escritor", "memory.write", "memory.read")}
	for _, p := range []*demo{reader, writer} {
		if err := r.Register(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Start(ctx); err != nil {
		t.Fatal(err)
	}

	saved, err := writer.handle.Memory().Save(ctx, storage.NewObservation{Title: "t", Content: "c", Project: "p"})
	if err != nil {
		t.Fatalf("el escritor no pudo escribir: %v", err)
	}
	if _, err := reader.handle.Memory().Get(ctx, saved.ID); err != nil {
		t.Fatalf("el lector no pudo leer: %v", err)
	}
	_, err = reader.handle.Memory().Save(ctx, storage.NewObservation{Title: "t", Content: "c", Project: "p"})
	errstest.AssertCode(t, err, errs.PluginCapabilityDenied)
	errstest.AssertCode(t, reader.handle.Memory().Delete(ctx, saved.ID), errs.PluginCapabilityDenied)
	errstest.AssertCode(t, reader.handle.Memory().Pin(ctx, saved.ID), errs.PluginCapabilityDenied)
	_, err = reader.handle.Memory().PurgeVolatile(ctx, "boot")
	errstest.AssertCode(t, err, errs.PluginCapabilityDenied)
	errstest.AssertCode(t, reader.handle.Require(plugin.NetListen), errs.PluginCapabilityDenied)
}

func TestRestrictionsCanOnlyNarrow(t *testing.T) {
	r, _ := newRegistry(t, plugin.WithRestrictions(map[string][]string{
		"posta.a": {"memory.read", "net.listen"}, // net.listen no está declarada: no se concede
	}))
	if err := r.Register(&demo{m: manifest("posta.a", "memory.read", "memory.write")}); err != nil {
		t.Fatal(err)
	}
	got, _ := r.Granted("posta.a")
	if fmt.Sprint(got) != "[memory.read]" {
		t.Fatalf("concedidas = %v, se esperaba [memory.read]", got)
	}
}

func TestSubscriptionsMustBeDeclared(t *testing.T) {
	r, bus := newRegistry(t)
	p := &demo{m: plugin.Manifest{ID: "posta.a", Version: "1.0.0", MinKernel: "0.1.0", Subscribes: []string{"sesion.cerrada.v1"}}}
	if err := r.Register(p); err != nil {
		t.Fatal(err)
	}
	_ = r.Start(ctx)

	var got []string
	if err := p.handle.Subscribe(events.SesionCerradaV1, func(_ context.Context, e events.Event) error {
		got = append(got, e.Name.String())
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	errstest.AssertCode(t, p.handle.Subscribe(events.MemoriaGuardadaV1, func(context.Context, events.Event) error { return nil }), errs.PluginCapabilityDenied)

	_ = bus.Publish(ctx, events.Event{Name: events.SesionCerradaV1})
	if fmt.Sprint(got) != "[sesion.cerrada.v1]" {
		t.Fatalf("el plugin no recibió su evento: %v", got)
	}
}

func TestStartRunsInRegistrationOrderAndStopsOnError(t *testing.T) {
	r, _ := newRegistry(t)
	boom := errs.New(errs.Internal, "fallo al arrancar")
	a := &demo{m: manifest("posta.a")}
	b := &demo{m: manifest("posta.b"), start: boom}
	c := &demo{m: manifest("posta.c")}
	for _, p := range []*demo{a, b, c} {
		if err := r.Register(p); err != nil {
			t.Fatal(err)
		}
	}
	err := r.Start(ctx)
	if !errors.Is(err, boom) {
		t.Fatalf("Start = %v, se esperaba el error de posta.b", err)
	}
	if a.handle == nil || c.handle != nil {
		t.Fatalf("orden de arranque incorrecto: a=%v c=%v", a.handle != nil, c.handle != nil)
	}
}

func TestInvalidKernelVersion(t *testing.T) {
	_, err := plugin.NewRegistry("v1", events.NewBus(nil), storagefake.New(nil))
	errstest.AssertCode(t, err, errs.Invalid)
}

func TestCapabilityCatalog(t *testing.T) {
	if got := fmt.Sprint(plugin.Capabilities()); got != "[memory.read memory.write net.dial net.listen]" {
		t.Fatalf("catálogo = %s", got)
	}
}

func TestTransportIsSharedThroughTheKernel(t *testing.T) {
	r, _ := newRegistry(t)
	provider := &demo{m: manifest("posta.red", "net.listen")}
	consumer := &demo{m: manifest("posta.usuario", "net.dial")}
	noDial := &demo{m: manifest("posta.sinred")}
	for _, p := range []*demo{provider, consumer, noDial} {
		if err := r.Register(p); err != nil {
			t.Fatal(err)
		}
	}
	_ = r.Start(ctx)

	_, err := consumer.handle.Transport()
	errstest.AssertCode(t, err, errs.PluginNoProvider)

	tr := transportfake.NewNetwork().Join(transport.Peer{ID: "x", Name: "x"})
	if err := provider.handle.ProvideTransport(tr); err != nil {
		t.Fatal(err)
	}
	errstest.AssertCode(t, provider.handle.ProvideTransport(tr), errs.PluginDuplicateID)
	got, err := consumer.handle.Transport()
	if err != nil || got != tr {
		t.Fatalf("Transport() = %v, %v", got, err)
	}
	_, err = noDial.handle.Transport()
	errstest.AssertCode(t, err, errs.PluginCapabilityDenied)
	errstest.AssertCode(t, consumer.handle.ProvideTransport(tr), errs.PluginCapabilityDenied)
}

func TestPublishOnlyDeclaredEvents(t *testing.T) {
	r, bus := newRegistry(t)
	p := &demo{m: plugin.Manifest{ID: "posta.a", Version: "1.0.0", MinKernel: "0.1.0", Publishes: []string{"par.emparejado.v1"}}}
	if err := r.Register(p); err != nil {
		t.Fatal(err)
	}
	_ = r.Start(ctx)
	var got []string
	_ = bus.Subscribe(events.ParEmparejadoV1, "test", func(_ context.Context, e events.Event) error {
		got = append(got, e.Name.String()+"@"+e.Origin)
		return nil
	})
	if err := p.handle.Publish(ctx, events.Event{Name: events.ParEmparejadoV1}); err != nil {
		t.Fatal(err)
	}
	errstest.AssertCode(t, p.handle.Publish(ctx, events.Event{Name: events.ParRevocadoV1}), errs.PluginCapabilityDenied)
	if fmt.Sprint(got) != "[par.emparejado.v1@posta.a]" {
		t.Fatalf("eventos = %v", got)
	}
	r2, _ := newRegistry(t)
	errstest.AssertCode(t, r2.Register(&demo{m: plugin.Manifest{ID: "posta.b", Version: "1.0.0", MinKernel: "0.1.0", Publishes: []string{"par.inventado.v1"}}}), errs.EventUnknown)
}
