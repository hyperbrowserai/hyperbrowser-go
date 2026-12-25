package hyperbrowser

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// SecretsService stores secrets for sandboxes and browser sessions to use.
// Values are encrypted on your machine to the platform's key and are never
// returned.
//
// Methods that take a secret accept its ID or its exact name.
type SecretsService struct{ core *core }

// SecretType is what a secret's value is. It cannot be changed.
type SecretType string

const (
	// SecretTypeSecret is any value. It is the default.
	SecretTypeSecret SecretType = "secret"
	// SecretTypeTOTP is a TOTP seed, in base32 or as an otpauth://totp/ URI.
	// Uses get its current one-time code, never the seed.
	SecretTypeTOTP SecretType = "totp"
	// SecretTypeOnePasswordToken is a 1Password service account token. It is
	// only used to read 1Password fields.
	SecretTypeOnePasswordToken SecretType = "op_token"
)

// SecretProtection is who can decrypt a secret. It cannot be changed.
type SecretProtection string

const (
	// SecretProtectionPlatform is the default.
	SecretProtectionPlatform SecretProtection = "platform"
	// SecretProtectionCustomer also wraps the secret with your own CustomerKey.
	// Every use passes what SecretsService.Unwrap returns. Such a secret cannot
	// be filled into browser pages.
	SecretProtectionCustomer SecretProtection = "customer"
)

// SecretBrowserMetadata is where a secret may be filled in.
type SecretBrowserMetadata struct {
	// AllowedOrigins are origins such as "https://github.com". A leading "*."
	// matches any subdomain.
	AllowedOrigins []string `json:"allowedOrigins"`
}

// SecretMetadata is what is known about a secret besides its value. Members of
// your own are in the response's RawJSON.
type SecretMetadata struct {
	Browser *SecretBrowserMetadata `json:"browser"`
}

