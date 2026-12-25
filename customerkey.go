package hyperbrowser

import (
	"context"
	"crypto"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/sha256"
	"fmt"
	"regexp"

	"github.com/hyperbrowserai/hyperbrowser-go/internal/jose"
)

// CustomerKey is your own key for customer-protected secrets. Every version of
// such a secret, already encrypted to the platform, is also wrapped with this
// key before it is uploaded, so nothing that the platform stores can be
// decrypted without it.
//
// NewCustomerKey makes one from a local key. Implement this
// interface to keep the private key elsewhere, such as in a KMS.
type CustomerKey interface {
	// KeyID is 1 to 256 printable ASCII characters. Every envelope that the
	// key wraps names it.
	KeyID() string
	// Wrap encrypts an inner envelope as a compact JWE with A256GCM and
	// RSA-OAEP-256, ECDH-ES or ECDH-ES+A256KW. The protected header holds
	// exactly alg, enc, kid and ctx, which is encryptionContext, and epk with
	// ECDH-ES.
	Wrap(ctx context.Context, innerEnvelope, encryptionContext string) (string, error)
	// Unwrap decrypts what Wrap returned.
	Unwrap(ctx context.Context, wrappedEnvelope string) (string, error)
}

// CustomerKeyAlgorithm is how a CustomerKey wraps.
type CustomerKeyAlgorithm string

const (
	// CustomerKeyAlgorithmRSAOAEP256 is the one for RSA keys.
	CustomerKeyAlgorithmRSAOAEP256 CustomerKeyAlgorithm = jose.RSAOAEP256
	CustomerKeyAlgorithmECDHES     CustomerKeyAlgorithm = jose.ECDHES
	// CustomerKeyAlgorithmECDHESA256KW is the default for elliptic curve keys.
	CustomerKeyAlgorithmECDHESA256KW CustomerKeyAlgorithm = jose.ECDHESA256KW
)

const minCustomerRSABits = 2048

var customerKeyIDPattern = regexp.MustCompile(`^[\x20-\x7E]{1,256}$`)

