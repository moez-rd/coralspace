package db

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"errors"
	"fmt"
)

// In front of every sealed secret, so that a later key can be told from this one.
const sealVersion = 1

type Sealer struct {
	aead cipher.AEAD
}

func NewSealer(key string) (*Sealer, error) {
	raw, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(raw) != 32 {
		// Without the cause, which quotes a part of the key.
		return nil, errors.New("the key that seals secrets is not 32 bytes in base64: make one with `openssl rand -base64 32`")
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &Sealer{aead}, nil
}

func (s *Sealer) Seal(secret string) []byte {
	return s.aead.Seal([]byte{sealVersion}, nil, []byte(secret), nil)
}

func (s *Sealer) Open(sealed []byte) (string, error) {
	if len(sealed) == 0 || sealed[0] != sealVersion {
		return "", errors.New("open a sealed secret: it has an unknown version")
	}
	secret, err := s.aead.Open(nil, nil, sealed[1:], nil)
	if err != nil {
		return "", fmt.Errorf("open a sealed secret: it was sealed with another key, or changed: %w", err)
	}
	return string(secret), nil
}