// Secret describes a stored secret. It never holds the value.
type Secret struct {
	response
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Type        SecretType       `json:"type"`
	Metadata    SecretMetadata   `json:"metadata"`
	Protection  SecretProtection `json:"protection"`
	// EncryptionContext is bound into every envelope of the secret.
	EncryptionContext string `json:"encryptionContext"`
	// LatestVersion is nil until a value is stored.
	LatestVersion *int      `json:"latestVersion"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// SecretVersion describes a stored value.
type SecretVersion struct {
	response
	Version int `json:"version"`
	// KeyID is the platform key that the value is encrypted to.
	KeyID string `json:"kid"`
	// OuterKeyID is the CustomerKey that wrapped it, if one did.
	OuterKeyID string `json:"outerKid"`
	// RetiresAt is when the version stops working because its platform key is
	// retired. Store the value again before then.
	RetiresAt *time.Time `json:"retiresAt"`
	CreatedAt time.Time  `json:"createdAt"`
}

// SecretDetail is a secret and its versions.
type SecretDetail struct {
	Secret
	Versions []SecretVersion `json:"versions"`
}

// WrappedSecretVersion is a version of a customer-protected secret, the way it
// is stored.
type WrappedSecretVersion struct {
	response
	Version int `json:"version"`
	// KeyID is the platform key that the inner envelope is encrypted to.
	KeyID     string     `json:"kid"`
	RetiresAt *time.Time `json:"retiresAt"`
	// OuterKeyID is the CustomerKey that wrapped it.
	OuterKeyID string `json:"outerKid"`
	// InnerDigest identifies the inner envelope.
	InnerDigest string `json:"innerDigest"`
	// Envelope is what only the CustomerKey can open.
	Envelope string `json:"envelope"`
}

// SecretsPublicKeyJWK is an RSA public key.
type SecretsPublicKeyJWK struct {
	Kty string `json:"kty"`
	N   string `json:"n"`
	E   string `json:"e"`
}

// SecretsPublicKey is the platform's key.
type SecretsPublicKey struct {
	response
	KeyID      string              `json:"kid"`
	Algorithm  string              `json:"alg"`
	Encryption string              `json:"enc"`
	JWK        SecretsPublicKeyJWK `json:"jwk"`
}

// GetPublicKey returns the key that values are encrypted to. Create and
// AddVersion do this for you.
func (s *SecretsService) GetPublicKey(ctx context.Context) (*SecretsPublicKey, error) {
	return get[SecretsPublicKey](ctx, s.core, pathf("/secrets/public-key"), nil)
}

func (s *SecretsService) sealer(ctx context.Context) (*secretsSealer, error) {
	key, err := s.GetPublicKey(ctx)
	if err != nil {
		return nil, err
	}
	return newSecretsSealer(key)
}

// SecretListParams filters SecretsService.List.
type SecretListParams struct {
	// Search matches names.
	Search string     `query:"search"`
	Type   SecretType `query:"type"`
	// Page starts at 1.
	Page *int `query:"page"`
	// Limit is at most 100.
	Limit *int `query:"limit"`
}

// SecretListResponse is one page of secrets.
type SecretListResponse struct {
	response
	Secrets    []Secret `json:"secrets"`
	TotalCount int      `json:"totalCount"`
	Page       int      `json:"page"`
	PerPage    int      `json:"perPage"`
}

// List returns one page of secrets.
func (s *SecretsService) List(ctx context.Context, params SecretListParams) (*SecretListResponse, error) {
	return get[SecretListResponse](ctx, s.core, pathf("/secrets"), params)
}

// All iterates over every secret, fetching pages as needed.
func (s *SecretsService) All(ctx context.Context, params SecretListParams) iter.Seq2[Secret, error] {
	return eachPage(params.Page, func(page int) ([]Secret, int, int, error) {
		params.Page = &page
		result, err := s.List(ctx, params)
		if err != nil {
			return nil, 0, 0, err
		}
		return result.Secrets, result.TotalCount, result.PerPage, nil
	})
}

// SecretCreateParams describes a new secret.
type SecretCreateParams struct {
	// Name is 1 to 128 letters, digits, "_" and "-", and starts with a letter
	// or digit.
	Name        string
	Description string
	// Type defaults to SecretTypeSecret.
	Type SecretType
	// Value is the first version's value, 1 byte to 32 KiB of UTF-8. Nil makes
	// a secret without one, for AddVersion to store.
	Value []byte
	// AllowedOrigins are the 1 to 20 origins that the secret may be filled in
	// on, such as "https://github.com".
	AllowedOrigins []string
	// Metadata holds members of your own.
	Metadata map[string]any
	// Protection defaults to SecretProtectionCustomer with a CustomerKey.
	Protection SecretProtection
	// CustomerKey wraps the value. It is required to store the value of a
	// customer-protected secret.
	CustomerKey CustomerKey
}

type secretCreateBody struct {
	Name        string           `json:"name"`
	Description string           `json:"description,omitzero"`
	Type        SecretType       `json:"type,omitzero"`
	Metadata    map[string]any   `json:"metadata,omitzero"`
	Protection  SecretProtection `json:"protection,omitzero"`
}

func (p *SecretCreateParams) body() (secretCreateBody, error) {
	body := secretCreateBody{Name: p.Name, Description: p.Description, Type: p.Type, Protection: p.Protection}
	if !secretNamePattern.MatchString(p.Name) {
		return body, invalidRequest(
			`a secret's name must be 1 to 128 letters, digits, "_" or "-", and start with a letter or digit`)
	}
	if p.CustomerKey != nil {
		if body.Protection == "" {
			body.Protection = SecretProtectionCustomer
		}
		if body.Protection != SecretProtectionCustomer {
			return body, invalidRequest("CustomerKey is only for customer-protected secrets")
		}
		if err := checkCustomerKeys([]CustomerKey{p.CustomerKey}); err != nil {
			return body, err
		}
	} else if body.Protection == SecretProtectionCustomer && p.Value != nil {
		return body, invalidRequest("a CustomerKey is required to store the value of a customer-protected secret")
	}
	metadata := map[string]any{}
	for name, value := range p.Metadata {
		if value != nil {
			metadata[name] = value
		}
	}
	if p.AllowedOrigins != nil {
		if metadata["browser"] != nil {
			return body, invalidRequest(`set AllowedOrigins or Metadata["browser"], not both`)
		}
		metadata["browser"] = SecretBrowserMetadata{AllowedOrigins: p.AllowedOrigins}
	}
	if len(metadata) > 0 {
		body.Metadata = metadata
	}
	if p.Value != nil {
		return body, checkSecretValue(p.Type, p.Value)
	}
	return body, nil
}

// Create makes a secret and stores its first value, if one is given. A bad
// value is reported before anything is created.
//
// When the secret was created but storing its value failed, the error's Code is
// "secret_value_not_stored" and its Details hold the secret. Store the value
// with AddVersion then, since the name is taken.
func (s *SecretsService) Create(ctx context.Context, params SecretCreateParams) (*Secret, error) {
	body, err := params.body()
	if err != nil {
		return nil, err
	}
	var sealer *secretsSealer
	if params.Value != nil {
		if sealer, err = s.sealer(ctx); err != nil {
			return nil, err
		}
	}
	secret, err := post[Secret](ctx, s.core, pathf("/secrets"), body)
	if err != nil || sealer == nil {
		return secret, err
	}
	version, err := s.upload(ctx, secret, sealer, params.Value, params.CustomerKey)
	if err != nil {
		failure := &Error{
			Code: "secret_value_not_stored", Service: ServiceControl, Err: err,
			Message: "secret " + secret.Name + " (" + secret.ID + ") was created, but storing its value failed: " +
				err.Error() + "; store it with Secrets.AddVersion",
		}
		failure.Details, _ = json.Marshal(map[string]json.RawMessage{"secret": secret.raw})
		return nil, failure
	}
	secret.LatestVersion = &version.Version
	return secret, nil
}

