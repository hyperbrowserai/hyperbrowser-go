package hyperbrowser

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"math"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/hyperbrowserai/hyperbrowser-go/internal/sse"
)

const (
	// waitChunk is how long one request waits for a process or terminal to end.
	waitChunk = 20 * time.Second
	// killWait is how long Kill waits for the end.
	killWait = 5 * time.Second
	// defaultMaxOutputBytes is how much output Exec collects.
	defaultMaxOutputBytes = 64 << 20
	// maxSecretProcessTimeout is the API's limit for a command with secrets.
	maxSecretProcessTimeout = 24 * time.Hour
)

// SandboxProcesses runs commands in a sandbox.
type SandboxProcesses struct{ sandbox *Sandbox }

// SandboxProcessStatus is the state of a process.
type SandboxProcessStatus string

const (
	SandboxProcessStatusQueued  SandboxProcessStatus = "queued"
	SandboxProcessStatusRunning SandboxProcessStatus = "running"
	// SandboxProcessStatusExited means it ended with exit code 0.
	SandboxProcessStatusExited SandboxProcessStatus = "exited"
	// SandboxProcessStatusFailed means it ended with another exit code.
	SandboxProcessStatusFailed   SandboxProcessStatus = "failed"
	SandboxProcessStatusKilled   SandboxProcessStatus = "killed"
	SandboxProcessStatusTimedOut SandboxProcessStatus = "timed_out"
)

// SandboxExecParams describes a command.
type SandboxExecParams struct {
	// Command is a shell command line. ShellCommand quotes arguments.
	Command string
	// Dir is the working directory.
	Dir string
	Env map[string]string
	// Timeout ends the command. Zero means no limit of its own. A command with
	// secrets can run for at most 24 hours.
	Timeout time.Duration
	// RunAs is the user to run as, such as "root".
	RunAs string
	// MaxOutputBytes is how much output Exec collects before it fails with the
	// code "output_limit_exceeded". It defaults to 64 MiB. It does not apply to
	// a command with secrets, whose output the sandbox limits.
	MaxOutputBytes int

	// Secrets, Vault and OnePassword set environment variables of this command
	// only, from stored secrets. Anything that runs as the same user in the
	// sandbox can read them. Secrets wins over Vault when both set a variable;
	// Env cannot set one that they set.
	Secrets     map[string]SecretReference
	Vault       *VaultReference
	OnePassword *OnePasswordSource
}

func (p *SandboxExecParams) deliversSecrets() bool {
	return len(p.Secrets) > 0 || p.Vault != nil || p.OnePassword != nil
}

type processStartBody struct {
	Command     string                     `json:"command"`
	Dir         string                     `json:"cwd,omitzero"`
	Env         map[string]string          `json:"env,omitzero"`
	TimeoutMs   int64                      `json:"timeoutMs,omitzero"`
	RunAs       string                     `json:"runAs,omitzero"`
	Secrets     map[string]SecretReference `json:"secrets,omitzero"`
	Vault       *VaultReference            `json:"vault,omitzero"`
	OnePassword *OnePasswordSource         `json:"onePassword,omitzero"`
}

func (p *SandboxExecParams) body() (processStartBody, error) {
	body := processStartBody{
		Command:     p.Command,
		Dir:         p.Dir,
		Env:         p.Env,
		RunAs:       p.RunAs,
		Vault:       p.Vault,
		OnePassword: p.OnePassword,
	}
	if len(p.Secrets) > 0 {
		body.Secrets = p.Secrets
	}
	switch {
	case strings.TrimSpace(p.Command) == "":
		return body, invalidRequest("Command is required")
	case p.Timeout < 0:
		return body, invalidRequest("Timeout must not be negative")
	case p.MaxOutputBytes < 0:
		return body, invalidRequest("MaxOutputBytes must not be negative")
	case p.deliversSecrets() && p.Timeout > maxSecretProcessTimeout:
		return body, invalidRequest("a command with secrets can run for at most %v", maxSecretProcessTimeout)
	}
	body.TimeoutMs = wholeMilliseconds(p.Timeout)
	if err := checkSecretSources(p.Secrets, p.Vault, p.OnePassword); err != nil {
		return body, err
	}
	return body, checkEnvOverlap(p.Env, p.Secrets)
}

