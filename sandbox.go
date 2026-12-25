package hyperbrowser

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// runtimeTokenMargin renews a token this long before it expires.
	runtimeTokenMargin    = time.Minute
	readyPollInterval     = 3 * time.Second
	readyPollMaxInterval  = 15 * time.Second
	defaultReadyWaitLimit = 20 * time.Minute
)

// Sandbox is a sandbox to run commands and work with files in. Its methods are
// safe for concurrent use.
type Sandbox struct {
	// Processes runs commands.
	Processes *SandboxProcesses
	// Files reads and writes files.
	Files *SandboxFiles
	// Terminals runs interactive terminals. Attach to one with the package
	// github.com/hyperbrowserai/hyperbrowser-go/sandbox/terminal.
	Terminals *SandboxTerminals

	service *SandboxesService
	core    *core

	mu   sync.Mutex
	info SandboxInfo
}

func newSandbox(service *SandboxesService, info *SandboxInfo) *Sandbox {
	s := &Sandbox{service: service, core: service.core, info: *info}
	s.Processes = &SandboxProcesses{sandbox: s}
	s.Files = &SandboxFiles{sandbox: s}
	s.Terminals = &SandboxTerminals{sandbox: s}
	return s
}

// ID returns the sandbox's ID.
func (s *Sandbox) ID() string { return s.Info().ID }

// Info returns what is known about the sandbox, without a request. Refresh
// updates it.
func (s *Sandbox) Info() SandboxInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	info := s.info
	info.ExposedPorts = slices.Clone(info.ExposedPorts)
	return info
}

func (s *Sandbox) update(change func(*SandboxInfo)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(&s.info)
}

// Refresh reads the sandbox's current state and returns it.
func (s *Sandbox) Refresh(ctx context.Context) (SandboxInfo, error) {
	id := s.ID()
	info, err := s.service.getInfo(ctx, id)
	if err != nil {
		return SandboxInfo{}, err
	}
	if info.ID != id {
		return SandboxInfo{}, &Error{
			Code: "invalid_response", Service: ServiceControl, Message: "the API returned a different sandbox",
		}
	}
	s.update(func(current *SandboxInfo) {
		// Only the create response has these.
		if info.StartupSecrets == nil {
			info.StartupSecrets = current.StartupSecrets
		}
		*current = *info
	})
	return s.Info(), nil
}

// WaitUntilReady waits until the sandbox accepts commands. Linux sandboxes are
// ready when Create returns; a macOS one can take several minutes. Without a
// deadline on ctx it gives up after 20 minutes. Giving up leaves the sandbox
// running.
func (s *Sandbox) WaitUntilReady(ctx context.Context) error {
	id := s.ID()
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultReadyWaitLimit)
		defer cancel()
	}
	info := s.Info()
	for delay := readyPollInterval; ; delay = min(delay*2, readyPollMaxInterval) {
		if info.Status.ended() {
			reason := info.CloseReason
			if reason == "" {
				reason = string(info.Status)
			}
			return &Error{
				Code: "sandbox_not_running", Service: ServiceControl,
				Message: "sandbox " + id + " ended before it was ready: " + reason,
			}
		}
		if info.usable() && (info.Ready == nil || *info.Ready) {
			return nil
		}
		if err := s.core.sleep(ctx, delay); err != nil {
			return readyWaitError(id, err)
		}
		refreshed, err := s.Refresh(ctx)
		if err == nil {
			info = refreshed
			continue
		}
		if ctx.Err() != nil {
			return readyWaitError(id, ctx.Err())
		}
		var apiErr *Error
		if !errors.As(err, &apiErr) || !apiErr.Retryable {
			return err
		}
	}
}

func readyWaitError(id string, err error) *Error {
	code := "request_aborted"
	if errors.Is(err, context.DeadlineExceeded) {
		code = "wait_timeout"
	}
	return &Error{
		Code: code, Service: ServiceControl, Err: err,
		Message: "stopped waiting for sandbox " + id + ", which is still running: " + err.Error(),
	}
}

// Stop ends the sandbox.
func (s *Sandbox) Stop(ctx context.Context) (*BasicResponse, error) {
	result, err := s.service.Stop(ctx, s.ID())
	if err != nil {
		return nil, err
	}
	s.update(func(info *SandboxInfo) {
		info.Status, info.Token, info.TokenExpiresAt = SandboxStatusClosed, "", nil
	})
	return result, nil
}

