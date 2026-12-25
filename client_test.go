package hyperbrowser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hyperbrowserai/hyperbrowser-go/option"
)

var ctx = context.Background()

func TestNewClientEnvironment(t *testing.T) {
	api := newFakeAPI(t)
	t.Setenv("HYPERBROWSER_API_KEY", " env-key\n")
	t.Setenv("HYPERBROWSER_BASE_URL", api.URL+"/")
	_, err := NewClient(option.WithHeader("X-Extra", "1"), option.WithHeader("User-Agent", "mine")).Team.GetCreditInfo(ctx)
	noError(t, err)
	request := api.received()[0]
	if request.Path != "/api/team/credit-info" || request.Header.Get("X-Api-Key") != "env-key" ||
		request.Header.Get("X-Extra") != "1" || request.Header.Get("User-Agent") != "mine" {
		t.Errorf("request = %+v", request)
	}
}

func TestMissingAPIKey(t *testing.T) {
	t.Setenv("HYPERBROWSER_API_KEY", "")
	api := newFakeAPI(t)
	client := NewClient(option.WithBaseURL(api.URL))
	_, err := client.Sessions.Create(ctx, SessionCreateParams{})
	checkError(t, err, "missing_api_key", "HYPERBROWSER_API_KEY")
	for _, err := range client.Sessions.All(ctx, SessionListParams{}) {
		checkError(t, err, "missing_api_key", "")
	}
	if len(api.received()) != 0 {
		t.Error("a request was sent")
	}
}

func TestInvalidBaseURL(t *testing.T) {
	for _, url := range []string{"api.hyperbrowser.ai", "ftp://host", "https://", "://"} {
		_, err := NewClient(option.WithAPIKey("k"), option.WithBaseURL(url)).Team.GetCreditInfo(ctx)
		checkError(t, err, "invalid_base_url", "absolute")
	}
}

func TestInvalidIDs(t *testing.T) {
	api := newFakeAPI(t)
	client := api.client()
	for _, id := range []string{"", " ", ".", ".."} {
		_, err := client.Sessions.Get(ctx, id, SessionGetParams{})
		checkError(t, err, "invalid_request", "")
	}
	if len(api.received()) != 0 {
		t.Error("a request was sent")
	}
	_, err := client.Sessions.Stop(ctx, "a/../b?c")
	noError(t, err)
	if path := api.received()[0].Path; path != "/api/session/a%2F..%2Fb%3Fc/stop" {
		t.Errorf("path = %s", path)
	}
}

func TestAPIError(t *testing.T) {
	api := newFakeAPI(t, reply{Status: 404, Body: `{"message":"no such session","code":"SESSION_NOT_FOUND"}`})
	_, err := api.client().Sessions.Get(ctx, "ses_1", SessionGetParams{LiveViewTTLSeconds: Int(5)})
	got := checkError(t, err, "SESSION_NOT_FOUND", "no such session")
	if got.StatusCode != 404 || got.RequestID != "req_test" || got.Retryable || got.Service != ServiceControl ||
		got.Method != "GET" || got.Path != "/api/session/ses_1" || !json.Valid(got.Details) {
		t.Errorf("error = %+v", got)
	}
}