// wholeMilliseconds rounds up, because 0 means no limit.
func wholeMilliseconds(d time.Duration) int64 {
	return int64(math.Ceil(float64(d) / float64(time.Millisecond)))
}

var shellSafe = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// ShellCommand joins a program and its arguments into a command line, quoting
// them so that the shell passes them on unchanged.
func ShellCommand(program string, args ...string) string {
	quoted := make([]string, 0, len(args)+1)
	for _, word := range append([]string{program}, args...) {
		if !shellSafe.MatchString(word) {
			word = "'" + strings.ReplaceAll(word, "'", `'"'"'`) + "'"
		}
		quoted = append(quoted, word)
	}
	return strings.Join(quoted, " ")
}

// SandboxProcessInfo describes a process.
type SandboxProcessInfo struct {
	ID          string               `json:"id"`
	Status      SandboxProcessStatus `json:"status"`
	Command     string               `json:"command"`
	Args        []string             `json:"args"`
	Dir         string               `json:"cwd"`
	PID         *int                 `json:"pid"`
	ExitCode    *int                 `json:"exit_code"`
	StartedAt   Timestamp            `json:"started_at"`
	CompletedAt *Timestamp           `json:"completed_at"`
}

// SandboxProcessResult is how a command ended.
type SandboxProcessResult struct {
	ID       string               `json:"id"`
	Status   SandboxProcessStatus `json:"status"`
	ExitCode *int                 `json:"exit_code"`
	// Stdout and Stderr hold the bytes that the command wrote, which need not
	// be valid UTF-8.
	Stdout      string     `json:"stdout"`
	Stderr      string     `json:"stderr"`
	StartedAt   Timestamp  `json:"started_at"`
	CompletedAt *Timestamp `json:"completed_at"`
	// Error says why the command could not run or was ended.
	Error string `json:"error"`
	// OutputTruncated reports that the sandbox no longer had all of the output.
	OutputTruncated bool   `json:"output_truncated"`
	LastSeq         *int64 `json:"last_seq"`
}

// Success reports whether the command ended with exit code 0.
func (r *SandboxProcessResult) Success() bool {
	return r.Status == SandboxProcessStatusExited && r.ExitCode != nil && *r.ExitCode == 0
}

// SandboxProcessEventType is the kind of a SandboxProcessEvent.
type SandboxProcessEventType string

const (
	SandboxProcessEventTypeStdout SandboxProcessEventType = "stdout"
	SandboxProcessEventTypeStderr SandboxProcessEventType = "stderr"
	// SandboxProcessEventTypeSystem is a message from the sandbox itself. It
	// is part of the result's Stderr.
	SandboxProcessEventTypeSystem SandboxProcessEventType = "system"
	// SandboxProcessEventTypeExit is the last event.
	SandboxProcessEventTypeExit SandboxProcessEventType = "exit"
)

// SandboxProcessEvent is a piece of output, or the end of the process.
type SandboxProcessEvent struct {
	Type SandboxProcessEventType
	// Seq numbers output from 1.
	Seq int64
	// Data is output. A piece can end in the middle of a character.
	Data      string
	Timestamp Timestamp
	// Result is set for SandboxProcessEventTypeExit.
	Result *SandboxProcessResult
}

// SandboxProcess is a command that was started. Its methods are safe for
// concurrent use.
type SandboxProcess struct {
	// Secrets is what the command received from stored secrets.
	Secrets []SecretBinding

	sandbox *Sandbox
	mu      sync.Mutex
	info    SandboxProcessInfo
}

