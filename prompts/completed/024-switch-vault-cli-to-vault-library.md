---
status: completed
summary: Switched pkg/terminal_claims_consumer.go to github.com/bborbe/vault/pkg/domain, bumped agent to v0.159.1 with vault v0.7.0 (dropping vault-cli), added the Unreleased changelog entry, and make precommit passes
execution_id: github-update-go-watcher-exec-024-switch-vault-cli-to-vault-library
dark-factory-version: v0.201.8
created: "2026-12-26T01:19:14Z"
queued: "2026-12-26T01:19:14Z"
started: "2026-12-26T01:21:04Z"
completed: "2026-12-26T01:23:00Z"
task: 3aea832d-dfc9-487f-809d-fff12e3d8ec7
---

# Switch vault-cli imports to github.com/bborbe/vault

<summary>
- The github-update-go-watcher code takes its shared vault types from the standalone vault library instead of the vault command-line tool
- The dependency on the agent library is bumped to the release that uses the shared vault library
- No source file imports the vault command-line tool's packages any more
- The dependency list names the new library and drops the old one
- Runtime behavior is unchanged and the existing test suite still passes
- A changelog entry records the switch
</summary>

<objective>
Move github-update-go-watcher's dependency on the vault domain types from the CLI module `github.com/bborbe/vault-cli` to the shared library `github.com/bborbe/vault`, and bump `github.com/bborbe/agent` to the release that uses the library, so it no longer depends on the CLI as a library.
</objective>

<context>
This repository has no root `CLAUDE.md`; it has `docs/dod.md` (the `validationPrompt`). Read the container execution rules at `/home/node/.claude/CLAUDE.md` and the coding plugin docs at `/home/node/.claude/plugins/marketplaces/coding/docs/`: `changelog-guide.md` (the required conventional prefix and `## Unreleased` placement rules), `go-precommit.md`, and `go-mod-dependency-fix-guide.md` (the `go get` → `go mod tidy` sequence, never `go mod vendor`).
`github.com/bborbe/vault-cli/pkg/domain` (v0.208.0) and `github.com/bborbe/vault/pkg/domain` (v0.7.0) are NOT type aliases: each defines its own named types, and `TaskPhase` and `TaskStatus` are distinct types in the two modules. The repo uses only `domain.TaskPhaseHumanReview` and the `domain.TaskStatus` constants `TaskStatusAborted`, `TaskStatusCompleted` and `TaskStatusHold`, which exist in both modules with the same values; other files in the package have diverged, which is irrelevant here. The exported API now carries `vault/pkg/domain` types.
`github.com/bborbe/agent` is at v0.151.0, which still requires `vault-cli`; the target `v0.159.1` is the release that uses `github.com/bborbe/vault`. Bumping agent to v0.159.1 and switching this repo's import together puts both the agent API and this repo on the same `github.com/bborbe/vault/pkg/domain` types and lets `go mod tidy` drop `vault-cli` completely.
`go.mod` currently requires `github.com/bborbe/vault-cli v0.208.0` and `github.com/bborbe/agent v0.151.0`; the target releases are `github.com/bborbe/vault v0.7.0` and `github.com/bborbe/agent v0.159.1`.
</context>

<requirements>
1. In `pkg/terminal_claims_consumer.go`, replace the import path `github.com/bborbe/vault-cli/pkg/domain` with `github.com/bborbe/vault/pkg/domain` (keep any existing import alias).
2. Run `go get github.com/bborbe/vault@v0.7.0 github.com/bborbe/agent@v0.159.1` and then `go mod tidy`, so `go.mod` requires `github.com/bborbe/vault v0.7.0` and `github.com/bborbe/agent v0.159.1` and no longer names `github.com/bborbe/vault-cli`. The bump also raises shared dependencies (in practice `ginkgo`/`gomega`, and other transitive bumps in `go.mod`/`go.sum`); that is expected — do not pin them back. If `go get`, `go mod tidy`, `go build ./...` or `make precommit` fails or stalls (in particular any compilation error on an `agent` API), stop and report the exact error; do not edit call sites (v0.159.1 requires no call-site change) and do not pin dependencies back.
3. Add a `## Unreleased` section directly below the `# Changelog` preamble (after the SemVer bullet list) and above the newest `## vX.Y.Z` header (currently `## v0.17.0`) in `CHANGELOG.md`, with one bullet:
   `- refactor: switch vault domain types from github.com/bborbe/vault-cli/pkg/domain to github.com/bborbe/vault/pkg/domain and bump github.com/bborbe/agent to v0.159.1`
4. Before finishing, run the verification commands once after the final edit and confirm they pass (run `make precommit` once at the end, per the container rules); walk each summary bullet against the change. No new test is required: this is an import-path and dependency swap with no new behavior, and the existing suite (run by `make precommit`'s `test` target) compiles and exercises the new `vault/pkg/domain` types; say so in your final message.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git
- Do NOT change runtime behavior and do NOT add, remove or rename any types or methods — the only code change is the `pkg/domain` import path (the exported API keeps its names and now carries `vault/pkg/domain` types; that is expected)
- Do NOT bump the version or create a tag
- Do NOT run `go mod vendor`
- Do NOT hand-edit `go.mod` or `go.sum`; let `go get` and `go mod tidy` write them
- Do NOT touch any file other than the Go import, `go.mod`, `go.sum`, and `CHANGELOG.md`
- Existing tests must still pass
</constraints>

<verification>
- `ROOTDIR=/workspace make precommit` — must pass. (Under `workflow: worktree` `.git` is masked, so make's parse-time `git describe` for `VERSION` may print `fatal: not a git repository` lines on stderr; that is expected and does not affect the exit code.)
- `! grep -rq '"github.com/bborbe/vault-cli' --include='*.go' .` — must succeed (no Go import left).
- `! grep -q 'github.com/bborbe/vault-cli' go.mod` — must succeed (module no longer required).
- `! grep -q 'github.com/bborbe/vault-cli' go.sum` — must succeed (go.sum cleaned).
- `grep -q 'github.com/bborbe/vault v0.7.0' go.mod` — must succeed.
- `grep -q 'github.com/bborbe/agent v0.159.1' go.mod` — must succeed.
- `grep -q '^## Unreleased' CHANGELOG.md` — must succeed.
- `awk '/^## /{sec=$0} /vault\/pkg\/domain/{print "sits under: " sec}' CHANGELOG.md` — must print `sits under: ## Unreleased`.
</verification>
