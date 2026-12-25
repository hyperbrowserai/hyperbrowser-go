package hyperbrowser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/hyperbrowserai/hyperbrowser-go/option"
)

// serve starts a server with these handlers and a sandbox that uses it for both
// the API and its runtime.
func serve(t *testing.T, handlers map[string]http.HandlerFunc, opts ...option.Option) *Sandbox {
	t.Helper()
	mux := http.NewServeMux()
	for pattern, handler := range handlers {
		mux.HandleFunc(pattern, handler)
	}
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return testSandbox(testClient(server.URL, opts...), server.URL)
}

func answer(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }
}

// events writes server-sent events and sends each at once.
func events(w http.ResponseWriter, lines ...string) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	for _, line := range lines {
		name, data, _ := strings.Cut(line, " ")
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, data)
	}
	w.(http.Flusher).Flush()
}

const (
	started = `started {"id":"proc_1","status":"running","command":"x","started_at":1}`
	exited  = `{"id":"proc_1","status":"exited","exit_code":0,"started_at":1,"completed_at":2,"last_seq":%d}`
)

func output(seq int, stream, text string) string {
	return fmt.Sprintf(`output {"seq":%d,"stream":%q,"data":%q,"timestamp":5}`, seq, stream, text)
}

func TestSandboxRuntimeTarget(t *testing.T) {
	for base, want := range map[string]string{
		"https://sbx.example.com":                  "https://sbx.example.com/sandbox/files",
		"https://r.example.com/sandbox/sbx_1/":     "https://r.example.com/sandbox/sbx_1/files",
		"https://r.example.com:8443/sandbox/s?x=1": "https://r.example.com:8443/sandbox/s/files",
	} {
		target, err := runtimeTarget(base, "/sandbox/files")
		noError(t, err)
		if target != want {
			t.Errorf("runtimeTarget(%q) = %q", base, target)
		}
	}
	_, err := runtimeTarget("nowhere", "/sandbox")
	checkError(t, err, "invalid_response", "runtime URL")
}

func TestSandboxExposedURL(t *testing.T) {
	for _, test := range []struct{ base, host, want string }{
		{"https://r.example.com/sandbox/sbx_1", "", "https://3000-sbx_1.r.example.com/"},
		{"https://r.example.com:8443", "https://r.example.com/sandbox/sbx_1", "https://3000-sbx_1.r.example.com:8443/"},
		{"https://sbx_1.example.com", "sbx_1.example.com", "https://3000-sbx_1.example.com/"},
		{"https://sbx_1.example.com", "", "https://3000-sbx_1.example.com/"},
	} {
		sandbox := newSandbox(testClient("http://localhost").Sandboxes, &SandboxInfo{
			Runtime: &SandboxRuntimeTarget{BaseURL: test.base, Host: test.host},
		})
		got, err := sandbox.ExposedURL(3000)
		noError(t, err)
		if got != test.want {
			t.Errorf("ExposedURL with %q and %q = %q, want %q", test.base, test.host, got, test.want)
		}
	}
}

func TestSandboxExposeTracksPorts(t *testing.T) {
	sandbox := serve(t, map[string]http.HandlerFunc{
		"POST /api/sandbox/sbx_123/expose": func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(w, r.Body)
		},
		"POST /api/sandbox/sbx_123/unexpose": answer(`{"port":3000,"exposed":false}`),
	})
	for _, port := range []int{8080, 3000, 8080} {
		exposed, err := sandbox.Expose(ctx, SandboxExposeParams{Port: port, Auth: Bool(true)})
		noError(t, err)
		if !exposed.Auth || !strings.Contains(exposed.URL, fmt.Sprintf("//%d-", port)) {
			t.Errorf("exposed = %+v", exposed)
		}
	}
	if ports := sandbox.Info().ExposedPorts; len(ports) != 2 || ports[0].Port != 3000 {
		t.Errorf("ports = %+v", ports)
	}
	_, err := sandbox.Unexpose(ctx, 3000)
	noError(t, err)
	if ports := sandbox.Info().ExposedPorts; len(ports) != 1 || ports[0].Port != 8080 {
		t.Errorf("ports = %+v", ports)
	}
}

