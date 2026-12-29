package contracts

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"errors"
)

// Seal binds each encrypted connection to its account and provider.
// Supply a separate server key, never one stored with the database.
type Vault struct{ aead cipher.AEAD }

func NewVault(key []byte) (Vault, error) {
	if len(key) != 32 {
		return Vault{}, errors.New("need a 32-byte key")
	}
	b, e := aes.NewCipher(key)
	if e != nil {
		return Vault{}, e
	}
	a, e := cipher.NewGCMWithRandomNonce(b)
	return Vault{a}, e
}
func (v Vault) Seal(owner, provider string, t any) []byte {
	b, _ := json.Marshal(t)
	return v.SealBytes(owner, provider, b)
}
func (v Vault) SealBytes(owner, provider string, b []byte) []byte {
	return v.aead.Seal(nil, nil, b, []byte(owner+"\x00"+provider))
}
func (v Vault) Open(owner, provider string, b []byte) (Tokens, error) {
	var t Tokens
	err := v.Decode(owner, provider, b, &t)
	return t, err
}
func (v Vault) Decode(owner, provider string, b []byte, target any) error {
	p, e := v.OpenBytes(owner, provider, b)
	if e != nil || json.Unmarshal(p, target) != nil {
		return ErrAuth
	}
	return nil
}

func (v Vault) OpenBytes(owner, provider string, b []byte) ([]byte, error) {
	return v.aead.Open(nil, nil, b, []byte(owner+"\x00"+provider))
}