// Exec runs a command and returns its result with all of its output. A command
// that fails is not a Go error: check the result's ExitCode or Success.
//
// Ending ctx or reaching params.MaxOutputBytes leaves the command running, so
// set params.Timeout to end the command itself.
func (s *SandboxProcesses) Exec(ctx context.Context, params SandboxExecParams) (*SandboxProcessResult, error) {
	body, err := params.body()
	if err != nil {
		return nil, err
	}
	if params.deliversSecrets() {
		return s.execWithSecrets(ctx, body)
	}
	stream, err := s.sandbox.runtimeOpen(ctx, http.MethodPost, pathf("/sandbox/processes"), call{body: body},
		"text/event-stream", streamIdleTimeout)
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	var stdout, stderr strings.Builder
	limit := cmp.Or(params.MaxOutputBytes, defaultMaxOutputBytes)
	id, lastSeq := "", int64(0)
	for event, err := range processEvents(stream, &id, &lastSeq) {
		if err != nil {
			return nil, err
		}
		if stdout.Len()+stderr.Len()+len(event.Data) > limit {
			failure := outputError(id, event.Seq-1, fmt.Sprintf("the command wrote more than MaxOutputBytes (%d)", limit))
			failure.Code = "output_limit_exceeded"
			return nil, failure
		}
		switch event.Type {
		case SandboxProcessEventTypeStdout:
			stdout.WriteString(event.Data)
		case SandboxProcessEventTypeExit:
			result := event.Result
			if result.OutputTruncated || result.LastSeq == nil || *result.LastSeq != lastSeq {
				return nil, outputError(result.ID, lastSeq, "the sandbox did not send all of the command's output")
			}
			result.Stdout, result.Stderr = stdout.String(), stderr.String()
			return result, nil
		default:
			stderr.WriteString(event.Data)
		}
	}
	return nil, ctx.Err() // Not reached: the last event is an exit or an error.
}

func (s *SandboxProcesses) execWithSecrets(ctx context.Context, body processStartBody) (*SandboxProcessResult, error) {
	process, err := s.startWithSecrets(ctx, body)
	if err != nil {
		return nil, err
	}
	err = process.CloseStdin(ctx)
	var apiErr *Error
	// 409 means the command already ended.
	if err == nil || errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict {
		var result *SandboxProcessResult
		if result, err = process.Wait(ctx); err == nil {
			return result, nil
		}
	}
	// Running it again would start a second process with the secrets.
	failure := &Error{
		Code: "secret_process_failed", Service: ServiceRuntime, Err: err,
		Message: "process " + process.ID() + " started, but waiting for its result failed: " + err.Error(),
	}
	failure.Details, _ = json.Marshal(map[string]string{"sandboxId": s.sandbox.ID(), "processId": process.ID()})
	return nil, failure
}

// Start starts a command and returns while it runs. The sandbox keeps the last
// few MiB of its output for Wait and Stream.
func (s *SandboxProcesses) Start(ctx context.Context, params SandboxExecParams) (*SandboxProcess, error) {
	body, err := params.body()
	if err != nil {
		return nil, err
	}
	if params.deliversSecrets() {
		return s.startWithSecrets(ctx, body)
	}
	result, err := runtimeRequest[processResponse](ctx, s.sandbox, http.MethodPost, pathf("/sandbox/processes"), call{body: body})
	if err != nil {
		return nil, err
	}
	return &SandboxProcess{sandbox: s.sandbox, info: result.Process}, nil
}

