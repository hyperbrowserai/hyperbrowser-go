package hyperbrowser

import (
	"context"
	"errors"
	"iter"
	"net"
	"net/http"
	"syscall"
	"time"
)

// macOSCreateTimeout covers a Mac's start, which can take several minutes.
const macOSCreateTimeout = 6 * time.Minute

// SandboxesService runs isolated machines. Create and Get return a Sandbox,
// which runs commands and works with files inside it.
type SandboxesService struct{ core *core }

// SandboxStatus is the state of a sandbox.
type SandboxStatus string

const (
	SandboxStatusProvisioning SandboxStatus = "provisioning"
	SandboxStatusActive       SandboxStatus = "active"
	SandboxStatusStopping     SandboxStatus = "stopping"
	SandboxStatusClosed       SandboxStatus = "closed"
	SandboxStatusCloseError   SandboxStatus = "close-error"
	SandboxStatusError        SandboxStatus = "error"
)

// ended reports whether the sandbox can no longer be used.
func (s SandboxStatus) ended() bool {
	switch s {
	case SandboxStatusStopping, SandboxStatusClosed, SandboxStatusCloseError, SandboxStatusError:
		return true
	}
	return false
}

// SandboxRuntimeClass is the kind of machine a sandbox runs on.
type SandboxRuntimeClass string

const (
	// SandboxRuntimeClassLinux is the default.
	SandboxRuntimeClassLinux SandboxRuntimeClass = "firecracker"
	// SandboxRuntimeClassMacOS is available on request.
	SandboxRuntimeClassMacOS SandboxRuntimeClass = "macos"
)

// SandboxNetworkPolicy is what a sandbox may reach.
type SandboxNetworkPolicy struct {
	AllowInternetAccess *bool    `json:"allowInternetAccess"`
	AllowOut            []string `json:"allowOut"`
	DenyOut             []string `json:"denyOut"`
}

// SandboxRuntimeTarget is where a sandbox takes runtime requests.
type SandboxRuntimeTarget struct {
	Transport string `json:"transport"`
	Host      string `json:"host"`
	BaseURL   string `json:"baseUrl"`
}

// SandboxExposedPort is a port that can be reached from outside.
type SandboxExposedPort struct {
	response
	Port int `json:"port"`
	// Auth reports whether URL needs the sandbox's token.
	Auth bool   `json:"auth"`
	URL  string `json:"url"`
	// BrowserURL opens an authenticated port in a browser until
	// BrowserURLExpiresAt. Anyone with the link can use it.
	BrowserURL          string     `json:"browserUrl"`
	BrowserURLExpiresAt *time.Time `json:"browserUrlExpiresAt"`
}

// SandboxCapabilities is what a sandbox supports.
type SandboxCapabilities struct {
	Commands           bool   `json:"commands"`
	Files              bool   `json:"files"`
	PTY                bool   `json:"pty"`
	Snapshots          bool   `json:"snapshots"`
	Volumes            bool   `json:"volumes"`
	ExposedPorts       bool   `json:"exposedPorts"`
	NetworkFiltering   bool   `json:"networkFiltering"`
	LiveNetworkUpdates bool   `json:"liveNetworkUpdates"`
	InternetAccess     bool   `json:"internetAccess"`
	Desktop            bool   `json:"desktop"`
	PersistentDisks    bool   `json:"persistentDisks"`
	MemorySnapshots    bool   `json:"memorySnapshots"`
	WritableStorage    string `json:"writableStorage"`
}

