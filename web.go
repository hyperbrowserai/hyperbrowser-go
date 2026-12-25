package hyperbrowser

import (
	"context"
	"encoding/json"
)

// WebService fetches, searches and crawls the web.
type WebService struct {
	// Crawl reads a whole site by following its links.
	Crawl *WebCrawlService
	// BatchFetch fetches many pages in one job.
	BatchFetch *WebBatchFetchService

	core *core
}

// StealthMode is how hard a fetch tries not to look automated.
type StealthMode string

const (
	StealthModeNone  StealthMode = "none"
	StealthModeAuto  StealthMode = "auto"
	StealthModeUltra StealthMode = "ultra"
)

// SanitizeMode is how much of a page is removed before it is returned.
type SanitizeMode string

const (
	SanitizeModeNone     SanitizeMode = "none"
	SanitizeModeBasic    SanitizeMode = "basic"
	SanitizeModeAdvanced SanitizeMode = "advanced"
)

// OutputType is a form a fetched page can be returned in.
type OutputType string

const (
	OutputTypeMarkdown   OutputType = "markdown"
	OutputTypeHTML       OutputType = "html"
	OutputTypeLinks      OutputType = "links"
	OutputTypeScreenshot OutputType = "screenshot"
	OutputTypeJSON       OutputType = "json"
	OutputTypeBranding   OutputType = "branding"
)

// OutputFormat asks for one form of a page. The fields after Type apply only
// to the type they name.
type OutputFormat struct {
	Type OutputType `json:"type"`

	// Schema (json) is a JSON Schema for the result: a json.RawMessage, a map,
	// or anything else that encodes to one.
	Schema any `json:"schema,omitzero"`
	// Prompt (json) says what to extract.
	Prompt string `json:"prompt,omitzero"`

	// FullPage (screenshot) captures the whole page.
	FullPage *bool `json:"fullPage,omitzero"`
	// Format (screenshot) is the image format.
	Format ScreenshotFormat `json:"format,omitzero"`
	// CropToContent (screenshot) trims empty space below the content, between
	// the two heights in pixels.
	CropToContent          *bool `json:"cropToContent,omitzero"`
	CropToContentMaxHeight *int  `json:"cropToContentMaxHeight,omitzero"`
	CropToContentMinHeight *int  `json:"cropToContentMinHeight,omitzero"`
	// WaitFor (screenshot) is how many milliseconds to wait before capturing.
	WaitFor *int `json:"waitFor,omitzero"`
	// HighQuality (screenshot) captures at a higher quality.
	HighQuality *bool `json:"highQuality,omitzero"`
}

// Outputs returns plain formats of these types, for WebOutputs.Formats.
func Outputs(types ...OutputType) []OutputFormat {
	formats := make([]OutputFormat, len(types))
	for i, t := range types {
		formats[i].Type = t
	}
	return formats
}

// WebOutputs choose what is returned for each page.
type WebOutputs struct {
	// Formats defaults to markdown.
	Formats  []OutputFormat `json:"formats,omitzero"`
	Sanitize SanitizeMode   `json:"sanitize,omitzero"`
	// IncludeSelectors and ExcludeSelectors are CSS selectors.
	IncludeSelectors []string      `json:"includeSelectors,omitzero"`
	ExcludeSelectors []string      `json:"excludeSelectors,omitzero"`
	StorageState     *StorageState `json:"storageState,omitzero"`
}

// WebLocation is where a request appears to come from.
type WebLocation struct {
	Country string `json:"country,omitzero"`
	State   string `json:"state,omitzero"`
	City    string `json:"city,omitzero"`
}

// WebBrowser configures the browser that loads the page.
type WebBrowser struct {
	Screen    *ScreenConfig `json:"screen,omitzero"`
	ProfileID string        `json:"profileId,omitzero"`
	// SolveCaptchas solves captchas as they appear. It needs a paid plan.
	SolveCaptchas        *bool             `json:"solveCaptchas,omitzero"`
	SolverType           CaptchaSolverType `json:"solverType,omitzero"`
	AcceptCookies        *bool             `json:"acceptCookies,omitzero"`
	OperatingSystem      OperatingSystem   `json:"operatingSystem,omitzero"`
	DisableSoftwareWebGL *bool             `json:"disableSoftwareWebGL,omitzero"`
	Region               Region            `json:"region,omitzero"`
	Location             *WebLocation      `json:"location,omitzero"`
}

