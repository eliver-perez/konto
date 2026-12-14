// Package seal cifra datos sensibles con la llave maestra de Konto (KONTO_DATA_KEY), con
// AES-256-GCM (sección 5.6 de la especificación).
//
// De la llave maestra se deriva una llave distinta para cada propósito («totp», «files»,
// etcétera) con HKDF-SHA256: así un dato cifrado para un uso no se puede descifrar con la
// llave de otro. Además, cada dato se liga a su contexto (por ejemplo, el identificador del
// usuario): un secreto copiado a otro usuario no descifra.
package seal

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
)

// masterKeySize es el tamaño de la llave maestra y de las llaves derivadas (AES-256).
const masterKeySize = 32

// formatVersion es el primer byte de todo dato cifrado. Permite cambiar el formato después
// sin perder la capacidad de leer lo ya guardado.
const formatVersion byte = 1

// ErrOpen es el error de Open cuando el dato no descifra: está dañado, es de otro contexto o
// se cifró con otra llave. No distingue el motivo a propósito.
var ErrOpen = errors.New("el dato cifrado no se pudo abrir")

// Box cifra y descifra datos para un propósito.
type Box struct {
	aead cipher.AEAD
}

// New deriva de la llave maestra la llave de un propósito y devuelve la caja que cifra con
// ella. purpose es un texto corto y fijo, por ejemplo «totp».
func New(masterKey []byte, purpose string) (*Box, error) {
	if len(masterKey) != masterKeySize {
		return nil, fmt.Errorf("la llave maestra debe tener %d bytes y tiene %d", masterKeySize, len(masterKey))
	}
	if purpose == "" {
		return nil, errors.New("falta el propósito de la llave derivada")
	}
	key, err := hkdf.Key(sha256.New, masterKey, nil, "konto/"+purpose, masterKeySize)
	if err != nil {
		return nil, fmt.Errorf("no se pudo derivar la llave: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("no se pudo preparar AES: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("no se pudo preparar GCM: %w", err)
	}
	return &Box{aead: aead}, nil
}

// Seal cifra plaintext y lo liga a context. El resultado tiene la forma:
//
//	versión (1 byte) | nonce al azar (12 bytes) | texto cifrado con su etiqueta
//
// Para abrirlo hay que dar el mismo context.
func (box *Box) Seal(plaintext []byte, context string) ([]byte, error) {
	nonce := make([]byte, box.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("no se pudo generar el nonce: %w", err)
	}
	sealed := make([]byte, 0, 1+len(nonce)+len(plaintext)+box.aead.Overhead())
	sealed = append(sealed, formatVersion)
	sealed = append(sealed, nonce...)
	sealed = box.aead.Seal(sealed, nonce, plaintext, []byte(context))
	return sealed, nil
}

// Open descifra un dato producido por Seal con el mismo context. Devuelve ErrOpen si el dato
// fue alterado, pertenece a otro contexto o se cifró con otra llave.
func (box *Box) Open(sealed []byte, context string) ([]byte, error) {
	nonceSize := box.aead.NonceSize()
	if len(sealed) < 1+nonceSize+box.aead.Overhead() || sealed[0] != formatVersion {
		return nil, ErrOpen
	}
	nonce := sealed[1 : 1+nonceSize]
	plaintext, err := box.aead.Open(nil, nonce, sealed[1+nonceSize:], []byte(context))
	if err != nil {
		return nil, ErrOpen
	}
	return plaintext, nil
}
