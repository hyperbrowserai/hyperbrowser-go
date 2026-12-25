package hyperbrowser

import (
	"context"
	"encoding/json"
	"iter"
	"time"
)

// AgentsService runs browser agents. Every agent has the same methods and its
// own start params.
type AgentsService struct {
	HyperAgent        *AgentTasksService[HyperAgentStartParams]
	BrowserUse        *AgentTasksService[BrowserUseStartParams]
	ClaudeComputerUse *AgentTasksService[ClaudeComputerUseStartParams]
	CUA               *AgentTasksService[CUAStartParams]
	GeminiComputerUse *AgentTasksService[GeminiComputerUseStartParams]
	GrokComputerUse   *AgentTasksService[GrokComputerUseStartParams]
	MetaComputerUse   *AgentTasksService[MetaComputerUseStartParams]
	JevComputerUse    *AgentTasksService[JevComputerUseStartParams]
}

func newAgentsService(c *core) *AgentsService {
	return &AgentsService{
		HyperAgent:        &AgentTasksService[HyperAgentStartParams]{c, "hyper-agent"},
		BrowserUse:        &AgentTasksService[BrowserUseStartParams]{c, "browser-use"},
		ClaudeComputerUse: &AgentTasksService[ClaudeComputerUseStartParams]{c, "claude-computer-use"},
		CUA:               &AgentTasksService[CUAStartParams]{c, "cua"},
		GeminiComputerUse: &AgentTasksService[GeminiComputerUseStartParams]{c, "gemini-computer-use"},
		GrokComputerUse:   &AgentTasksService[GrokComputerUseStartParams]{c, "grok-computer-use"},
		MetaComputerUse:   &AgentTasksService[MetaComputerUseStartParams]{c, "meta-computer-use"},
		JevComputerUse:    &AgentTasksService[JevComputerUseStartParams]{c, "jev"},
	}
}

// AgentTasksService runs the tasks of one agent. Params is that agent's start
// params.
type AgentTasksService[Params any] struct {
	core *core
	name string
}

// AgentTaskStartResponse identifies a started task.
type AgentTaskStartResponse struct {
	response
	JobID string `json:"jobId"`
	// LiveURL shows the browser as the agent works.
	LiveURL string `json:"liveUrl"`
}

// AgentTaskMetadata is what a task used. Amounts the agent does not report are
// nil.
type AgentTaskMetadata struct {
	InputTokens           *int `json:"inputTokens"`
	OutputTokens          *int `json:"outputTokens"`
	NumTaskStepsCompleted *int `json:"numTaskStepsCompleted"`
}

// AgentTaskData is what a task did.
type AgentTaskData struct {
	// Steps are in each agent's own format, which can change with its version.
	Steps []json.RawMessage `json:"steps"`
	// FinalResult is the agent's answer, empty until it has one.
	FinalResult string `json:"finalResult"`
}

// AgentTask is a task and its result so far.
type AgentTask struct {
	response
	JobID    string             `json:"jobId"`
	Status   JobStatus          `json:"status"`
	Metadata *AgentTaskMetadata `json:"metadata"`
	Data     *AgentTaskData     `json:"data"`
	Error    string             `json:"error"`
	LiveURL  string             `json:"liveUrl"`
}

// Start begins a task.
func (s *AgentTasksService[Params]) Start(ctx context.Context, params Params) (*AgentTaskStartResponse, error) {
	return post[AgentTaskStartResponse](ctx, s.core, pathf("/task/%s", s.name), params)
}

// GetStatus returns a task's status without its steps.
func (s *AgentTasksService[Params]) GetStatus(ctx context.Context, jobID string) (*JobStatusResponse, error) {
	return get[JobStatusResponse](ctx, s.core, pathf("/task/%s/%s/status", s.name, jobID), nil)
}

// Get returns a task with its steps and result.
func (s *AgentTasksService[Params]) Get(ctx context.Context, jobID string) (*AgentTask, error) {
	return get[AgentTask](ctx, s.core, pathf("/task/%s/%s", s.name, jobID), nil)
}

// Stop ends a running task.
func (s *AgentTasksService[Params]) Stop(ctx context.Context, jobID string) (*BasicResponse, error) {
	return put[BasicResponse](ctx, s.core, pathf("/task/%s/%s/stop", s.name, jobID), nil)
}

// StartAndWait runs a task and returns it once it has ended. A task that ran
// and failed, or was stopped, is returned with that Status and no Go error.
// Ending ctx stops the wait and leaves the task running.
func (s *AgentTasksService[Params]) StartAndWait(ctx context.Context, params Params) (*AgentTask, error) {
	start := func(ctx context.Context, params Params) (*JobStartResponse, error) {
		task, err := s.Start(ctx, params)
		if err != nil {
			return nil, err
		}
		return &JobStartResponse{JobID: task.JobID}, nil
	}
	return startAndWait(ctx, s.core, s.name+" task", params, start, s.GetStatus, s.Get)
}

