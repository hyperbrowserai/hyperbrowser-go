package hyperbrowser

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"reflect"
	"strings"
	"testing"
	"time"
)

type endpoint struct {
	// name is the method's path from the client, such as "Sessions.Create".
	name string
	call func(context.Context, *Client) (any, error)
	// request is the method, path and query.
	request string
	body    string
	// reply is the API's answer. Every field in it has to be in the result.
	reply string
}

const (
	jobReply       = `{"jobId":"job_1"}`
	statusReply    = `{"status":"running"}`
	successReply   = `{"success":true}`
	sessionFields  = `"id":"ses_1","teamId":"team_1","status":"active","startTime":1700000000000,"endTime":null,"createdAt":"2026-01-02T03:04:05Z","updatedAt":"2026-01-02T03:04:06Z","sessionUrl":"https://app/ses_1","duration":12.5,"creditsUsed":0.5,"dataConsumed":2048,"launchState":{"useStealth":true,"screen":{"width":1280,"height":720}}`
	sessionReply   = `{` + sessionFields + `,"wsEndpoint":"wss://connect/ses_1","webdriverEndpoint":"https://wd/ses_1","computerActionEndpoint":"https://ca/ses_1","liveUrl":"https://live/ses_1","token":"tok","credentials":[{"id":"sec_1","name":"login"}],"vaults":[]}`
	pageTotals     = `"totalCount":1,"page":2,"perPage":10`
	profileReply   = `{"id":"prof_1","name":"work","teamId":"team_1","createdAt":"2026-01-02T03:04:05Z","updatedAt":"2026-01-02T03:04:06Z"}`
	extensionReply = `{"id":"ext_1","name":"blocker","createdAt":"2026-01-02T03:04:05Z","updatedAt":"2026-01-02T03:04:06Z"}`
	diskReply      = `{"id":"disk_1","namespace":"default","name":"mac","runtime":"macos","kind":"writable","sourceDiskId":"disk_0","sizeMiB":1024,"status":"ready","attachedSessionId":"sbx_1","createdAt":"2026-01-02T03:04:05Z","updatedAt":"2026-01-02T03:04:06Z"}`
	snapshotReply  = `{"id":"snap_1","snapshotName":"ready","namespace":"team","imageName":"node","imageId":"img_1","status":"created","vcpus":2,"memMiB":2048,"uploaded":true,"containsSecrets":true,"metadata":{"a":1},"createdAt":"2026-01-02T03:04:05Z","updatedAt":"2026-01-02T03:04:06Z"}`
	sandboxReply   = `{"id":"sbx_1","runtimeClass":"firecracker","teamId":"team_1","status":"active","region":"us-west","vcpus":2,"memMiB":2048,"token":"tok","tokenExpiresAt":"2099-01-02T03:04:05Z","runtime":{"transport":"regional_proxy","host":"sbx_1.example","baseUrl":"https://sbx_1.example"},"exposedPorts":[{"port":3000,"auth":true,"url":"https://3000-sbx_1.example/"}],"createdAt":"2026-01-02T03:04:05Z","updatedAt":"2026-01-02T03:04:06Z"}`
	pageReply      = `{"url":"https://example.com","status":"completed","error":"","metadata":{"title":"Example"},"markdown":"# Hi","links":["https://a"]}`
	fetchReply     = `{"jobId":"job_1","status":"completed","data":{"metadata":{"title":"Example"},"statusCode":200,"finalUrl":"https://example.com/","markdown":"# Hi","json":{"price":3},"actionReplay":{"strictMode":true,"failures":[],"results":[{"stepIndex":0,"value":[1,"a"]}]}}}`
	searchReply    = `{"jobId":"job_1","status":"completed","data":{"query":"go","results":[{"title":"Go","url":"https://go.dev","description":"The Go language"}]}}`
	invocation     = `{"invocationId":"inv_1","toolRef":"ref_1","status":"completed","cancellationRequested":false,"createdAt":"2026-01-02T03:04:05Z","expiresAt":"2026-01-02T03:14:05Z","result":{"invocationId":"inv_1","status":"completed","output":{"ok":true},"outputBytes":11,"durationMs":4.5},"error":null}`
	taskReply      = `{"jobId":"job_1","status":"completed","metadata":{"inputTokens":5},"data":{"steps":[{"idx":0,"note":"free form"}],"finalResult":"42"},"error":"","liveUrl":"https://live/job_1"}`
)

var createdSession = &SessionDetail{}

