package hyperbrowser

import (
	"context"
	"encoding/json"
)

// ExtractService returns structured data from pages.
type ExtractService struct{ core *core }

// ExtractStartParams describes an extract job. Set Schema, Prompt or both.
type ExtractStartParams struct {
	// URLs are the pages to read. End one with /* to also follow its links.
	URLs []string `json:"urls"`
	// Schema is a JSON Schema for the result: a json.RawMessage, a map, or
	// anything else that encodes to one.
	Schema any    `json:"schema,omitzero"`
	Prompt string `json:"prompt,omitzero"`
	// SystemPrompt adds instructions for how to extract.
	SystemPrompt string `json:"systemPrompt,omitzero"`
	// MaxLinks bounds how many links are followed.
	MaxLinks *int `json:"maxLinks,omitzero"`
	// WaitFor is extra milliseconds to wait after each page loads.
	WaitFor        *int                 `json:"waitFor,omitzero"`
	SessionOptions *SessionCreateParams `json:"sessionOptions,omitzero"`
}

// ExtractMetadata is what an extract job used.
type ExtractMetadata struct {
	InputTokens     *int `json:"inputTokens"`
	OutputTokens    *int `json:"outputTokens"`
	NumPagesScraped *int `json:"numPagesScraped"`
}

// ExtractJob is an extract job and its result.
type ExtractJob struct {
	response
	JobID    string           `json:"jobId"`
	Status   JobStatus        `json:"status"`
	Metadata *ExtractMetadata `json:"metadata"`
	// Data is JSON in the shape of the schema. Decode it with json.Unmarshal.
	Data  json.RawMessage `json:"data"`
	Error string          `json:"error"`
}

// Start begins an extract job.
func (s *ExtractService) Start(ctx context.Context, params ExtractStartParams) (*JobStartResponse, error) {
	if params.Schema == nil && params.Prompt == "" {
		return nil, invalidRequest("Schema or Prompt is required")
	}
	return post[JobStartResponse](ctx, s.core, pathf("/extract"), params)
}

// GetStatus returns a job's status without its result.
func (s *ExtractService) GetStatus(ctx context.Context, jobID string) (*JobStatusResponse, error) {
	return get[JobStatusResponse](ctx, s.core, pathf("/extract/%s/status", jobID), nil)
}

// Get returns a job, with its result once it has completed.
func (s *ExtractService) Get(ctx context.Context, jobID string) (*ExtractJob, error) {
	return get[ExtractJob](ctx, s.core, pathf("/extract/%s", jobID), nil)
}

// StartAndWait extracts the data and returns the finished job. A job that ran
// and failed is returned with JobStatusFailed and no Go error.
func (s *ExtractService) StartAndWait(ctx context.Context, params ExtractStartParams) (*ExtractJob, error) {
	return startAndWait(ctx, s.core, "extract job", params, s.Start, s.GetStatus, s.Get)
}
