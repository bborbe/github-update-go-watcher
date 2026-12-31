// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package pkg

import (
	"net/http"
	"strings"

	"github.com/prometheus/client_golang/prometheus"
)

const (
	githubAPIBucketCore    = "core"
	githubAPIBucketSearch  = "search"
	githubAPIBucketGraphQL = "graphql"

	githubAPIOutcomeSuccess = "success"
	githubAPIOutcomeError   = "error"

	githubAPIClassUnclassified = "unclassified"

	githubAPIServiceName = "github-update-go-watcher"
)

var (
	githubAPIBuckets  = []string{githubAPIBucketCore, githubAPIBucketSearch, githubAPIBucketGraphQL}
	githubAPIOutcomes = []string{githubAPIOutcomeSuccess, githubAPIOutcomeError}
	githubAPIClasses  = []string{githubAPIClassUnclassified}
)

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
				Help: "Total number of GitHub API rate-limited responses by bucket and class; triggered by 429 or 403 with X-RateLimit-Remaining: 0 or a Retry-After header, class is always unclassified until a classification rule exists",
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
