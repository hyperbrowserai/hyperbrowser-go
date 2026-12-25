// Package transport sends HTTP requests to the Hyperbrowser API: it builds
// them, retries the safe ones and decodes errors.
package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/hyperbrowserai/hyperbrowser-go/internal/apierror"
)

const (
	retryInitialDelay = 250 * time.Millisecond
	retryMaxDelay     = time.Second
)

// Doer sends one HTTP request. *http.Client implements it.
type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

// Transport sends requests for one client. It is safe for concurrent use.
type Transport struct {
	HTTP Doer
	// Timeout bounds each attempt, response body included. Zero means none.
	Timeout time.Duration
	// MaxRetries is how many times a failed GET is sent again.
	MaxRetries int
	UserAgent  string
	Header     http.Header
	// Sleep waits between attempts. Tests replace it.
	Sleep func(context.Context, time.Duration) error
	// Jitter returns a number in [0, 1). Tests replace it.
	Jitter func() float64
}

// New returns a Transport with the default clock.
func New(client Doer) *Transport {
	return &Transport{HTTP: client, Sleep: Sleep, Jitter: rand.Float64}
}

// Request describes one API call.
type Request struct {
	Service apierror.Service
	Method  string
	// URL is absolute. It has no query of its own when Query is set.
	URL   string
	Query url.Values
	// Header is added to the transport's own headers.
	Header http.Header
	// Body is JSON-encoded, or nil.
	Body any
	// Stream is a body sent as it is read. It is never retried.
	Stream io.Reader
	// StreamLength is the size of Stream when HasStreamLength is set.
	StreamLength    int64
	HasStreamLength bool
	ContentType     string
	// MinTimeout raises the transport's timeout for a call that takes longer.
	MinTimeout time.Duration
	// NoTimeout leaves the call bounded by its context alone.
	NoTimeout bool
}

// Response is a successful (2xx) response, read in full.
type Response struct {
	StatusCode int
	Header     http.Header
	Body       []byte
}

// RequestID returns the ID the API gave the request.
func RequestID(header http.Header) string {
	if id := header.Get("X-Request-Id"); id != "" {
		return id
	}
	return header.Get("Request-Id")
}

// Do sends the request and reads the response. A GET is sent again after a
// transient failure; other methods are sent once.
func (t *Transport) Do(ctx context.Context, req *Request) (*Response, error) {
	for attempt := 1; ; attempt++ {
		response, err := t.once(ctx, req)
		if err == nil {
			return response, nil
		}
		if req.Method != http.MethodGet || attempt > t.MaxRetries || ctx.Err() != nil || !isRetryable(err) {
			return nil, err
		}
		if waitErr := t.Sleep(ctx, t.retryDelay(attempt)); waitErr != nil {
			return nil, Failure(ctx, req, waitErr)
		}
	}
}

func isRetryable(err error) bool {
	var apiErr *apierror.Error
	return errors.As(err, &apiErr) && apiErr.Retryable
}

// retryDelay is exponential with jitter: between half and all of 250 ms, then
// 500 ms, capped at one second.
func (t *Transport) retryDelay(failedAttempt int) time.Duration {
	delay := retryMaxDelay
	if failedAttempt < 3 {
		delay = retryInitialDelay << (failedAttempt - 1)
	}
	half := delay / 2
	return half + time.Duration(t.Jitter()*float64(half))
}