// SandboxInfo is what the API reports about a sandbox.
type SandboxInfo struct {
	response
	ID           string              `json:"id"`
	RuntimeClass SandboxRuntimeClass `json:"runtimeClass"`
	// DiskID is a macOS sandbox's disk. Boot it again once the sandbox has
	// stopped and the disk is ready.
	DiskID string `json:"diskId"`
	// Ready is set for macOS sandboxes, which can be active before they accept
	// commands. See Sandbox.WaitUntilReady.
	Ready  *bool         `json:"ready"`
	TeamID string        `json:"teamId"`
	Status SandboxStatus `json:"status"`
	// StartTime and EndTime are nil until the sandbox starts and ends.
	StartTime   *Timestamp `json:"startTime"`
	EndTime     *Timestamp `json:"endTime"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	CloseReason string     `json:"closeReason"`
	CreditsUsed *Credits   `json:"creditsUsed"`
	Region      Region     `json:"region"`
	// CPU is a number of vCPUs.
	CPU            *int                  `json:"vcpus"`
	MemoryMiB      *int                  `json:"memMiB"`
	DiskMiB        *int                  `json:"diskSizeMiB"`
	TimeoutMinutes *int                  `json:"timeoutMinutes"`
	Network        *SandboxNetworkPolicy `json:"network"`
	// SessionURL opens the sandbox in the dashboard.
	SessionURL string `json:"sessionUrl"`
	// Duration is the run time in milliseconds.
	Duration         float64               `json:"duration"`
	ProxyBytesUsed   *ByteCount            `json:"proxyBytesUsed"`
	Runtime          *SandboxRuntimeTarget `json:"runtime"`
	ExposedPorts     []SandboxExposedPort  `json:"exposedPorts"`
	Capabilities     *SandboxCapabilities  `json:"capabilities"`
	RecordingEnabled bool                  `json:"recordingEnabled"`
	// ContainsSecrets reports that secrets were delivered into the sandbox, or
	// that it came from a snapshot that may hold some.
	ContainsSecrets bool `json:"containsSecrets"`

	// Token authenticates runtime requests until TokenExpiresAt. Lists leave
	// it out.
	Token          string     `json:"token"`
	TokenExpiresAt *time.Time `json:"tokenExpiresAt"`
	// StartupSecrets is what the startup command received. Only Create
	// returns it.
	StartupSecrets []SecretBinding `json:"startupSecrets"`
}

func (i *SandboxInfo) usable() bool {
	return i.Status == SandboxStatusActive && i.Runtime != nil && i.Runtime.BaseURL != "" && i.Token != ""
}

// SandboxExposeParams opens a port.
type SandboxExposeParams struct {
	Port int `json:"port"`
	// Auth requires the sandbox's token to reach the port.
	Auth *bool `json:"auth,omitzero"`
}

// VolumeMountType is how a volume is mounted.
type VolumeMountType string

const (
	VolumeMountTypeReadWrite VolumeMountType = "rw"
	VolumeMountTypeReadOnly  VolumeMountType = "ro"
)

// SandboxVolumeMount mounts a volume in a sandbox.
type SandboxVolumeMount struct {
	// ID is the volume's ID.
	ID   string          `json:"id"`
	Type VolumeMountType `json:"type,omitzero"`
	// Shared lets several sandboxes write to the volume at once.
	Shared *bool `json:"shared,omitzero"`
}

// SandboxCreateParams describes a new sandbox. Start it from an image
// (ImageName) or a snapshot (SnapshotName). A macOS sandbox starts from an
// image, a disk (DiskID), or neither.
type SandboxCreateParams struct {
	// RuntimeClass defaults to Linux.
	RuntimeClass SandboxRuntimeClass `json:"runtimeClass,omitzero"`
	ImageName    string              `json:"imageName,omitzero"`
	// ImageID pins one revision of ImageName.
	ImageID      string `json:"imageId,omitzero"`
	SnapshotName string `json:"snapshotName,omitzero"`
	// SnapshotID pins one revision of SnapshotName.
	SnapshotID string `json:"snapshotId,omitzero"`
	// DiskID boots an existing macOS disk.
	DiskID string `json:"diskId,omitzero"`
	Region Region `json:"region,omitzero"`

	// CPU is a number of vCPUs. A snapshot keeps the CPU, memory and disk it
	// was taken with, so these are not allowed with one.
	CPU       *int `json:"vcpus,omitzero"`
	MemoryMiB *int `json:"memMiB,omitzero"`
	DiskMiB   *int `json:"diskSizeMiB,omitzero"`

	// TimeoutMinutes stops the sandbox after this long.
	TimeoutMinutes  *int                  `json:"timeoutMinutes,omitzero"`
	EnableRecording *bool                 `json:"enableRecording,omitzero"`
	ExposedPorts    []SandboxExposeParams `json:"exposedPorts,omitzero"`
	// Mounts maps paths in the sandbox to volumes.
	Mounts map[string]SandboxVolumeMount `json:"mounts,omitzero"`

	// AllowInternetAccess false blocks all traffic except AllowOut.
	AllowInternetAccess *bool `json:"allowInternetAccess,omitzero"`
	// AllowOut and DenyOut list hosts and addresses the sandbox may and may
	// not reach.
	AllowOut []string `json:"allowOut,omitzero"`
	DenyOut  []string `json:"denyOut,omitzero"`

	// Secrets, Vault and OnePassword set environment variables of the image's
	// startup command only, from stored secrets. They need an image. Secrets
	// wins over Vault when both set a variable.
	Secrets     map[string]SecretReference `json:"secrets,omitzero"`
	Vault       *VaultReference            `json:"vault,omitzero"`
	OnePassword *OnePasswordSource         `json:"onePassword,omitzero"`
}

func (p *SandboxCreateParams) deliversSecrets() bool {
	return len(p.Secrets) > 0 || p.Vault != nil || p.OnePassword != nil
}

func (p *SandboxCreateParams) check() error {
	if p.ImageID != "" && p.ImageName == "" {
		return invalidRequest("ImageID requires ImageName")
	}
	if p.SnapshotID != "" && p.SnapshotName == "" {
		return invalidRequest("SnapshotID requires SnapshotName")
	}
	if p.RuntimeClass == SandboxRuntimeClassMacOS {
		if p.SnapshotName != "" {
			return invalidRequest("a macOS sandbox cannot start from a snapshot; use DiskID")
		}
		if p.ImageName != "" && p.DiskID != "" {
			return invalidRequest("set ImageName or DiskID, not both")
		}
	} else {
		if p.DiskID != "" {
			return invalidRequest("DiskID requires RuntimeClass SandboxRuntimeClassMacOS")
		}
		if (p.ImageName == "") == (p.SnapshotName == "") {
			return invalidRequest("set exactly one of ImageName and SnapshotName")
		}
	}
	for _, size := range []struct {
		name  string
		value *int
	}{{"CPU", p.CPU}, {"MemoryMiB", p.MemoryMiB}, {"DiskMiB", p.DiskMiB}} {
		if size.value == nil {
			continue
		}
		if *size.value < 1 {
			return invalidRequest("%s must be positive", size.name)
		}
		if p.SnapshotName != "" {
			return invalidRequest("%s cannot be set when starting from a snapshot", size.name)
		}
	}
	if p.SnapshotName != "" && p.deliversSecrets() {
		return invalidRequest("Secrets, Vault and OnePassword cannot be used when starting from a snapshot")
	}
	return checkSecretSources(p.Secrets, p.Vault, p.OnePassword)
}

// Create starts a sandbox. Stop it when done: a running sandbox is billed until
// it times out. Call WaitUntilReady before using a macOS sandbox.
//
// When secrets are delivered and the outcome of the request is not known, the
// error's Code is "secret_process_outcome_unknown": the sandbox may be running,
// so list the sandboxes before trying again.
func (s *SandboxesService) Create(ctx context.Context, params SandboxCreateParams) (*Sandbox, error) {
	if err := params.check(); err != nil {
		return nil, err
	}
	if len(params.Secrets) == 0 {
		params.Secrets = nil
	}
	var minTimeout time.Duration
	if params.RuntimeClass == SandboxRuntimeClassMacOS {
		minTimeout = macOSCreateTimeout
	}
	info, err := request[SandboxInfo](ctx, s.core, http.MethodPost, pathf("/sandbox"),
		call{body: params, minTimeout: minTimeout})
	if err == nil && info.ID == "" {
		err = &Error{
			Code: "invalid_response", Service: ServiceControl, Method: http.MethodPost, Path: "/api/sandbox",
			Message: "the API accepted the create but returned no sandbox ID",
		}
	}
	if err != nil {
		if params.deliversSecrets() && mayHaveArrived(err) {
			return nil, outcomeUnknown(err, "",
				"could not confirm that the sandbox was created, so list the sandboxes before trying again")
		}
		return nil, err
	}
	return newSandbox(s, info), nil
}

// mayHaveArrived reports whether a failed request could still have taken
// effect: no answer came back, or it could not be read.
func mayHaveArrived(err error) bool {
	var apiErr *Error
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case "invalid_request", "missing_api_key", "invalid_base_url":
			return false
		}
		if apiErr.StatusCode >= 400 {
			// A gateway in front of the API answers without JSON when it loses
			// the API's response.
			return apiErr.StatusCode >= 500 && apiErr.Details == nil
		}
	}
	var dnsErr *net.DNSError
	return !errors.As(err, &dnsErr) && !errors.Is(err, syscall.ECONNREFUSED) &&
		!errors.Is(err, syscall.EHOSTUNREACH) && !errors.Is(err, syscall.ENETUNREACH)
}

// outcomeUnknown marks a request that delivered secrets and must not be
// repeated blindly.
func outcomeUnknown(err error, sandboxID, message string) *Error {
	result := &Error{
		Code:    "secret_process_outcome_unknown",
		Service: ServiceControl,
		Message: message,
		Err:     err,
	}
	if sandboxID != "" {
		result.Message += " (sandbox " + sandboxID + ")"
	}
	if err != nil {
		result.Message += ": " + err.Error()
	}
	var cause *Error
	if errors.As(err, &cause) {
		result.StatusCode, result.RequestID, result.Details = cause.StatusCode, cause.RequestID, cause.Details
		result.Method, result.Path = cause.Method, cause.Path
	}
	return result
}

// Get returns a sandbox.
func (s *SandboxesService) Get(ctx context.Context, id string) (*Sandbox, error) {
	info, err := s.getInfo(ctx, id)
	if err != nil {
		return nil, err
	}
	return newSandbox(s, info), nil
}

func (s *SandboxesService) getInfo(ctx context.Context, id string) (*SandboxInfo, error) {
	return get[SandboxInfo](ctx, s.core, pathf("/sandbox/%s", id), nil)
}

// Stop ends a sandbox.
func (s *SandboxesService) Stop(ctx context.Context, id string) (*BasicResponse, error) {
	return put[BasicResponse](ctx, s.core, pathf("/sandbox/%s/stop", id), nil)
}

// SandboxListParams filters SandboxesService.List.
type SandboxListParams struct {
	Status SandboxStatus `query:"status"`
	// Start and End bound the creation time.
	Start *Timestamp `query:"start"`
	End   *Timestamp `query:"end"`
	// Search matches sandbox IDs.
	Search string `query:"search"`
	// Page starts at 1, which is the default.
	Page *int `query:"page"`
	// Limit defaults to 10 and is at most 100.
	Limit *int `query:"limit"`
}

// SandboxListResponse is one page of sandboxes.
type SandboxListResponse struct {
	response
	Sandboxes  []SandboxInfo `json:"sandboxes"`
	TotalCount int           `json:"totalCount"`
	Page       int           `json:"page"`
	PerPage    int           `json:"perPage"`
}

// List returns one page of sandboxes, newest first.
func (s *SandboxesService) List(ctx context.Context, params SandboxListParams) (*SandboxListResponse, error) {
	if params.Page == nil {
		params.Page = Int(1)
	}
	if params.Limit == nil {
		params.Limit = Int(10)
	}
	return get[SandboxListResponse](ctx, s.core, pathf("/sandboxes"), params)
}

// All iterates over every sandbox, fetching pages as needed.
func (s *SandboxesService) All(ctx context.Context, params SandboxListParams) iter.Seq2[SandboxInfo, error] {
	return eachPage(params.Page, func(page int) ([]SandboxInfo, int, int, error) {
		params.Page = &page
		result, err := s.List(ctx, params)
		if err != nil {
			return nil, 0, 0, err
		}
		return result.Sandboxes, result.TotalCount, result.PerPage, nil
	})
}

// SandboxImageSource is who provides an image.
type SandboxImageSource string

const (
	SandboxImageSourcePublic SandboxImageSource = "public"
	SandboxImageSourceTeam   SandboxImageSource = "team"
)

// SandboxImage is an image that sandboxes can start from.
type SandboxImage struct {
	ID        string             `json:"id"`
	ImageName string             `json:"imageName"`
	Namespace string             `json:"namespace"`
	Source    SandboxImageSource `json:"source"`
	// ImageInit is the image's startup command and environment.
	ImageInit map[string]any `json:"imageInit"`
	Uploaded  bool           `json:"uploaded"`
	CreatedAt time.Time      `json:"createdAt"`
	UpdatedAt time.Time      `json:"updatedAt"`
}

// SandboxImageListParams filters SandboxesService.ListImages.
type SandboxImageListParams struct {
	Sources []SandboxImageSource `query:"source"`
	// Search matches image names.
	Search string `query:"search"`
	// Page starts at 1.
	Page *int `query:"page"`
	// Limit is at most 100.
	Limit *int `query:"limit"`
}

// SandboxImageListResponse is one page of images.
type SandboxImageListResponse struct {
	response
	Images     []SandboxImage `json:"images"`
	TotalCount int            `json:"totalCount"`
	Page       int            `json:"page"`
	PerPage    int            `json:"perPage"`
}

// ListImages returns one page of images. Build your own with the hx CLI.
func (s *SandboxesService) ListImages(
	ctx context.Context, params SandboxImageListParams,
) (*SandboxImageListResponse, error) {
	return get[SandboxImageListResponse](ctx, s.core, pathf("/images"), params)
}

// AllImages iterates over every image, fetching pages as needed.
func (s *SandboxesService) AllImages(ctx context.Context, params SandboxImageListParams) iter.Seq2[SandboxImage, error] {
	return eachPage(params.Page, func(page int) ([]SandboxImage, int, int, error) {
		params.Page = &page
		result, err := s.ListImages(ctx, params)
		if err != nil {
			return nil, 0, 0, err
		}
		return result.Images, result.TotalCount, result.PerPage, nil
	})
}

// SandboxImageDeleteResponse is the image that was removed.
type SandboxImageDeleteResponse struct {
	response
	Deleted   bool   `json:"deleted"`
	ID        string `json:"id"`
	ImageName string `json:"imageName"`
	Uploaded  bool   `json:"uploaded"`
}

// DeleteImage removes one of the team's images, by its ID or name.
func (s *SandboxesService) DeleteImage(ctx context.Context, idOrName string) (*SandboxImageDeleteResponse, error) {
	return del[SandboxImageDeleteResponse](ctx, s.core, pathf("/images/%s", idOrName), nil)
}

// SandboxImageDeleteFailure is an image that could not be removed.
type SandboxImageDeleteFailure struct {
	Key        string `json:"key"`
	Message    string `json:"message"`
	StatusCode int    `json:"statusCode"`
}

// SandboxImagesDeleteResponse is the outcome for each image.
type SandboxImagesDeleteResponse struct {
	response
	Deleted []SandboxImageDeleteResponse `json:"deleted"`
	Failed  []SandboxImageDeleteFailure  `json:"failed"`
}

// DeleteImages removes several of the team's images by ID. Check Failed: an
// image that could not be removed is not a Go error.
func (s *SandboxesService) DeleteImages(ctx context.Context, ids []string) (*SandboxImagesDeleteResponse, error) {
	if len(ids) == 0 {
		return nil, invalidRequest("at least one ID is required")
	}
	return del[SandboxImagesDeleteResponse](ctx, s.core, pathf("/images"), idsBody{ids})
}

// SandboxSnapshotStatus is the state of a snapshot. Sandboxes can start from a
// created one.
type SandboxSnapshotStatus string

const (
	SandboxSnapshotStatusCreating SandboxSnapshotStatus = "creating"
	SandboxSnapshotStatusCreated  SandboxSnapshotStatus = "created"
	SandboxSnapshotStatusFailed   SandboxSnapshotStatus = "failed"
)

// SandboxSnapshot is a saved sandbox that new ones can start from.
type SandboxSnapshot struct {
	response
	ID             string                `json:"id"`
	SnapshotName   string                `json:"snapshotName"`
	Namespace      string                `json:"namespace"`
	ImageNamespace string                `json:"imageNamespace"`
	ImageName      string                `json:"imageName"`
	ImageID        string                `json:"imageId"`
	Status         SandboxSnapshotStatus `json:"status"`
	CPU            *int                  `json:"vcpus"`
	MemoryMiB      *int                  `json:"memMiB"`
	DiskMiB        *int                  `json:"diskSizeMiB"`
	Metadata       map[string]any        `json:"metadata"`
	Uploaded       bool                  `json:"uploaded"`
	// ContainsSecrets reports that the snapshot's memory may hold secrets.
	ContainsSecrets bool      `json:"containsSecrets"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

// SandboxSnapshotListParams filters SandboxesService.ListSnapshots.
type SandboxSnapshotListParams struct {
	ImageName string                  `query:"imageName"`
	Statuses  []SandboxSnapshotStatus `query:"status"`
	// Search matches snapshot names.
	Search string `query:"search"`
	// Page starts at 1.
	Page *int `query:"page"`
	// Limit is at most 100.
	Limit *int `query:"limit"`
}

// SandboxSnapshotListResponse is one page of snapshots.
type SandboxSnapshotListResponse struct {
	response
	Snapshots  []SandboxSnapshot `json:"snapshots"`
	TotalCount int               `json:"totalCount"`
	Page       int               `json:"page"`
	PerPage    int               `json:"perPage"`
}

// ListSnapshots returns one page of snapshots.
func (s *SandboxesService) ListSnapshots(
	ctx context.Context, params SandboxSnapshotListParams,
) (*SandboxSnapshotListResponse, error) {
	return get[SandboxSnapshotListResponse](ctx, s.core, pathf("/snapshots"), params)
}

// AllSnapshots iterates over every snapshot, fetching pages as needed.
func (s *SandboxesService) AllSnapshots(
	ctx context.Context, params SandboxSnapshotListParams,
) iter.Seq2[SandboxSnapshot, error] {
	return eachPage(params.Page, func(page int) ([]SandboxSnapshot, int, int, error) {
		params.Page = &page
		result, err := s.ListSnapshots(ctx, params)
		if err != nil {
			return nil, 0, 0, err
		}
		return result.Snapshots, result.TotalCount, result.PerPage, nil
	})
}

// GetSnapshot returns a snapshot by its ID or name.
func (s *SandboxesService) GetSnapshot(ctx context.Context, idOrName string) (*SandboxSnapshot, error) {
	type wrapper struct {
		response
		Snapshot SandboxSnapshot `json:"snapshot"`
	}
	result, err := get[wrapper](ctx, s.core, pathf("/snapshots/%s", idOrName), nil)
	if err != nil {
		return nil, err
	}
	result.Snapshot.setRaw(result.raw)
	return &result.Snapshot, nil
}

// SandboxSnapshotDeleteResponse reports whether the snapshot was removed.
type SandboxSnapshotDeleteResponse struct {
	response
	Deleted bool `json:"deleted"`
}

// DeleteSnapshot removes a snapshot, by its ID or name.
func (s *SandboxesService) DeleteSnapshot(
	ctx context.Context, idOrName string,
) (*SandboxSnapshotDeleteResponse, error) {
	return del[SandboxSnapshotDeleteResponse](ctx, s.core, pathf("/snapshots/%s", idOrName), nil)
}
