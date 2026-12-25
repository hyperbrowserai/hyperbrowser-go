// Package filewatch follows changes to a sandbox's files as they happen.
//
//	watch, err := sandbox.Files.Watch(ctx, "/app", hyperbrowser.SandboxFileWatchParams{})
//	// ...
//	defer watch.Stop(ctx)
//	for event, err := range filewatch.Events(ctx, watch, filewatch.EventsParams{}) {
//		if err != nil {
//			return err
//		}
//		fmt.Println(event.Change(), event.Path)
//	}
package filewatch

import (
	"context"
	"iter"
	"net/http"

	hyperbrowser "github.com/hyperbrowserai/hyperbrowser-go"
	"github.com/hyperbrowserai/hyperbrowser-go/internal/transport"
	"github.com/hyperbrowserai/hyperbrowser-go/internal/ws"
)

// EventsParams are options for Events.
type EventsParams struct {
	// Cursor skips changes up to and including this Seq, to go on where an
	// earlier loop stopped. When the sandbox no longer has the next one, the
	// error's Code is "replay_window_expired".
	Cursor *int64
}

type message struct {
	Type   string                             `json:"type"`
	Event  hyperbrowser.SandboxFileWatchEvent `json:"event"`
	Status hyperbrowser.SandboxFileWatchInfo  `json:"status"`
	Error  string                             `json:"error"`
	Code   string                             `json:"code"`
}

// Events iterates over the changes that a watch records, until the watch is
// stopped. Leaving the loop disconnects and does not stop the watch.
func Events(
	ctx context.Context, watch *hyperbrowser.SandboxFileWatch, params EventsParams,
) iter.Seq2[hyperbrowser.SandboxFileWatchEvent, error] {
	return func(yield func(hyperbrowser.SandboxFileWatchEvent, error) bool) {
		fail := func(err error) { yield(hyperbrowser.SandboxFileWatchEvent{}, err) }
		target, err := watch.RuntimeWebSocket(ctx, params.Cursor)
		if err != nil {
			fail(err)
			return
		}
		conn, err := ws.Dial(ctx, target)
		if err != nil {
			fail(err)
			return
		}
		defer func() { _ = conn.CloseNow() }()
		for {
			var next message
			if err := ws.Read(ctx, conn, &next); err != nil {
				if ctx.Err() != nil {
					fail(transport.Failure(ctx, &transport.Request{
						Service: hyperbrowser.ServiceRuntime, Method: http.MethodGet, URL: target.URL,
					}, ctx.Err()))
					return
				}
				fail(ws.Interrupted("the watch's connection", err))
				return
			}
			switch {
			case next.Error != "":
				failure := &hyperbrowser.Error{
					Code: next.Code, Service: hyperbrowser.ServiceRuntime, Message: next.Error,
				}
				if next.Code == "replay_window_expired" {
					failure.StatusCode = http.StatusGone
				}
				fail(failure)
				return
			case next.Type == "event":
				if !yield(next.Event, nil) {
					return
				}
			case next.Type == "done":
				if next.Status.Error != "" {
					fail(&hyperbrowser.Error{
						Code: "watch_failed", Service: hyperbrowser.ServiceRuntime,
						Message: "the watch ended: " + next.Status.Error,
					})
				}
				return
			}
		}
	}
}
