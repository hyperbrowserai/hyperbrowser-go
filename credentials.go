package hyperbrowser

import (
	"context"
	"net/http"
	"time"
)

// SessionCredentialsService types stored secrets into a session's pages,
// without your code or an agent seeing them. Attach the secrets with
// SessionCreateParams.Credentials.
type SessionCredentialsService struct{ core *core }

// CredentialFillField is an input to fill.
type CredentialFillField struct {
	// Selector is a CSS selector, used at most once per request.
	Selector string `json:"selector"`
	// Field is the vault entry to type, by its environment variable. It is
	// required with Vault and not allowed otherwise.
	Field string `json:"field,omitzero"`
	// Ref is the 1Password field to type. It is required with OnePassword and
	// not allowed otherwise.
	Ref *OnePasswordField `json:"ref,omitzero"`
}

// CredentialFillOnePassword reads the values from 1Password.
type CredentialFillOnePassword struct {
	// Token is a secret of type "op_token" that is attached to the session.
	Token SecretReference `json:"token"`
	// Vault is the 1Password vault's name or ID.
	Vault string `json:"vault"`
	// AllowedOrigins are the 1 to 20 origins the values may be typed on, such
	// as "https://github.com".
	AllowedOrigins []string `json:"allowedOrigins"`
}

// CredentialFillParams says what to type where. Set one of Credential, Vault
// and OnePassword.
type CredentialFillParams struct {
	// Credential is an attached secret's name or ID.
	Credential string
	// Vault is an attached vault's name.
	Vault       string
	OnePassword *CredentialFillOnePassword
	// Fields are 1 to 16 inputs.
	Fields []CredentialFillField
	// PageID is the tab to fill, as a CDP target ID. Set it or PageURL when
	// the session has several tabs.
	PageID string
	// PageURL fills the tab whose URL starts with this.
	PageURL string
	// FrameURL fills inside the iframe whose URL starts with this.
	FrameURL string
}

type credentialFillBody struct {
	Credential  string                     `json:"credential,omitzero"`
	Vault       string                     `json:"vault,omitzero"`
	OnePassword *CredentialFillOnePassword `json:"onePassword,omitzero"`
	Fields      []CredentialFillField      `json:"fields"`
	PageID      string                     `json:"pageId,omitzero"`
	PageURL     string                     `json:"pageUrl,omitzero"`
	Frame       *credentialFillFrame       `json:"frame,omitzero"`
}

type credentialFillFrame struct {
	URL string `json:"url"`
}

// CredentialFillOutcome is what happened to an input.
type CredentialFillOutcome string

const (
	// CredentialFillOutcomeFilled means the input holds the value.
	CredentialFillOutcomeFilled CredentialFillOutcome = "filled"
	// CredentialFillOutcomeNotFound means no input matched the selector.
	CredentialFillOutcomeNotFound CredentialFillOutcome = "not_found"
	// CredentialFillOutcomeAmbiguous means several visible inputs matched.
	CredentialFillOutcomeAmbiguous CredentialFillOutcome = "ambiguous"
	// CredentialFillOutcomeNotEditable means the input is disabled, read-only,
	// hidden or not a text input.
	CredentialFillOutcomeNotEditable CredentialFillOutcome = "not_editable"
	// CredentialFillOutcomeNotAccepted means the page did not keep the value.
	CredentialFillOutcomeNotAccepted CredentialFillOutcome = "not_accepted"
)

// CredentialFillFieldResult is the outcome for one input.
type CredentialFillFieldResult struct {
	Selector string                `json:"selector"`
	Outcome  CredentialFillOutcome `json:"outcome"`
	// SecretID and Version are the secret that was typed or, for 1Password,
	// the token that was used.
	SecretID string `json:"secretId"`
	Version  int    `json:"version"`
	// Field is the vault entry, for a vault.
	Field string `json:"field"`
	// Reference is the op:// reference that was read, for 1Password.
	Reference string `json:"reference"`
	// ExpiresAt is when a typed one-time code stops working.
	ExpiresAt *time.Time `json:"expiresAt"`
}

// CredentialFillResponse has an outcome per input, and never a value.
type CredentialFillResponse struct {
	response
	// Version is the secret's version when a single secret was filled.
	Version *int                        `json:"version"`
	PageID  string                      `json:"pageId"`
	Origin  string                      `json:"origin"`
	Fields  []CredentialFillFieldResult `json:"fields"`
}

// Fill types secrets into inputs. It does not submit the form. Check each
// field's Outcome: an input that could not be filled is not a Go error. It is
// safe to repeat. Customer-protected secrets cannot be filled.
func (s *SessionCredentialsService) Fill(
	ctx context.Context, sessionID string, params CredentialFillParams,
) (*CredentialFillResponse, error) {
	if params.OnePassword != nil {
		if err := params.OnePassword.Token.check("the 1Password token"); err != nil {
			return nil, err
		}
	}
	body := credentialFillBody{
		Credential:  params.Credential,
		Vault:       params.Vault,
		OnePassword: params.OnePassword,
		Fields:      params.Fields,
		PageID:      params.PageID,
		PageURL:     params.PageURL,
	}
	if params.FrameURL != "" {
		body.Frame = &credentialFillFrame{URL: params.FrameURL}
	}
	return request[CredentialFillResponse](ctx, s.core, http.MethodPost, pathf("/session/%s/credentials/fill", sessionID),
		call{body: body, minTimeout: 30 * time.Second})
}
