// Copyright (c) 2025 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package pkg

import (
	"context"
	stderrors "errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/bborbe/errors"
	libhttp "github.com/bborbe/http"
	"github.com/golang/glog"
	gogithub "github.com/google/go-github/v84/github"

	"github.com/bborbe/github-update-go-watcher/pkg/filter"
)

// ErrRateLimited is returned when the GitHub API responds with a primary or
// abuse rate-limit error. Callers abort the whole cycle on this sentinel
// (poll_cycle_total{result="rate_limited"}) rather than retrying in a loop.
var ErrRateLimited = stderrors.New("github rate limited")

// maxContentBytes caps every file this client decodes. The contents of
// go.mod and .maintainer.yaml in any observed repo are attacker-controlled,
// so the API-reported Size is checked BEFORE decoding.
const maxContentBytes = 1024 * 1024

// maxListPages bounds repo-list pagination so a self-referential or
// misbehaving `next` link cannot loop the cycle forever.
const maxListPages = 100

// updateBranchPrefix is the single source of the head-branch prefix the
// github-update-go-agent opens for update tasks. Both the open-PR in-flight
// gate (HasOpenUpdatePR) and the merged-PR completion pass (GetMergedUpdatePR)
// build branches from it. Kept in sync with the agent's branchPrefix.
const updateBranchPrefix = "fix/update-go-"

// githubAPIInflightBound caps how many GitHub API requests this client keeps in
// flight at once. GitHub's secondary rate limit is a concurrency heuristic, so
// bounding in-flight requests keeps a burst of retries from making a secondary
// limit worse.
const githubAPIInflightBound = 4

//counterfeiter:generate -o ../mocks/github_client.go --fake-name GitHubClient . GitHubClient

// GitHubClient is the read-only upstream surface for the Go-update watcher.
// Nothing in this interface writes to an observed repository.
type GitHubClient interface {
	// ListRepos returns the non-archived repositories under owner that the
	// authenticated GitHub App installation can access — public AND private.
	// Forks are included: a fork carrying its own goUpdate.autoUpdate flag has
	// given its own consent (spec Non-goal: forks are not gated separately).
	// Enumeration goes through GET /installation/repositories (Apps.ListRepos),
	// NOT GET /users/{u}/repos, because the latter silently omits private repos
	// under an installation token. Pagination is internal and capped at
	// maxListPages; the returned slice is the full set.
	ListRepos(ctx context.Context, owner string) ([]Repo, error)

	// GetHeadSHA returns the full HEAD SHA of repo's default branch.
	GetHeadSHA(ctx context.Context, repo Repo) (string, error)

	// GetGoMod returns the raw bytes of go.mod at HEAD of repo's default
	// branch. Returns (nil, nil) when the file does not exist (HTTP 404) —
	// the caller maps a nil slice to skip reason "no_gomod". Returns
	// (nil, ErrRateLimited) on rate limiting. Every other failure (network,
	// 5xx, oversize, base64 decode) returns a wrapped error and drops the repo.
	GetGoMod(ctx context.Context, repo Repo) ([]byte, error)

	// GetFile returns the raw bytes of path at HEAD of repo's default branch.
	// Returns (nil, nil) when the file does not exist (HTTP 404) — an absent
	// ignore surface is empty, not an error. Returns (nil, ErrRateLimited) on
	// primary or abuse rate limiting. Every other failure (network, 5xx,
	// oversize, base64 decode) returns a wrapped error and drops the repo.
	GetFile(ctx context.Context, repo Repo, path string) ([]byte, error)

	// GetMaintainerConfig returns the parsed consent verdict from
	// `.maintainer.yaml` at HEAD of repo's default branch (spec 002 Desired
	// Behavior 1). This file is the repo owner's consent record.
	//
	//   - (filter.GrantedConsent, nil) — autoUpdate is explicitly boolean true.
	//   - (filter.RefusedConsent, nil) — autoUpdate is explicitly boolean false.
	//   - (filter.UndecidedConsent, nil) — the file is absent (HTTP 404), the
	//     goUpdate section is absent, the autoUpdate key is absent, or the key
	//     holds any non-boolean value.
	//   - (filter.Consent(""), ErrRateLimited) on primary or abuse rate
	//     limiting.
	//   - (filter.Consent(""), wrapped error) on every other failure including
	//     5xx, oversize files, base64 decode failures, and YAML parse
	//     failures.
	//
	// Malformed YAML MUST NOT be silently treated as UndecidedConsent — it is
	// an error so the repo is dropped from the cycle rather than recorded as a
	// consent verdict.
	GetMaintainerConfig(ctx context.Context, repo Repo) (filter.Consent, error)

	// GetMergedUpdatePR reports whether repo has a merged pull request whose
	// head branch is the update branch for headSHA (fix/update-go-<sha[:7]> —
	// the deterministic branch the github-update-go-agent opens from the task
	// filed at that HEAD). A merged PR on that branch is the shipped signal for
	// the update task: the watcher publishes a complete-task command so the
	// vault task auto-completes without a manual close-sweep.
	//
	//   - (true, nil) — a merged PR with that head branch exists.
	//   - (false, nil) — no such PR, or none merged yet.
	//   - (false, ErrRateLimited) on primary or abuse rate limiting.
	//   - (false, wrapped error) on every other failure.
	GetMergedUpdatePR(ctx context.Context, repo Repo, headSHA string) (bool, error)

	// HasOpenUpdatePR reports whether repo has an open pull request whose head
	// branch carries the update prefix (fix/update-go-*). An open update PR is the
	// in-flight signal for the update task: while one is open the watcher must not
	// emit another create-task command for the repo, no matter how far head_sha has
	// moved (spec 003). Open PRs are listed state=open and the prefix match is
	// client-side.
	//
	//   - (true, nil) — at least one open PR with a fix/update-go-* head branch.
	//   - (false, nil) — no such open PR.
	//   - (false, ErrRateLimited) on primary or abuse rate limiting.
	//   - (false, wrapped error) on every other failure.
	HasOpenUpdatePR(ctx context.Context, repo Repo) (bool, error)
}