// SandboxCreateSnapshotParams names a sandbox snapshot.
type SandboxCreateSnapshotParams struct {
	SnapshotName string `json:"snapshotName,omitzero"`
}

// SandboxSnapshotCreateResponse identifies a new snapshot.
type SandboxSnapshotCreateResponse struct {
	response
	SnapshotName   string `json:"snapshotName"`
	SnapshotID     string `json:"snapshotId"`
	Namespace      string `json:"namespace"`
	Status         string `json:"status"`
	ImageName      string `json:"imageName"`
	ImageID        string `json:"imageId"`
	ImageNamespace string `json:"imageNamespace"`
}

// CreateSnapshot saves the sandbox, with its files, memory and running
// processes, for new sandboxes to start from.
func (s *Sandbox) CreateSnapshot(
	ctx context.Context, params SandboxCreateSnapshotParams,
) (*SandboxSnapshotCreateResponse, error) {
	return post[SandboxSnapshotCreateResponse](ctx, s.core, pathf("/sandbox/%s/snapshot", s.ID()), params)
}

// Expose makes a port reachable from outside the sandbox.
func (s *Sandbox) Expose(ctx context.Context, params SandboxExposeParams) (*SandboxExposedPort, error) {
	exposed, err := post[SandboxExposedPort](ctx, s.core, pathf("/sandbox/%s/expose", s.ID()), params)
	if err != nil {
		return nil, err
	}
	if exposed.URL == "" {
		if exposed.URL, err = s.ExposedURL(exposed.Port); err != nil {
			return nil, err
		}
	}
	s.update(func(info *SandboxInfo) {
		ports := slices.DeleteFunc(slices.Clone(info.ExposedPorts), func(p SandboxExposedPort) bool {
			return p.Port == exposed.Port
		})
		info.ExposedPorts = append(ports, *exposed)
		slices.SortFunc(info.ExposedPorts, func(a, b SandboxExposedPort) int { return a.Port - b.Port })
	})
	return exposed, nil
}

type sandboxPortBody struct {
	Port int `json:"port"`
}

// SandboxUnexposeResponse reports a port that was closed.
type SandboxUnexposeResponse struct {
	response
	Port    int  `json:"port"`
	Exposed bool `json:"exposed"`
}

// Unexpose closes a port that Expose opened.
func (s *Sandbox) Unexpose(ctx context.Context, port int) (*SandboxUnexposeResponse, error) {
	result, err := post[SandboxUnexposeResponse](ctx, s.core, pathf("/sandbox/%s/unexpose", s.ID()), sandboxPortBody{port})
	if err != nil {
		return nil, err
	}
	s.update(func(info *SandboxInfo) {
		info.ExposedPorts = slices.DeleteFunc(slices.Clone(info.ExposedPorts), func(p SandboxExposedPort) bool {
			return p.Port == port
		})
	})
	return result, nil
}

// ExposedURL returns the URL a port has when it is exposed, without a request.
func (s *Sandbox) ExposedURL(port int) (string, error) {
	target := s.Info().Runtime
	if target == nil {
		return "", &Error{Service: ServiceRuntime, Code: "sandbox_not_running", Message: "the sandbox has no runtime yet"}
	}
	base, err := url.Parse(target.BaseURL)
	if err != nil {
		return "", &Error{Service: ServiceRuntime, Code: "invalid_response", Message: "invalid runtime URL", Err: err}
	}
	host := strconv.Itoa(port) + "-" + runtimeSessionHost(target, base)
	if base.Port() != "" {
		host += ":" + base.Port()
	}
	return base.Scheme + "://" + host + "/", nil
}

// runtimeSessionHost is the host name that is the sandbox's own.
func runtimeSessionHost(target *SandboxRuntimeTarget, base *url.URL) string {
	if id := runtimePathID(base.Path); id != "" {
		return id + "." + base.Hostname()
	}
	host := strings.TrimSpace(target.Host)
	if parsed, err := url.Parse(host); err == nil && parsed.Host != "" {
		if id := runtimePathID(parsed.Path); id != "" {
			return id + "." + parsed.Hostname()
		}
		return parsed.Hostname()
	}
	if host != "" {
		return host
	}
	return base.Hostname()
}

