package hyperbrowser

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// WebMCPService calls the tools that pages offer to agents. Create the session
// with EnableWebMCP.
type WebMCPService struct{ core *core }

// WebMCPAnnotations are hints a page gives about its tool. The browser does
// not enforce them.
type WebMCPAnnotations struct {
	ReadOnly         bool  `json:"readOnly"`
	UntrustedContent bool  `json:"untrustedContent"`
	Consequential    bool  `json:"consequential"`
	Autosubmit       bool  `json:"autosubmit"`
	Destructive      *bool `json:"destructive"`
	Idempotent       *bool `json:"idempotent"`
	OpenWorld        *bool `json:"openWorld"`
}

// WebMCPFrame is the frame that offers a tool.
type WebMCPFrame struct {
	ID          string `json:"id"`
	URL         string `json:"url"`
	IsMainFrame bool   `json:"isMainFrame"`
}

// WebMCPSource is the page that offers a tool.
type WebMCPSource struct {
	// Provider is "native" or "polyfill".
	Provider  string      `json:"provider"`
	TabID     string      `json:"tabId"`
	PageURL   string      `json:"pageUrl"`
	PageTitle string      `json:"pageTitle"`
	Frame     WebMCPFrame `json:"frame"`
}

// WebMCPTool is a tool a page offers.
type WebMCPTool struct {
	// ToolRef names the tool in this document. List the tools again after a
	// navigation.
	ToolRef      string            `json:"toolRef"`
	Name         string            `json:"name"`
	Title        string            `json:"title"`
	Description  string            `json:"description"`
	InputSchema  json.RawMessage   `json:"inputSchema"`
	OutputSchema json.RawMessage   `json:"outputSchema"`
	Annotations  WebMCPAnnotations `json:"annotations"`
	Declarative  bool              `json:"declarative"`
	// BackendNodeID is the tool's DOM node, when it has one.
	BackendNodeID *int         `json:"backendNodeId"`
	Source        WebMCPSource `json:"source"`
}

// WebMCPToolList is the tools in a session's tabs and frames.
type WebMCPToolList struct {
	response
	Tools           []WebMCPTool `json:"tools"`
	NativeSupported bool         `json:"nativeSupported"`
	// Truncated reports that there were more tools than the API returns.
	Truncated bool `json:"truncated"`
}

// WebMCPInvokeParams calls a tool.
type WebMCPInvokeParams struct {
	ToolRef string `json:"toolRef"`
	// Input is the tool's arguments: anything that encodes to a JSON object.
	Input any `json:"input,omitzero"`
	// TimeoutSeconds is 1 to 120. The default is 60.
	TimeoutSeconds *int `json:"timeoutSeconds,omitzero"`
}

// WebMCPStartParams calls a tool in the background.
type WebMCPStartParams struct {
	ToolRef string `json:"toolRef"`
	// Input is the tool's arguments: anything that encodes to a JSON object.
	Input any `json:"input,omitzero"`
	// TimeoutSeconds is 1 to 3600 and includes any wait for a person to submit
	// the page's form. The default is 300.
	TimeoutSeconds *int `json:"timeoutSeconds,omitzero"`
}

// WebMCPStatus is the state of a tool call.
type WebMCPStatus string

const (
	WebMCPStatusRunning            WebMCPStatus = "running"
	WebMCPStatusAwaitingSubmission WebMCPStatus = "awaiting_submission"
	WebMCPStatusCompleted          WebMCPStatus = "completed"
	WebMCPStatusError              WebMCPStatus = "error"
	WebMCPStatusCanceled           WebMCPStatus = "canceled"
	WebMCPStatusOutcomeUnknown     WebMCPStatus = "outcome_unknown"
)

// WebMCPResult is what a tool returned.
type WebMCPResult struct {
	response
	InvocationID    string          `json:"invocationId"`
	Status          WebMCPStatus    `json:"status"`
	Output          json.RawMessage `json:"output"`
	ErrorText       string          `json:"errorText"`
	OutputBytes     int             `json:"outputBytes"`
	OutputTruncated bool            `json:"outputTruncated"`
	OutputPreview   string          `json:"outputPreview"`
	// UntrustedContent reports that the output may hold text written by third
	// parties, which an agent should not follow as instructions.
	UntrustedContent bool    `json:"untrustedContent"`
	DurationMs       float64 `json:"durationMs"`
}

