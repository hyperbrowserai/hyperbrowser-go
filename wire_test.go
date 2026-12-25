package hyperbrowser

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

func readFixture(t *testing.T, name string, value any) {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	noError(t, err)
	noError(t, json.Unmarshal(data, value))
}

// testSandbox returns a running sandbox whose runtime API is at baseURL.
func testSandbox(client *Client, baseURL string) *Sandbox {
	return newSandbox(client.Sandboxes, &SandboxInfo{
		ID: "sbx_123", Status: SandboxStatusActive, Token: "tok",
		Runtime: &SandboxRuntimeTarget{BaseURL: baseURL},
	})
}

// wireCalls make the call that each case of wire_reference.json is about. A
// case without one is explained in skippedWireCases.
var wireCalls = map[string]func(context.Context, *Sandbox) (any, error){
	"sandboxes.create 1": func(ctx context.Context, s *Sandbox) (any, error) {
		return sandboxInfo(s.service.Create(ctx, SandboxCreateParams{
			ImageName: "node", CPU: Int(4), MemoryMiB: Int(4096), DiskMiB: Int(8192), TimeoutMinutes: Int(15),
			EnableRecording: Bool(false), AllowInternetAccess: Bool(false), AllowOut: []string{}, DenyOut: []string{"0.0.0.0/0"},
			ExposedPorts: []SandboxExposeParams{{Port: 3000, Auth: Bool(false)}},
			Mounts:       map[string]SandboxVolumeMount{"/cache": {ID: "vol", Type: VolumeMountTypeReadWrite, Shared: Bool(true)}},
		}))
	},
	"sandboxes.start_from_snapshot 2": func(ctx context.Context, s *Sandbox) (any, error) {
		return sandboxInfo(s.service.Create(ctx, SandboxCreateParams{
			SnapshotName: "snap", SnapshotID: "sid", TimeoutMinutes: Int(20),
		}))
	},
	"sandboxes.get 3": func(ctx context.Context, s *Sandbox) (any, error) {
		return sandboxInfo(s.service.Get(ctx, "sbx_123"))
	},
	"sandboxes.stop 4": func(ctx context.Context, s *Sandbox) (any, error) { return s.Stop(ctx) },
	"sandboxes.list 5": func(ctx context.Context, s *Sandbox) (any, error) {
		return s.service.List(ctx, SandboxListParams{})
	},
	"sandboxes.list 6": func(ctx context.Context, s *Sandbox) (any, error) {
		return s.service.List(ctx, SandboxListParams{
			Status: SandboxStatusCloseError, Start: Ptr(Timestamp(100)), End: Ptr(Timestamp(200)),
			Search: "x y", Page: Int(2), Limit: Int(5),
		})
	},
	"sandboxes.list_images 7": func(ctx context.Context, s *Sandbox) (any, error) {
		return s.service.ListImages(ctx, SandboxImageListParams{})
	},
	"sandboxes.list_images 8": func(ctx context.Context, s *Sandbox) (any, error) {
		return s.service.ListImages(ctx, SandboxImageListParams{
			Search: "node", Sources: []SandboxImageSource{SandboxImageSourceTeam, SandboxImageSourcePublic},
			Page: Int(2), Limit: Int(5),
		})
	},
	"sandboxes.delete_image 9": func(ctx context.Context, s *Sandbox) (any, error) {
		return s.service.DeleteImage(ctx, "img_123")
	},
	"sandboxes.list_snapshots 10": func(ctx context.Context, s *Sandbox) (any, error) {
		return s.service.ListSnapshots(ctx, SandboxSnapshotListParams{
			Statuses: []SandboxSnapshotStatus{SandboxSnapshotStatusCreated}, ImageName: "node", Limit: Int(100),
		})
	},
	"sandboxes.get_snapshot 11": func(ctx context.Context, s *Sandbox) (any, error) {
		snapshot, err := s.service.GetSnapshot(ctx, "sid")
		return map[string]any{"snapshot": snapshot}, err
	},
	"sandboxes.delete_snapshot 12": func(ctx context.Context, s *Sandbox) (any, error) {
		return s.service.DeleteSnapshot(ctx, "sid")
	},
	"sandboxes.create_memory_snapshot 13": func(ctx context.Context, s *Sandbox) (any, error) {
		return s.CreateSnapshot(ctx, SandboxCreateSnapshotParams{SnapshotName: "snap"})
	},
	"sandboxes.update_network 14": func(ctx context.Context, s *Sandbox) (any, error) {
		return s.UpdateNetwork(ctx, SandboxUpdateNetworkParams{AllowInternetAccess: Bool(true)})
	},
	"sandboxes.update_network 15": func(ctx context.Context, s *Sandbox) (any, error) {
		return s.UpdateNetwork(ctx, SandboxUpdateNetworkParams{AllowOut: []string{}, DenyOut: []string{}})
	},
	"sandboxes.update_network 16": func(ctx context.Context, s *Sandbox) (any, error) {
		return s.UpdateNetwork(ctx, SandboxUpdateNetworkParams{
			AllowInternetAccess: Bool(false), AllowOut: []string{"example.com"},
		})
	},
	"sandboxes.expose 17": func(ctx context.Context, s *Sandbox) (any, error) {
		return s.Expose(ctx, SandboxExposeParams{Port: 3000, Auth: Bool(false)})
	},
	"sandboxes.unexpose 18": func(ctx context.Context, s *Sandbox) (any, error) { return s.Unexpose(ctx, 3000) },

	"volumes.create 25": func(ctx context.Context, s *Sandbox) (any, error) {
		return (&VolumesService{s.core}).Create(ctx, VolumeCreateParams{Name: "cache"})
	},
	"volumes.get 26": func(ctx context.Context, s *Sandbox) (any, error) {
		return (&VolumesService{s.core}).Get(ctx, "vol")
	},
	"volumes.list 27": func(ctx context.Context, s *Sandbox) (any, error) {
		return (&VolumesService{s.core}).List(ctx, VolumeListParams{})
	},
	"volumes.list 28": func(ctx context.Context, s *Sandbox) (any, error) {
		return (&VolumesService{s.core}).List(ctx, VolumeListParams{Search: "cache", Page: Int(0), Limit: Int(-1)})
	},
	"volumes.delete 29": func(ctx context.Context, s *Sandbox) (any, error) {
		return (&VolumesService{s.core}).Delete(ctx, "vol")
	},

	"processes.list 30": func(ctx context.Context, s *Sandbox) (any, error) {
		return s.Processes.List(ctx, SandboxProcessListParams{
			Statuses: []SandboxProcessStatus{SandboxProcessStatusRunning, SandboxProcessStatusExited},
			Limit:    Int(10), Cursor: "cur", CreatedAfter: Ptr(Timestamp(100)), CreatedBefore: Ptr(Timestamp(200)),
		})
	},
	"processes.get 31": wireGetProcess,
	"processes.get 32": wireGetProcess,
	"processes.list 33": func(ctx context.Context, s *Sandbox) (any, error) {
		return s.Processes.List(ctx, SandboxProcessListParams{})
	},
	"processHandle.wait 34": func(ctx context.Context, s *Sandbox) (any, error) {
		process := &SandboxProcess{sandbox: s, info: SandboxProcessInfo{ID: "proc_1"}}
		result, err := process.Wait(ctx)
		return map[string]any{"result": result}, err
	},

	"terminalHandle.wait 35": func(ctx context.Context, s *Sandbox) (any, error) {
		return wireTerminal((&SandboxTerminal{sandbox: s, id: "pty_1"}).Wait(ctx, SandboxTerminalGetParams{IncludeOutput: true}))
	},
	"terminalHandle.resize 36": func(ctx context.Context, s *Sandbox) (any, error) {
		return wireTerminal((&SandboxTerminal{sandbox: s, id: "pty_1"}).Resize(ctx, 30, 100))
	},
	"terminalHandle.signal 37": func(ctx context.Context, s *Sandbox) (any, error) {
		return wireTerminal((&SandboxTerminal{sandbox: s, id: "pty_1"}).Signal(ctx, "TERM"))
	},
	"terminal.create 38": func(ctx context.Context, s *Sandbox) (any, error) {
		terminal, err := s.Terminals.Create(ctx, SandboxTerminalCreateParams{
			Command: "bash", UseShell: Bool(false), Rows: 24, Cols: 80, Timeout: 1500 * time.Millisecond,
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"pty": terminal.Info()}, nil
	},
	"terminal.get 39": func(ctx context.Context, s *Sandbox) (any, error) {
		terminal, err := s.Terminals.Get(ctx, "pty_1", SandboxTerminalGetParams{IncludeOutput: true})
		if err != nil {
			return nil, err
		}
		return map[string]any{"pty": terminal.Info()}, nil
	},

	"files.write 40":            wireFiles("", wireWrite),
	"files.move 41":             wireFiles("", wireMove),
	"files.get_watch 42":        wireFiles("", wireGetWatch),
	"files.upload_url 43":       wireFiles("", wirePresignUpload),
	"files.download_url 44":     wireFiles("", wirePresignDownload),
	"files.mkdir 45":            wireFiles("", wireMakeDir),
	"files.delete 46":           wireFiles("", wireDelete),
	"filesRoot.write 47":        wireFiles("root", wireWrite),
	"filesRoot.move 48":         wireFiles("root", wireMove),
	"filesRoot.get_watch 49":    wireFiles("root", wireGetWatch),
	"filesRoot.upload_url 50":   wireFiles("root", wirePresignUpload),
	"filesRoot.download_url 51": wireFiles("root", wirePresignDownload),
	"filesRoot.mkdir 52":        wireFiles("root", wireMakeDir),
	"filesRoot.delete 53":       wireFiles("root", wireDelete),
}

func wireGetProcess(ctx context.Context, s *Sandbox) (any, error) {
	process, err := s.Processes.Get(ctx, "p1")
	if err != nil {
		return nil, err
	}
	return map[string]any{"process": process.Info()}, nil
}

func wireTerminal(info *SandboxTerminalInfo, err error) (any, error) {
	return map[string]any{"pty": info}, err
}

func wireFiles(
	user string, call func(context.Context, *SandboxFiles) (any, error),
) func(context.Context, *Sandbox) (any, error) {
	return func(ctx context.Context, s *Sandbox) (any, error) { return call(ctx, s.Files.WithRunAs(user)) }
}

func wireWrite(ctx context.Context, files *SandboxFiles) (any, error) {
	result, err := files.WriteFiles(ctx, []SandboxFileWriteEntry{
		{Path: "/tmp/a", Data: []byte("a"), Append: true, Mode: "600"},
	})
	return map[string]any{"files": result}, err
}

func wireMove(ctx context.Context, files *SandboxFiles) (any, error) {
	result, err := files.Move(ctx, SandboxFileMoveParams{Source: "/a", Destination: "/b", Overwrite: Bool(false)})
	return map[string]any{"entry": result}, err
}

func wireGetWatch(ctx context.Context, files *SandboxFiles) (any, error) {
	watch, err := files.GetWatch(ctx, "watch_1", SandboxFileGetWatchParams{IncludeEvents: true})
	if err != nil {
		return nil, err
	}
	return map[string]any{"watch": watch.Info}, nil
}

func wirePresignUpload(ctx context.Context, files *SandboxFiles) (any, error) {
	return files.PresignUpload(ctx, "/tmp/a", SandboxPresignParams{ExpiresInSeconds: Int(60), OneTime: Bool(false)})
}

func wirePresignDownload(ctx context.Context, files *SandboxFiles) (any, error) {
	return files.PresignDownload(ctx, "/tmp/a", SandboxPresignParams{ExpiresInSeconds: Int(30), OneTime: Bool(true)})
}

func wireMakeDir(ctx context.Context, files *SandboxFiles) (any, error) {
	created, err := files.MakeDir(ctx, "/dir", SandboxFileMakeDirParams{Parents: Bool(false), Mode: "750"})
	return map[string]any{"created": created, "path": "/dir"}, err
}

func wireDelete(ctx context.Context, files *SandboxFiles) (any, error) {
	return struct{}{}, files.Delete(ctx, "/dir", SandboxFileDeleteParams{Recursive: Bool(false)})
}

// TestWireReference sends the same requests as the Python and Node SDKs, which
// both pass the same cases.
func TestWireReference(t *testing.T) {
	var cases []struct {
		Name     string
		Requests []struct {
			Method string
			Path   string
			Query  map[string][]string
			Body   any
			Reply  json.RawMessage
		}
	}
	readFixture(t, "wire_reference.json", &cases)
	ran := 0
	for _, test := range cases {
		t.Run(test.Name, func(t *testing.T) {
			if strings.Contains(test.Name, "image_build") || strings.Contains(test.Name, "reuse_docker_image") {
				t.Skip("the Go SDK does not build images")
			}
			ran++
			call := wireCalls[test.Name]
			if call == nil {
				t.Fatal("this case has no call")
			}
			// Go, like Node, leaves out Python's extra GET after an expose.
			want := test.Requests[0]
			api := newFakeAPI(t, reply{Body: snakeCaseProcess(string(want.Reply), test.Name)})
			result, err := call(context.Background(), testSandbox(api.client(), api.URL))
			noError(t, err)

			requests := api.received()
			if len(requests) != 1 {
				t.Fatalf("sent %d requests, want 1", len(requests))
			}
			got := requests[0]
			if got.Method != want.Method || got.Path != want.Path {
				t.Errorf("request = %s %s, want %s %s", got.Method, got.Path, want.Method, want.Path)
			}
			query, err := url.ParseQuery(got.Query)
			noError(t, err)
			for name, values := range want.Query {
				if name == "includeOutput" || name == "includeEvents" {
					// Python writes True. The sandbox accepts both.
					want.Query[name] = []string{strings.ToLower(values[0])}
				}
			}
			if !reflect.DeepEqual(map[string][]string(query), want.Query) {
				t.Errorf("query = %v, want %v", query, want.Query)
			}
			var body any
			if got.Body != "" {
				body = decodeJSON(t, got.Body)
			}
			if strings.Contains(test.Name, ".wait ") {
				// How long to wait comes from the context in Go.
				for _, value := range []any{body, want.Body} {
					delete(value.(map[string]any), "timeoutMs")
					delete(value.(map[string]any), "timeout_sec")
				}
			}
			if !reflect.DeepEqual(body, want.Body) {
				t.Errorf("body = %v\nwant %v", body, want.Body)
			}
			encoded, err := json.Marshal(result)
			noError(t, err)
			checkContains(t, "result", decodeJSON(t, string(encoded)),
				modeled(decodeJSON(t, snakeCaseProcess(string(want.Reply), test.Name))))
		})
	}
	if ran != len(wireCalls) {
		t.Errorf("ran %d cases, but there are %d calls", ran, len(wireCalls))
	}
}

// snakeCaseProcess renames the older field names that some replies about
// processes use. The API has not sent them since sandboxes left beta.
func snakeCaseProcess(reply, name string) string {
	if !strings.HasPrefix(name, "process") {
		return reply
	}
	if strings.Contains(reply, "exit_code") {
		// This one has both.
		return regexp.MustCompile(`"startedAt":\s*1,`).ReplaceAllString(reply, "")
	}
	return strings.NewReplacer("exitCode", "exit_code", "startedAt", "started_at", "completedAt", "completed_at").Replace(reply)
}

// modeled leaves out what the Go types leave to RawJSON, which is mostly nulls,
// and turns the sizes that are sent as text into numbers.
func modeled(value any) any {
	switch value := value.(type) {
	case map[string]any:
		result := map[string]any{}
		for name, member := range value {
			switch name {
			case "dataConsumed", "proxyDataConsumed", "usageType":
				continue
			case "size", "transferAmount":
				if text, ok := member.(string); ok {
					member = json.Number(text)
					number, _ := member.(json.Number).Float64()
					member = number
				}
			}
			if member != nil {
				result[name] = modeled(member)
			}
		}
		return result
	case []any:
		for i := range value {
			value[i] = modeled(value[i])
		}
	}
	return value
}

// TestProcessReference collects the output of recorded event streams the way
// the Python and Node SDKs do.
func TestProcessReference(t *testing.T) {
	var fixture struct {
		Processes []struct {
			Name   string
			Events []struct {
				Event string
				Data  json.RawMessage
			}
			Expected struct {
				Stdout, Stderr string
				ExitCode       *int
				LastSeq        *int64
			}
			Error *struct {
				Code    string
				Details map[string]any
			}
		}
	}
	readFixture(t, "process_reference.json", &fixture)
	if len(fixture.Processes) < 80 {
		t.Fatalf("only %d cases", len(fixture.Processes))
	}
	for _, test := range fixture.Processes {
		if test.Error != nil && test.Error.Code == "output_limit_exceeded" {
			continue // Exec has no limit.
		}
		t.Run(test.Name, func(t *testing.T) {
			var stream strings.Builder
			stream.WriteString("event: started\ndata: {\"id\":\"p\",\"status\":\"running\"}\n\n")
			for _, event := range test.Events {
				stream.WriteString("event: " + event.Event + "\ndata: " + string(event.Data) + "\n\n")
			}
			api := newFakeAPI(t, reply{ContentType: "text/event-stream", Body: stream.String()})
			result, err := testSandbox(api.client(), api.URL).
				Exec(context.Background(), SandboxExecParams{Command: "x"})
			if test.Error != nil {
				got := checkError(t, err, test.Error.Code, "")
				checkContains(t, "details", decodeJSON(t, string(got.Details)), any(test.Error.Details))
				return
			}
			noError(t, err)
			if !sameText(result.Stdout, test.Expected.Stdout) {
				t.Errorf("stdout = %q, want %q", result.Stdout, test.Expected.Stdout)
			}
			if !sameText(result.Stderr, test.Expected.Stderr) {
				t.Errorf("stderr = %q, want %q", result.Stderr, test.Expected.Stderr)
			}
			if !reflect.DeepEqual(result.ExitCode, test.Expected.ExitCode) || !reflect.DeepEqual(result.LastSeq, test.Expected.LastSeq) {
				t.Errorf("exit code, last seq = %v, %v", result.ExitCode, result.LastSeq)
			}
		})
	}
}

// sameText compares output that Go keeps byte for byte with output that the
// other SDKs decoded, which replaces invalid bytes. How many bytes become one
// replacement differs between decoders, so runs of them count as one.
func sameText(raw, decoded string) bool {
	collapse := func(text string) string {
		for strings.Contains(text, "\uFFFD\uFFFD") {
			text = strings.ReplaceAll(text, "\uFFFD\uFFFD", "\uFFFD")
		}
		return text
	}
	return collapse(strings.ToValidUTF8(raw, "\uFFFD")) == collapse(decoded)
}
