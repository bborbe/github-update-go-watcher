---
status: completed
summary: Removed the stale-ignore pass and its entire supporting subsystem (pass, OSV client, ignore-surface reader, task builder/ID/publisher, metric, cursor fields, exercise program and transcripts), leaving a poll cycle that only emits Go-bump tasks and completes merged updates
execution_id: github-update-go-watcher-stale-ignore-removal-exec-024-remove-stale-ignore-pass
dark-factory-version: v0.199.12
created: "2026-12-04T15:10:00Z"
queued: "2026-12-04T13:51:52Z"
started: "2026-12-04T13:52:36Z"
completed: "2026-12-04T13:56:09Z"
---

# Remove the stale-ignore pass from the watcher

<summary>
- The watcher stops doing the stale-ignore work entirely
- The nightly fleet-scan Job now performs that work, so keeping it here duplicates effort every 10 minutes
- A whole subsystem is deleted, not disabled: no config toggle, no dead code path
- The OSV client, the ignore-surface reader and the stale-ignore task publisher all go with it
- The watcher's cursor loses the fields that only the stale-ignore pass used
- Metrics lose the `ignore_scan_total` series
- The live exercise program for the pass is deleted
- A poll cycle now does exactly two things: emit Go-bump tasks and complete merged updates
- `make precommit` is green with the subsystem gone
</summary>

<objective>
Remove the stale-ignore pass from `github-update-go-watcher` so the watcher stops scanning ignore surfaces and emitting stale-ignore tasks — the nightly `github-fleet-scan` Job now owns that work, and leaving it here duplicates it on every 10-minute CronJob cycle.
</objective>

<context>
Read `CLAUDE.md` for project conventions.

The pass was added by spec `specs/in-progress/008-stale-ignore-signal.md` and is wired unconditionally — there is no config toggle, so "removed" means the code is gone. That spec is still in progress and its AC12 requires the live exercise program and its committed transcript; this prompt deletes both, so the removal must be authorised by a spec of its own (or spec 008 must be cancelled by its owner) in the same change window. This prompt does not edit spec 008.

The replacement owner is the nightly `github-fleet-scan` Job (a `Schedule` CR in `bborbe/nuke`, `task/recurring-schedules/prod/github-fleet-scan.yaml`), which runs the same OSV stale-ignore classification once a night.

Anchors (names, not line numbers — they move):
- `pkg/watcher.go` — `NewWatcher` constructs the pass into a `staleIgnorePass` field; `Poll` calls `w.staleIgnores(...)`; the method `staleIgnores` delegates to `w.staleIgnorePass.Scan(...)`.
- `pkg/staleignore.go` — `StaleIgnorePass`, `NewStaleIgnorePass`, `staleIgnorePass`, `Scan`, `scanRepo`, `handleFinding`, `selectRepos`, `readSurfaces`, `resolveVerdicts`, `emit`.
- `pkg/ignore_surface.go` — the surface reader the pass and the task builder share.
- `pkg/osvclient.go` — `OSVClient`, `NewOSVClient`, `DefaultOSVVulnBaseURL`, `DefaultOSVIndexURL`. Only the pass uses it.
- `pkg/taskbuilder.go` — `StaleIgnoreFinding`, `ComputeStaleIgnoreTaskTitle`, `BuildStaleIgnoreCommand`, `buildStaleIgnoreBody`.
- `pkg/taskid.go` — `staleIgnoreTaskIDNamespace`, `DeriveStaleIgnoreTaskID`.
- `pkg/taskpublisher.go` — the `PublishStaleIgnore` method on both the interface and `taskPublisher`.
- `pkg/metrics.go` — `IncIgnoreScan` on the interface and its impl, and the `ignore_scan_total` metric.
- `pkg/cursor.go` — `OSVVerdicts`, `OSVVerdictEntry`, `osvVerdictTTL`, the `OSVVerdict*` constants and accessors, and the four per-repo fields `IgnoreScannedAt`, `IgnoreStaleIDs`, `IgnoreStaleGeneration`, `IgnoreStaleEmittedAt`.
- `pkg/factory/factory.go` — `osvTimeout`, `CreateOSVHTTPClient`, the `osvClient` construction and the `osvHTTPClient` parameter.
- `main.go` — the `factory.CreateOSVHTTPClient()` argument.
- `hack/staleignore-exercise/main.go` — the live exercise program.
</context>

