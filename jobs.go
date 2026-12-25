package hyperbrowser

import "context"

// ScrapeFormat is a form a scraped page can be returned in.
type ScrapeFormat string

const (
	ScrapeFormatMarkdown   ScrapeFormat = "markdown"
	ScrapeFormatHTML       ScrapeFormat = "html"
	ScrapeFormatLinks      ScrapeFormat = "links"
	ScrapeFormatScreenshot ScrapeFormat = "screenshot"
)

// WaitUntil is the load state to wait for before reading a page.
type WaitUntil string

const (
	WaitUntilLoad             WaitUntil = "load"
	WaitUntilDOMContentLoaded WaitUntil = "domcontentloaded"
	WaitUntilNetworkIdle      WaitUntil = "networkidle"
)

// ScreenshotFormat is an image format.
type ScreenshotFormat string

const (
	ScreenshotFormatJPEG ScreenshotFormat = "jpeg"
	ScreenshotFormatPNG  ScreenshotFormat = "png"
	ScreenshotFormatWebP ScreenshotFormat = "webp"
)

// ScreenshotOptions configure a page screenshot.
type ScreenshotOptions struct {
	FullPage *bool            `json:"fullPage,omitzero"`
	Format   ScreenshotFormat `json:"format,omitzero"`
	// CropToContent trims empty space below the content, between the two
	// heights in pixels.
	CropToContent          *bool `json:"cropToContent,omitzero"`
	CropToContentMaxHeight *int  `json:"cropToContentMaxHeight,omitzero"`
	CropToContentMinHeight *int  `json:"cropToContentMinHeight,omitzero"`
	// WaitFor is how many milliseconds to wait before capturing.
	WaitFor *int `json:"waitFor,omitzero"`
}

// StorageState is browser storage to set before loading a page.
type StorageState struct {
	LocalStorage   map[string]string `json:"localStorage,omitzero"`
	SessionStorage map[string]string `json:"sessionStorage,omitzero"`
}

// ScrapeOptions choose what a scrape or crawl returns for each page.
type ScrapeOptions struct {
	Formats []ScrapeFormat `json:"formats,omitzero"`
	// IncludeTags and ExcludeTags are CSS selectors.
	IncludeTags     []string `json:"includeTags,omitzero"`
	ExcludeTags     []string `json:"excludeTags,omitzero"`
	OnlyMainContent *bool    `json:"onlyMainContent,omitzero"`
	// WaitFor is extra milliseconds to wait after the page loads.
	WaitFor *int `json:"waitFor,omitzero"`
	// Timeout bounds the navigation, in milliseconds.
	Timeout           *int               `json:"timeout,omitzero"`
	WaitUntil         WaitUntil          `json:"waitUntil,omitzero"`
	ScreenshotOptions *ScreenshotOptions `json:"screenshotOptions,omitzero"`
	StorageState      *StorageState      `json:"storageState,omitzero"`
}

// ScrapeService reads single pages, and lists of pages through Batch. Prefer
// Client.Web for new code.
type ScrapeService struct {
	// Batch scrapes many pages in one job.
	Batch *ScrapeBatchService

	core *core
}

// ScrapeStartParams describes a scrape job.
type ScrapeStartParams struct {
	URL            string               `json:"url"`
	SessionOptions *SessionCreateParams `json:"sessionOptions,omitzero"`
	ScrapeOptions  *ScrapeOptions       `json:"scrapeOptions,omitzero"`
}

// ScrapeData is a page's content in the formats that were asked for.
type ScrapeData struct {
	Metadata   map[string]any `json:"metadata"`
	Markdown   string         `json:"markdown"`
	HTML       string         `json:"html"`
	Links      []string       `json:"links"`
	Screenshot string         `json:"screenshot"`
}

// ScrapeJob is a scrape job and its result.
type ScrapeJob struct {
	response
	JobID  string      `json:"jobId"`
	Status JobStatus   `json:"status"`
	Data   *ScrapeData `json:"data"`
	Error  string      `json:"error"`
}