// WebNavigation configures how the page is loaded.
type WebNavigation struct {
	WaitUntil WaitUntil `json:"waitUntil,omitzero"`
	TimeoutMs *int      `json:"timeoutMs,omitzero"`
	// WaitFor is extra milliseconds to wait after the page loads.
	WaitFor *int `json:"waitFor,omitzero"`
}

// WebCache allows a stored copy of the page to be returned.
type WebCache struct {
	// MaxAgeSeconds is the oldest acceptable copy. 0 always loads the page.
	MaxAgeSeconds *int `json:"maxAgeSeconds,omitzero"`
}

// WebActionType is a kind of page action.
type WebActionType string

const (
	WebActionTypeClick  WebActionType = "click"
	WebActionTypeType   WebActionType = "type"
	WebActionTypeScroll WebActionType = "scroll"
	WebActionTypeWait   WebActionType = "wait"
	WebActionTypeJS     WebActionType = "js"
)

// WebAction is a step to run on the page before reading it. The fields after
// Type apply only to the types they name.
type WebAction struct {
	Type WebActionType `json:"type"`
	// Selector (click, type, wait until "selector") is a CSS selector.
	Selector string `json:"selector,omitzero"`
	// Button (click) is "left", "middle" or "right".
	Button MouseButton `json:"button,omitzero"`
	// DoubleClick (click) clicks twice.
	DoubleClick *bool `json:"doubleClick,omitzero"`
	// Text (type) is what to type.
	Text *string `json:"text,omitzero"`
	// DelayMs (type) is the pause between keys.
	DelayMs *int `json:"delayMs,omitzero"`
	// Clear (type) empties the input first.
	Clear *bool `json:"clear,omitzero"`
	// DeltaX and DeltaY (scroll) are distances in pixels.
	DeltaX *int `json:"deltaX,omitzero"`
	DeltaY *int `json:"deltaY,omitzero"`
	// To (scroll) is "start" or "end", instead of a distance.
	To string `json:"to,omitzero"`
	// Until (wait) is "duration", "selector" or "state".
	Until string `json:"until,omitzero"`
	// DurationMs (wait until "duration") is how long to wait.
	DurationMs *int `json:"durationMs,omitzero"`
	// State is "attached", "visible" or "hidden" (wait until "selector"), or a
	// WaitUntil value (wait until "state").
	State string `json:"state,omitzero"`
	// IdleTimeMs (wait until "state") is how long the network must be quiet.
	IdleTimeMs *int `json:"idleTimeMs,omitzero"`
	// Code (js) is JavaScript to run. Its value is in ActionReplay.Results.
	Code string `json:"code,omitzero"`
	// TimeoutMs bounds this step.
	TimeoutMs *int `json:"timeoutMs,omitzero"`
}

// WebActionsMode is what happens when a step fails.
type WebActionsMode string

const (
	// WebActionsModeStrict fails the fetch at the first failing step. It is
	// the default.
	WebActionsModeStrict WebActionsMode = "strict"
	// WebActionsModeBestEffort records the failure and continues. Running out
	// of the total time still fails the fetch.
	WebActionsModeBestEffort WebActionsMode = "bestEffort"
)

// WebActions are steps to run on the page before reading it.
type WebActions struct {
	Steps []WebAction `json:"steps,omitzero"`
	// TimeoutMs bounds all the steps together.
	TimeoutMs *int           `json:"timeoutMs,omitzero"`
	Mode      WebActionsMode `json:"mode,omitzero"`
}

// WebActionReplay is what the steps did.
type WebActionReplay struct {
	StrictMode bool               `json:"strictMode"`
	Failures   []WebActionFailure `json:"failures"`
	// Results has the value of each js step.
	Results []WebActionResult `json:"results"`
}

