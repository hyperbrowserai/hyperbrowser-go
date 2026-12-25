package hyperbrowser

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hyperbrowserai/hyperbrowser-go/option"
)

// recorded is a request a fakeAPI received.
type recorded struct {
	Method string
	// Path keeps its escaping.
	Path   string
	Query  string
	Header http.Header
	Body   string
}

// reply is an answer of a fakeAPI. Status defaults to 200.
type reply struct {
	Status      int
	ContentType string
	Body        string
}

// fakeAPI answers requests with a list of replies, in order. The last reply is
// repeated.
type fakeAPI struct {
	*httptest.Server
	mu       sync.Mutex
	replies  []reply
	requests []recorded
}

func newFakeAPI(t *testing.T, replies ...reply) *fakeAPI {
	t.Helper()
	api := &fakeAPI{replies: replies}
	api.Server = httptest.NewServer(api)
	t.Cleanup(api.Close)
	return api
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.requests = append(f.requests, recorded{r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header, string(body)})
	answer := reply{Body: "{}"}
	if len(f.replies) > 0 {
		answer = f.replies[0]
	}
	if len(f.replies) > 1 {
		f.replies = f.replies[1:]
	}
	f.mu.Unlock()
	contentType := answer.ContentType
	if contentType == "" {
		contentType = "application/json"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Request-Id", "req_test")
	if answer.Status != 0 {
		w.WriteHeader(answer.Status)
	}
	_, _ = io.WriteString(w, answer.Body)
}

func (f *fakeAPI) received() []recorded {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recorded(nil), f.requests...)
}

// client returns a client of the API that never really sleeps.
func (f *fakeAPI) client(opts ...option.Option) *Client {
	return testClient(f.URL, opts...)
}

func testClient(baseURL string, opts ...option.Option) *Client {
	opts = append([]option.Option{option.WithAPIKey("test-key"), option.WithBaseURL(baseURL)}, opts...)
	client := NewClient(opts...)
	noSleep := func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
	client.Team.core.sleep = noSleep
	client.Team.core.transport.Sleep = noSleep
	return client
}

func decodeJSON(t *testing.T, text string) any {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatalf("invalid JSON %q: %v", text, err)
	}
	return value
}

func checkJSON(t *testing.T, what, got, want string) {
	t.Helper()
	if want == "" || got == "" {
		if got != want {
			t.Errorf("%s = %q, want %q", what, got, want)
		}
		return
	}
	if !reflect.DeepEqual(decodeJSON(t, got), decodeJSON(t, want)) {
		t.Errorf("%s = %s\nwant %s", what, got, want)
	}
}

// checkError checks an error's code and that its message contains text.
func checkError(t *testing.T, err error, code, text string) *Error {
	t.Helper()
	var apiErr *Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("error = %v, want an *Error with code %q", err, code)
	}
	if apiErr.Code != code || !strings.Contains(apiErr.Error(), text) {
		t.Fatalf("error = %q with code %q, want %q with code %q", apiErr, apiErr.Code, text, code)
	}
	return apiErr
}

func noError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