// SandboxUpdateNetworkParams changes what a running sandbox may reach. Fields
// left nil are unchanged; an empty list clears one.
type SandboxUpdateNetworkParams struct {
	AllowInternetAccess *bool    `json:"allowInternetAccess,omitzero"`
	AllowOut            []string `json:"allowOut,omitzero"`
	DenyOut             []string `json:"denyOut,omitzero"`
}

// SandboxNetworkResponse is the policy now in force.
type SandboxNetworkResponse struct {
	response
	Network SandboxNetworkPolicy `json:"network"`
}

// UpdateNetwork changes what the sandbox may reach.
func (s *Sandbox) UpdateNetwork(
	ctx context.Context, params SandboxUpdateNetworkParams,
) (*SandboxNetworkResponse, error) {
	result, err := put[SandboxNetworkResponse](ctx, s.core, pathf("/sandbox/%s/network", s.ID()), params)
	if err != nil {
		return nil, err
	}
	s.update(func(info *SandboxInfo) { info.Network = &result.Network })
	return result, nil
}

// ClearNetwork lets the sandbox reach everything again.
func (s *Sandbox) ClearNetwork(ctx context.Context) (*SandboxNetworkResponse, error) {
	return s.UpdateNetwork(ctx, SandboxUpdateNetworkParams{
		AllowInternetAccess: Bool(true), AllowOut: []string{}, DenyOut: []string{},
	})
}

// ComputerAction controls the sandbox's desktop. The image must have one.
func (s *Sandbox) ComputerAction(ctx context.Context, params ComputerActionParams) (*ComputerActionResponse, error) {
	result, err := runtimeRequest[ComputerActionResponse](ctx, s, http.MethodPost, pathf("/sandbox/computer-action"),
		call{body: params})
	if err != nil {
		return nil, err
	}
	// An action with nothing to report succeeds with an empty body.
	if len(result.raw) == 0 {
		result.Success = true
	}
	return result, nil
}

// Exec runs a shell command and waits for it to finish. It is short for
// Processes.Exec.
func (s *Sandbox) Exec(ctx context.Context, params SandboxExecParams) (*SandboxProcessResult, error) {
	return s.Processes.Exec(ctx, params)
}

// SandboxRuntimeSession is what a request to the sandbox's runtime API needs.
type SandboxRuntimeSession struct {
	SandboxID string
	BaseURL   string
	// Token goes in the Authorization header as a bearer token.
	Token     string
	ExpiresAt *time.Time
}

// RuntimeSession returns the endpoint and token for the sandbox's runtime API,
// renewing the token when it is about to expire.
func (s *Sandbox) RuntimeSession(ctx context.Context) (*SandboxRuntimeSession, error) {
	return s.runtimeSession(ctx, "")
}

// runtimeSession renews the token when it is close to expiring or is the one
// that was just rejected.
func (s *Sandbox) runtimeSession(ctx context.Context, rejected string) (*SandboxRuntimeSession, error) {
	info := s.Info()
	if info.Status.ended() || info.Status == SandboxStatusProvisioning {
		return nil, notRunning(info)
	}
	expiring := info.TokenExpiresAt != nil && info.TokenExpiresAt.Sub(s.core.now()) <= runtimeTokenMargin
	if !info.usable() || expiring || info.Token == rejected {
		var err error
		if info, err = s.Refresh(ctx); err != nil {
			return nil, err
		}
		if !info.usable() {
			return nil, notRunning(info)
		}
	}
	return &SandboxRuntimeSession{
		SandboxID: info.ID, BaseURL: info.Runtime.BaseURL, Token: info.Token, ExpiresAt: info.TokenExpiresAt,
	}, nil
}

func notRunning(info SandboxInfo) *Error {
	message := "sandbox " + info.ID + " is not running"
	if info.Status == SandboxStatusProvisioning {
		message = "sandbox " + info.ID + " is still starting; call WaitUntilReady first"
	}
	details, _ := json.Marshal(map[string]any{"sandboxId": info.ID, "status": info.Status})
	return &Error{
		StatusCode: http.StatusConflict, Code: "sandbox_not_running", Service: ServiceRuntime,
		Message: message, Details: details,
	}
}
