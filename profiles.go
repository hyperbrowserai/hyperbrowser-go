package hyperbrowser

import (
	"context"
	"iter"
	"time"
)

// ProfilesService keeps browser state, such as cookies and local storage, so
// that later sessions can start with it.
type ProfilesService struct{ core *core }

// Profile is stored browser state.
type Profile struct {
	response
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	TeamID    string    `json:"teamId"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// ProfileCreateResponse identifies a new profile.
type ProfileCreateResponse struct {
	response
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ProfileCreateParams names a new profile.
type ProfileCreateParams struct {
	Name string `json:"name,omitzero"`
}

// Create makes an empty profile.
func (s *ProfilesService) Create(ctx context.Context, params ProfileCreateParams) (*ProfileCreateResponse, error) {
	return post[ProfileCreateResponse](ctx, s.core, pathf("/profile"), params)
}

// ProfileForkParams names the copy of a profile.
type ProfileForkParams struct {
	Name string `json:"name,omitzero"`
}

// Fork copies a profile.
func (s *ProfilesService) Fork(
	ctx context.Context, id string, params ProfileForkParams,
) (*ProfileCreateResponse, error) {
	return post[ProfileCreateResponse](ctx, s.core, pathf("/profile/%s/fork", id), params)
}

// Get returns a profile.
func (s *ProfilesService) Get(ctx context.Context, id string) (*Profile, error) {
	return get[Profile](ctx, s.core, pathf("/profile/%s", id), nil)
}

// ProfileUpdateParams changes a profile.
type ProfileUpdateParams struct {
	// Name is the new name.
	Name *string `json:"name,omitzero"`
}

// Update renames a profile.
func (s *ProfilesService) Update(ctx context.Context, id string, params ProfileUpdateParams) (*Profile, error) {
	return put[Profile](ctx, s.core, pathf("/profile/%s", id), params)
}

// Delete removes a profile.
func (s *ProfilesService) Delete(ctx context.Context, id string) (*BasicResponse, error) {
	return del[BasicResponse](ctx, s.core, pathf("/profile/%s", id), nil)
}

type idsBody struct {
	IDs []string `json:"ids"`
}

// DeleteMany removes several profiles.
func (s *ProfilesService) DeleteMany(ctx context.Context, ids []string) (*BasicResponse, error) {
	if len(ids) == 0 {
		return nil, invalidRequest("at least one ID is required")
	}
	return del[BasicResponse](ctx, s.core, pathf("/profiles"), idsBody{ids})
}

// ProfileListParams filters ProfilesService.List.
type ProfileListParams struct {
	Name string `query:"name"`
	// Page starts at 1.
	Page  *int `query:"page"`
	Limit *int `query:"limit"`
}

// ProfileListResponse is one page of profiles.
type ProfileListResponse struct {
	response
	Profiles   []Profile `json:"profiles"`
	TotalCount int       `json:"totalCount"`
	Page       int       `json:"page"`
	PerPage    int       `json:"perPage"`
}

// List returns one page of profiles.
func (s *ProfilesService) List(ctx context.Context, params ProfileListParams) (*ProfileListResponse, error) {
	return get[ProfileListResponse](ctx, s.core, pathf("/profiles"), params)
}

// All iterates over every profile, fetching pages as needed.
func (s *ProfilesService) All(ctx context.Context, params ProfileListParams) iter.Seq2[Profile, error] {
	return eachPage(params.Page, func(page int) ([]Profile, int, int, error) {
		params.Page = &page
		result, err := s.List(ctx, params)
		if err != nil {
			return nil, 0, 0, err
		}
		return result.Profiles, result.TotalCount, result.PerPage, nil
	})
}
