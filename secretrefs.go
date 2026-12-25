package hyperbrowser

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"
)

const (
	maxSecretVersion    = 1<<31 - 1
	maxDeliveredSecrets = 32
	maxUnwrappedLength  = 64 * 1024
	maxEnvNameLength    = 256
)

var (
	secretNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)
	envNamePattern    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// SecretReference names a stored secret to use. For a customer-protected
// secret, pass what Secrets.Unwrap returns.
type SecretReference struct {
	// Name is the secret's name.
	Name string `json:"name"`
	// Version pins a version. Nil uses the latest one.
	Version *int `json:"version,omitzero"`
	// Unwrapped is the version's inner envelope, for a customer-protected
	// secret. Anyone holding it can use that version, so treat it like the
	// secret itself.
	Unwrapped string `json:"unwrapped,omitzero"`
}

// SecretRef names a stored secret at its latest version.
func SecretRef(name string) SecretReference { return SecretReference{Name: name} }

func (r SecretReference) check(label string) error {
	if !secretNamePattern.MatchString(r.Name) {
		return invalidRequest("invalid secret name for %s: %q", label, r.Name)
	}
	if r.Version != nil && !validSecretVersion(*r.Version) {
		return invalidRequest("the secret version for %s must be from 1 to %d", label, maxSecretVersion)
	}
	if r.Unwrapped == "" {
		return nil
	}
	if len(r.Unwrapped) > maxUnwrappedLength {
		return invalidRequest("the unwrapped envelope for %s is longer than %d characters", label, maxUnwrappedLength)
	}
	// An envelope is one version's value, and the latest version can change.
	if r.Version == nil {
		return invalidRequest("set the Version of %s to the version you unwrapped", label)
	}
	return nil
}

func validSecretVersion(version int) bool { return version >= 1 && version <= maxSecretVersion }

func validEnvName(name string) bool {
	return len(name) <= maxEnvNameLength && envNamePattern.MatchString(name)
}

// VaultUnwrappedEntry is one customer-protected entry of a VaultReference.
type VaultUnwrappedEntry struct {
	// Version is the secret version the envelope is from.
	Version   int    `json:"version"`
	Unwrapped string `json:"unwrapped"`
}

// VaultReference names a vault to use. For a vault with customer-protected
// entries, pass what Vaults.Unwrap returns.
type VaultReference struct {
	// Name is the vault's name.
	Name string
	// Unwrapped maps environment variables to unwrapped entries.
	Unwrapped map[string]VaultUnwrappedEntry
}

// VaultRef names a vault without customer-protected entries.
func VaultRef(name string) *VaultReference { return &VaultReference{Name: name} }

// MarshalJSON encodes the reference as the API takes it.
func (r VaultReference) MarshalJSON() ([]byte, error) {
	if r.Unwrapped == nil {
		return json.Marshal(r.Name)
	}
	return json.Marshal(struct {
		Name      string                         `json:"name"`
		Unwrapped map[string]VaultUnwrappedEntry `json:"unwrapped"`
	}{r.Name, r.Unwrapped})
}

func (r *VaultReference) check() error {
	if r == nil {
		return nil
	}
	if !secretNamePattern.MatchString(r.Name) {
		return invalidRequest("invalid vault name: %q", r.Name)
	}
	if len(r.Unwrapped) > maxDeliveredSecrets {
		return invalidRequest("at most %d unwrapped vault entries are allowed", maxDeliveredSecrets)
	}
	for _, env := range slices.Sorted(maps.Keys(r.Unwrapped)) {
		entry := r.Unwrapped[env]
		switch {
		case !validEnvName(env):
			return invalidRequest("invalid environment variable name in vault %s: %q", r.Name, env)
		case !validSecretVersion(entry.Version):
			return invalidRequest("the version of %s in vault %s must be the one it was unwrapped from", env, r.Name)
		case entry.Unwrapped == "" || len(entry.Unwrapped) > maxUnwrappedLength:
			return invalidRequest("the unwrapped envelope of %s in vault %s must be 1 to %d characters",
				env, r.Name, maxUnwrappedLength)
		}
	}
	return nil
}

// OnePasswordField locates a field of an item in a 1Password vault. Names and
// IDs are 1 to 256 characters without "/" or "?".
type OnePasswordField struct {
	// Item is the item's name or ID.
	Item string `json:"item"`
	// Section is the section's name or ID, when the field is in one.
	Section string `json:"section,omitzero"`
	// Field is the field's name or ID. It may end with a query such as
	// "?attribute=otp".
	Field string `json:"field"`
}

// OnePasswordSource delivers fields of a 1Password vault as environment
// variables. They are read when the process starts, and never stored.
type OnePasswordSource struct {
	// Token is a stored secret of type "op_token".
	Token SecretReference `json:"token"`
	// Vault is the 1Password vault's name or ID.
	Vault string `json:"vault"`
	// Fields maps 1 to 32 environment variables to fields.
	Fields map[string]OnePasswordField `json:"fields"`
}

func checkSecretSources(
	secrets map[string]SecretReference, vault *VaultReference, onePassword *OnePasswordSource,
) error {
	if len(secrets) > maxDeliveredSecrets {
		return invalidRequest("at most %d secrets can be delivered at once", maxDeliveredSecrets)
	}
	for _, env := range slices.Sorted(maps.Keys(secrets)) {
		if !validEnvName(env) {
			return invalidRequest("invalid environment variable name for a secret: %q", env)
		}
		if err := secrets[env].check(env); err != nil {
			return err
		}
	}
	if err := vault.check(); err != nil {
		return err
	}
	if onePassword != nil {
		return onePassword.Token.check("the 1Password token")
	}
	return nil
}

func checkEnvOverlap(env map[string]string, secrets map[string]SecretReference) error {
	var both []string
	for _, name := range slices.Sorted(maps.Keys(env)) {
		if _, ok := secrets[name]; ok {
			both = append(both, name)
		}
	}
	if len(both) > 0 {
		return invalidRequest("environment variables set by both Env and Secrets: %s", strings.Join(both, ", "))
	}
	return nil
}

// SecretSourceType is where a delivered environment variable came from.
type SecretSourceType string

const (
	SecretSourceTypeVault       SecretSourceType = "vault"
	SecretSourceTypeSecrets     SecretSourceType = "secrets"
	SecretSourceTypeOnePassword SecretSourceType = "onePassword"
)

// SecretSource is where a delivered environment variable came from.
type SecretSource struct {
	Type SecretSourceType `json:"type"`
	// Name is the vault's name, for a vault.
	Name string `json:"name"`
}

// SecretBinding is what an environment variable received. It never holds a
// value.
type SecretBinding struct {
	// Env is the environment variable.
	Env    string       `json:"env"`
	Source SecretSource `json:"source"`
	// Name, SecretID and Version are the stored secret's. They are empty for
	// 1Password fields.
	Name     string `json:"name"`
	SecretID string `json:"secretId"`
	Version  int    `json:"version"`
	// SecretType is "totp" when the variable holds a one-time code.
	SecretType SecretType `json:"secretType"`
	// Reference is the op:// reference that was read, and TokenSecret the
	// secret that signed in to 1Password.
	Reference   string `json:"reference"`
	TokenSecret string `json:"tokenSecret"`
	// Overrides are the sources that set the same variable and lost.
	Overrides []SecretSource `json:"overrides"`
}
