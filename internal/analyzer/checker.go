package analyzer

import (
	"context"
	"errors"
	"net/http"
	"sync"

	"webAnalyzer/internal/fetch"
)

const (
	MaxLinkWorkers      = 8
	MaxLinkDestinations = 200
)

type LinkChecker interface {
	Check(context.Context, string) (int, error)
}

type LinkState string

const (
	LinkAccessible   LinkState = "accessible"
	LinkInaccessible LinkState = "inaccessible"
	LinkBlocked      LinkState = "blocked"
	LinkUnchecked    LinkState = "unchecked"
)

type LinkResult struct {
	LinkDestination
	State      LinkState
	StatusCode int
	Reason     string
}

func (r LinkResult) StatusText() string {
	return http.StatusText(r.StatusCode)
}

type AccessibilitySummary struct {
	Results                 []LinkResult
	Accessible              int
	Inaccessible            int
	InaccessibleOccurrences int
	Blocked                 int
	Unchecked               int
	Partial                 bool
	LimitReached            bool
	DeadlineReached         bool
}

type indexedResult struct {
	index  int
	result LinkResult
}

// destinations must be the unique list returned by Analyze.
func CheckLinks(
	ctx context.Context,
	checker LinkChecker,
	destinations []LinkDestination,
) AccessibilitySummary {
	limit := min(
		len(destinations),
		MaxLinkDestinations,
	)

	summary := AccessibilitySummary{
		Results:      make([]LinkResult, limit),
		Unchecked:    len(destinations),
		LimitReached: len(destinations) > limit,
	}

	for i := range summary.Results {
		summary.Results[i] = LinkResult{
			LinkDestination: destinations[i],
			State:           LinkUnchecked,
			Reason:          "Not completed before analysis ended.",
		}
	}

	if limit == 0 {
		return summary
	}

	if ctx.Err() == nil {
		workers := min(limit, MaxLinkWorkers)

		jobs := make(chan int)
		results := make(chan indexedResult, workers)

		var wg sync.WaitGroup
		wg.Add(workers)

		for i := 0; i < workers; i++ {
			go func() {
				defer wg.Done()

				for index := range jobs {
					if ctx.Err() != nil {
						return
					}

					checkCtx, cancel := context.WithTimeout(
						ctx,
						fetch.CheckTimeout,
					)

					status, err := checker.Check(
						checkCtx,
						destinations[index].URL,
					)
					cancel()

					// Overall cancellation leaves unfinished checks unchecked.
					if ctx.Err() != nil {
						return
					}

					result := classifyLink(
						destinations[index],
						status,
						err,
					)

					select {
					case results <- indexedResult{
						index:  index,
						result: result,
					}:
					case <-ctx.Done():
						return
					}
				}
			}()
		}

		go func() {
			defer close(jobs)

			for index := 0; index < limit; index++ {
				select {
				case jobs <- index:
				case <-ctx.Done():
					return
				}
			}
		}()

		go func() {
			wg.Wait()
			close(results)
		}()

		// Only this goroutine updates the summary.
		for item := range results {
			summary.Results[item.index] = item.result
			summary.Unchecked--

			switch item.result.State {
			case LinkAccessible:
				summary.Accessible++

			case LinkInaccessible:
				summary.Inaccessible++
				summary.InaccessibleOccurrences += item.result.Occurrences

			case LinkBlocked:
				summary.Blocked++
			}
		}
	}

	summary.Partial = summary.Unchecked > 0

	summary.DeadlineReached = summary.Partial &&
		errors.Is(ctx.Err(), context.DeadlineExceeded)

	return summary
}

func classifyLink(
	destination LinkDestination,
	status int,
	err error,
) LinkResult {
	result := LinkResult{
		LinkDestination: destination,
		State:           LinkInaccessible,
		StatusCode:      status,
	}

	if err == nil {
		if status >= 200 && status < 400 {
			result.State = LinkAccessible
		} else {
			result.Reason = "The destination returned an unsuccessful HTTP status."
		}

		return result
	}

	var problem *fetch.Error

	if errors.As(err, &problem) {
		if result.StatusCode == 0 {
			result.StatusCode = problem.StatusCode
		}

		result.Reason = problem.Error()

		if problem.Kind == fetch.Blocked ||
			problem.Kind == fetch.InvalidURL {
			result.State = LinkBlocked
		}

		if problem.Kind == fetch.Timeout {
			result.Reason = "The link check timed out."
		}
	} else if errors.Is(err, context.DeadlineExceeded) {
		result.Reason = "The link check timed out."
	} else {
		// Never expose raw errors that may contain sensitive URLs.
		result.Reason = "Unable to reach this destination."
	}

	return result
}