// WebActionFailure is a step that failed.
type WebActionFailure struct {
	StepIndex int `json:"stepIndex"`
	// Step is the step as sent, with typed text and code redacted.
	Step             map[string]any `json:"step"`
	PageURLAtFailure string         `json:"pageUrlAtFailure"`
	TimeoutMsApplied int            `json:"timeoutMsApplied"`
	TimedOut         bool           `json:"timedOut"`
	Error            struct {
		Name    string `json:"name"`
		Message string `json:"message"`
	} `json:"error"`
}

// WebActionResult is a value a step returned.
type WebActionResult struct {
	StepIndex int             `json:"stepIndex"`
	Value     json.RawMessage `json:"value"`
}

// WebFetchParams describes a page to fetch.
type WebFetchParams struct {
	URL     string      `json:"url"`
	Stealth StealthMode `json:"stealth,omitzero"`
	// FastMode speeds up fetches that return only markdown, HTML or links.
	FastMode   *bool          `json:"fastMode,omitzero"`
	Outputs    *WebOutputs    `json:"outputs,omitzero"`
	Browser    *WebBrowser    `json:"browser,omitzero"`
	Navigation *WebNavigation `json:"navigation,omitzero"`
	Cache      *WebCache      `json:"cache,omitzero"`
	Actions    *WebActions    `json:"actions,omitzero"`
}

// WebPageContent is a page in the formats that were asked for.
type WebPageContent struct {
	Metadata map[string]any `json:"metadata"`
	// StatusCode is the page's own HTTP status, nil when the browser got no
	// response.
	StatusCode *int `json:"statusCode"`
	// FinalURL is where redirects ended.
	FinalURL   string   `json:"finalUrl"`
	Markdown   string   `json:"markdown"`
	HTML       string   `json:"html"`
	Links      []string `json:"links"`
	Screenshot string   `json:"screenshot"`
	// JSON is in the shape of the schema. Decode it with json.Unmarshal.
	JSON     json.RawMessage  `json:"json"`
	Branding *BrandingProfile `json:"branding"`
}

// WebFetchData is a fetched page.
type WebFetchData struct {
	WebPageContent
	// ActionReplay is set when the request had Actions.
	ActionReplay *WebActionReplay `json:"actionReplay"`
}

// WebFetchResponse is the result of a fetch.
type WebFetchResponse struct {
	response
	JobID  string        `json:"jobId"`
	Status JobStatus     `json:"status"`
	Error  string        `json:"error"`
	Data   *WebFetchData `json:"data"`
}

// Fetch loads a page and returns its content. The call waits for the page, so
// raise the client's timeout with option.WithTimeout for slow pages or long
// Actions, or use StartFetch.
func (s *WebService) Fetch(ctx context.Context, params WebFetchParams) (*WebFetchResponse, error) {
	return post[WebFetchResponse](ctx, s.core, pathf("/web/fetch"), params)
}

// StartFetch begins a fetch as a job, without waiting for the page.
func (s *WebService) StartFetch(ctx context.Context, params WebFetchParams) (*JobStartResponse, error) {
	return post[JobStartResponse](ctx, s.core, pathf("/web/fetch/job"), params)
}

// GetFetchStatus returns a fetch's status without its content.
func (s *WebService) GetFetchStatus(ctx context.Context, jobID string) (*JobStatusResponse, error) {
	return get[JobStatusResponse](ctx, s.core, pathf("/web/fetch/%s/status", jobID), nil)
}

// GetFetch returns a fetch, with its content once it has completed.
func (s *WebService) GetFetch(ctx context.Context, jobID string) (*WebFetchResponse, error) {
	return get[WebFetchResponse](ctx, s.core, pathf("/web/fetch/%s", jobID), nil)
}

// StartFetchAndWait is Fetch as a job: it polls instead of holding one request
// open. A job that ran and failed is returned with JobStatusFailed and no Go
// error.
func (s *WebService) StartFetchAndWait(ctx context.Context, params WebFetchParams) (*WebFetchResponse, error) {
	return startAndWait(ctx, s.core, "web fetch job", params, s.StartFetch, s.GetFetchStatus, s.GetFetch)
}

// WebSearchFiletype limits a search to one type of document.
type WebSearchFiletype string