// tokenServer accepts only the token "new", which a refresh returns.
func tokenServer(t *testing.T) (sandbox *Sandbox, refreshes *int, seen *[]string) {
	refreshes, seen = new(int), new([]string)
	var url string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/sandbox/sbx_123" {
			*refreshes++
			_, _ = fmt.Fprintf(w, `{"id":"sbx_123","status":"active","token":"new","runtime":{"baseUrl":%q}}`, url)
			return
		}
		*seen = append(*seen, r.Header.Get("Authorization"))
		if r.Header.Get("X-Api-Key") != "" {
			t.Error("the API key was sent to the sandbox")
		}
		_, _ = io.Copy(io.Discard, r.Body)
		if r.Header.Get("Authorization") != "Bearer new" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"created":true}`)
	}))
	t.Cleanup(server.Close)
	url = server.URL
	return testSandbox(testClient(url), url), refreshes, seen
}

func TestSandboxTokenRefresh(t *testing.T) {
	t.Run("after a rejection", func(t *testing.T) {
		sandbox, refreshes, seen := tokenServer(t)
		created, err := sandbox.Files.MakeDir(ctx, "/a", SandboxFileMakeDirParams{})
		noError(t, err)
		if !created || *refreshes != 1 || strings.Join(*seen, ",") != "Bearer tok,Bearer new" {
			t.Errorf("created = %v, refreshes = %d, seen = %v", created, *refreshes, *seen)
		}
		_, err = sandbox.Files.MakeDir(ctx, "/b", SandboxFileMakeDirParams{})
		noError(t, err)
		if *refreshes != 1 {
			t.Error("the new token was not kept")
		}
	})
	t.Run("before it expires", func(t *testing.T) {
		sandbox, refreshes, seen := tokenServer(t)
		now := time.Now()
		sandbox.core.now = func() time.Time { return now }
		sandbox.update(func(info *SandboxInfo) { info.TokenExpiresAt = Ptr(now.Add(59 * time.Second)) })
		_, err := sandbox.Files.MakeDir(ctx, "/a", SandboxFileMakeDirParams{})
		noError(t, err)
		if *refreshes != 1 || len(*seen) != 1 {
			t.Errorf("refreshes = %d, seen = %v", *refreshes, *seen)
		}
	})
	t.Run("an upload is not repeated", func(t *testing.T) {
		sandbox, _, seen := tokenServer(t)
		_, err := sandbox.Files.Upload(ctx, "/a", strings.NewReader("data"))
		checkError(t, err, "stream_not_replayable", "")
		if len(*seen) != 1 {
			t.Errorf("sent %d uploads", len(*seen))
		}
	})
}

func TestSandboxNotRunning(t *testing.T) {
	api := newFakeAPI(t, reply{Body: successReply})
	sandbox := testSandbox(api.client(), api.URL)
	_, err := sandbox.Stop(ctx)
	noError(t, err)
	_, err = sandbox.Exec(ctx, SandboxExecParams{Command: "ls"})
	if got := checkError(t, err, "sandbox_not_running", "sbx_123"); got.StatusCode != http.StatusConflict {
		t.Errorf("error = %+v", got)
	}
	if n := len(api.received()); n != 1 {
		t.Errorf("sent %d requests, want 1", n)
	}
	sandbox.update(func(info *SandboxInfo) { info.Status = SandboxStatusProvisioning })
	_, err = sandbox.RuntimeSession(ctx)
	checkError(t, err, "sandbox_not_running", "WaitUntilReady")
}

func TestSandboxWaitUntilReady(t *testing.T) {
	info := func(status string, ready bool) reply {
		return reply{Body: fmt.Sprintf(
			`{"id":"sbx_123","status":%q,"ready":%v,"token":"t","runtime":{"baseUrl":"https://r"},"closeReason":"no capacity"}`, status, ready)}
	}
	starting := func(replies ...reply) (*Sandbox, *fakeAPI, *[]time.Duration) {
		api := newFakeAPI(t, replies...)
		client := api.client(option.WithMaxRetries(0))
		delays := new([]time.Duration)
		client.Team.core.sleep = func(ctx context.Context, d time.Duration) error {
			*delays = append(*delays, d)
			return ctx.Err()
		}
		return newSandbox(client.Sandboxes, &SandboxInfo{ID: "sbx_123", Status: SandboxStatusProvisioning}), api, delays
	}
	t.Run("ready in the end", func(t *testing.T) {
		sandbox, _, delays := starting(info("provisioning", false), reply{Status: 503}, info("active", false), info("active", true))
		noError(t, sandbox.WaitUntilReady(ctx))
		if fmt.Sprint(*delays) != "[3s 6s 12s 15s]" {
			t.Errorf("delays = %v", *delays)
		}
	})
	t.Run("already ready", func(t *testing.T) {
		api := newFakeAPI(t)
		noError(t, testSandbox(api.client(), "https://r").WaitUntilReady(ctx))
		if len(api.received()) != 0 {
			t.Error("a request was sent")
		}
	})
	t.Run("ended first", func(t *testing.T) {
		sandbox, _, _ := starting(info("error", false))
		checkError(t, sandbox.WaitUntilReady(ctx), "sandbox_not_running", "no capacity")
	})
	t.Run("a permanent error", func(t *testing.T) {
		sandbox, _, _ := starting(reply{Status: 404, Body: `{"message":"gone"}`})
		checkError(t, sandbox.WaitUntilReady(ctx), "", "gone")
	})
	t.Run("a deadline", func(t *testing.T) {
		sandbox, _, _ := starting(info("provisioning", false))
		short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
		defer cancel()
		err := sandbox.WaitUntilReady(short)
		checkError(t, err, "wait_timeout", "sbx_123")
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("error = %v", err)
		}
	})
}

func TestSandboxCreateChecks(t *testing.T) {
	api := newFakeAPI(t)
	secret := map[string]SecretReference{"A": SecretRef("a")}
	for name, params := range map[string]SandboxCreateParams{
		"nothing to start from":     {},
		"two things to start from":  {ImageName: "node", SnapshotName: "s"},
		"an image ID alone":         {ImageID: "i"},
		"a snapshot ID alone":       {ImageName: "node", SnapshotID: "i"},
		"no CPU":                    {ImageName: "node", CPU: Int(0)},
		"a CPU with a snapshot":     {SnapshotName: "s", CPU: Int(2)},
		"a disk on Linux":           {DiskID: "d"},
		"a snapshot on macOS":       {RuntimeClass: SandboxRuntimeClassMacOS, SnapshotName: "s"},
		"a disk and an image":       {RuntimeClass: SandboxRuntimeClassMacOS, ImageName: "i", DiskID: "d"},
		"secrets with a snapshot":   {SnapshotName: "s", Secrets: secret},
		"a bad secret name":         {ImageName: "node", Secrets: map[string]SecretReference{"A": SecretRef("a b")}},
		"a bad variable name":       {ImageName: "node", Secrets: map[string]SecretReference{"A-B": SecretRef("a")}},
		"version 0":                 {ImageName: "node", Secrets: map[string]SecretReference{"A": {Name: "a", Version: Int(0)}}},
		"an envelope of no version": {ImageName: "node", Secrets: map[string]SecretReference{"A": {Name: "a", Unwrapped: "e"}}},
		"a bad vault name":          {ImageName: "node", Vault: VaultRef("")},
		"a bad 1Password token":     {ImageName: "node", OnePassword: &OnePasswordSource{}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := api.client().Sandboxes.Create(ctx, params)
			checkError(t, err, "invalid_request", "")
		})
	}
	if n := len(api.received()); n != 0 {
		t.Errorf("sent %d requests, want none", n)
	}
}

func TestSandboxCreateWithSecretsOutcomeUnknown(t *testing.T) {
	params := SandboxCreateParams{ImageName: "node", Secrets: map[string]SecretReference{"A": SecretRef("a")}}
	create := func(answer reply, params SandboxCreateParams) error {
		_, err := newFakeAPI(t, answer).client().Sandboxes.Create(ctx, params)
		return err
	}
	checkError(t, create(reply{Status: 502, Body: "<html>"}, params), "secret_process_outcome_unknown", "list the sandboxes")
	checkError(t, create(reply{Body: "{}"}, params), "secret_process_outcome_unknown", "no sandbox ID")
	checkError(t, create(reply{Status: 500, Body: `{"message":"no"}`}, params), "", "no")
	checkError(t, create(reply{Status: 502}, SandboxCreateParams{ImageName: "node"}), "", "502")

	closed := httptest.NewServer(nil)
	closed.Close()
	_, err := testClient(closed.URL).Sandboxes.Create(ctx, params)
	if got := checkError(t, err, "", "refused"); !got.Retryable {
		t.Errorf("error = %+v", got)
	}
}

func TestExec(t *testing.T) {
	var body, accept string
	sandbox := serve(t, map[string]http.HandlerFunc{
		"POST /sandbox/processes": func(w http.ResponseWriter, r *http.Request) {
			data, _ := io.ReadAll(r.Body)
			body, accept = string(data), r.Header.Get("Accept")
			events(w, started, output(1, "stdout", "a\n"), "keepalive {}", output(2, "stderr", "b"), output(3, "system", "c"),
				`done {"id":"proc_1","status":"failed","exit_code":3,"last_seq":3}`)
		},
	})
	result, err := sandbox.Exec(ctx, SandboxExecParams{
		Command: ShellCommand("echo", "it's", "a b"), Dir: "/app", Env: map[string]string{"A": "1"},
		Timeout: 1500*time.Millisecond + 1, RunAs: "root",
	})
	noError(t, err)
	if result.Stdout != "a\n" || result.Stderr != "bc" || result.Success() || *result.ExitCode != 3 {
		t.Errorf("result = %+v", result)
	}
	if accept != "text/event-stream" {
		t.Errorf("accept = %q", accept)
	}
	checkJSON(t, "body", body, `{"command":"echo 'it'\"'\"'s' 'a b'","cwd":"/app","env":{"A":"1"},"timeoutMs":1501,"runAs":"root"}`)
}

func TestExecChecks(t *testing.T) {
	sandbox := testSandbox(testClient("http://localhost"), "http://localhost")
	secrets := map[string]SecretReference{"A": SecretRef("a")}
	for _, params := range []SandboxExecParams{
		{}, {Command: "x", Timeout: -1}, {Command: "x", MaxOutputBytes: -1},
		{Command: "x", Secrets: secrets, Timeout: 25 * time.Hour},
		{Command: "x", Secrets: secrets, Env: map[string]string{"A": "1"}},
	} {
		_, err := sandbox.Exec(ctx, params)
		checkError(t, err, "invalid_request", "")
	}
}

func TestProcessStart(t *testing.T) {
	var sent []string
	record := func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		sent = append(sent, r.Header.Get("Accept")+string(data))
		_, _ = io.WriteString(w, `{"process":{"id":"proc_1","status":"running"}}`)
	}
	sandbox := serve(t, map[string]http.HandlerFunc{
		"POST /sandbox/processes":               record,
		"POST /sandbox/processes/proc_1/stdin":  record,
		"POST /sandbox/processes/proc_1/signal": record,
	})
	process, err := sandbox.Processes.Start(ctx, SandboxExecParams{Command: "x"})
	noError(t, err)
	if process.ID() != "proc_1" || process.Info().Status != SandboxProcessStatusRunning {
		t.Errorf("process = %+v", process.Info())
	}
	noError(t, process.WriteStdin(ctx, []byte{0xff}))
	noError(t, process.CloseStdin(ctx))
	noError(t, process.Signal(ctx, "INT"))
	if got := strings.Join(sent, ""); got != `{"command":"x"}{"data":"/w==","encoding":"base64"}{"eof":true}{"signal":"INT"}` {
		t.Errorf("sent = %s", got)
	}
}

func TestExecFailures(t *testing.T) {
	exec := func(ctx context.Context, handler http.HandlerFunc, opts ...option.Option) error {
		sandbox := serve(t, map[string]http.HandlerFunc{"POST /sandbox/processes": handler}, opts...)
		_, err := sandbox.Exec(ctx, SandboxExecParams{Command: "x"})
		return err
	}
	got := checkError(t, exec(ctx, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "too many processes", http.StatusTooManyRequests)
	}), "", "too many processes")
	if got.Service != ServiceRuntime || got.Path != "/sandbox/processes" {
		t.Errorf("error = %+v", got)
	}
	hang := func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}
	checkError(t, exec(ctx, hang, option.WithTimeout(20*time.Millisecond)), "stream_idle_timeout", "")
	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	checkError(t, exec(short, hang), "request_aborted", "deadline")
}

func TestProcessStreamEndsEarly(t *testing.T) {
	sandbox := serve(t, map[string]http.HandlerFunc{
		"POST /sandbox/processes": func(w http.ResponseWriter, _ *http.Request) {
			events(w, started, output(1, "stdout", "a"))
		},
	})
	_, err := sandbox.Exec(ctx, SandboxExecParams{Command: "x"})
	checkError(t, err, "incomplete_output", "before the command did")
}

func TestExistingProcess(t *testing.T) {
	waits := 0
	var streamQuery string
	sandbox := serve(t, map[string]http.HandlerFunc{
		"GET /sandbox/processes/proc_1":    answer(`{"process":{"id":"proc_1","status":"running"}}`),
		"DELETE /sandbox/processes/proc_1": answer(`{"process":{"id":"proc_1","status":"running"}}`),
		"POST /sandbox/processes/proc_1/wait": func(w http.ResponseWriter, _ *http.Request) {
			if waits++; waits < 3 {
				http.Error(w, "still running", http.StatusRequestTimeout)
				return
			}
			_, _ = io.WriteString(w, `{"result":{"id":"proc_1","status":"killed","stdout":"a","output_truncated":true}}`)
		},
		"GET /sandbox/processes/proc_1/stream": func(w http.ResponseWriter, r *http.Request) {
			streamQuery = r.URL.RawQuery
			events(w, output(4, "stdout", "x"), "done "+fmt.Sprintf(exited, 4))
		},
	})
	process, err := sandbox.Processes.Get(ctx, "proc_1")
	noError(t, err)
	var got []string
	for event, err := range process.Stream(ctx, SandboxProcessStreamParams{FromSeq: 4}) {
		noError(t, err)
		got = append(got, string(event.Type)+event.Data)
	}
	if strings.Join(got, ",") != "stdoutx,exit" || streamQuery != "from_seq=4" {
		t.Errorf("events = %v, query = %s", got, streamQuery)
	}
	result, err := process.Kill(ctx)
	checkError(t, err, "incomplete_output", "no longer has all")
	if waits != 3 || result == nil || result.Stdout != "a" || process.Info().Status != SandboxProcessStatusKilled {
		t.Errorf("result = %+v after %d waits", result, waits)
	}
	_, err = process.Refresh(ctx)
	noError(t, err)
	if process.Info().Status != SandboxProcessStatusRunning {
		t.Error("the refresh was not kept")
	}
}

func TestProcessesAll(t *testing.T) {
	api := newFakeAPI(t, reply{Body: `{"data":[{"id":"a"}],"next_cursor":"c1"}`}, reply{Body: `{"data":[{"id":"b"}],"next_cursor":null}`})
	ids, err := collect(testSandbox(api.client(), api.URL).Processes.All(ctx, SandboxProcessListParams{}),
		func(p SandboxProcessInfo) string { return p.ID })
	noError(t, err)
	if requests := api.received(); strings.Join(ids, "") != "ab" || requests[1].Query != "cursor=c1" {
		t.Errorf("items = %v, requests = %v", ids, requests)
	}
}

func TestExecWithSecrets(t *testing.T) {
	params := SandboxExecParams{Command: "deploy", Secrets: map[string]SecretReference{"A": {Name: "a", Version: Int(2)}}}
	var calls []string
	var startBody string
	handlers := map[string]http.HandlerFunc{
		"POST /api/sandbox/sbx_123/processes": func(w http.ResponseWriter, r *http.Request) {
			data, _ := io.ReadAll(r.Body)
			startBody = string(data)
			_, _ = io.WriteString(w, `{"process":{"id":"proc_1","status":"running"},"secrets":[{"env":"A","name":"a","version":2}]}`)
		},
		"POST /sandbox/processes/proc_1/stdin": func(w http.ResponseWriter, _ *http.Request) {
			calls = append(calls, "stdin")
			http.Error(w, "process has exited", http.StatusConflict)
		},
		"POST /sandbox/processes/proc_1/wait": func(w http.ResponseWriter, _ *http.Request) {
			calls = append(calls, "wait")
			_, _ = io.WriteString(w, `{"result":{"id":"proc_1","status":"exited","exit_code":0,"stdout":"done"}}`)
		},
	}
	result, err := serve(t, handlers).Exec(ctx, params)
	noError(t, err)
	if result.Stdout != "done" || strings.Join(calls, ",") != "stdin,wait" {
		t.Errorf("result = %+v, calls = %v", result, calls)
	}
	checkJSON(t, "body", startBody, `{"command":"deploy","secrets":{"A":{"name":"a","version":2}}}`)

	process, err := serve(t, handlers).Processes.Start(ctx, params)
	noError(t, err)
	if len(process.Secrets) != 1 || process.Secrets[0].Env != "A" {
		t.Errorf("secrets = %+v", process.Secrets)
	}

	handlers["POST /sandbox/processes/proc_1/wait"] = func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "lost", http.StatusBadGateway)
	}
	_, err = serve(t, handlers).Exec(ctx, params)
	checkJSON(t, "details", string(checkError(t, err, "secret_process_failed", "proc_1").Details),
		`{"sandboxId":"sbx_123","processId":"proc_1"}`)

	for _, answer := range []reply{{Status: 502}, {Body: "{}"}, {Status: 500, Body: `{"message":"?","code":"SECRET_PROCESS_OUTCOME_UNKNOWN"}`}} {
		api := newFakeAPI(t, answer)
		_, err = testSandbox(api.client(), api.URL).Exec(ctx, params)
		checkError(t, err, "secret_process_outcome_unknown", "may be running")
	}
	api := newFakeAPI(t, reply{Status: 404, Body: `{"message":"no such secret","code":"SECRET_NOT_FOUND"}`})
	_, err = testSandbox(api.client(), api.URL).Exec(ctx, params)
	checkError(t, err, "SECRET_NOT_FOUND", "")
}

func TestSandboxComputerAction(t *testing.T) {
	sandbox := serve(t, map[string]http.HandlerFunc{"POST /sandbox/computer-action": answer("")})
	result, err := sandbox.ComputerAction(ctx, ComputerActionParams{Action: ComputerActionTypeClick})
	noError(t, err)
	if !result.Success {
		t.Error("an empty answer was not a success")
	}
}

func TestSandboxFiles(t *testing.T) {
	type sent struct{ request, body string }
	for name, test := range map[string]struct {
		reply reply
		want  sent
		call  func(*SandboxFiles) (any, error)
		got   string
	}{
		"Stat": {reply{Body: `{"file":{"path":"/a","type":"directory","size":3,"modifiedTime":5}}`},
			sent{"GET /sandbox/files/stat?path=%2Fa&runAs=bob", ""},
			func(f *SandboxFiles) (any, error) {
				info, err := f.Stat(ctx, "/a")
				return string(info.Type), err
			}, "dir"},
		"List": {reply{Body: `{"entries":[{"path":"/a/b","type":"file"}]}`}, sent{"GET /sandbox/files?depth=2&path=%2Fa&runAs=bob", ""},
			func(f *SandboxFiles) (any, error) {
				list, err := f.List(ctx, "/a", SandboxFileListParams{Depth: 2})
				return list[0].Path, err
			}, "/a/b"},
		"Read": {reply{Body: `{"content":"/w==","encoding":"base64","truncated":true}`},
			sent{"POST /sandbox/files/read", `{"path":"/a","offset":1,"length":2,"encoding":"base64","runAs":"bob"}`},
			func(f *SandboxFiles) (any, error) {
				content, err := f.Read(ctx, "/a", SandboxFileReadParams{Offset: 1, Length: 2})
				return fmt.Sprint(string(content.Data), content.Truncated), err
			}, "\xfftrue"},
		"Write": {reply{Body: `{"files":[{"path":"/a","type":"file"}]}`},
			sent{"POST /sandbox/files/write", `{"files":[{"path":"/a","data":"","encoding":"base64"}],"runAs":"bob"}`},
			func(f *SandboxFiles) (any, error) {
				info, err := f.Write(ctx, "/a", nil, SandboxFileWriteParams{})
				return info.Path, err
			}, "/a"},
		"Copy": {reply{Body: `{"entry":{"path":"/b"}}`},
			sent{"POST /sandbox/files/copy", `{"from":"/a","to":"/b","recursive":true,"runAs":"bob"}`},
			func(f *SandboxFiles) (any, error) {
				info, err := f.Copy(ctx, SandboxFileCopyParams{Source: "/a", Destination: "/b", Recursive: Bool(true)})
				return info.Path, err
			}, "/b"},
		"Chmod": {reply{}, sent{"POST /sandbox/files/chmod", `{"path":"/a","mode":"755","runAs":"bob"}`},
			func(f *SandboxFiles) (any, error) {
				return "", f.Chmod(ctx, SandboxFileChmodParams{Path: "/a", Mode: "755"})
			}, ""},
		"Chown": {reply{}, sent{"POST /sandbox/files/chown", `{"path":"/a","uid":0,"runAs":"bob"}`},
			func(f *SandboxFiles) (any, error) {
				return "", f.Chown(ctx, SandboxFileChownParams{Path: "/a", UID: Int(0)})
			}, ""},
		"Watch": {reply{Body: `{"watch":{"id":"w1","active":true}}`},
			sent{"POST /sandbox/files/watch", `{"path":"/a","recursive":true,"runAs":"bob"}`},
			func(f *SandboxFiles) (any, error) {
				watch, err := f.Watch(ctx, "/a", SandboxFileWatchParams{Recursive: Bool(true)})
				return watch.Info.ID, err
			}, "w1"},
		"Watch.Stop": {reply{}, sent{"DELETE /sandbox/files/watch/w1", ""},
			func(f *SandboxFiles) (any, error) {
				return "", (&SandboxFileWatch{Info: SandboxFileWatchInfo{ID: "w1"}, sandbox: f.sandbox}).Stop(ctx)
			}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			api := newFakeAPI(t, test.reply)
			got, err := test.call(testSandbox(api.client(), api.URL).Files.WithRunAs("bob"))
			noError(t, err)
			if got != test.got {
				t.Errorf("result = %v, want %v", got, test.got)
			}
			request := api.received()[0]
			line := request.Method + " " + request.Path
			if request.Query != "" {
				line += "?" + request.Query
			}
			if line != test.want.request {
				t.Errorf("request = %s, want %s", line, test.want.request)
			}
			checkJSON(t, "body", request.Body, test.want.body)
			if token := request.Header.Get("Authorization"); token != "Bearer tok" || request.Header.Get("X-Api-Key") != "" {
				t.Errorf("headers = %v", request.Header)
			}
		})
	}
}

func TestSandboxFilesExists(t *testing.T) {
	for _, test := range []struct {
		reply  reply
		exists bool
		fails  bool
	}{
		{reply{Body: `{"file":{}}`}, true, false},
		{reply{Status: 404}, false, false},
		{reply{Status: 400, Body: `{"error":"stat /a: no such file or directory"}`}, false, false},
		{reply{Status: 400, Body: `{"error":"path must be absolute"}`}, false, true},
		{reply{Status: 403}, false, true},
	} {
		api := newFakeAPI(t, test.reply)
		exists, err := testSandbox(api.client(), api.URL).Files.Exists(ctx, "/a")
		if exists != test.exists || (err != nil) != test.fails {
			t.Errorf("Exists with %+v = %v, %v", test.reply, exists, err)
		}
	}
}

func TestSandboxUpload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	noError(t, os.WriteFile(path, []byte("from a file"), 0o600))
	file, err := os.Open(path)
	noError(t, err)
	defer file.Close()
	for name, test := range map[string]struct {
		data   io.Reader
		body   string
		length int64
	}{
		"known length":   {strings.NewReader("hello"), "hello", 5},
		"empty":          {bytes.NewReader(nil), "", 0},
		"file":           {file, "from a file", 11},
		"unknown length": {iotest.OneByteReader(strings.NewReader("hello")), "hello", -1},
	} {
		t.Run(name, func(t *testing.T) {
			sandbox := serve(t, map[string]http.HandlerFunc{
				"PUT /sandbox/files/upload": func(w http.ResponseWriter, r *http.Request) {
					body, _ := io.ReadAll(r.Body)
					if string(body) != test.body || r.ContentLength != test.length || r.URL.RawQuery != "path=%2Fa" ||
						r.Header.Get("Content-Type") != "application/octet-stream" {
						t.Errorf("body = %q, length = %d, query = %s, headers = %v", body, r.ContentLength, r.URL.RawQuery, r.Header)
					}
					_, _ = fmt.Fprintf(w, `{"path":"/a","bytesWritten":%d}`, len(body))
				},
			})
			result, err := sandbox.Files.Upload(ctx, "/a", test.data)
			noError(t, err)
			if result.BytesWritten != int64(len(test.body)) {
				t.Errorf("result = %+v", result)
			}
		})
	}
}

// slowReader produces a byte at a time for longer than the client's timeout.
type slowReader struct {
	left  int
	pause time.Duration
}

func (r *slowReader) Read(p []byte) (int, error) {
	if r.left == 0 {
		return 0, io.EOF
	}
	r.left--
	time.Sleep(r.pause)
	p[0] = 'x'
	return 1, nil
}

func TestTransfersOutliveTheTimeout(t *testing.T) {
	sandbox := serve(t, map[string]http.HandlerFunc{
		"PUT /sandbox/files/upload": func(w http.ResponseWriter, r *http.Request) {
			n, _ := io.Copy(io.Discard, r.Body)
			_, _ = fmt.Fprintf(w, `{"bytesWritten":%d}`, n)
		},
		"GET /sandbox/files/download": func(w http.ResponseWriter, r *http.Request) {
			for range 10 {
				_, _ = io.WriteString(w, "x")
				w.(http.Flusher).Flush()
				time.Sleep(30 * time.Millisecond)
			}
			if r.URL.Query().Get("path") == "/stuck" {
				<-r.Context().Done()
			}
		},
	}, option.WithTimeout(150*time.Millisecond))
	result, err := sandbox.Files.Upload(ctx, "/a", &slowReader{10, 30 * time.Millisecond})
	noError(t, err)
	if result.BytesWritten != 10 {
		t.Errorf("result = %+v", result)
	}
	download, err := sandbox.Files.Download(ctx, "/a")
	noError(t, err)
	data, err := io.ReadAll(download)
	noError(t, err)
	noError(t, download.Close())
	if len(data) != 10 {
		t.Errorf("downloaded %q", data)
	}

	download, err = sandbox.Files.Download(ctx, "/stuck")
	noError(t, err)
	defer download.Close()
	_, err = io.ReadAll(download)
	checkError(t, err, "stream_idle_timeout", "stopped responding")
}

func TestSandboxFileChange(t *testing.T) {
	for op, want := range map[string]SandboxFileChange{
		"CREATE": SandboxFileChangeCreate, "WRITE": SandboxFileChangeWrite, "REMOVE": SandboxFileChangeRemove,
		"RENAME": SandboxFileChangeRename, "CHMOD": SandboxFileChangeChmod, "?": "",
	} {
		if got := (SandboxFileWatchEvent{Op: op}).Change(); got != want {
			t.Errorf("change of %s = %q, want %q", op, got, want)
		}
	}
}

func TestSandboxTerminalKill(t *testing.T) {
	var kill string
	sandbox := serve(t, map[string]http.HandlerFunc{
		"GET /sandbox/pty/pty_1": answer(`{"pty":{"id":"pty_1","running":true}}`),
		"POST /sandbox/pty/pty_1/kill": func(w http.ResponseWriter, r *http.Request) {
			data, _ := io.ReadAll(r.Body)
			kill = string(data)
			_, _ = io.WriteString(w, `{"pty":{"id":"pty_1","running":true}}`)
		},
		"POST /sandbox/pty/pty_1/wait": answer(`{"pty":{"id":"pty_1","running":false,"exitCode":137}}`),
	})
	terminal, err := sandbox.Terminals.Get(ctx, "pty_1", SandboxTerminalGetParams{})
	noError(t, err)
	info, err := terminal.Kill(ctx)
	noError(t, err)
	if kill != "{}" || info.Running || *terminal.Info().ExitCode != 137 {
		t.Errorf("kill = %s, info = %+v", kill, info)
	}
}

func TestSandboxRuntimeWebSocket(t *testing.T) {
	client := testClient("https://api.test", option.WithHeader("X-Extra", "1"))
	sandbox := testSandbox(client, "https://r.example.com/sandbox/sbx_123")
	target, err := (&SandboxTerminal{sandbox: sandbox, id: "pty_1"}).RuntimeWebSocket(ctx, Ptr(int64(7)))
	noError(t, err)
	if target.URL != "wss://r.example.com/sandbox/sbx_123/pty/pty_1/ws?cursor=7&sessionId=sbx_123" ||
		target.Header.Get("Authorization") != "Bearer tok" || target.Header.Get("X-Extra") != "1" || target.Header.Get("X-Api-Key") != "" {
		t.Errorf("target = %+v", target)
	}
}

// TestSandboxIsSafeForConcurrentUse is for the race detector.
func TestSandboxIsSafeForConcurrentUse(t *testing.T) {
	sandbox := serve(t, map[string]http.HandlerFunc{
		"POST /sandbox/processes": answer(`{"process":{"id":"proc_1","status":"running"}}`),
		"GET /sandbox/processes/proc_1/stream": func(w http.ResponseWriter, _ *http.Request) {
			events(w, output(1, "stdout", "a"), "done "+fmt.Sprintf(exited, 1))
		},
		"POST /sandbox/processes/proc_1/wait": answer(`{"result":{"id":"proc_1","status":"exited"}}`),
		"GET /api/sandbox/sbx_123": func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "sbx_123", "status": "active"})
		},
	})
	process, err := sandbox.Processes.Start(ctx, SandboxExecParams{Command: "x"})
	noError(t, err)
	var group sync.WaitGroup
	for range 10 {
		group.Add(3)
		go func() { defer group.Done(); _, _ = process.Wait(ctx) }()
		go func() { defer group.Done(); _ = sandbox.Info() }()
		go func() {
			defer group.Done()
			for _, err := range process.Stream(ctx, SandboxProcessStreamParams{}) {
				if err != nil {
					t.Error(err)
				}
				_ = process.Info()
			}
		}()
	}
	group.Wait()
}
