# Changelog

All notable changes to this project will be documented in this file.

Please choose versions by [Semantic Versioning](http://semver.org/).

* MAJOR version when you make incompatible API changes,
* MINOR version when you add functionality in a backwards-compatible manner, and
* PATCH version when you make backwards-compatible bug fixes.

## Unreleased

- chore: update github.com/bborbe/cqrs to v0.6.22, github.com/bborbe/errors to v1.7.5, github.com/bborbe/http to v1.29.4, github.com/bborbe/kafka to v1.31.1, github.com/bborbe/kv to v1.21.35, github.com/bborbe/log to v1.7.13, github.com/bborbe/maintainer to v0.56.2, github.com/bborbe/metrics to v0.6.19, github.com/bborbe/run to v1.13.4, github.com/bborbe/sentry to v1.11.5, github.com/bborbe/service to v1.12.6, github.com/bborbe/validation to v1.5.16, github.com/bborbe/vault to v0.13.1, github.com/onsi/ginkgo/v2 to v2.41.1, github.com/onsi/gomega to v1.47.7, github.com/prometheus/common to v0.75.0

## v0.18.0

- feat: label `github_api_rate_limited_total` with the rate-limit class returned by the shared `bborbe/http` classifier (`primary`, `secondary` or `unclassified`) instead of hard-coding `unclassified`, reading and restoring the response body so the caller still reads it

## v0.17.2

- fix: accumulate the previously pushed github_api_* counter values before the run-once Pushgateway push, so increase() counts each run instead of reading a flat series

## v0.17.1

- refactor: switch vault domain types from github.com/bborbe/vault-cli/pkg/domain to github.com/bborbe/vault/pkg/domain and bump github.com/bborbe/agent to v0.159.1

## v0.17.0

- feat: add github_api_calls_total and github_api_rate_limited_total per-caller counters with request-derived bucket and Pushgateway push on the run-once path

## v0.16.2

- chore: update go module dependencies

## v0.16.1

- chore: update Go to 1.27.5 and github.com/IBM/sarama to v1.62.0, github.com/bborbe/agent to v0.151.0, github.com/bborbe/collection to v1.21.10, github.com/bborbe/cqrs to v0.6.19, github.com/bborbe/errors to v1.7.2, github.com/bborbe/http to v1.29.0, github.com/bborbe/kafka to v1.30.5, github.com/bborbe/kv to v1.21.32, github.com/bborbe/log to v1.7.11, github.com/bborbe/maintainer to v0.53.0, github.com/bborbe/metrics to v0.6.16, github.com/bborbe/run to v1.13.1, github.com/bborbe/sentry to v1.11.2, github.com/bborbe/service to v1.12.3, github.com/bborbe/time to v1.27.31, github.com/bborbe/validation to v1.5.13, github.com/bborbe/vault-cli to v0.208.0, github.com/onsi/ginkgo/v2 to v2.36.0, github.com/onsi/gomega to v1.45.0

## v0.16.0

- chore: remove the stale-ignore pass from the watcher — the nightly `github-fleet-scan` Job now performs the same OSV stale-ignore classification, so running it on every 10-minute poll cycle duplicated the work. Deletes the pass, the OSV client, the ignore-surface reader, the `PublishStaleIgnore` publisher, the stale-ignore task builder and task-ID helper, the `ignore_scan_total` metric, the cursor's OSV-verdict cache and per-repo ignore fields, and the live exercise program with its committed transcripts

## v0.15.0

- feat: add `RUN_ONCE` — the service runs exactly one poll cycle and returns, so `service.Run`'s `CancelOnFirstFinishWait` tears the process down and it exits 0; lets the component run as a Kubernetes Job instead of holding a pod around the clock. A failure is reported to Sentry and returned, so the Job fails with its reason recorded rather than only an exit code

## v0.14.1

- fix: carry the monthly task's month in the title (`Monthly Deps Update <owner>-<repo> <YYYY-MM>`) and in the month-keyed identifier instead of `update_month` frontmatter. The task store rejects unknown frontmatter keys — `400 {"error":"unknown_field","field":"update_month"}` — so every emitted monthly task was dropped at the controller (measured on dev, 2026-11-25, task `bborbe-go-skeleton 2026-11`). Dedup never depended on the field: it is the cursor's `last_monthly_month` plus the month-keyed identifier.

## v0.14.0

- feat: emit one monthly full dependency-update task per consent-granted repo, regardless of Go version or HEAD movement (`update_month` frontmatter, month-keyed task identity, `month_unchanged` skip reason, `POST /trigger?monthly=1&month=YYYY-MM`)

## v0.13.0

- fix: Retry GitHub rate-limit responses with the server's requested delay instead of aborting the poll cycle, and bound concurrent GitHub requests at 4 so retries cannot worsen a secondary limit
- feat: Add `GITHUB_API_BASE_URL` to point the watcher at a test server or a GitHub Enterprise API root
- chore: Bump `github.com/bborbe/http` to v1.28.0

## v0.12.1

- chore: remove 8 stale vulnerability ignore IDs
- ci: install Trivy from a pinned, checksum-verified release tarball so the test job stops failing on the removed `apt-key` helper

## v0.12.0

- feat: add `GitHubClient.GetFile` and parsers for a repo's ignore surfaces (`VULNCHECK_IGNORE` in `Makefile`/`Makefile.precommit`, `.trivyignore`, `.osv-scanner.toml`) so the stale-ignore pass can learn which advisories a repo suppresses without cloning it
- feat: add `OSVClient.CheckWithdrawn` to classify an advisory ID as withdrawn, legitimate or unresolved, resolving a 404 alias through the cached Go vulnerability index
- feat: cache resolved OSV verdicts in the cursor under `osv_verdicts` with a per-entry RFC3339 timestamp so unresolved IDs are retried and a steady fleet costs about one OSV request per advisory per day
- feat: run a stale-ignore pass inside the poll cycle that reads each repo's ignore surfaces, asks OSV whether a suppressed advisory was withdrawn, and files one `github-update-go` task per repo with a stale set, deduplicated by a generation-bearing UUID5 and bounded by per-cycle scan and weekly re-emit throttles
- feat: add the `ignore_scan_total` counter and the `hack/staleignore-exercise` program that drives the real pass against GitHub and OSV and records its own transcript
- feat: detect repos whose ignore surfaces suppress an advisory OSV has withdrawn, and file one `github-update-go` task for them — including repos that are current on Go, which the Go-version chain structurally cannot reach (spec 008). The pass runs inside the existing poll cycle behind a 24h per-repo rescan interval and a 10-repo per-cycle cap; it reads `VULNCHECK_IGNORE` from `Makefile`/`Makefile.precommit`, `.trivyignore` and `.osv-scanner.toml`; it resolves each suppressed ID on `api.osv.dev` with Go-index alias resolution so a merged CVE alias is still answered, and caches resolved verdicts in the cursor for 24h. Emission is deduplicated by repo plus a monotonic generation over the sorted stale set, so an unchanged set re-files at most once per 7 days with a new task identifier. Every upstream failure degrades to "no emission".

## v0.11.2

- fix: file Go-update decision records at phase human_review so UnreachablePhase stops firing on records no Config can claim
- docs: record the one-time phase move for decision records filed before this release — the `(owner, repo)`-keyed identifier makes a re-emit a no-op, so existing records are not rewritten

## v0.11.1

- fix: **do not re-arm the emission claim for a re-emit that files nothing.** The identifier derives from `(target, HEAD)`, so a clear whose re-emit would land on the same HEAD produces an identity-identical create — the controller finds the existing record and does nothing, no new run exists to re-observe the repo, and the re-armed claim could then only be cleared by the 14-day `InFlightTTL`. That is a pure freeze against a parked record, not the per-generation bound the contract intended. The terminal branch now keeps the `sha_unchanged` dedup key when HEAD has not moved, so the repo is skipped as `sha_unchanged` instead of being re-emitted for nothing; `markPublished` likewise writes the dedup key and no claim for an identity-identical publish, which also stops a forced (trigger) cycle from re-arming one. The dedup keys still drop when HEAD moved, where the re-emit carries a new identifier and files a record that will run. Measured on prod 2026-11-14 on v0.10.3: `pr-review-fixtures`, `claude-wrapper`, `build-fix-canary-a` and `build-fix-canary-b` were skipped `emission_in_flight` in three consecutive cycles with `hold` records whose mtimes all predated their publish.

## v0.11.0

- feat(ci): add a `check-task-link` gate that fails a PR whose body carries no `Task: <task_identifier>` line

## v0.10.3

- fix: **match the emission claim by repo, not by a SHA-derived task identifier.** The watcher derived the claim's identifier from its own cursor (`InFlightTarget` + `LastSeenHeadSHA`); a record's `task_identifier` is fixed at the SHA it was minted at. Those diverge whenever a record was re-pointed or created by another path, so the clear could never fire and the repo stayed `emission_in_flight` with a terminal record. Measured on prod: `bborbe/backup` was suppressed with its record already observed (`b220e13f…`) and zero publishes, the last survivor after v0.10.2 took the set from 17 → 1. Every record carries `repo: <owner>/<name>` in frontmatter, so the consumer now keys on that and the watcher passes `repo.String()`; an event with no `repo` frontmatter is ignored rather than keyed on something the watcher cannot reproduce. The once-per-claim-generation bound and the fresh-observation rule are unchanged.

## v0.10.2

- fix: **the merge-detection completion seeds `DeriveTaskID` from the cycle's resolved Go version when the cursor entry carries none.** `markPublished` records `candidate.LatestGo`, the same value `BuildCreateCommand` seeds, so a cursor entry written by this code agrees with the create by construction. A cursor entry from before `last_seen_go_version` existed carries an empty string, and seeding from it minted the pre-2026-10-09 identifier (empty goVersion segment) for a task the create filed *with* a version — the `CompleteCommand` addressed a task nobody created, so the real task stayed open forever and the repo kept re-emitting. `completeTask` now falls back to the cycle's resolved version, the only value a create would seed today, and logs a WARNING naming the repo, SHA and chosen version so a legacy entry is visible rather than inferred. The fallback is wrong only if the target version advanced between the create and the merge; the empty seed was wrong always. The cursor test that pinned the old behaviour is inverted: it now asserts the emitted identifier equals the one a create at this HEAD mints, and explicitly not the empty-version one.

## v0.10.1

- fix: End the emission claim for `status: hold` records and re-arm it when a claim is re-written. A hold is a block with no scheduled resume date — nothing dispatches it and no clock brings it back — so a claim covering it froze the repo for the whole `InFlightTTL`. Separately, the once-per-task bound was permanent per process lifetime while the clear re-arms a claim with the same identifier (a failed emission never moved HEAD), so a repo could be skipped `emission_in_flight` indefinitely with its record already terminal: measured on prod 2026-11-13, two repos were skipped 33 times in 3h with zero publishes. A re-armed claim now requires a fresh non-progressing event before it can clear again, so the bound still holds within a claim generation without outliving the claim it bounds.

## v0.10.0

- fix: Stamp `target_vault` on every emitted create-task and complete-task command. Both senders were built with an empty default vault and the task frontmatter never carried the field, so every command went out with an empty `target_vault` and the controller refused it at validation (`invalid target_vault … the producer must stamp the owning vault`) instead of falling back to its legacy default. The publish succeeded and nothing was written — measured on prod 2026-11-12: 23 publishes, 0 task files, invisible on the watcher side. `TARGET_VAULT` is now required, so an unset vault fails at startup rather than silently disabling the pipeline.

## v0.9.1

- fix: Clear the emission claim when the emitted task can no longer progress. The claim's four clearing paths all missed a task that reached a terminal status, or was parked at `phase: human_review` where no Config dispatches it, so a failed emission suppressed its repo for the whole 14-day `InFlightTTL`. The watcher now consumes the task lifecycle event topic (the stream `github-pr-watcher` already consumes) and ends the claim once per emitted task, dropping the `sha_unchanged` dedup keys so the re-emit is not suppressed by the unchanged HEAD. Measured 2026-11-12: 42 of 98 repos behind go 1.27.4 were skipped `reason=emission_in_flight`, and 39 records sat non-terminal at `human_review`.

## v0.9.0

- feat: Add a cluster build arm to `Makefile.docker` — `BUILD_TARGET=local` (the default) keeps the local `docker build` unchanged, while any other value dispatches to `hack/build-cluster.sh` to build and push inside that cluster. The local guards are scoped to the local arm, a caller-supplied `VERSION` is mandatory for the cluster arm, and `upload`, `clean` and `buca` are refused for a cluster target.

## v0.8.2

- chore: restate the do-not-merge contract in the gate workflow

## v0.8.1

- chore: update github.com/bborbe/agent to v0.138.0, github.com/bborbe/collection to v1.21.6, github.com/bborbe/cqrs to v0.6.15, github.com/bborbe/errors to v1.6.6, github.com/bborbe/http to v1.26.32, github.com/bborbe/kafka to v1.29.11, github.com/bborbe/log to v1.7.6, github.com/bborbe/maintainer to v0.51.0, github.com/bborbe/metrics to v0.6.9, github.com/bborbe/run to v1.11.10, github.com/bborbe/sentry to v1.10.7, github.com/bborbe/service to v1.11.2, github.com/bborbe/time to v1.27.25, github.com/bborbe/validation to v1.5.8, github.com/onsi/ginkgo/v2 to v2.34.0

## v0.8.0

- feat: log every non-2xx GitHub API response at the HTTP client boundary (`-v=2`), one line per response carrying `method`, `host`, `path`, `status`, `X-RateLimit-Resource`, `X-RateLimit-Remaining`, `Retry-After` and a 200-rune body snippet — so primary-quota exhaustion and secondary rate limiting are distinguishable in pod logs without a repro. Missing headers and empty bodies log the literal `absent`; the body is restored for the caller; the full URL and request headers are never logged.

## v0.7.0

- feat: persist an emission claim (`in_flight_target` + `in_flight_since`) in each cursor entry, written only by a successful publish, so the next change can suppress re-emission while a filed update task is still queued; both keys are `omitempty` and older binaries ignore them.
- fix: stop the watcher filing a second update task for a repo whose first task is still queued. The cursor now carries an emission claim (`in_flight_target` + `in_flight_since`) written by a successful publish, and a repo whose claim still targets the cycle's Go version is skipped with reason `emission_in_flight` — closing the window between emission and the agent's first push, where no `fix/update-go-*` PR exists yet and a second commit re-emitted (two task records, two agent runs, two PRs for one bump; measured on the Go 1.27.2 rollout for `bborbe/agent-code` and `bborbe/agent-gemini`). The claim clears on convergence, on an observed open update PR, or on a 14-day `InFlightTTL` backstop; a GitHub error never clears it, a rate-limited cycle leaves it untouched, and a forced cycle does not bypass it. The open-PR gate, the `sha_unchanged` filter and the task identity seed are unchanged.

## v0.6.8
- chore: bump Go toolchain directive to 1.27.3

## v0.6.7

- fix: bump `osv-scanner` to v2.6.0 so the Linux vulnerability gates stop failing. v2.3.1 pins `golang.org/x/tools` v0.38.0, whose SSA builder aborts with `unexpected expr: *ast.KeyValueExpr` on the promoted-field composite-literal key Go 1.27 permits in the Linux stdlib, so a repo on the old pin passes locally on darwin and fails only in Linux CI. Where `golang.org/x/net` is older than v0.60.0 it is raised to v0.60.0, clearing `GO-2026-6603/6610/6611/6612/6617`, which fail both `vulncheck` and `trivy`.
## v0.6.6

- chore: update github.com/bborbe/agent to v0.99.3, github.com/bborbe/collection to v1.21.0, github.com/bborbe/cqrs to v0.6.11, github.com/bborbe/kafka to v1.26.0, github.com/bborbe/log to v1.7.3, github.com/bborbe/maintainer to v0.50.8, github.com/bborbe/run to v1.11.0, github.com/bborbe/sentry to v1.10.2, github.com/bborbe/service to v1.10.14, github.com/bborbe/validation to v1.5.2, github.com/getsentry/sentry-go to v0.50.0, github.com/onsi/ginkgo/v2 to v2.33.1, github.com/onsi/gomega to v1.44.0, github.com/prometheus/client_golang to v1.25.0

## v0.6.5

- chore: update Go to 1.27.2 (`go.mod` + `Dockerfile`) and `golang.org/x/net` to v0.60.0, clearing the new govulncheck advisories (stdlib GO-2026-6599/6600/6604/6605, x/net GO-2026-6603/6617). Pin `GOLANGCI_LINT_VERSION` to v2.14.0 — v2.13.1 cannot decode go1.27.2 export data and fails the lint step.
- chore: drop the standalone `errcheck` and `gosec` targets from `make check`. Both newest releases (errcheck v1.20.0, gosec v2.29.0) fail to type-check under the go1.27.2 toolchain — their bundled `go/types` cannot decode export data version 5. Both linters stay enabled in `.golangci.yml`, so `lint` still covers them.
- fix: make the watcher's skip two-key so a stalled repo re-enters the pipeline on a new Go release. The cursor now records the cycle's target Go version (`last_seen_go_version`) beside the HEAD, and `sha_unchanged` requires both to be unchanged; the update-task identifier folds the target Go version into its seed (`update-go-<owner>-<repo>-<goVersion>-<headSHA>`), so a new stable Go release produces a fresh work item instead of one downstream dedup already absorbed. A pre-fix cursor entry (no recorded version) is re-evaluated once — the recovery path for the currently stalled repos.

## v0.6.4

- chore: update github.com/bborbe/agent to v0.87.4, github.com/bborbe/cqrs to v0.6.10, github.com/bborbe/kafka to v1.25.16, github.com/bborbe/maintainer to v0.50.7, github.com/bborbe/metrics to v0.6.3

## v0.6.3

- chore: update github.com/bborbe/agent to v0.83.0, github.com/bborbe/cqrs to v0.6.8, github.com/bborbe/errors to v1.6.1, github.com/bborbe/http to v1.26.26, github.com/bborbe/kafka to v1.25.15, github.com/bborbe/maintainer to v0.50.0, github.com/bborbe/metrics to v0.6.2, github.com/bborbe/service to v1.10.13, github.com/bborbe/time to v1.27.14, github.com/bborbe/validation to v1.5.0

## v0.6.2

- fix: `make build` refuses to stamp a version onto a tree that is not that version's tag (`check-version-tag`, escape hatch `ALLOW_UNTAGGED_BUILD=1`). `VERSION` defaults to the newest tag repo-wide, so an operator-run build from an untagged or older tree silently republishes under the newest tag. The guard compares `git describe --exact-match HEAD` against `$(VERSION)` and exits non-zero on mismatch.

## v0.6.1

- chore: update Go to 1.27.1 and github.com/bborbe/agent to v0.87.1, github.com/bborbe/kafka to v1.25.13, github.com/bborbe/maintainer to v0.50.6, github.com/bborbe/service to v1.10.12

## v0.6.0

- fix: stop re-emitting an update task for a repo with an open `fix/update-go-*` PR — the watcher gains an always-on open-PR in-flight gate (`HasOpenUpdatePR`) that skips the repo with reason `open_update_pr` on every cycle, including forced ones, so a new commit no longer re-files on undrained work; the head-branch prefix now lives in a single constant (`updateBranchPrefix`) shared by the open-PR gate and the merged-PR completion pass
- chore: update github.com/bborbe/agent to v0.86.0, github.com/bborbe/collection to v1.20.26, github.com/bborbe/cqrs to v0.6.10, github.com/bborbe/errors to v1.6.0, github.com/bborbe/http to v1.26.25, github.com/bborbe/kafka to v1.25.11, github.com/bborbe/maintainer to v0.50.5, github.com/bborbe/metrics to v0.6.1, github.com/bborbe/run to v1.10.2, github.com/bborbe/sentry to v1.10.1, github.com/bborbe/service to v1.10.11, github.com/bborbe/time to v1.27.12, github.com/bborbe/validation to v1.4.23, github.com/getsentry/sentry-go to v0.49.0, github.com/onsi/gomega to v1.43.0

## v0.5.0

- feat: add a decision-task pathway for undecided-consent repos — an `auto_update_undecided` skip now additionally publishes one repo-keyed decision task (`DeriveDecisionTaskID`, `BuildDecisionCommand`, `TaskPublisher.PublishDecision`) with type `github-update-go-decision` assigned to `bborbe`, whose body tells the owner how to opt in/out via `goUpdate.autoUpdate` in `.maintainer.yaml`; identity derives from owner/repo only (never the HEAD SHA), so re-emission every cycle is a downstream no-op and a failed publish never fails the poll cycle
- feat: rename `Candidate.AutoUpdate bool` to `Candidate.Consent filter.Consent` and make `filter.NewAutoUpdateFilter` a tri-state gate — explicit `autoUpdate: false` still yields `auto_update_disabled`, while absent/undecided consent (and any invalid value) now yields a distinct `auto_update_undecided` reason (fails closed); `GoBehindFilter` still short-circuits repos already current on Go before the consent verdict is ever reached
- feat: Add tri-state `filter.Consent` (`granted`/`refused`/`undecided`) and `filter.ParseConsent` — `GetMaintainerConfig` now returns `filter.Consent` instead of `maintainerconfig.MaintainerConfig`, walking `.maintainer.yaml` as a raw yaml.Node so an absent or non-boolean `goUpdate.autoUpdate` no longer collapses with an explicit `false`
- feat: pre-initialise the `auto_update_undecided` skip-reason series on `filter_skipped_total` — `pkg.FilterSkipReasons` now includes it, so `NewMetrics` exposes `filter_skipped_total{reason="auto_update_undecided"}=0` from process start like every other skip reason, closing out the decision-task pathway (spec 002); `pkg/watcher_test` derives its label set from `pkg.FilterSkipReasons` instead of a second hardcoded mirror, and README's skip-reasons table/trust-gate text reflect the tri-state (`auto_update_disabled` is now the explicit-`false` case only) with a new "Decision task contract" section

## v0.4.1

- fix: detect merged update PRs via `merged_at`, not `merged` — the GitHub list API returns `merged: null` even for merged PRs (only the detail view populates it), so `GetMerged()` always read false and the merge-detection pass silently skipped every merged PR; checking `merged_at` (populated on list responses) makes complete-task actually fire

## v0.4.0

- feat: opt into `autoMerge.trivial` — mechanically trivial update PRs (go.mod / Dockerfile / CHANGELOG / workflow bumps) get the auto-merge label from github-pr-watcher, so GitHub-native auto-merge lands them once checks + review are green

## v0.3.0

- feat: merge-detection auto-completes update-go vault tasks — the watcher publishes a `complete-task` command (same pattern as github-build-watcher's red→green closure) when an emitted task's update PR (`fix/update-go-<sha>`) has merged, so the controller flips the task `human_review` → `done` without a manual close-sweep

## v0.2.3

- chore: update github.com/bborbe/agent to v0.83.0, github.com/bborbe/cqrs to v0.6.8, github.com/bborbe/errors to v1.5.21, github.com/bborbe/http to v1.26.24, github.com/bborbe/kafka to v1.25.9, github.com/bborbe/log to v1.6.25, github.com/bborbe/maintainer to v0.50.2, github.com/bborbe/metrics to v0.5.15, github.com/bborbe/run to v1.9.37, github.com/bborbe/sentry to v1.9.27, github.com/bborbe/service to v1.10.9, github.com/bborbe/time to v1.27.10

## v0.2.2

- chore: update Go to 1.27.0

## v0.2.1

- chore: Make build tooling compatible with Go 1.27 — run `gofmt -w` after golines in the `format` target so golines' wrapping is normalized before the gofmt lint check, bump golangci-lint to v2.13.1 (fixes staticcheck `buildir` panic), and bump errcheck to v1.20.0 (fixes `package "context" without types`)

## v0.2.0

- feat: emit an optional `update_scope` field (`golang` | `deps`) on every emitted task from the `UPDATE_SCOPE` env, so a fleet-wide sweep can be scoped Go-only or deps-only. Unset = omitted, agent defaults to `both` (byte-identical to before).

## v0.1.1

- fix(build): publish semver-tagged images and drop the in-repo k8s manifests. The scaffold's `Makefile.docker` tagged by `$(BRANCH)` (`:dev`/`:prod`) and `Makefile.k8s` applied `k8s/*.yaml` with `kubectl` — neither fits how this unit is actually deployed, which is a pinned OCI Helm chart (`watcher.tag: v0.1.0`) mirrored into the quant registry, matching the three sibling watchers. A branch-tagged image cannot be pinned by version, and the `k8s/` manifests would have deployed a second unmanaged copy alongside the Helm release. Also passes `BUILD_GIT_VERSION` to the build, which the sibling's Makefile omits despite the Dockerfile consuming it for `org.opencontainers.image.version`
- fix(build): bump the Dockerfile build stage `golang:1.26.5` → `golang:1.26.6` to match `go.mod`. Same defect that made github-releaser-agent v0.4.1 unbuildable — `make precommit` compiles with the host toolchain, so only the container pins a Go version and the drift is invisible until an operator runs `make buca`

## v0.1.0

- feat: add pkg/githubclient GitHubClient interface backed by go-github/v84, with ListRepos (paginated), GetHeadSHA, GetGoMod (1 MiB cap), and GetMaintainerConfig; ErrRateLimited sentinel for rate-limit signals
- feat: add pkg/auth ResolveGitHubClient for GitHub App installation token resolution with partial-config validation (PEM never logged)
- feat: add pkg/filter decision chain (RepoAllowlistFilter, GoModPresentFilter, GoModParsableFilter, GoBehindFilter, AutoUpdateFilter, SHAUnchangedFilter) with TaskCreationFilter interface and Candidate type
- feat: add pkg/cursor for persisted-memory LoadCursor/SaveCursor with atomic write via temp file + rename
- feat: add pkg/cursorreader adapter bridging Cursor to filter.CursorReader without import cycle
- feat: add pkg/candidate (per-repo observation), pkg/taskbuilder (frozen CreateTaskCommand contract), pkg/taskpublisher (send + counter), and pkg/watcher (full scan cycle orchestration)
- feat: wire watcher into binary with env binding, poll loop, single-cycle lock, HTTP surface (health, readiness, metrics, log level, forced cycle), and remove scaffold key-value-store endpoints
- feat: add POST /trigger endpoint for forced cycle with exactly-one-cycle gate
- feat: add pkg/cyclegate for non-blocking single-cycle enforcement shared by timer and endpoint
- refactor: move all composition into pkg/factory, remove libboltkv/libkv imports, remove /resetdb and /resetbucket endpoints
- chore: update Makefile run target flags and example.env
- docs: rewrite README with environment variables, metrics, skip reasons, and forced-emit verification procedure
- fix: run the forced cycle through run.BackgroundRunner + run.CatchPanic instead of a raw goroutine, so a panic in Poll no longer takes down the process
- feat: add paired ParseGoReleaseDefault, ParseGoDirectiveDefault, and ParseGoModVersionDefault variants
- refactor: rename TaskCreationFilters to TaskCreationFilterList per list-type naming convention
- chore: add counterfeiter:generate directive for TriggerHandler and lower two always-on logs to V(2)
- fix: recover from a corrupt cursor file by renaming it to .corrupt and cold-starting, instead of returning an error that wedged every subsequent poll cycle indefinitely

## v0.0.1

- initial scaffold from `go-skeleton`
