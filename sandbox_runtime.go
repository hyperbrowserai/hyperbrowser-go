package hyperbrowser

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hyperbrowserai/hyperbrowser-go/internal/transport"
)

// streamIdleTimeout ends a stream that went quiet. The runtime sends a
// keepalive every 15 seconds.
const streamIdleTimeout = time.Minute

// runtimePathID returns the ID in a runtime path of the form /sandbox/{id}.
func runtimePathID(path string) string {
	segments := strings.Split(strings.Trim(path, "/"), "/")
	if len(segments) >= 2 && segments[0] == "sandbox" {
		return segments[1]
	}
	return ""
}

// runtimeTarget joins a runtime base URL and an API path that starts with
// /sandbox. A base URL that names the sandbox in its own path already stands
// for that prefix.
func runtimeTarget(baseURL, apiPath string) (string, error) {
	base, err := url.Parse(baseURL)
	if err != nil || base.Host == "" {
		return "", &Error{Code: "invalid_response", Service: ServiceRuntime, Message: "invalid runtime URL", Err: err}
	}
	if runtimePathID(base.Path) != "" {
		apiPath = strings.TrimPrefix(apiPath, "/sandbox")
	}
	base.RawQuery, base.Fragment = "", ""
	return strings.TrimRight(base.String(), "/") + apiPath, nil
}

// runtimeCall prepares one attempt against the sandbox's runtime API.
func (s *Sandbox) runtimeCall(
	ctx context.Context, method string, p path, in call, rejectedToken string,
) (*transport.Request, *SandboxRuntimeSession, error) {
	if p.err != nil {
		return nil, nil, p.err
	}
	session, err := s.runtimeSession(ctx, rejectedToken)
	if err != nil {
		return nil, nil, err
	}
	target, err := runtimeTarget(session.BaseURL, p.value)
	if err != nil {
		return nil, nil, err
	}
	req := &transport.Request{
		Service:     ServiceRuntime,
		Method:      method,
		URL:         target,
		Query:       encodeQuery(in.query),
		Header:      http.Header{"Authorization": {"Bearer " + session.Token}},
		Body:        in.body,
		Stream:      in.stream,
		ContentType: in.contentType,
		MinTimeout:  in.minTimeout,
	}
	req.StreamLength, req.HasStreamLength = readerLength(in.stream)
	return req, session, nil
}

// withRuntimeToken sends a request, and once more with a new token when the
// first one is rejected.
func withRuntimeToken[T any](
	ctx context.Context, s *Sandbox, method string, p path, in call,
	send func(*transport.Request) (T, error),
) (T, error) {
	var zero T
	rejected := ""
	for {
		req, session, err := s.runtimeCall(ctx, method, p, in, rejected)
		if err != nil {
			return zero, err
		}
		result, err := send(req)
		var apiErr *Error
		if err == nil || rejected != "" || !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnauthorized {
			return result, err
		}
		if in.stream != nil {
			return zero, &Error{
				StatusCode: http.StatusUnauthorized, Code: "stream_not_replayable", Service: ServiceRuntime,
				RequestID: apiErr.RequestID, Method: method, Path: apiErr.Path, Err: err,
				Message: "the sandbox token expired during an upload; try again from the start of the data",
			}
		}
		rejected = session.Token
	}
}

func (s *Sandbox) runtimeSend(ctx context.Context, method string, p path, in call) ([]byte, error) {
	return withRuntimeToken(ctx, s, method, p, in, func(req *transport.Request) ([]byte, error) {
		response, err := s.core.transport.Do(ctx, req)
		if err != nil {
			return nil, err
		}
		return response.Body, nil
	})
}

func runtimeRequest[T any](ctx context.Context, s *Sandbox, method string, p path, in call) (*T, error) {
	body, err := s.runtimeSend(ctx, method, p, in)
	if err != nil {
		return nil, err
	}
	return decode[T](body, ServiceRuntime, method, p.value)
}

// errStreamIdle is the cause given to a stream's context when it goes quiet.
var errStreamIdle = errors.New("no data was received in time")

