// Package auth es la contraseña de Posta (issue #85): la piden las acciones
// que conceden confianza o bajan la seguridad (lista dorada, aceptar
// dispositivos, desbloquear, cambios de seguridad).
//
// Se guarda SOLO el hash (argon2id con sal aleatoria), nunca la contraseña
// ni una forma de descifrarla. Protege frente a agentes y automatismos que
// llamen a la CLI (no conocen la contraseña); no frente a quien controle
// toda la cuenta del usuario, que podría sustituir el propio binario.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
)

// FileName es el archivo con el hash, en el directorio de datos.
const FileName = "contrasena.json"

// MinLength es la longitud mínima de la contraseña.
const MinLength = 8

// Parámetros de argon2id (recomendación de OWASP: 19 MiB, 2 pasadas, 1 hilo).
const (
	argonTime    = 2
	argonMemory  = 19 * 1024
	argonThreads = 1
	keyLen       = 32
	saltLen      = 16
)

type record struct {
	Version int    `json:"v"`
	Alg     string `json:"alg"`
	Time    uint32 `json:"time"`
	Memory  uint32 `json:"memory"`
	Threads uint8  `json:"threads"`
	Salt    string `json:"salt"`
	Hash    string `json:"hash"`
}

// Exists indica si ya hay contraseña.
func Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Set guarda el hash de una contraseña nueva (escritura atómica, 0600).
func Set(path, password string) error {
	if utf8.RuneCountInString(password) < MinLength {
		return errs.Newf(errs.Invalid, "la contraseña debe tener al menos %d caracteres", MinLength)
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return errs.Wrap(errs.Internal, err, "generar la sal")
	}
	r := record{Version: 1, Alg: "argon2id", Time: argonTime, Memory: argonMemory, Threads: argonThreads,
		Salt: base64.StdEncoding.EncodeToString(salt),
		Hash: base64.StdEncoding.EncodeToString(argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, keyLen))}
	b, _ := json.MarshalIndent(r, "", "  ")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return errs.Wrap(errs.StorageFailure, err, "crear "+filepath.Dir(path))
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return errs.Wrap(errs.StorageFailure, err, "guardar la contraseña")
	}
	if err := os.Rename(tmp, path); err != nil {
		return errs.Wrap(errs.StorageFailure, err, "guardar la contraseña")
	}
	return nil
}

// Verify comprueba una contraseña. Sin contraseña creada: auth.required;
// incorrecta: auth.invalid.
func Verify(path, password string) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return errs.New(errs.AuthRequired, "aún no hay contraseña de Posta: créala con «posta auth set» en tu terminal")
	}
	if err != nil {
		return errs.Wrap(errs.StorageFailure, err, "leer la contraseña")
	}
	var r record
	if json.Unmarshal(b, &r) != nil || r.Alg != "argon2id" {
		return errs.New(errs.IntegrityBroken, "el archivo de la contraseña está dañado")
	}
	salt, err1 := base64.StdEncoding.DecodeString(r.Salt)
	want, err2 := base64.StdEncoding.DecodeString(r.Hash)
	if err1 != nil || err2 != nil || len(want) == 0 {
		return errs.New(errs.IntegrityBroken, "el archivo de la contraseña está dañado")
	}
	got := argon2.IDKey([]byte(password), salt, r.Time, r.Memory, r.Threads, uint32(len(want)))
	if subtle.ConstantTimeCompare(got, want) != 1 {
		return errs.New(errs.AuthInvalid, "contraseña incorrecta")
	}
	return nil
}