func endpoints() []endpoint {
	list := []endpoint{
		{"Sessions.Create", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.Create(ctx, SessionCreateParams{
				UseStealth: Bool(true), ProxyCountry: "US", Region: RegionUSWest,
				OperatingSystems: []OperatingSystem{OperatingSystemLinux}, Screen: &ScreenConfig{1280, 720},
				Profile:        &SessionProfile{ID: "prof_1", PersistChanges: Bool(false)},
				TimeoutMinutes: Int(5), WebBotAuth: &WebBotAuthParams{},
				Credentials: []SessionCredentialSource{{Secret: "login"}},
			})
		}, "POST /api/session", `{"useStealth":true,"proxyCountry":"US","region":"us-west","operatingSystems":["linux"],
			"screen":{"width":1280,"height":720},"profile":{"id":"prof_1","persistChanges":false},"timeoutMinutes":5,
			"webBotAuth":true,"credentials":[{"secret":"login"}]}`, sessionReply},
		{"Sessions.Get", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.Get(ctx, "ses_1", SessionGetParams{LiveViewTTLSeconds: Int(60)})
		}, "GET /api/session/ses_1?liveViewTtlSeconds=60", "", sessionReply},
		{"Sessions.Stop", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.Stop(ctx, "ses_1")
		}, "PUT /api/session/ses_1/stop", "", successReply},
		{"Sessions.List", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.List(ctx, SessionListParams{Status: SessionStatusActive, Page: Int(2), Limit: Int(10)})
		}, "GET /api/sessions?limit=10&page=2&status=active", "", `{"sessions":[{` + sessionFields + `}],` + pageTotals + `}`},
		{"Sessions.GetActiveCount", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.GetActiveCount(ctx)
		}, "GET /api/sessions/active-count", "", `{"activeSessionsCount":3}`},
		{"Sessions.Extend", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.Extend(ctx, "ses_1", 15)
		}, "PUT /api/session/ses_1/extend-session", `{"durationMinutes":15}`, successReply},
		{"Sessions.CreateSnapshot", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.CreateSnapshot(ctx, "ses_1")
		}, "POST /api/session/ses_1/snapshot", `{}`,
			`{"snapshotName":"s","snapshotId":"snap_1","namespace":"n","status":"creating","uploaded":true,"ready":true,"imageName":"i","imageId":"img","imageNamespace":"in"}`},
		{"Sessions.EvaluateCaptcha", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.EvaluateCaptcha(ctx, "ses_1", SessionEvaluateCaptchaParams{
				Captcha: CaptchaTypeTurnstile, Iterations: Int(2),
				ImageCaptchaParams: []ImageCaptchaParam{{ImageSelector: "#a", InputSelector: "#b"}},
			})
		}, "POST /api/session/ses_1/captcha/evaluate",
			`{"captcha":"turnstile","iterations":2,"imageCaptchaParams":[{"imageSelector":"#a","inputSelector":"#b"}]}`,
			`{"success":true,"captcha":"turnstile","iterationsRequested":2,"iterationsRun":1,"solved":true,"solvedCaptchas":["turnstile"],"pages":[{"url":"https://a","targetId":"t","solved":true,"captchaSolvedCounts":{"turnstile":1}}]}`},
		{"Sessions.GetRecording", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.GetRecording(ctx, "ses_1")
		}, "GET /api/session/ses_1/recording", "", `[{"type":2,"data":{"node":1},"timestamp":1700000000000}]`},
		{"Sessions.GetRecordingURL", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.GetRecordingURL(ctx, "ses_1")
		}, "GET /api/session/ses_1/recording-url", "", `{"status":"completed","recordingUrl":"https://r"}`},
		{"Sessions.GetVideoRecordingURL", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.GetVideoRecordingURL(ctx, "ses_1")
		}, "GET /api/session/ses_1/video-recording-url", "", `{"status":"failed","error":"no video"}`},
		{"Sessions.GetDownloadsURL", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.GetDownloadsURL(ctx, "ses_1")
		}, "GET /api/session/ses_1/downloads-url", "", `{"status":"completed","downloadsUrl":"https://d"}`},
		{"Sessions.UpdateProfile", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.UpdateProfile(ctx, "ses_1", SessionUpdateProfileParams{PersistChanges: Bool(true)})
		}, "PUT /api/session/ses_1/update", `{"type":"profile","params":{"persistChanges":true}}`, successReply},
		{"Sessions.UpdateProxy", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.UpdateProxy(ctx, "ses_1", SessionUpdateProxyParams{
				Enabled: true, Location: &SessionProxyLocation{Country: "US", City: "Austin"},
			})
		}, "PUT /api/session/ses_1/update",
			`{"type":"proxy","params":{"enabled":true,"location":{"country":"US","city":"Austin"}}}`, successReply},
		{"Sessions.UpdateScreen", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.UpdateScreen(ctx, "ses_1", ScreenConfig{800, 600})
		}, "PUT /api/session/ses_1/update", `{"type":"screen","params":{"width":800,"height":600}}`, successReply},
		{"Sessions.StartCaptchaSolving", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.StartCaptchaSolving(ctx, "ses_1", SessionStartCaptchaSolvingParams{SolverType: CaptchaSolverTypeVisual})
		}, "PUT /api/session/ses_1/update", `{"type":"solveCaptchas","params":{"enabled":true,"solverType":"visual"}}`,
			`{"success":true,"solveCaptchas":true,"sessionId":"ses_1","telemetryReady":true}`},
		{"Sessions.StopCaptchaSolving", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.StopCaptchaSolving(ctx, "ses_1")
		}, "PUT /api/session/ses_1/update", `{"type":"solveCaptchas","params":{"enabled":false}}`,
			`{"success":true,"solveCaptchas":false,"sessionId":"ses_1"}`},
		{"Sessions.EventLogs.List", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.EventLogs.List(ctx, "ses_1", SessionEventLogListParams{
				Limit: Int(5), StartTimestamp: Ptr(Timestamp(1700000000000)),
				Types: []SessionEventType{SessionEventTypeTabOpened, SessionEventTypeCaptchaSolved},
			})
		}, "GET /api/session/ses_1/event-logs?limit=5&startTimestamp=1700000000000&types=tab_opened&types=captcha_solved", "",
			`{"data":[{"id":"e","sessionId":"ses_1","type":"tab_opened","metadata":{"a":1},"timestamp":1700000000001}],` + pageTotals + `}`},
		{"Sessions.Credentials.Fill", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.Credentials.Fill(ctx, "ses_1", CredentialFillParams{
				Credential: "login", Fields: []CredentialFillField{{Selector: "#password"}}, FrameURL: "https://f",
			})
		}, "POST /api/session/ses_1/credentials/fill",
			`{"credential":"login","fields":[{"selector":"#password"}],"frame":{"url":"https://f"}}`,
			`{"version":3,"pageId":"p","origin":"https://a","fields":[{"selector":"#password","outcome":"filled","secretId":"s","version":3,"expiresAt":"2026-01-02T03:04:05Z"}]}`},
		{"Sessions.WebMCP.ListTools", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.WebMCP.ListTools(ctx, "ses_1")
		}, "GET /api/session/ses_1/webmcp/tools", "",
			`{"tools":[{"toolRef":"ref_1","name":"buy","inputSchema":{"type":"object"},"annotations":{"readOnly":true},"source":{"provider":"native","tabId":"t","frame":{"id":"f","isMainFrame":true}}}],"nativeSupported":true,"truncated":false}`},
		{"Sessions.WebMCP.Invoke", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.WebMCP.Invoke(ctx, "ses_1", WebMCPInvokeParams{ToolRef: "ref_1", Input: map[string]any{"n": 1}})
		}, "POST /api/session/ses_1/webmcp/invoke", `{"toolRef":"ref_1","input":{"n":1}}`,
			`{"invocationId":"inv_1","status":"completed","output":[1],"untrustedContent":true,"durationMs":1.5}`},
		{"Sessions.WebMCP.Start", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.WebMCP.Start(ctx, "ses_1", WebMCPStartParams{ToolRef: "ref_1", TimeoutSeconds: Int(600)})
		}, "POST /api/session/ses_1/webmcp/invocations", `{"toolRef":"ref_1","timeoutSeconds":600}`, invocation},
		{"Sessions.WebMCP.GetResult", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.WebMCP.GetResult(ctx, "ses_1", "inv_1", WebMCPGetResultParams{WaitSeconds: Int(10)})
		}, "GET /api/session/ses_1/webmcp/invocations/inv_1?waitSeconds=10", "", invocation},
		{"Sessions.WebMCP.Cancel", func(ctx context.Context, c *Client) (any, error) {
			return c.Sessions.WebMCP.Cancel(ctx, "ses_1", "inv_1")
		}, "POST /api/session/ses_1/webmcp/invocations/inv_1/cancel", "", invocation},

		{"Profiles.Create", func(ctx context.Context, c *Client) (any, error) {
			return c.Profiles.Create(ctx, ProfileCreateParams{Name: "work"})
		}, "POST /api/profile", `{"name":"work"}`, `{"id":"prof_1","name":"work"}`},
		{"Profiles.Fork", func(ctx context.Context, c *Client) (any, error) {
			return c.Profiles.Fork(ctx, "prof_1", ProfileForkParams{Name: "copy"})
		}, "POST /api/profile/prof_1/fork", `{"name":"copy"}`, `{"id":"prof_2","name":"copy"}`},
		{"Profiles.Get", func(ctx context.Context, c *Client) (any, error) {
			return c.Profiles.Get(ctx, "prof_1")
		}, "GET /api/profile/prof_1", "", profileReply},
		{"Profiles.Update", func(ctx context.Context, c *Client) (any, error) {
			return c.Profiles.Update(ctx, "prof_1", ProfileUpdateParams{Name: String("")})
		}, "PUT /api/profile/prof_1", `{"name":""}`, profileReply},
		{"Profiles.Delete", func(ctx context.Context, c *Client) (any, error) {
			return c.Profiles.Delete(ctx, "prof_1")
		}, "DELETE /api/profile/prof_1", "", successReply},
		{"Profiles.DeleteMany", func(ctx context.Context, c *Client) (any, error) {
			return c.Profiles.DeleteMany(ctx, []string{"prof_1", "prof_2"})
		}, "DELETE /api/profiles", `{"ids":["prof_1","prof_2"]}`, successReply},
		{"Profiles.List", func(ctx context.Context, c *Client) (any, error) {
			return c.Profiles.List(ctx, ProfileListParams{Name: "a b", Page: Int(2)})
		}, "GET /api/profiles?name=a+b&page=2", "", `{"profiles":[` + profileReply + `],` + pageTotals + `}`},

		{"Extensions.Get", func(ctx context.Context, c *Client) (any, error) {
			return c.Extensions.Get(ctx, "ext_1")
		}, "GET /api/extensions/ext_1", "", extensionReply},
		{"Extensions.Delete", func(ctx context.Context, c *Client) (any, error) {
			return c.Extensions.Delete(ctx, "ext_1")
		}, "DELETE /api/extensions/ext_1", "", successReply},
		{"Extensions.DeleteMany", func(ctx context.Context, c *Client) (any, error) {
			return c.Extensions.DeleteMany(ctx, []string{"ext_1"})
		}, "DELETE /api/extensions", `{"ids":["ext_1"]}`, successReply},
		{"Extensions.List", func(ctx context.Context, c *Client) (any, error) {
			return c.Extensions.List(ctx, ExtensionListParams{Name: "block", Limit: Int(5)})
		}, "GET /api/extensions/list?limit=5&name=block", "", `{"extensions":[` + extensionReply + `],` + pageTotals + `}`},

		{"Web.Fetch", func(ctx context.Context, c *Client) (any, error) {
			return c.Web.Fetch(ctx, WebFetchParams{
				URL: "https://example.com/?a=1&b=2", FastMode: Bool(true),
				Outputs: &WebOutputs{Formats: Outputs(OutputTypeMarkdown, OutputTypeLinks)},
				Browser: &WebBrowser{SolveCaptchas: Bool(true)}, Cache: &WebCache{MaxAgeSeconds: Int(0)},
				Actions: &WebActions{Steps: []WebAction{{Type: WebActionTypeJS, Code: "1"}}},
			})
		}, "POST /api/web/fetch", `{"url":"https://example.com/?a=1&b=2","fastMode":true,
			"outputs":{"formats":[{"type":"markdown"},{"type":"links"}]},"browser":{"solveCaptchas":true},"cache":{"maxAgeSeconds":0},
			"actions":{"steps":[{"type":"js","code":"1"}]}}`, fetchReply},
		{"Web.StartFetch", func(ctx context.Context, c *Client) (any, error) {
			return c.Web.StartFetch(ctx, WebFetchParams{URL: "https://example.com"})
		}, "POST /api/web/fetch/job", `{"url":"https://example.com"}`, jobReply},
		{"Web.GetFetchStatus", func(ctx context.Context, c *Client) (any, error) {
			return c.Web.GetFetchStatus(ctx, "job_1")
		}, "GET /api/web/fetch/job_1/status", "", statusReply},
		{"Web.GetFetch", func(ctx context.Context, c *Client) (any, error) {
			return c.Web.GetFetch(ctx, "job_1")
		}, "GET /api/web/fetch/job_1", "", fetchReply},
		{"Web.Search", func(ctx context.Context, c *Client) (any, error) {
			return c.Web.Search(ctx, WebSearchParams{
				Query: "go", Location: &WebLocation{Country: "US"},
				Filters: &WebSearchFilters{InTitle: "sdk", Filetype: WebSearchFiletypePDF},
			})
		}, "POST /api/web/search",
			`{"query":"go","location":{"country":"US"},"filters":{"intitle":"sdk","filetype":"pdf"}}`, searchReply},
		{"Web.GetSearchStatus", func(ctx context.Context, c *Client) (any, error) {
			return c.Web.GetSearchStatus(ctx, "job_1")
		}, "GET /api/web/search/job_1/status", "", statusReply},
		{"Web.GetSearch", func(ctx context.Context, c *Client) (any, error) {
			return c.Web.GetSearch(ctx, "job_1")
		}, "GET /api/web/search/job_1", "", searchReply},
		{"Web.BatchFetch.Start", func(ctx context.Context, c *Client) (any, error) {
			return c.Web.BatchFetch.Start(ctx, WebBatchFetchStartParams{URLs: []string{"https://a", "https://b"}})
		}, "POST /api/web/batch-fetch", `{"urls":["https://a","https://b"]}`, jobReply},
		{"Web.BatchFetch.GetStatus", func(ctx context.Context, c *Client) (any, error) {
			return c.Web.BatchFetch.GetStatus(ctx, "job_1")
		}, "GET /api/web/batch-fetch/job_1/status", "", statusReply},
		{"Web.BatchFetch.Get", func(ctx context.Context, c *Client) (any, error) {
			return c.Web.BatchFetch.Get(ctx, "job_1", JobPageParams{Page: Int(2), BatchSize: Int(10)})
		}, "GET /api/web/batch-fetch/job_1?batchSize=10&page=2", "",
			`{"jobId":"job_1","status":"completed","data":[` + pageReply + `],"totalPages":11,"totalPageBatches":2,"currentPageBatch":2,"batchSize":10}`},
		{"Web.Crawl.Start", func(ctx context.Context, c *Client) (any, error) {
			return c.Web.Crawl.Start(ctx, WebCrawlStartParams{URL: "https://a", CrawlOptions: &WebCrawlOptions{MaxPages: Int(3)}})
		}, "POST /api/web/crawl", `{"url":"https://a","crawlOptions":{"maxPages":3}}`, jobReply},
		{"Web.Crawl.GetStatus", func(ctx context.Context, c *Client) (any, error) {
			return c.Web.Crawl.GetStatus(ctx, "job_1")
		}, "GET /api/web/crawl/job_1/status", "", statusReply},
		{"Web.Crawl.Get", func(ctx context.Context, c *Client) (any, error) {
			return c.Web.Crawl.Get(ctx, "job_1", JobPageParams{})
		}, "GET /api/web/crawl/job_1", "", `{"jobId":"job_1","status":"completed","data":[` + pageReply + `],"totalPages":1}`},

		{"Extract.Start", func(ctx context.Context, c *Client) (any, error) {
			return c.Extract.Start(ctx, ExtractStartParams{
				URLs: []string{"https://a"}, Schema: json.RawMessage(`{"type":"object"}`),
				SessionOptions: &SessionCreateParams{UseProxy: Bool(true)},
			})
		}, "POST /api/extract", `{"urls":["https://a"],"schema":{"type":"object"},"sessionOptions":{"useProxy":true}}`, jobReply},
		{"Extract.GetStatus", func(ctx context.Context, c *Client) (any, error) {
			return c.Extract.GetStatus(ctx, "job_1")
		}, "GET /api/extract/job_1/status", "", statusReply},
		{"Extract.Get", func(ctx context.Context, c *Client) (any, error) {
			return c.Extract.Get(ctx, "job_1")
		}, "GET /api/extract/job_1", "", `{"jobId":"job_1","status":"completed","data":{"price":3},"metadata":{"inputTokens":1}}`},

		{"Scrape.Start", func(ctx context.Context, c *Client) (any, error) {
			return c.Scrape.Start(ctx, ScrapeStartParams{URL: "https://a", ScrapeOptions: &ScrapeOptions{
				Formats: []ScrapeFormat{ScrapeFormatHTML}, OnlyMainContent: Bool(false),
			}})
		}, "POST /api/scrape", `{"url":"https://a","scrapeOptions":{"formats":["html"],"onlyMainContent":false}}`, jobReply},
		{"Scrape.GetStatus", func(ctx context.Context, c *Client) (any, error) {
			return c.Scrape.GetStatus(ctx, "job_1")
		}, "GET /api/scrape/job_1/status", "", statusReply},
		{"Scrape.Get", func(ctx context.Context, c *Client) (any, error) {
			return c.Scrape.Get(ctx, "job_1")
		}, "GET /api/scrape/job_1", "", `{"jobId":"job_1","status":"completed","data":{"metadata":{"title":["a","b"]},"markdown":"# Hi"}}`},
		{"Scrape.Batch.Start", func(ctx context.Context, c *Client) (any, error) {
			return c.Scrape.Batch.Start(ctx, ScrapeBatchStartParams{URLs: []string{"https://a"}})
		}, "POST /api/scrape/batch", `{"urls":["https://a"]}`, jobReply},
		{"Scrape.Batch.GetStatus", func(ctx context.Context, c *Client) (any, error) {
			return c.Scrape.Batch.GetStatus(ctx, "job_1")
		}, "GET /api/scrape/batch/job_1/status", "", statusReply},
		{"Scrape.Batch.Get", func(ctx context.Context, c *Client) (any, error) {
			return c.Scrape.Batch.Get(ctx, "job_1", JobPageParams{Page: Int(1)})
		}, "GET /api/scrape/batch/job_1?page=1", "", `{"jobId":"job_1","status":"completed","data":[` + pageReply + `],"totalScrapedPages":1}`},
		{"Crawl.Start", func(ctx context.Context, c *Client) (any, error) {
			return c.Crawl.Start(ctx, CrawlStartParams{URL: "https://a", IncludePatterns: []string{"/blog/*"}})
		}, "POST /api/crawl", `{"url":"https://a","includePatterns":["/blog/*"]}`, jobReply},
		{"Crawl.GetStatus", func(ctx context.Context, c *Client) (any, error) {
			return c.Crawl.GetStatus(ctx, "job_1")
		}, "GET /api/crawl/job_1/status", "", statusReply},
		{"Crawl.Get", func(ctx context.Context, c *Client) (any, error) {
			return c.Crawl.Get(ctx, "job_1", JobPageParams{BatchSize: Int(5)})
		}, "GET /api/crawl/job_1?batchSize=5", "", `{"jobId":"job_1","status":"completed","data":[` + pageReply + `],"totalCrawledPages":1}`},

		{"Team.GetCreditInfo", func(ctx context.Context, c *Client) (any, error) {
			return c.Team.GetCreditInfo(ctx)
		}, "GET /api/team/credit-info", "", `{"usage":1.5,"limit":100,"remaining":98.5}`},
		{"Usage.GetJob", func(ctx context.Context, c *Client) (any, error) {
			return c.Usage.GetJob(ctx, "job_1")
		}, "GET /api/usage/job/job_1", "", `{"creditsUsed":1.5,"totalTokens":10}`},
		{"StaticIPs.List", func(ctx context.Context, c *Client) (any, error) {
			return c.StaticIPs.List(ctx, StaticIPListParams{Status: StaticIPStatusActive, FromSubscription: Bool(false)})
		}, "GET /api/static-ips?fromSubscription=false&status=active", "",
			`{"staticIps":[{"id":"ip_1","region":"us","status":"active","ipAddress":"192.0.2.1","notes":"n"}],` + pageTotals + `}`},
		{"StaticIPs.Allocate", func(ctx context.Context, c *Client) (any, error) {
			return nil, c.StaticIPs.Allocate(ctx, StaticIPAllocateParams{IPCount: 2, Region: "us"})
		}, "POST /api/static-ips/allocate", `{"ipCount":2,"region":"us"}`, ``},
		{"StaticIPs.UpdateStatus", func(ctx context.Context, c *Client) (any, error) {
			return c.StaticIPs.UpdateStatus(ctx, StaticIPUpdateStatusParams{StaticIPIDs: []string{"ip_1"}, Status: StaticIPStatusInactive})
		}, "PUT /api/static-ips/status", `{"staticIpIds":["ip_1"],"status":"inactive"}`, successReply},

		{"Volumes.Create", func(ctx context.Context, c *Client) (any, error) {
			return c.Volumes.Create(ctx, VolumeCreateParams{Name: "data"})
		}, "POST /api/volume", `{"name":"data"}`, `{"id":"vol_1","name":"data","size":0,"transferAmount":1024}`},
		{"Volumes.Get", func(ctx context.Context, c *Client) (any, error) {
			return c.Volumes.Get(ctx, "my data")
		}, "GET /api/volume/my%20data", "", `{"id":"vol_1","name":"my data"}`},
		{"Volumes.Delete", func(ctx context.Context, c *Client) (any, error) {
			return c.Volumes.Delete(ctx, "vol_1")
		}, "DELETE /api/volume/vol_1", "", `{"deleted":true,"id":"vol_1","name":"data"}`},
		{"Volumes.List", func(ctx context.Context, c *Client) (any, error) {
			return c.Volumes.List(ctx, VolumeListParams{Search: "da"})
		}, "GET /api/volume?search=da", "", `{"volumes":[{"id":"vol_1","name":"data"}],` + pageTotals + `}`},
		{"Disks.Create", func(ctx context.Context, c *Client) (any, error) {
			return c.Disks.Create(ctx, DiskCreateParams{SourceDiskID: "disk_0", Name: "mac"})
		}, "POST /api/disks", `{"sourceDiskId":"disk_0","name":"mac"}`, diskReply},
		{"Disks.Get", func(ctx context.Context, c *Client) (any, error) {
			return c.Disks.Get(ctx, "disk_1", DiskGetParams{Region: RegionUSWest})
		}, "GET /api/disks/disk_1?region=us-west", "", diskReply},
		{"Disks.Delete", func(ctx context.Context, c *Client) (any, error) {
			return c.Disks.Delete(ctx, "disk_1")
		}, "DELETE /api/disks/disk_1", "", diskReply},
		{"Disks.Snapshot", func(ctx context.Context, c *Client) (any, error) {
			return c.Disks.Snapshot(ctx, "disk_1", DiskSnapshotParams{Name: "clean"})
		}, "POST /api/disks/disk_1/snapshot", `{"name":"clean"}`, diskReply},
		{"Disks.List", func(ctx context.Context, c *Client) (any, error) {
			return c.Disks.List(ctx, DiskListParams{Kind: DiskKindSnapshot, Offset: Int(0)})
		}, "GET /api/disks?kind=snapshot&offset=0", "", `{"disks":[` + diskReply + `],"totalCount":1}`},

		{"Sandboxes.Create", func(ctx context.Context, c *Client) (any, error) {
			return sandboxInfo(c.Sandboxes.Create(ctx, SandboxCreateParams{
				ImageName: "node", CPU: Int(2), MemoryMiB: Int(2048), AllowOut: []string{"example.com"},
				ExposedPorts: []SandboxExposeParams{{Port: 3000, Auth: Bool(true)}},
				Mounts:       map[string]SandboxVolumeMount{"/data": {ID: "vol_1", Type: VolumeMountTypeReadOnly}},
				Secrets:      map[string]SecretReference{"TOKEN": SecretRef("token")}, Vault: VaultRef("prod"),
			}))
		}, "POST /api/sandbox", `{"imageName":"node","vcpus":2,"memMiB":2048,"allowOut":["example.com"],
			"exposedPorts":[{"port":3000,"auth":true}],"mounts":{"/data":{"id":"vol_1","type":"ro"}},
			"secrets":{"TOKEN":{"name":"token"}},"vault":"prod"}`, sandboxReply},
		{"Sandboxes.Get", func(ctx context.Context, c *Client) (any, error) {
			return sandboxInfo(c.Sandboxes.Get(ctx, "sbx_1"))
		}, "GET /api/sandbox/sbx_1", "", sandboxReply},
		{"Sandboxes.Stop", func(ctx context.Context, c *Client) (any, error) {
			return c.Sandboxes.Stop(ctx, "sbx_1")
		}, "PUT /api/sandbox/sbx_1/stop", "", successReply},
		{"Sandboxes.List", func(ctx context.Context, c *Client) (any, error) {
			return c.Sandboxes.List(ctx, SandboxListParams{Status: SandboxStatusActive})
		}, "GET /api/sandboxes?limit=10&page=1&status=active", "", `{"sandboxes":[` + sandboxReply + `],` + pageTotals + `}`},
		{"Sandboxes.ListImages", func(ctx context.Context, c *Client) (any, error) {
			return c.Sandboxes.ListImages(ctx, SandboxImageListParams{
				Sources: []SandboxImageSource{SandboxImageSourcePublic, SandboxImageSourceTeam},
			})
		}, "GET /api/images?source=public&source=team", "",
			`{"images":[{"id":"img_1","imageName":"node","namespace":"public","source":"public","imageInit":{"cmd":["a"]},"uploaded":true,"createdAt":"2026-01-02T03:04:05Z"}],` + pageTotals + `}`},
		{"Sandboxes.DeleteImage", func(ctx context.Context, c *Client) (any, error) {
			return c.Sandboxes.DeleteImage(ctx, "img_1")
		}, "DELETE /api/images/img_1", "", `{"deleted":true,"id":"img_1","imageName":"app","uploaded":true}`},
		{"Sandboxes.DeleteImages", func(ctx context.Context, c *Client) (any, error) {
			return c.Sandboxes.DeleteImages(ctx, []string{"img_1", "img_2"})
		}, "DELETE /api/images", `{"ids":["img_1","img_2"]}`,
			`{"deleted":[{"deleted":true,"id":"img_1","imageName":"app","uploaded":true}],"failed":[{"key":"img_2","message":"in use","statusCode":409}]}`},
		{"Sandboxes.ListSnapshots", func(ctx context.Context, c *Client) (any, error) {
			return c.Sandboxes.ListSnapshots(ctx, SandboxSnapshotListParams{
				ImageName: "node", Statuses: []SandboxSnapshotStatus{SandboxSnapshotStatusCreated},
			})
		}, "GET /api/snapshots?imageName=node&status=created", "", `{"snapshots":[` + snapshotReply + `],` + pageTotals + `}`},
		{"Sandboxes.GetSnapshot", func(ctx context.Context, c *Client) (any, error) {
			snapshot, err := c.Sandboxes.GetSnapshot(ctx, "ready")
			return map[string]any{"snapshot": snapshot}, err
		}, "GET /api/snapshots/ready", "", `{"snapshot":` + snapshotReply + `}`},
		{"Sandboxes.DeleteSnapshot", func(ctx context.Context, c *Client) (any, error) {
			return c.Sandboxes.DeleteSnapshot(ctx, "snap_1")
		}, "DELETE /api/snapshots/snap_1", "", `{"deleted":true}`},
	}
	list = append(list, agentEndpoints("HyperAgent", "hyper-agent",
		func(c *Client) *AgentTasksService[HyperAgentStartParams] { return c.Agents.HyperAgent },
		HyperAgentStartParams{Task: "t", EnableVisualMode: Bool(true)}, `{"task":"t","enableVisualMode":true}`)...)
	list = append(list, agentEndpoints("BrowserUse", "browser-use",
		func(c *Client) *AgentTasksService[BrowserUseStartParams] { return c.Agents.BrowserUse },
		BrowserUseStartParams{
			Task: "t", InitialActions: []map[string]map[string]any{{"open_tab": {"url": "https://a"}}},
			SensitiveData: map[string]string{"x_user": "u"}, OutputModelSchema: map[string]any{"type": "object"},
		}, `{"task":"t","initialActions":[{"open_tab":{"url":"https://a"}}],"sensitiveData":{"x_user":"u"},"outputModelSchema":{"type":"object"}}`)...)
	list = append(list, agentEndpoints("ClaudeComputerUse", "claude-computer-use",
		func(c *Client) *AgentTasksService[ClaudeComputerUseStartParams] { return c.Agents.ClaudeComputerUse },
		ClaudeComputerUseStartParams{
			Task: "t", ReasoningEffort: ReasoningEffortHigh, UseCustomAPIKeys: Bool(true),
			APIKeys: &AgentAPIKeys{Anthropic: "k"}, BaseURLs: &AgentBaseURLs{Anthropic: "https://a"},
		}, `{"task":"t","reasoningEffort":"high","useCustomApiKeys":true,"apiKeys":{"anthropic":"k"},"baseUrls":{"anthropic":"https://a"}}`)...)
	list = append(list, agentEndpoints("CUA", "cua",
		func(c *Client) *AgentTasksService[CUAStartParams] { return c.Agents.CUA },
		CUAStartParams{Task: "t", MaxSteps: Int(5)}, `{"task":"t","maxSteps":5}`)...)
	list = append(list, agentEndpoints("GeminiComputerUse", "gemini-computer-use",
		func(c *Client) *AgentTasksService[GeminiComputerUseStartParams] { return c.Agents.GeminiComputerUse },
		GeminiComputerUseStartParams{Task: "t", UseComputerAction: Bool(true)}, `{"task":"t","useComputerAction":true}`)...)
	list = append(list, agentEndpoints("GrokComputerUse", "grok-computer-use",
		func(c *Client) *AgentTasksService[GrokComputerUseStartParams] { return c.Agents.GrokComputerUse },
		GrokComputerUseStartParams{Task: "t", KeepBrowserOpen: Bool(true)}, `{"task":"t","keepBrowserOpen":true}`)...)
	list = append(list, agentEndpoints("MetaComputerUse", "meta-computer-use",
		func(c *Client) *AgentTasksService[MetaComputerUseStartParams] { return c.Agents.MetaComputerUse },
		MetaComputerUseStartParams{Task: "t", SessionID: "ses_1"}, `{"task":"t","sessionId":"ses_1"}`)...)
	list = append(list, agentEndpoints("JevComputerUse", "jev",
		func(c *Client) *AgentTasksService[JevComputerUseStartParams] { return c.Agents.JevComputerUse },
		JevComputerUseStartParams{Task: "t", StartURL: "https://a"}, `{"task":"t","startUrl":"https://a"}`)...)
	return append(list, computerActionEndpoints()...)
}