func TestRetries(t *testing.T) {
	unavailable := reply{Status: 503, Body: `{"message":"busy"}`}
	t.Run("a GET is tried three times", func(t *testing.T) {
		api := newFakeAPI(t, unavailable)
		_, err := api.client().Sessions.Get(ctx, "ses_1", SessionGetParams{})
		if got := checkError(t, err, "", "busy"); got.StatusCode != 503 || !got.Retryable {
			t.Errorf("error = %+v", got)
		}
		if n := len(api.received()); n != 3 {
			t.Errorf("sent %d requests, want 3", n)
		}
	})
	t.Run("a GET can recover", func(t *testing.T) {
		api := newFakeAPI(t, unavailable, reply{Status: 429}, reply{Body: `{"id":"ses_1"}`})
		session, err := api.client().Sessions.Get(ctx, "ses_1", SessionGetParams{})
		noError(t, err)
		if session.ID != "ses_1" || len(api.received()) != 3 {
			t.Errorf("session = %+v after %d requests", session, len(api.received()))
		}
	})
	t.Run("other methods are tried once", func(t *testing.T) {
		api := newFakeAPI(t, unavailable)
		client := api.client()
		_, _ = client.Sessions.Create(ctx, SessionCreateParams{})
		_, _ = client.Sessions.Stop(ctx, "ses_1")
		_, _ = client.Profiles.Delete(ctx, "prof_1")
		if n := len(api.received()); n != 3 {
			t.Errorf("sent %d requests, want 3", n)
		}
	})
	t.Run("a permanent error is not retried", func(t *testing.T) {
		api := newFakeAPI(t, reply{Status: 503, Body: `{"message":"no","error":"SECRETS_NOT_CONFIGURED"}`})
		_, err := api.client().Secrets.List(ctx, SecretListParams{})
		checkError(t, err, "SECRETS_NOT_CONFIGURED", "")
		if n := len(api.received()); n != 1 {
			t.Errorf("sent %d requests, want 1", n)
		}
	})
	t.Run("retries can be turned off", func(t *testing.T) {
		api := newFakeAPI(t, unavailable)
		_, _ = api.client(option.WithMaxRetries(0)).Team.GetCreditInfo(ctx)
		if n := len(api.received()); n != 1 {
			t.Errorf("sent %d requests, want 1", n)
		}
	})
}

// slowServer answers after its delay, or not at all once the request ends.
func slowServer(t *testing.T, delay time.Duration) (url string, requests *atomic.Int32) {
	requests = new(atomic.Int32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		select {
		case <-time.After(delay):
			_, _ = io.WriteString(w, `{}`)
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(server.Close)
	return server.URL, requests
}

func TestCancellation(t *testing.T) {
	url, _ := slowServer(t, time.Minute)
	cancelable, cancel := context.WithCancel(ctx)
	time.AfterFunc(30*time.Millisecond, cancel)
	start := time.Now()
	_, err := testClient(url).Sessions.Get(cancelable, "ses_1", SessionGetParams{})
	if elapsed := time.Since(start); elapsed > 130*time.Millisecond {
		t.Errorf("returned %v after the cancel", elapsed-30*time.Millisecond)
	}
	checkError(t, err, "request_aborted", "canceled")
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want one that is context.Canceled", err)
	}
}

func TestTimeout(t *testing.T) {
	t.Run("a GET is retried", func(t *testing.T) {
		url, requests := slowServer(t, time.Minute)
		_, err := testClient(url, option.WithTimeout(20*time.Millisecond)).Team.GetCreditInfo(ctx)
		checkError(t, err, "request_timeout", "timed out")
		if n := requests.Load(); n != 3 {
			t.Errorf("sent %d requests, want 3", n)
		}
	})
	t.Run("slow calls get longer", func(t *testing.T) {
		url, _ := slowServer(t, 60*time.Millisecond)
		_, err := testClient(url, option.WithTimeout(20*time.Millisecond)).
			Sessions.EvaluateCaptcha(ctx, "ses_1", SessionEvaluateCaptchaParams{})
		noError(t, err)
	})
	t.Run("zero means none", func(t *testing.T) {
		url, _ := slowServer(t, 60*time.Millisecond)
		_, err := testClient(url, option.WithTimeout(0)).Team.GetCreditInfo(ctx)
		noError(t, err)
	})
	t.Run("the caller's deadline is not retried", func(t *testing.T) {
		url, requests := slowServer(t, time.Minute)
		short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
		defer cancel()
		_, err := testClient(url).Team.GetCreditInfo(short)
		checkError(t, err, "request_aborted", "deadline")
		if !errors.Is(err, context.DeadlineExceeded) || requests.Load() != 1 {
			t.Errorf("error = %v after %d requests", err, requests.Load())
		}
	})
}

func TestRedirectsDoNotLeakTheAPIKey(t *testing.T) {
	other := newFakeAPI(t)
	followed := 0
	custom := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		followed++
		return nil
	}}
	for name, opts := range map[string][]option.Option{
		"default client": nil,
		"own client":     {option.WithHTTPClient(&http.Client{})},
		"own policy":     {option.WithHTTPClient(custom)},
	} {
		t.Run(name, func(t *testing.T) {
			var sameHostKey string
			mux := http.NewServeMux()
			server := httptest.NewServer(mux)
			defer server.Close()
			mux.HandleFunc("/api/team/credit-info", func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "/moved", http.StatusTemporaryRedirect)
			})
			mux.HandleFunc("/moved", func(w http.ResponseWriter, r *http.Request) {
				sameHostKey = r.Header.Get("X-Api-Key")
				http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
			})
			before := len(other.received())
			_, err := testClient(server.URL, opts...).Team.GetCreditInfo(ctx)
			noError(t, err)
			requests := other.received()
			if len(requests) != before+1 {
				t.Fatal("the redirect was not followed")
			}
			if key := requests[before].Header.Get("X-Api-Key"); key != "" {
				t.Errorf("the other host received the API key %q", key)
			}
			if sameHostKey != "test-key" {
				t.Errorf("the same host received the API key %q", sameHostKey)
			}
		})
	}
	if followed != 2 {
		t.Errorf("the client's own policy ran %d times, want 2", followed)
	}
	if custom.CheckRedirect == nil {
		t.Error("the caller's client was changed")
	}
	loop := httptest.NewServer(http.RedirectHandler("/", http.StatusTemporaryRedirect))
	defer loop.Close()
	_, err := testClient(loop.URL).Team.GetCreditInfo(ctx)
	checkError(t, err, "", "10 redirects")
}

