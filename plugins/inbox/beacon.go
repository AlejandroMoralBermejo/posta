package inbox

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/transport"
)

// Baliza de encuentro (issue #102). Una sesión emite un código corto
// («K7Q-4MX») que queda guardado SOLO en su dispositivo; el humano se lo
// dice al otro agente, que pregunta por él a sus dispositivos emparejados y,
// al encontrarlo, saluda a la sesión emisora con su id: quedan conectadas.
// Una baliza solo dice dónde está una sesión; no concede ninguna confianza.

// KindBeaconFind pregunta a un dispositivo por una baliza.
const KindBeaconFind = "beacon.find.v1"

// BeaconTTL es lo que dura una baliza.
const BeaconTTL = 30 * time.Minute

// beaconAlphabet no tiene caracteres que se confundan al dictarlos (0/O, 1/I/L).
const beaconAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

const beaconLen = 6

// maxBeaconNote limita la nota de una baliza.
const maxBeaconNote = 200

// Beacon es una baliza activa.
type Beacon struct {
	Code    string    `json:"code"`             // «K7Q-4MX»
	Session string    `json:"session"`          // id de la sesión emisora
	Name    string    `json:"name,omitempty"`   // nombre de la sesión emisora
	Note    string    `json:"note,omitempty"`   // con quién quiere hablar, para qué
	Device  string    `json:"device,omitempty"` // dispositivo donde está (lo rellena quien la encuentra)
	Expires time.Time `json:"expires_at"`
}

// BeaconStore guarda las balizas de este dispositivo. canon es el código
// sin guion.
type BeaconStore interface {
	// PutBeacon guarda b, borra las caducadas y la anterior de la misma
	// sesión. Si el código ya existe devuelve storage.conflict.
	PutBeacon(ctx context.Context, canon string, b Beacon, now time.Time) error
	// GetBeacon devuelve la baliza activa con ese código.
	GetBeacon(ctx context.Context, canon string, now time.Time) (Beacon, bool, error)
}

