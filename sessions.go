package hyperbrowser

import (
	"context"
	"encoding/json"
	"io"
	"iter"
	"net/http"
	"time"
)

// Slow calls get at least this long, whatever the client's timeout.
const (
	captchaEvaluationTimeout = 185 * time.Second
	uploadTimeout            = 5 * time.Minute
)

// SessionsService runs cloud browsers. Connect to one with any CDP client,
// such as chromedp or playwright-go, through its WSEndpoint.
type SessionsService struct {
	// EventLogs reads what happened in a session.
	EventLogs *SessionEventLogsService
	// WebMCP calls the tools a page offers to agents.
	WebMCP *WebMCPService
	// Credentials types stored secrets into pages.
	Credentials *SessionCredentialsService

	core *core
}

// SessionStatus is the state of a browser session.
type SessionStatus string

const (
	SessionStatusActive     SessionStatus = "active"
	SessionStatusStopping   SessionStatus = "stopping"
	SessionStatusClosed     SessionStatus = "closed"
	SessionStatusCloseError SessionStatus = "close-error"
	SessionStatusError      SessionStatus = "error"
)

// BrowserMemorySize is how much memory the browser gets.
type BrowserMemorySize string

const (
	BrowserMemorySizeSmall  BrowserMemorySize = "small"
	BrowserMemorySizeMedium BrowserMemorySize = "medium"
	BrowserMemorySizeLarge  BrowserMemorySize = "large"
)

// Region is where a session or sandbox runs.
type Region string

const (
	RegionUS         Region = "us"
	RegionUSCentral  Region = "us-central"
	RegionUSWest     Region = "us-west"
	RegionUSEast     Region = "us-east"
	RegionEuropeWest Region = "europe-west"
	RegionAsiaSouth  Region = "asia-south"
)

// OperatingSystem is the system a browser presents to websites.
type OperatingSystem string

const (
	OperatingSystemWindows OperatingSystem = "windows"
	OperatingSystemAndroid OperatingSystem = "android"
	OperatingSystemMacOS   OperatingSystem = "macos"
	OperatingSystemLinux   OperatingSystem = "linux"
	OperatingSystemIOS     OperatingSystem = "ios"
)

// CaptchaSolverType picks how captchas are solved.
type CaptchaSolverType string

// CaptchaSolverTypeVisual solves captchas from what is on screen.
const CaptchaSolverTypeVisual CaptchaSolverType = "visual"

// ScreenConfig is a screen size in pixels. A session that is created with only
// one of them gets the default for the other: 1280 by 720.
type ScreenConfig struct {
	Width  int `json:"width,omitzero"`
	Height int `json:"height,omitzero"`
}

// SessionProfile is the profile a session loads, and what it saves back.
type SessionProfile struct {
	// ID is the profile to load.
	ID string `json:"id,omitzero"`
	// PersistChanges saves the browser's state to the profile when the session
	// ends.
	PersistChanges *bool `json:"persistChanges,omitzero"`
	// PersistNetworkCache also saves the network cache.
	PersistNetworkCache *bool `json:"persistNetworkCache,omitzero"`
	// PersistSessionCookies also saves cookies that would end with the browser.
	PersistSessionCookies *bool `json:"persistSessionCookies,omitzero"`
}

// ImageCaptchaParam locates a text captcha: its image and the input to type
// the answer into.
type ImageCaptchaParam struct {
	ImageSelector string `json:"imageSelector"`
	InputSelector string `json:"inputSelector"`
}

// WebBotAuthParams signs a session's requests with Web Bot Auth, so websites
// can verify that they come from Hyperbrowser. The zero value signs for every
// host. It is available on request, and cannot be combined with
// UseUltraStealth or StartFromSnapshot.
type WebBotAuthParams struct {
	// OnlyDomains limits signing to these hostnames and their subdomains, at
	// most 50, without a scheme, port or path.
	OnlyDomains []string
}

// MarshalJSON encodes the zero value as true, which signs for every host.
func (p WebBotAuthParams) MarshalJSON() ([]byte, error) {
	if p.OnlyDomains == nil {
		return []byte("true"), nil
	}
	return json.Marshal(struct {
		OnlyDomains []string `json:"onlyDomains"`
	}{p.OnlyDomains})
}

