// Package transportfake es una red en memoria para tests: varios
// dispositivos conectados sin Tailscale. Pasa la misma batería de
// conformidad que el transporte real.
package transportfake

import (
	"context"
	"sync"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
)

// Network es una red simulada.
type Network struct {
	mu       sync.Mutex
	nodes    map[string]*Node // por ID
	handlers map[string]transport.Handler
	down     bool
}

// NewNetwork crea una red vacía.
func NewNetwork() *Network {
	return &Network{nodes: map[string]*Node{}, handlers: map[string]transport.Handler{}}
}

// SetDown simula que la red local (Tailscale) no está activa.
func (n *Network) SetDown(down bool) { n.mu.Lock(); n.down = down; n.mu.Unlock() }

// Node es un dispositivo de la red simulada.
type Node struct {
	net  *Network
	self transport.Peer
}

// Join añade un dispositivo a la red.
func (n *Network) Join(p transport.Peer) *Node {
	n.mu.Lock()
	defer n.mu.Unlock()
	p.Online = true
	node := &Node{net: n, self: p}
	n.nodes[p.ID] = node
	return node
}

// SetOnline marca un dispositivo como encendido o apagado.
func (n *Network) SetOnline(id string, online bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if node, ok := n.nodes[id]; ok {
		node.self.Online = online
	}
}

var _ transport.Transport = (*Node)(nil)

func (x *Node) check() error {
	if x.net.down {
		return errs.New(errs.TransportUnavailable, "red simulada caída")
	}
	return nil
}

func (x *Node) Self(context.Context) (transport.Peer, error) {
	x.net.mu.Lock()
	defer x.net.mu.Unlock()
	if err := x.check(); err != nil {
		return transport.Peer{}, err
	}
	return x.self, nil
}

func (x *Node) Devices(context.Context) ([]transport.Peer, error) {
	x.net.mu.Lock()
	defer x.net.mu.Unlock()
	if err := x.check(); err != nil {
		return nil, err
	}
	var out []transport.Peer
	for id, node := range x.net.nodes {
		if id != x.self.ID {
			out = append(out, node.self)
		}
	}
	return out, nil
}

func (x *Node) Resolve(ctx context.Context, name string) (transport.Peer, error) {
	devs, err := x.Devices(ctx)
	if err != nil {
		return transport.Peer{}, err
	}
	for _, p := range devs {
		if transport.Match(p, name) {
			return p, nil
		}
	}
	return transport.Peer{}, transport.NotFound(devs, name)
}

func (x *Node) Serve(ctx context.Context, h transport.Handler) error {
	x.net.mu.Lock()
	if err := x.check(); err != nil {
		x.net.mu.Unlock()
		return err
	}
	x.net.handlers[x.self.ID] = h
	x.net.mu.Unlock()
	transport.Ready(ctx)
	<-ctx.Done()
	x.net.mu.Lock()
	delete(x.net.handlers, x.self.ID)
	x.net.mu.Unlock()
	return nil
}

// Serving indica si un dispositivo está atendiendo peticiones (para que los
// tests esperen al servidor sin pausas fijas).
func (n *Network) Serving(id string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	_, ok := n.handlers[id]
	return ok
}

func (x *Node) Send(ctx context.Context, to transport.Peer, req transport.Request) (transport.Response, error) {
	if err := transport.ValidKind(req.Kind); err != nil {
		return transport.Response{}, err
	}
	x.net.mu.Lock()
	if err := x.check(); err != nil {
		x.net.mu.Unlock()
		return transport.Response{}, err
	}
	target, ok := x.net.nodes[to.ID]
	h := x.net.handlers[to.ID]
	from := x.self
	x.net.mu.Unlock()
	if !ok {
		return transport.Response{}, errs.Newf(errs.TransportPeerNotFound, "%q", to.Name)
	}
	if !target.self.Online || h == nil {
		return transport.Response{}, errs.Newf(errs.TransportUnreachable, "%s", to.Name)
	}
	resp, err := h(ctx, from, transport.Request{Kind: req.Kind, Payload: append([]byte(nil), req.Payload...)})
	if err != nil {
		// Como en la red real: solo el código viaja; un error sin código llega como remote_error.
		if code, ok := errs.CodeOf(err); ok {
			return transport.Response{}, errs.New(code, to.Name+": "+transport.RemoteMessage(err))
		}
		return transport.Response{}, errs.Wrap(errs.TransportRemoteError, err, to.Name)
	}
	return resp, nil
}
