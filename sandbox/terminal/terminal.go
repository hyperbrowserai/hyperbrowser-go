// Package terminal attaches to interactive terminals in a sandbox.
//
//	tty, err := sandbox.Terminals.Create(ctx, hyperbrowser.SandboxTerminalCreateParams{Command: "bash"})
//	// ...
//	conn, err := terminal.Attach(ctx, tty, terminal.AttachParams{})
//	// ...
//	defer conn.Close()
//	go io.Copy(conn, os.Stdin)
//	io.Copy(os.Stdout, conn)
package terminal

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"sync"

	"github.com/coder/websocket"

	hyperbrowser "github.com/hyperbrowserai/hyperbrowser-go"
	"github.com/hyperbrowserai/hyperbrowser-go/internal/ws"
)

// maxInput is how much input goes in one message. The sandbox takes up to
// 2 MiB.
const maxInput = 256 << 10

// AttachParams are options for Attach.
type AttachParams struct {
	// Cursor skips output up to and including this Seq, to go on where an
	// earlier connection stopped. Nil starts with all the output that the
	// sandbox still has.
	Cursor *int64
}

// Conn is a connection to a terminal. Reading returns the terminal's output and
// ends with io.EOF when the terminal does. Writing types into it. One goroutine
// may read while others write.
type Conn struct {
	conn   *websocket.Conn
	ctx    context.Context
	cancel context.CancelFunc

	// pending is output that a Read had no room for. Only Read uses it.
	pending []byte

	mu      sync.Mutex
	lastSeq int64
	exit    *hyperbrowser.SandboxTerminalInfo
}

var _ io.ReadWriteCloser = (*Conn)(nil)

// Attach connects to a terminal. ctx applies to connecting only.
func Attach(ctx context.Context, terminal *hyperbrowser.SandboxTerminal, params AttachParams) (*Conn, error) {
	target, err := terminal.RuntimeWebSocket(ctx, params.Cursor)
	if err != nil {
		return nil, err
	}
	conn, err := ws.Dial(ctx, target)
	if err != nil {
		return nil, err
	}
	connCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	result := &Conn{conn: conn, ctx: connCtx, cancel: cancel}
	if params.Cursor != nil {
		result.lastSeq = *params.Cursor
	}
	return result, nil
}

type message struct {
	Type   string                            `json:"type"`
	Seq    int64                             `json:"seq"`
	Data   []byte                            `json:"data"`
	Status *hyperbrowser.SandboxTerminalInfo `json:"status"`
}

// Read reads output.
func (c *Conn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for len(c.pending) == 0 {
		if c.Exit() != nil {
			return 0, io.EOF
		}
		var next message
		if err := ws.Read(c.ctx, c.conn, &next); err != nil {
			if c.ctx.Err() != nil {
				return 0, net.ErrClosed
			}
			return 0, ws.Interrupted("the terminal's connection", err)
		}
		switch next.Type {
		case "output":
			c.pending = next.Data
			c.mu.Lock()
			c.lastSeq = next.Seq
			c.mu.Unlock()
		case "exit":
			if next.Status == nil {
				next.Status = &hyperbrowser.SandboxTerminalInfo{}
			}
			c.mu.Lock()
			c.exit = next.Status
			c.mu.Unlock()
		}
	}
	n := copy(p, c.pending)
	c.pending = c.pending[n:]
	return n, nil
}

// Exit returns how the terminal ended, or nil until Read has returned io.EOF.
func (c *Conn) Exit() *hyperbrowser.SandboxTerminalInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.exit
}

// LastSeq is the Seq of the latest output that was received. Pass it as the
// Cursor of another Attach to go on from there.
func (c *Conn) LastSeq() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lastSeq
}

type input struct {
	Type     string `json:"type"`
	Data     []byte `json:"data"`
	Encoding string `json:"encoding"`
}

type resize struct {
	Type string `json:"type"`
	Rows int    `json:"rows"`
	Cols int    `json:"cols"`
}

// Write types into the terminal.
func (c *Conn) Write(p []byte) (int, error) {
	written := 0
	for written < len(p) {
		chunk := p[written:min(written+maxInput, len(p))]
		if err := c.send(c.ctx, input{Type: "input", Data: chunk, Encoding: "base64"}); err != nil {
			return written, err
		}
		written += len(chunk)
	}
	return written, nil
}

// Resize changes the terminal's size.
func (c *Conn) Resize(ctx context.Context, rows, cols int) error {
	return c.send(ctx, resize{Type: "resize", Rows: rows, Cols: cols})
}

func (c *Conn) send(ctx context.Context, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	err = c.conn.Write(ctx, websocket.MessageText, data)
	if err != nil && (c.ctx.Err() != nil || errors.Is(err, net.ErrClosed)) {
		return net.ErrClosed
	}
	return err
}

// Close disconnects. The terminal keeps running: end it with
// SandboxTerminal.Kill.
func (c *Conn) Close() error {
	c.cancel()
	// The error is only that it was closed already.
	_ = c.conn.CloseNow()
	return nil
}