// ProxyRouteTarget is where a ProxyRoute sends traffic.
type ProxyRouteTarget string

const (
	// ProxyRouteTargetDirect sends traffic straight out, without the proxy.
	ProxyRouteTargetDirect ProxyRouteTarget = "direct"
	// ProxyRouteTargetDefault sends traffic through the session's proxy.
	ProxyRouteTargetDefault ProxyRouteTarget = "default"
)

// ProxyRoute chooses how a session reaches some hosts.
type ProxyRoute struct {
	// Match lists the hosts: a hostname, "*.example.com" for the subdomains of
	// example.com, or "*" for every host.
	Match []string         `json:"match"`
	Proxy ProxyRouteTarget `json:"proxy"`
}

// SessionSnapshotSource starts a session from a snapshot.
type SessionSnapshotSource struct {
	SnapshotID string `json:"snapshotId"`
}

// SessionCredentialSource attaches a stored secret to a session, for
// Sessions.Credentials.Fill to type into its pages. Set exactly one field.
type SessionCredentialSource struct {
	// Secret is a secret's name.
	Secret string `json:"secret,omitzero"`
	// Vault is a vault's name. Each fill uses its entries as they are then.
	Vault string `json:"vault,omitzero"`
	// OnePassword is the name of an "op_token" secret, whose 1Password fields
	// fills may read.
	OnePassword string `json:"onePassword,omitzero"`
}

