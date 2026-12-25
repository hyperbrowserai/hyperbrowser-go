package hyperbrowser

import (
	"context"
	"fmt"
	"iter"
	"maps"
	"slices"
	"time"
)

// VaultsService groups stored secrets as a named set of environment variables.
// A vault holds no values itself.
//
// Methods that take a vault accept its ID or its exact name.
type VaultsService struct{ core *core }

// VaultEntry is the secret that an environment variable gets.
type VaultEntry struct {
	// Name is the secret's name.
	Name     string `json:"name"`
	SecretID string `json:"secretId"`
	// Version is nil when the entry follows the latest version.
	Version    *int             `json:"version"`
	Protection SecretProtection `json:"protection"`
}

// Vault is a named set of environment variables.
type Vault struct {
	response
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Entries maps environment variables to secrets.
	Entries   map[string]VaultEntry `json:"entries"`
	CreatedAt time.Time             `json:"createdAt"`
	UpdatedAt time.Time             `json:"updatedAt"`
}

// VaultEntryParams names a stored secret.
type VaultEntryParams struct {
	// Name is the secret's name.
	Name string `json:"name"`
	// Version pins a version. Nil follows the latest one.
	Version *int `json:"version,omitzero"`
}

// VaultListParams filters VaultsService.List.
type VaultListParams struct {
	// Search matches names.
	Search string `query:"search"`
	// Page starts at 1.
	Page *int `query:"page"`
	// Limit is at most 100.
	Limit *int `query:"limit"`
}

// VaultListResponse is one page of vaults.
type VaultListResponse struct {
	response
	Vaults     []Vault `json:"vaults"`
	TotalCount int     `json:"totalCount"`
	Page       int     `json:"page"`
	PerPage    int     `json:"perPage"`
}

// List returns one page of vaults.
func (s *VaultsService) List(ctx context.Context, params VaultListParams) (*VaultListResponse, error) {
	return get[VaultListResponse](ctx, s.core, pathf("/vaults"), params)
}

// All iterates over every vault, fetching pages as needed.
func (s *VaultsService) All(ctx context.Context, params VaultListParams) iter.Seq2[Vault, error] {
	return eachPage(params.Page, func(page int) ([]Vault, int, int, error) {
		params.Page = &page
		result, err := s.List(ctx, params)
		if err != nil {
			return nil, 0, 0, err
		}
		return result.Vaults, result.TotalCount, result.PerPage, nil
	})
}

// Get returns a vault.
func (s *VaultsService) Get(ctx context.Context, vault string) (*Vault, error) {
	return lookupByIDOrName(vault, "vault", "VAULT_NOT_FOUND",
		func(id string) (*Vault, error) { return get[Vault](ctx, s.core, pathf("/vaults/%s", id), nil) },
		func(name string) ([]Vault, error) {
			page, err := s.List(ctx, VaultListParams{Search: name, Limit: Int(100)})
			if err != nil {
				return nil, err
			}
			return page.Vaults, nil
		},
		func(v *Vault) string { return v.Name })
}

// VaultCreateParams describes a new vault.
type VaultCreateParams struct {
	// Name is 1 to 128 letters, digits, "_" and "-", and starts with a letter
	// or digit.
	Name        string `json:"name"`
	Description string `json:"description,omitzero"`
	// Entries maps at most 32 environment variables to stored secrets.
	Entries map[string]VaultEntryParams `json:"entries,omitzero"`
}

// Create makes a vault.
func (s *VaultsService) Create(ctx context.Context, params VaultCreateParams) (*Vault, error) {
	return post[Vault](ctx, s.core, pathf("/vaults"), params)
}

// VaultUpdateParams changes a vault. Set at least one field.
type VaultUpdateParams struct {
	Description *string `json:"description,omitzero"`
	// Entries replaces the variables it has. A nil entry removes a variable,
	// and the others are kept.
	Entries map[string]*VaultEntryParams `json:"entries,omitzero"`
}

// Update changes a vault's description or entries.
func (s *VaultsService) Update(ctx context.Context, vault string, params VaultUpdateParams) (*Vault, error) {
	found, err := s.Get(ctx, vault)
	if err != nil {
		return nil, err
	}
	return patch[Vault](ctx, s.core, pathf("/vaults/%s", found.ID), params)
}

// VaultDeleteResponse is the vault that was removed.
type VaultDeleteResponse struct {
	response
	Deleted bool   `json:"deleted"`
	ID      string `json:"id"`
	Name    string `json:"name"`
}

// Delete removes a vault and keeps the secrets that it names.
func (s *VaultsService) Delete(ctx context.Context, vault string) (*VaultDeleteResponse, error) {
	found, err := s.Get(ctx, vault)
	if err != nil {
		return nil, err
	}
	return del[VaultDeleteResponse](ctx, s.core, pathf("/vaults/%s", found.ID), nil)
}

// WrappedVaultEntry is a customer-protected entry, the way it is stored.
type WrappedVaultEntry struct {
	WrappedSecretVersion
	// Name is the secret's name.
	Name     string `json:"name"`
	SecretID string `json:"secretId"`
}

// WrappedVault holds a vault's customer-protected entries.
type WrappedVault struct {
	response
	ID      string                       `json:"id"`
	Name    string                       `json:"name"`
	Entries map[string]WrappedVaultEntry `json:"entries"`
}

// GetWrapped returns a vault's customer-protected entries as they are stored,
// at the versions that they have now. Unwrap also unwraps them.
func (s *VaultsService) GetWrapped(ctx context.Context, vault string) (*WrappedVault, error) {
	found, err := s.Get(ctx, vault)
	if err != nil {
		return nil, err
	}
	return get[WrappedVault](ctx, s.core, pathf("/vaults/%s/wrapped", found.ID), nil)
}

// Unwrap unwraps a vault's customer-protected entries with your own keys, for a
// sandbox or a command to use. Each entry uses the key that wrapped it. Anyone
// holding the result can use those versions, so treat it like the secrets
// themselves. Unwrap again after an entry changes.
func (s *VaultsService) Unwrap(ctx context.Context, vault string, keys []CustomerKey) (*VaultReference, error) {
	if err := checkCustomerKeys(keys); err != nil {
		return nil, err
	}
	wrapped, err := s.GetWrapped(ctx, vault)
	if err != nil {
		return nil, err
	}
	reference := &VaultReference{Name: wrapped.Name, Unwrapped: map[string]VaultUnwrappedEntry{}}
	for _, env := range slices.Sorted(maps.Keys(wrapped.Entries)) {
		entry := wrapped.Entries[env]
		label := fmt.Sprintf("entry %s of vault %s (%s)", env, wrapped.Name, versionLabel(entry.Version, entry.Name))
		inner, err := unwrapVersion(ctx, &entry.WrappedSecretVersion, keys, label)
		if err != nil {
			return nil, err
		}
		reference.Unwrapped[env] = VaultUnwrappedEntry{Version: entry.Version, Unwrapped: inner}
	}
	return reference, nil
}
