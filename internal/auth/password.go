package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed" // Incrusta la lista de contraseñas comunes en el binario.
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Reglas de las contraseñas (sección 5.1).
const (
	// MinPasswordLength es el mínimo de caracteres de una contraseña.
	MinPasswordLength = 10
	// MaxPasswordLength evita que alguien mande textos enormes solo para gastar memoria y
	// procesador al calcular el hash.
	MaxPasswordLength = 200
)

// commonPasswordsFile es la lista de las 10,000 contraseñas más comunes, una por línea.
// Origen y licencia: internal/auth/data/LEEME.md.
//
//go:embed data/common-passwords.txt
var commonPasswordsFile string

// commonPasswords devuelve la lista como conjunto, en minúsculas. Se arma una sola vez, la
// primera vez que se necesita.
var commonPasswords = sync.OnceValue(func() map[string]struct{} {
	set := make(map[string]struct{}, 10000)
	for _, line := range strings.Split(commonPasswordsFile, "\n") {
		line = strings.TrimRight(line, "\r")
		if line != "" {
			set[strings.ToLower(line)] = struct{}{}
		}
	}
	return set
})

// PolicyError es el error de una contraseña que no cumple las reglas. Su mensaje está pensado
// para mostrarse tal cual al usuario.
type PolicyError struct {
	Message string
}

// Error devuelve el mensaje para el usuario.
func (err *PolicyError) Error() string {
	return err.Message
}

// CheckPasswordPolicy comprueba que una contraseña nueva cumple las reglas: longitud y que
// no esté en la lista de las más comunes (sin distinguir mayúsculas).
func CheckPasswordPolicy(password string) error {
	length := utf8.RuneCountInString(password)
	switch {
	case length < MinPasswordLength:
		return &PolicyError{Message: fmt.Sprintf("La contraseña debe tener al menos %d caracteres.", MinPasswordLength)}
	case length > MaxPasswordLength:
		return &PolicyError{Message: fmt.Sprintf("La contraseña no puede tener más de %d caracteres.", MaxPasswordLength)}
	}
	if _, common := commonPasswords()[strings.ToLower(password)]; common {
		return &PolicyError{Message: "Esa contraseña es de las más usadas y fáciles de adivinar. Elige otra."}
	}
	return nil
}

// HashParams son los parámetros de Argon2id. Se guardan junto a cada hash, así que se pueden
// subir después: los hash viejos se siguen verificando y se recalculan en el siguiente
// inicio de sesión.
type HashParams struct {
	// Memory es la memoria en KiB.
	Memory uint32
	// Time es el número de pasadas.
	Time uint32
	// Threads es el paralelismo.
	Threads uint8
	// SaltLength y KeyLength son el tamaño de la sal y del hash, en bytes.
	SaltLength uint32
	KeyLength  uint32
}

// DefaultHashParams son los parámetros de producción: la segunda opción recomendada por el
// RFC 9106 (64 MiB, 3 pasadas, 4 hilos).
var DefaultHashParams = HashParams{
	Memory:     64 * 1024,
	Time:       3,
	Threads:    4,
	SaltLength: 16,
	KeyLength:  32,
}

// Límites que se aceptan al leer un hash guardado. Protegen contra un valor dañado en la
// base que pidiera una cantidad absurda de memoria o de tiempo.
const (
	maxHashMemory  = 1024 * 1024 // 1 GiB, en KiB
	maxHashTime    = 16
	maxHashThreads = 32
	maxHashLength  = 128
)

// Límites del cálculo de hash. Protegen al servidor de una ráfaga de peticiones.
const (
	// maxConcurrentHashes limita cuántos hash se calculan a la vez. Cada uno usa 64 MiB: sin
	// límite, una ráfaga de intentos de inicio de sesión podría agotar la memoria del servidor.
	maxConcurrentHashes = 4
	// maxWaitingHashes es cuántos cálculos pueden esperar turno. Los que lleguen con la fila
	// llena se rechazan de inmediato (ErrBusy): una fila sin tope dejaría a cada petición
	// detenida, con su memoria, por tiempo indefinido.
	maxWaitingHashes = 64
	// hashWaitTimeout es lo más que un cálculo espera su turno antes de rechazarse.
	hashWaitTimeout = 10 * time.Second
)

// errMalformedHash es el error de un hash guardado que no tiene la forma esperada.
var errMalformedHash = errors.New("el hash de la contraseña no tiene un formato válido")

// Hasher calcula y verifica los hash de las contraseñas con Argon2id.
type Hasher struct {
	params HashParams
	// slots es un semáforo: cada cálculo toma un lugar y lo devuelve al terminar.
	slots chan struct{}
	// waiting es la fila de espera: cada cálculo que no encuentra lugar ocupa un sitio aquí
	// mientras le toca.
	waiting chan struct{}
	// waitTimeout es lo más que se espera turno en la fila.
	waitTimeout time.Duration
	// decoySalt es la sal de las verificaciones ficticias (ver Burn).
	decoySalt []byte
}