func TestInvalidResponse(t *testing.T) {
	api := newFakeAPI(t, reply{Body: `<html>`})
	_, err := api.client().Team.GetCreditInfo(ctx)
	if got := checkError(t, err, "invalid_response", "decode"); got.Path != "/team/credit-info" {
		t.Errorf("path = %s", got.Path)
	}
}

func TestIteratorStops(t *testing.T) {
	page := reply{Body: `{"sessions":[{"id":"a"},{"id":"b"}],"totalCount":4,"perPage":2}`}
	t.Run("on break", func(t *testing.T) {
		api := newFakeAPI(t, page)
		for _, err := range api.client().Sessions.All(ctx, SessionListParams{}) {
			noError(t, err)
			break
		}
		if n := len(api.received()); n != 1 {
			t.Errorf("sent %d requests, want 1", n)
		}
	})
	t.Run("on an error", func(t *testing.T) {
		api := newFakeAPI(t, page, reply{Status: 400, Body: `{"message":"bad"}`})
		ids, err := collect(api.client().Sessions.All(ctx, SessionListParams{}), func(s Session) string { return s.ID })
		checkError(t, err, "", "bad")
		if len(ids) != 2 {
			t.Errorf("items = %v", ids)
		}
	})
	t.Run("on an empty page", func(t *testing.T) {
		full := reply{Body: `{"sessions":[{"id":"a"},{"id":"b"}],"totalCount":40,"perPage":2}`}
		api := newFakeAPI(t, full, reply{Body: `{"sessions":[],"totalCount":40,"perPage":2}`})
		ids, err := collect(api.client().Sessions.All(ctx, SessionListParams{Page: Int(3)}), func(s Session) string { return s.ID })
		noError(t, err)
		if requests := api.received(); len(ids) != 2 || len(requests) != 2 || requests[0].Query != "page=3" {
			t.Errorf("items = %v, requests = %v", ids, requests)
		}
	})
}

func TestDisksAll(t *testing.T) {
	api := newFakeAPI(t,
		reply{Body: `{"disks":[{"id":"a"},{"id":"b"}],"totalCount":3}`}, reply{Body: `{"disks":[{"id":"c"}],"totalCount":3}`})
	ids, err := collect(api.client().Disks.All(ctx, DiskListParams{}), func(d Disk) string { return d.ID })
	noError(t, err)
	requests := api.received()
	if strings.Join(ids, "") != "abc" || len(requests) != 2 || requests[0].Query != "offset=0" || requests[1].Query != "offset=2" {
		t.Errorf("items = %v, requests = %v", ids, requests)
	}
}

