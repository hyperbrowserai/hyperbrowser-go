// Package option holds the settings accepted by hyperbrowser.NewClient.
package option

import (
	"net/http"
	"time"
)

// Settings is the configuration options write to. Use the With functions
// instead of setting it directly.
type Settings struct {
	APIKey     string
	BaseURL    string
	HTTPClient *http.Client
	Timeout    time.Duration
	MaxRetries int
	Header     http.Header
}

// Option changes one client setting.
type Option func(*Settings)

// WithAPIKey sets the API key. The default is HYPERBROWSER_API_KEY.
func WithAPIKey(key string) Option {
	return func(s *Settings) { s.APIKey = key }
}

// WithBaseURL sets the API host. The default is HYPERBROWSER_BASE_URL, then
// https://api.hyperbrowser.ai.
func WithBaseURL(url string) Option {
	return func(s *Settings) { s.BaseURL = url }
}

// WithHTTPClient sets the client that sends every request, for example one
// with your own transport. Leave its Timeout at zero: it would also cut off
// streams, and WithTimeout already bounds each request.
func WithHTTPClient(client *http.Client) Option {
	return func(s *Settings) { s.HTTPClient = client }
}

// WithTimeout bounds each request, response included. The default is 30
// seconds, and zero means no limit. A few calls that the API answers slowly,
// such as evaluating a captcha, wait longer than a short timeout. Use the
// call's context for a hard limit.
func WithTimeout(timeout time.Duration) Option {
	return func(s *Settings) { s.Timeout = timeout }
}

// WithMaxRetries sets how many times a GET is sent again after a transient
// failure. The default is 2, which makes three attempts. Other methods are
// never retried.
func WithMaxRetries(retries int) Option {
	return func(s *Settings) { s.MaxRetries = max(retries, 0) }
}

// WithHeader adds a header to every request.
func WithHeader(name, value string) Option {
	return func(s *Settings) {
		if s.Header == nil {
			s.Header = http.Header{}
		}
		s.Header.Set(name, value)
	}
}
