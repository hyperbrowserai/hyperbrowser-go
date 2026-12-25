// Package hyperbrowser is the Go client for Hyperbrowser, which runs cloud
// browsers, sandboxes, web data APIs and browser agents.
//
// Create a client with NewClient, which reads HYPERBROWSER_API_KEY, and call
// the service for the resource you need:
//
//	client := hyperbrowser.NewClient()
//	session, err := client.Sessions.Create(ctx, hyperbrowser.SessionCreateParams{})
//
// Every method takes a context first and returns a *hyperbrowser.Error when it
// fails. Optional fields of a params struct are left out of the request at
// their zero value; use Bool, Int, Float, String and Ptr to set the pointer
// ones.
package hyperbrowser

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/hyperbrowserai/hyperbrowser-go/internal/transport"
	"github.com/hyperbrowserai/hyperbrowser-go/internal/version"
	"github.com/hyperbrowserai/hyperbrowser-go/option"
)

const (
	defaultBaseURL = "https://api.hyperbrowser.ai"
	defaultTimeout = 30 * time.Second
	defaultRetries = 2
)

// Version is the version of this SDK.
const Version = version.Version

// Client calls the Hyperbrowser API. Create it with NewClient. It is safe for
// concurrent use.
type Client struct {
	// Sessions runs cloud browsers.
	Sessions *SessionsService
	// Profiles keeps browser state between sessions.
	Profiles *ProfilesService
	// Extensions stores browser extensions for sessions to load.
	Extensions *ExtensionsService
	// Web fetches, searches and crawls the web.
	Web *WebService
	// Extract returns structured data from pages.
	Extract *ExtractService
	// Scrape runs scrape jobs.
	Scrape *ScrapeService
	// Crawl runs site crawl jobs.
	Crawl *CrawlService
	// Agents runs browser agents.
	Agents *AgentsService
	// ComputerAction controls a session's mouse, keyboard and screen.
	ComputerAction *ComputerActionService
	// Sandboxes runs isolated machines.
	Sandboxes *SandboxesService
	// Volumes stores files that sandboxes can mount.
	Volumes *VolumesService
	// Disks manages the persistent disks of macOS sandboxes.
	Disks *DisksService
	// Secrets stores values that sandboxes and browsers use without your code
	// handling them again.
	Secrets *SecretsService
	// Vaults groups stored secrets into named sets of environment variables.
	Vaults *VaultsService
	// StaticIPs manages the team's static IP addresses.
	StaticIPs *StaticIPsService
	// Team reports the team's credits.
	Team *TeamService
	// Usage reports what a job cost.
	Usage *UsageService
}

// NewClient returns a client. Without options it reads the API key from
// HYPERBROWSER_API_KEY and the host from HYPERBROWSER_BASE_URL. When there is
// no API key, every call fails with the code "missing_api_key".
func NewClient(opts ...option.Option) *Client {
	settings := option.Settings{
		APIKey:     os.Getenv("HYPERBROWSER_API_KEY"),
		BaseURL:    os.Getenv("HYPERBROWSER_BASE_URL"),
		Timeout:    defaultTimeout,
		MaxRetries: defaultRetries,
	}
	for _, opt := range opts {
		opt(&settings)
	}
	c := newCore(settings)
	client := &Client{
		Sessions: &SessionsService{
			EventLogs:   &SessionEventLogsService{core: c},
			WebMCP:      &WebMCPService{core: c},
			Credentials: &SessionCredentialsService{core: c},
			core:        c,
		},
		Profiles:       &ProfilesService{core: c},
		Extensions:     &ExtensionsService{core: c},
		Web:            &WebService{Crawl: &WebCrawlService{core: c}, BatchFetch: &WebBatchFetchService{core: c}, core: c},
		Extract:        &ExtractService{core: c},
		Scrape:         &ScrapeService{Batch: &ScrapeBatchService{core: c}, core: c},
		Crawl:          &CrawlService{core: c},
		Agents:         newAgentsService(c),
		ComputerAction: &ComputerActionService{core: c},
		Sandboxes:      &SandboxesService{core: c},
		Volumes:        &VolumesService{core: c},
		Disks:          &DisksService{core: c},
		Secrets:        &SecretsService{core: c},
		Vaults:         &VaultsService{core: c},
		StaticIPs:      &StaticIPsService{core: c},
		Team:           &TeamService{core: c},
		Usage:          &UsageService{core: c},
	}
	return client
}

func newCore(settings option.Settings) *core {
	httpClient := &http.Client{}
	if settings.HTTPClient != nil {
		*httpClient = *settings.HTTPClient
	}
	httpClient.CheckRedirect = protectAPIKey(httpClient.CheckRedirect)
	t := transport.New(httpClient)
	t.Timeout = settings.Timeout
	t.MaxRetries = settings.MaxRetries
	t.Header = settings.Header
	t.UserAgent = "hyperbrowser-go/" + version.Version + " (" + runtime.Version() + ")"

	c := &core{
		transport:  t,
		httpClient: httpClient,
		apiKey:     strings.TrimSpace(settings.APIKey),
		now:        time.Now,
		sleep:      transport.Sleep,
	}
	baseURL := strings.TrimSpace(settings.BaseURL)
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	c.baseURL = strings.TrimRight(baseURL, "/")
	switch parsed, err := url.Parse(c.baseURL); {
	case c.apiKey == "":
		c.configErr = &Error{
			Code:    "missing_api_key",
			Message: "API key is required: pass option.WithAPIKey or set the HYPERBROWSER_API_KEY environment variable",
		}
	case err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http"):
		c.configErr = &Error{
			Code:    "invalid_base_url",
			Message: "base URL must be an absolute http or https URL",
		}
	}
	return c
}

// protectAPIKey keeps the API key on the host it was meant for. net/http drops
// only its own list of sensitive headers, which x-api-key is not on. next is
// the client's own redirect policy, or nil for the default one.
func protectAPIKey(next func(*http.Request, []*http.Request) error) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if req.URL.Host != via[0].URL.Host || req.URL.Scheme != via[0].URL.Scheme {
			req.Header.Del(apiKeyHeader)
		}
		if next != nil {
			return next(req, via)
		}
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}
}