// NewGitHubClient returns the production GitHubClient backed by the given
// HTTP client (authenticated via GitHub App installation token).
//
// The client's transport is wrapped so every non-2xx GitHub API response emits
// one structured log line (see non2xx_log.go), which is what makes primary
// quota exhaustion distinguishable from secondary rate limiting in pod logs.
// It also retries rate-limited responses with the delay the server asks for
// and bounds how many requests are in flight at once. Every round trip is
// counted into the per-caller github_api_* counters when apiMetrics is
// non-nil, with the bucket derived from the request path.
//
// apiBaseURL, when non-empty, points the go-github client at a different API
// root (a test server or a GitHub Enterprise host). An unparsable value logs a
// warning and keeps the default.
func NewGitHubClient(
	httpClient *http.Client,
	apiBaseURL string,
	apiMetrics GitHubAPIMetrics,
) GitHubClient {
	return newGitHubClient(httpClient, apiBaseURL, logNon2xxV2, apiMetrics)
}

// newGitHubClient builds the production client with an injectable non-2xx log
// sink, so a test can assert the logging wrapper survives a re-wrap.
func newGitHubClient(
	httpClient *http.Client,
	apiBaseURL string,
	log func(string),
	apiMetrics GitHubAPIMetrics,
) GitHubClient {
	inner := httpClient.Transport
	if inner == nil {
		inner = http.DefaultTransport
	}
	limit := libhttp.NewRoundTripperLimitConcurrency(inner, githubAPIInflightBound, nil)
	capture := &non2xxLoggingTransport{
		inner: limit,
		log:   log,
	}
	counted := &githubAPIMetricsTransport{
		inner:   capture,
		metrics: apiMetrics,
	}
	httpClient.Transport = libhttp.NewRoundTripperRetryWithBackoff(
		counted,
		libhttp.RetryBackoffOptions{RetryHosts: retryHostsFor(apiBaseURL)},
	)
	client := gogithub.NewClient(httpClient)
	applyAPIBaseURL(client, apiBaseURL)
	return &githubClient{client: client}
}

// githubAPIMetricsTransport counts every round trip into the per-caller
// github_api_calls_total / github_api_rate_limited_total counters, with the
// bucket derived from the request path. A nil metrics disables recording.
type githubAPIMetricsTransport struct {
	inner   http.RoundTripper
	metrics GitHubAPIMetrics
}

// RoundTrip delegates to the inner transport and records the call before
// returning, so a transport error is counted too.
func (t *githubAPIMetricsTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.inner.RoundTrip(req)
	t.record(req, resp, err)
	return resp, err
}

