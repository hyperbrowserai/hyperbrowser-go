package hyperbrowser

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"iter"
	"path/filepath"
	"strings"
	"time"
)

// ExtensionsService stores Chrome extensions. Load them into a session with
// SessionCreateParams.ExtensionIDs.
type ExtensionsService struct{ core *core }

// Extension is a stored browser extension.
type Extension struct {
	response
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// ExtensionCreateParams is an unpacked extension in a .zip file. Set FilePath,
// or File and FileName.
type ExtensionCreateParams struct {
	// FilePath is a local .zip file.
	FilePath string
	// File is read to its end and not closed. When the context ends, the call
	// returns even if a Read is stuck, but a goroutine keeps waiting for it.
	File     io.Reader
	FileName string
	// Name is what the extension is listed as.
	Name string
}

// Create uploads an extension.
func (s *ExtensionsService) Create(ctx context.Context, params ExtensionCreateParams) (*Extension, error) {
	name := params.FileName
	if name == "" {
		name = params.FilePath
	}
	if name != "" && !strings.EqualFold(filepath.Ext(name), ".zip") {
		return nil, invalidRequest("an extension must be a .zip file")
	}
	file, err := openUpload(params.FilePath, params.File, params.FileName)
	if err != nil {
		return nil, err
	}
	defer file.close()
	file.contentType = "application/zip"
	var fields [][2]string
	if params.Name != "" {
		fields = append(fields, [2]string{"name", params.Name})
	}
	return postForm[Extension](ctx, s.core, pathf("/extensions/add"), file, fields)
}

// Get returns an extension.
func (s *ExtensionsService) Get(ctx context.Context, id string) (*Extension, error) {
	return get[Extension](ctx, s.core, pathf("/extensions/%s", id), nil)
}

// Delete removes an extension.
func (s *ExtensionsService) Delete(ctx context.Context, id string) (*BasicResponse, error) {
	return del[BasicResponse](ctx, s.core, pathf("/extensions/%s", id), nil)
}

// DeleteMany removes several extensions.
func (s *ExtensionsService) DeleteMany(ctx context.Context, ids []string) (*BasicResponse, error) {
	if len(ids) == 0 {
		return nil, invalidRequest("at least one ID is required")
	}
	return del[BasicResponse](ctx, s.core, pathf("/extensions"), idsBody{ids})
}

// ExtensionListParams filters ExtensionsService.List.
type ExtensionListParams struct {
	Name string `query:"name"`
	// Page starts at 1.
	Page *int `query:"page"`
	// Limit is at most 20.
	Limit *int `query:"limit"`
}

// ExtensionListResponse is one page of extensions.
type ExtensionListResponse struct {
	response
	Extensions []Extension `json:"extensions"`
	TotalCount int         `json:"totalCount"`
	Page       int         `json:"page"`
	PerPage    int         `json:"perPage"`
}

// UnmarshalJSON also accepts a bare array, which older API versions return.
func (r *ExtensionListResponse) UnmarshalJSON(data []byte) error {
	if trimmed := bytes.TrimSpace(data); len(trimmed) > 0 && trimmed[0] == '[' {
		if err := json.Unmarshal(data, &r.Extensions); err != nil {
			return err
		}
		r.TotalCount, r.Page, r.PerPage = len(r.Extensions), 1, len(r.Extensions)
		return nil
	}
	type plain ExtensionListResponse
	return json.Unmarshal(data, (*plain)(r))
}

// List returns one page of extensions.
func (s *ExtensionsService) List(ctx context.Context, params ExtensionListParams) (*ExtensionListResponse, error) {
	return get[ExtensionListResponse](ctx, s.core, pathf("/extensions/list"), params)
}

// All iterates over every extension, fetching pages as needed.
func (s *ExtensionsService) All(ctx context.Context, params ExtensionListParams) iter.Seq2[Extension, error] {
	return eachPage(params.Page, func(page int) ([]Extension, int, int, error) {
		params.Page = &page
		result, err := s.List(ctx, params)
		if err != nil {
			return nil, 0, 0, err
		}
		return result.Extensions, result.TotalCount, result.PerPage, nil
	})
}