func TestExtensionsListAcceptsAnArray(t *testing.T) {
	api := newFakeAPI(t, reply{Body: `[{"id":"a"}]`})
	list, err := api.client().Extensions.List(ctx, ExtensionListParams{})
	noError(t, err)
	if list.TotalCount != 1 || list.Extensions[0].ID != "a" {
		t.Errorf("list = %+v", list)
	}
}

func TestStartAndWait(t *testing.T) {
	type fakeJob struct {
		base, result string
		pages        bool
		call         func(*Client) (any, error)
	}
	jobs := map[string]fakeJob{
		"Extract": {"/api/extract", `{"jobId":"job_1","status":"completed","data":{"a":1}}`, false, func(c *Client) (any, error) {
			return c.Extract.StartAndWait(ctx, ExtractStartParams{URLs: []string{"https://a"}, Prompt: "p"})
		}},
		"Scrape": {"/api/scrape", `{"jobId":"job_1","status":"completed","data":{"markdown":"m"}}`, false, func(c *Client) (any, error) {
			return c.Scrape.StartAndWait(ctx, ScrapeStartParams{URL: "https://a"})
		}},
		"Web.StartFetchAndWait": {"/api/web/fetch", `{"jobId":"job_1","status":"completed","data":{"markdown":"m"}}`, false, func(c *Client) (any, error) {
			return c.Web.StartFetchAndWait(ctx, WebFetchParams{URL: "https://a"})
		}},
		"Agents.CUA": {"/api/task/cua", `{"jobId":"job_1","status":"completed","data":{"finalResult":"42"}}`, false, func(c *Client) (any, error) {
			return c.Agents.CUA.StartAndWait(ctx, CUAStartParams{Task: "t"})
		}},
		"Scrape.Batch": {"/api/scrape/batch", "", true, func(c *Client) (any, error) {
			return c.Scrape.Batch.StartAndWait(ctx, ScrapeBatchStartParams{URLs: []string{"https://a"}})
		}},
		"Crawl": {"/api/crawl", "", true, func(c *Client) (any, error) {
			return c.Crawl.StartAndWait(ctx, CrawlStartParams{URL: "https://a"})
		}},
		"Web.BatchFetch": {"/api/web/batch-fetch", "", true, func(c *Client) (any, error) {
			return c.Web.BatchFetch.StartAndWait(ctx, WebBatchFetchStartParams{URLs: []string{"https://a"}})
		}},
		"Web.Crawl": {"/api/web/crawl", "", true, func(c *Client) (any, error) {
			return c.Web.Crawl.StartAndWait(ctx, WebCrawlStartParams{URL: "https://a"})
		}},
	}
	for name, job := range jobs {
		t.Run(name, func(t *testing.T) {
			page := func(n int, url string) reply {
				return reply{Body: fmt.Sprintf(`{"jobId":"job_1","status":"completed","data":[{"url":%q}],"totalPageBatches":2,"currentPageBatch":%d}`, url, n)}
			}
			replies := []reply{{Body: jobReply}, {Body: statusReply}, {Body: `{"status":"completed"}`}}
			start := job.base
			if name == "Web.StartFetchAndWait" {
				start += "/job"
			}
			want := []string{"POST " + start, "GET " + job.base + "/job_1/status", "GET " + job.base + "/job_1/status"}
			if job.pages {
				replies = append(replies, page(1, "https://a"), page(2, "https://b"))
				want = append(want, "GET "+job.base+"/job_1?batchSize=100&page=1", "GET "+job.base+"/job_1?batchSize=100&page=2")
			} else {
				replies = append(replies, reply{Body: job.result})
				want = append(want, "GET "+job.base+"/job_1")
			}
			api := newFakeAPI(t, replies...)
			result, err := job.call(api.client())
			noError(t, err)
			var got []string
			for _, request := range api.received() {
				line := request.Method + " " + request.Path
				if request.Query != "" {
					line += "?" + request.Query
				}
				got = append(got, line)
			}
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf("requests = %q\nwant %q", got, want)
			}
			encoded, _ := json.Marshal(result)
			wantResult := job.result
			if job.pages {
				wantResult = `{"jobId":"job_1","status":"completed","data":[{"url":"https://a"},{"url":"https://b"}]}`
			}
			checkContains(t, "result", decodeJSON(t, string(encoded)), decodeJSON(t, wantResult))
		})
	}
}