type versionBody struct {
	Envelope    string `json:"envelope"`
	InnerDigest string `json:"innerDigest,omitzero"`
	InnerKeyID  string `json:"innerKid,omitzero"`
}

// upload encrypts a value for the context that the API gave the secret.
func (s *SecretsService) upload(
	ctx context.Context, secret *Secret, sealer *secretsSealer, value []byte, customerKey CustomerKey,
) (*SecretVersion, error) {
	inner, err := sealer.seal(secret.EncryptionContext, value)
	if err != nil {
		return nil, err
	}
	body := versionBody{Envelope: inner}
	if customerKey != nil {
		outer, err := wrapEnvelope(ctx, customerKey, inner, secret.EncryptionContext)
		if err != nil {
			return nil, err
		}
		body = versionBody{Envelope: outer, InnerDigest: secretEnvelopeDigest(inner), InnerKeyID: sealer.keyID}
	}
	return post[SecretVersion](ctx, s.core, pathf("/secrets/%s/versions", secret.ID), body)
}

// Get returns a secret and its versions, but no values.
func (s *SecretsService) Get(ctx context.Context, secret string) (*SecretDetail, error) {
	found, detail, err := s.lookup(ctx, secret)
	if err != nil || detail != nil {
		return detail, err
	}
	return s.getByID(ctx, found.ID)
}

func (s *SecretsService) getByID(ctx context.Context, id string) (*SecretDetail, error) {
	return get[SecretDetail](ctx, s.core, pathf("/secrets/%s", id), nil)
}

var uuidPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// lookupByIDOrName finds what a key names. A key that looks like an ID can also
// be a name. A team holds at most 100 of each kind, so one page of search
// results has every match.
func lookupByIDOrName[T any](
	key, kind, code string, byID func(string) (*T, error), search func(string) ([]T, error), name func(*T) string,
) (*T, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, invalidRequest("the %s's ID or name is empty", kind)
	}
	if uuidPattern.MatchString(key) {
		found, err := byID(key)
		var apiErr *Error
		if err == nil || !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusNotFound {
			return found, err
		}
	}
	candidates, err := search(key)
	if err != nil {
		return nil, err
	}
	for i := range candidates {
		if name(&candidates[i]) == key {
			return &candidates[i], nil
		}
	}
	return nil, &Error{
		StatusCode: http.StatusNotFound, Code: code, Service: ServiceControl,
		Message: kind + " " + strconv.Quote(key) + " not found",
	}
}

// lookup finds a secret. detail is set when finding it already returned that.
func (s *SecretsService) lookup(ctx context.Context, key string) (secret *Secret, detail *SecretDetail, err error) {
	secret, err = lookupByIDOrName(key, "secret", "SECRET_NOT_FOUND",
		func(id string) (*Secret, error) {
			found, err := s.getByID(ctx, id)
			if err != nil {
				return nil, err
			}
			detail = found
			return &found.Secret, nil
		},
		func(name string) ([]Secret, error) {
			page, err := s.List(ctx, SecretListParams{Search: name, Limit: Int(100)})
			if err != nil {
				return nil, err
			}
			return page.Secrets, nil
		},
		func(s *Secret) string { return s.Name })
	return secret, detail, err
}

// SecretUpdateParams changes a secret. Set at least one field.
type SecretUpdateParams struct {
	Description *string `json:"description,omitzero"`
	// Metadata replaces the members it has. A nil member is removed, and the
	// others are kept.
	Metadata map[string]any `json:"metadata,omitzero"`
}

// Update changes a secret's description or metadata.
func (s *SecretsService) Update(ctx context.Context, secret string, params SecretUpdateParams) (*Secret, error) {
	if params.Description == nil && params.Metadata == nil {
		return nil, invalidRequest("set Description or Metadata")
	}
	found, _, err := s.lookup(ctx, secret)
	if err != nil {
		return nil, err
	}
	return patch[Secret](ctx, s.core, pathf("/secrets/%s", found.ID), params)
}

