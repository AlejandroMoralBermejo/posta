// Package tailscale implementa el puerto de transporte sobre el Tailscale
// instalado en el sistema (ADR 0008).
//
//   - Identidad: la LocalAPI de Tailscale (Status para este dispositivo y la
//     red, WhoIs para quien se conecta). El cliente oficial resuelve las
//     diferencias entre sistemas (socket Unix, tubería con nombre en Windows).
//   - Escucha SOLO en la IP de Tailscale de esta máquina, nunca en 0.0.0.0.
//   - Protocolo: HTTP sobre la red Tailscale. POST /posta/v1/<tipo> con el
//     cuerpo JSON; los errores viajan como {"code","message"} con el código
//     del catálogo.
package tailscale

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"tailscale.com/client/tailscale/apitype"
	"tailscale.com/ipn/ipnstate"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/plugin"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
)

// DefaultPort es el puerto TCP de Posta en la red Tailscale.
const DefaultPort = 7349

// MaxBody limita el tamaño de una petición o respuesta.
const MaxBody = 8 << 20

const pathPrefix = "/posta/v1/"

// LocalAPI es lo que el plugin usa de la LocalAPI de Tailscale
// (tailscale.com/client/local.Client lo implementa).
type LocalAPI interface {
	Status(ctx context.Context) (*ipnstate.Status, error)
	WhoIs(ctx context.Context, remoteAddr string) (*apitype.WhoIsResponse, error)
}

// Option configura el transporte.
type Option func(*Transport)

// WithPort cambia el puerto (por defecto DefaultPort).
func WithPort(p int) Option { return func(t *Transport) { t.port = p } }

// WithListener usa un listener ya abierto en lugar de abrir uno en la IP de
// Tailscale (para tests).
func WithListener(l net.Listener) Option { return func(t *Transport) { t.listener = l } }

// WithTimeout cambia el tiempo máximo de una petición (por defecto 15 s).
func WithTimeout(d time.Duration) Option { return func(t *Transport) { t.client.Timeout = d } }

// Transport implementa transport.Transport.
type Transport struct {
	api      LocalAPI
	port     int
	listener net.Listener
	client   *http.Client
	version  string
}

var _ transport.Transport = (*Transport)(nil)

// New crea el transporte. version es la versión de Posta que se anuncia.
func New(api LocalAPI, version string, opts ...Option) *Transport {
	t := &Transport{api: api, port: DefaultPort, version: version, client: &http.Client{Timeout: 15 * time.Second}}
	for _, o := range opts {
		o(t)
	}
	return t
}

// ---- identidad ---------------------------------------------------------------

func shortName(dnsName, hostName string) string {
	if dnsName != "" {
		name, _, _ := strings.Cut(strings.TrimSuffix(dnsName, "."), ".")
		if name != "" {
			return strings.ToLower(name)
		}
	}
	return strings.ToLower(hostName)
}

func firstIPv4(addrs []netip.Addr) string {
	for _, a := range addrs {
		if a.Is4() {
			return a.String()
		}
	}
	if len(addrs) > 0 {
		return addrs[0].String()
	}
	return ""
}

func (t *Transport) status(ctx context.Context) (*ipnstate.Status, error) {
	st, err := t.api.Status(ctx)
	if err != nil {
		return nil, errs.Wrap(errs.TransportUnavailable, err, "no se puede hablar con Tailscale (¿está instalado y en marcha?)")
	}
	if st.BackendState != "Running" || st.Self == nil {
		return nil, errs.Newf(errs.TransportUnavailable, "Tailscale no está conectado (estado %q); ejecuta `tailscale up`", st.BackendState)
	}
	return st, nil
}

func peerOf(st *ipnstate.Status, ps *ipnstate.PeerStatus) transport.Peer {
	p := transport.Peer{
		ID: string(ps.ID), Name: shortName(ps.DNSName, ps.HostName), DNSName: ps.DNSName,
		Addr: firstIPv4(ps.TailscaleIPs), OS: ps.OS, Online: ps.Online,
	}
	if u, ok := st.User[ps.UserID]; ok {
		p.User = u.LoginName
	}
	return p
}

func (t *Transport) Self(ctx context.Context) (transport.Peer, error) {
	st, err := t.status(ctx)
	if err != nil {
		return transport.Peer{}, err
	}
	p := peerOf(st, st.Self)
	p.Online = true
	return p, nil
}

func (t *Transport) Devices(ctx context.Context) ([]transport.Peer, error) {
	st, err := t.status(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]transport.Peer, 0, len(st.Peer))
	for _, ps := range st.Peer {
		out = append(out, peerOf(st, ps))
	}
	return out, nil
}

func (t *Transport) Resolve(ctx context.Context, name string) (transport.Peer, error) {
	peers, err := t.Devices(ctx)
	if err != nil {
		return transport.Peer{}, err
	}
	for _, p := range peers {
		if transport.Match(p, name) {
			return p, nil
		}
	}
	return transport.Peer{}, transport.NotFound(peers, name)
}

func (t *Transport) whoIs(ctx context.Context, remoteAddr string) (transport.Peer, error) {
	w, err := t.api.WhoIs(ctx, remoteAddr)
	if err != nil || w == nil || w.Node == nil {
		return transport.Peer{}, errs.Wrap(errs.TransportUnidentified, err, remoteAddr)
	}
	p := transport.Peer{ID: string(w.Node.StableID), Name: shortName(w.Node.Name, ""), DNSName: w.Node.Name, Online: true}
	if w.UserProfile != nil {
		p.User = w.UserProfile.LoginName
	}
	for _, pre := range w.Node.Addresses {
		if pre.Addr().Is4() {
			p.Addr = pre.Addr().String()
			break
		}
	}
	return p, nil
}

