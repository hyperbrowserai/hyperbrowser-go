// Package jose implements the parts of JOSE that stored secrets use: compact
// JWE (RFC 7516) with A256GCM content encryption, and the key management for it.
package jose

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
)

// Names of algorithms, as they appear in headers.
const (
	RSAOAEP256   = "RSA-OAEP-256"
	ECDHES       = "ECDH-ES"
	ECDHESA256KW = "ECDH-ES+A256KW"
	A256GCM      = "A256GCM"
)

const (
	keySize   = 32
	nonceSize = 12
	tagSize   = 16
)

// Header is the protected header of an envelope. Its fields are encoded in this
// order.
type Header struct {
	Alg string     `json:"alg"`
	Enc string     `json:"enc"`
	Kid string     `json:"kid"`
	Ctx string     `json:"ctx"`
	Epk *PublicJWK `json:"epk,omitzero"`
	Apu *string    `json:"apu,omitzero"`
	Apv *string    `json:"apv,omitzero"`
}

// Base64 encodes as unpadded base64url.
func Base64(data []byte) string { return base64.RawURLEncoding.EncodeToString(data) }

func decode(segment, what string) ([]byte, error) {
	data, err := base64.RawURLEncoding.Strict().DecodeString(segment)
	// The decoder skips line breaks.
	if err != nil || strings.ContainsAny(segment, "\r\n") {
		return nil, fmt.Errorf("the envelope's %s is not canonical base64url", what)
	}
	return data, nil
}

// Envelope is a parsed compact JWE.
type Envelope struct {
	Header Header

	protected    string
	encryptedKey []byte
	nonce        []byte
	ciphertext   []byte
}

// Parse reads a compact JWE without decrypting it.
func Parse(compact string) (*Envelope, error) {
	segments := strings.Split(compact, ".")
	if len(segments) != 5 {
		return nil, errors.New("the envelope does not have five segments")
	}
	var decoded [5][]byte
	for i, what := range []string{"header", "encrypted key", "IV", "ciphertext", "tag"} {
		var err error
		if decoded[i], err = decode(segments[i], what); err != nil {
			return nil, err
		}
	}
	if len(decoded[2]) != nonceSize || len(decoded[4]) != tagSize {
		return nil, errors.New("the envelope's IV or tag has the wrong length")
	}
	envelope := &Envelope{
		protected:    segments[0],
		encryptedKey: decoded[1],
		nonce:        decoded[2],
		ciphertext:   append(decoded[3], decoded[4]...),
	}
	if !bytes.HasPrefix(bytes.TrimSpace(decoded[0]), []byte("{")) || json.Unmarshal(decoded[0], &envelope.Header) != nil {
		return nil, errors.New("the envelope's header is not a JSON object")
	}
	if envelope.Header.Enc != A256GCM {
		return nil, fmt.Errorf("the envelope is encrypted with %q, which is not supported", envelope.Header.Enc)
	}
	return envelope, nil
}

// open decrypts the content.
func (e *Envelope) open(key []byte) ([]byte, error) {
	if len(key) != keySize {
		return nil, errors.New("the envelope's content key has the wrong length")
	}
	aead, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	return aead.Open(nil, e.nonce, e.ciphertext, []byte(e.protected))
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func seal(header Header, key, encryptedKey, plaintext []byte) (string, error) {
	header.Enc = A256GCM
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(header); err != nil {
		return "", err
	}
	protected := Base64(bytes.TrimSpace(encoded.Bytes()))
	aead, err := newGCM(key)
	if err != nil {
		return "", err
	}
	nonce := randomBytes(nonceSize)
	sealed := aead.Seal(nil, nonce, plaintext, []byte(protected))
	split := len(sealed) - tagSize
	return strings.Join([]string{
		protected, Base64(encryptedKey), Base64(nonce), Base64(sealed[:split]), Base64(sealed[split:]),
	}, "."), nil
}

func randomBytes(n int) []byte {
	data := make([]byte, n)
	// It never fails: since Go 1.24 a broken source ends the program.
	_, _ = rand.Read(data)
	return data
}

// SealRSA encrypts to an RSA key with RSA-OAEP-256.
func SealRSA(key *rsa.PublicKey, header Header, plaintext []byte) (string, error) {
	header.Alg = RSAOAEP256
	contentKey := randomBytes(keySize)
	encryptedKey, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, key, contentKey, nil)
	if err != nil {
		return "", err
	}
	return seal(header, contentKey, encryptedKey, plaintext)
}