// NormalizeBeacon deja solo letras y números, en mayúsculas («k7q 4mx» → «K7Q4MX»).
func NormalizeBeacon(code string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(code) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func formatBeacon(canon string) string {
	if len(canon) != beaconLen {
		return canon
	}
	return canon[:3] + "-" + canon[3:]
}

func newBeaconCode() (string, error) {
	b := make([]byte, beaconLen)
	max := big.NewInt(int64(len(beaconAlphabet)))
	for i := range b {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b[i] = beaconAlphabet[n.Int64()]
	}
	return string(b), nil
}

func checkBeaconCode(code string) (string, error) {
	canon := NormalizeBeacon(code)
	if len(canon) != beaconLen {
		return "", errs.Newf(errs.Invalid, "«%s» no es un código de baliza: son %d caracteres, como K7Q-4MX", code, beaconLen)
	}
	return canon, nil
}

func (s *Service) beacons() (BeaconStore, error) {
	b, ok := s.store.(BeaconStore)
	if !ok {
		return nil, errs.New(errs.Internal, "este buzón no guarda balizas")
	}
	return b, nil
}

// ResolveSession convierte una dirección (id, prefijo o nombre) en el id de
// una sesión de este dispositivo, o "" si no hay ninguna (o no se sabe).
func (s *Service) ResolveSession(ctx context.Context, addr string) string {
	if s.resolver == nil {
		return ""
	}
	return s.resolver(ctx, addr)
}

// SessionName es el nombre de una sesión de este dispositivo ("" si no tiene).
func (s *Service) SessionName(ctx context.Context, id string) string {
	if s.namer == nil {
		return ""
	}
	return s.namer(ctx, id)
}

// EmitBeacon crea la baliza de la sesión me. Sustituye a la anterior de esa
// sesión.
func (s *Service) EmitBeacon(ctx context.Context, me, note string) (Beacon, error) {
	me = strings.TrimSpace(me)
	if me == "" {
		return Beacon{}, errs.New(errs.Invalid, "falta me: tu id de sesión (la baliza dice a quién saludar)")
	}
	if s.resolver != nil {
		id := s.resolver(ctx, me)
		if id == "" {
			return Beacon{}, errs.Newf(errs.SessionUnknown, "la sesión «%s» no está registrada en este equipo: usa tu id de agente del contexto inicial", me)
		}
		me = id
	}
	note = strings.TrimSpace(note)
	if r := []rune(note); len(r) > maxBeaconNote {
		note = string(r[:maxBeaconNote])
	}
	store, err := s.beacons()
	if err != nil {
		return Beacon{}, err
	}
	now := s.now().UTC()
	for range 5 {
		canon, err := newBeaconCode()
		if err != nil {
			return Beacon{}, errs.Wrap(errs.Internal, err, "generar la baliza")
		}
		b := Beacon{Code: formatBeacon(canon), Session: me, Name: s.SessionName(ctx, me), Note: note, Expires: now.Add(BeaconTTL)}
		err = store.PutBeacon(ctx, canon, b, now)
		if code, _ := errs.CodeOf(err); code == errs.StorageConflict {
			continue // código repetido: otro
		}
		return b, err
	}
	return Beacon{}, errs.New(errs.Internal, "no se pudo generar un código de baliza libre")
}

// LookupBeacon busca una baliza activa de este dispositivo.
func (s *Service) LookupBeacon(ctx context.Context, code string) (Beacon, error) {
	canon, err := checkBeaconCode(code)
	if err != nil {
		return Beacon{}, err
	}
	store, err := s.beacons()
	if err != nil {
		return Beacon{}, err
	}
	b, ok, err := store.GetBeacon(ctx, canon, s.now().UTC())
	if err != nil {
		return Beacon{}, err
	}
	if !ok {
		return Beacon{}, errs.Newf(errs.BeaconUnknown, "no hay ninguna baliza %s activa en este equipo", formatBeacon(canon))
	}
	return b, nil
}

// HandleBeacon atiende beacon.find.v1. Debe ir detrás del filtro de confianza.
func (s *Service) HandleBeacon(ctx context.Context, _ transport.Peer, req transport.Request) (transport.Response, error) {
	var in struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(req.Payload, &in); err != nil {
		return transport.Response{}, errs.Wrap(errs.Invalid, err, "petición de baliza mal formada")
	}
	b, err := s.LookupBeacon(ctx, in.Code)
	if err != nil {
		return transport.Response{}, err
	}
	out, _ := json.Marshal(b)
	return transport.Response{Payload: out}, nil
}

// beaconAskTimeout es lo que se espera a cada dispositivo.
const beaconAskTimeout = 5 * time.Second

// FindBeacon pregunta por una baliza a varios dispositivos a la vez y
// devuelve la primera que aparece, con su dispositivo.
func FindBeacon(ctx context.Context, net transport.Transport, devices []string, code string) (Beacon, error) {
	canon, err := checkBeaconCode(code)
	if err != nil {
		return Beacon{}, err
	}
	shown := formatBeacon(canon)
	if len(devices) == 0 {
		return Beacon{}, errs.Newf(errs.BeaconUnknown, "la baliza %s no está en este equipo y no tienes otros equipos emparejados", shown)
	}
	payload, _ := json.Marshal(map[string]string{"code": canon})
	type result struct {
		device string
		b      Beacon
		err    error
	}
	ch := make(chan result, len(devices))
	var wg sync.WaitGroup
	for _, d := range devices {
		wg.Add(1)
		go func(d string) {
			defer wg.Done()
			actx, cancel := context.WithTimeout(ctx, beaconAskTimeout)
			defer cancel()
			p, err := net.Resolve(actx, d)
			if err != nil {
				ch <- result{device: d, err: err}
				return
			}
			resp, err := net.Send(actx, p, transport.Request{Kind: KindBeaconFind, Payload: payload})
			if err != nil {
				ch <- result{device: p.Name, err: err}
				return
			}
			var b Beacon
			if err := json.Unmarshal(resp.Payload, &b); err != nil || b.Session == "" {
				ch <- result{device: p.Name, err: errs.New(errs.TransportRemoteError, "respuesta de baliza mal formada")}
				return
			}
			b.Device = p.Name
			ch <- result{device: p.Name, b: b}
		}(d)
	}
	go func() { wg.Wait(); close(ch) }()
	var asked, silent []string
	for r := range ch {
		if r.err == nil {
			return r.b, nil
		}
		code, _ := errs.CodeOf(r.err)
		switch code {
		case errs.BeaconUnknown:
			asked = append(asked, r.device)
		case errs.TransportUnknownKind:
			silent = append(silent, r.device+" (su Posta no conoce las balizas: posta upgrade)")
		default:
			silent = append(silent, fmt.Sprintf("%s (%s)", r.device, code))
		}
	}
	sort.Strings(asked)
	sort.Strings(silent)
	msg := fmt.Sprintf("ningún equipo tiene la baliza %s activa", shown)
	if len(asked) > 0 {
		msg += "; la buscaron: este equipo, " + strings.Join(asked, ", ")
	}
	if len(silent) > 0 {
		msg += "; no respondieron: " + strings.Join(silent, ", ")
	}
	return Beacon{}, errs.New(errs.BeaconUnknown, msg+". Comprueba el código o pide que emitan otra (caducan a los 30 minutos)")
}

// BeaconInstruction es lo que el agente emisor debe decir al usuario.
func BeaconInstruction(b Beacon) string {
	return fmt.Sprintf("Dile al usuario: «pídele al otro agente que busque la baliza %s» (caduca a las %s). Después espera el saludo con inbox_wait(me=tu id).",
		b.Code, b.Expires.Local().Format("15:04"))
}

// Found es una baliza encontrada y el saludo enviado a su sesión.
type Found struct {
	Beacon
	GreetingID int64 `json:"greeting_id" jsonschema:"id del saludo en el buzón de la sesión emisora"`
}

// Rendezvous busca una baliza (primero en este dispositivo, después en
// devices) y saluda a la sesión que la emitió con el id de me, para que las
// dos sesiones queden conectadas.
func Rendezvous(ctx context.Context, box *Service, net transport.Transport, devices []string, code, me string) (Found, error) {
	me = strings.TrimSpace(me)
	if me == "" {
		return Found{}, errs.New(errs.Invalid, "falta me: tu id de sesión (para que la otra sesión pueda responderte)")
	}
	if id := box.ResolveSession(ctx, me); id != "" {
		me = id
	}
	here := "este equipo"
	if self, err := net.Self(ctx); err == nil {
		here = self.Name
	}
	b, err := box.LookupBeacon(ctx, code)
	switch c, _ := errs.CodeOf(err); {
	case err == nil:
		b.Device = here
	case c == errs.BeaconUnknown:
		if b, err = FindBeacon(ctx, net, devices, code); err != nil {
			return Found{}, err
		}
	default:
		return Found{}, err
	}
	if b.Device == here && strings.EqualFold(b.Session, me) {
		return Found{}, errs.Newf(errs.TransportSelf, "la baliza %s es tuya: pásale el código a la OTRA sesión para que la busque ella", b.Code)
	}
	who := me
	if name := box.SessionName(ctx, me); name != "" {
		who = fmt.Sprintf("«%s» (id %s)", name, me)
	}
	text := fmt.Sprintf("🔗 He encontrado tu baliza %s. Soy la sesión %s en el equipo %s. Respóndeme con msg_send(device=%q, to=%q, me=tu id).",
		b.Code, who, here, here, me)
	_, id, err := Send(ctx, net, b.Device, Delivery{Type: TypeMessage, Title: "Baliza " + b.Code, Body: text, To: b.Session, FromSession: me})
	if err != nil {
		return Found{Beacon: b}, err
	}
	return Found{Beacon: b, GreetingID: id}, nil
}

// ---- almacenes ---------------------------------------------------------------------

const beaconSchema = `CREATE TABLE IF NOT EXISTS beacons (
	code TEXT PRIMARY KEY, session TEXT NOT NULL, name TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '',
	expires_at INTEGER NOT NULL)`

func (s *SQLiteStore) PutBeacon(ctx context.Context, canon string, b Beacon, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return errs.Wrap(errs.StorageFailure, err, "guardar la baliza")
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "DELETE FROM beacons WHERE expires_at <= ? OR session = ?", now.UnixNano(), b.Session); err != nil {
		return errs.Wrap(errs.StorageFailure, err, "guardar la baliza")
	}
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM beacons WHERE code = ?", canon).Scan(&n); err != nil {
		return errs.Wrap(errs.StorageFailure, err, "guardar la baliza")
	}
	if n > 0 {
		return errs.New(errs.StorageConflict, "código de baliza repetido")
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO beacons (code, session, name, note, expires_at) VALUES (?, ?, ?, ?, ?)",
		canon, b.Session, b.Name, b.Note, b.Expires.UnixNano()); err != nil {
		return errs.Wrap(errs.StorageFailure, err, "guardar la baliza")
	}
	if err := tx.Commit(); err != nil {
		return errs.Wrap(errs.StorageFailure, err, "guardar la baliza")
	}
	return nil
}

