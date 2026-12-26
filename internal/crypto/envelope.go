package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"

	"github.com/cloudflare/circl/kem"
)

type Metadata struct {
	Suite         string `json:"suite"`
	Recipient     string `json:"recipient"`
	Sender        string `json:"sender"`
	Nonce         []byte `json:"nonce"`
	Encapsulation []byte `json:"encapsulation"`
}
type Sealed struct {
	Metadata   Metadata `json:"metadata"`
	Ciphertext []byte   `json:"ciphertext"`
}
type Envelope struct {
	Body      Sealed `json:"body"`
	Signature []byte `json:"signature"`
}

func session(secret []byte, m Metadata) (cipher.AEAD, []byte, error) {
	defer clear(secret)
	aad := frame("kem/aes-256-gcm", m)
	salt := sha256.Sum256(aad)
	key, err := hkdf.Key(sha256.New, secret, salt[:], "PQCPay/v1/session/"+m.Suite, 32)
	if err != nil {
		return nil, nil, err
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, err
	}
	gcm, err := cipher.NewGCM(block)
	return gcm, aad, err
}
func (e *Engine) Encrypt(suite string, plain []byte) (Envelope, error) {
	s := kems[suite]
	if s == nil {
		return Envelope{}, ErrAlgorithm
	}
	recipient, sender := e.current[suite], e.current[M65]
	ct, secret, err := s.Encapsulate(recipient.pub.(kem.PublicKey))
	if err != nil {
		return Envelope{}, err
	}
	m := Metadata{suite, recipient.ID, sender.ID, random(12), ct}
	gcm, aad, err := session(secret, m)
	if err != nil {
		return Envelope{}, err
	}
	body := Sealed{m, gcm.Seal(nil, m.Nonce, plain, aad)}
	sig, err := sender.sign(frame("envelope/mldsa65", body))
	return Envelope{body, sig}, err
}
func (e *Engine) Decrypt(env Envelope) ([]byte, error) {
	m := env.Body.Metadata
	s := kems[m.Suite]
	if s == nil || len(m.Nonce) != 12 || len(m.Encapsulation) != s.CiphertextSize() || len(env.Body.Ciphertext) < 16 {
		return nil, ErrInvalid
	}
	sender, err := e.lookup(m.Sender, M65)
	if err != nil || !sender.verify(frame("envelope/mldsa65", env.Body), env.Signature) {
		return nil, ErrInvalid
	}
	recipient, err := e.lookup(m.Recipient, m.Suite)
	if err != nil {
		return nil, ErrInvalid
	}
	secret, err := s.Decapsulate(recipient.priv.(kem.PrivateKey), m.Encapsulation)
	if err != nil {
		return nil, ErrInvalid
	}
	gcm, aad, err := session(secret, m)
	if err != nil {
		return nil, ErrInvalid
	}
	plain, err := gcm.Open(nil, m.Nonce, env.Body.Ciphertext, aad)
	if err != nil {
		return nil, ErrInvalid
	}
	return plain, nil
}
