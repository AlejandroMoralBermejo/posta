package tailscale_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"tailscale.com/client/tailscale/apitype"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/tailcfg"
	"tailscale.com/types/key"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport/transporttest"
	"github.com/AlejandroMoralBermejo/posta/plugins/tailscale"
)

// node describe un dispositivo de la red simulada.
type node struct {
	id, host, dns, user, ip string
	uid                     tailcfg.UserID
}

func (n node) peerStatus() *ipnstate.PeerStatus {
	return &ipnstate.PeerStatus{
		ID: tailcfg.StableNodeID(n.id), HostName: n.host, DNSName: n.dns, OS: "linux", Online: true,
		TailscaleIPs: []netip.Addr{netip.MustParseAddr(n.ip)}, UserID: n.uid,
	}
}

// fakeAPI simula la LocalAPI de un dispositivo.
type fakeAPI struct {
	mu     sync.Mutex
	self   node
	others []node
	whois  map[string]node // IP remota → dispositivo
	down   bool
	state  string
}

func (f *fakeAPI) Status(context.Context) (*ipnstate.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return nil, errors.New("dial unix /var/run/tailscale/tailscaled.sock: connect: no such file")
	}
	st := &ipnstate.Status{BackendState: f.state, Self: f.self.peerStatus(), Peer: map[key.NodePublic]*ipnstate.PeerStatus{},
		User: map[tailcfg.UserID]tailcfg.UserProfile{}}
	if st.BackendState == "" {
		st.BackendState = "Running"
	}
	for _, n := range append([]node{f.self}, f.others...) {
		st.User[n.uid] = tailcfg.UserProfile{ID: n.uid, LoginName: n.user}
	}
	for _, n := range f.others {
		st.Peer[key.NewNode().Public()] = n.peerStatus()
	}
	return st, nil
}

func (f *fakeAPI) WhoIs(_ context.Context, remoteAddr string) (*apitype.WhoIsResponse, error) {
	host, _, _ := net.SplitHostPort(remoteAddr)
	f.mu.Lock()
	n, ok := f.whois[host]
	f.mu.Unlock()
	if !ok {
		return nil, errors.New("no match for IP:port")
	}
	return &apitype.WhoIsResponse{
		Node:        &tailcfg.Node{StableID: tailcfg.StableNodeID(n.id), Name: n.dns, Addresses: []netip.Prefix{netip.MustParsePrefix(n.ip + "/32")}},
		UserProfile: &tailcfg.UserProfile{ID: n.uid, LoginName: n.user},
	}, nil
}

var (
	alfa = node{id: "nAlfa", host: "Alfa-PC", dns: "alfa.tail1.ts.net.", user: "ana@example.com", ip: "127.0.0.1", uid: 1}
	beta = node{id: "nBeta", host: "beta", dns: "beta.tail1.ts.net.", user: "ana@example.com", ip: "127.0.0.1", uid: 1}
)

func TestConformance(t *testing.T) {
	transporttest.Run(t, func(t *testing.T) transporttest.Pair {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = l.Close() })
		port := l.Addr().(*net.TCPAddr).Port
		apiA := &fakeAPI{self: alfa, others: []node{beta}}
		apiB := &fakeAPI{self: beta, others: []node{alfa}, whois: map[string]node{"127.0.0.1": alfa}}
		a := tailscale.New(apiA, "test", tailscale.WithPort(port), tailscale.WithTimeout(5*time.Second))
		b := tailscale.New(apiB, "test", tailscale.WithPort(port), tailscale.WithListener(l))
		return transporttest.Pair{
			A: a, B: b,
			// El listener ya está abierto: las conexiones esperan en la cola hasta que Serve las acepta.
			WaitServing: func(*testing.T) {},
			StopB:       func() { _ = l.Close() },
			NetworkDown: func() { apiA.mu.Lock(); apiA.down = true; apiA.mu.Unlock() },
		}
	})
}

