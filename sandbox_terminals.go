package hyperbrowser

import (
	"context"
	"net/http"
	"sync"
	"time"
)

// SandboxTerminals runs interactive terminals.
type SandboxTerminals struct{ sandbox *Sandbox }

// SandboxTerminalCreateParams describes a new terminal.
type SandboxTerminalCreateParams struct {
	// Command is the program to run, such as "bash".
	Command string
	Args    []string
	// Dir is the working directory.
	Dir string
	Env map[string]string
	// UseShell runs Command through a shell. That is the default without Args.
	UseShell *bool
	Rows     int
	Cols     int
	// Timeout ends the terminal.
	Timeout time.Duration
	// RunAs is the user to run as, such as "root".
	RunAs string
}

// SandboxTerminalOutput is a piece of a terminal's output.
type SandboxTerminalOutput struct {
	Seq       int64     `json:"seq"`
	Data      []byte    `json:"data"`
	Timestamp Timestamp `json:"timestamp"`
}

// SandboxTerminalInfo describes a terminal.
type SandboxTerminalInfo struct {
	ID       string   `json:"id"`
	Command  string   `json:"command"`
	Args     []string `json:"args"`
	Dir      string   `json:"cwd"`
	PID      *int     `json:"pid"`
	Running  bool     `json:"running"`
	ExitCode *int     `json:"exitCode"`
	Error    string   `json:"error"`
	// TimedOut reports that the terminal ran into its Timeout.
	TimedOut   bool       `json:"timedOut"`
	Rows       int        `json:"rows"`
	Cols       int        `json:"cols"`
	StartedAt  Timestamp  `json:"startedAt"`
	FinishedAt *Timestamp `json:"finishedAt"`
	// Output is set when it was asked for.
	Output []SandboxTerminalOutput `json:"output"`
}

// SandboxTerminal is a terminal in a sandbox. Its methods are safe for
// concurrent use. To type into it and read its output, attach to it with the
// package github.com/hyperbrowserai/hyperbrowser-go/sandbox/terminal.
type SandboxTerminal struct {
	sandbox *Sandbox
	id      string

	mu   sync.Mutex
	info SandboxTerminalInfo
}

type terminalResponse struct {
	PTY SandboxTerminalInfo `json:"pty"`
}

// Create starts a terminal.
func (s *SandboxTerminals) Create(ctx context.Context, params SandboxTerminalCreateParams) (*SandboxTerminal, error) {
	type body struct {
		Command   string            `json:"command"`
		Args      []string          `json:"args,omitzero"`
		Dir       string            `json:"cwd,omitzero"`
		Env       map[string]string `json:"env,omitzero"`
		UseShell  *bool             `json:"useShell,omitzero"`
		Rows      int               `json:"rows,omitzero"`
		Cols      int               `json:"cols,omitzero"`
		TimeoutMs int64             `json:"timeoutMs,omitzero"`
		RunAs     string            `json:"runAs,omitzero"`
	}
	if params.Timeout < 0 {
		return nil, invalidRequest("Timeout must not be negative")
	}
	result, err := runtimeRequest[terminalResponse](ctx, s.sandbox, http.MethodPost, pathf("/sandbox/pty"), call{body: body{
		Command: params.Command, Args: params.Args, Dir: params.Dir, Env: params.Env, UseShell: params.UseShell,
		Rows: params.Rows, Cols: params.Cols, TimeoutMs: wholeMilliseconds(params.Timeout), RunAs: params.RunAs,
	}})
	if err != nil {
		return nil, err
	}
	return &SandboxTerminal{sandbox: s.sandbox, id: result.PTY.ID, info: result.PTY}, nil
}

// SandboxTerminalGetParams are options for reading a terminal's state.
type SandboxTerminalGetParams struct {
	// IncludeOutput also returns the output that the sandbox still has.
	IncludeOutput bool `query:"includeOutput"`
}

// Get returns a terminal by its ID.
func (s *SandboxTerminals) Get(
	ctx context.Context, id string, params SandboxTerminalGetParams,
) (*SandboxTerminal, error) {
	terminal := &SandboxTerminal{sandbox: s.sandbox, id: id}
	if _, err := terminal.Refresh(ctx, params); err != nil {
		return nil, err
	}
	return terminal, nil
}

// ID returns the terminal's ID.
func (t *SandboxTerminal) ID() string { return t.id }

// Info returns what is known about the terminal, without a request.
func (t *SandboxTerminal) Info() SandboxTerminalInfo {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.info
}

func (t *SandboxTerminal) update(result *terminalResponse, err error) (*SandboxTerminalInfo, error) {
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.info = result.PTY
	return &result.PTY, nil
}

// Refresh reads the terminal's current state and returns it.
func (t *SandboxTerminal) Refresh(ctx context.Context, params SandboxTerminalGetParams) (*SandboxTerminalInfo, error) {
	return t.update(runtimeRequest[terminalResponse](ctx, t.sandbox, http.MethodGet, pathf("/sandbox/pty/%s", t.id),
		call{query: params}))
}

// Wait waits for the terminal to end. Ending ctx stops waiting and leaves the
// terminal running.
func (t *SandboxTerminal) Wait(ctx context.Context, params SandboxTerminalGetParams) (*SandboxTerminalInfo, error) {
	return t.update(waitRuntime[terminalResponse](ctx, t.sandbox, pathf("/sandbox/pty/%s/wait", t.id),
		waitBody{IncludeOutput: params.IncludeOutput}))
}

// Signal sends a signal, such as "INT" or "TERM".
func (t *SandboxTerminal) Signal(ctx context.Context, signal string) (*SandboxTerminalInfo, error) {
	return t.update(runtimeRequest[terminalResponse](ctx, t.sandbox, http.MethodPost, pathf("/sandbox/pty/%s/kill", t.id),
		call{body: signalBody{signal}}))
}

// Kill ends the terminal and waits up to 5 seconds for that.
func (t *SandboxTerminal) Kill(ctx context.Context) (*SandboxTerminalInfo, error) {
	if _, err := t.Signal(ctx, ""); err != nil {
		return nil, err
	}
	return withKillWait(ctx, func(ctx context.Context) (*SandboxTerminalInfo, error) {
		return t.Wait(ctx, SandboxTerminalGetParams{})
	})
}

// Resize changes the terminal's size.
func (t *SandboxTerminal) Resize(ctx context.Context, rows, cols int) (*SandboxTerminalInfo, error) {
	type body struct {
		Rows int `json:"rows"`
		Cols int `json:"cols"`
	}
	return t.update(runtimeRequest[terminalResponse](ctx, t.sandbox, http.MethodPost,
		pathf("/sandbox/pty/%s/resize", t.id), call{body: body{rows, cols}}))
}

// RuntimeWebSocket prepares a connection to the terminal. It exists for the
// package sandbox/terminal; use that instead.
func (t *SandboxTerminal) RuntimeWebSocket(ctx context.Context, cursor *int64) (*RuntimeWebSocket, error) {
	return t.sandbox.webSocket(ctx, pathf("/sandbox/pty/%s/ws", t.id), cursor)
}