// Start begins a scrape job.
func (s *ScrapeService) Start(ctx context.Context, params ScrapeStartParams) (*JobStartResponse, error) {
	return post[JobStartResponse](ctx, s.core, pathf("/scrape"), params)
}

// GetStatus returns a job's status without its result.
func (s *ScrapeService) GetStatus(ctx context.Context, jobID string) (*JobStatusResponse, error) {
	return get[JobStatusResponse](ctx, s.core, pathf("/scrape/%s/status", jobID), nil)
}

// Get returns a job, with its result once it has completed.
func (s *ScrapeService) Get(ctx context.Context, jobID string) (*ScrapeJob, error) {
	return get[ScrapeJob](ctx, s.core, pathf("/scrape/%s", jobID), nil)
}

// StartAndWait scrapes a page and returns the finished job. A job that ran and
// failed is returned with JobStatusFailed and no Go error.
func (s *ScrapeService) StartAndWait(ctx context.Context, params ScrapeStartParams) (*ScrapeJob, error) {
	return startAndWait(ctx, s.core, "scrape job", params, s.Start, s.GetStatus, s.Get)
}

// startAndWait starts a job, polls it to its end and reads its result.
func startAndWait[P, R any](
	ctx context.Context, c *core, kind string, params P,
	start func(context.Context, P) (*JobStartResponse, error),
	status func(context.Context, string) (*JobStatusResponse, error),
	result func(context.Context, string) (*R, error),
) (*R, error) {
	job, err := start(ctx, params)
	if err != nil {
		return nil, err
	}
	if err := waitForJob(ctx, c, kind, job.JobID, status); err != nil {
		return nil, err
	}
	return retryJobCall(ctx, c, kind, job.JobID, jobPollInterval, func() (*R, error) {
		return result(ctx, job.JobID)
	})
}

// startAndCollect is startAndWait for a job whose result spans many pages.
func startAndCollect[P, R, Item any, PR interface {
	*R
	jobPages[Item]
}](
	ctx context.Context, c *core, kind string, params P,
	start func(context.Context, P) (*JobStartResponse, error),
	status func(context.Context, string) (*JobStatusResponse, error),
	fetch func(context.Context, string, JobPageParams) (*R, error),
) (*R, error) {
	job, err := start(ctx, params)
	if err != nil {
		return nil, err
	}
	if err := waitForJob(ctx, c, kind, job.JobID, status); err != nil {
		return nil, err
	}
	return collectJobPages[R, Item, PR](ctx, c, kind, job.JobID, fetch)
}

// ScrapeBatchService scrapes many pages in one job. It needs a Scale plan or
// higher.
type ScrapeBatchService struct{ core *core }

// ScrapeBatchStartParams describes a batch scrape job.
type ScrapeBatchStartParams struct {
	URLs           []string             `json:"urls"`
	SessionOptions *SessionCreateParams `json:"sessionOptions,omitzero"`
	ScrapeOptions  *ScrapeOptions       `json:"scrapeOptions,omitzero"`
}

// ScrapedPage is one page of a batch scrape or crawl.
type ScrapedPage struct {
	URL        string         `json:"url"`
	Status     JobStatus      `json:"status"`
	Error      string         `json:"error"`
	Metadata   map[string]any `json:"metadata"`
	Markdown   string         `json:"markdown"`
	HTML       string         `json:"html"`
	Links      []string       `json:"links"`
	Screenshot string         `json:"screenshot"`
}

// ScrapeBatchJob is a batch scrape job and one page of its results.
type ScrapeBatchJob struct {
	response
	JobID             string        `json:"jobId"`
	Status            JobStatus     `json:"status"`
	Data              []ScrapedPage `json:"data"`
	Error             string        `json:"error"`
	TotalScrapedPages int           `json:"totalScrapedPages"`
	TotalPageBatches  int           `json:"totalPageBatches"`
	CurrentPageBatch  int           `json:"currentPageBatch"`
	BatchSize         int           `json:"batchSize"`
}

func (j *ScrapeBatchJob) totalBatches() int     { return j.TotalPageBatches }
func (j *ScrapeBatchJob) items() *[]ScrapedPage { return &j.Data }