func (t *githubAPIMetricsTransport) record(
	req *http.Request,
	resp *http.Response,
	err error,
) {
	if t.metrics == nil {
		return
	}
	bucket := GitHubAPIBucket(req)
	if err != nil || resp == nil {
		t.metrics.IncGitHubAPICall(bucket, githubAPIOutcomeError)
		return
	}
	outcome := githubAPIOutcomeSuccess
	if resp.StatusCode >= http.StatusBadRequest {
		outcome = githubAPIOutcomeError
	}
	t.metrics.IncGitHubAPICall(bucket, outcome)
	if isGitHubRateLimitedResponse(resp) {
		t.metrics.IncGitHubAPIRateLimited(bucket, githubAPIClassUnclassified)
	}
}

// isGitHubRateLimitedResponse reports whether the response is a GitHub rate
// limit rejection: 429, or 403 carrying the quota-exhausted or retry-after
// signal. It reads headers only.
func isGitHubRateLimitedResponse(resp *http.Response) bool {
	if resp.StatusCode == http.StatusTooManyRequests {
		return true
	}
	if resp.StatusCode != http.StatusForbidden {
		return false
	}
	return resp.Header.Get("X-RateLimit-Remaining") == "0" ||
		resp.Header.Get("Retry-After") != ""
}

// retryHostsFor returns the host whose rate-limit responses are retried. A nil
// result lets the library fall back to its api.github.com default.
func retryHostsFor(apiBaseURL string) []string {
	if apiBaseURL == "" {
		return nil
	}
	u, err := url.Parse(apiBaseURL)
	if err != nil || u.Hostname() == "" {
		return nil
	}
	return []string{u.Hostname()}
}

// applyAPIBaseURL points client at apiBaseURL, adding the trailing slash
// go-github requires on a base URL. An unparsable value logs a warning and
// leaves the default in place.
func applyAPIBaseURL(client *gogithub.Client, apiBaseURL string) {
	if apiBaseURL == "" {
		return
	}
	u, err := url.Parse(apiBaseURL)
	if err != nil {
		glog.Warningf("invalid api-base-url %q, keeping default: %v", apiBaseURL, err)
		return
	}
	if !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
	}
	client.BaseURL = u
}

type githubClient struct {
	client *gogithub.Client
}

// isRateLimitError reports whether err is a GitHub rate-limit signal
// (primary or secondary/abuse).
func isRateLimitError(err error) bool {
	var rl *gogithub.RateLimitError
	var arl *gogithub.AbuseRateLimitError
	return stderrors.As(err, &rl) || stderrors.As(err, &arl)
}

// isNotFound reports whether err is a GitHub 404 response.
func isNotFound(err error) bool {
	var ghErr *gogithub.ErrorResponse
	return stderrors.As(err, &ghErr) && ghErr.Response != nil &&
		ghErr.Response.StatusCode == http.StatusNotFound
}

// wrapRateLimitErr maps rate-limit responses onto ErrRateLimited and wraps
// everything else with context.
func (c *githubClient) wrapRateLimitErr(
	ctx context.Context,
	err error,
	msg string,
	args ...interface{},
) error {
	if isRateLimitError(err) {
		return ErrRateLimited
	}
	return errors.Wrapf(ctx, err, msg, args...)
}

// mapGitHubRepos maps GitHub repository objects to our Repo type, dropping
// entries that are archived, owned by another login, or have no name.
func mapGitHubRepos(repos []*gogithub.Repository, owner string) []Repo {
	result := make([]Repo, 0, len(repos))
	for _, repo := range repos {
		if repo.GetArchived() {
			continue
		}
		if repo.GetOwner().GetLogin() != owner {
			continue
		}
		if repo.GetName() == "" {
			continue
		}
		result = append(result, Repo{
			Owner:         repo.GetOwner().GetLogin(),
			Name:          repo.GetName(),
			DefaultBranch: repo.GetDefaultBranch(),
		})
	}
	return result
}

// ListRepos implements GitHubClient.
func (c *githubClient) ListRepos(ctx context.Context, owner string) ([]Repo, error) {
	opts := &gogithub.ListOptions{PerPage: 100, Page: 1}
	var (
		repos   []Repo
		total   int
		private int
		page    int
	)
	for {
		select {
		case <-ctx.Done():
			return nil, errors.Wrap(ctx, ctx.Err(), "context cancelled during ListRepos")
		default:
		}

		page++
		result, resp, err := c.client.Apps.ListRepos(ctx, opts)
		if err != nil {
			return nil, c.wrapRateLimitErr(
				ctx, err, "list installation repos for %s page=%d", owner, opts.Page,
			)
		}

		for _, r := range result.Repositories {
			total++
			if r.GetPrivate() {
				private++
			}
		}

		repos = append(repos, mapGitHubRepos(result.Repositories, owner)...)

		if resp == nil || resp.NextPage == 0 {
			break
		}
		if page >= maxListPages {
			return nil, errors.Errorf(
				ctx, "list installation repos for %s exceeded %d pages", owner, maxListPages,
			)
		}
		opts.Page = resp.NextPage
	}

	glog.V(2).Infof(
		"github-update-go-watcher listed installation repos owner=%s total=%d private=%d in_scope=%d",
		owner,
		total,
		private,
		len(repos),
	)
	return repos, nil
}

