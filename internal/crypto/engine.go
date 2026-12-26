package crypto

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/cloudflare/circl/kem"
	"github.com/cloudflare/circl/kem/hybrid"
	"github.com/cloudflare/circl/kem/mlkem/mlkem768"
	"github.com/cloudflare/circl/sign"
	"github.com/cloudflare/circl/sign/mldsa/mldsa44"
	"github.com/cloudflare/circl/sign/mldsa/mldsa65"
	"github.com/cloudflare/circl/sign/mldsa/mldsa87"
)

const (
	Ed        = "Ed25519"
	RSA       = "RSA-2048/PSS"
	EC        = "ECDSA-P256"
	M44       = "ML-DSA-44"
	M65       = "ML-DSA-65"
	M87       = "ML-DSA-87"
	Dual      = "Ed25519+ML-DSA-65"
	MLK       = "ML-KEM-768"
	XMK       = "X25519MLKEM768"
	Canonical = "http://www.w3.org/2006/12/xml-c14n11"
)

var Signers = []string{Ed, RSA, EC, M44, M65, M87, Dual}
var Algorithms = append(slices.Clone(Signers), MLK, XMK)
var pq = map[string]sign.Scheme{M44: mldsa44.Scheme(), M65: mldsa65.Scheme(), M87: mldsa87.Scheme()}
var kems = map[string]kem.Scheme{MLK: mlkem768.Scheme(), XMK: hybrid.X25519MLKEM768()}
var oid = map[string]string{Ed: "1.3.101.112", RSA: "1.2.840.113549.1.1.10", EC: "1.2.840.10045.4.3.2", M44: "2.16.840.1.101.3.4.3.17", M65: "2.16.840.1.101.3.4.3.18", M87: "2.16.840.1.101.3.4.3.19"}
var ErrInvalid = errors.New("cryptographic validation failed")
var ErrAlgorithm = errors.New("unsupported algorithm or unavailable key")

func IsKEM(a string) bool { return kems[a] != nil }
func Parts(a string) []string {
	if a == Dual {
		return []string{Ed, M65}
	}
	if IsKEM(a) {
		return []string{a, M65}
	}
	return []string{a}
}
func random(n int) []byte    { b := make([]byte, n); rand.Read(b); return b }
func Digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func ID() string             { return hex.EncodeToString(random(16)) }

type Public struct {
	ID        string     `json:"id"`
	Algorithm string     `json:"algorithm"`
	Version   int        `json:"version"`
	Created   time.Time  `json:"created"`
	Retired   *time.Time `json:"retired,omitempty"`
	Revoked   *time.Time `json:"revoked,omitempty"`
	Bytes     []byte     `json:"publicKey"`
}
type material struct {
	Algorithm        string
	Version          int
	Created          time.Time
	Retired, Revoked *time.Time
	Secret           []byte
}
type key struct {
	Public
	priv, pub any
}
type Engine struct {
	current map[string]*key
	byID    map[string]*key
}
type Provider interface {
	Registry() []Public
	Sign(string, []byte) (Proof, error)
	Verify(string, []byte, Proof) error
	Encrypt(string, []byte) (Envelope, error)
	Decrypt(Envelope) ([]byte, error)
}