func sandboxInfo(sandbox *Sandbox, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return sandbox.Info(), nil
}

func agentEndpoints[P any](
	name, slug string, service func(*Client) *AgentTasksService[P], params P, body string,
) []endpoint {
	name = "Agents." + name + "."
	path := "/api/task/" + slug
	return []endpoint{
		{name + "Start", func(ctx context.Context, c *Client) (any, error) {
			return service(c).Start(ctx, params)
		}, "POST " + path, body, `{"jobId":"job_1","liveUrl":"https://live/job_1"}`},
		{name + "GetStatus", func(ctx context.Context, c *Client) (any, error) {
			return service(c).GetStatus(ctx, "job_1")
		}, "GET " + path + "/job_1/status", "", statusReply},
		{name + "Get", func(ctx context.Context, c *Client) (any, error) {
			return service(c).Get(ctx, "job_1")
		}, "GET " + path + "/job_1", "", taskReply},
		{name + "Stop", func(ctx context.Context, c *Client) (any, error) {
			return service(c).Stop(ctx, "job_1")
		}, "PUT " + path + "/job_1/stop", "", successReply},
		{name + "List", func(ctx context.Context, c *Client) (any, error) {
			return service(c).List(ctx, AgentTaskListParams{Task: "buy", Limit: Int(5)})
		}, "GET " + path + "?limit=5&task=buy", "",
			`{"tasks":[{"id":"job_1","status":"stopped","task":"buy","createdAt":"2026-01-02T03:04:05Z"}],` + pageTotals + `}`},
	}
}

