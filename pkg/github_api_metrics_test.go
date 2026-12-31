// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package pkg_test

import (
	"context"
	stderrors "errors"
	"io"
	"net/http"
	"net/http/httptest"

	libhttp "github.com/bborbe/http"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/bborbe/github-update-go-watcher/pkg"
)

// seriesValue returns the value of the series named name carrying every
// wanted label, and whether the series exists.
func seriesValue(
	reg *prometheus.Registry,
	name string,
	wanted map[string]string,
) (float64, bool) {
	families, err := reg.Gather()
	Expect(err).NotTo(HaveOccurred())
	for _, family := range families {
		if family.GetName() != name {
			continue
		}
		for _, metric := range family.GetMetric() {
			labels := map[string]string{}
			for _, label := range metric.GetLabel() {
				labels[label.GetName()] = label.GetValue()
			}
			matches := true
			for key, value := range wanted {
				if labels[key] != value {
					matches = false
					break
				}
			}
			if matches {
				return metric.GetCounter().GetValue(), true
			}
		}
	}
	return 0, false
}

// callsValue reads github_api_calls_total for one bucket and outcome.
func callsValue(
	reg *prometheus.Registry,
	credential, bucket, outcome string,
) float64 {
	value, ok := seriesValue(reg, "github_api_calls_total", map[string]string{
		"service":    "github-update-go-watcher",
		"credential": credential,
		"bucket":     bucket,
		"outcome":    outcome,
		"cluster":    "test-cluster",
	})
	Expect(ok).To(BeTrue(), "calls series %s/%s missing", bucket, outcome)
	return value
}

// rateLimitedValue reads github_api_rate_limited_total for one bucket and class.
func rateLimitedValue(
	reg *prometheus.Registry,
	credential, bucket, class string,
) float64 {
	value, ok := seriesValue(reg, "github_api_rate_limited_total", map[string]string{
		"service":    "github-update-go-watcher",
		"credential": credential,
		"bucket":     bucket,
		"class":      class,
		"cluster":    "test-cluster",
	})
	Expect(ok).To(BeTrue(), "rate_limited series %s/%s missing", bucket, class)
	return value
}

// getNoRetry sends a GET that bypasses the production retry wrapper, so a
// rate-limited status is recorded once instead of being retried.
func getNoRetry(client *http.Client, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set(libhttp.PreventRetryHeaderName, "1")
	return client.Do(req)
}

// errorRoundTripper always fails, to exercise the transport-error path.
type errorRoundTripper struct{}

func (errorRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, stderrors.New("dial tcp: connection refused")
}

