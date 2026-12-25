package transport

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/hyperbrowserai/hyperbrowser-go/internal/apierror"
)

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestRetryDelays(t *testing.T) {
	for jitter, want := range map[float64][]time.Duration{
		0:   {125, 250, 500, 500},
		0.5: {187500 * time.Microsecond / time.Millisecond, 375, 750, 750},
	} {
		attempts := 0
		transport := New(doerFunc(func(*http.Request) (*http.Response, error) {
			attempts++
			return nil, &url.Error{Op: "Get", URL: "https://a/?secret=1", Err: syscall.ECONNRESET}
		}))
		transport.MaxRetries = 4
		transport.Jitter = func() float64 { return jitter }
		var delays []time.Duration
		transport.Sleep = func(_ context.Context, d time.Duration) error {
			delays = append(delays, d/time.Millisecond)
			return nil
		}
		_, err := transport.Do(context.Background(), &Request{Method: http.MethodGet, URL: "https://a/"})
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("error = %v", err)
		}
		if attempts != 5 || len(delays) != 4 {
			t.Fatalf("%d attempts, delays %v", attempts, delays)
		}
		for i := range want {
			if delays[i] != want[i] {
				t.Errorf("with jitter %v the delays are %v, want %v", jitter, delays, want)
				break
			}
		}
	}
}

func TestCancelWhileWaitingToRetry(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	transport := New(doerFunc(func(*http.Request) (*http.Response, error) {
		cancel()
		return response(503, ""), nil
	}))
	transport.MaxRetries = 2
	_, err := transport.Do(ctx, &Request{Method: http.MethodGet, URL: "https://a/"})
	if err == nil {
		t.Fatal("no error")
	}
	transport = New(doerFunc(func(*http.Request) (*http.Response, error) { return response(503, ""), nil }))
	transport.MaxRetries = 2
	ctx, cancel = context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	_, err = transport.Do(ctx, &Request{Method: http.MethodGet, URL: "https://a/"})
	var apiErr *apierror.Error
	if !errors.As(err, &apiErr) || apiErr.Code != "request_aborted" || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v", err)
	}
}

func TestDecodeError(t *testing.T) {
	for _, test := range []struct {
		name      string
		status    int
		service   apierror.Service
		body      string
		message   string
		code      string
		retryable bool
	}{
		{"message and code", 400, "", `{"message":"m","code":"c"}`, "m", "c", false},
		{"machine code as error", 404, "", `{"message":"m","error":"NOT_FOUND_HERE"}`, "m", "NOT_FOUND_HERE", false},
		{"text as error", 400, "", `{"message":"m","error":"Bad Request"}`, "m", "", false},
		{"error only", 400, "", `{"error":"broken"}`, "broken", "", false},
		{"not JSON", 502, "", `<html>`, "HTTP error! status: 502", "", true},
		{"plain text from the runtime", 400, apierror.ServiceRuntime, "bad path\n", "bad path", "", false},
		{"a list", 500, "", `[1]`, "HTTP error! status: 500", "", false},
		{"no body", 429, "", ``, "HTTP error! status: 429", "", true},
		{"retryable says no", 503, "", `{"message":"m","retryable":false}`, "m", "", false},
		{"retryable says yes", 400, "", `{"message":"m","retryable":true}`, "m", "", true},
		{"permanent code", 503, "", `{"message":"m","code":"SECRET_KEY_UNAVAILABLE"}`, "m", "SECRET_KEY_UNAVAILABLE", false},
		{"sandbox and secret", 400, "", `{"message":"m","sandboxId":"s","details":{"env":"A","secretId":"x","version":2}}`,
			"m (sandbox s) (A: secret x, version 2)", "", false},
		{"variable only", 400, "", `{"message":"m","details":{"env":"A"}}`, "m (A)", "", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := DecodeError(context.Background(), &Request{Service: test.service, URL: "https://a/b?c=d"}, response(test.status, test.body))
			if got.Message != test.message || got.Code != test.code || got.Retryable != test.retryable ||
				got.StatusCode != test.status || got.Path != "/b" {
				t.Errorf("error = %+v", got)
			}
		})
	}
}

func TestEncodeKeepsText(t *testing.T) {
	encoded, err := Encode(map[string]string{"a": "<b> && c"})
	if err != nil || string(encoded) != `{"a":"<b> && c"}` {
		t.Errorf("encoded = %s, %v", encoded, err)
	}
	if _, err := Encode(make(chan int)); err == nil {
		t.Error("a channel was encoded")
	}
}

func TestStreamIsNotRetried(t *testing.T) {
	attempts := 0
	transport := New(doerFunc(func(*http.Request) (*http.Response, error) {
		attempts++
		return response(503, ""), nil
	}))
	transport.MaxRetries = 2
	_, err := transport.Do(context.Background(), &Request{Method: http.MethodPut, URL: "https://a/", Stream: strings.NewReader("x")})
	if err == nil || attempts != 1 {
		t.Errorf("%d attempts, %v", attempts, err)
	}
}