// AgentTaskListParams filters AgentTasksService.List.
type AgentTaskListParams struct {
	// Task matches text in the task's instructions.
	Task string `query:"task"`
	// Page starts at 1.
	Page *int `query:"page"`
	// Limit is at most 20.
	Limit *int `query:"limit"`
}

// AgentTaskSummary is a task in a list.
type AgentTaskSummary struct {
	ID        string    `json:"id"`
	Status    JobStatus `json:"status"`
	Task      string    `json:"task"`
	CreatedAt time.Time `json:"createdAt"`
}

// AgentTaskListResponse is one page of tasks.
type AgentTaskListResponse struct {
	response
	Tasks      []AgentTaskSummary `json:"tasks"`
	TotalCount int                `json:"totalCount"`
	Page       int                `json:"page"`
	PerPage    int                `json:"perPage"`
}

// List returns one page of the agent's tasks.
func (s *AgentTasksService[Params]) List(
	ctx context.Context, params AgentTaskListParams,
) (*AgentTaskListResponse, error) {
	return get[AgentTaskListResponse](ctx, s.core, pathf("/task/%s", s.name), params)
}

// All iterates over every task of the agent, fetching pages as needed.
func (s *AgentTasksService[Params]) All(
	ctx context.Context, params AgentTaskListParams,
) iter.Seq2[AgentTaskSummary, error] {
	return eachPage(params.Page, func(page int) ([]AgentTaskSummary, int, int, error) {
		params.Page = &page
		result, err := s.List(ctx, params)
		if err != nil {
			return nil, 0, 0, err
		}
		return result.Tasks, result.TotalCount, result.PerPage, nil
	})
}

// AgentAPIKeys are your own keys for the model providers. Set
// UseCustomAPIKeys along with the ones the agent's model needs.
type AgentAPIKeys struct {
	OpenAI    string `json:"openai,omitzero"`
	Anthropic string `json:"anthropic,omitzero"`
	Google    string `json:"google,omitzero"`
	Meta      string `json:"meta,omitzero"`
	XAI       string `json:"xai,omitzero"`
	Jev       string `json:"jev,omitzero"`
}

// AgentBaseURLs send model requests to a compatible endpoint of your own. They
// need UseCustomAPIKeys.
type AgentBaseURLs struct {
	OpenAI    string `json:"openai,omitzero"`
	Anthropic string `json:"anthropic,omitzero"`
}

// ReasoningEffort is how much a model thinks. Models differ in which values
// they accept.
type ReasoningEffort string

const (
	ReasoningEffortNone    ReasoningEffort = "none"
	ReasoningEffortMinimal ReasoningEffort = "minimal"
	ReasoningEffortLow     ReasoningEffort = "low"
	ReasoningEffortMedium  ReasoningEffort = "medium"
	ReasoningEffortHigh    ReasoningEffort = "high"
	ReasoningEffortXHigh   ReasoningEffort = "xhigh"
	ReasoningEffortMax     ReasoningEffort = "max"
)

// HyperAgentVersion is a HyperAgent release.
type HyperAgentVersion string

const (
	HyperAgentVersion0_8_0 HyperAgentVersion = "0.8.0"
	HyperAgentVersion1_1_0 HyperAgentVersion = "1.1.0"
)

// HyperAgentStartParams describes a HyperAgent task.
type HyperAgentStartParams struct {
	Task    string            `json:"task"`
	Version HyperAgentVersion `json:"version,omitzero"`
	// LLM is a model name. The API reference lists them for each agent.
	LLM string `json:"llm,omitzero"`
	// SessionID runs the task in an existing session.
	SessionID string `json:"sessionId,omitzero"`
	MaxSteps  *int   `json:"maxSteps,omitzero"`
	// EnableVisualMode lets the agent act on what is on screen as well as on
	// the page's elements.
	EnableVisualMode *bool                `json:"enableVisualMode,omitzero"`
	KeepBrowserOpen  *bool                `json:"keepBrowserOpen,omitzero"`
	SessionOptions   *SessionCreateParams `json:"sessionOptions,omitzero"`
	UseCustomAPIKeys *bool                `json:"useCustomApiKeys,omitzero"`
	APIKeys          *AgentAPIKeys        `json:"apiKeys,omitzero"`
}

// BrowserUseVersion is a Browser Use release.
type BrowserUseVersion string