func computerActionEndpoints() []endpoint {
	type service = *ComputerActionService
	type result = *ComputerActionResponse
	screenshot := ComputerActionOptions{ReturnScreenshot: true}
	action := func(name, body string, call func(context.Context, service) (result, error)) endpoint {
		return endpoint{"ComputerAction." + name, func(ctx context.Context, c *Client) (any, error) {
			return call(ctx, c.ComputerAction)
		}, "POST /computer-action", body,
			`{"success":true,"screenshot":"aGk=","message":"ok","data":{"x":1,"y":2,"clipboardText":"c","windows":[{"id":"w","name":"n","active":true}]}}`}
	}
	return []endpoint{
		action("Execute", `{"action":"screenshot"}`, func(ctx context.Context, s service) (result, error) {
			return s.Execute(ctx, createdSession, ComputerActionParams{Action: ComputerActionTypeScreenshot})
		}),
		action("Click", `{"action":"click","x":0,"y":5,"button":"left","numClicks":1,"returnScreenshot":false}`,
			func(ctx context.Context, s service) (result, error) {
				return s.Click(ctx, createdSession, ComputerActionClickParams{X: Int(0), Y: Int(5)})
			}),
		action("MoveMouse", `{"action":"move_mouse","x":0,"y":7,"returnScreenshot":true}`,
			func(ctx context.Context, s service) (result, error) {
				return s.MoveMouse(ctx, createdSession, 0, 7, screenshot)
			}),
		action("MouseDown", `{"action":"mouse_down","button":"left","returnScreenshot":false}`,
			func(ctx context.Context, s service) (result, error) {
				return s.MouseDown(ctx, createdSession, "", ComputerActionOptions{})
			}),
		action("MouseUp", `{"action":"mouse_up","button":"right","returnScreenshot":true}`,
			func(ctx context.Context, s service) (result, error) {
				return s.MouseUp(ctx, createdSession, MouseButtonRight, screenshot)
			}),
		action("Drag", `{"action":"drag","path":[{"x":1,"y":2},{"x":3,"y":4}],"returnScreenshot":false}`,
			func(ctx context.Context, s service) (result, error) {
				return s.Drag(ctx, createdSession, ComputerActionDragParams{Path: []Coordinate{{1, 2}, {3, 4}}})
			}),
		action("Scroll", `{"action":"scroll","x":1,"y":2,"scrollX":0,"scrollY":-3,"keys":["Shift_L"],"returnScreenshot":false}`,
			func(ctx context.Context, s service) (result, error) {
				return s.Scroll(ctx, createdSession, ComputerActionScrollParams{
					X: Int(1), Y: Int(2), ScrollY: -3, Keys: []string{"Shift_L"},
				})
			}),
		action("TypeText", `{"action":"type_text","text":"<hi>","returnScreenshot":true}`,
			func(ctx context.Context, s service) (result, error) {
				return s.TypeText(ctx, createdSession, "<hi>", screenshot)
			}),
		action("PressKeys", `{"action":"press_keys","keys":["Control_L","a"],"returnScreenshot":true}`,
			func(ctx context.Context, s service) (result, error) {
				return s.PressKeys(ctx, createdSession, []string{"Control_L", "a"}, screenshot)
			}),
		action("HoldKey", `{"action":"hold_key","key":"a","duration":1.5,"returnScreenshot":true}`,
			func(ctx context.Context, s service) (result, error) {
				return s.HoldKey(ctx, createdSession, "a", 1500*time.Millisecond, screenshot)
			}),
		action("Screenshot", `{"action":"screenshot"}`, func(ctx context.Context, s service) (result, error) {
			return s.Screenshot(ctx, createdSession)
		}),
		action("CursorPosition", `{"action":"cursor_position","returnScreenshot":false}`,
			func(ctx context.Context, s service) (result, error) {
				return s.CursorPosition(ctx, createdSession, ComputerActionOptions{})
			}),
		action("GetClipboardText", `{"action":"get_clipboard_text","returnScreenshot":false}`,
			func(ctx context.Context, s service) (result, error) {
				return s.GetClipboardText(ctx, createdSession, ComputerActionOptions{})
			}),
		action("PutSelectionText", `{"action":"put_selection_text","text":"","returnScreenshot":false}`,
			func(ctx context.Context, s service) (result, error) {
				return s.PutSelectionText(ctx, createdSession, "", ComputerActionOptions{})
			}),
		action("ListWindows", `{"action":"list_windows","returnScreenshot":true}`,
			func(ctx context.Context, s service) (result, error) {
				return s.ListWindows(ctx, createdSession, screenshot)
			}),
	}
}

