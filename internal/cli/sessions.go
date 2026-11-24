package cli

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/AlejandroMoralBermejo/posta/adapters/claudecode"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/sqlitestore"
	"github.com/AlejandroMoralBermejo/posta/plugins/inbox"
	"github.com/AlejandroMoralBermejo/posta/plugins/peers"
)

// Identidad del equipo y directorio de sesiones (issue #100).

// sessionsWindow es la actividad que cuenta para el directorio.
const sessionsWindow = 7 * 24 * time.Hour

// sessionsLimit es el máximo de sesiones del directorio.
const sessionsLimit = 20

// localDirectory compone el directorio de sesiones de este dispositivo:
// las de Claude Code (con nombre, de su registro) y las de los demás agentes
// (OpenCode…, del almacén de memoria). También devuelve el resolvedor de
// direcciones (id, prefijo de 8+ o nombre) que usa el buzón.
func localDirectory(cc *claudecode.Sessions, store *sqlitestore.Store) (inbox.Sessions, inbox.Resolver) {
	list := func(ctx context.Context) []inbox.SessionInfo {
		since := time.Now().Add(-sessionsWindow)
		var out []inbox.SessionInfo
		seen := map[string]bool{}
		if cc != nil {
			for _, r := range cc.Recent(ctx, since, sessionsLimit) {
				info := inbox.SessionInfo{ID: r.ID, Name: r.Name, Agent: claudecode.AgentName, LastSeen: r.Seen.UTC()}
				if r.Cwd != "" {
					info.Project = filepath.Base(r.Cwd)
				}
				if store != nil {
					if ms, err := store.Session(ctx, r.ID); err == nil {
						info.Open = ms.EndedAt.IsZero()
						if ms.Project != "" {
							info.Project = ms.Project
						}
					}
				}
				out = append(out, info)
				seen[r.ID] = true
			}
		}
		if store != nil {
			recent, _ := store.RecentSessions(ctx, since, 4*sessionsLimit)
			for _, ms := range recent {
				if seen[ms.ID] || ms.Agent == claudecode.AgentName {
					continue // Claude Code ya está arriba, con su nombre
				}
				last := ms.StartedAt
				if !ms.EndedAt.IsZero() {
					last = ms.EndedAt
				}
				out = append(out, inbox.SessionInfo{ID: ms.ID, Agent: ms.Agent, Project: ms.Project, LastSeen: last.UTC(), Open: ms.EndedAt.IsZero()})
			}
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].LastSeen.After(out[j].LastSeen) })
		if len(out) > sessionsLimit {
			out = out[:sessionsLimit]
		}
		return out
	}
	resolve := func(ctx context.Context, addr string) string {
		addr = strings.TrimSpace(addr)
		if addr == "" {
			return ""
		}
		if cc != nil {
			if id := cc.Resolve(ctx, addr); id != "" {
				return id
			}
		}
		if store != nil { // los demás agentes: por id o prefijo
			recent, _ := store.RecentSessions(ctx, time.Now().Add(-30*24*time.Hour), 500)
			low := strings.ToLower(addr)
			for _, ms := range recent {
				if strings.EqualFold(ms.ID, addr) || (len(addr) >= 8 && strings.HasPrefix(strings.ToLower(ms.ID), low)) {
					return ms.ID
				}
			}
		}
		return ""
	}
	return list, resolve
}

// trustedPeers son los otros equipos de confianza («nombre (alias «x»)»).
func (e *env) trustedPeers(ctx context.Context) []string {
	path, err := e.peersPath()
	if err != nil {
		return nil
	}
	store, err := peers.OpenSQLite(path)
	if err != nil {
		return nil
	}
	defer func() { _ = store.Close() }()
	recs, err := peers.New(store, nil).List(ctx)
	if err != nil {
		return nil
	}
	var out []string
	for _, r := range recs {
		if r.State != peers.StateTrusted {
			continue
		}
		if r.Alias != "" {
			out = append(out, fmt.Sprintf("%s (alias «%s»)", r.Name, r.Alias))
		} else {
			out = append(out, r.Name)
		}
	}
	sort.Strings(out)
	return out
}

// selfLabel describe este equipo: «pc (alias «sobremesa-casa»)».
func (e *env) selfLabel(self transport.Peer) string {
	if a := e.settings().Identity.Alias; a != "" {
		return fmt.Sprintf("%s (alias «%s»)", self.Name, a)
	}
	return self.Name
}

