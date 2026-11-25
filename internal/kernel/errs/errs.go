// Package errs es el catálogo cerrado de códigos de error de Posta
// (docs/errores.md).
//
// Un Code solo se puede crear dentro de este paquete: el tipo no tiene
// campos exportados y el catálogo es la única fuente de valores. Así, el
// compilador impide usar un código que no esté en el catálogo.
//
// Los tests comprueban códigos (errs.CodeOf, errstest.AssertCode), nunca
// mensajes.
package errs

import (
	"errors"
	"fmt"
	"sort"
)

// Code identifica un tipo de error de forma estable, con espacio de nombres
// (por ejemplo, "storage.not_found").
type Code struct{ id string }

// String devuelve el identificador estable del código.
func (c Code) String() string { return c.id }

// Códigos de salida de la CLI. Son estables: los scripts pueden depender de ellos.
const (
	ExitOK          = 0
	ExitInternal    = 1
	ExitUsage       = 2
	ExitNotFound    = 3
	ExitInvalid     = 4
	ExitConflict    = 5
	ExitDenied      = 6
	ExitUnavailable = 7
)

// Códigos de error MCP (JSON-RPC 2.0). Los de -32000 a -32099 son de la
// aplicación.
const (
	MCPInvalidParams = -32602
	MCPInternal      = -32603
	MCPNotFound      = -32001
	MCPConflict      = -32009
	MCPDenied        = -32003
	MCPUnavailable   = -32004
)

// Info describe un código del catálogo.
type Info struct {
	Code        Code
	Description string
	Exit        int
	MCP         int
}

var catalog = map[string]Info{}

func def(id, description string, exit, mcp int) Code {
	if _, dup := catalog[id]; dup {
		panic("errs: código duplicado en el catálogo: " + id)
	}
	c := Code{id}
	catalog[id] = Info{Code: c, Description: description, Exit: exit, MCP: mcp}
	return c
}

// Catálogo. Al añadir un código: documentarlo en docs/errores.md (un test lo comprueba).
var (
	Internal = def("internal", "Error interno inesperado", ExitInternal, MCPInternal)
	Invalid  = def("invalid_input", "Entrada inválida", ExitInvalid, MCPInvalidParams)
	Timeout  = def("timeout", "Se agotó el tiempo de espera sin novedades", ExitUnavailable, MCPUnavailable)
	Canceled = def("canceled", "El humano canceló la operación (por ejemplo, en la ventana de permisos del sistema)", ExitDenied, MCPDenied)

	StorageNotFound = def("storage.not_found", "La memoria o sesión no existe", ExitNotFound, MCPNotFound)
	StorageInvalid  = def("storage.invalid_input", "Datos de memoria o sesión inválidos", ExitInvalid, MCPInvalidParams)
	StorageConflict = def("storage.conflict", "La operación choca con el estado actual (por ejemplo, sesión ya cerrada)", ExitConflict, MCPConflict)
	StorageFailure  = def("storage.failure", "Fallo del almacenamiento subyacente", ExitInternal, MCPInternal)
	// IntegrityBroken: un registro encadenado no supera la verificación.
	IntegrityBroken = def("integrity.broken", "El registro no supera la verificación de integridad (alterado o dañado)", ExitConflict, MCPConflict)
	// Contraseña de Posta (acciones que conceden confianza o bajan la seguridad).
	AuthRequired = def("auth.required", "Hace falta la contraseña de Posta, escrita por el humano en una terminal", ExitDenied, MCPDenied)
	AuthInvalid  = def("auth.invalid", "La contraseña de Posta no es correcta", ExitDenied, MCPDenied)

	EventUnknown       = def("event.unknown", "El evento no existe en el catálogo", ExitInvalid, MCPInvalidParams)
	EventHandlerFailed = def("event.handler_failed", "Un suscriptor falló al procesar un evento", ExitInternal, MCPInternal)

	PluginInvalidManifest     = def("plugin.invalid_manifest", "La ficha del plugin es inválida", ExitInvalid, MCPInvalidParams)
	PluginDuplicateID         = def("plugin.duplicate_id", "Ya hay un plugin registrado con ese id", ExitConflict, MCPConflict)
	PluginVersionIncompatible = def("plugin.version_incompatible", "El plugin requiere una versión del núcleo más nueva", ExitConflict, MCPConflict)
	PluginUnknownCapability   = def("plugin.unknown_capability", "El plugin pide una capacidad que no existe", ExitInvalid, MCPInvalidParams)
	PluginCapabilityDenied    = def("plugin.capability_denied", "El plugin no tiene concedida esa capacidad", ExitDenied, MCPDenied)
	PluginNoProvider          = def("plugin.no_provider", "Ningún plugin activo proporciona ese servicio", ExitUnavailable, MCPUnavailable)

	TransportUnavailable  = def("transport.unavailable", "La red entre dispositivos no está disponible o no tiene sesión iniciada", ExitUnavailable, MCPUnavailable)
	TransportUnidentified = def("transport.unidentified", "No se pudo identificar al remitente en la red", ExitDenied, MCPDenied)
	TransportPeerNotFound = def("transport.peer_not_found", "No hay ningún dispositivo con ese nombre en la red", ExitNotFound, MCPNotFound)
	TransportUnreachable  = def("transport.unreachable", "El dispositivo no responde (apagado, sin Posta o sin red)", ExitUnavailable, MCPUnavailable)
	TransportUnknownKind  = def("transport.unknown_kind", "El dispositivo remoto no atiende ese tipo de petición", ExitInvalid, MCPInvalidParams)
	PeerNotTrusted        = def("peer.not_trusted", "El dispositivo no está emparejado o se revocó su confianza", ExitDenied, MCPDenied)
	PeerNotFound          = def("peer.not_found", "No hay ningún par ni solicitud con ese nombre", ExitNotFound, MCPNotFound)
	PeerIsSelf            = def("peer.self", "Un dispositivo no puede emparejarse consigo mismo", ExitInvalid, MCPInvalidParams)
	PeerTooManyRequests   = def("peer.too_many_requests", "Hay demasiadas solicitudes de emparejamiento pendientes", ExitUnavailable, MCPUnavailable)

	TransportSelf  = def("transport.self", "El destino es este mismo dispositivo sin una sesión concreta (o tu propia sesión)", ExitInvalid, MCPInvalidParams)
	SessionUnknown = def("session.unknown", "No hay ninguna sesión con ese id o nombre en el dispositivo de destino", ExitNotFound, MCPNotFound)
	BeaconUnknown  = def("beacon.unknown", "Ninguno de tus dispositivos tiene una baliza activa con ese código", ExitNotFound, MCPNotFound)

	TransportRemoteError = def("transport.remote_error", "El dispositivo remoto devolvió un error sin código conocido", ExitInternal, MCPInternal)
)