func TestEndpoints(t *testing.T) {
	for _, test := range endpoints() {
		t.Run(test.name, func(t *testing.T) {
			api := newFakeAPI(t, reply{Body: test.reply})
			createdSession.ComputerActionEndpoint = api.URL + "/computer-action"
			result, err := test.call(context.Background(), api.client())
			noError(t, err)

			requests := api.received()
			if len(requests) != 1 {
				t.Fatalf("sent %d requests, want 1", len(requests))
			}
			request := requests[0]
			got := request.Method + " " + request.Path
			if request.Query != "" {
				got += "?" + request.Query
			}
			if got != test.request {
				t.Errorf("request = %s\nwant      %s", got, test.request)
			}
			checkJSON(t, "body", request.Body, test.body)
			if key := request.Header.Get("X-Api-Key"); key != "test-key" {
				t.Errorf("x-api-key = %q", key)
			}
			if contentType := request.Header.Get("Content-Type"); (contentType == "application/json") != (test.body != "") {
				t.Errorf("content-type = %q with body %q", contentType, test.body)
			}
			if agent := request.Header.Get("User-Agent"); !strings.HasPrefix(agent, "hyperbrowser-go/"+Version+" ") {
				t.Errorf("user-agent = %q", agent)
			}
			if test.reply == "" {
				return
			}
			encoded, err := json.Marshal(result)
			noError(t, err)
			checkContains(t, "result", decodeJSON(t, string(encoded)), decodeJSON(t, test.reply))
			if raw, ok := result.(interface{ RawJSON() string }); ok && raw.RawJSON() != test.reply {
				t.Errorf("RawJSON = %s", raw.RawJSON())
			}
		})
	}
}

