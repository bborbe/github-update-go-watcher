// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package pkg

import (
	"context"
	"net/http"
	"strings"

	"github.com/bborbe/errors"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
)

// GitHubAPICounterValue is one github_api_* counter value read back from the
// pushgateway. Outcome is set for github_api_calls_total, Class for
// github_api_rate_limited_total.
type GitHubAPICounterValue struct {
	Bucket  string
	Outcome string
	Class   string
	Value   float64
}

// GitHubAPIPreviousCounters holds the values the previous run already pushed
// under the same pushgateway group.
type GitHubAPIPreviousCounters struct {
	Calls       []GitHubAPICounterValue
	RateLimited []GitHubAPICounterValue
}

// ReadPreviousGitHubAPICounters reads the pushgateway's /metrics and returns
// the github_api_* counter values stored under the group pushed as jobName.
//
// The pushgateway REPLACES a group's series on every push, so a run-once
// process that pushes only its own run total leaves the series flat across
// runs and increase() reads near zero. Adding these previous values to the
// current run's counters before the push makes the pushed value cumulative
// across runs.
func ReadPreviousGitHubAPICounters(
	ctx context.Context,
	client *http.Client,
	pushgatewayURL string,
	jobName string,
) (*GitHubAPIPreviousCounters, error) {
	if client == nil {
		client = http.DefaultClient
	}
	url := strings.TrimRight(pushgatewayURL, "/") + "/metrics"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "create pushgateway metrics request %s", url)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "get pushgateway metrics %s", url)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.Errorf(
			ctx,
			"pushgateway metrics %s returned status %d",
			url,
			resp.StatusCode,
		)
	}
	parser := expfmt.NewTextParser(model.UTF8Validation)
	families, err := parser.TextToMetricFamilies(resp.Body)
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "parse pushgateway metrics %s", url)
	}
	previous := &GitHubAPIPreviousCounters{}
	for name, family := range families {
		if name != "github_api_calls_total" && name != "github_api_rate_limited_total" {
			continue
		}
		for _, metric := range family.GetMetric() {
			labels := map[string]string{}
			for _, label := range metric.GetLabel() {
				labels[label.GetName()] = label.GetValue()
			}
			if labels["job"] != jobName {
				continue
			}
			value := metric.GetCounter().GetValue()
			switch name {
			case "github_api_calls_total":
				previous.Calls = append(previous.Calls, GitHubAPICounterValue{
					Bucket:  labels["bucket"],
					Outcome: labels["outcome"],
					Value:   value,
				})
			case "github_api_rate_limited_total":
				previous.RateLimited = append(previous.RateLimited, GitHubAPICounterValue{
					Bucket: labels["bucket"],
					Class:  labels["class"],
					Value:  value,
				})
			}
		}
	}
	return previous, nil
}

// AddPrevious adds the previously pushed values onto m, so the next push
// carries the cumulative total.
func (p *GitHubAPIPreviousCounters) AddPrevious(m GitHubAPIMetrics) {
	if p == nil || m == nil {
		return
	}
	for _, v := range p.Calls {
		m.AddGitHubAPICalls(v.Bucket, v.Outcome, v.Value)
	}
	for _, v := range p.RateLimited {
		m.AddGitHubAPIRateLimited(v.Bucket, v.Class, v.Value)
	}
}

// AccumulatePreviousGitHubAPICounters reads the values the previous run pushed
// under jobName and adds them to m. A read failure is returned so the caller
// can log it and still push this run's own values.
func AccumulatePreviousGitHubAPICounters(
	ctx context.Context,
	client *http.Client,
	pushgatewayURL string,
	jobName string,
	m GitHubAPIMetrics,
) error {
	previous, err := ReadPreviousGitHubAPICounters(ctx, client, pushgatewayURL, jobName)
	if err != nil {
		return err
	}
	previous.AddPrevious(m)
	return nil
}