func TestStartAndWaitFailures(t *testing.T) {
	scrape := func(ctx context.Context, api *fakeAPI) (*ScrapeJob, error) {
		return api.client(option.WithMaxRetries(0)).Scrape.StartAndWait(ctx, ScrapeStartParams{URL: "https://a"})
	}
	outage := reply{Status: 502}
	t.Run("a failed job is a result", func(t *testing.T) {
		api := newFakeAPI(t, reply{Body: jobReply}, reply{Body: `{"status":"failed"}`}, reply{Body: `{"status":"failed","error":"blocked"}`})
		job, err := scrape(ctx, api)
		noError(t, err)
		if job.Status != JobStatusFailed || job.Error != "blocked" {
			t.Errorf("job = %+v", job)
		}
	})
	t.Run("a short outage is survived", func(t *testing.T) {
		api := newFakeAPI(t, reply{Body: jobReply}, outage, outage, outage, outage, reply{Body: `{"status":"completed"}`}, reply{Body: `{"jobId":"job_1"}`})
		_, err := scrape(ctx, api)
		noError(t, err)
	})
	t.Run("a long outage names the job", func(t *testing.T) {
		api := newFakeAPI(t, reply{Body: jobReply}, outage)
		_, err := scrape(ctx, api)
		if got := checkError(t, err, "", "scrape job job_1"); got.StatusCode != 502 {
			t.Errorf("status = %d", got.StatusCode)
		}
		if n := len(api.received()); n != 6 {
			t.Errorf("sent %d requests, want 6", n)
		}
	})
	t.Run("the start is not repeated", func(t *testing.T) {
		api := newFakeAPI(t, outage)
		_, err := scrape(ctx, api)
		checkError(t, err, "", "")
		if n := len(api.received()); n != 1 {
			t.Errorf("sent %d requests, want 1", n)
		}
	})
	t.Run("a start without an ID", func(t *testing.T) {
		_, err := scrape(ctx, newFakeAPI(t))
		checkError(t, err, "invalid_response", "without returning its ID")
	})
	t.Run("the caller can stop waiting", func(t *testing.T) {
		api := newFakeAPI(t, reply{Body: jobReply}, reply{Body: statusReply})
		client := api.client()
		cancelable, cancel := context.WithCancel(ctx)
		client.Scrape.core.sleep = func(ctx context.Context, _ time.Duration) error {
			cancel()
			return ctx.Err()
		}
		_, err := client.Scrape.StartAndWait(cancelable, ScrapeStartParams{URL: "https://a"})
		checkError(t, err, "request_aborted", "job_1")
		if !errors.Is(err, context.Canceled) {
			t.Errorf("error = %v", err)
		}
	})
}