func TestShortNamesComeFromMagicDNS(t *testing.T) {
	tr := tailscale.New(&fakeAPI{self: alfa, others: []node{beta}}, "test")
	self, err := tr.Self(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if self.Name != "alfa" || self.User != "ana@example.com" || self.Addr != "127.0.0.1" || self.ID != "nAlfa" {
		t.Fatalf("Self = %+v", self)
	}
}

func TestNotRunningIsUnavailable(t *testing.T) {
	tr := tailscale.New(&fakeAPI{self: alfa, state: "NeedsLogin"}, "test")
	_, err := tr.Self(context.Background())
	errstest.AssertCode(t, err, errs.TransportUnavailable)
	errstest.AssertCode(t, tr.Serve(context.Background(), nil), errs.TransportUnavailable)
}

// Una conexión que la red no sabe identificar se rechaza antes de llegar al handler.
func TestUnidentifiedSenderIsRejected(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	b := tailscale.New(&fakeAPI{self: beta, whois: map[string]node{}}, "test", tailscale.WithListener(l))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	called := false
	go func() {
		_ = b.Serve(ctx, func(context.Context, transport.Peer, transport.Request) (transport.Response, error) {
			called = true
			return transport.Response{}, nil
		})
		close(done)
	}()
	defer func() { cancel(); <-done }()

	a := tailscale.New(&fakeAPI{self: alfa}, "test", tailscale.WithPort(port))
	_, err = a.Send(context.Background(), transport.Peer{Name: "beta", Addr: "127.0.0.1"}, transport.Request{Kind: "net.ping.v1"})
	errstest.AssertCode(t, err, errs.TransportUnidentified)
	if called {
		t.Fatal("el handler recibió una petición sin identificar")
	}
}

// Serve sin listener inyectado escucha en la IP de Tailscale, nunca en todas las interfaces.
func TestServeBindsOnlyTheTailnetAddress(t *testing.T) {
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := probe.Addr().(*net.TCPAddr).Port
	_ = probe.Close()

	tr := tailscale.New(&fakeAPI{self: alfa, whois: map[string]node{"127.0.0.1": beta}}, "test", tailscale.WithPort(port))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- tr.Serve(ctx, func(_ context.Context, from transport.Peer, _ transport.Request) (transport.Response, error) {
			return transport.Response{Payload: []byte(`"` + from.Name + `"`)}, nil
		})
	}()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Serve: %v", err)
		}
	}()

	// Esperar a que el puerto acepte conexiones en la IP de Tailscale (127.0.0.1 en la simulación).
	deadline := time.Now().Add(5 * time.Second)
	for {
		c, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", itoa(port)))
		if err == nil {
			_ = c.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("Serve no empezó a escuchar: %v", err)
		}
	}
	res, err := http.Post("http://127.0.0.1:"+itoa(port)+"/posta/v1/net.ping.v1", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("estado %d", res.StatusCode)
	}
	// La IP de la interfaz de loopback ::1 no es la de Tailscale: no debe aceptar ahí.
	if c, err := net.Dial("tcp", net.JoinHostPort("::1", itoa(port))); err == nil {
		_ = c.Close()
		t.Fatal("escucha en una dirección que no es la de Tailscale")
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

// Un equipo que no contesta nada (típico de un cortafuegos que descarta las
// conexiones) da una pista; uno que rechaza la conexión (sin Posta), no (#98).
func TestSilentPeerHintsAtTheFirewall(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	go func() { // acepta y calla
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			defer func() { _ = c.Close() }()
		}
	}()
	port := l.Addr().(*net.TCPAddr).Port
	a := tailscale.New(&fakeAPI{self: alfa}, "test", tailscale.WithPort(port), tailscale.WithTimeout(200*time.Millisecond))
	_, err = a.Send(context.Background(), transport.Peer{Name: "beta", Addr: "127.0.0.1"}, transport.Request{Kind: "net.ping.v1"})
	errstest.AssertCode(t, err, errs.TransportUnreachable)
	if !strings.Contains(err.Error(), "posta service firewall") {
		t.Fatalf("sin pista del cortafuegos: %v", err)
	}

	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cport := closed.Addr().(*net.TCPAddr).Port
	_ = closed.Close()
	b := tailscale.New(&fakeAPI{self: alfa}, "test", tailscale.WithPort(cport), tailscale.WithTimeout(time.Second))
	_, err = b.Send(context.Background(), transport.Peer{Name: "beta", Addr: "127.0.0.1"}, transport.Request{Kind: "net.ping.v1"})
	errstest.AssertCode(t, err, errs.TransportUnreachable)
	if strings.Contains(err.Error(), "cortafuegos") {
		t.Fatalf("un rechazo no es el cortafuegos: %v", err)
	}
}
