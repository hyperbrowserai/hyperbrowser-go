package sse

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

// chunkReader returns one chunk per Read, and then stays open if it is told to.
type chunkReader struct{ chunks [][]byte }

func (r *chunkReader) Read(p []byte) (int, error) {
	if len(r.chunks) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.chunks[0])
	if r.chunks[0] = r.chunks[0][n:]; len(r.chunks[0]) == 0 {
		r.chunks = r.chunks[1:]
	}
	return n, nil
}

// TestReference reads the streams that the Python and Node SDKs are tested
// with.
func TestReference(t *testing.T) {
	data, err := os.ReadFile("testdata/reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name     string
		Chunks   []string
		Expected []struct {
			Event string
			Data  any
			ID    *string
		}
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, test := range cases {
		t.Run(test.Name, func(t *testing.T) {
			in := &chunkReader{}
			for _, chunk := range test.Chunks {
				decoded, err := hex.DecodeString(chunk)
				if err != nil {
					t.Fatal(err)
				}
				in.chunks = append(in.chunks, decoded)
			}
			reader := NewReader(in)
			for i, want := range test.Expected {
				event, err := reader.Next()
				if err != nil {
					t.Fatalf("event %d: %v", i, err)
				}
				var value any
				if json.Unmarshal(event.Data, &value) != nil {
					// The other SDKs replace invalid bytes.
					value = strings.ToValidUTF8(string(event.Data), "\uFFFD")
				}
				if event.Name != want.Event || !reflect.DeepEqual(value, want.Data) || !reflect.DeepEqual(event.ID, want.ID) {
					t.Errorf("event %d = %s %q, want %+v", i, event.Name, event.Data, want)
				}
			}
			if event, err := reader.Next(); !errors.Is(err, io.EOF) {
				t.Errorf("after the last event: %+v, %v", event, err)
			}
		})
	}
}

// TestNextDoesNotWait checks that an event is returned once its blank line has
// arrived, even if that ends with a bare CR.
func TestNextDoesNotWait(t *testing.T) {
	for _, end := range []string{"\n", "\r\n", "\r"} {
		in, out := io.Pipe()
		go func() { _, _ = io.WriteString(out, "data: a"+end+end) }()
		event, err := NewReader(in).Next()
		if err != nil || string(event.Data) != "a" {
			t.Errorf("with %q: %+v, %v", end, event, err)
		}
		out.Close()
	}
}

func TestLongLine(t *testing.T) {
	long := strings.Repeat("x", 1<<20)
	event, err := NewReader(strings.NewReader("data: " + long + "\n\n")).Next()
	if err != nil || string(event.Data) != long {
		t.Errorf("read %d bytes, %v", len(event.Data), err)
	}
}