// Catalog devuelve todos los códigos, ordenados por identificador.
func Catalog() []Info {
	out := make([]Info, 0, len(catalog))
	for _, info := range catalog {
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code.id < out[j].Code.id })
	return out
}

// Lookup busca un código por su identificador.
func Lookup(id string) (Info, bool) {
	info, ok := catalog[id]
	return info, ok
}

// Error es un error con código del catálogo.
type Error struct {
	Code Code
	Msg  string
	Err  error
}

func (e *Error) Error() string {
	switch {
	case e.Msg != "" && e.Err != nil:
		return fmt.Sprintf("%s: %s: %v", e.Code.id, e.Msg, e.Err)
	case e.Msg != "":
		return e.Code.id + ": " + e.Msg
	case e.Err != nil:
		return fmt.Sprintf("%s: %v", e.Code.id, e.Err)
	}
	return e.Code.id
}

func (e *Error) Unwrap() error { return e.Err }

// Is hace que errors.Is(err, errs.New(code, "")) compare por código.
func (e *Error) Is(target error) bool {
	var t *Error
	return errors.As(target, &t) && t.Code == e.Code
}

// New crea un error con código. Un Code vacío (valor cero) se convierte en Internal.
func New(code Code, msg string) *Error {
	return &Error{Code: normalize(code), Msg: msg}
}

// Newf crea un error con código y mensaje con formato.
func Newf(code Code, format string, args ...any) *Error {
	return New(code, fmt.Sprintf(format, args...))
}

// Wrap envuelve una causa con un código.
func Wrap(code Code, err error, msg string) *Error {
	return &Error{Code: normalize(code), Msg: msg, Err: err}
}

func normalize(c Code) Code {
	if _, ok := catalog[c.id]; !ok {
		return Internal
	}
	return c
}

// CodeOf devuelve el código del primer *Error de la cadena. Un error sin
// código (o nil) devuelve Internal y false.
func CodeOf(err error) (Code, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e.Code, true
	}
	return Internal, false
}

// ExitCode devuelve el código de salida de la CLI para un error (0 si es nil).
func ExitCode(err error) int {
	if err == nil {
		return ExitOK
	}
	c, _ := CodeOf(err)
	return catalog[c.id].Exit
}

// MCPCode devuelve el código de error MCP (JSON-RPC) para un error.
func MCPCode(err error) int {
	c, _ := CodeOf(err)
	return catalog[c.id].MCP
}