// ---- servidor -------------------------------------------------------------------

type wireError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func httpStatus(err error) int {
	switch errs.ExitCode(err) {
	case errs.ExitNotFound:
		return http.StatusNotFound
	case errs.ExitInvalid, errs.ExitUsage:
		return http.StatusBadRequest
	case errs.ExitDenied:
		return http.StatusForbidden
	case errs.ExitConflict:
		return http.StatusConflict
	case errs.ExitUnavailable:
		return http.StatusServiceUnavailable
	}
	return http.StatusInternalServerError
}

// writeError envía el código del catálogo. Un error sin código se envía
// como transport.remote_error con un mensaje genérico: su texto puede
// contener detalles internos (rutas, datos) que no deben salir del equipo.
func writeError(w http.ResponseWriter, err error) {
	code, ok := errs.CodeOf(err)
	msg := transport.RemoteMessage(err)
	if !ok {
		code, msg = errs.TransportRemoteError, "error interno del dispositivo remoto"
		err = errs.New(code, msg)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(httpStatus(err))
	_ = json.NewEncoder(w).Encode(wireError{Code: code.String(), Message: msg})
}

// Serve escucha en la IP de Tailscale de este dispositivo hasta que ctx termina.
func (t *Transport) Serve(ctx context.Context, h transport.Handler) error {
	l := t.listener
	if l == nil {
		self, err := t.Self(ctx)
		if err != nil {
			return err
		}
		if self.Addr == "" {
			return errs.New(errs.TransportUnavailable, "este dispositivo no tiene IP de Tailscale")
		}
		addr := net.JoinHostPort(self.Addr, strconv.Itoa(t.port))
		if l, err = net.Listen("tcp", addr); err != nil {
			return errs.Wrap(errs.TransportUnavailable, err, "escuchar en "+addr)
		}
	}
	srv := &http.Server{
		Handler:           t.handler(h),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	transport.Ready(ctx)
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return errs.Wrap(errs.TransportUnavailable, err, "servir")
	}
	return nil
}

func (t *Transport) handler(h transport.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kind, ok := strings.CutPrefix(r.URL.Path, pathPrefix)
		if r.Method != http.MethodPost || !ok {
			writeError(w, errs.New(errs.TransportUnknownKind, r.Method+" "+r.URL.Path))
			return
		}
		if err := transport.ValidKind(kind); err != nil {
			writeError(w, err)
			return
		}
		from, err := t.whoIs(r.Context(), r.RemoteAddr)
		if err != nil {
			writeError(w, err)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, MaxBody+1))
		if err != nil {
			writeError(w, errs.Wrap(errs.Invalid, err, "leer la petición"))
			return
		}
		if len(body) > MaxBody {
			writeError(w, errs.Newf(errs.Invalid, "petición de más de %d bytes", MaxBody))
			return
		}
		resp, err := h(r.Context(), from, transport.Request{Kind: kind, Payload: body})
		if err != nil {
			writeError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Posta-Version", t.version)
		_, _ = w.Write(resp.Payload)
	})
}

// ---- cliente --------------------------------------------------------------------

func (t *Transport) Send(ctx context.Context, to transport.Peer, req transport.Request) (transport.Response, error) {
	if err := transport.ValidKind(req.Kind); err != nil {
		return transport.Response{}, err
	}
	if to.Addr == "" {
		return transport.Response{}, errs.Newf(errs.TransportPeerNotFound, "%s no tiene dirección", to.Name)
	}
	url := "http://" + net.JoinHostPort(to.Addr, strconv.Itoa(t.port)) + pathPrefix + req.Kind
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(req.Payload))
	if err != nil {
		return transport.Response{}, errs.Wrap(errs.Invalid, err, "petición")
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("X-Posta-Version", t.version)
	res, err := t.client.Do(hr)
	if err != nil {
		where := fmt.Sprintf("%s (%s)", to.Name, to.Addr)
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			// Sin respuesta ninguna (ni un rechazo): apagado, o un cortafuegos
			// que descarta las conexiones; el de Windows es el caso típico (#98).
			where += ": no contesta (apagado, sin red, o su cortafuegos lo bloquea; si es Windows, ejecuta allí «posta service firewall»)"
		}
		return transport.Response{}, errs.Wrap(errs.TransportUnreachable, err, where)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(res.Body, MaxBody+1))
	if err != nil || len(body) > MaxBody {
		return transport.Response{}, errs.Wrap(errs.TransportUnreachable, err, "respuesta incompleta o demasiado grande")
	}
	if res.StatusCode != http.StatusOK {
		var we wireError
		if json.Unmarshal(body, &we) == nil {
			if info, ok := errs.Lookup(we.Code); ok {
				return transport.Response{}, errs.New(info.Code, to.Name+": "+we.Message)
			}
		}
		return transport.Response{}, errs.Newf(errs.TransportRemoteError, "%s respondió %d", to.Name, res.StatusCode)
	}
	return transport.Response{Payload: body}, nil
}

// ---- plugin -----------------------------------------------------------------------

// Plugin registra el transporte en el núcleo.
type Plugin struct{ T *Transport }

var _ plugin.Plugin = Plugin{}

func (Plugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		ID: "posta.tailscale", Version: "0.1.0", MinKernel: "0.1.0",
		Capabilities: []string{"net.listen", "net.dial"},
	}
}

// Start ofrece el transporte al núcleo para que otros plugins lo usen.
func (p Plugin) Start(_ context.Context, h *plugin.Handle) error {
	return h.ProvideTransport(p.T)
}