// GetHeadSHA implements GitHubClient.
func (c *githubClient) GetHeadSHA(ctx context.Context, repo Repo) (string, error) {
	if repo.DefaultBranch == "" {
		return "", errors.Errorf(
			ctx,
			"repo %s has empty DefaultBranch — cannot fetch HEAD SHA",
			repo.String(),
		)
	}
	branch, _, err := c.client.Repositories.GetBranch(
		ctx, repo.Owner, repo.Name, repo.DefaultBranch, 1,
	)
	if err != nil {
		return "", c.wrapRateLimitErr(
			ctx, err, "get branch %s@%s", repo.String(), repo.DefaultBranch,
		)
	}
	return branch.GetCommit().GetSHA(), nil
}

// GetGoMod implements GitHubClient.
func (c *githubClient) GetGoMod(ctx context.Context, repo Repo) ([]byte, error) {
	opts := &gogithub.RepositoryContentGetOptions{Ref: repo.DefaultBranch}
	fileContent, _, _, err := c.client.Repositories.GetContents(
		ctx, repo.Owner, repo.Name, "go.mod", opts,
	)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		if isRateLimitError(err) {
			return nil, ErrRateLimited
		}
		return nil, errors.Wrapf(
			ctx, err, "get go.mod %s ref=%s", repo.String(), repo.DefaultBranch,
		)
	}
	if fileContent == nil {
		return nil, nil
	}
	if fileContent.GetSize() > maxContentBytes {
		return nil, errors.Errorf(
			ctx, "go.mod %s too large: %d bytes (max %d)",
			repo.String(), fileContent.GetSize(), maxContentBytes,
		)
	}
	decoded, err := fileContent.GetContent()
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "decode go.mod %s", repo.String())
	}
	if len(decoded) > maxContentBytes {
		return nil, errors.Errorf(
			ctx, "go.mod %s decoded too large: %d bytes (max %d)",
			repo.String(), len(decoded), maxContentBytes,
		)
	}
	return []byte(decoded), nil
}

// GetFile implements GitHubClient.
func (c *githubClient) GetFile(ctx context.Context, repo Repo, path string) ([]byte, error) {
	opts := &gogithub.RepositoryContentGetOptions{Ref: repo.DefaultBranch}
	fileContent, _, _, err := c.client.Repositories.GetContents(
		ctx, repo.Owner, repo.Name, path, opts,
	)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		if isRateLimitError(err) {
			return nil, ErrRateLimited
		}
		return nil, errors.Wrapf(
			ctx, err, "get %s %s ref=%s", path, repo.String(), repo.DefaultBranch,
		)
	}
	if fileContent == nil {
		return nil, nil
	}
	if fileContent.GetSize() > maxContentBytes {
		return nil, errors.Errorf(
			ctx, "%s %s too large: %d bytes (max %d)",
			path, repo.String(), fileContent.GetSize(), maxContentBytes,
		)
	}
	decoded, err := fileContent.GetContent()
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "decode %s %s", path, repo.String())
	}
	if len(decoded) > maxContentBytes {
		return nil, errors.Errorf(
			ctx, "%s %s decoded too large: %d bytes (max %d)",
			path, repo.String(), len(decoded), maxContentBytes,
		)
	}
	return []byte(decoded), nil
}

