package filewatch

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/coder/websocket"

	hyperbrowser "github.com/hyperbrowserai/hyperbrowser-go"
	"github.com/hyperbrowserai/hyperbrowser-go/internal/wstest"
)

func watch(t *testing.T, serve func(*http.Request, *websocket.Conn)) *hyperbrowser.SandboxFileWatch {
	t.Helper()
	sandbox := wstest.Sandbox(t, `{"watch":{"id":"w1","active":true}}`, serve)
	result, err := sandbox.Files.Watch(t.Context(), "/app", hyperbrowser.SandboxFileWatchParams{})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func event(path string) string {
	return `{"type":"event","event":{"seq":1,"path":"` + path + `","op":"CREATE","timestamp":1}}`
}

func TestEvents(t *testing.T) {
	var query string
	files := watch(t, func(r *http.Request, conn *websocket.Conn) {
		query = r.URL.Path + "?" + r.URL.RawQuery
		wstest.Send(t, conn, event("/a"), event("/b"), `{"type":"done","status":{"id":"w1","active":false}}`)
	})
	var paths []string
	for event, err := range Events(t.Context(), files, EventsParams{Cursor: hyperbrowser.Ptr(int64(0))}) {
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, string(event.Change())+event.Path)
	}
	if strings.Join(paths, ",") != "create/a,create/b" || query != "/sandbox/files/watch/w1/ws?cursor=0&sessionId=sbx_1" {
		t.Errorf("paths = %v, query = %s", paths, query)
	}
}

func TestEventsFailures(t *testing.T) {
	for name, test := range map[string]struct {
		message string
		code    string
		status  int
	}{
		"replay window": {`{"error":"too old","code":"replay_window_expired"}`, "replay_window_expired", http.StatusGone},
		"watch error":   {`{"type":"done","status":{"error":"directory removed"}}`, "watch_failed", 0},
		"not JSON":      {`{`, "connection_lost", 0},
		"early end":     {``, "connection_lost", 0},
	} {
		t.Run(name, func(t *testing.T) {
			files := watch(t, func(_ *http.Request, conn *websocket.Conn) {
				if test.message != "" {
					wstest.Send(t, conn, test.message)
				}
				_ = conn.Close(websocket.StatusNormalClosure, "")
			})
			count := 0
			for _, err := range Events(t.Context(), files, EventsParams{}) {
				count++
				var apiErr *hyperbrowser.Error
				if !errors.As(err, &apiErr) || apiErr.Code != test.code || apiErr.StatusCode != test.status {
					t.Errorf("error = %v", err)
				}
			}
			if count != 1 {
				t.Errorf("%d iterations", count)
			}
		})
	}
}

func TestEventsStops(t *testing.T) {
	closed := make(chan struct{})
	serve := func(r *http.Request, conn *websocket.Conn) {
		wstest.Send(t, conn, event("/a"))
		_, _, _ = conn.Read(r.Context())
		closed <- struct{}{}
	}
	files := watch(t, serve)
	for _, err := range Events(t.Context(), files, EventsParams{}) {
		if err != nil {
			t.Error(err)
		}
		break
	}
	<-closed

	ctx, cancel := context.WithCancel(t.Context())
	for _, err := range Events(ctx, files, EventsParams{}) {
		cancel()
		var apiErr *hyperbrowser.Error
		if err != nil && (!errors.As(err, &apiErr) || apiErr.Code != "request_aborted" || !errors.Is(err, context.Canceled)) {
			t.Errorf("error = %v", err)
		}
	}
	<-closed
	cancel()
}
