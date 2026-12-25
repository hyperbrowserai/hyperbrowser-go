package hyperbrowser

import (
	"context"
	"iter"
)

// TeamService reports on the team that owns the API key.
type TeamService struct{ core *core }

// TeamCreditInfo is the team's credit balance.
type TeamCreditInfo struct {
	response
	Usage     float64 `json:"usage"`
	Limit     float64 `json:"limit"`
	Remaining float64 `json:"remaining"`
}

// GetCreditInfo returns the team's credit balance.
func (s *TeamService) GetCreditInfo(ctx context.Context) (*TeamCreditInfo, error) {
	return get[TeamCreditInfo](ctx, s.core, pathf("/team/credit-info"), nil)
}

// UsageService reports what jobs cost.
type UsageService struct{ core *core }

// JobUsage is what a finished job or agent task used. Amounts that do not
// apply to the kind of job are nil.
type JobUsage struct {
	response
	CreditsUsed            *float64 `json:"creditsUsed"`
	SuccessfulPagesScraped *int     `json:"successfulPagesScraped"`
	NumTaskStepsCompleted  *int     `json:"numTaskStepsCompleted"`
	InputTokens            *int     `json:"inputTokens"`
	OutputTokens           *int     `json:"outputTokens"`
	TotalTokens            *int     `json:"totalTokens"`
}

// GetJob returns what a job used, by its job ID.
func (s *UsageService) GetJob(ctx context.Context, jobID string) (*JobUsage, error) {
	return get[JobUsage](ctx, s.core, pathf("/usage/job/%s", jobID), nil)
}

// StaticIPsService manages the static IP addresses of the team's subscription.
// Send a session's traffic from one with SessionCreateParams.StaticIPID.
type StaticIPsService struct{ core *core }

// StaticIPStatus is whether sessions can use a static IP.
type StaticIPStatus string

const (
	StaticIPStatusActive   StaticIPStatus = "active"
	StaticIPStatusInactive StaticIPStatus = "inactive"
)

// StaticIP is a static IP address.
type StaticIP struct {
	ID        string         `json:"id"`
	Region    string         `json:"region"`
	Status    StaticIPStatus `json:"status"`
	IPAddress string         `json:"ipAddress"`
	Notes     string         `json:"notes"`
}

// StaticIPListParams filters StaticIPsService.List.
type StaticIPListParams struct {
	ID     string         `query:"id"`
	Status StaticIPStatus `query:"status"`
	// FromSubscription false lists the addresses that are not part of the
	// subscription. The default is true.
	FromSubscription *bool `query:"fromSubscription"`
	// Page starts at 1.
	Page  *int `query:"page"`
	Limit *int `query:"limit"`
}

// StaticIPListResponse is one page of static IPs.
type StaticIPListResponse struct {
	response
	StaticIPs  []StaticIP `json:"staticIps"`
	TotalCount int        `json:"totalCount"`
	Page       int        `json:"page"`
	PerPage    int        `json:"perPage"`
}

// List returns one page of static IPs.
func (s *StaticIPsService) List(ctx context.Context, params StaticIPListParams) (*StaticIPListResponse, error) {
	return get[StaticIPListResponse](ctx, s.core, pathf("/static-ips"), params)
}

// All iterates over every static IP, fetching pages as needed.
func (s *StaticIPsService) All(ctx context.Context, params StaticIPListParams) iter.Seq2[StaticIP, error] {
	return eachPage(params.Page, func(page int) ([]StaticIP, int, int, error) {
		params.Page = &page
		result, err := s.List(ctx, params)
		if err != nil {
			return nil, 0, 0, err
		}
		return result.StaticIPs, result.TotalCount, result.PerPage, nil
	})
}

// StaticIPAllocateParams claims addresses.
type StaticIPAllocateParams struct {
	IPCount int    `json:"ipCount"`
	Region  string `json:"region,omitzero"`
}

// Allocate claims static IPs within the team's subscription. List them to read
// the new addresses.
func (s *StaticIPsService) Allocate(ctx context.Context, params StaticIPAllocateParams) error {
	_, err := post[struct{}](ctx, s.core, pathf("/static-ips/allocate"), params)
	return err
}

// StaticIPUpdateStatusParams turns static IPs on or off.
type StaticIPUpdateStatusParams struct {
	StaticIPIDs []string       `json:"staticIpIds"`
	Status      StaticIPStatus `json:"status"`
}

// UpdateStatus turns static IPs on or off.
func (s *StaticIPsService) UpdateStatus(
	ctx context.Context, params StaticIPUpdateStatusParams,
) (*BasicResponse, error) {
	if len(params.StaticIPIDs) == 0 {
		return nil, invalidRequest("at least one ID is required")
	}
	return put[BasicResponse](ctx, s.core, pathf("/static-ips/status"), params)
}