// runtimeStream is a response read as it arrives. Its time limit restarts with
// every read, so a stream lasts as long as data or keepalives keep coming.
type runtimeStream struct {
	ctx      context.Context
	caller   context.Context
	cancel   context.CancelCauseFunc
	timer    *time.Timer
	idle     time.Duration
	request  *transport.Request
	response *http.Response
}

// runtimeOpen starts a streamed request. The first response byte and any
// upload are bounded by the client's timeout, restarted as data is sent.
func (s *Sandbox) runtimeOpen(
	ctx context.Context, method string, p path, in call, accept string, idle time.Duration,
) (*runtimeStream, error) {
	return withRuntimeToken(ctx, s, method, p, in, func(req *transport.Request) (*runtimeStream, error) {
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		streamCtx, cancel := context.WithCancelCause(ctx)
		stream := &runtimeStream{ctx: streamCtx, caller: ctx, cancel: cancel, request: req, idle: idle}
		start := s.core.transport.Timeout
		if start > 0 {
			stream.timer = time.AfterFunc(start, func() { cancel(errStreamIdle) })
			if req.Stream != nil {
				req.Stream = progressReader{req.Stream, func() { stream.timer.Reset(start) }}
			}
		} else {
			stream.idle = 0
			stream.timer = time.AfterFunc(time.Hour, func() {})
			stream.timer.Stop()
		}
		response, err := s.core.transport.Send(streamCtx, req)
		if err != nil {
			failure := stream.failure(err)
			stream.Close()
			return nil, failure
		}
		stream.response = response
		if response.StatusCode < 200 || response.StatusCode > 299 {
			defer stream.Close()
			return nil, transport.DecodeError(ctx, req, response)
		}
		stream.timer.Stop()
		return stream, nil
	})
}

type progressReader struct {
	io.Reader
	progress func()
}

func (r progressReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.progress()
	return n, err
}

func (s *runtimeStream) failure(err error) error {
	if s.caller.Err() == nil && errors.Is(context.Cause(s.ctx), errStreamIdle) {
		return &Error{
			Code: "stream_idle_timeout", Service: ServiceRuntime, Retryable: true,
			Method: s.request.Method, Path: transport.RequestPath(s.request.URL),
			Message: "the sandbox stopped responding: " + errStreamIdle.Error(), Err: errStreamIdle,
		}
	}
	return transport.Failure(s.caller, s.request, err)
}

// Read reads the response body.
func (s *runtimeStream) Read(p []byte) (int, error) {
	if s.idle > 0 {
		s.timer.Reset(s.idle)
		defer s.timer.Stop()
	}
	n, err := s.response.Body.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = s.failure(err)
	}
	return n, err
}

// Close ends the request. It can be called more than once and during a Read.
func (s *runtimeStream) Close() error {
	s.timer.Stop()
	s.cancel(context.Canceled)
	if s.response != nil {
		return s.response.Body.Close()
	}
	return nil
}

// RuntimeWebSocket is what is needed to open a WebSocket to a sandbox.
type RuntimeWebSocket struct {
	// URL has the ws or wss scheme.
	URL        string
	Header     http.Header
	HTTPClient *http.Client
}

// webSocket prepares a WebSocket request to a path of the runtime API. A cursor
// replays what came after an earlier message.
func (s *Sandbox) webSocket(ctx context.Context, p path, cursor *int64) (*RuntimeWebSocket, error) {
	if p.err != nil {
		return nil, p.err
	}
	session, err := s.runtimeSession(ctx, "")
	if err != nil {
		return nil, err
	}
	target, err := runtimeTarget(session.BaseURL, p.value)
	if err != nil {
		return nil, err
	}
	values := url.Values{"sessionId": {session.SandboxID}}
	if cursor != nil {
		values.Set("cursor", strconv.FormatInt(*cursor, 10))
	}
	header := s.core.transport.Header.Clone()
	if header == nil {
		header = http.Header{}
	}
	header.Set("User-Agent", s.core.transport.UserAgent)
	header.Set("Authorization", "Bearer "+session.Token)
	return &RuntimeWebSocket{
		// http becomes ws, and https becomes wss.
		URL:        "ws" + strings.TrimPrefix(target, "http") + "?" + values.Encode(),
		Header:     header,
		HTTPClient: s.core.httpClient,
	}, nil
}