const (
	BrowserUseVersion0_1_40 BrowserUseVersion = "0.1.40"
	BrowserUseVersion0_7_10 BrowserUseVersion = "0.7.10"
	BrowserUseVersionLatest BrowserUseVersion = "latest"
)

// BrowserUseStartParams describes a Browser Use task.
type BrowserUseStartParams struct {
	Task    string            `json:"task"`
	Version BrowserUseVersion `json:"version,omitzero"`
	// LLM is a model name. The API reference lists them for each agent.
	LLM string `json:"llm,omitzero"`
	// PlannerLLM and PageExtractionLLM default to LLM.
	PlannerLLM        string `json:"plannerLlm,omitzero"`
	PageExtractionLLM string `json:"pageExtractionLlm,omitzero"`
	// SessionID runs the task in an existing session.
	SessionID           string `json:"sessionId,omitzero"`
	ValidateOutput      *bool  `json:"validateOutput,omitzero"`
	UseVision           *bool  `json:"useVision,omitzero"`
	UseVisionForPlanner *bool  `json:"useVisionForPlanner,omitzero"`
	MaxActionsPerStep   *int   `json:"maxActionsPerStep,omitzero"`
	MaxInputTokens      *int   `json:"maxInputTokens,omitzero"`
	PlannerInterval     *int   `json:"plannerInterval,omitzero"`
	MaxSteps            *int   `json:"maxSteps,omitzero"`
	MaxFailures         *int   `json:"maxFailures,omitzero"`
	// InitialActions run before the agent starts: each maps an action's name
	// to its arguments.
	InitialActions []map[string]map[string]any `json:"initialActions,omitzero"`
	// SensitiveData maps placeholders to values the model never sees.
	SensitiveData  map[string]string `json:"sensitiveData,omitzero"`
	MessageContext string            `json:"messageContext,omitzero"`
	// OutputModelSchema is a JSON Schema for the final result.
	OutputModelSchema any                  `json:"outputModelSchema,omitzero"`
	KeepBrowserOpen   *bool                `json:"keepBrowserOpen,omitzero"`
	SessionOptions    *SessionCreateParams `json:"sessionOptions,omitzero"`
	UseCustomAPIKeys  *bool                `json:"useCustomApiKeys,omitzero"`
	APIKeys           *AgentAPIKeys        `json:"apiKeys,omitzero"`
	BaseURLs          *AgentBaseURLs       `json:"baseUrls,omitzero"`
}

// ClaudeComputerUseStartParams describes a Claude computer use task.
type ClaudeComputerUseStartParams struct {
	Task string `json:"task"`
	// LLM is a model name. The API reference lists them for each agent.
	LLM string `json:"llm,omitzero"`
	// ReasoningEffort is low, medium, high, xhigh or max.
	ReasoningEffort ReasoningEffort `json:"reasoningEffort,omitzero"`
	// SessionID runs the task in an existing session.
	SessionID        string               `json:"sessionId,omitzero"`
	MaxFailures      *int                 `json:"maxFailures,omitzero"`
	MaxSteps         *int                 `json:"maxSteps,omitzero"`
	KeepBrowserOpen  *bool                `json:"keepBrowserOpen,omitzero"`
	SessionOptions   *SessionCreateParams `json:"sessionOptions,omitzero"`
	UseCustomAPIKeys *bool                `json:"useCustomApiKeys,omitzero"`
	APIKeys          *AgentAPIKeys        `json:"apiKeys,omitzero"`
	BaseURLs         *AgentBaseURLs       `json:"baseUrls,omitzero"`
	// UseComputerAction acts on the whole desktop instead of the page.
	UseComputerAction *bool `json:"useComputerAction,omitzero"`
}

// CUAStartParams describes an OpenAI computer use task.
type CUAStartParams struct {
	Task string `json:"task"`
	// LLM is a model name. The API reference lists them for each agent.
	LLM string `json:"llm,omitzero"`
	// ReasoningEffort is none, low, medium, high, xhigh or max.
	ReasoningEffort ReasoningEffort `json:"reasoningEffort,omitzero"`
	// SessionID runs the task in an existing session.
	SessionID        string               `json:"sessionId,omitzero"`
	MaxFailures      *int                 `json:"maxFailures,omitzero"`
	MaxSteps         *int                 `json:"maxSteps,omitzero"`
	KeepBrowserOpen  *bool                `json:"keepBrowserOpen,omitzero"`
	SessionOptions   *SessionCreateParams `json:"sessionOptions,omitzero"`
	UseCustomAPIKeys *bool                `json:"useCustomApiKeys,omitzero"`
	APIKeys          *AgentAPIKeys        `json:"apiKeys,omitzero"`
	BaseURLs         *AgentBaseURLs       `json:"baseUrls,omitzero"`
	// UseComputerAction acts on the whole desktop instead of the page.
	UseComputerAction *bool `json:"useComputerAction,omitzero"`
}