// processEvents reads the output of a process until it ends. It sets id when
// the stream names the process. lastSeq is the number of the last piece that was
// read, or -1 to accept any first piece.
func processEvents(stream io.Reader, id *string, lastSeq *int64) iter.Seq2[SandboxProcessEvent, error] {
	events := sse.NewReader(stream)
	return func(yield func(SandboxProcessEvent, error) bool) {
		fail := func(message string) { yield(SandboxProcessEvent{}, outputError(*id, *lastSeq, message)) }
		for {
			raw, err := events.Next()
			if errors.Is(err, io.EOF) {
				fail("the output ended before the command did")
				return
			}
			if err != nil {
				yield(SandboxProcessEvent{}, err)
				return
			}
			switch raw.Name {
			case "started":
				var info SandboxProcessInfo
				_ = json.Unmarshal(raw.Data, &info)
				*id = info.ID
			case "output":
				event, err := decodeOutput(raw.Data)
				if err != nil {
					fail("the sandbox sent malformed output: " + err.Error())
					return
				}
				if *lastSeq >= 0 && event.Seq != *lastSeq+1 {
					fail("some of the command's output is missing")
					return
				}
				*lastSeq = event.Seq
				if !yield(event, nil) {
					return
				}
			case "done":
				var result *SandboxProcessResult
				if json.Unmarshal(raw.Data, &result) != nil || result == nil {
					fail("the sandbox sent a malformed result")
					return
				}
				yield(SandboxProcessEvent{Type: SandboxProcessEventTypeExit, Result: result}, nil)
				return
			case "error":
				var payload struct{ Error, Code string }
				_ = json.Unmarshal(raw.Data, &payload)
				failure := outputError(*id, *lastSeq, cmp.Or(payload.Error, "the output stream failed"))
				failure.Code = cmp.Or(payload.Code, failure.Code)
				yield(SandboxProcessEvent{}, failure)
				return
			}
		}
	}
}

func decodeOutput(data []byte) (SandboxProcessEvent, error) {
	var raw struct {
		Seq       int64                   `json:"seq"`
		Stream    SandboxProcessEventType `json:"stream"`
		Data      string                  `json:"data"`
		Encoding  string                  `json:"encoding"`
		Timestamp Timestamp               `json:"timestamp"`
	}
	err := json.Unmarshal(data, &raw)
	if err == nil && raw.Encoding == "base64" {
		var decoded []byte
		decoded, err = base64.StdEncoding.DecodeString(raw.Data)
		raw.Data = string(decoded)
	}
	switch raw.Stream {
	case SandboxProcessEventTypeStdout, SandboxProcessEventTypeStderr, SandboxProcessEventTypeSystem:
	default:
		err = cmp.Or(err, errors.New("unknown stream"))
	}
	return SandboxProcessEvent{Type: raw.Stream, Seq: raw.Seq, Data: raw.Data, Timestamp: raw.Timestamp}, err
}

func outputError(processID string, lastSeq int64, message string) *Error {
	details, _ := json.Marshal(map[string]any{"process_id": processID, "last_seq": max(lastSeq, 0)})
	return &Error{Code: "incomplete_output", Service: ServiceRuntime, Message: message, Details: details}
}

// startWithSecrets starts a command through the API, which can read the
// secrets.
func (s *SandboxProcesses) startWithSecrets(ctx context.Context, body processStartBody) (*SandboxProcess, error) {
	type started struct {
		Process *SandboxProcessInfo `json:"process"`
		Secrets []SecretBinding     `json:"secrets"`
	}
	sandboxID := s.sandbox.ID()
	result, err := post[started](ctx, s.sandbox.core, pathf("/sandbox/%s/processes", sandboxID), body)
	if err == nil && (result.Process == nil || strings.TrimSpace(result.Process.ID) == "") {
		err = errors.New("the API returned no process ID")
	}
	if err != nil {
		var apiErr *Error
		unconfirmed := errors.As(err, &apiErr) && apiErr.Code == "SECRET_PROCESS_OUTCOME_UNKNOWN"
		if unconfirmed || mayHaveArrived(err) {
			return nil, outcomeUnknown(err, sandboxID,
				"the command may be running, so check the sandbox's processes before trying again")
		}
		return nil, err
	}
	return &SandboxProcess{Secrets: result.Secrets, sandbox: s.sandbox, info: *result.Process}, nil
}

type processResponse struct {
	Process SandboxProcessInfo `json:"process"`
}

// Get returns a process by its ID.
func (s *SandboxProcesses) Get(ctx context.Context, id string) (*SandboxProcess, error) {
	result, err := runtimeRequest[processResponse](ctx, s.sandbox, http.MethodGet, pathf("/sandbox/processes/%s", id), call{})
	if err != nil {
		return nil, err
	}
	return &SandboxProcess{sandbox: s.sandbox, info: result.Process}, nil
}