func generate(a string) ([]byte, error) {
	switch a {
	case Ed:
		return random(ed25519.SeedSize), nil
	case RSA:
		k, e := rsa.GenerateKey(rand.Reader, 2048)
		if e != nil {
			return nil, e
		}
		return x509.MarshalPKCS1PrivateKey(k), nil
	case EC:
		k, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if e != nil {
			return nil, e
		}
		return x509.MarshalECPrivateKey(k)
	}
	if s := pq[a]; s != nil {
		return random(s.SeedSize()), nil
	}
	if s := kems[a]; s != nil {
		return random(s.SeedSize()), nil
	}
	return nil, ErrAlgorithm
}
func importKey(m material) (*key, error) {
	a, b := m.Algorithm, m.Secret
	k := &key{Public: Public{Algorithm: a, Version: m.Version, Created: m.Created, Retired: m.Retired, Revoked: m.Revoked}}
	var err error
	switch {
	case a == Ed && len(b) == ed25519.SeedSize:
		sk := ed25519.NewKeyFromSeed(b)
		pk := sk.Public().(ed25519.PublicKey)
		k.priv, k.pub, k.Bytes = sk, pk, pk
	case a == RSA:
		sk, e := x509.ParsePKCS1PrivateKey(b)
		if e != nil || sk.N.BitLen() != 2048 || sk.Validate() != nil {
			return nil, ErrInvalid
		}
		k.priv, k.pub = sk, &sk.PublicKey
		k.Bytes = x509.MarshalPKCS1PublicKey(&sk.PublicKey)
	case a == EC:
		sk, e := x509.ParseECPrivateKey(b)
		if e != nil || sk.Curve != elliptic.P256() {
			return nil, ErrInvalid
		}
		k.priv, k.pub = sk, &sk.PublicKey
		k.Bytes, err = sk.PublicKey.Bytes()
	case pq[a] != nil && len(b) == pq[a].SeedSize():
		pk, sk := pq[a].DeriveKey(b)
		k.priv, k.pub = sk, pk
		k.Bytes, err = pk.MarshalBinary()
	case IsKEM(a) && len(b) == kems[a].SeedSize():
		pk, sk := kems[a].DeriveKeyPair(b)
		k.priv, k.pub = sk, pk
		k.Bytes, err = pk.MarshalBinary()
	default:
		return nil, ErrAlgorithm
	}
	if err != nil || m.Version < 1 || m.Created.IsZero() {
		return nil, ErrInvalid
	}
	k.ID = fmt.Sprintf("%s.v%d.%s", a, m.Version, Digest(k.Bytes)[:32])
	return k, nil
}
func decode(s string) ([]material, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, ErrInvalid
	}
	var ms []material
	if json.Unmarshal(b, &ms) != nil || len(ms) == 0 {
		return nil, ErrInvalid
	}
	return ms, nil
}
func NewBundle(old string, revoke bool) (string, error) {
	var ms []material
	now := time.Now().UTC()
	version := 1
	if old != "" {
		if _, err := Load(old); err != nil {
			return "", err
		}
		ms, _ = decode(old)
		for i := range ms {
			version = max(version, ms[i].Version+1)
			if ms[i].Retired == nil {
				ms[i].Retired = &now
			}
			if revoke && ms[i].Revoked == nil {
				ms[i].Revoked = &now
			}
		}
	}
	for _, a := range Algorithms {
		if a == Dual {
			continue
		}
		b, e := generate(a)
		if e != nil {
			return "", e
		}
		ms = append(ms, material{Algorithm: a, Version: version, Created: now, Secret: b})
	}
	b, e := json.Marshal(ms)
	return base64.StdEncoding.EncodeToString(b), e
}
func Load(s string) (*Engine, error) {
	ms, err := decode(s)
	if err != nil {
		return nil, err
	}
	e := &Engine{map[string]*key{}, map[string]*key{}}
	for _, m := range ms {
		k, err := importKey(m)
		if err != nil || e.byID[k.ID] != nil {
			return nil, ErrInvalid
		}
		e.byID[k.ID] = k
		if m.Retired == nil && m.Revoked == nil {
			if e.current[m.Algorithm] != nil {
				return nil, ErrInvalid
			}
			e.current[m.Algorithm] = k
		}
	}
	if len(e.current) != len(Algorithms)-1 {
		return nil, ErrInvalid
	}
	return e, nil
}
func Local() (*Engine, error) {
	s, err := NewBundle("", false)
	if err != nil {
		return nil, err
	}
	return Load(s)
}
func (e *Engine) Registry() []Public {
	out := make([]Public, 0, len(e.byID))
	for _, k := range e.byID {
		p := k.Public
		p.Bytes = slices.Clone(p.Bytes)
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b Public) int { return slices.Compare([]byte(a.ID), []byte(b.ID)) })
	return out
}
func (e *Engine) PublicBytes(a string) int {
	n := 0
	for _, s := range Parts(a) {
		if k := e.current[s]; k != nil {
			n += len(k.Bytes)
		}
	}
	return n
}
func Keygen(a string) error {
	for _, s := range Parts(a) {
		b, err := generate(s)
		if err != nil {
			return err
		}
		if _, err = importKey(material{Algorithm: s, Version: 1, Created: time.Now(), Secret: b}); err != nil {
			return err
		}
	}
	return nil
}

