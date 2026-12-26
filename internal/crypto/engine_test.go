package crypto

import (
	"bytes"
	"testing"
)

func TestSignatures(t *testing.T) {
	e, err := Local()
	if err != nil {
		t.Fatal(err)
	}
	other, err := Local()
	if err != nil {
		t.Fatal(err)
	}
	msg := []byte("payment")
	for _, a := range Signers {
		t.Run(a, func(t *testing.T) {
			p, err := e.Sign(a, msg)
			if err != nil || e.Verify(a, msg, p) != nil {
				t.Fatal(err)
			}
			if e.Verify(a, []byte("changed"), p) == nil || other.Verify(a, msg, p) == nil {
				t.Fatal("wrong payload or key accepted")
			}
			for i := range p.Signatures {
				p.Signatures[i][0] ^= 1
				if e.Verify(a, msg, p) == nil {
					t.Fatal(i)
				}
				p.Signatures[i][0] ^= 1
			}
			p.Header.Timestamp += "0"
			if e.Verify(a, msg, p) == nil {
				t.Fatal("timestamp")
			}
		})
	}
	p, _ := e.Sign(Dual, msg)
	p.Signatures = p.Signatures[:1]
	if e.Verify(Dual, msg, p) == nil {
		t.Fatal("partial proof")
	}
	p, _ = e.Sign(Ed, msg)
	if e.Verify(Dual, msg, p) == nil {
		t.Fatal("downgrade")
	}
}
func TestEnvelope(t *testing.T) {
	e, err := Local()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{MLK, XMK} {
		t.Run(a, func(t *testing.T) {
			msg := []byte("payment")
			v, err := e.Encrypt(a, msg)
			if err != nil {
				t.Fatal(err)
			}
			plain, err := e.Decrypt(v)
			if err != nil || !bytes.Equal(msg, plain) {
				t.Fatal(err)
			}
			v2, _ := e.Encrypt(a, msg)
			if bytes.Equal(v.Body.Metadata.Nonce, v2.Body.Metadata.Nonce) {
				t.Fatal("reused nonce")
			}
			for _, b := range [][]byte{v.Signature, v.Body.Metadata.Encapsulation, v.Body.Metadata.Nonce, v.Body.Ciphertext, v.Body.Ciphertext[len(v.Body.Ciphertext)-1:]} {
				b[0] ^= 1
				if _, err = e.Decrypt(v); err == nil {
					t.Fatal("tamper")
				}
				b[0] ^= 1
			}
			v.Body.Ciphertext[0] ^= 1
			v.Signature, err = e.current[M65].sign(frame("envelope/mldsa65", v.Body))
			if err != nil {
				t.Fatal(err)
			}
			if _, err = e.Decrypt(v); err == nil {
				t.Fatal("GCM authentication")
			}
		})
	}
}
func TestRotation(t *testing.T) {
	bundle, _ := NewBundle("", false)
	e, err := Load(bundle)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := e.Sign(Dual, nil)
	for _, rev := range []bool{false, true} {
		b, err := NewBundle(bundle, rev)
		if err != nil {
			t.Fatal(err)
		}
		r, err := Load(b)
		if err != nil {
			t.Fatal(err)
		}
		if (r.Verify(Dual, nil, p) != nil) != rev {
			t.Fatal("rotation or revocation")
		}
	}
}