var _ = Describe("GitHub API metrics", func() {
	DescribeTable("GitHubAPIBucket derives the bucket from the request path only",
		func(path string, expected string) {
			req := httptest.NewRequest(http.MethodGet, "https://api.github.com"+path, nil)
			Expect(pkg.GitHubAPIBucket(req)).To(Equal(expected))
		},
		Entry("/search/issues is search", "/search/issues", "search"),
		Entry("/api/v3/search/issues is search", "/api/v3/search/issues", "search"),
		Entry("/graphql is graphql", "/graphql", "graphql"),
		Entry("/api/graphql is graphql", "/api/graphql", "graphql"),
		Entry("/repos/o/r/pulls is core", "/repos/o/r/pulls", "core"),
		Entry("/rate_limit is core", "/rate_limit", "core"),
		Entry("/search without trailing slash is core", "/search", "core"),
		Entry("/repos/o/search/x is core", "/repos/o/search/x", "core"),
		Entry("/graphql/x is core", "/graphql/x", "core"),
		Entry("/search/issues with query string is search", "/search/issues?q=x", "search"),
	)

	It("returns core for a nil request", func() {
		Expect(pkg.GitHubAPIBucket(nil)).To(Equal("core"))
	})

	It("pre-initialises 6 call series and 9 rate-limited series to zero", func() {
		reg := prometheus.NewRegistry()
		pkg.NewGitHubAPIMetrics(reg, "test-preinit", "test-cluster")

		Expect(testutil.CollectAndCount(reg, "github_api_calls_total")).To(Equal(6))
		Expect(testutil.CollectAndCount(reg, "github_api_rate_limited_total")).To(Equal(9))
		for _, bucket := range []string{"core", "search", "graphql"} {
			Expect(callsValue(reg, "test-preinit", bucket, "success")).To(Equal(0.0))
			Expect(callsValue(reg, "test-preinit", bucket, "error")).To(Equal(0.0))
			for _, class := range []string{"primary", "secondary", "unclassified"} {
				Expect(rateLimitedValue(reg, "test-preinit", bucket, class)).To(Equal(0.0))
			}
		}
	})

	It("attributes interleaved search and core calls by request path, not response header", func() {
		var (
			mu   = make(chan struct{}, 1)
			step = 0
		)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu <- struct{}{}
			step++
			current := step
			<-mu
			switch {
			case r.URL.Path == "/search/issues" && current == 3:
				w.Header().Set("X-RateLimit-Resource", "search")
			case r.URL.Path == "/repos/o/r/pulls":
				w.Header().Set("X-RateLimit-Resource", "core")
			}
			_, _ = w.Write([]byte(`{}`))
		}))
		DeferCleanup(srv.Close)

		reg := prometheus.NewRegistry()
		apiMetrics := pkg.NewGitHubAPIMetrics(reg, "test-interleave", "test-cluster")
		httpClient := srv.Client()
		pkg.NewGitHubClient(httpClient, srv.URL+"/", apiMetrics)

		for _, path := range []string{"/search/issues", "/repos/o/r/pulls", "/search/issues"} {
			resp, err := getNoRetry(httpClient, srv.URL+path)
			Expect(err).NotTo(HaveOccurred())
			Expect(resp.Body.Close()).To(Succeed())
		}

		Expect(callsValue(reg, "test-interleave", "search", "success")).To(Equal(2.0))
		Expect(callsValue(reg, "test-interleave", "core", "success")).To(Equal(1.0))
		Expect(callsValue(reg, "test-interleave", "graphql", "success")).To(Equal(0.0))
		for _, bucket := range []string{"core", "search", "graphql"} {
			Expect(callsValue(reg, "test-interleave", bucket, "error")).To(Equal(0.0))
		}
	})

	DescribeTable(
		"records status and rate-limit signals",
		func(status int, header map[string]string, path, bucket, credential string,
			wantCallsSuccess, wantCallsError float64, wantClass string) {
			srv := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					for key, value := range header {
						w.Header().Set(key, value)
					}
					w.WriteHeader(status)
					_, _ = w.Write([]byte(`{}`))
				}),
			)
			DeferCleanup(srv.Close)

			reg := prometheus.NewRegistry()
			apiMetrics := pkg.NewGitHubAPIMetrics(reg, credential, "test-cluster")
			httpClient := srv.Client()
			pkg.NewGitHubClient(httpClient, srv.URL+"/", apiMetrics)

			resp, err := getNoRetry(httpClient, srv.URL+path)
			Expect(err).NotTo(HaveOccurred())
			Expect(resp.Body.Close()).To(Succeed())

			Expect(callsValue(reg, credential, bucket, "success")).To(Equal(wantCallsSuccess))
			Expect(callsValue(reg, credential, bucket, "error")).To(Equal(wantCallsError))
			for _, class := range []string{"primary", "secondary", "unclassified"} {
				want := float64(0)
				if class == wantClass {
					want = 1
				}
				Expect(rateLimitedValue(reg, credential, bucket, class)).To(Equal(want))
			}
		},
		Entry(
			"429 on core path",
			http.StatusTooManyRequests,
			nil,
			"/repos/o/r/pulls",
			"core",
			"test-429",
			0.0,
			1.0,
			"unclassified",
		),
		Entry(
			"403 with exhausted quota on core path",
			http.StatusForbidden,
			map[string]string{
				"X-RateLimit-Remaining": "0",
			},
			"/repos/o/r/pulls",
			"core",
			"test-403-rem",
			0.0,
			1.0,
			"primary",
		),
		Entry(
			"403 with retry-after on search path",
			http.StatusForbidden,
			map[string]string{
				"Retry-After": "60",
			},
			"/search/issues",
			"search",
			"test-403-ra",
			0.0,
			1.0,
			"secondary",
		),
		Entry(
			"403 with remaining quota is not rate limited",
			http.StatusForbidden,
			map[string]string{
				"X-RateLimit-Remaining": "4999",
			},
			"/repos/o/r/pulls",
			"core",
			"test-403-ok",
			0.0,
			1.0,
			"",
		),
		Entry(
			"404 is an error, not rate limited",
			http.StatusNotFound,
			nil,
			"/repos/o/r/pulls",
			"core",
			"test-404",
			0.0,
			1.0,
			"",
		),
		Entry(
			"200 is success",
			http.StatusOK,
			nil,
			"/repos/o/r/pulls",
			"core",
			"test-200",
			1.0,
			0.0,
			"",
		),
	)

	It("counts a transport error as an error in the search bucket", func() {
		reg := prometheus.NewRegistry()
		apiMetrics := pkg.NewGitHubAPIMetrics(reg, "test-err", "test-cluster")
		httpClient := &http.Client{Transport: errorRoundTripper{}}
		pkg.NewGitHubClient(httpClient, "https://api.github.com/", apiMetrics)

		_, err := httpClient.Get("https://api.github.com/search/issues")
		Expect(err).To(HaveOccurred())

		Expect(callsValue(reg, "test-err", "search", "error")).To(Equal(1.0))
		Expect(callsValue(reg, "test-err", "search", "success")).To(Equal(0.0))
		Expect(rateLimitedValue(reg, "test-err", "search", "unclassified")).To(Equal(0.0))
	})

	It("leaves the response body readable for the caller after classifying", func() {
		const body = `{"message":"API rate limit exceeded"}`
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(body))
		}))
		DeferCleanup(srv.Close)

		reg := prometheus.NewRegistry()
		apiMetrics := pkg.NewGitHubAPIMetrics(reg, "test-body-readable", "test-cluster")
		httpClient := srv.Client()
		pkg.NewGitHubClient(httpClient, srv.URL+"/", apiMetrics)

		resp, err := getNoRetry(httpClient, srv.URL+"/repos/o/r/pulls")
		Expect(err).NotTo(HaveOccurred())
		read, readErr := io.ReadAll(resp.Body)
		Expect(readErr).NotTo(HaveOccurred())
		Expect(string(read)).To(Equal(body))
		Expect(resp.Body.Close()).To(Succeed())

		Expect(
			rateLimitedValue(reg, "test-body-readable", "core", "primary"),
		).To(Equal(1.0))
	})

	It("counts a core request through the production client constructor", func() {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`[]`))
		}))
		DeferCleanup(srv.Close)

		reg := prometheus.NewRegistry()
		apiMetrics := pkg.NewGitHubAPIMetrics(reg, "test-prod", "test-cluster")
		client := pkg.NewGitHubClient(srv.Client(), srv.URL+"/", apiMetrics)

		_, err := client.HasOpenUpdatePR(context.Background(), pkg.Repo{Owner: "o", Name: "r"})
		Expect(err).NotTo(HaveOccurred())

		Expect(callsValue(reg, "test-prod", "core", "success")).To(Equal(1.0))
		Expect(callsValue(reg, "test-prod", "search", "success")).To(Equal(0.0))
	})
})