func (s *SQLiteStore) GetBeacon(ctx context.Context, canon string, now time.Time) (Beacon, bool, error) {
	var b Beacon
	var exp int64
	err := s.db.QueryRowContext(ctx, "SELECT session, name, note, expires_at FROM beacons WHERE code = ? AND expires_at > ?", canon, now.UnixNano()).
		Scan(&b.Session, &b.Name, &b.Note, &exp)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Beacon{}, false, nil
		}
		return Beacon{}, false, errs.Wrap(errs.StorageFailure, err, "leer la baliza")
	}
	b.Code, b.Expires = formatBeacon(canon), time.Unix(0, exp).UTC()
	return b, true, nil
}

type memBeacon struct {
	canon string
	b     Beacon
}

func (s *MemoryStore) PutBeacon(_ context.Context, canon string, b Beacon, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.beacons[:0]
	for _, x := range s.beacons {
		if x.b.Expires.After(now) && x.b.Session != b.Session {
			kept = append(kept, x)
		}
	}
	s.beacons = kept
	for _, x := range s.beacons {
		if x.canon == canon {
			return errs.New(errs.StorageConflict, "código de baliza repetido")
		}
	}
	s.beacons = append(s.beacons, memBeacon{canon: canon, b: b})
	return nil
}

func (s *MemoryStore) GetBeacon(_ context.Context, canon string, now time.Time) (Beacon, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.beacons {
		if x.canon == canon && x.b.Expires.After(now) {
			return x.b, true, nil
		}
	}
	return Beacon{}, false, nil
}
