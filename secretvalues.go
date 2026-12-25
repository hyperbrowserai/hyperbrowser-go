package hyperbrowser

import (
	"bytes"
	"crypto/rsa"
	"encoding/base32"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/hyperbrowserai/hyperbrowser-go/internal/jose"
)

const (
	maxSecretValueBytes  = 32 * 1024
	minSecretsKeyBits    = 3072
	secretsKeyExponent   = 65537
	maxTOTPPeriodSeconds = 300
)

// invalidSecretValue reports a value that the platform would refuse. Messages
// never include the value.
func invalidSecretValue(message string) *Error {
	return &Error{Code: "invalid_secret_value", Message: message}
}

// checkSecretValue applies the platform's rules, so that a bad value is
// reported before anything is stored rather than when it is used.
func checkSecretValue(secretType SecretType, value []byte) error {
	switch {
	case len(value) == 0:
		return invalidSecretValue("the secret's value is empty")
	case len(value) > maxSecretValueBytes:
		return invalidSecretValue("the secret's value is longer than " + strconv.Itoa(maxSecretValueBytes) + " bytes")
	case bytes.IndexByte(value, 0) >= 0:
		return invalidSecretValue("the secret's value must not contain NUL bytes")
	case !utf8.Valid(value):
		return invalidSecretValue("the secret's value must be valid UTF-8")
	}
	if secretType == SecretTypeTOTP && !validTOTPSeed(string(value)) {
		return invalidSecretValue("a TOTP value must be a base32 seed, or an otpauth://totp/ URI with a base32 secret " +
			"and optionally algorithm SHA1, SHA256 or SHA512, digits 6 or 8, and a period of 1 to 300 seconds")
	}
	return nil
}

// validTOTPSeed reports whether the platform can read a seed: base32 as sites
// show it, or an otpauth URI.
func validTOTPSeed(value string) bool {
	seed := strings.TrimSpace(strings.TrimPrefix(value, "\uFEFF"))
	if strings.HasPrefix(strings.ToLower(seed), "otpauth://") {
		uri, err := url.Parse(seed)
		if err != nil || !strings.EqualFold(uri.Host, "totp") {
			return false
		}
		query := uri.Query()
		switch strings.ToUpper(query.Get("algorithm")) {
		case "", "SHA1", "SHA256", "SHA512":
		default:
			return false
		}
		if digits := query.Get("digits"); digits != "" {
			if n, err := strconv.Atoi(digits); err != nil || n != 6 && n != 8 {
				return false
			}
		}
		if period := query.Get("period"); period != "" {
			if n, err := strconv.Atoi(period); err != nil || n < 1 || n > maxTOTPPeriodSeconds {
				return false
			}
		}
		seed = query.Get("secret")
	}
	seed = strings.NewReplacer(" ", "", "-", "", "\r", "", "\n", "").Replace(seed)
	seed = strings.TrimRight(strings.ToUpper(seed), "=")
	// No whole number of bytes encodes to these lengths, so the seed was not
	// copied completely.
	switch len(seed) % 8 {
	case 1, 3, 6:
		return false
	}
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(seed)
	return err == nil && len(key) > 0
}

// secretsSealer encrypts values to the platform's key.
type secretsSealer struct {
	keyID string
	key   *rsa.PublicKey
}

// newSecretsSealer checks that the key is a supported one that matches its own
// ID. A mismatch means a corrupted response; trust in where the key comes from
// rests on TLS.
func newSecretsSealer(key *SecretsPublicKey) (*secretsSealer, error) {
	unsupported := func(message string) error {
		return &Error{Code: "invalid_secrets_public_key", Message: message}
	}
	if key.Algorithm != jose.RSAOAEP256 || key.Encryption != jose.A256GCM || key.JWK.Kty != "RSA" {
		return nil, unsupported("the secrets public key's algorithm (" + key.Algorithm + ", " + key.Encryption +
			") is not supported")
	}
	public, err := jose.RSAPublicKey(key.JWK.N, key.JWK.E)
	if err != nil {
		return nil, unsupported("the secrets public key is malformed: " + err.Error())
	}
	if public.N.BitLen() < minSecretsKeyBits || public.E != secretsKeyExponent {
		return nil, unsupported("the secrets public key is too weak")
	}
	if jose.RSAThumbprint(public) != key.KeyID {
		return nil, unsupported("the secrets public key does not match its ID")
	}
	return &secretsSealer{keyID: key.KeyID, key: public}, nil
}

// seal encrypts a value, bound to one secret by its encryption context.
func (s *secretsSealer) seal(encryptionContext string, value []byte) (string, error) {
	return jose.SealRSA(s.key, jose.Header{Kid: s.keyID, Ctx: encryptionContext}, value)
}
