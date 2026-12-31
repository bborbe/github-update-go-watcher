// Copyright (c) 2025 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/bborbe/cqrs/base"
	"github.com/bborbe/errors"
	libhttp "github.com/bborbe/http"
	"github.com/bborbe/kafka"
	"github.com/bborbe/maintainer/repoallowlist"
	libmetrics "github.com/bborbe/metrics"
	"github.com/bborbe/run"
	libsentry "github.com/bborbe/sentry"
	"github.com/bborbe/service"
	libtime "github.com/bborbe/time"
	"github.com/getsentry/sentry-go"
	"github.com/golang/glog"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/push"

	"github.com/bborbe/github-update-go-watcher/pkg"
	"github.com/bborbe/github-update-go-watcher/pkg/auth"
	"github.com/bborbe/github-update-go-watcher/pkg/factory"
	"github.com/bborbe/github-update-go-watcher/pkg/filter"
)

const serviceName = "github-update-go-watcher"

func main() {
	app := &application{}
	os.Exit(service.Main(context.Background(), app, &app.SentryDSN, &app.SentryProxy))
}

type application struct {
	SentryDSN   string `required:"false" arg:"sentry-dsn"   env:"SENTRY_DSN"   usage:"SentryDSN"    display:"length"`
	SentryProxy string `required:"false" arg:"sentry-proxy" env:"SENTRY_PROXY" usage:"Sentry Proxy"`

	Listen        string `required:"false" arg:"listen"         env:"LISTEN"         usage:"HTTP listen address"                                                                                            default:":9090"`
	Stage         string `required:"true"  arg:"stage"          env:"STAGE"          usage:"Deployment stage (dev|prod), stamped on every emitted task"`
	UpdateScope   string `required:"false" arg:"update-scope"   env:"UPDATE_SCOPE"   usage:"Fleet-wide update scope stamped on every emitted task (golang|deps); empty = both"`
	TargetVault   string `required:"true"  arg:"target-vault"   env:"TARGET_VAULT"   usage:"Vault slug stamped on every emitted task; the controller refuses an empty target_vault instead of falling back"`
	Owner         string `required:"true"  arg:"owner"          env:"OWNER"          usage:"GitHub owner / org to scan (e.g. bborbe)"`
	RepoAllowlist string `required:"false" arg:"repo-allowlist" env:"REPO_ALLOWLIST" usage:"Comma-separated host-qualified repo allowlist (host/owner/repo); empty = allow-all within OWNER"`
	PollInterval  string `required:"false" arg:"poll-interval"  env:"POLL_INTERVAL"  usage:"Poll interval (Go duration)"                                                                                    default:"10m"`
	RunOnce       bool   `required:"true"  arg:"run-once"       env:"RUN_ONCE"       usage:"run one poll cycle, then exit"                                                                                  default:"false"`
	CursorPath    string `required:"false" arg:"cursor-path"    env:"CURSOR_PATH"    usage:"Persisted-memory path (mount a PVC)"                                                                            default:"/data/cursor.json"`
	KafkaBrokers  string `required:"true"  arg:"kafka-brokers"  env:"KAFKA_BROKERS"  usage:"Comma separated list of Kafka brokers"`

	Cluster        string `required:"false" arg:"cluster"         env:"CLUSTER"         usage:"Cluster name stamped on the github_api_* counters' cluster label"           default:"nuke"`
	PushgatewayURL string `required:"false" arg:"pushgateway-url" env:"PUSHGATEWAY_URL" usage:"Prometheus PushGateway URL the run-once Job pushes its registry to at exit" default:"http://pushgateway:9090"`

	TopicPrefix base.TopicPrefix `required:"false" arg:"topic-prefix" env:"TOPIC_PREFIX" usage:"Kafka topic prefix for CQRS topic construction"`

	AppID          int64  `required:"false" arg:"app-id"          env:"APP_ID"              usage:"GitHub App ID"`
	InstallationID int64  `required:"false" arg:"installation-id" env:"INSTALLATION_ID"     usage:"GitHub App Installation ID"`
	PEMKey         string `required:"false" arg:"pem-key"         env:"PEM_KEY"             usage:"GitHub App PEM key (populated from a k8s Secret)"         display:"length"`
	APIBaseURL     string `required:"false" arg:"api-base-url"    env:"GITHUB_API_BASE_URL" usage:"GitHub API base URL (defaults to https://api.github.com)"`

	BuildGitVersion string            `required:"false" arg:"build-git-version" env:"BUILD_GIT_VERSION" usage:"Build Git version"         default:"dev"`
	BuildGitCommit  string            `required:"false" arg:"build-git-commit"  env:"BUILD_GIT_COMMIT"  usage:"Build Git commit hash"     default:"none"`
	BuildDate       *libtime.DateTime `required:"false" arg:"build-date"        env:"BUILD_DATE"        usage:"Build timestamp (RFC3339)"`

	TriggerHandler   http.Handler
	githubAPIMetrics pkg.GitHubAPIMetrics
}

