// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package pkg_test

import (
	"context"
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/bborbe/github-update-go-watcher/pkg"
)

const pushgatewayMetrics = `# HELP github_api_calls_total Total number of GitHub API calls by bucket and outcome; one increment per HTTP round trip including transport errors, bucket derived from the request path
# TYPE github_api_calls_total counter
github_api_calls_total{bucket="core",cluster="nuke-prod",credential="4355244",instance="",job="github-update-go-watcher",outcome="success",service="github-update-go-watcher"} 1383
github_api_calls_total{bucket="core",cluster="nuke-prod",credential="4355244",instance="",job="github-update-go-watcher",outcome="error",service="github-update-go-watcher"} 296
github_api_calls_total{bucket="search",cluster="nuke-prod",credential="4355244",instance="",job="github-update-go-watcher",outcome="success",service="github-update-go-watcher"} 0
github_api_calls_total{bucket="core",cluster="nuke-prod",credential="999",instance="",job="another-job",outcome="success",service="another-service"} 50
# HELP github_api_rate_limited_total Total number of GitHub API rate-limited responses by bucket and class
# TYPE github_api_rate_limited_total counter
github_api_rate_limited_total{bucket="core",class="unclassified",cluster="nuke-prod",credential="4355244",instance="",job="github-update-go-watcher",service="github-update-go-watcher"} 4
# HELP push_time_seconds Last Unix time when changing this group in the Push Gateway was performed
# TYPE push_time_seconds gauge
push_time_seconds{instance="",job="github-update-go-watcher"} 1.798682262e+09
`

var _ = Describe("GitHub API counter accumulation", func() {
	It("reads only the previous values pushed under the requested job", func() {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			Expect(r.URL.Path).To(Equal("/metrics"))
			_, _ = w.Write([]byte(pushgatewayMetrics))
		}))
		DeferCleanup(srv.Close)

		previous, err := pkg.ReadPreviousGitHubAPICounters(
			context.Background(), srv.Client(), srv.URL, "github-update-go-watcher",
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(previous.Calls).To(ConsistOf(
			pkg.GitHubAPICounterValue{Bucket: "core", Outcome: "success", Value: 1383},
			pkg.GitHubAPICounterValue{Bucket: "core", Outcome: "error", Value: 296},
			pkg.GitHubAPICounterValue{Bucket: "search", Outcome: "success", Value: 0},
		))
		Expect(previous.RateLimited).To(ConsistOf(
			pkg.GitHubAPICounterValue{Bucket: "core", Class: "unclassified", Value: 4},
		))
	})

	It("adds the previous values to this run's counters so the next push is cumulative", func() {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(pushgatewayMetrics))
		}))
		DeferCleanup(srv.Close)

		reg := prometheus.NewRegistry()
		apiMetrics := pkg.NewGitHubAPIMetrics(reg, "test-accum", "test-cluster")
		apiMetrics.IncGitHubAPICall("core", "success")
		apiMetrics.IncGitHubAPICall("core", "success")
		apiMetrics.IncGitHubAPICall("core", "error")
		apiMetrics.IncGitHubAPIRateLimited("core", "unclassified")

		Expect(pkg.AccumulatePreviousGitHubAPICounters(
			context.Background(), srv.Client(), srv.URL, "github-update-go-watcher", apiMetrics,
		)).To(Succeed())

		Expect(callsValue(reg, "test-accum", "core", "success")).To(Equal(1385.0))
		Expect(callsValue(reg, "test-accum", "core", "error")).To(Equal(297.0))
		Expect(callsValue(reg, "test-accum", "search", "success")).To(Equal(0.0))
		Expect(rateLimitedValue(reg, "test-accum", "core", "unclassified")).To(Equal(5.0))
	})

	It("returns an error when the pushgateway answers non-200", func() {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		DeferCleanup(srv.Close)

		reg := prometheus.NewRegistry()
		apiMetrics := pkg.NewGitHubAPIMetrics(reg, "test-accum", "test-cluster")

		err := pkg.AccumulatePreviousGitHubAPICounters(
			context.Background(), srv.Client(), srv.URL, "github-update-go-watcher", apiMetrics,
		)
		Expect(err).To(HaveOccurred())
		Expect(callsValue(reg, "test-accum", "core", "success")).To(Equal(0.0))
	})

	It("returns an error when the pushgateway is unreachable", func() {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
		url := srv.URL
		srv.Close()

		reg := prometheus.NewRegistry()
		apiMetrics := pkg.NewGitHubAPIMetrics(reg, "test-accum", "test-cluster")

		err := pkg.AccumulatePreviousGitHubAPICounters(
			context.Background(), nil, url, "github-update-go-watcher", apiMetrics,
		)
		Expect(err).To(HaveOccurred())
	})
})