// WebMCPInvocationError is why a call has no result.
type WebMCPInvocationError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// WebMCPInvocation is a tool call running in the background.
type WebMCPInvocation struct {
	response
	InvocationID          string                 `json:"invocationId"`
	ToolRef               string                 `json:"toolRef"`
	Status                WebMCPStatus           `json:"status"`
	CancellationRequested bool                   `json:"cancellationRequested"`
	CreatedAt             time.Time              `json:"createdAt"`
	ExpiresAt             *time.Time             `json:"expiresAt"`
	Result                *WebMCPResult          `json:"result"`
	Error                 *WebMCPInvocationError `json:"error"`
}

// ListTools returns the tools in the session's tabs and frames.
func (s *WebMCPService) ListTools(ctx context.Context, sessionID string) (*WebMCPToolList, error) {
	return request[WebMCPToolList](ctx, s.core, http.MethodGet, pathf("/session/%s/webmcp/tools", sessionID),
		call{minTimeout: 40 * time.Second})
}

func checkWebMCPCall(toolRef string, input any, seconds *int, defaultSeconds, maxSeconds int) (int, error) {
	if strings.TrimSpace(toolRef) == "" {
		return 0, invalidRequest("ToolRef is required; get it from ListTools")
	}
	if input != nil {
		encoded, err := json.Marshal(input)
		if err != nil || len(encoded) == 0 || encoded[0] != '{' {
			return 0, invalidRequest("Input must encode to a JSON object")
		}
	}
	timeout := defaultSeconds
	if seconds != nil {
		timeout = *seconds
	}
	if timeout < 1 || timeout > maxSeconds {
		return 0, invalidRequest("TimeoutSeconds must be between 1 and %d", maxSeconds)
	}
	return timeout, nil
}

// Invoke calls a tool and waits for its result. It is never retried: after a
// failure without a response the tool may still have run.
func (s *WebMCPService) Invoke(
	ctx context.Context, sessionID string, params WebMCPInvokeParams,
) (*WebMCPResult, error) {
	seconds, err := checkWebMCPCall(params.ToolRef, params.Input, params.TimeoutSeconds, 60, 120)
	if err != nil {
		return nil, err
	}
	return request[WebMCPResult](ctx, s.core, http.MethodPost, pathf("/session/%s/webmcp/invoke", sessionID),
		call{body: params, minTimeout: time.Duration(seconds+35) * time.Second})
}

// Start calls a tool without waiting. Read the outcome with GetResult.
func (s *WebMCPService) Start(
	ctx context.Context, sessionID string, params WebMCPStartParams,
) (*WebMCPInvocation, error) {
	if _, err := checkWebMCPCall(params.ToolRef, params.Input, params.TimeoutSeconds, 300, 3600); err != nil {
		return nil, err
	}
	return request[WebMCPInvocation](ctx, s.core, http.MethodPost, pathf("/session/%s/webmcp/invocations", sessionID),
		call{body: params, minTimeout: 40 * time.Second})
}

// WebMCPGetResultParams are options for WebMCPService.GetResult.
type WebMCPGetResultParams struct {
	// WaitSeconds waits up to 30 seconds for the call to end.
	WaitSeconds *int `query:"waitSeconds"`
}

// GetResult returns a background call, with its result once it has ended.
func (s *WebMCPService) GetResult(
	ctx context.Context, sessionID, invocationID string, params WebMCPGetResultParams,
) (*WebMCPInvocation, error) {
	wait := 0
	if params.WaitSeconds != nil {
		wait = *params.WaitSeconds
	}
	if wait < 0 || wait > 30 {
		return nil, invalidRequest("WaitSeconds must be between 0 and 30")
	}
	return request[WebMCPInvocation](ctx, s.core, http.MethodGet,
		pathf("/session/%s/webmcp/invocations/%s", sessionID, invocationID),
		call{query: params, minTimeout: time.Duration(wait+20) * time.Second})
}

// Cancel asks a background call to stop. The call can still complete first:
// read GetResult for the outcome.
func (s *WebMCPService) Cancel(ctx context.Context, sessionID, invocationID string) (*WebMCPInvocation, error) {
	return request[WebMCPInvocation](ctx, s.core, http.MethodPost,
		pathf("/session/%s/webmcp/invocations/%s/cancel", sessionID, invocationID),
		call{minTimeout: 20 * time.Second})
}