// GetMaintainerConfig implements GitHubClient.
func (c *githubClient) GetMaintainerConfig(
	ctx context.Context,
	repo Repo,
) (filter.Consent, error) {
	opts := &gogithub.RepositoryContentGetOptions{Ref: repo.DefaultBranch}
	fileContent, _, _, err := c.client.Repositories.GetContents(
		ctx, repo.Owner, repo.Name, ".maintainer.yaml", opts,
	)
	if err != nil {
		if isNotFound(err) {
			return filter.UndecidedConsent, nil
		}
		if isRateLimitError(err) {
			return filter.Consent(""), ErrRateLimited
		}
		return filter.Consent(""), errors.Wrapf(
			ctx, err, "get .maintainer.yaml %s ref=%s", repo.String(), repo.DefaultBranch,
		)
	}
	if fileContent == nil {
		return filter.UndecidedConsent, nil
	}
	if fileContent.GetSize() > maxContentBytes {
		return filter.Consent(""), errors.Errorf(
			ctx, ".maintainer.yaml %s too large: %d bytes (max %d)",
			repo.String(), fileContent.GetSize(), maxContentBytes,
		)
	}
	decoded, err := fileContent.GetContent()
	if err != nil {
		return filter.Consent(""), errors.Wrapf(
			ctx, err, "decode .maintainer.yaml %s", repo.String(),
		)
	}
	if len(decoded) > maxContentBytes {
		return filter.Consent(""), errors.Errorf(
			ctx, ".maintainer.yaml %s decoded too large: %d bytes (max %d)",
			repo.String(), len(decoded), maxContentBytes,
		)
	}
	consent, err := filter.ParseConsent(ctx, []byte(decoded))
	if err != nil {
		return filter.Consent(""), errors.Wrapf(
			ctx, err, "parse .maintainer.yaml %s", repo.String(),
		)
	}
	return consent, nil
}

// GetMergedUpdatePR implements GitHubClient. It lists pull requests whose head
// branch is the update branch for headSHA (fix/update-go-<sha[:7]>, the exact
// branch the github-update-go-agent opens from the task filed at that HEAD)
// and reports whether any is merged. The list is state=all so a merged PR is
// found even though the default filter would only return open ones.
func (c *githubClient) GetMergedUpdatePR(
	ctx context.Context,
	repo Repo,
	headSHA string,
) (bool, error) {
	opts := &gogithub.PullRequestListOptions{
		State: "all",
		Head:  repo.Owner + ":" + updateBranchName(headSHA),
		ListOptions: gogithub.ListOptions{
			PerPage: 100,
		},
	}
	prs, _, err := c.client.PullRequests.List(ctx, repo.Owner, repo.Name, opts)
	if err != nil {
		if isRateLimitError(err) {
			return false, ErrRateLimited
		}
		glog.Warningf(
			"list pull requests %s head=%s failed: %v",
			repo.String(),
			updateBranchName(headSHA),
			err,
		)
		return false, errors.Wrapf(
			ctx, err, "list pull requests %s head=%s", repo.String(), updateBranchName(headSHA),
		)
	}
	for _, pr := range prs {
		select {
		case <-ctx.Done():
			return false, errors.Wrap(
				ctx, ctx.Err(), "context cancelled during GetMergedUpdatePR",
			)
		default:
		}
		if pr.MergedAt != nil {
			return true, nil
		}
	}
	return false, nil
}

// HasOpenUpdatePR implements GitHubClient. It lists pull requests whose head
// branch carries the update prefix (fix/update-go-*) and reports whether any
// is open. The list is state=open — the in-flight signal for the update task.
func (c *githubClient) HasOpenUpdatePR(ctx context.Context, repo Repo) (bool, error) {
	opts := &gogithub.PullRequestListOptions{
		State: "open",
		ListOptions: gogithub.ListOptions{
			PerPage: 100,
		},
	}
	prs, _, err := c.client.PullRequests.List(ctx, repo.Owner, repo.Name, opts)
	if err != nil {
		if isRateLimitError(err) {
			return false, ErrRateLimited
		}
		glog.Warningf(
			"list pull requests %s state=open failed: %v",
			repo.String(),
			err,
		)
		return false, errors.Wrapf(
			ctx, err, "list open pull requests %s", repo.String(),
		)
	}
	for _, pr := range prs {
		select {
		case <-ctx.Done():
			return false, errors.Wrap(
				ctx, ctx.Err(), "context cancelled during HasOpenUpdatePR",
			)
		default:
		}
		if strings.HasPrefix(pr.GetHead().GetRef(), updateBranchPrefix) {
			return true, nil
		}
	}
	return false, nil
}

// updateBranchName returns the deterministic head branch the
// github-update-go-agent opens for a task filed at headSHA:
// updateBranchPrefix + "<sha[:7]>". Kept in sync with the agent's branchPrefix +
// ref[:7] (ref = the task's pinned filing SHA = the watcher's emit-time HEAD).
func updateBranchName(headSHA string) string {
	short := headSHA
	if len(short) > 7 {
		short = short[:7]
	}
	return updateBranchPrefix + short
}
