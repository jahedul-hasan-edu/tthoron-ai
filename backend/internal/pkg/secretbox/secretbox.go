// Package secretbox seals small secrets at rest (provider API keys) with AES-256-GCM.
//
// Sealed format: version byte (1) || 12-byte random nonce || ciphertext+tag. The caller passes an
// associated-data label (for provider keys, "provider:<id>") so a ciphertext copied onto another
// row fails to open. Plaintext is never logged or returned by this package's callers.
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
)

const version byte = 1

var (
	ErrNoKey   = errors.New("secretbox: no encryption key configured")
	ErrInvalid = errors.New("secretbox: ciphertext is invalid or was sealed for another record")
)

type Box struct{ aead cipher.AEAD }

// New returns a Box for a 32-byte key. A nil or empty key gives a nil Box, whose methods return ErrNoKey.
func New(key []byte) (*Box, error) {
	if len(key) == 0 {
		return nil, nil
	}
	if len(key) != 32 {
		return nil, errors.New("secretbox: key must be 32 bytes")
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(b)
	if err != nil {
		return nil, err
	}
	return &Box{aead: g}, nil
}

func (b *Box) Seal(plain []byte, label string) ([]byte, error) {
	if b == nil {
		return nil, ErrNoKey
	}
	n := b.aead.NonceSize()
	out := make([]byte, 1+n, 1+n+len(plain)+b.aead.Overhead())
	out[0] = version
	if _, err := rand.Read(out[1:]); err != nil {
		return nil, err
	}
	return b.aead.Seal(out, out[1:], plain, []byte(label)), nil
}

func (b *Box) Open(sealed []byte, label string) ([]byte, error) {
	if b == nil {
		return nil, ErrNoKey
	}
	n := b.aead.NonceSize()
	if len(sealed) < 1+n+b.aead.Overhead() || sealed[0] != version {
		return nil, ErrInvalid
	}
	plain, err := b.aead.Open(nil, sealed[1:1+n], sealed[1+n:], []byte(label))
	if err != nil {
		return nil, ErrInvalid
	}
	return plain, nil
}

// ProviderLabel is the associated data for a provider's API key.
func ProviderLabel(providerID string) string { return "provider:" + providerID }