func (a *application) Run(ctx context.Context, sentryClient libsentry.Client) error {
	libmetrics.NewBuildInfoMetrics().SetBuildInfo(a.BuildGitVersion, a.BuildGitCommit, a.BuildDate)

	pollInterval, err := time.ParseDuration(a.PollInterval)
	if err != nil {
		return errors.Wrapf(ctx, err, "parse poll interval %q", a.PollInterval)
	}

	allowlist := filter.ParseRepoAllowlist(a.RepoAllowlist)
	if err := repoallowlist.Validate(ctx, allowlist); err != nil {
		return errors.Wrapf(ctx, err, "validate repo allowlist")
	}
	if len(allowlist) == 0 {
		glog.V(2).Infof("repo-allowlist empty: allow-all within owner=%s", a.Owner)
	} else {
		glog.V(2).Infof("repo-allowlist count=%d", len(allowlist))
	}

	httpClient, err := a.resolveGitHubClient(ctx)
	if err != nil {
		return errors.Wrapf(ctx, err, "resolve GitHub client")
	}
	defer httpClient.CloseIdleConnections()

	syncProducer, err := kafka.NewSyncProducerWithName(
		ctx,
		kafka.ParseBrokersFromString(a.KafkaBrokers),
		serviceName,
	)
	if err != nil {
		return errors.Wrapf(ctx, err, "create kafka sync producer")
	}
	defer func() {
		if cerr := syncProducer.Close(); cerr != nil {
			glog.Warningf("close kafka sync producer: %v", cerr)
		}
	}()

	metrics := pkg.NewMetrics(nil)
	sender := factory.CreateKafkaSender(syncProducer, a.TopicPrefix, a.TargetVault)
	completeSender := factory.CreateKafkaCompleteSender(syncProducer, a.TopicPrefix, a.TargetVault)
	currentDateTime := libtime.NewCurrentDateTime()
	// In-process kv DB: the offset store and the terminal-claims store. A
	// restart replays the event topic from its oldest offset, which is safe (the
	// emitted task identifier is a deterministic UUID5) and useful (the replay
	// rebuilds the non-progressing set from history).
	saramaClientProvider := kafka.NewSaramaClientProviderNew(
		kafka.ParseBrokersFromString(a.KafkaBrokers),
	)
	db := pkg.NewMemDB()
	terminalClaims := pkg.NewTerminalClaims(db)
	a.githubAPIMetrics = pkg.NewGitHubAPIMetrics(nil, strconv.FormatInt(a.AppID, 10), a.Cluster)
	w := factory.CreateWatcher(
		httpClient,
		factory.CreateGoDevHTTPClient(),
		sender,
		completeSender,
		metrics,
		a.CursorPath,
		a.Owner,
		a.Stage,
		a.UpdateScope,
		allowlist,
		factory.CreateStaticFilters(allowlist),
		currentDateTime,
		terminalClaims,
		a.APIBaseURL,
		a.githubAPIMetrics,
	)
	gate := pkg.NewCycleGate()
	a.TriggerHandler = factory.CreateTriggerHandler(ctx, w, gate, currentDateTime)
	glog.V(2).Infof(
		"github-update-go-watcher starting stage=%s owner=%s interval=%s cursor=%s listen=%s",
		a.Stage, a.Owner, a.PollInterval, a.CursorPath, a.Listen,
	)
	if a.RunOnce {
		return a.runOnce(ctx, sentryClient, w, gate, currentDateTime)
	}

	return service.Run(
		ctx,
		a.pollLoop(w, gate, pollInterval, currentDateTime),
		a.createHTTPServer(sentryClient),
		// Consumes the task lifecycle event stream and records identifiers whose
		// task can no longer progress, so a failed emission stops suppressing its
		// repo. service.Run wraps every func in run.CancelOnFirstFinishWait, which
		// is why this one must never return on a recoverable error.
		pkg.NewTerminalClaimsConsumer(saramaClientProvider, db, a.TopicPrefix, terminalClaims),
	)
}

