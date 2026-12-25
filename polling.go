package hyperbrowser

import (
	"context"
	"errors"
	"iter"
	"time"
)

const (
	jobPollInterval  = 2 * time.Second
	jobPageInterval  = 500 * time.Millisecond
	jobPollAttempts  = 5
	jobPageBatchSize = 100
)

// JobStatus is the state of a job or an agent task.
type JobStatus string

const (
	JobStatusPending   JobStatus = "pending"
	JobStatusRunning   JobStatus = "running"
	JobStatusCompleted JobStatus = "completed"
	JobStatusFailed    JobStatus = "failed"
	JobStatusStopped   JobStatus = "stopped"
)

// Done reports whether the job has ended.
func (s JobStatus) Done() bool {
	return s == JobStatusCompleted || s == JobStatusFailed || s == JobStatusStopped
}

// JobStartResponse identifies a started job.
type JobStartResponse struct {
	response
	JobID string `json:"jobId"`
}

// JobStatusResponse is a job's current state.
type JobStatusResponse struct {
	response
	Status JobStatus `json:"status"`
}

// JobPageParams picks a page of a job's results.
type JobPageParams struct {
	// Page starts at 1.
	Page *int `query:"page"`
	// BatchSize is the number of results per page.
	BatchSize *int `query:"batchSize"`
}

// waitForJob polls a job until it ends. kind names the job in errors.
func waitForJob(
	ctx context.Context, c *core, kind, jobID string,
	status func(context.Context, string) (*JobStatusResponse, error),
) error {
	if jobID == "" {
		return &Error{Code: "invalid_response", Service: ServiceControl, Message: "the API started a " + kind + " without returning its ID"}
	}
	for {
		current, err := retryJobCall(ctx, c, kind, jobID, jobPollInterval, func() (*JobStatusResponse, error) {
			return status(ctx, jobID)
		})
		if err != nil {
			return err
		}
		if current.Status.Done() {
			return nil
		}
		if err := c.sleep(ctx, jobPollInterval); err != nil {
			return jobError(kind, jobID, err)
		}
	}
}

// retryJobCall gives a call five attempts, so that a short outage does not
// lose track of a job that is still running.
func retryJobCall[T any](
	ctx context.Context, c *core, kind, jobID string, interval time.Duration, call func() (*T, error),
) (*T, error) {
	for attempt := 1; ; attempt++ {
		result, err := call()
		if err == nil {
			return result, nil
		}
		if attempt == jobPollAttempts || ctx.Err() != nil {
			return nil, jobError(kind, jobID, err)
		}
		if err := c.sleep(ctx, interval); err != nil {
			return nil, jobError(kind, jobID, err)
		}
	}
}

// jobError adds the job's ID to an error, since the job itself keeps running.
func jobError(kind, jobID string, err error) *Error {
	result := &Error{Service: ServiceControl, Message: err.Error()}
	var cause *Error
	if errors.As(err, &cause) {
		copied := *cause
		result = &copied
	} else if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		result.Code = "request_aborted"
	}
	result.Message = "wait for " + kind + " " + jobID + ": " + result.Message
	result.Err = err
	return result
}

// jobPages is implemented by the results of jobs that return many pages.
type jobPages[Item any] interface {
	totalBatches() int
	items() *[]Item
}

// collectJobPages reads every page of a finished job. The result has the
// totals of the last page and the items of all of them.
func collectJobPages[R, Item any, PR interface {
	*R
	jobPages[Item]
}](
	ctx context.Context, c *core, kind, jobID string,
	fetch func(context.Context, string, JobPageParams) (*R, error),
) (*R, error) {
	var all []Item
	for page := 1; ; page++ {
		batch, err := retryJobCall(ctx, c, kind, jobID, jobPageInterval, func() (*R, error) {
			return fetch(ctx, jobID, JobPageParams{Page: &page, BatchSize: Int(jobPageBatchSize)})
		})
		if err != nil {
			return nil, err
		}
		all = append(all, *PR(batch).items()...)
		if page >= PR(batch).totalBatches() {
			*PR(batch).items() = all
			return batch, nil
		}
		if err := c.sleep(ctx, jobPageInterval); err != nil {
			return nil, jobError(kind, jobID, err)
		}
	}
}

// eachPage walks numbered pages until every item has been yielded.
func eachPage[T any](first *int, fetch func(page int) (items []T, total, perPage int, err error)) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		page := 1
		if first != nil {
			page = *first
		}
		for ; ; page++ {
			items, total, perPage, err := fetch(page)
			if err != nil {
				var zero T
				yield(zero, err)
				return
			}
			for _, item := range items {
				if !yield(item, nil) {
					return
				}
			}
			if len(items) == 0 || page*max(perPage, len(items)) >= total {
				return
			}
		}
	}
}