// SetAllowedOrigins replaces the origins that a secret may be filled in on. Nil
// removes them, and the secret cannot be filled in anywhere then.
func (s *SecretsService) SetAllowedOrigins(ctx context.Context, secret string, origins []string) (*Secret, error) {
	metadata := map[string]any{"browser": nil}
	if origins != nil {
		metadata["browser"] = SecretBrowserMetadata{AllowedOrigins: origins}
	}
	return s.Update(ctx, secret, SecretUpdateParams{Metadata: metadata})
}

// SecretDeleteResponse is the secret that was removed.
type SecretDeleteResponse struct {
	response
	Deleted bool   `json:"deleted"`
	ID      string `json:"id"`
	Name    string `json:"name"`
}

// Delete removes a secret and all of its versions. Values that sandboxes
// already have are not taken back.
func (s *SecretsService) Delete(ctx context.Context, secret string) (*SecretDeleteResponse, error) {
	found, _, err := s.lookup(ctx, secret)
	if err != nil {
		return nil, err
	}
	return del[SecretDeleteResponse](ctx, s.core, pathf("/secrets/%s", found.ID), nil)
}

// SecretVersionDeleteResponse is the version that was removed.
type SecretVersionDeleteResponse struct {
	response
	Deleted bool `json:"deleted"`
	Version int  `json:"version"`
}

// DeleteVersion removes one version, which must not be the latest.
func (s *SecretsService) DeleteVersion(
	ctx context.Context, secret string, version int,
) (*SecretVersionDeleteResponse, error) {
	if err := checkSecretVersion(version); err != nil {
		return nil, err
	}
	found, _, err := s.lookup(ctx, secret)
	if err != nil {
		return nil, err
	}
	return del[SecretVersionDeleteResponse](ctx, s.core,
		pathf("/secrets/%s/versions/%s", found.ID, strconv.Itoa(version)), nil)
}

func checkSecretVersion(version int) error {
	if !validSecretVersion(version) {
		return invalidRequest("a secret version must be from 1 to %d", maxSecretVersion)
	}
	return nil
}

// SecretAddVersionParams is a new value for a secret.
type SecretAddVersionParams struct {
	// Value is 1 byte to 32 KiB of UTF-8.
	Value []byte
	// CustomerKey wraps the value. It is required for a customer-protected
	// secret and not allowed for others.
	CustomerKey CustomerKey
}

// AddVersion encrypts a value and stores it as the secret's latest version.
func (s *SecretsService) AddVersion(
	ctx context.Context, secret string, params SecretAddVersionParams,
) (*SecretVersion, error) {
	if err := checkSecretValue("", params.Value); err != nil {
		return nil, err
	}
	if params.CustomerKey != nil {
		if err := checkCustomerKeys([]CustomerKey{params.CustomerKey}); err != nil {
			return nil, err
		}
	}
	found, _, err := s.lookup(ctx, secret)
	if err != nil {
		return nil, err
	}
	if customer := found.Protection == SecretProtectionCustomer; customer != (params.CustomerKey != nil) {
		if customer {
			return nil, invalidRequest("secret %s is customer-protected: set CustomerKey", found.Name)
		}
		return nil, invalidRequest("secret %s is not customer-protected: leave out CustomerKey", found.Name)
	}
	if err := checkSecretValue(found.Type, params.Value); err != nil {
		return nil, err
	}
	sealer, err := s.sealer(ctx)
	if err != nil {
		return nil, err
	}
	return s.upload(ctx, found, sealer, params.Value, params.CustomerKey)
}

func (s *SecretsService) wrapped(ctx context.Context, id string, version int) (*WrappedSecretVersion, error) {
	name := "latest"
	if version != 0 {
		if err := checkSecretVersion(version); err != nil {
			return nil, err
		}
		name = strconv.Itoa(version)
	}
	return get[WrappedSecretVersion](ctx, s.core, pathf("/secrets/%s/versions/%s/wrapped", id, name), nil)
}

// GetWrappedVersion returns a version of a customer-protected secret as it is
// stored. Version 0 is the latest one. Unwrap also unwraps it.
func (s *SecretsService) GetWrappedVersion(
	ctx context.Context, secret string, version int,
) (*WrappedSecretVersion, error) {
	found, _, err := s.lookup(ctx, secret)
	if err != nil {
		return nil, err
	}
	return s.wrapped(ctx, found.ID, version)
}

// SecretUnwrapParams says how to unwrap a version.
type SecretUnwrapParams struct {
	// Keys are your keys. The one that wrapped the version is used.
	Keys []CustomerKey
	// Version defaults to the latest one.
	Version int
}