// checkContains checks that got has everything that want has.
func checkContains(t *testing.T, path string, got, want any) {
	t.Helper()
	switch want := want.(type) {
	case map[string]any:
		object, ok := got.(map[string]any)
		if !ok {
			t.Errorf("%s = %v, want an object", path, got)
			return
		}
		for name, value := range want {
			checkContains(t, path+"."+name, object[name], value)
		}
	case []any:
		list, ok := got.([]any)
		if !ok || len(list) != len(want) {
			t.Errorf("%s = %v, want %v", path, got, want)
			return
		}
		for i := range want {
			checkContains(t, fmt.Sprintf("%s[%d]", path, i), list[i], want[i])
		}
	default:
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}
}

// iterators call every All method that pages through a list.
var iterators = map[string]struct {
	list string
	call func(context.Context, *Client) ([]string, error)
}{
	"Sessions.All": {"sessions", func(ctx context.Context, c *Client) ([]string, error) {
		return collect(c.Sessions.All(ctx, SessionListParams{}), func(v Session) string { return v.ID })
	}},
	"Sessions.EventLogs.All": {"data", func(ctx context.Context, c *Client) ([]string, error) {
		return collect(c.Sessions.EventLogs.All(ctx, "ses_1", SessionEventLogListParams{}), func(v SessionEventLog) string { return v.ID })
	}},
	"Profiles.All": {"profiles", func(ctx context.Context, c *Client) ([]string, error) {
		return collect(c.Profiles.All(ctx, ProfileListParams{}), func(v Profile) string { return v.ID })
	}},
	"Extensions.All": {"extensions", func(ctx context.Context, c *Client) ([]string, error) {
		return collect(c.Extensions.All(ctx, ExtensionListParams{}), func(v Extension) string { return v.ID })
	}},
	"StaticIPs.All": {"staticIps", func(ctx context.Context, c *Client) ([]string, error) {
		return collect(c.StaticIPs.All(ctx, StaticIPListParams{}), func(v StaticIP) string { return v.ID })
	}},
	"Volumes.All": {"volumes", func(ctx context.Context, c *Client) ([]string, error) {
		return collect(c.Volumes.All(ctx, VolumeListParams{}), func(v Volume) string { return v.ID })
	}},
	"Sandboxes.All": {"sandboxes", func(ctx context.Context, c *Client) ([]string, error) {
		return collect(c.Sandboxes.All(ctx, SandboxListParams{}), func(v SandboxInfo) string { return v.ID })
	}},
	"Sandboxes.AllImages": {"images", func(ctx context.Context, c *Client) ([]string, error) {
		return collect(c.Sandboxes.AllImages(ctx, SandboxImageListParams{}), func(v SandboxImage) string { return v.ID })
	}},
	"Sandboxes.AllSnapshots": {"snapshots", func(ctx context.Context, c *Client) ([]string, error) {
		return collect(c.Sandboxes.AllSnapshots(ctx, SandboxSnapshotListParams{}), func(v SandboxSnapshot) string { return v.ID })
	}},
	"Secrets.All": {"secrets", func(ctx context.Context, c *Client) ([]string, error) {
		return collect(c.Secrets.All(ctx, SecretListParams{}), func(v Secret) string { return v.ID })
	}},
	"Vaults.All": {"vaults", func(ctx context.Context, c *Client) ([]string, error) {
		return collect(c.Vaults.All(ctx, VaultListParams{}), func(v Vault) string { return v.ID })
	}},
	"Agents.HyperAgent.All": {"tasks", func(ctx context.Context, c *Client) ([]string, error) {
		return collect(c.Agents.HyperAgent.All(ctx, AgentTaskListParams{}), func(v AgentTaskSummary) string { return v.ID })
	}},
}