// Start begins a batch scrape job.
func (s *ScrapeBatchService) Start(ctx context.Context, params ScrapeBatchStartParams) (*JobStartResponse, error) {
	return post[JobStartResponse](ctx, s.core, pathf("/scrape/batch"), params)
}

// GetStatus returns a job's status without its results.
func (s *ScrapeBatchService) GetStatus(ctx context.Context, jobID string) (*JobStatusResponse, error) {
	return get[JobStatusResponse](ctx, s.core, pathf("/scrape/batch/%s/status", jobID), nil)
}

// Get returns a job with one page of its results.
func (s *ScrapeBatchService) Get(ctx context.Context, jobID string, params JobPageParams) (*ScrapeBatchJob, error) {
	return get[ScrapeBatchJob](ctx, s.core, pathf("/scrape/batch/%s", jobID), params)
}

// StartAndWait scrapes the pages and returns the finished job with every
// result. A job that ran and failed is returned with JobStatusFailed and no Go
// error.
func (s *ScrapeBatchService) StartAndWait(
	ctx context.Context, params ScrapeBatchStartParams,
) (*ScrapeBatchJob, error) {
	return startAndCollect[ScrapeBatchStartParams, ScrapeBatchJob, ScrapedPage](
		ctx, s.core, "batch scrape job", params, s.Start, s.GetStatus, s.Get)
}

// CrawlService reads a whole site by following its links. Prefer
// Client.Web.Crawl for new code.
type CrawlService struct{ core *core }

// CrawlStartParams describes a crawl job.
type CrawlStartParams struct {
	URL           string `json:"url"`
	MaxPages      *int   `json:"maxPages,omitzero"`
	FollowLinks   *bool  `json:"followLinks,omitzero"`
	IgnoreSitemap *bool  `json:"ignoreSitemap,omitzero"`
	// ExcludePatterns and IncludePatterns filter the URL paths to crawl.
	ExcludePatterns []string             `json:"excludePatterns,omitzero"`
	IncludePatterns []string             `json:"includePatterns,omitzero"`
	SessionOptions  *SessionCreateParams `json:"sessionOptions,omitzero"`
	ScrapeOptions   *ScrapeOptions       `json:"scrapeOptions,omitzero"`
}

// CrawlJob is a crawl job and one page of its results.
type CrawlJob struct {
	response
	JobID             string        `json:"jobId"`
	Status            JobStatus     `json:"status"`
	Data              []ScrapedPage `json:"data"`
	Error             string        `json:"error"`
	TotalCrawledPages int           `json:"totalCrawledPages"`
	TotalPageBatches  int           `json:"totalPageBatches"`
	CurrentPageBatch  int           `json:"currentPageBatch"`
	BatchSize         int           `json:"batchSize"`
}

func (j *CrawlJob) totalBatches() int     { return j.TotalPageBatches }
func (j *CrawlJob) items() *[]ScrapedPage { return &j.Data }

// Start begins a crawl job.
func (s *CrawlService) Start(ctx context.Context, params CrawlStartParams) (*JobStartResponse, error) {
	return post[JobStartResponse](ctx, s.core, pathf("/crawl"), params)
}

// GetStatus returns a job's status without its results.
func (s *CrawlService) GetStatus(ctx context.Context, jobID string) (*JobStatusResponse, error) {
	return get[JobStatusResponse](ctx, s.core, pathf("/crawl/%s/status", jobID), nil)
}

// Get returns a job with one page of its results.
func (s *CrawlService) Get(ctx context.Context, jobID string, params JobPageParams) (*CrawlJob, error) {
	return get[CrawlJob](ctx, s.core, pathf("/crawl/%s", jobID), params)
}

// StartAndWait crawls the site and returns the finished job with every page. A
// job that ran and failed is returned with JobStatusFailed and no Go error.
func (s *CrawlService) StartAndWait(ctx context.Context, params CrawlStartParams) (*CrawlJob, error) {
	return startAndCollect[CrawlStartParams, CrawlJob, ScrapedPage](
		ctx, s.core, "crawl job", params, s.Start, s.GetStatus, s.Get)
}