// SessionCreateParams configures a new browser session. Every field is
// optional.
type SessionCreateParams struct {
	// UseStealth makes the browser harder to detect as automated.
	UseStealth *bool `json:"useStealth,omitzero"`
	// UseUltraStealth is the strongest stealth mode. It needs an Enterprise plan.
	UseUltraStealth *bool `json:"useUltraStealth,omitzero"`

	// UseProxy routes traffic through a residential proxy.
	UseProxy *bool `json:"useProxy,omitzero"`
	// ProxyServer, with its username and password, is a proxy of your own.
	ProxyServer         string `json:"proxyServer,omitzero"`
	ProxyServerUsername string `json:"proxyServerUsername,omitzero"`
	ProxyServerPassword string `json:"proxyServerPassword,omitzero"`
	// ProxyCountry is a two-letter country code, "EU" or "RANDOM_COUNTRY".
	ProxyCountry string `json:"proxyCountry,omitzero"`
	// ProxyState is a two-letter US state code.
	ProxyState string `json:"proxyState,omitzero"`
	ProxyCity  string `json:"proxyCity,omitzero"`
	// ProxyRoutes chooses, per host, whether traffic uses the proxy. The first
	// route that matches decides, and other hosts use the proxy. It needs
	// UseProxy and is available on request.
	ProxyRoutes []ProxyRoute `json:"proxyRoutes,omitzero"`
	// StaticIPID sends traffic from one of the team's static IPs.
	StaticIPID string `json:"staticIpId,omitzero"`

	Region           Region            `json:"region,omitzero"`
	OperatingSystems []OperatingSystem `json:"operatingSystems,omitzero"`
	Screen           *ScreenConfig     `json:"screen,omitzero"`

	// SolveCaptchas solves captchas as they appear. It needs a paid plan.
	SolveCaptchas      *bool               `json:"solveCaptchas,omitzero"`
	SolverType         CaptchaSolverType   `json:"solverType,omitzero"`
	ImageCaptchaParams []ImageCaptchaParam `json:"imageCaptchaParams,omitzero"`

	// Adblock blocks ads, Trackers trackers, and Annoyances popups and banners.
	Adblock    *bool `json:"adblock,omitzero"`
	Trackers   *bool `json:"trackers,omitzero"`
	Annoyances *bool `json:"annoyances,omitzero"`
	// AcceptCookies answers cookie banners.
	AcceptCookies *bool `json:"acceptCookies,omitzero"`

	EnableWebRecording      *bool `json:"enableWebRecording,omitzero"`
	EnableVideoWebRecording *bool `json:"enableVideoWebRecording,omitzero"`
	EnableLogCapture        *bool `json:"enableLogCapture,omitzero"`

	// AllowInternetAccess false blocks all traffic except AllowOut.
	AllowInternetAccess *bool `json:"allowInternetAccess,omitzero"`
	// AllowOut and DenyOut list hosts and addresses the browser may and may
	// not reach.
	AllowOut     []string `json:"allowOut,omitzero"`
	DenyOut      []string `json:"denyOut,omitzero"`
	URLBlocklist []string `json:"urlBlocklist,omitzero"`

	Profile      *SessionProfile `json:"profile,omitzero"`
	ExtensionIDs []string        `json:"extensionIds,omitzero"`
	BrowserArgs  []string        `json:"browserArgs,omitzero"`
	// TimeoutMinutes ends the session after this long.
	TimeoutMinutes    *int              `json:"timeoutMinutes,omitzero"`
	BrowserMemorySize BrowserMemorySize `json:"browserMemorySize,omitzero"`
	// StartFromSnapshot restores a browser saved with Sessions.CreateSnapshot.
	StartFromSnapshot *SessionSnapshotSource `json:"startFromSnapshot,omitzero"`
	// Credentials lists the secrets that Sessions.Credentials.Fill may type
	// into pages, at most 20. They can only be attached here.
	Credentials []SessionCredentialSource `json:"credentials,omitzero"`

	SaveDownloads              *bool `json:"saveDownloads,omitzero"`
	AppendTimestampToDownloads *bool `json:"appendTimestampToDownloads,omitzero"`

	// ViewOnlyLiveView makes the live view ignore input.
	ViewOnlyLiveView *bool `json:"viewOnlyLiveView,omitzero"`
	// LiveViewTTLSeconds is how long the returned live view URL works.
	LiveViewTTLSeconds         *int  `json:"liveViewTtlSeconds,omitzero"`
	EnableWindowManager        *bool `json:"enableWindowManager,omitzero"`
	EnableWindowManagerTaskbar *bool `json:"enableWindowManagerTaskbar,omitzero"`
	ShowScrollbars             *bool `json:"showScrollbars,omitzero"`
	ReplaceNativeElements      *bool `json:"replaceNativeElements,omitzero"`

	// EnableWebMCP turns on the tools that pages offer to agents.
	EnableWebMCP *bool `json:"enableWebMcp,omitzero"`
	// WebBotAuth signs requests so websites can verify them.
	WebBotAuth *WebBotAuthParams `json:"webBotAuth,omitzero"`

	AllowOnGeolocationPrompt       *bool    `json:"allowOnGeolocationPrompt,omitzero"`
	DisablePasswordManager         *bool    `json:"disablePasswordManager,omitzero"`
	DisabledExternalProtocols      []string `json:"disabledExternalProtocols,omitzero"`
	EnableAlwaysOpenPDFExternally  *bool    `json:"enableAlwaysOpenPdfExternally,omitzero"`
	DisablePostQuantumKeyAgreement *bool    `json:"disablePostQuantumKeyAgreement,omitzero"`
	DisableSoftwareWebGL           *bool    `json:"disableSoftwareWebGL,omitzero"`
}

// SessionWebBotAuth is how a session signs its requests.
type SessionWebBotAuth struct {
	// SignatureAgent is the identity the session signs as.
	SignatureAgent string   `json:"signatureAgent"`
	OnlyDomains    []string `json:"onlyDomains"`
}