func (a *application) resolveGitHubClient(ctx context.Context) (*http.Client, error) {
	return auth.ResolveGitHubClient(ctx, auth.Credentials{
		AppID:          a.AppID,
		InstallationID: a.InstallationID,
		PEMKey:         []byte(a.PEMKey),
		BaseURL:        a.APIBaseURL,
	})
}

func (a *application) pollLoop(
	w pkg.Watcher,
	gate pkg.CycleGate,
	interval time.Duration,
	currentDateTime libtime.CurrentDateTimeGetter,
) run.Func {
	poll := func(ctx context.Context) {
		if err := a.pollOnce(w, gate, currentDateTime)(ctx); err != nil {
			glog.Errorf("poll: %v", err)
		}
	}
	return func(ctx context.Context) error {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		poll(ctx)
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ticker.C:
				poll(ctx)
			}
		}
	}
}

// pollOnce runs exactly one poll cycle. It is shared by the interval loop and
// the RUN_ONCE path; unlike the loop's inner poll it returns the cycle's error
// so a Job can fail with it.
func (a *application) pollOnce(
	w pkg.Watcher,
	gate pkg.CycleGate,
	currentDateTime libtime.CurrentDateTimeGetter,
) run.Func {
	return func(ctx context.Context) error {
		if !gate.TryAcquire() {
			glog.Warningf("poll cycle skipped: a cycle is already running")
			return nil
		}
		defer gate.Release()
		glog.V(2).Infof("poll cycle start stage=%s", a.Stage)
		// The real UTC calendar month is passed on every cycle: the month gate
		// makes the first cycle of a month emit and every later cycle in that
		// month a no-op, so no separate monthly trigger is needed.
		month := currentDateTime.Now().Format("2006-01")
		if err := w.Poll(ctx, false, month); err != nil {
			return errors.Wrapf(ctx, err, "poll failed")
		}
		return nil
	}
}

// runOnce runs exactly one poll cycle and returns. service.Run is
// CancelOnFirstFinishWait, so returning tears the HTTP server and consumers
// down and the process exits 0 — the shape a Kubernetes Job needs. A failure is
// reported to Sentry and then returned, so the Job fails with its reason
// recorded rather than only an exit code.
func (a *application) runOnce(
	ctx context.Context,
	sentryClient libsentry.Client,
	w pkg.Watcher,
	gate pkg.CycleGate,
	currentDateTime libtime.CurrentDateTimeGetter,
) error {
	glog.V(2).Infof("run-once enabled => single poll cycle")
	if err := a.pollOnce(w, gate, currentDateTime)(ctx); err != nil {
		sentryClient.CaptureException(
			err,
			&sentry.EventHint{
				Context:           ctx,
				OriginalException: err,
			},
			sentry.NewScope(),
		)
		a.pushMetrics(ctx)
		return err
	}
	a.pushMetrics(ctx)
	return nil
}

// pushMetrics pushes the default registry to the Pushgateway at the end of a
// run-once run. The run-once path never starts the HTTP server, so /metrics
// is never served there; the push is the only export path. A failed push is
// logged and does not change the run's exit status.
//
// The pushgateway replaces the group's series on every push, so the previous
// group's counter values are read back and added to this run's counters first:
// the pushed value is then cumulative across runs and increase() counts each
// run instead of reading a flat series. A failed read-back is logged and the
// run still pushes its own values.
func (a *application) pushMetrics(ctx context.Context) {
	if err := pkg.AccumulatePreviousGitHubAPICounters(
		ctx, nil, a.PushgatewayURL, serviceName, a.githubAPIMetrics,
	); err != nil {
		glog.Warningf("accumulate previous github api counters failed: %v", err)
	}
	pusher := push.New(a.PushgatewayURL, serviceName).
		Gatherer(prometheus.DefaultGatherer)
	if err := pusher.PushContext(ctx); err != nil {
		glog.Warningf("prometheus push failed: %v", err)
		return
	}
	glog.V(2).Infof("prometheus push completed")
}

func (a *application) createHTTPServer(sentryClient libsentry.Client) run.Func {
	return func(ctx context.Context) error {
		router := factory.CreateRouter(ctx, a.TriggerHandler, sentryClient)
		glog.V(2).Infof("http server listening on %s", a.Listen)
		return libhttp.NewServer(a.Listen, router)(ctx)
	}
}
