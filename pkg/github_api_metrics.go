// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package pkg

import (
	"bytes"
	"io"
	"net/http"
	"strings"

	libhttp "github.com/bborbe/http"
	"github.com/prometheus/client_golang/prometheus"
)

const (
	githubAPIBucketCore    = "core"
	githubAPIBucketSearch  = "search"
	githubAPIBucketGraphQL = "graphql"

	githubAPIOutcomeSuccess = "success"
	githubAPIOutcomeError   = "error"

	githubAPIClassPrimary      = "primary"
	githubAPIClassSecondary    = "secondary"
	githubAPIClassUnclassified = "unclassified"

	githubAPIServiceName = "github-update-go-watcher"
)

var (
	githubAPIBuckets  = []string{githubAPIBucketCore, githubAPIBucketSearch, githubAPIBucketGraphQL}
	githubAPIOutcomes = []string{githubAPIOutcomeSuccess, githubAPIOutcomeError}
	githubAPIClasses  = []string{
		githubAPIClassPrimary,
		githubAPIClassSecondary,
		githubAPIClassUnclassified,
	}
)

// rateLimitClass classifies resp with the shared GitHub rate-limit rule
// (bborbe/http ClassifyRateLimitResponse). The response body is read into a
// copy and restored so the caller still reads the full body.
func rateLimitClass(resp *http.Response) string {
	switch libhttp.ClassifyRateLimitResponse(resp, readAndRestoreBody(resp)) {
	case libhttp.RateLimitClassPrimary:
		return githubAPIClassPrimary
	case libhttp.RateLimitClassSecondary:
		return githubAPIClassSecondary
	default:
		return githubAPIClassUnclassified
	}
}

// readAndRestoreBody reads at most non2xxPeekBytes of resp.Body and replaces
// resp.Body with a reader that replays those bytes followed by the unread
// remainder, so the caller still reads the full body. A read error is not
// swallowed: it re-surfaces on the caller's own read, after the prefix.
func readAndRestoreBody(resp *http.Response) []byte {
	if resp == nil || resp.Body == nil {
		return nil
	}
	prefix, readErr := io.ReadAll(io.LimitReader(resp.Body, non2xxPeekBytes))
	rest := io.Reader(resp.Body)
	if readErr != nil {
		rest = errReader{err: readErr}
	}
	resp.Body = peekedBody{
		Reader: io.MultiReader(bytes.NewReader(prefix), rest),
		Closer: resp.Body,
	}
	return prefix
}

// GitHubAPIBucket returns the GitHub rate-limit bucket a request spends,
// derived from the request path only.
//
// The bucket is never derived from X-RateLimit-Resource or any other response
// header: that header belongs to the response and arrives after the call, so
// deriving the bucket from it (or from state left by a previous response)
// misattributes interleaved search and core calls.
func GitHubAPIBucket(req *http.Request) string {
	if req == nil || req.URL == nil {
		return githubAPIBucketCore
	}
	return githubAPIBucketForPath(req.URL.Path)
}

// githubAPIBucketForPath maps a request path onto its rate-limit bucket.
func githubAPIBucketForPath(path string) string {
	switch {
	case strings.HasPrefix(path, "/search/"),
		strings.HasPrefix(path, "/api/v3/search/"):
		return githubAPIBucketSearch
	case path == "/graphql", path == "/api/graphql":
		return githubAPIBucketGraphQL
	default:
		return githubAPIBucketCore
	}
}

//counterfeiter:generate -o ../mocks/github_api_metrics.go --fake-name GitHubAPIMetrics . GitHubAPIMetrics

// GitHubAPIMetrics records per-caller GitHub API counters. The service,
// credential and cluster labels are bound at construction.
type GitHubAPIMetrics interface {
	// IncGitHubAPICall counts one round trip. outcome: "success", "error".
	IncGitHubAPICall(bucket string, outcome string)
	// IncGitHubAPIRateLimited counts one rate-limited response. class: "unclassified".
	IncGitHubAPIRateLimited(bucket string, class string)
	// AddGitHubAPICalls adds delta to the call counter for bucket/outcome. A
	// run-once process uses it to carry the value a previous run already
	// pushed, so the pushed series stays cumulative across runs.
	AddGitHubAPICalls(bucket string, outcome string, delta float64)
	// AddGitHubAPIRateLimited adds delta to the rate-limited counter for
	// bucket/class.
	AddGitHubAPIRateLimited(bucket string, class string, delta float64)
}

// NewGitHubAPIMetrics registers the two shared github_api_* counters on
// registerer (nil means prometheus.DefaultRegisterer) and pre-initialises
// every bounded label combination to 0. credential is the GitHub App id as a
// decimal string; it must never be a token or any other secret.
func NewGitHubAPIMetrics(
	registerer prometheus.Registerer,
	credential string,
	cluster string,
) GitHubAPIMetrics {
	if registerer == nil {
		registerer = prometheus.DefaultRegisterer
	}
	m := &githubAPIMetrics{
		calls: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "github_api_calls_total",
				Help: "Total number of GitHub API calls by bucket and outcome; one increment per HTTP round trip including transport errors, bucket derived from the request path",
			},
			[]string{"service", "credential", "bucket", "outcome", "cluster"},
		),
		rateLimited: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "github_api_rate_limited_total",
				Help: "Total number of GitHub API rate-limited responses by bucket and class; triggered by 429 or 403 with X-RateLimit-Remaining: 0 or a Retry-After header, class is primary, secondary or unclassified from the shared bborbe/http classifier",
			},
			[]string{"service", "credential", "bucket", "class", "cluster"},
		),
		credential: credential,
		cluster:    cluster,
	}
	registerer.MustRegister(m.calls)
	registerer.MustRegister(m.rateLimited)

	for _, bucket := range githubAPIBuckets {
		for _, outcome := range githubAPIOutcomes {
			m.calls.WithLabelValues(
				githubAPIServiceName, credential, bucket, outcome, cluster,
			).Add(0)
		}
		for _, class := range githubAPIClasses {
			m.rateLimited.WithLabelValues(
				githubAPIServiceName, credential, bucket, class, cluster,
			).Add(0)
		}
	}
	return m
}

type githubAPIMetrics struct {
	calls       *prometheus.CounterVec
	rateLimited *prometheus.CounterVec
	credential  string
	cluster     string
}

func (m *githubAPIMetrics) IncGitHubAPICall(bucket string, outcome string) {
	m.calls.WithLabelValues(
		githubAPIServiceName, m.credential, bucket, outcome, m.cluster,
	).Inc()
}

func (m *githubAPIMetrics) IncGitHubAPIRateLimited(bucket string, class string) {
	m.rateLimited.WithLabelValues(
		githubAPIServiceName, m.credential, bucket, class, m.cluster,
	).Inc()
}

func (m *githubAPIMetrics) AddGitHubAPICalls(bucket string, outcome string, delta float64) {
	m.calls.WithLabelValues(
		githubAPIServiceName, m.credential, bucket, outcome, m.cluster,
	).Add(delta)
}

func (m *githubAPIMetrics) AddGitHubAPIRateLimited(bucket string, class string, delta float64) {
	m.rateLimited.WithLabelValues(
		githubAPIServiceName, m.credential, bucket, class, m.cluster,
	).Add(delta)
}