func collect[T any](items iter.Seq2[T, error], id func(T) string) ([]string, error) {
	var ids []string
	for item, err := range items {
		if err != nil {
			return ids, err
		}
		ids = append(ids, id(item))
	}
	return ids, nil
}

func TestIterators(t *testing.T) {
	for name, test := range iterators {
		t.Run(name, func(t *testing.T) {
			page := func(number int, ids string) reply {
				return reply{Body: fmt.Sprintf(`{%q:[%s],"totalCount":3,"page":%d,"perPage":2}`, test.list, ids, number)}
			}
			api := newFakeAPI(t, page(1, `{"id":"a"},{"id":"b"}`), page(2, `{"id":"c"}`))
			ids, err := test.call(context.Background(), api.client())
			noError(t, err)
			if got := strings.Join(ids, ""); got != "abc" {
				t.Errorf("items = %s, want abc", got)
			}
			requests := api.received()
			if len(requests) != 2 || !strings.Contains(requests[0].Query, "page=1") || !strings.Contains(requests[1].Query, "page=2") {
				t.Errorf("requests = %v", requests)
			}
		})
	}
}

// testedElsewhere are the methods with tests of their own.
var testedElsewhere = map[string]string{
	"ComputerAction.ExecuteByID": "TestComputerActionExecuteByID",
	"Disks.All":                  "TestDisksAll",
	"Extensions.Create":          "TestExtensionsCreate",
	"Sessions.UploadFile":        "TestSessionsUploadFile",
}

