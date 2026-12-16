package sso

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
)

// A sealed reference lets the private bridge recheck an enrolled account
// after a restart even if it is no longer in the active directory. It never
// confers permission to sign in or change a relationship.
func (p *Provider) accessCipher() (cipher.AEAD, error) {
	if len(p.subjectKey) < 32 {
		return nil, errDenied
	}
	key, err := hkdf.Key(sha256.New, p.subjectKey, nil, "openpak/fluxer/access/v1", 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (b *NativeBridge) access(ctx context.Context, sub, ref string) (string, error) {
	box, err := b.Provider.accessCipher()
	if err != nil {
		return "", errDenied
	}
	raw, err := base64.RawURLEncoding.DecodeString(ref)
	if err != nil {
		return "", errDenied
	}
	plain, err := box.Open(nil, nil, raw, []byte(sub))
	if err != nil || len(plain) == 0 || b.Provider.claims(Profile{ID: string(plain)})["sub"] != sub {
		return "", errDenied
	}
	var handle string
	voice := true
	if b.Access != nil {
		handle, voice, err = b.Access(ctx, string(plain))
	} else {
		handle, err = b.Eligible(ctx, string(plain))
	}
	if err != nil {
		return "", errDenied
	}
	if handle == "" {
		return "deny", nil
	}
	if !voice {
		return "chat", nil
	}
	return "allow", nil
}