// SandboxProcessListParams filters SandboxProcesses.List.
type SandboxProcessListParams struct {
	Statuses []SandboxProcessStatus
	Limit    *int
	// Cursor is the NextCursor of the page before.
	Cursor        string
	CreatedAfter  *Timestamp
	CreatedBefore *Timestamp
}

type processListQuery struct {
	Status        string     `query:"status"`
	Limit         *int       `query:"limit"`
	Cursor        string     `query:"cursor"`
	CreatedAfter  *Timestamp `query:"created_after"`
	CreatedBefore *Timestamp `query:"created_before"`
}

// SandboxProcessListResponse is one page of processes.
type SandboxProcessListResponse struct {
	response
	Processes []SandboxProcessInfo `json:"data"`
	// NextCursor is empty on the last page.
	NextCursor string `json:"next_cursor"`
}

// List returns one page of the sandbox's processes. Get turns one into a
// SandboxProcess.
func (s *SandboxProcesses) List(
	ctx context.Context, params SandboxProcessListParams,
) (*SandboxProcessListResponse, error) {
	statuses := make([]string, len(params.Statuses))
	for i, status := range params.Statuses {
		statuses[i] = string(status)
	}
	return runtimeRequest[SandboxProcessListResponse](ctx, s.sandbox, http.MethodGet, pathf("/sandbox/processes"),
		call{query: processListQuery{
			Status:        strings.Join(statuses, ","),
			Limit:         params.Limit,
			Cursor:        params.Cursor,
			CreatedAfter:  params.CreatedAfter,
			CreatedBefore: params.CreatedBefore,
		}})
}

// All iterates over every process, fetching pages as needed.
func (s *SandboxProcesses) All(
	ctx context.Context, params SandboxProcessListParams,
) iter.Seq2[SandboxProcessInfo, error] {
	return func(yield func(SandboxProcessInfo, error) bool) {
		for {
			page, err := s.List(ctx, params)
			if err != nil {
				yield(SandboxProcessInfo{}, err)
				return
			}
			for _, process := range page.Processes {
				if !yield(process, nil) {
					return
				}
			}
			if page.NextCursor == "" || page.NextCursor == params.Cursor {
				return
			}
			params.Cursor = page.NextCursor
		}
	}
}

// ID returns the process's ID.
func (p *SandboxProcess) ID() string { return p.Info().ID }

// Info returns what is known about the process, without a request.
func (p *SandboxProcess) Info() SandboxProcessInfo {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.info
}

func (p *SandboxProcess) setInfo(info SandboxProcessInfo) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.info = info
}

func (p *SandboxProcess) ended(result *SandboxProcessResult) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.info.Status, p.info.ExitCode, p.info.CompletedAt = result.Status, result.ExitCode, result.CompletedAt
}

// Refresh reads the process's current state and returns it.
func (p *SandboxProcess) Refresh(ctx context.Context) (SandboxProcessInfo, error) {
	return p.act(ctx, http.MethodGet, "", nil)
}

func (p *SandboxProcess) act(ctx context.Context, method, action string, body any) (SandboxProcessInfo, error) {
	result, err := runtimeRequest[processResponse](ctx, p.sandbox, method,
		pathf("/sandbox/processes/%s"+action, p.ID()), call{body: body})
	if err != nil {
		return SandboxProcessInfo{}, err
	}
	p.setInfo(result.Process)
	return result.Process, nil
}

// Wait waits for the process to end. Ending ctx stops waiting and leaves the
// process running.
//
// When the sandbox no longer has all of the output, Wait returns the result
// together with an error whose Code is "incomplete_output". Use Exec or Stream
// for a command that writes a lot.
func (p *SandboxProcess) Wait(ctx context.Context) (*SandboxProcessResult, error) {
	type wrapper struct {
		Result SandboxProcessResult `json:"result"`
	}
	id := p.ID()
	answer, err := waitRuntime[wrapper](ctx, p.sandbox, pathf("/sandbox/processes/%s/wait", id), waitBody{})
	if err != nil {
		return nil, err
	}
	result := &answer.Result
	p.ended(result)
	if result.OutputTruncated {
		return result, outputError(id, -1, "the sandbox no longer has all of the process's output")
	}
	return result, nil
}