// SessionLaunchState is the configuration a session started with.
type SessionLaunchState struct {
	UseUltraStealth                bool               `json:"useUltraStealth"`
	UseStealth                     bool               `json:"useStealth"`
	UseProxy                       bool               `json:"useProxy"`
	SolveCaptchas                  bool               `json:"solveCaptchas"`
	SolverType                     CaptchaSolverType  `json:"solverType"`
	Adblock                        bool               `json:"adblock"`
	Trackers                       bool               `json:"trackers"`
	Annoyances                     bool               `json:"annoyances"`
	Screen                         *ScreenConfig      `json:"screen"`
	EnableWebRecording             bool               `json:"enableWebRecording"`
	EnableVideoWebRecording        bool               `json:"enableVideoWebRecording"`
	EnableLogCapture               bool               `json:"enableLogCapture"`
	AllowInternetAccess            *bool              `json:"allowInternetAccess"`
	AllowOut                       []string           `json:"allowOut"`
	DenyOut                        []string           `json:"denyOut"`
	AcceptCookies                  bool               `json:"acceptCookies"`
	Profile                        *SessionProfile    `json:"profile"`
	StaticIPID                     string             `json:"staticIpId"`
	SaveDownloads                  bool               `json:"saveDownloads"`
	EnableWindowManager            bool               `json:"enableWindowManager"`
	EnableWindowManagerTaskbar     bool               `json:"enableWindowManagerTaskbar"`
	ViewOnlyLiveView               bool               `json:"viewOnlyLiveView"`
	AllowOnGeolocationPrompt       bool               `json:"allowOnGeolocationPrompt"`
	DisablePasswordManager         bool               `json:"disablePasswordManager"`
	EnableAlwaysOpenPDFExternally  bool               `json:"enableAlwaysOpenPdfExternally"`
	AppendTimestampToDownloads     bool               `json:"appendTimestampToDownloads"`
	DisablePostQuantumKeyAgreement bool               `json:"disablePostQuantumKeyAgreement"`
	DisableSoftwareWebGL           bool               `json:"disableSoftwareWebGL"`
	EnableWebMCP                   bool               `json:"enableWebMcp"`
	WebBotAuth                     *SessionWebBotAuth `json:"webBotAuth"`
}

// SessionCreditBreakdown splits a session's cost. A nil amount is not known
// yet.
type SessionCreditBreakdown struct {
	CreditsUsed            *Credits `json:"creditsUsed"`
	BrowserTimeCreditsUsed *Credits `json:"browserTimeCreditsUsed"`
	ProxyDataCreditsUsed   *Credits `json:"proxyDataCreditsUsed"`
}