<requirements>
1. Delete these files:
   - `pkg/staleignore.go`, `pkg/staleignore_test.go`
   - `pkg/osvclient.go`, `pkg/osvclient_test.go`
   - `pkg/ignore_surface.go`, `pkg/ignore_surface_test.go`
   - `hack/staleignore-exercise/main.go` (and the `hack/staleignore-exercise/` directory if it becomes empty)
   - `docs/staleignore-exercise/` (the two committed transcripts of the deleted program's runs)
2. In `pkg/watcher.go`: remove the `staleIgnorePass` field, its construction in `NewWatcher`, the whole `if reason := w.staleIgnores(...)` block in `Poll` (including its `IncPollCycle` call and `glog.Warningf("poll cycle: stale-ignore pass aborted …")` line), and the `staleIgnores` method. Remove the `osvClient` parameter from `NewWatcher` if nothing else in the file uses it. Keep `allowlist` — the monthly pass builds its own chain from it.
3. In `pkg/metrics.go`: remove `IncIgnoreScan` from the `Metrics` interface and from `metricsImpl`, the `IgnoreScanResults` slice, the `ignoreScan` struct field, the `ignore_scan_total` `prometheus.CounterVec`, its `registerer.MustRegister` line, and the `for _, label := range IgnoreScanResults` pre-initialisation loop.
4. In `pkg/taskbuilder.go`: remove `StaleIgnoreFinding`, `ComputeStaleIgnoreTaskTitle`, `BuildStaleIgnoreCommand` and `buildStaleIgnoreBody`. Remove any helper that exists only to serve them.
5. In `pkg/taskid.go`: remove `staleIgnoreTaskIDNamespace` and `DeriveStaleIgnoreTaskID`. Keep the other task-id helpers untouched.
6. In `pkg/taskpublisher.go`: remove `PublishStaleIgnore` from the `TaskPublisher` interface and from `taskPublisher`.
7. In `pkg/cursor.go`: remove `OSVVerdicts`, `OSVVerdictEntry`, `osvVerdictTTL`, the `CachedVerdict` and `SetVerdict` accessors, and the four `Ignore*` per-repo fields (`IgnoreScannedAt`, `IgnoreStaleIDs`, `IgnoreStaleGeneration`, `IgnoreStaleEmittedAt`). Those four fields have no accessors of their own — only the struct fields and their doc comments. Leave every other cursor field and its behaviour unchanged — the cursor JSON must still round-trip for the fields that remain.
8. In `pkg/factory/factory.go`: remove `osvTimeout`, `CreateOSVHTTPClient`, the `osvClient` construction and the `osvHTTPClient` parameter.
9. In `main.go`: drop the `factory.CreateOSVHTTPClient()` argument from the `NewWatcher`/factory call.
10. Regenerate the Counterfeiter mocks (`mocks/metrics.go`, `mocks/task_publisher.go`, and delete `mocks/osv_client.go` if present) with `go generate ./...` — never hand-edit a generated mock.
11. Fix every test that referenced a removed symbol. Confirmed referrers: `pkg/watcher_test.go` (three `NewWatcher` calls pass `&mocks.OSVClient{}`), `pkg/monthly_test.go`, `pkg/metrics_test.go` (the `ignore_scan_total` Describe block and `IgnoreScanResults`), `pkg/taskbuilder_test.go`, `pkg/taskid_test.go`, `pkg/taskpublisher_test.go`, and `pkg/cursor_osvverdicts_test.go` (delete this file — its entire subject is gone). After the edits, `grep -rn 'StaleIgnore\|IgnoreScan\|ignore_scan\|OSV' --include='*_test.go' pkg/` must return nothing. Do not delete a test that covers behaviour still present — narrow it to the surviving code. In particular keep the cursor JSON round-trip tests in `pkg/cursor_test.go` (`round-trips a known file`, `round-trips both emission-claim fields and their wire keys`): the cursor is a serialisation boundary and the remaining fields must still round-trip.
12. Update the docs that describe the pass: `README.md` (the `## Stale-ignore signal` section, the `ignore_scan_total` row in the metrics table, and the "with one exception, the stale ignore" clause under `## Cheap signal`), `docs/dod.md` (delete the paragraph beginning `**The stale-ignore emission (spec 008) is outside this contract.**` — this file is the daemon's validation prompt), and anything else under `docs/` that names the stale-ignore pass, its OSV lookup, or `ignore_scan_total`. Remove the description; do not leave a "removed in future" note.
13. Create a `## Unreleased` section above the newest `## vX.Y.Z` heading in `CHANGELOG.md` and add a `- chore:` bullet describing the removal and naming the nightly fleet-scan Job as the replacement. Do NOT edit any released section or add a version heading.
14. Before finishing, run `<verification>` and confirm it passes, then walk requirements 1–13 against the working tree (read the files directly — `.git` is masked under `workflow: worktree`, so `git diff` is unavailable in the container) and confirm each is actually done.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Do NOT touch `specs/in-progress/008-stale-ignore-signal.md` — another session owns that file.
- Do NOT add a config toggle or a feature flag. The pass is removed, not disabled.
- Do NOT delete or weaken any test that covers behaviour which survives this change; only remove tests whose entire subject is gone.
- Existing behaviour for the Go-bump cycle, the monthly pass, terminal claims and cursor persistence must be unchanged.
- Do NOT run `go mod vendor`.
- Every path is repo-relative.
</constraints>

<verification>
ROOTDIR=/workspace make precommit
</verification>