// TestEveryMethodIsTested keeps the tables above complete.
func TestEveryMethodIsTested(t *testing.T) {
	tested := map[string]bool{}
	for _, test := range endpoints() {
		tested[test.name] = true
	}
	for name := range iterators {
		tested[name] = true
	}
	for name := range testedElsewhere {
		tested[name] = true
	}
	var walk func(prefix string, service reflect.Value)
	walk = func(prefix string, service reflect.Value) {
		for i := range service.NumMethod() {
			name := prefix + service.Type().Method(i).Name
			switch {
			case strings.HasSuffix(name, ".StartAndWait"), strings.HasSuffix(name, "StartFetchAndWait"):
				// See TestStartAndWait.
			case strings.HasPrefix(name, "Secrets."), strings.HasPrefix(name, "Vaults."):
				// See secrets_test.go.
			case strings.HasPrefix(name, "Agents.") && strings.HasSuffix(name, ".All"):
				// The agents share one implementation.
			case !tested[name]:
				t.Errorf("%s has no test", name)
			}
		}
		fields := service.Elem()
		for i := range fields.NumField() {
			if field := fields.Type().Field(i); field.IsExported() {
				walk(prefix+field.Name+".", fields.Field(i))
			}
		}
	}
	walk("", reflect.ValueOf(testClient("http://localhost")))
}
