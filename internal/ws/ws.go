// Package ws opens WebSockets to a sandbox.
package ws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/coder/websocket"

	hyperbrowser "github.com/hyperbrowserai/hyperbrowser-go"
	"github.com/hyperbrowserai/hyperbrowser-go/internal/transport"
)

const (
	dialTimeout = 30 * time.Second
	// readLimit bounds one message, which would otherwise be 32 KiB.
	readLimit = 64 << 20
)

// Dial opens a WebSocket. ctx applies to the handshake only.
func Dial(ctx context.Context, target *hyperbrowser.RuntimeWebSocket) (*websocket.Conn, error) {
	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	conn, response, err := websocket.Dial(dialCtx, target.URL, &websocket.DialOptions{
		HTTPClient: target.HTTPClient,
		HTTPHeader: target.Header,
	})
	if err == nil {
		conn.SetReadLimit(readLimit)
		return conn, nil
	}
	request := &transport.Request{Service: hyperbrowser.ServiceRuntime, Method: http.MethodGet, URL: target.URL}
	if response != nil && response.StatusCode != http.StatusSwitchingProtocols {
		return nil, transport.DecodeError(ctx, request, response)
	}
	return nil, transport.Failure(ctx, request, err)
}

// Read reads one JSON message into value. When the other side closes the
// connection properly, the error is io.EOF.
func Read(ctx context.Context, conn *websocket.Conn, value any) error {
	_, data, err := conn.Read(ctx)
	if err != nil {
		if status := websocket.CloseStatus(err); status == websocket.StatusNormalClosure || status == websocket.StatusGoingAway {
			return io.EOF
		}
		return err
	}
	if err := json.Unmarshal(data, value); err != nil {
		return fmt.Errorf("the sandbox sent a malformed message: %w", err)
	}
	return nil
}

// Interrupted describes a connection that ended before its last message.
func Interrupted(what string, err error) error {
	message := what + " ended early"
	if err != nil && !errors.Is(err, io.EOF) {
		message += ": " + err.Error()
	}
	return &hyperbrowser.Error{
		Code: "connection_lost", Service: hyperbrowser.ServiceRuntime, Retryable: true,
		Message: message, Err: err,
	}
}