// deviceLine es la línea del contexto inicial que dice al agente en qué
// equipo está y cuáles son los otros. "" si no hay red.
func (e *env) deviceLine(ctx context.Context) string {
	if e.sys.Network == nil {
		return ""
	}
	tr := e.sys.Network(e.defaultPort())
	if tr == nil {
		return ""
	}
	sctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	self, err := tr.Self(sctx)
	if err != nil {
		return ""
	}
	others := e.trustedPeers(ctx)
	line := "Este equipo: " + e.selfLabel(self) + ". "
	if len(others) == 0 {
		return line + "Aún no hay otros equipos emparejados. msg_send es SOLO para otros equipos."
	}
	return line + "Tus otros equipos: " + strings.Join(others, ", ") + ". msg_send es SOLO para esos otros equipos (nunca este)."
}

// isSelf: ¿name nombra a este equipo (nombre, nombre completo, IP o alias)?
func isSelf(self transport.Peer, alias, name string) bool {
	n := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), "."))
	if n == "" {
		return false
	}
	dns := strings.ToLower(strings.TrimSuffix(self.DNSName, "."))
	short, _, _ := strings.Cut(dns, ".")
	for _, c := range []string{strings.ToLower(self.Name), dns, short, self.Addr, strings.ToLower(alias)} {
		if c != "" && c == n {
			return true
		}
	}
	return false
}

// selfError explica que el destino es este mismo equipo.
func (e *env) selfError(ctx context.Context, self transport.Peer, name string) error {
	msg := fmt.Sprintf("«%s» es este mismo equipo (estás en %s): Posta envía a tus OTROS equipos", name, e.selfLabel(self))
	if others := e.trustedPeers(ctx); len(others) > 0 {
		msg += ": " + strings.Join(others, ", ")
	}
	return errs.New(errs.TransportSelf, msg+". Para ver las sesiones de otro equipo: posta sessions EQUIPO (sessions_list)")
}

// sessionsCmd: posta sessions [EQUIPO].
func (e *env) sessionsCmd(ctx context.Context, args []string) error {
	f := newFlags("sessions")
	port := e.port(f)
	pos, err := f.parse(args)
	if err != nil {
		return err
	}
	device, list, err := e.listSessions(ctx, e.network(*port), pos)
	if err != nil {
		return err
	}
	if list == nil {
		list = []inbox.SessionInfo{}
	}
	return e.emit(*f.json, map[string]any{"device": device, "sessions": list}, func(w io.Writer) {
		if len(list) == 0 {
			fmt.Fprintf(w, "%s: sin sesiones de agente en los últimos 7 días.\n", device)
			return
		}
		fmt.Fprintf(w, "Sesiones de %s (escríbeles con msg_send / posta msg %s - --to NOMBRE|ID):\n", device, device)
		for _, s := range list {
			fmt.Fprintf(w, "  %-40s %s\n", s.Label(), s.LastSeen.Local().Format("2006-01-02 15:04"))
		}
	})
}

// listSessions devuelve el directorio de un equipo; sin equipo (o si es
// este mismo), el de este.
func (e *env) listSessions(ctx context.Context, tr transport.Transport, pos []string) (string, []inbox.SessionInfo, error) {
	local := func() (string, []inbox.SessionInfo, error) {
		name := "este equipo"
		if tr != nil {
			if self, err := tr.Self(ctx); err == nil {
				name = self.Name
			}
		}
		return name, e.localSessionList(ctx), nil
	}
	if len(pos) == 0 {
		return local()
	}
	p, list, err := inbox.ListSessions(ctx, tr, pos[0])
	if code, _ := errs.CodeOf(err); code == errs.TransportSelf {
		return local()
	}
	return p.Name, list, err
}

// localSessionList abre los registros y devuelve el directorio local.
func (e *env) localSessionList(ctx context.Context) []inbox.SessionInfo {
	var cc *claudecode.Sessions
	if s, closeSess, err := e.openSessions(); err == nil {
		defer closeSess()
		cc = s
	}
	var store *sqlitestore.Store
	if st, _, err := e.openStore(); err == nil {
		defer func() { _ = st.Close() }()
		store = st
	}
	list, _ := localDirectory(cc, store)
	return list(ctx)
}
