// Package sse reads server-sent events.
package sse

import (
	"bufio"
	"bytes"
	"errors"
	"io"
)

// Event is one server-sent event.
type Event struct {
	// Name is "message" unless the server named the event.
	Name string
	// Data joins the event's data lines with newlines.
	Data []byte
	// ID is nil when the event has none.
	ID *string
}

// Reader reads events from a stream.
type Reader struct {
	in *bufio.Reader
	// skipLF drops the second half of a CRLF. A bare CR also ends a line, so
	// the line is used without waiting to see what follows it.
	skipLF bool

	name    string
	id      *string
	data    []byte
	hasData bool
	done    bool
}

// NewReader returns a Reader for a text/event-stream body.
func NewReader(in io.Reader) *Reader {
	return &Reader{in: bufio.NewReader(in)}
}

// Next returns the next event, or io.EOF after the last one. An event that the
// stream ends in the middle of is still returned.
func (r *Reader) Next() (*Event, error) {
	for !r.done {
		line, err := r.readLine()
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		if errors.Is(err, io.EOF) {
			r.done = true
			if len(line) > 0 {
				r.field(line)
			}
			line = nil
		}
		if len(line) > 0 {
			r.field(line)
			continue
		}
		if event := r.flush(); event != nil {
			return event, nil
		}
	}
	return nil, io.EOF
}

func (r *Reader) readLine() ([]byte, error) {
	var line []byte
	for {
		b, err := r.in.ReadByte()
		if err != nil {
			return line, err
		}
		if r.skipLF {
			r.skipLF = false
			if b == '\n' {
				continue
			}
		}
		if b == '\r' || b == '\n' {
			r.skipLF = b == '\r'
			return line, nil
		}
		line = append(line, b)
	}
}

func (r *Reader) field(line []byte) {
	// A line that starts with a colon is a comment, used as a keepalive.
	if line[0] == ':' {
		return
	}
	name, value, _ := bytes.Cut(line, []byte(":"))
	value = bytes.TrimLeft(value, " ")
	switch string(name) {
	case "event":
		r.name = string(value)
	case "data":
		if r.hasData {
			r.data = append(r.data, '\n')
		}
		r.data = append(r.data, value...)
		r.hasData = true
	case "id":
		id := string(value)
		r.id = &id
	}
}

func (r *Reader) flush() *Event {
	if !r.hasData && r.name == "" && r.id == nil {
		return nil
	}
	event := &Event{Name: r.name, Data: r.data, ID: r.id}
	if event.Name == "" {
		event.Name = "message"
	}
	r.name, r.id, r.data, r.hasData = "", nil, nil, false
	return event
}