func TestInvalidParams(t *testing.T) {
	api := newFakeAPI(t)
	c := api.client()
	calls := map[string]func() error{
		"extract without a prompt": func() error { _, err := c.Extract.Start(ctx, ExtractStartParams{}); return err },
		"profiles without IDs":     func() error { _, err := c.Profiles.DeleteMany(ctx, nil); return err },
		"extensions without IDs":   func() error { _, err := c.Extensions.DeleteMany(ctx, nil); return err },
		"images without IDs":       func() error { _, err := c.Sandboxes.DeleteImages(ctx, nil); return err },
		"static IPs without IDs": func() error {
			_, err := c.StaticIPs.UpdateStatus(ctx, StaticIPUpdateStatusParams{})
			return err
		},
		"computer action without a session": func() error { _, err := c.ComputerAction.Screenshot(ctx, nil); return err },
		"WebMCP without a tool":             func() error { _, err := c.Sessions.WebMCP.Invoke(ctx, "s", WebMCPInvokeParams{}); return err },
		"WebMCP with a list as input": func() error {
			_, err := c.Sessions.WebMCP.Invoke(ctx, "s", WebMCPInvokeParams{ToolRef: "r", Input: []int{1}})
			return err
		},
		"WebMCP with a long timeout": func() error {
			_, err := c.Sessions.WebMCP.Invoke(ctx, "s", WebMCPInvokeParams{ToolRef: "r", TimeoutSeconds: Int(121)})
			return err
		},
		"WebMCP with a long wait": func() error {
			_, err := c.Sessions.WebMCP.GetResult(ctx, "s", "i", WebMCPGetResultParams{WaitSeconds: Int(31)})
			return err
		},
		"an input that cannot be encoded": func() error {
			_, err := c.Extract.Start(ctx, ExtractStartParams{Schema: func() {}})
			return err
		},
		"a fill with a bad token": func() error {
			_, err := c.Sessions.Credentials.Fill(ctx, "s", CredentialFillParams{OnePassword: &CredentialFillOnePassword{}})
			return err
		},
		"an extension that is not a zip": func() error {
			_, err := c.Extensions.Create(ctx, ExtensionCreateParams{FilePath: "a.crx"})
			return err
		},
		"an upload without a file": func() error {
			_, err := c.Sessions.UploadFile(ctx, "s", SessionUploadFileParams{})
			return err
		},
		"an upload without a name": func() error {
			_, err := c.Sessions.UploadFile(ctx, "s", SessionUploadFileParams{File: strings.NewReader("a")})
			return err
		},
		"an upload of a missing file": func() error {
			_, err := c.Sessions.UploadFile(ctx, "s", SessionUploadFileParams{FilePath: filepath.Join(t.TempDir(), "none")})
			return err
		},
		"an upload of a directory": func() error {
			_, err := c.Sessions.UploadFile(ctx, "s", SessionUploadFileParams{FilePath: t.TempDir()})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) { checkError(t, call(), "invalid_request", "") })
	}
	if n := len(api.received()); n != 0 {
		t.Errorf("sent %d requests, want none", n)
	}
}

func TestComputerActionExecuteByID(t *testing.T) {
	var actions atomic.Int32
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()
	mux.HandleFunc("GET /api/session/ses_1", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"id":"ses_1","computerActionEndpoint":%q}`, server.URL+"/action?token=t")
	})
	mux.HandleFunc("POST /action", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery == "token=t" {
			actions.Add(1)
		}
		_, _ = io.WriteString(w, `{"success":false,"error":"no window"}`)
	})
	result, err := testClient(server.URL).ComputerAction.ExecuteByID(ctx, "ses_1", ComputerActionParams{Action: ComputerActionTypeScreenshot})
	noError(t, err)
	if result.Success || result.Error != "no window" || actions.Load() != 1 {
		t.Errorf("result = %+v", result)
	}
}

func formParts(t *testing.T, request recorded) (file *multipart.Part, content string, fields map[string]string) {
	t.Helper()
	mediaType, params, err := mime.ParseMediaType(request.Header.Get("Content-Type"))
	noError(t, err)
	if mediaType != "multipart/form-data" {
		t.Fatalf("content type = %s", mediaType)
	}
	fields = map[string]string{}
	reader := multipart.NewReader(strings.NewReader(request.Body), params["boundary"])
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return file, content, fields
		}
		noError(t, err)
		data, err := io.ReadAll(part)
		noError(t, err)
		if part.FormName() == "file" {
			file, content = part, string(data)
		} else {
			fields[part.FormName()] = string(data)
		}
	}
}

func TestExtensionsCreate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "blocker.zip")
	noError(t, os.WriteFile(path, []byte("PK"), 0o600))
	api := newFakeAPI(t, reply{Body: extensionReply})
	extension, err := api.client().Extensions.Create(ctx, ExtensionCreateParams{FilePath: path, Name: "My blocker"})
	noError(t, err)
	request := api.received()[0]
	file, content, fields := formParts(t, request)
	if request.Method+" "+request.Path != "POST /api/extensions/add" || extension.ID != "ext_1" ||
		file.FileName() != "blocker.zip" || file.Header.Get("Content-Type") != "application/zip" ||
		content != "PK" || fields["name"] != "My blocker" {
		t.Errorf("request = %+v, file = %v, fields = %v", request, file, fields)
	}
}

func TestSessionsUploadFile(t *testing.T) {
	api := newFakeAPI(t, reply{Body: `{"message":"ok","filePath":"/tmp/a","fileName":"a","originalName":"b"}`})
	upload, err := api.client().Sessions.UploadFile(ctx, "ses_1", SessionUploadFileParams{
		File: strings.NewReader("hello"), FileName: `re"port.txt`,
	})
	noError(t, err)
	request := api.received()[0]
	file, content, _ := formParts(t, request)
	if request.Method+" "+request.Path != "POST /api/session/ses_1/uploads" || upload.FilePath != "/tmp/a" ||
		file.FileName() != `re"port.txt` || content != "hello" {
		t.Errorf("request = %+v, file = %v", request, file)
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errors.New("disk on fire") }