func customerKeyError(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

func invalidCustomerKey(format string, args ...any) *Error {
	return customerKeyError("invalid_customer_key", format, args...)
}

// CustomerKeyOptions are options for NewCustomerKey.
type CustomerKeyOptions struct {
	// KeyID defaults to the key's RFC 7638 thumbprint, so that the same key always has the same ID.
	KeyID string
	// Algorithm defaults to the usual one for the kind of key.
	Algorithm CustomerKeyAlgorithm
}

// LocalCustomerKey is a CustomerKey that is held in memory. It is safe for
// concurrent use.
type LocalCustomerKey struct {
	id        string
	algorithm CustomerKeyAlgorithm

	rsaPublic   *rsa.PublicKey
	rsaPrivate  *rsa.PrivateKey
	ecdhPublic  *ecdh.PublicKey
	ecdhPrivate *ecdh.PrivateKey
}

// NewCustomerKey makes a CustomerKey from a pointer to a private or public key
// of crypto/rsa (2048 bits or more), crypto/ecdsa (P-256, P-384 or P-521) or
// crypto/ecdh (those curves or X25519). A public key can wrap, to store
// versions, but not unwrap, to use them. Read a key file with crypto/x509.
func NewCustomerKey(key crypto.PublicKey, options CustomerKeyOptions) (*LocalCustomerKey, error) {
	result := &LocalCustomerKey{id: options.KeyID, algorithm: options.Algorithm}
	var err error
	switch key := key.(type) {
	case *rsa.PrivateKey:
		result.rsaPrivate, result.rsaPublic = key, &key.PublicKey
	case *rsa.PublicKey:
		result.rsaPublic = key
	case *ecdh.PrivateKey:
		result.ecdhPrivate = key
	case *ecdh.PublicKey:
		result.ecdhPublic = key
	case *ecdsa.PrivateKey:
		result.ecdhPrivate, err = key.ECDH()
	case *ecdsa.PublicKey:
		result.ecdhPublic, err = key.ECDH()
	default:
		err = fmt.Errorf("%T is not supported", key)
	}
	if err != nil {
		return nil, invalidCustomerKey("a customer key must be RSA, EC (P-256, P-384 or P-521) or X25519: %v", err)
	}
	if result.ecdhPrivate != nil {
		result.ecdhPublic = result.ecdhPrivate.PublicKey()
	}

	thumbprint := ""
	if result.rsaPublic != nil {
		if bits := result.rsaPublic.N.BitLen(); bits < minCustomerRSABits {
			return nil, invalidCustomerKey("an RSA customer key must have at least %d bits, not %d", minCustomerRSABits, bits)
		}
		if result.algorithm == "" {
			result.algorithm = CustomerKeyAlgorithmRSAOAEP256
		}
		if result.algorithm != CustomerKeyAlgorithmRSAOAEP256 {
			return nil, invalidCustomerKey("an RSA customer key wraps with %s", CustomerKeyAlgorithmRSAOAEP256)
		}
		thumbprint = jose.RSAThumbprint(result.rsaPublic)
	} else {
		if result.algorithm == "" {
			result.algorithm = CustomerKeyAlgorithmECDHESA256KW
		}
		if result.algorithm != CustomerKeyAlgorithmECDHES && result.algorithm != CustomerKeyAlgorithmECDHESA256KW {
			return nil, invalidCustomerKey("an elliptic curve customer key wraps with %s or %s",
				CustomerKeyAlgorithmECDHES, CustomerKeyAlgorithmECDHESA256KW)
		}
		thumbprint = jose.ECDHThumbprint(result.ecdhPublic)
	}
	if result.id == "" {
		result.id = thumbprint
	}
	if err := checkCustomerKeyID(result.id); err != nil {
		return nil, err
	}
	return result, nil
}

func checkCustomerKeyID(id string) error {
	if !customerKeyIDPattern.MatchString(id) {
		return invalidCustomerKey("a customer key's ID must be 1 to 256 printable ASCII characters")
	}
	return nil
}

// KeyID returns the key's ID.
func (k *LocalCustomerKey) KeyID() string { return k.id }

// CanUnwrap reports whether the private key is there.
func (k *LocalCustomerKey) CanUnwrap() bool { return k.rsaPrivate != nil || k.ecdhPrivate != nil }

// Wrap implements CustomerKey.
func (k *LocalCustomerKey) Wrap(_ context.Context, innerEnvelope, encryptionContext string) (string, error) {
	if innerEnvelope == "" || len(innerEnvelope) > maxUnwrappedLength {
		return "", invalidRequest("the envelope to wrap must be 1 to %d characters", maxUnwrappedLength)
	}
	if encryptionContext == "" {
		return "", invalidRequest("an encryption context is required to wrap an envelope")
	}
	header := jose.Header{Alg: string(k.algorithm), Kid: k.id, Ctx: encryptionContext}
	if k.rsaPublic != nil {
		return jose.SealRSA(k.rsaPublic, header, []byte(innerEnvelope))
	}
	return jose.SealECDH(k.ecdhPublic, header, []byte(innerEnvelope))
}

// Unwrap implements CustomerKey.
func (k *LocalCustomerKey) Unwrap(_ context.Context, wrappedEnvelope string) (string, error) {
	if !k.CanUnwrap() {
		return "", customerKeyError("customer_key_private_key_required",
			"customer key %s has no private key, so it can wrap but not unwrap", k.id)
	}
	envelope, err := jose.Parse(wrappedEnvelope)
	if err != nil {
		return "", unwrapFailed(err)
	}
	if envelope.Header.Kid != k.id {
		return "", customerKeyError("customer_key_mismatch",
			"the envelope was wrapped with key %q, not %q", envelope.Header.Kid, k.id)
	}
	var inner []byte
	switch alg := envelope.Header.Alg; {
	case alg == jose.RSAOAEP256 && k.rsaPrivate != nil:
		inner, err = envelope.OpenRSA(k.rsaPrivate)
	case (alg == jose.ECDHES || alg == jose.ECDHESA256KW) && k.ecdhPrivate != nil:
		inner, err = envelope.OpenECDH(k.ecdhPrivate)
	default:
		err = fmt.Errorf("customer key %s cannot unwrap an envelope wrapped with %q", k.id, alg)
	}
	if err != nil {
		return "", unwrapFailed(err)
	}
	return string(inner), nil
}

func unwrapFailed(err error) *Error {
	failure := customerKeyError("customer_key_unwrap_failed", "the wrapped envelope could not be decrypted: %v", err)
	failure.Err = err
	return failure
}

// secretEnvelopeDigest identifies an inner envelope the way the API does.
func secretEnvelopeDigest(envelope string) string {
	digest := sha256.Sum256([]byte(envelope))
	return jose.Base64(digest[:])
}

func checkCustomerKeys(keys []CustomerKey) error {
	for _, key := range keys {
		if key == nil {
			return invalidRequest("a customer key is nil")
		}
		if err := checkCustomerKeyID(key.KeyID()); err != nil {
			return err
		}
	}
	return nil
}

func wrapEnvelope(ctx context.Context, key CustomerKey, inner, encryptionContext string) (string, error) {
	envelope, err := key.Wrap(ctx, inner, encryptionContext)
	if err == nil && envelope == "" {
		err = invalidRequest("the customer key's Wrap returned an empty envelope")
	}
	return envelope, err
}

// unwrapVersion unwraps a version with the key that wrapped it, and checks that
// the result is what was uploaded.
func unwrapVersion(ctx context.Context, wrapped *WrappedSecretVersion, keys []CustomerKey, label string) (string, error) {
	for _, key := range keys {
		if key.KeyID() != wrapped.OuterKeyID {
			continue
		}
		inner, err := key.Unwrap(ctx, wrapped.Envelope)
		if err != nil {
			return "", err
		}
		if secretEnvelopeDigest(inner) != wrapped.InnerDigest {
			return "", customerKeyError("customer_key_unwrap_failed",
				"%s was unwrapped, but the result does not match its digest; it may have been uploaded with a wrong one", label)
		}
		return inner, nil
	}
	return "", customerKeyError("customer_key_mismatch",
		"%s was wrapped with customer key %q, which is not one of the keys given", label, wrapped.OuterKeyID)
}