// Unwrap unwraps a version of a customer-protected secret with your own key,
// for a sandbox or a command to use. The result still is not the value: only
// the platform can read it. Anyone holding it can use that version though, so
// treat it like the secret itself.
func (s *SecretsService) Unwrap(
	ctx context.Context, secret string, params SecretUnwrapParams,
) (SecretReference, error) {
	if len(params.Keys) == 0 {
		return SecretReference{}, invalidRequest("at least one customer key is required")
	}
	if err := checkCustomerKeys(params.Keys); err != nil {
		return SecretReference{}, err
	}
	found, _, err := s.lookup(ctx, secret)
	if err != nil {
		return SecretReference{}, err
	}
	wrapped, err := s.wrapped(ctx, found.ID, params.Version)
	if err != nil {
		return SecretReference{}, err
	}
	inner, err := unwrapVersion(ctx, wrapped, params.Keys, versionLabel(wrapped.Version, found.Name))
	if err != nil {
		return SecretReference{}, err
	}
	return SecretReference{Name: found.Name, Version: &wrapped.Version, Unwrapped: inner}, nil
}

func versionLabel(version int, secret string) string {
	return "version " + strconv.Itoa(version) + " of secret " + secret
}

// SecretRewrapParams replaces your own key.
type SecretRewrapParams struct {
	// From are the keys that wrap the versions now.
	From []CustomerKey
	// To is the key to wrap them with.
	To CustomerKey
	// Versions defaults to all that To does not wrap yet, so an interrupted
	// call can be repeated.
	Versions []int
}

// Rewrap wraps the versions of a customer-protected secret with another key.
// This happens on your machine, and the value stays the same. On an error the
// versions that were already done are returned with it.
func (s *SecretsService) Rewrap(
	ctx context.Context, secret string, params SecretRewrapParams,
) ([]WrappedSecretVersion, error) {
	if err := checkCustomerKeys(append([]CustomerKey{params.To}, params.From...)); err != nil {
		return nil, err
	}
	for _, version := range params.Versions {
		if err := checkSecretVersion(version); err != nil {
			return nil, err
		}
	}
	detail, err := s.Get(ctx, secret)
	if err != nil {
		return nil, err
	}
	if detail.Protection != SecretProtectionCustomer {
		return nil, invalidRequest("secret %s is not customer-protected", detail.Name)
	}
	versions := params.Versions
	if versions == nil {
		for _, version := range detail.Versions {
			if version.OuterKeyID != params.To.KeyID() {
				versions = append(versions, version.Version)
			}
		}
	}
	var done []WrappedSecretVersion
	for _, version := range versions {
		wrapped, err := s.wrapped(ctx, detail.ID, version)
		if err != nil {
			return done, err
		}
		inner, err := unwrapVersion(ctx, wrapped, params.From, versionLabel(version, detail.Name))
		if err != nil {
			return done, err
		}
		envelope, err := wrapEnvelope(ctx, params.To, inner, detail.EncryptionContext)
		if err != nil {
			return done, err
		}
		result, err := s.replaceWrapping(ctx, detail.ID, version,
			SecretReplaceWrappingParams{Envelope: envelope, InnerDigest: wrapped.InnerDigest})
		if err != nil {
			return done, err
		}
		done = append(done, *result)
	}
	return done, nil
}

// SecretReplaceWrappingParams is an envelope that you wrapped yourself.
type SecretReplaceWrappingParams struct {
	Envelope string `json:"envelope"`
	// InnerDigest must be the version's, because the value cannot change.
	InnerDigest string `json:"innerDigest"`
}

func (s *SecretsService) replaceWrapping(
	ctx context.Context, id string, version int, params SecretReplaceWrappingParams,
) (*WrappedSecretVersion, error) {
	return put[WrappedSecretVersion](ctx, s.core,
		pathf("/secrets/%s/versions/%s/wrapping", id, strconv.Itoa(version)), params)
}

// ReplaceVersionWrapping replaces the envelope of a version with one that you
// wrapped yourself. Rewrap does this for you.
func (s *SecretsService) ReplaceVersionWrapping(
	ctx context.Context, secret string, version int, params SecretReplaceWrappingParams,
) (*WrappedSecretVersion, error) {
	if err := checkSecretVersion(version); err != nil {
		return nil, err
	}
	if params.Envelope == "" || params.InnerDigest == "" {
		return nil, invalidRequest("Envelope and InnerDigest are required")
	}
	found, _, err := s.lookup(ctx, secret)
	if err != nil {
		return nil, err
	}
	return s.replaceWrapping(ctx, found.ID, version, params)
}