const (
	WebSearchFiletypePDF  WebSearchFiletype = "pdf"
	WebSearchFiletypeDOC  WebSearchFiletype = "doc"
	WebSearchFiletypeDOCX WebSearchFiletype = "docx"
	WebSearchFiletypeXLS  WebSearchFiletype = "xls"
	WebSearchFiletypeXLSX WebSearchFiletype = "xlsx"
	WebSearchFiletypePPT  WebSearchFiletype = "ppt"
	WebSearchFiletypePPTX WebSearchFiletype = "pptx"
	WebSearchFiletypeHTML WebSearchFiletype = "html"
)

// WebSearchFilters narrow a search.
type WebSearchFilters struct {
	ExactPhrase    *bool             `json:"exactPhrase,omitzero"`
	SemanticPhrase *bool             `json:"semanticPhrase,omitzero"`
	ExcludeTerms   []string          `json:"excludeTerms,omitzero"`
	BoostTerms     []string          `json:"boostTerms,omitzero"`
	Filetype       WebSearchFiletype `json:"filetype,omitzero"`
	Site           string            `json:"site,omitzero"`
	ExcludeSite    string            `json:"excludeSite,omitzero"`
	InTitle        string            `json:"intitle,omitzero"`
	InURL          string            `json:"inurl,omitzero"`
}

// WebSearchParams describes a search.
type WebSearchParams struct {
	Query string `json:"query"`
	// Page starts at 1.
	Page *int `json:"page,omitzero"`
	// MaxAgeSeconds allows stored results up to this old.
	MaxAgeSeconds *int `json:"maxAgeSeconds,omitzero"`
	// Location is where to search from. Its Country is required.
	Location *WebLocation      `json:"location,omitzero"`
	Filters  *WebSearchFilters `json:"filters,omitzero"`
}

// WebSearchResult is one search result.
type WebSearchResult struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	Description string `json:"description"`
}

// WebSearchData is a page of search results.
type WebSearchData struct {
	Query   string            `json:"query"`
	Results []WebSearchResult `json:"results"`
}

// WebSearchResponse is the result of a search.
type WebSearchResponse struct {
	response
	JobID  string         `json:"jobId"`
	Status JobStatus      `json:"status"`
	Error  string         `json:"error"`
	Data   *WebSearchData `json:"data"`
}

// Search searches the web.
func (s *WebService) Search(ctx context.Context, params WebSearchParams) (*WebSearchResponse, error) {
	return post[WebSearchResponse](ctx, s.core, pathf("/web/search"), params)
}

// GetSearchStatus returns an earlier search's status.
func (s *WebService) GetSearchStatus(ctx context.Context, jobID string) (*JobStatusResponse, error) {
	return get[JobStatusResponse](ctx, s.core, pathf("/web/search/%s/status", jobID), nil)
}

// GetSearch returns an earlier search.
func (s *WebService) GetSearch(ctx context.Context, jobID string) (*WebSearchResponse, error) {
	return get[WebSearchResponse](ctx, s.core, pathf("/web/search/%s", jobID), nil)
}

// WebPage is one page of a batch fetch or web crawl.
type WebPage struct {
	URL    string    `json:"url"`
	Status JobStatus `json:"status"`
	Error  string    `json:"error"`
	WebPageContent
}

// WebPagesJob is a batch fetch or web crawl job and one page of its results.
type WebPagesJob struct {
	response
	JobID            string    `json:"jobId"`
	Status           JobStatus `json:"status"`
	Data             []WebPage `json:"data"`
	Error            string    `json:"error"`
	TotalPages       int       `json:"totalPages"`
	TotalPageBatches int       `json:"totalPageBatches"`
	CurrentPageBatch int       `json:"currentPageBatch"`
	BatchSize        int       `json:"batchSize"`
}

func (j *WebPagesJob) totalBatches() int { return j.TotalPageBatches }
func (j *WebPagesJob) items() *[]WebPage { return &j.Data }

// WebBatchFetchService fetches many pages in one job.
type WebBatchFetchService struct{ core *core }

