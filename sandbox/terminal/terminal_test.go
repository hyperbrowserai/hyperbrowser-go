package terminal

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	hyperbrowser "github.com/hyperbrowserai/hyperbrowser-go"
	"github.com/hyperbrowserai/hyperbrowser-go/internal/wstest"
)

func attach(t *testing.T, params AttachParams, serve func(*http.Request, *websocket.Conn)) (*Conn, error) {
	t.Helper()
	sandbox := wstest.Sandbox(t, `{"pty":{"id":"pty_1","running":true}}`, serve)
	tty, err := sandbox.Terminals.Create(t.Context(), hyperbrowser.SandboxTerminalCreateParams{Command: "bash"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel() // Ending it does not end the connection.
	conn, err := Attach(ctx, tty, params)
	if err == nil {
		t.Cleanup(func() { _ = conn.Close() })
	}
	return conn, err
}

func TestConn(t *testing.T) {
	var query string
	var got []string
	conn, err := attach(t, AttachParams{Cursor: hyperbrowser.Ptr(int64(4))}, func(r *http.Request, conn *websocket.Conn) {
		query = r.URL.Path + "?" + r.URL.RawQuery
		typed := 0
		for typed < 300<<10 {
			_, data, err := conn.Read(r.Context())
			if err != nil {
				t.Error(err)
				return
			}
			var message struct {
				Type string
				Data []byte
				Rows int
				Cols int
			}
			if err := json.Unmarshal(data, &message); err != nil {
				t.Error(err)
			}
			got = append(got, message.Type)
			if message.Type == "resize" && (message.Rows != 30 || message.Cols != 100) {
				t.Errorf("resize = %+v", message)
			}
			typed += len(message.Data)
		}
		wstest.Send(t, conn, `{"type":"output","seq":5,"data":"aGVsbG8=","encoding":"base64"}`, `{"type":"ping"}`,
			`{"type":"output","seq":6,"data":"IQ==","encoding":"base64"}`,
			`{"type":"exit","status":{"id":"pty_1","running":false,"exitCode":3}}`)
	})
	if err != nil {
		t.Fatal(err)
	}
	if conn.LastSeq() != 4 {
		t.Errorf("last seq = %d", conn.LastSeq())
	}
	if err := conn.Resize(t.Context(), 30, 100); err != nil {
		t.Fatal(err)
	}
	if n, err := conn.Write(make([]byte, 300<<10)); n != 300<<10 || err != nil {
		t.Fatalf("wrote %d, %v", n, err)
	}
	small := make([]byte, 2)
	if n, err := conn.Read(small); n != 2 || err != nil || string(small) != "he" {
		t.Errorf("read %q, %v", small[:n], err)
	}
	if conn.Exit() != nil {
		t.Error("the terminal has not ended yet")
	}
	rest, err := io.ReadAll(conn)
	if err != nil || string(rest) != "llo!" {
		t.Errorf("read %q, %v", rest, err)
	}
	if exit := conn.Exit(); exit == nil || *exit.ExitCode != 3 || conn.LastSeq() != 6 {
		t.Errorf("exit = %+v, last seq = %d", exit, conn.LastSeq())
	}
	if query != "/sandbox/pty/pty_1/ws?cursor=4&sessionId=sbx_1" || strings.Join(got, ",") != "resize,input,input" {
		t.Errorf("query = %s, messages = %v", query, got)
	}
}

func TestAttachFailure(t *testing.T) {
	_, err := attach(t, AttachParams{}, nil)
	var apiErr *hyperbrowser.Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusNotFound || !strings.Contains(apiErr.Message, "no such terminal") {
		t.Errorf("error = %v", err)
	}
}

func TestConnectionLost(t *testing.T) {
	conn, err := attach(t, AttachParams{}, func(*http.Request, *websocket.Conn) {})
	if err != nil {
		t.Fatal(err)
	}
	_, err = conn.Read(make([]byte, 1))
	var apiErr *hyperbrowser.Error
	if !errors.As(err, &apiErr) || apiErr.Code != "connection_lost" || !apiErr.Retryable {
		t.Errorf("error = %v", err)
	}
}

func TestClose(t *testing.T) {
	conn, err := attach(t, AttachParams{}, func(r *http.Request, conn *websocket.Conn) {
		_, _, _ = conn.Read(r.Context())
	})
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(20*time.Millisecond, func() { _ = conn.Close() })
	if _, err := conn.Read(make([]byte, 1)); !errors.Is(err, net.ErrClosed) {
		t.Errorf("read: %v", err)
	}
	if _, err := conn.Write([]byte("a")); !errors.Is(err, net.ErrClosed) {
		t.Errorf("write: %v", err)
	}
}