type waitBody struct {
	TimeoutMs     int64 `json:"timeoutMs"`
	IncludeOutput bool  `json:"includeOutput,omitzero"`
}

// waitRuntime repeats a wait request until it has a result. The runtime answers
// 408 when the time in the request passes first.
func waitRuntime[T any](ctx context.Context, s *Sandbox, p path, body waitBody) (*T, error) {
	chunk := waitChunk
	if timeout := s.core.transport.Timeout; timeout > 0 {
		chunk = min(chunk, timeout/2)
	}
	for {
		body.TimeoutMs = wholeMilliseconds(chunk)
		result, err := runtimeRequest[T](ctx, s, http.MethodPost, p, call{body: body})
		var apiErr *Error
		if err == nil || !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusRequestTimeout {
			return result, err
		}
	}
}

// SandboxProcessStreamParams are options for SandboxProcess.Stream.
type SandboxProcessStreamParams struct {
	// FromSeq skips output before this one. Zero starts at the first output.
	FromSeq int64
}

// Stream iterates over the process's output, first what it already wrote and
// then more as it is written. The last event is the exit. Stopping early leaves
// the process running.
func (p *SandboxProcess) Stream(
	ctx context.Context, params SandboxProcessStreamParams,
) iter.Seq2[SandboxProcessEvent, error] {
	type streamQuery struct {
		FromSeq int64 `query:"from_seq"`
	}
	return func(yield func(SandboxProcessEvent, error) bool) {
		id := p.ID()
		stream, err := p.sandbox.runtimeOpen(ctx, http.MethodGet, pathf("/sandbox/processes/%s/stream", id),
			call{query: streamQuery{max(params.FromSeq, 0)}}, "text/event-stream", streamIdleTimeout)
		if err != nil {
			yield(SandboxProcessEvent{}, err)
			return
		}
		defer stream.Close()
		lastSeq := int64(-1)
		for event, err := range processEvents(stream, &id, &lastSeq) {
			if event.Result != nil {
				p.ended(event.Result)
			}
			if !yield(event, err) {
				return
			}
		}
	}
}

// WriteStdin writes to the process's standard input.
func (p *SandboxProcess) WriteStdin(ctx context.Context, data []byte) error {
	return p.stdin(ctx, map[string]any{"data": base64.StdEncoding.EncodeToString(data), "encoding": "base64"})
}

// CloseStdin closes the process's standard input, which many programs wait
// for.
func (p *SandboxProcess) CloseStdin(ctx context.Context) error {
	return p.stdin(ctx, map[string]any{"eof": true})
}

func (p *SandboxProcess) stdin(ctx context.Context, body any) error {
	_, err := p.sandbox.runtimeSend(ctx, http.MethodPost, pathf("/sandbox/processes/%s/stdin", p.ID()), call{body: body})
	return err
}

type signalBody struct {
	Signal string `json:"signal,omitzero"`
}

// Signal sends a signal, such as "INT" or "HUP".
func (p *SandboxProcess) Signal(ctx context.Context, signal string) error {
	_, err := p.act(ctx, http.MethodPost, "/signal", signalBody{signal})
	return err
}

// Kill ends the process and waits up to 5 seconds for its result.
func (p *SandboxProcess) Kill(ctx context.Context) (*SandboxProcessResult, error) {
	if _, err := p.act(ctx, http.MethodDelete, "", nil); err != nil {
		return nil, err
	}
	return withKillWait(ctx, p.Wait)
}

// withKillWait limits a wait to killWait.
func withKillWait[T any](ctx context.Context, wait func(context.Context) (*T, error)) (*T, error) {
	waitCtx, cancel := context.WithTimeout(ctx, killWait)
	defer cancel()
	result, err := wait(waitCtx)
	if err != nil && waitCtx.Err() != nil && ctx.Err() == nil {
		err = &Error{
			Code: "wait_timeout", Service: ServiceRuntime, Err: err,
			Message: "it was told to end, but had not after " + killWait.String(),
		}
	}
	return result, err
}
