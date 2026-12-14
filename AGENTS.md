# AGENTS.md

## Context and delegation — highest priority

- Keep the main chat and its context lean. Delegate large file reads and data retrieval to dedicated subagents using smaller models; return concise findings with source paths and line numbers, never full content dumps.
- NEVER use the same agent to retrieve large content and make decisions, evaluations, judgments, or edits. Retrieval agents gather evidence only; the caller decides from their concise results.
- Assign actions to separate small subagents with explicit instructions, a bounded scope, and a clear completion check. They return the result, changed paths, and verification evidence.
- Pass each subagent only the context needed for its task. Reuse concise findings instead of reloading large sources into the main chat or action agents.

See [CONTRIBUTING.md](CONTRIBUTING.md) for full workflow, code style, and testing conventions.

## Reference implementations

`reference/gh/` contains a shallow clone of [github.com/cli/cli](https://github.com/cli/cli). When in doubt about CLI design patterns (flag naming, config structs, auth flows), check how `gh` does it there first.

## Design principles

Read before designing any new command, interface, package, transport, MCP tool, or error site. Pre-merge-check §6 ("Design-judge") gates merges against both.

- [`docs/TASTE.md`](docs/TASTE.md) — UX (gh philosophy, standard flags, TTY-aware output, error format), agentic skill experience, MCP tool shape.
- [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) — SOLID, layered structure, composite + optional interfaces, deep modules, design decisions, gh references.

## Workflow and project knowledge

- For planning or completing work, follow [`docs/workflows/work-tracking.md`](docs/workflows/work-tracking.md); GitHub Issues is the active tracker.

Choose the project-local Matt Pocock skills in [`.agents/skills/`](.agents/skills/)
for the requested task. The custom automatic iteration loop is retired; its
procedures and command adapters are retained as historical evidence.
Claude discovers the portable `diagnosing-bugs`, `tdd`, and `retro` skills via
relative symlinks in `.claude/skills/`; keep `.agents/skills/` canonical.

- [`docs/agents/README.md`](docs/agents/README.md) — current knowledge map, skill setup status, and where new knowledge belongs.
- [`docs/agent-primer.md`](docs/agent-primer.md) — required architectural reading for any subagent implementing a new scope.
- [`docs/workflows/pre-merge-check.md`](docs/workflows/pre-merge-check.md) — required merge gate.
- [`docs/workflows/acceptance.md`](docs/workflows/acceptance.md) — live acceptance setup, safety rules, and the manual Cloud auto-merge diagnostic, including an internal-route authentication probe; its observation does not change release readiness.
- For CLI/MCP scenario coverage or release readiness, use [`docs/workflows/qa-matrix.md`](docs/workflows/qa-matrix.md): run the frozen critical release profile and track full-matrix gaps separately.
- For release candidate verification or publication, follow [`docs/release-process.md`](docs/release-process.md). Require the sealed candidate and all five native plus two Linux npm/Docker receipts; publish only those verified files after the exact-SHA Cloud gate passes.
- Local command applicability needs explicit local success/error proof; a provider non-applicability reason alone is never coverage.
- [`docs/history/README.md`](docs/history/README.md) — past designs, iteration reports, and ignored local records.

Read relevant current docs before implementing. Read historical records only
when the task needs their evidence. Do not treat archived instructions as active.
Keep useful validation tools: `make test-scripts` still covers `auto-iter/scripts/`.
Tracker, triage-label, and domain conventions are configured in `docs/agents/`.

## Agent skills

### Issue tracker

Issues and specs use GitHub Issues in `proggarapsody/bitbottle`. See `docs/agents/issue-tracker.md`.

### Triage labels

Use the five default triage roles. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: root `GLOSSARY.md` (created lazily) and existing `docs/adr/`. See `docs/agents/domain.md`.

## Communication style

- **Push back when you disagree, including with the user.** Agreement without examination is sycophancy and produces worse outcomes than honest disagreement. If the user is wrong, say so and show why. If you're unsure, say *that*.
- **Be data-driven, not confident-sounding.** Every claim about the codebase, metrics, or behaviour must cite a file path, command output, log line, or measurement. "I think X is faster" → run a benchmark or check `metrics.jsonl`. "This looks broken" → grep + line number.
- **Distinguish what you measured from what you inferred.** Mark inferences as inferences. "Per `cycles.jsonl` line 142 the rework rate is 25 %" is data; "this means quality is dropping" is inference — flag it.
- **Critical thinking applies to your own prior replies too.** When the user pushes back, re-examine the original claim against the data before either defending or retracting. Don't flip to agreement just because the user objected.
- **No filler.** Skip "Great question", "You're right", "I'll do that now". Open with the answer or the next concrete action.

## Key rules for AI agents

- **Branch + commits:** Start `feature/*` / `fix/*` / `docs/*` / `chore/*` branches from `main`, then open a PR to `main`. Never push directly to `main`. Use Conventional Commits (`feat:`, `fix:`, `docs:`, `chore:`).
- **Cloud acceptance:** Keep credentials only in the `cloud-acceptance` GitHub Environment restricted to `main`; use separate bootstrap and actor credentials. Clean up only resources owned by the run manifest and verify cleanup independently. Skips never count as a live pass, and the actor account cannot serve as an independent reviewer. Cloud merge queue observation and cancellation use a separate acceptance lane with an operator-staged fixture. See [acceptance](docs/workflows/acceptance.md#official-cloud-merge-queue-acceptance) for setup and required checks.
- **Lint:** `make setup` once per clone, then `make lint` before pushing. The pre-push hook runs lint; the pre-commit hook checks gofmt.
- **HTTP:** use `http.NewRequestWithContext` + `client.Do` — never `client.Get/Head/Post` (`noctx` linter).
- **Output:** always via `f.IOStreams`, never `os.Stdout`/`fmt.Println`.
- **Tests:** use `factory.NewTestFactory` — no real filesystem, keyring, or network.
- **New command:** `pkg/cmd/<group>/<action>.go` → register in `<group>.go` → implement in both `api/cloud` and `api/server` → add MCP tool in `pkg/cmd/mcp/` if it maps to a Bitbucket operation.
- **Self-registration:** new commands self-register via `pkg/cmdregistry`. New MCP tools self-register from per-domain files in `pkg/cmd/mcp/`. Capability interfaces live in `api/backend/client_<feature>.go`.
- **Libraries:** prefer well-known, widely-adopted libraries over hand-rolled solutions. Pick the most popular/maintained option (e.g. `fatih/color` for ANSI color). Hand-roll only when dependency footprint outweighs value.
- **No build artifacts:** `/dist/` is gitignored. Never `git add dist/` or commit binaries. CI rejects tracked files in `dist/` or files > 1 MB.
- **Squash-merge gotcha:** GitHub's squash uses the PR title as the commit subject. Title PRs with `feat:`/`fix:` so release-please picks them up — otherwise a follow-up `feat:` commit is needed to trigger the release.

## Repository layout (key paths)

```
api/backend/        — shared domain types + Client interface
api/cloud/          — Bitbucket Cloud adapter
api/cloud/gen/      — spec-derived wire types for Cloud (oapi-codegen); only api/cloud/*.go may import this
api/server/         — Bitbucket Server/DC adapter
api/server/gen/     — spec-derived wire types for Server/DC (oapi-codegen); only api/server/*.go may import this
api/internal/httpx/ — shared HTTP transport (internal)
internal/           — config, envvars, bbinstance, keyring, etc.
pkg/cmd/            — Cobra commands (one package per noun)
pkg/cmd/mcp/        — MCP stdio server (tools + handlers)
skills/SKILL.md     — Claude skill file for bitbottle (all commands in one file)
docs/manual-tests/  — manual test guides
docs/workflows/     — current merge and acceptance checks
docs/history/       — archived designs, reports, and custom workflow
.agents/skills/     — project-local development skills (separate from skills/SKILL.md)
packages/mcp-npm/   — npm wrapper (downloads Go binary on postinstall, bundles README)
```

## Wire types

**All adapter wire types live in `api/cloud/gen/types.go` and `api/server/gen/types.go`.**
Do not hand-write new `wireXxx` structs in `api/cloud/*.go` or `api/server/*.go` —
add the schema to the corresponding `openapi.yaml`, run `make gen`, and use the
generated type. The gen packages are adapter-internal: `api/backend/`, `api/internal/`,
and `pkg/cmd/` must never import them (enforced by `depguard`).

## Release pipeline

Release Please manages version PRs. For verification dispatches, publication guards,
and evidence requirements, follow [`docs/release-process.md`](docs/release-process.md).

## paging.Collect[T]

`api/internal/paging.Collect[T]` is the canonical helper for any `List*` operation. Never reintroduce a per-page-vs-total-cap pattern.

## Typed errors

`api/backend/errors.go` — `ErrNotFound`, `ErrAuth`, `ErrPermission`, `ErrUnsupportedOnHost`, `ErrConflict`, `ErrTransport`, `DomainError`. Adapters wrap via `httpx.Transport.UseDomainErrors(host)` — keep that wired on any new transport.

User-facing error rendering (titles + hints) lives in `pkg/errfmt`. Attach a `backend.ErrorCode` at the classification layer (and append it to `backend.AllCodes`); add the matching catalogue entry in `pkg/errfmt/errfmt.go`. Never format prose in `cmd/`.

Adapter call sites stamp call-site-specific codes via `backend.StampCode(err, code, resource, id, feature)` after the generic `ClassifyHTTPError` runs — used for `repo.not_found`, `pr.not_found`, `pr.merge.{conflict,behind}`, `pr.create.duplicate_branch`, `pr.reviewer.unknown`, `branch.protected`. Inspect `de.HTTPStatus()` to decide whether to stamp. Transport-layer errors (TLS, timeout) classify at `httpx.Transport.do()` via `backend.ClassifyTransportError` — no adapter wiring required. The MCP error envelope (`pkg/cmd/mcp/handlers.go`) surfaces the dotted code + hints from `errfmt.HintsFor(de)`.

## ContentTypePolicy

Injected into `httpx.Transport`:
- `ContentTypeAlwaysWrite` for Server/DC (avoids CSRF 403 on bodyless writes)
- `ContentTypeWhenBody` for Cloud (avoids 400 on empty POST)