// GeminiComputerUseStartParams describes a Gemini computer use task.
type GeminiComputerUseStartParams struct {
	Task string `json:"task"`
	// LLM is a model name. The API reference lists them for each agent.
	LLM string `json:"llm,omitzero"`
	// ReasoningEffort is minimal, low, medium, high or xhigh.
	ReasoningEffort ReasoningEffort `json:"reasoningEffort,omitzero"`
	// SessionID runs the task in an existing session.
	SessionID        string               `json:"sessionId,omitzero"`
	MaxFailures      *int                 `json:"maxFailures,omitzero"`
	MaxSteps         *int                 `json:"maxSteps,omitzero"`
	KeepBrowserOpen  *bool                `json:"keepBrowserOpen,omitzero"`
	SessionOptions   *SessionCreateParams `json:"sessionOptions,omitzero"`
	UseCustomAPIKeys *bool                `json:"useCustomApiKeys,omitzero"`
	APIKeys          *AgentAPIKeys        `json:"apiKeys,omitzero"`
	// UseComputerAction acts on the whole desktop instead of the page.
	UseComputerAction *bool `json:"useComputerAction,omitzero"`
}

// GrokComputerUseStartParams describes a Grok computer use task.
type GrokComputerUseStartParams struct {
	Task string `json:"task"`
	// LLM is a model name. The API reference lists them for each agent.
	LLM string `json:"llm,omitzero"`
	// ReasoningEffort is low, medium, high or xhigh.
	ReasoningEffort ReasoningEffort `json:"reasoningEffort,omitzero"`
	// SessionID runs the task in an existing session.
	SessionID        string               `json:"sessionId,omitzero"`
	MaxFailures      *int                 `json:"maxFailures,omitzero"`
	MaxSteps         *int                 `json:"maxSteps,omitzero"`
	KeepBrowserOpen  *bool                `json:"keepBrowserOpen,omitzero"`
	SessionOptions   *SessionCreateParams `json:"sessionOptions,omitzero"`
	UseCustomAPIKeys *bool                `json:"useCustomApiKeys,omitzero"`
	APIKeys          *AgentAPIKeys        `json:"apiKeys,omitzero"`
	// UseComputerAction acts on the whole desktop instead of the page.
	UseComputerAction *bool `json:"useComputerAction,omitzero"`
}

// MetaComputerUseStartParams describes a Meta computer use task.
type MetaComputerUseStartParams struct {
	Task string `json:"task"`
	// LLM is a model name. The API reference lists them for each agent.
	LLM string `json:"llm,omitzero"`
	// ReasoningEffort is minimal, low, medium, high, xhigh or max.
	ReasoningEffort ReasoningEffort `json:"reasoningEffort,omitzero"`
	// SessionID runs the task in an existing session.
	SessionID        string               `json:"sessionId,omitzero"`
	MaxFailures      *int                 `json:"maxFailures,omitzero"`
	MaxSteps         *int                 `json:"maxSteps,omitzero"`
	KeepBrowserOpen  *bool                `json:"keepBrowserOpen,omitzero"`
	SessionOptions   *SessionCreateParams `json:"sessionOptions,omitzero"`
	UseCustomAPIKeys *bool                `json:"useCustomApiKeys,omitzero"`
	APIKeys          *AgentAPIKeys        `json:"apiKeys,omitzero"`
	// UseComputerAction acts on the whole desktop instead of the page.
	UseComputerAction *bool `json:"useComputerAction,omitzero"`
}

// JevComputerUseStartParams describes a Jev computer use task.
type JevComputerUseStartParams struct {
	Task string `json:"task"`
	// LLM is a model name. The API reference lists them for each agent.
	LLM string `json:"llm,omitzero"`
	// TextLLM is the model for steps that only need text.
	TextLLM string `json:"textLlm,omitzero"`
	// StartURL is the page to open first.
	StartURL string `json:"startUrl,omitzero"`
	// SessionID runs the task in an existing session.
	SessionID        string               `json:"sessionId,omitzero"`
	MaxFailures      *int                 `json:"maxFailures,omitzero"`
	MaxSteps         *int                 `json:"maxSteps,omitzero"`
	KeepBrowserOpen  *bool                `json:"keepBrowserOpen,omitzero"`
	SessionOptions   *SessionCreateParams `json:"sessionOptions,omitzero"`
	UseCustomAPIKeys *bool                `json:"useCustomApiKeys,omitzero"`
	APIKeys          *AgentAPIKeys        `json:"apiKeys,omitzero"`
}