func TestUploadOfAnUnreadableFile(t *testing.T) {
	_, err := newFakeAPI(t).client().Sessions.UploadFile(ctx, "s", SessionUploadFileParams{File: brokenReader{}, FileName: "a"})
	checkError(t, err, "invalid_request", "disk on fire")
}

func TestNumbersAsText(t *testing.T) {
	var got struct {
		A, B, C Timestamp
		D       *Timestamp
		E       ByteCount
		F, G    Credits
	}
	noError(t, json.Unmarshal([]byte(`{"a":"1700000000000","b":1700000000000,"c":null,"d":null,"e":"1.5e3","f":"1.5000","g":2.5}`), &got))
	if got.A != got.B || got.A.Time().Unix() != 1700000000 || got.C != 0 || got.D != nil || got.E != 1500 || got.F != 1.5 || got.G != 2.5 {
		t.Errorf("got %+v", got)
	}
	if json.Unmarshal([]byte(`{"a":"soon"}`), &got) == nil {
		t.Error("text that is not a number was accepted")
	}
}

func TestScreenConfigWithOneSide(t *testing.T) {
	encoded, err := json.Marshal(SessionCreateParams{Screen: &ScreenConfig{Width: 1920}})
	noError(t, err)
	checkJSON(t, "params", string(encoded), `{"screen":{"width":1920}}`)
}

func TestWebBotAuthParams(t *testing.T) {
	encoded, err := json.Marshal(SessionCreateParams{WebBotAuth: &WebBotAuthParams{OnlyDomains: []string{"a.com"}}})
	noError(t, err)
	checkJSON(t, "params", string(encoded), `{"webBotAuth":{"onlyDomains":["a.com"]}}`)
}

// TestClientIsSafeForConcurrentUse is for the race detector.
func TestClientIsSafeForConcurrentUse(t *testing.T) {
	client := newFakeAPI(t, reply{Body: sessionReply}).client()
	done := make(chan error)
	for range 20 {
		go func() {
			_, err := client.Sessions.Create(ctx, SessionCreateParams{UseStealth: Bool(true)})
			done <- err
		}()
	}
	for range 20 {
		noError(t, <-done)
	}
}

// stuckReader never returns data, like a pipe that nobody writes to.
type stuckReader struct{ release chan struct{} }

func (r stuckReader) Read([]byte) (int, error) {
	<-r.release
	return 0, io.EOF
}

// TestCancelStuckUpload checks that ending the context returns to the caller
// even if the reader does not.
func TestCancelStuckUpload(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
	}))
	t.Cleanup(server.Close)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	client := testClient(server.URL)
	reader := stuckReader{release}
	for name, upload := range map[string]func(context.Context) error{
		"extension": func(ctx context.Context) error {
			_, err := client.Extensions.Create(ctx, ExtensionCreateParams{File: reader, FileName: "a.zip"})
			return err
		},
		"session": func(ctx context.Context) error {
			_, err := client.Sessions.UploadFile(ctx, "s", SessionUploadFileParams{File: reader, FileName: "a"})
			return err
		},
		"sandbox": func(ctx context.Context) error {
			_, err := testSandbox(client, server.URL).Files.Upload(ctx, "/a", reader)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- upload(ctx) }()
			select {
			case err := <-done:
				checkError(t, err, "request_aborted", "deadline")
			case <-time.After(2 * time.Second):
				t.Fatal("the upload did not return")
			}
		})
	}
}