// WebBatchFetchStartParams describes a batch fetch job.
type WebBatchFetchStartParams struct {
	URLs       []string       `json:"urls"`
	Stealth    StealthMode    `json:"stealth,omitzero"`
	Outputs    *WebOutputs    `json:"outputs,omitzero"`
	Browser    *WebBrowser    `json:"browser,omitzero"`
	Navigation *WebNavigation `json:"navigation,omitzero"`
	Cache      *WebCache      `json:"cache,omitzero"`
}

// Start begins a batch fetch job.
func (s *WebBatchFetchService) Start(ctx context.Context, params WebBatchFetchStartParams) (*JobStartResponse, error) {
	return post[JobStartResponse](ctx, s.core, pathf("/web/batch-fetch"), params)
}

// GetStatus returns a job's status without its results.
func (s *WebBatchFetchService) GetStatus(ctx context.Context, jobID string) (*JobStatusResponse, error) {
	return get[JobStatusResponse](ctx, s.core, pathf("/web/batch-fetch/%s/status", jobID), nil)
}

// Get returns a job with one page of its results.
func (s *WebBatchFetchService) Get(ctx context.Context, jobID string, params JobPageParams) (*WebPagesJob, error) {
	return get[WebPagesJob](ctx, s.core, pathf("/web/batch-fetch/%s", jobID), params)
}

// StartAndWait fetches the pages and returns the finished job with every
// result. A job that ran and failed is returned with JobStatusFailed and no Go
// error.
func (s *WebBatchFetchService) StartAndWait(
	ctx context.Context, params WebBatchFetchStartParams,
) (*WebPagesJob, error) {
	return startAndCollect[WebBatchFetchStartParams, WebPagesJob, WebPage](
		ctx, s.core, "batch fetch job", params, s.Start, s.GetStatus, s.Get)
}

// WebCrawlService reads a whole site by following its links.
type WebCrawlService struct{ core *core }

// WebCrawlOptions choose which pages a crawl visits.
type WebCrawlOptions struct {
	MaxPages      *int  `json:"maxPages,omitzero"`
	FollowLinks   *bool `json:"followLinks,omitzero"`
	IgnoreSitemap *bool `json:"ignoreSitemap,omitzero"`
	// ExcludePatterns and IncludePatterns filter the URL paths to crawl.
	ExcludePatterns []string `json:"excludePatterns,omitzero"`
	IncludePatterns []string `json:"includePatterns,omitzero"`
}

// WebCrawlStartParams describes a web crawl job.
type WebCrawlStartParams struct {
	URL          string           `json:"url"`
	CrawlOptions *WebCrawlOptions `json:"crawlOptions,omitzero"`
	Stealth      StealthMode      `json:"stealth,omitzero"`
	Outputs      *WebOutputs      `json:"outputs,omitzero"`
	Browser      *WebBrowser      `json:"browser,omitzero"`
	Navigation   *WebNavigation   `json:"navigation,omitzero"`
	Cache        *WebCache        `json:"cache,omitzero"`
}

// Start begins a web crawl job.
func (s *WebCrawlService) Start(ctx context.Context, params WebCrawlStartParams) (*JobStartResponse, error) {
	return post[JobStartResponse](ctx, s.core, pathf("/web/crawl"), params)
}

// GetStatus returns a job's status without its results.
func (s *WebCrawlService) GetStatus(ctx context.Context, jobID string) (*JobStatusResponse, error) {
	return get[JobStatusResponse](ctx, s.core, pathf("/web/crawl/%s/status", jobID), nil)
}

// Get returns a job with one page of its results.
func (s *WebCrawlService) Get(ctx context.Context, jobID string, params JobPageParams) (*WebPagesJob, error) {
	return get[WebPagesJob](ctx, s.core, pathf("/web/crawl/%s", jobID), params)
}

// StartAndWait crawls the site and returns the finished job with every page. A
// job that ran and failed is returned with JobStatusFailed and no Go error.
func (s *WebCrawlService) StartAndWait(ctx context.Context, params WebCrawlStartParams) (*WebPagesJob, error) {
	return startAndCollect[WebCrawlStartParams, WebPagesJob, WebPage](
		ctx, s.core, "web crawl job", params, s.Start, s.GetStatus, s.Get)
}