// OpenRSA decrypts an envelope that SealRSA made.
func (e *Envelope) OpenRSA(key *rsa.PrivateKey) ([]byte, error) {
	contentKey, err := rsa.DecryptOAEP(sha256.New(), nil, key, e.encryptedKey, nil)
	if err != nil {
		return nil, err
	}
	return e.open(contentKey)
}

// SealECDH encrypts to an elliptic curve key. header.Alg is ECDHES or
// ECDHESA256KW.
func SealECDH(key *ecdh.PublicKey, header Header, plaintext []byte) (string, error) {
	ephemeral, err := key.Curve().GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	epk := NewPublicJWK(ephemeral.PublicKey())
	header.Epk = &epk
	shared, err := ephemeral.ECDH(key)
	if err != nil {
		return "", err
	}
	if header.Alg == ECDHES {
		return seal(header, concatKDF(shared, A256GCM, nil, nil), nil, plaintext)
	}
	contentKey := randomBytes(keySize)
	encryptedKey, err := wrapKey(concatKDF(shared, header.Alg, nil, nil), contentKey)
	if err != nil {
		return "", err
	}
	return seal(header, contentKey, encryptedKey, plaintext)
}

// OpenECDH decrypts an envelope that SealECDH made.
func (e *Envelope) OpenECDH(key *ecdh.PrivateKey) ([]byte, error) {
	if e.Header.Epk == nil {
		return nil, errors.New("the envelope's header has no ephemeral key")
	}
	ephemeral, err := e.Header.Epk.key(key.Curve())
	if err != nil {
		return nil, err
	}
	var apu, apv []byte
	if e.Header.Apu != nil {
		if apu, err = decode(*e.Header.Apu, "apu"); err != nil {
			return nil, err
		}
	}
	if e.Header.Apv != nil {
		if apv, err = decode(*e.Header.Apv, "apv"); err != nil {
			return nil, err
		}
	}
	shared, err := key.ECDH(ephemeral)
	if err != nil {
		return nil, err
	}
	if e.Header.Alg == ECDHES {
		return e.open(concatKDF(shared, A256GCM, apu, apv))
	}
	contentKey, err := unwrapKey(concatKDF(shared, e.Header.Alg, apu, apv), e.encryptedKey)
	if err != nil {
		return nil, err
	}
	return e.open(contentKey)
}

// concatKDF derives one 256-bit key (RFC 7518, section 4.6.2).
func concatKDF(shared []byte, algorithm string, apu, apv []byte) []byte {
	input := binary.BigEndian.AppendUint32(nil, 1)
	input = append(input, shared...)
	for _, field := range [][]byte{[]byte(algorithm), apu, apv} {
		input = binary.BigEndian.AppendUint32(input, uint32(len(field)))
		input = append(input, field...)
	}
	input = binary.BigEndian.AppendUint32(input, keySize*8)
	key := sha256.Sum256(input)
	return key[:]
}

// keyWrapIV is the initial value of AES key wrap (RFC 3394).
var keyWrapIV = []byte{0xA6, 0xA6, 0xA6, 0xA6, 0xA6, 0xA6, 0xA6, 0xA6}

func wrapKey(wrappingKey, key []byte) ([]byte, error) {
	block, err := aes.NewCipher(wrappingKey)
	if err != nil {
		return nil, err
	}
	blocks := len(key) / 8
	out := append(bytes.Clone(keyWrapIV), key...)
	var buffer [16]byte
	for round := range 6 {
		for i := 1; i <= blocks; i++ {
			copy(buffer[:8], out[:8])
			copy(buffer[8:], out[i*8:])
			block.Encrypt(buffer[:], buffer[:])
			counter := uint64(round*blocks + i)
			binary.BigEndian.PutUint64(out[:8], binary.BigEndian.Uint64(buffer[:8])^counter)
			copy(out[i*8:(i+1)*8], buffer[8:])
		}
	}
	return out, nil
}