func (t *Transport) once(ctx context.Context, req *Request) (*Response, error) {
	attemptCtx := ctx
	if timeout := max(t.Timeout, req.MinTimeout); t.Timeout > 0 && !req.NoTimeout {
		var cancel context.CancelFunc
		attemptCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	response, err := t.Send(attemptCtx, req)
	if err != nil {
		return nil, Failure(ctx, req, err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, DecodeError(ctx, req, response)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		failure := Failure(ctx, req, err)
		failure.StatusCode = response.StatusCode
		failure.RequestID = RequestID(response.Header)
		return nil, failure
	}
	return &Response{StatusCode: response.StatusCode, Header: response.Header, Body: body}, nil
}

// Send makes one attempt and returns the response unread, whatever its status.
func (t *Transport) Send(ctx context.Context, req *Request) (*http.Response, error) {
	target := req.URL
	if len(req.Query) > 0 {
		target += "?" + req.Query.Encode()
	}
	var body io.Reader
	if req.Stream != nil {
		body = interruptible(ctx, req.Stream)
	}
	contentType := req.ContentType
	if req.Body != nil {
		encoded, err := Encode(req.Body)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(encoded)
		contentType = "application/json"
	}
	httpReq, err := http.NewRequestWithContext(ctx, req.Method, target, body)
	if err != nil {
		return nil, err
	}
	if req.HasStreamLength {
		httpReq.ContentLength = req.StreamLength
		if req.StreamLength == 0 {
			// Otherwise a length of zero means that it is unknown.
			httpReq.Body = http.NoBody
		}
	}
	for _, header := range []http.Header{t.Header, req.Header} {
		for name, values := range header {
			httpReq.Header[http.CanonicalHeaderKey(name)] = append([]string(nil), values...)
		}
	}
	if contentType != "" {
		httpReq.Header.Set("Content-Type", contentType)
	}
	if t.UserAgent != "" && httpReq.Header.Get("User-Agent") == "" {
		httpReq.Header.Set("User-Agent", t.UserAgent)
	}
	return t.HTTP.Do(httpReq)
}

// interruptible returns a reader whose Read ends with ctx even if a Read of r
// does not. net/http otherwise waits for that. A goroutine that is stuck in r
// ends when r returns.
func interruptible(ctx context.Context, r io.Reader) io.Reader {
	reader, writer := io.Pipe()
	stop := context.AfterFunc(ctx, func() { writer.CloseWithError(ctx.Err()) })
	go func() {
		defer stop()
		_, err := io.Copy(writer, r)
		writer.CloseWithError(err)
	}()
	return reader
}

// Encode is json.Marshal without HTML escaping, so URLs and shell commands are
// sent the way the caller wrote them.
func Encode(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		var invalid *apierror.Error
		if errors.As(err, &invalid) {
			return nil, invalid
		}
		return nil, &apierror.Error{Code: "invalid_request", Message: "encode request: " + err.Error(), Err: err}
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
}

// Failure describes a request that got no usable response. ctx is the caller's
// context, which tells a canceled call from one that timed out.
func Failure(ctx context.Context, req *Request, err error) *apierror.Error {
	var existing *apierror.Error
	if errors.As(err, &existing) {
		return existing
	}
	failure := &apierror.Error{
		Service: req.Service,
		Method:  req.Method,
		Path:    RequestPath(req.URL),
		Err:     err,
	}
	// url.Error repeats the full URL, whose query may hold a credential.
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
		failure.Err = err
	}
	switch {
	case ctx.Err() != nil:
		failure.Code = "request_aborted"
		failure.Message = "request canceled: " + ctx.Err().Error()
		if !errors.Is(err, ctx.Err()) {
			failure.Err = errors.Join(ctx.Err(), err)
		}
	case errors.Is(err, context.DeadlineExceeded) || isTimeout(err):
		failure.Code = "request_timeout"
		failure.Message = "request timed out"
		failure.Retryable = true
	default:
		failure.Message = err.Error()
		failure.Retryable = isConnectionError(err)
	}
	return failure
}

func isTimeout(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func isConnectionError(err error) bool {
	for _, target := range []error{
		syscall.ECONNRESET, syscall.ECONNREFUSED, syscall.EPIPE, io.EOF, io.ErrUnexpectedEOF,
	} {
		if errors.Is(err, target) {
			return true
		}
	}
	var dnsErr *net.DNSError
	return errors.As(err, &dnsErr) && dnsErr.IsTemporary
}

// RequestPath returns the path of a URL, without its query.
func RequestPath(target string) string {
	parsed, err := url.Parse(target)
	if err != nil {
		path, _, _ := strings.Cut(target, "?")
		return path
	}
	return parsed.EscapedPath()
}

// IsRetryableStatus reports whether a status is transient.
func IsRetryableStatus(status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// maxErrorBody bounds how much of an error response is read.
const maxErrorBody = 4 << 20

// Machine codes look like SECRET_NOT_FOUND.
var serverCode = regexp.MustCompile(`^[A-Z][A-Z0-9]*(_[A-Z0-9]+)+$`)

// permanentCodes come with statuses, such as 503, that are otherwise transient.
var permanentCodes = map[string]bool{
	"SECRETS_ADMIN_REQUIRED":  true,
	"SECRETS_NOT_CONFIGURED":  true,
	"SECRET_KEY_UNAVAILABLE":  true,
	"SECRET_DECRYPT_FAILED":   true,
	"SECRET_ENVELOPE_INVALID": true,
	"SECRET_VALUE_INVALID":    true,
}

// DecodeError turns a non-2xx response into an error. It reads the body and
// leaves closing it to the caller.
func DecodeError(ctx context.Context, req *Request, response *http.Response) *apierror.Error {
	result := &apierror.Error{
		StatusCode: response.StatusCode,
		RequestID:  RequestID(response.Header),
		Retryable:  IsRetryableStatus(response.StatusCode),
		Service:    req.Service,
		Method:     req.Method,
		Path:       RequestPath(req.URL),
		Message:    fmt.Sprintf("HTTP error! status: %d", response.StatusCode),
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxErrorBody))
	if err != nil {
		if ctx.Err() != nil {
			return Failure(ctx, req, err)
		}
		result.Err = err
		return result
	}
	if !json.Valid(body) {
		// A sandbox's own servers answer in plain text.
		if text := strings.TrimSpace(string(body)); req.Service == apierror.ServiceRuntime && text != "" {
			result.Message = text
		}
		return result
	}
	result.Details = body
	var payload map[string]json.RawMessage
	if json.Unmarshal(body, &payload) != nil {
		return result
	}
	message, code := text(payload["message"]), text(payload["error"])
	result.Code = text(payload["code"])
	if result.Code == "" && message != "" && serverCode.MatchString(code) {
		result.Code = code
	}
	var retryable *bool
	if json.Unmarshal(payload["retryable"], &retryable) == nil && retryable != nil {
		result.Retryable = *retryable
	} else if permanentCodes[result.Code] {
		result.Retryable = false
	}
	if message == "" {
		message = code
	}
	if message != "" {
		result.Message = message + messageContext(payload)
	}
	return result
}

func text(raw json.RawMessage) string {
	var value string
	if len(raw) == 0 || json.Unmarshal(raw, &value) != nil {
		return ""
	}
	return value
}

// messageContext names the sandbox and the secret an error is about: a failed
// create may leave a sandbox to stop, and one of several secrets may be bad.
func messageContext(payload map[string]json.RawMessage) string {
	var context string
	if id := strings.TrimSpace(text(payload["sandboxId"])); id != "" {
		context += fmt.Sprintf(" (sandbox %s)", id)
	}
	var details map[string]json.RawMessage
	if json.Unmarshal(payload["details"], &details) != nil {
		return context
	}
	env := strings.TrimSpace(text(details["env"]))
	if env == "" {
		return context
	}
	var parts []string
	if id := text(details["secretId"]); id != "" {
		parts = append(parts, "secret "+id)
	}
	var version *float64
	if json.Unmarshal(details["version"], &version) == nil && version != nil {
		parts = append(parts, fmt.Sprintf("version %v", *version))
	}
	if len(parts) > 0 {
		env += ": " + strings.Join(parts, ", ")
	}
	return context + " (" + env + ")"
}

// Sleep waits for d or until ctx ends.
func Sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}