var pss = &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash, Hash: crypto.SHA256}

func (k *key) sign(msg []byte) ([]byte, error) {
	h := sha256.Sum256(msg)
	switch sk := k.priv.(type) {
	case ed25519.PrivateKey:
		return ed25519.Sign(sk, msg), nil
	case *rsa.PrivateKey:
		return rsa.SignPSS(rand.Reader, sk, crypto.SHA256, h[:], pss)
	case *ecdsa.PrivateKey:
		return ecdsa.SignASN1(rand.Reader, sk, h[:])
	case sign.PrivateKey:
		return sk.Scheme().Sign(sk, msg, nil), nil
	}
	return nil, ErrAlgorithm
}
func (k *key) verify(msg, sig []byte) bool {
	h := sha256.Sum256(msg)
	switch pk := k.pub.(type) {
	case ed25519.PublicKey:
		return ed25519.Verify(pk, msg, sig)
	case *rsa.PublicKey:
		return rsa.VerifyPSS(pk, crypto.SHA256, h[:], sig, pss) == nil
	case *ecdsa.PublicKey:
		return ecdsa.VerifyASN1(pk, h[:], sig)
	case sign.PublicKey:
		return len(sig) == pk.Scheme().SignatureSize() && pk.Scheme().Verify(pk, msg, sig, nil)
	}
	return false
}

type Header struct {
	Algorithm        string   `json:"algorithm"`
	Canonicalization string   `json:"canonicalization"`
	KeyIDs           []string `json:"keyIds" xml:"KeyID"`
	OIDs             []string `json:"oids" xml:"OID"`
	Timestamp        string   `json:"timestamp"`
	Nonce            string   `json:"nonce"`
	SHA256           string   `json:"sha256"`
}
type Proof struct {
	Header     Header   `json:"header"`
	Signatures [][]byte `json:"signatures"`
}

func (p Proof) Size() int {
	n := 0
	for _, s := range p.Signatures {
		n += len(s)
	}
	return n
}
func frame(label string, v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return append([]byte("PQCPay/v1/"+label+"\x00"), b...)
}
func (e *Engine) Sign(a string, canonical []byte) (Proof, error) {
	if !slices.Contains(Signers, a) {
		return Proof{}, ErrAlgorithm
	}
	h := Header{Algorithm: a, Canonicalization: Canonical, Timestamp: time.Now().UTC().Format(time.RFC3339Nano), Nonce: ID(), SHA256: Digest(canonical)}
	for _, s := range Parts(a) {
		h.KeyIDs = append(h.KeyIDs, e.current[s].ID)
		h.OIDs = append(h.OIDs, oid[s])
	}
	p := Proof{Header: h}
	msg := frame("payment", h)
	for _, s := range Parts(a) {
		sig, err := e.current[s].sign(msg)
		if err != nil {
			return Proof{}, err
		}
		p.Signatures = append(p.Signatures, sig)
	}
	return p, nil
}
func (e *Engine) lookup(id, a string) (*key, error) {
	k := e.byID[id]
	if k == nil || k.Algorithm != a || k.Revoked != nil {
		return nil, ErrInvalid
	}
	return k, nil
}
func (e *Engine) Verify(expected string, canonical []byte, p Proof) error {
	h := p.Header
	parts := Parts(expected)
	n := len(parts)
	if !slices.Contains(Signers, expected) || expected != h.Algorithm || h.Canonicalization != Canonical || h.SHA256 != Digest(canonical) || len(p.Signatures) != n || len(h.KeyIDs) != n || len(h.OIDs) != n {
		return ErrInvalid
	}
	msg := frame("payment", h)
	valid := true
	for i, a := range parts {
		k, err := e.lookup(h.KeyIDs[i], a)
		if err != nil || h.OIDs[i] != oid[a] {
			return ErrInvalid
		}
		ok := k.verify(msg, p.Signatures[i])
		valid = valid && ok
	}
	if !valid {
		return ErrInvalid
	}
	return nil
}