func unwrapKey(wrappingKey, wrapped []byte) ([]byte, error) {
	if len(wrapped)%8 != 0 || len(wrapped) < 24 {
		return nil, errors.New("the envelope's encrypted key has the wrong length")
	}
	block, err := aes.NewCipher(wrappingKey)
	if err != nil {
		return nil, err
	}
	blocks := len(wrapped)/8 - 1
	out := bytes.Clone(wrapped)
	var buffer [16]byte
	for round := 5; round >= 0; round-- {
		for i := blocks; i >= 1; i-- {
			counter := uint64(round*blocks + i)
			binary.BigEndian.PutUint64(buffer[:8], binary.BigEndian.Uint64(out[:8])^counter)
			copy(buffer[8:], out[i*8:(i+1)*8])
			block.Decrypt(buffer[:], buffer[:])
			copy(out[:8], buffer[:8])
			copy(out[i*8:], buffer[8:])
		}
	}
	if subtle.ConstantTimeCompare(out[:8], keyWrapIV) != 1 {
		return nil, errors.New("the envelope's encrypted key is not valid")
	}
	return out[8:], nil
}

// RSAPublicKey reads the modulus and exponent of a JSON Web Key.
func RSAPublicKey(n, e string) (*rsa.PublicKey, error) {
	modulus, err := decode(n, "modulus")
	if err != nil {
		return nil, err
	}
	exponent, err := decode(e, "exponent")
	if err != nil {
		return nil, err
	}
	if len(exponent) > 3 {
		return nil, errors.New("the key's exponent is too large")
	}
	return &rsa.PublicKey{N: new(big.Int).SetBytes(modulus), E: int(new(big.Int).SetBytes(exponent).Int64())}, nil
}

// PublicJWK describes an elliptic curve key.
type PublicJWK struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y,omitzero"`
}

// NewPublicJWK describes key.
func NewPublicJWK(key *ecdh.PublicKey) PublicJWK {
	point := key.Bytes()
	if key.Curve() == ecdh.X25519() {
		return PublicJWK{Kty: "OKP", Crv: "X25519", X: Base64(point)}
	}
	// An uncompressed point is 4, x and y. The curves print as "P-256".
	size := len(point) / 2
	return PublicJWK{Kty: "EC", Crv: fmt.Sprint(key.Curve()), X: Base64(point[1 : 1+size]), Y: Base64(point[1+size:])}
}

// key reads the key, which has to be on the given curve.
func (k PublicJWK) key(curve ecdh.Curve) (*ecdh.PublicKey, error) {
	x, err := decode(k.X, "x")
	if err != nil {
		return nil, err
	}
	if curve == ecdh.X25519() {
		return curve.NewPublicKey(x)
	}
	y, err := decode(k.Y, "y")
	if err != nil {
		return nil, err
	}
	return curve.NewPublicKey(slices.Concat([]byte{4}, x, y))
}

// RSAThumbprint is the RFC 7638 thumbprint of an RSA key.
func RSAThumbprint(key *rsa.PublicKey) string {
	return thumbprint(`{"e":"%s","kty":"RSA","n":"%s"}`, Base64(big.NewInt(int64(key.E)).Bytes()), Base64(key.N.Bytes()))
}

// ECDHThumbprint is the RFC 7638 thumbprint of an elliptic curve key.
func ECDHThumbprint(key *ecdh.PublicKey) string {
	jwk := NewPublicJWK(key)
	if jwk.Kty == "OKP" {
		return thumbprint(`{"crv":"%s","kty":"OKP","x":"%s"}`, jwk.Crv, jwk.X)
	}
	return thumbprint(`{"crv":"%s","kty":"EC","x":"%s","y":"%s"}`, jwk.Crv, jwk.X, jwk.Y)
}

func thumbprint(format string, values ...any) string {
	sum := sha256.Sum256(fmt.Appendf(nil, format, values...))
	return Base64(sum[:])
}