// Session is a browser session.
type Session struct {
	ID     string        `json:"id"`
	TeamID string        `json:"teamId"`
	Status SessionStatus `json:"status"`
	// StartTime and EndTime are nil until the session starts and ends.
	StartTime   *Timestamp `json:"startTime"`
	EndTime     *Timestamp `json:"endTime"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	CloseReason string     `json:"closeReason"`
	// SessionURL opens the session in the dashboard.
	SessionURL string `json:"sessionUrl"`
	// Duration is the run time in milliseconds.
	Duration          float64                 `json:"duration"`
	LaunchState       *SessionLaunchState     `json:"launchState"`
	CreditsUsed       *Credits                `json:"creditsUsed"`
	CreditBreakdown   *SessionCreditBreakdown `json:"creditBreakdown"`
	DataConsumed      *ByteCount              `json:"dataConsumed"`
	ProxyDataConsumed *ByteCount              `json:"proxyDataConsumed"`
}

// SessionCredential is a secret attached to a session.
type SessionCredential struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// SessionVault is a vault attached to a session.
type SessionVault struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// SessionDetail is a session along with the endpoints to control it.
type SessionDetail struct {
	response
	Session
	// WSEndpoint is the CDP WebSocket URL. It holds the session's token.
	WSEndpoint string `json:"wsEndpoint"`
	// WebDriverEndpoint is the URL for Selenium.
	WebDriverEndpoint string `json:"webdriverEndpoint"`
	// ComputerActionEndpoint is what Client.ComputerAction posts to.
	ComputerActionEndpoint string `json:"computerActionEndpoint"`
	// LiveURL shows the browser as it runs.
	LiveURL    string `json:"liveUrl"`
	LiveDomain string `json:"liveDomain"`
	Token      string `json:"token"`
	// Credentials and Vaults are what was attached at creation.
	Credentials []SessionCredential `json:"credentials"`
	Vaults      []SessionVault      `json:"vaults"`
}

// Create starts a browser session. Stop it when done: a running session is
// billed until it times out.
func (s *SessionsService) Create(ctx context.Context, params SessionCreateParams) (*SessionDetail, error) {
	return post[SessionDetail](ctx, s.core, pathf("/session"), params)
}

// SessionGetParams are options for SessionsService.Get.
type SessionGetParams struct {
	// LiveViewTTLSeconds is how long the returned live view URL works.
	LiveViewTTLSeconds *int `query:"liveViewTtlSeconds"`
}

// Get returns a session.
func (s *SessionsService) Get(ctx context.Context, id string, params SessionGetParams) (*SessionDetail, error) {
	return get[SessionDetail](ctx, s.core, pathf("/session/%s", id), params)
}

// Stop ends a session.
func (s *SessionsService) Stop(ctx context.Context, id string) (*BasicResponse, error) {
	return put[BasicResponse](ctx, s.core, pathf("/session/%s/stop", id), nil)
}

// SessionListParams filters SessionsService.List.
type SessionListParams struct {
	Status SessionStatus `query:"status"`
	// Page starts at 1.
	Page  *int `query:"page"`
	Limit *int `query:"limit"`
}

// SessionListResponse is one page of sessions.
type SessionListResponse struct {
	response
	Sessions   []Session `json:"sessions"`
	TotalCount int       `json:"totalCount"`
	Page       int       `json:"page"`
	PerPage    int       `json:"perPage"`
}

// List returns one page of sessions, newest first.
func (s *SessionsService) List(ctx context.Context, params SessionListParams) (*SessionListResponse, error) {
	return get[SessionListResponse](ctx, s.core, pathf("/sessions"), params)
}

// All iterates over every session, fetching pages as needed. It stops at the
// first error, which it yields.
func (s *SessionsService) All(ctx context.Context, params SessionListParams) iter.Seq2[Session, error] {
	return eachPage(params.Page, func(page int) ([]Session, int, int, error) {
		params.Page = &page
		result, err := s.List(ctx, params)
		if err != nil {
			return nil, 0, 0, err
		}
		return result.Sessions, result.TotalCount, result.PerPage, nil
	})
}

// SessionActiveCountResponse is the number of running sessions.
type SessionActiveCountResponse struct {
	response
	ActiveSessionsCount int `json:"activeSessionsCount"`
}

// GetActiveCount returns how many sessions are running.
func (s *SessionsService) GetActiveCount(ctx context.Context) (*SessionActiveCountResponse, error) {
	return get[SessionActiveCountResponse](ctx, s.core, pathf("/sessions/active-count"), nil)
}

type sessionExtendBody struct {
	DurationMinutes int `json:"durationMinutes"`
}

// Extend lets a session run for this many more minutes.
func (s *SessionsService) Extend(ctx context.Context, id string, minutes int) (*BasicResponse, error) {
	return put[BasicResponse](ctx, s.core, pathf("/session/%s/extend-session", id), sessionExtendBody{minutes})
}

// SessionSnapshot is a saved browser that new sessions can start from.
type SessionSnapshot struct {
	response
	SnapshotName   string `json:"snapshotName"`
	SnapshotID     string `json:"snapshotId"`
	Namespace      string `json:"namespace"`
	Status         string `json:"status"`
	Uploaded       bool   `json:"uploaded"`
	Ready          bool   `json:"ready"`
	ImageName      string `json:"imageName"`
	ImageID        string `json:"imageId"`
	ImageNamespace string `json:"imageNamespace"`
}

// CreateSnapshot saves a running session, to pass as StartFromSnapshot.
func (s *SessionsService) CreateSnapshot(ctx context.Context, id string) (*SessionSnapshot, error) {
	return post[SessionSnapshot](ctx, s.core, pathf("/session/%s/snapshot", id), struct{}{})
}

// CaptchaType is a kind of captcha.
type CaptchaType string

const (
	CaptchaTypeTurnstile           CaptchaType = "turnstile"
	CaptchaTypeCloudflareChallenge CaptchaType = "cloudflare-challenge"
	CaptchaTypeAliExpress          CaptchaType = "aliexpress"
	CaptchaTypeRecaptcha           CaptchaType = "recaptcha"
	CaptchaTypeRecaptchaVisual     CaptchaType = "recaptcha-visual"
	CaptchaTypeAmazon              CaptchaType = "amazon"
)

// SessionEvaluateCaptchaParams are options for SessionsService.EvaluateCaptcha.
type SessionEvaluateCaptchaParams struct {
	// Captcha limits the check to one kind. CaptchaType and Text are other
	// names the API accepts for it.
	Captcha     CaptchaType `json:"captcha,omitzero"`
	CaptchaType CaptchaType `json:"captchaType,omitzero"`
	Text        CaptchaType `json:"text,omitzero"`
	// Iterations is how many times to check, up to MaxIterations.
	Iterations         *int                `json:"iterations,omitzero"`
	MaxIterations      *int                `json:"maxIterations,omitzero"`
	SolverType         CaptchaSolverType   `json:"solverType,omitzero"`
	ImageCaptchaParams []ImageCaptchaParam `json:"imageCaptchaParams,omitzero"`
	UseUltraStealth    *bool               `json:"useUltraStealth,omitzero"`
}

// CaptchaEvaluationPage is what was found on one page.
type CaptchaEvaluationPage struct {
	URL                 string             `json:"url"`
	TargetID            string             `json:"targetId"`
	IterationsRun       int                `json:"iterationsRun"`
	Solved              bool               `json:"solved"`
	SolvedCaptchas      []CaptchaType      `json:"solvedCaptchas"`
	CheckedCaptchas     []CaptchaType      `json:"checkedCaptchas"`
	CaptchaSolvedCounts map[string]float64 `json:"captchaSolvedCounts"`
	LastSolveTime       map[string]float64 `json:"lastSolveTime"`
}

// CaptchaEvaluation is the result of SessionsService.EvaluateCaptcha.
type CaptchaEvaluation struct {
	response
	Success             bool                    `json:"success"`
	Captcha             CaptchaType             `json:"captcha"`
	IterationsRequested int                     `json:"iterationsRequested"`
	IterationsRun       int                     `json:"iterationsRun"`
	Solved              bool                    `json:"solved"`
	SolvedCaptchas      []CaptchaType           `json:"solvedCaptchas"`
	Pages               []CaptchaEvaluationPage `json:"pages"`
}

// EvaluateCaptcha looks for captchas in a running session now and solves them.
// It can take up to three minutes.
func (s *SessionsService) EvaluateCaptcha(
	ctx context.Context, id string, params SessionEvaluateCaptchaParams,
) (*CaptchaEvaluation, error) {
	return request[CaptchaEvaluation](ctx, s.core, http.MethodPost, pathf("/session/%s/captcha/evaluate", id),
		call{body: params, minTimeout: captchaEvaluationTimeout})
}

// SessionRecordingEvent is one rrweb event of a recording.
type SessionRecordingEvent struct {
	Type      int             `json:"type"`
	Data      json.RawMessage `json:"data"`
	Timestamp float64         `json:"timestamp"`
	Delay     *float64        `json:"delay"`
}

// GetRecording returns a session's web recording as rrweb events. Prefer
// GetRecordingURL for long sessions.
func (s *SessionsService) GetRecording(ctx context.Context, id string) ([]SessionRecordingEvent, error) {
	events, err := get[[]SessionRecordingEvent](ctx, s.core, pathf("/session/%s/recording", id), nil)
	if err != nil {
		return nil, err
	}
	return *events, nil
}

// SessionFileStatus is the state of a recording or a downloads archive.
type SessionFileStatus string

const (
	SessionFileStatusNotEnabled SessionFileStatus = "not_enabled"
	SessionFileStatusPending    SessionFileStatus = "pending"
	SessionFileStatusInProgress SessionFileStatus = "in_progress"
	SessionFileStatusCompleted  SessionFileStatus = "completed"
	SessionFileStatusFailed     SessionFileStatus = "failed"
)

// SessionRecordingURL links to a recording once it is ready.
type SessionRecordingURL struct {
	response
	Status       SessionFileStatus `json:"status"`
	RecordingURL string            `json:"recordingUrl"`
	Error        string            `json:"error"`
}

// GetRecordingURL returns a link to a session's rrweb recording.
func (s *SessionsService) GetRecordingURL(ctx context.Context, id string) (*SessionRecordingURL, error) {
	return get[SessionRecordingURL](ctx, s.core, pathf("/session/%s/recording-url", id), nil)
}

// GetVideoRecordingURL returns a link to a session's video recording.
func (s *SessionsService) GetVideoRecordingURL(ctx context.Context, id string) (*SessionRecordingURL, error) {
	return get[SessionRecordingURL](ctx, s.core, pathf("/session/%s/video-recording-url", id), nil)
}

// SessionDownloadsURL links to the files a session downloaded, once ready.
type SessionDownloadsURL struct {
	response
	Status       SessionFileStatus `json:"status"`
	DownloadsURL string            `json:"downloadsUrl"`
	Error        string            `json:"error"`
}

// GetDownloadsURL returns a link to an archive of the files a session
// downloaded. The session must have been created with SaveDownloads.
func (s *SessionsService) GetDownloadsURL(ctx context.Context, id string) (*SessionDownloadsURL, error) {
	return get[SessionDownloadsURL](ctx, s.core, pathf("/session/%s/downloads-url", id), nil)
}

// SessionUploadFileParams is a file for a session's browser. Set FilePath, or
// File and FileName.
type SessionUploadFileParams struct {
	// FilePath is a local file to read.
	FilePath string
	// File is read to its end and not closed. When the context ends, the call
	// returns even if a Read is stuck, but a goroutine keeps waiting for it.
	File io.Reader
	// FileName is the name in the session. It defaults to FilePath's base name.
	FileName string
}

// SessionUpload is an uploaded file. Use FilePath to pick it in a page's file
// input.
type SessionUpload struct {
	response
	Message      string `json:"message"`
	FilePath     string `json:"filePath"`
	FileName     string `json:"fileName"`
	OriginalName string `json:"originalName"`
}

// UploadFile sends a file to a running session.
func (s *SessionsService) UploadFile(
	ctx context.Context, id string, params SessionUploadFileParams,
) (*SessionUpload, error) {
	file, err := openUpload(params.FilePath, params.File, params.FileName)
	if err != nil {
		return nil, err
	}
	defer file.close()
	return postForm[SessionUpload](ctx, s.core, pathf("/session/%s/uploads", id), file, nil)
}

type sessionUpdateBody struct {
	Type   string `json:"type"`
	Params any    `json:"params"`
}

func sessionUpdate[T any](ctx context.Context, c *core, id, kind string, params any) (*T, error) {
	return put[T](ctx, c, pathf("/session/%s/update", id), sessionUpdateBody{Type: kind, Params: params})
}

// SessionUpdateProfileParams changes what a running session saves to its
// profile.
type SessionUpdateProfileParams struct {
	PersistChanges      *bool `json:"persistChanges,omitzero"`
	PersistNetworkCache *bool `json:"persistNetworkCache,omitzero"`
}

// UpdateProfile changes what a running session saves to its profile.
func (s *SessionsService) UpdateProfile(
	ctx context.Context, id string, params SessionUpdateProfileParams,
) (*BasicResponse, error) {
	return sessionUpdate[BasicResponse](ctx, s.core, id, "profile", params)
}

// SessionProxyLocation is where a proxy exits.
type SessionProxyLocation struct {
	Country string `json:"country,omitzero"`
	State   string `json:"state,omitzero"`
	City    string `json:"city,omitzero"`
}

// SessionUpdateProxyParams changes a running session's proxy.
type SessionUpdateProxyParams struct {
	Enabled    bool                  `json:"enabled"`
	StaticIPID string                `json:"staticIpId,omitzero"`
	Location   *SessionProxyLocation `json:"location,omitzero"`
}

// UpdateProxy turns a running session's proxy on or off, or moves it.
func (s *SessionsService) UpdateProxy(
	ctx context.Context, id string, params SessionUpdateProxyParams,
) (*BasicResponse, error) {
	return sessionUpdate[BasicResponse](ctx, s.core, id, "proxy", params)
}

// UpdateScreen resizes a running session's screen.
func (s *SessionsService) UpdateScreen(ctx context.Context, id string, screen ScreenConfig) (*BasicResponse, error) {
	return sessionUpdate[BasicResponse](ctx, s.core, id, "screen", screen)
}

type sessionSolveCaptchasBody struct {
	Enabled    bool              `json:"enabled"`
	SolverType CaptchaSolverType `json:"solverType,omitzero"`
}

// SessionStartCaptchaSolvingParams are options for
// SessionsService.StartCaptchaSolving.
type SessionStartCaptchaSolvingParams struct {
	SolverType CaptchaSolverType
}

// SessionCaptchaSolving is a session's automatic captcha solving state.
type SessionCaptchaSolving struct {
	response
	Success        bool   `json:"success"`
	SolveCaptchas  bool   `json:"solveCaptchas"`
	SessionID      string `json:"sessionId"`
	TelemetryReady bool   `json:"telemetryReady"`
}

// StartCaptchaSolving turns on automatic captcha solving in a running session.
func (s *SessionsService) StartCaptchaSolving(
	ctx context.Context, id string, params SessionStartCaptchaSolvingParams,
) (*SessionCaptchaSolving, error) {
	return sessionUpdate[SessionCaptchaSolving](ctx, s.core, id, "solveCaptchas",
		sessionSolveCaptchasBody{Enabled: true, SolverType: params.SolverType})
}

// StopCaptchaSolving turns off automatic captcha solving in a running session.
func (s *SessionsService) StopCaptchaSolving(ctx context.Context, id string) (*SessionCaptchaSolving, error) {
	return sessionUpdate[SessionCaptchaSolving](ctx, s.core, id, "solveCaptchas", sessionSolveCaptchasBody{})
}

// SessionEventLogsService reads what happened in a session.
type SessionEventLogsService struct{ core *core }

// SessionEventType is a kind of session event.
type SessionEventType string

const (
	SessionEventTypeCaptchaDetected       SessionEventType = "captcha_detected"
	SessionEventTypeCaptchaSolved         SessionEventType = "captcha_solved"
	SessionEventTypeCaptchaError          SessionEventType = "captcha_error"
	SessionEventTypeFileDownloaded        SessionEventType = "file_downloaded"
	SessionEventTypeTabOpened             SessionEventType = "tab_opened"
	SessionEventTypeCredentialFilled      SessionEventType = "credential_filled"
	SessionEventTypeCredentialFillRefused SessionEventType = "credential_fill_refused"
)

// SessionEventLogListParams filters SessionEventLogsService.List.
type SessionEventLogListParams struct {
	// Page starts at 1.
	Page           *int               `query:"page"`
	Limit          *int               `query:"limit"`
	StartTimestamp *Timestamp         `query:"startTimestamp"`
	EndTimestamp   *Timestamp         `query:"endTimestamp"`
	TargetID       string             `query:"targetId"`
	Types          []SessionEventType `query:"types"`
}

// SessionEventLog is one event.
type SessionEventLog struct {
	ID        string `json:"id"`
	SessionID string `json:"sessionId"`
	TeamID    string `json:"teamId"`
	// TargetID and PageURL are empty for events that no page caused.
	TargetID  string           `json:"targetId"`
	PageURL   string           `json:"pageUrl"`
	Type      SessionEventType `json:"type"`
	Metadata  map[string]any   `json:"metadata"`
	Timestamp Timestamp        `json:"timestamp"`
}

// SessionEventLogListResponse is one page of events.
type SessionEventLogListResponse struct {
	response
	Data       []SessionEventLog `json:"data"`
	TotalCount int               `json:"totalCount"`
	Page       int               `json:"page"`
	PerPage    int               `json:"perPage"`
}

// List returns one page of a session's events, newest first.
func (s *SessionEventLogsService) List(
	ctx context.Context, sessionID string, params SessionEventLogListParams,
) (*SessionEventLogListResponse, error) {
	return get[SessionEventLogListResponse](ctx, s.core, pathf("/session/%s/event-logs", sessionID), params)
}

// All iterates over every event of a session, fetching pages as needed.
func (s *SessionEventLogsService) All(
	ctx context.Context, sessionID string, params SessionEventLogListParams,
) iter.Seq2[SessionEventLog, error] {
	return eachPage(params.Page, func(page int) ([]SessionEventLog, int, int, error) {
		params.Page = &page
		result, err := s.List(ctx, sessionID, params)
		if err != nil {
			return nil, 0, 0, err
		}
		return result.Data, result.TotalCount, result.PerPage, nil
	})
}