// NewHasher crea el calculador de hash con los parámetros indicados.
func NewHasher(params HashParams) *Hasher {
	decoySalt := make([]byte, params.SaltLength)
	if _, err := rand.Read(decoySalt); err != nil {
		panic("no se pudieron generar bytes al azar: " + err.Error())
	}
	return &Hasher{
		params:      params,
		slots:       make(chan struct{}, maxConcurrentHashes),
		waiting:     make(chan struct{}, maxWaitingHashes),
		waitTimeout: hashWaitTimeout,
		decoySalt:   decoySalt,
	}
}

// Hash calcula el hash de una contraseña con una sal nueva. El resultado trae el algoritmo,
// los parámetros, la sal y el hash, en el formato usual de Argon2:
//
//	$argon2id$v=19$m=65536,t=3,p=4$<sal>$<hash>
func (hasher *Hasher) Hash(ctx context.Context, password string) (string, error) {
	salt := make([]byte, hasher.params.SaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("no se pudo generar la sal: %w", err)
	}
	key, err := hasher.derive(ctx, password, salt, hasher.params)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		hasher.params.Memory,
		hasher.params.Time,
		hasher.params.Threads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	), nil
}

// Verify dice si la contraseña corresponde al hash guardado. needsRehash indica que el hash
// se calculó con parámetros distintos de los actuales y conviene recalcularlo.
func (hasher *Hasher) Verify(ctx context.Context, password string, encoded string) (matches bool, needsRehash bool, err error) {
	params, salt, expected, err := decodeHash(encoded)
	if err != nil {
		return false, false, err
	}
	key, err := hasher.derive(ctx, password, salt, params)
	if err != nil {
		return false, false, err
	}
	if subtle.ConstantTimeCompare(key, expected) != 1 {
		return false, false, nil
	}
	current := hasher.params
	needsRehash = params.Memory != current.Memory ||
		params.Time != current.Time ||
		params.Threads != current.Threads ||
		params.SaltLength != current.SaltLength ||
		params.KeyLength != current.KeyLength
	return true, needsRehash, nil
}

// Burn hace el mismo trabajo que una verificación, sin resultado. Se usa cuando el correo no
// existe o la cuenta no tiene contraseña, para que la respuesta tarde lo mismo que con una
// cuenta real y no se pueda averiguar por el tiempo qué correos están registrados.
func (hasher *Hasher) Burn(ctx context.Context, password string) error {
	_, err := hasher.derive(ctx, password, hasher.decoySalt, hasher.params)
	return err
}

// derive calcula la llave de Argon2id respetando el límite de cálculos simultáneos.
//
// Si no hay lugar libre espera su turno en una fila con tope: con la fila llena, o si el
// turno no llega a tiempo, devuelve ErrBusy para que la petición se rechace en lugar de
// quedarse detenida. Si la petición se cancela mientras espera, deja de esperar y devuelve
// el error del contexto.
func (hasher *Hasher) derive(ctx context.Context, password string, salt []byte, params HashParams) ([]byte, error) {
	if err := hasher.acquire(ctx); err != nil {
		return nil, err
	}
	defer func() { <-hasher.slots }()
	return argon2.IDKey([]byte(password), salt, params.Time, params.Memory, params.Threads, params.KeyLength), nil
}

// acquire toma un lugar para calcular un hash. Quien lo consigue lo devuelve sacando un
// valor de hasher.slots.
func (hasher *Hasher) acquire(ctx context.Context) error {
	// Lo normal: hay lugar libre y no hace falta esperar.
	select {
	case hasher.slots <- struct{}{}:
		return nil
	default:
	}
	// Sin lugar: se forma en la fila, si cabe.
	select {
	case hasher.waiting <- struct{}{}:
	default:
		return ErrBusy
	}
	defer func() { <-hasher.waiting }()

	timer := time.NewTimer(hasher.waitTimeout)
	defer timer.Stop()
	select {
	case hasher.slots <- struct{}{}:
		return nil
	case <-timer.C:
		return ErrBusy
	case <-ctx.Done():
		return ctx.Err()
	}
}

// decodeHash separa un hash guardado en sus parámetros, su sal y su llave.
func decodeHash(encoded string) (HashParams, []byte, []byte, error) {
	var params HashParams
	parts := strings.Split(encoded, "$")
	// Forma: "" / argon2id / v=19 / m=...,t=...,p=... / sal / hash
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return params, nil, nil, errMalformedHash
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return params, nil, nil, errMalformedHash
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &params.Memory, &params.Time, &params.Threads); err != nil {
		return params, nil, nil, errMalformedHash
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return params, nil, nil, errMalformedHash
	}
	key, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return params, nil, nil, errMalformedHash
	}
	params.SaltLength = uint32(len(salt))
	params.KeyLength = uint32(len(key))

	valid := params.Memory >= 8 && params.Memory <= maxHashMemory &&
		params.Time >= 1 && params.Time <= maxHashTime &&
		params.Threads >= 1 && params.Threads <= maxHashThreads &&
		len(salt) >= 8 && len(salt) <= maxHashLength &&
		len(key) >= 16 && len(key) <= maxHashLength
	if !valid {
		return params, nil, nil, errMalformedHash
	}
	return params, salt, key, nil
}
