// Package wstest serves a sandbox's WebSockets for tests.
package wstest

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/coder/websocket"

	hyperbrowser "github.com/hyperbrowserai/hyperbrowser-go"
	"github.com/hyperbrowserai/hyperbrowser-go/option"
)

// Sandbox returns a sandbox whose WebSockets are handled by serve. Other
// runtime requests get the answer.
func Sandbox(t *testing.T, answer string, serve func(*http.Request, *websocket.Conn)) *hyperbrowser.Sandbox {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/sandbox/sbx_1":
			_, _ = fmt.Fprintf(w, `{"id":"sbx_1","status":"active","token":"tok","runtime":{"baseUrl":%q}}`, server.URL)
		case r.Header.Get("Authorization") != "Bearer tok":
			t.Errorf("%s %s has no token", r.Method, r.URL.Path)
		case r.Header.Get("Upgrade") == "":
			_, _ = io.WriteString(w, answer)
		case serve == nil:
			http.Error(w, "no such terminal", http.StatusNotFound)
		default:
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				t.Error(err)
				return
			}
			conn.SetReadLimit(1 << 20)
			serve(r, conn)
			_ = conn.CloseNow()
		}
	}))
	t.Cleanup(server.Close)
	client := hyperbrowser.NewClient(option.WithAPIKey("k"), option.WithBaseURL(server.URL))
	sandbox, err := client.Sandboxes.Get(t.Context(), "sbx_1")
	if err != nil {
		t.Fatal(err)
	}
	return sandbox
}

// Send writes text messages.
func Send(t *testing.T, conn *websocket.Conn, messages ...string) {
	t.Helper()
	for _, message := range messages {
		if err := conn.Write(t.Context(), websocket.MessageText, []byte(message)); err != nil {
			t.Error(err)
		}
	}
}
