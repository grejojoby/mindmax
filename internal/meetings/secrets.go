package meetings

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
)

// Sealer encrypts the provider key at rest with AES-256-GCM. The key comes from
// MINDMAX_SECRET_KEY (32 random bytes, base64). The workspace ID is bound as
// associated data so a ciphertext cannot be moved to another workspace.
type Sealer struct{ aead cipher.AEAD }

// NewSealer returns nil, nil when no secret is configured. Saving a provider key
// is then refused; nothing is stored in plain text.
func NewSealer(encoded string) (*Sealer, error) {
	if encoded == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		key, err = base64.RawURLEncoding.DecodeString(encoded)
	}
	if err != nil || len(key) != 32 {
		return nil, errors.New("MINDMAX_SECRET_KEY must be 32 random bytes encoded as base64")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Sealer{aead}, nil
}

func (s *Sealer) Seal(plain, aad []byte) ([]byte, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return s.aead.Seal(nonce, nonce, plain, aad), nil
}

func (s *Sealer) Open(blob, aad []byte) ([]byte, error) {
	n := s.aead.NonceSize()
	if len(blob) < n+s.aead.Overhead() {
		return nil, errors.New("invalid ciphertext")
	}
	return s.aead.Open(nil, blob[:n], blob[n:], aad)
}
