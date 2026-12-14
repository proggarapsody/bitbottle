# bitbottle pr — pull request commands

## Command matrix

```bash
bitbottle pr list   [PROJ/repo] [--state open|closed|merged]   # default: open
bitbottle pr view   42 [--web]
bitbottle pr create --title "x" --base main [--body "x"] [--draft] [--head BRANCH]
bitbottle pr merge  42 [--merge|--squash|--rebase] [--delete-branch]
bitbottle pr merge  42 --auto [--squash|--rebase]          # request auto-merge (Cloud: active queue)
bitbottle pr merge  42 --auto-off                          # cancel request (Cloud: remove from queue)
bitbottle pr approve   42
bitbottle pr unapprove 42
bitbottle pr diff      42                       # unified diff; pipes to pager on TTY
bitbottle pr checkout  42
bitbottle pr edit      42 [--title "x"] [--body "x"] [--remove-reviewer alice]
bitbottle pr decline   42
bitbottle pr ready     42                       # draft → ready
bitbottle pr unready   42                       # open → draft
bitbottle pr request-review  42 --reviewer alice [--reviewer bob]
bitbottle pr request-changes 42                 # Cloud only
bitbottle pr review 42 --approve                     # approve + optional body/inline comments
bitbottle pr review 42 --request-changes             # Cloud only; --body "see comments"
bitbottle pr review 42 --comment --body "x" --inline pkg/foo.go:42:nit    # PATH:LINE:BODY
bitbottle pr comment list 42 [--inline]              # --inline filters to file:line review comments
bitbottle pr comment add  42 --body "x"
bitbottle pr comment add  42 --body "nit" --inline pkg/foo.go:88 [--side new|old]
bitbottle pr comment add  42 --body "agreed" --parent 1234     # reply to thread
bitbottle pr comment edit 42 1234 --body "..."
bitbottle pr comment delete 42 1234
bitbottle pr comment resolve 42 1234                          # Cloud only
bitbottle pr comment react   42 1234 --emoji thumbs_up        # Server/DC only; add emoji reaction
bitbottle pr comment unreact 42 1234 --emoji thumbs_up        # Server/DC only; remove emoji reaction
bitbottle pr comment list 42 --reactions                      # Server/DC only; fetch & show reactions column
bitbottle pr task list   42 [--state open|resolved|all]      # Server/DC only; BLOCKER comments
bitbottle pr task create 42 --body "TEXT" [--parent COMMENT_ID]
bitbottle pr task resolve 42 TASK_ID
bitbottle pr task reopen  42 TASK_ID
bitbottle pr suggestion apply 42 COMMENT_ID SUGGESTION_ID     # Server/DC only; commit suggested change
bitbottle pr suggestion apply 42 COMMENT_ID SUGGESTION_ID --preview # show suggestion without applying
bitbottle pr activity 42                                      # PR event stream
bitbottle pr activity 42 --limit 20
bitbottle pr activity 42 --json type,actor,createdAt,detail   # structured output
bitbottle pr checks    42                                      # list CI statuses for the PR head commit
bitbottle pr checks    42 --watch [--interval 10]             # poll until all checks settle
bitbottle pr commits   42                                      # list commits in a pull request
bitbottle pr commits   42 --json hash,message,author,date     # structured output
bitbottle pr files        42                                         # list files changed in a pull request
bitbottle pr files        42 --json status,path,additions,deletions  # structured output
bitbottle pr participants 42                                         # list participants (author, reviewers, observers)
bitbottle pr participants 42 --json role,display_name,username,approved # structured output
bitbottle pr participant update 42 --user ACCOUNT_ID --approve|--unapprove|--request-changes [PROJECT/REPO]  # Cloud only; MCP: update_pr_participant
bitbottle pr update-branch 42                                  # rebase/sync PR branch onto target (Cloud merge commit; Server rebase)
bitbottle pr status [PROJ/repo]                               # show your open PRs split by role (AUTHOR / REVIEWER)
bitbottle pr reopen 42                                        # reopen a declined/closed PR
bitbottle pr default-reviewer list [PROJ/repo]               # list configured default reviewers
bitbottle pr default-reviewer add  [PROJ/repo] USER          # add a default reviewer (slug on Server, account ID/nickname on Cloud)
bitbottle pr default-reviewer remove [PROJ/repo] USER        # remove a default reviewer
bitbottle pr reviewer-group list [PROJ/repo]                 # list reviewer group conditions (Server/DC only)
bitbottle pr reviewer-group add [PROJ/repo] --name NAME --users u1,u2  # create reviewer group
bitbottle pr reviewer-group remove [PROJ/repo] NAME          # remove reviewer group by name
bitbottle pr reviewer-group remove [PROJ/repo] --id ID       # remove reviewer group by condition ID
bitbottle pr merge-preview 42                              # dry-run merge check — reports conflicts/vetoes without merging
bitbottle pr merge-preview 42 --strategy squash            # check with a specific strategy (ff|squash|merge-commit)
bitbottle pr merge-preview 42 --json                       # JSON output (can_merge, message, conflicted_files, vetoes)
```

The `pr comment list` output includes inline review comments (file:line
anchored) alongside general comments. Use `--inline` to filter to only
inline comments, or `--json inline,parentId,resolved,updatedAt` to read
thread structure and resolution state. On Server/DC `resolved` is always
`false` (resolution lives on tasks; out of scope).

`pr comment add --inline` accepts `path:line` or `path:start-end` (multi-
line ranges are Cloud-only — Server/DC anchors are single-line and the
command rejects ranges with a typed error). `--side` defaults to `new`;
pass `--side old` to comment on the removed/old side of the diff.

`pr comment resolve` is Cloud-only — Server/DC returns a typed
`host.unsupported` because resolution lives on tasks, not regular
comments.

`pr comment react` / `pr comment unreact` are Server/DC-only. Supported
emoji shortcodes: `thumbs_up`, `thumbs_down`, `heart`, `laugh`, `hooray`,
`confused`. Colon-wrapped forms (`:thumbsup:`, `:heart:`) are automatically
normalised. `pr comment list --reactions` fetches each comment's reactions
concurrently (worker pool of 4) and renders them as emoji glyphs in the
REACTIONS column (`👍×2 ❤️×1`). MCP tools: `list_comment_reactions`,
`add_comment_reaction`, `remove_comment_reaction`; `list_pr_comments` also
accepts `include_reactions: true`.

`pr task` is Server/DC-only — Bitbucket Cloud has no task (BLOCKER comment)
primitive. `pr task list` returns BLOCKER-severity comments and accepts
`--state open` (default), `resolved`, or `all`. `pr task create` creates a
BLOCKER comment (optionally threaded under `--parent`). `pr task resolve` and
`pr task reopen` toggle the comment state between RESOLVED and OPEN.
Cloud returns a typed `host.unsupported` error for resolve/reopen. MCP tools:
`list_pr_tasks`, `create_pr_task`, `resolve_pr_task`, `reopen_pr_task`.

`pr suggestion apply` is Server/DC-only — Bitbucket Cloud has no suggested-change
primitive. It calls `POST .../pull-requests/{id}/comments/{cid}/suggestions/{sid}/apply`
and the server commits the suggested change directly to the PR source branch (no local
file edits needed). Use `--preview` to display the suggestion body text without applying.
Cloud returns a typed `host.unsupported` error. MCP tool: `pr_suggestion_apply`.

`pr activity` streams all PR events (approvals, unapprovals, comments,
updates, merges, declines, rescopes) from both backends. The TTY table
shows TIME (relative), TYPE, ACTOR. Use `--json type,actor,createdAt,detail`
for structured output; `detail` carries the raw backend sub-object.
`--limit N` caps results (default: no limit). MCP tool: `get_pr_activity`.

`pr commits` lists all commits included in a pull request, paginated from both
backends. Output table: HASH (first 8 chars on TTY) | MESSAGE | AUTHOR | DATE.
Supports `--json hash,message,author,date`. MCP tool: `list_pr_commits`.

`pr files` lists all files changed in a pull request, paginated from both
backends. Cloud uses `GET /repositories/{ws}/{slug}/pullrequests/{id}/diffstat`;
Server/DC uses `GET /rest/api/1.0/projects/{ns}/repos/{slug}/pull-requests/{id}/changes`.
Output table: STATUS | PATH | +ADDITIONS | -DELETIONS. Supports
`--json status,path,additions,deletions`. MCP tool: `list_pr_files`.

`pr participants` lists all users involved in a pull request (author, reviewers,
observers) from both backends. Cloud uses `GET /repositories/{ws}/{slug}/pullrequests/{id}/participants`;
Server/DC uses `GET /rest/api/1.0/projects/{ns}/repos/{slug}/pull-requests/{id}/participants`.
Output table: ROLE | DISPLAY_NAME | USERNAME | APPROVED. Cloud `state` values
(`approved`, `changes_requested`) are normalised to uppercase; Server `status`
`NEEDS_WORK` maps to `CHANGES_REQUESTED`, `UNAPPROVED` maps to `""`. Supports
`--json role,display_name,username,approved`. MCP tool: `list_pr_participants`.

`pr participant update` updates a single participant's approval state via the
Cloud Participants API (`PUT /repositories/{ws}/{slug}/pullrequests/{id}/participants/{account_id}`).
Flags: `--user ACCOUNT_ID` (required), plus exactly one of `--approve`,
`--unapprove`, or `--request-changes`. Cloud only — Server/DC returns a typed
`host.unsupported` error. MCP tool: `update_pr_participant`.

## Flag reality check

- `pr list --state` accepts only `open`, `closed`, `merged` (no
  `all`). All `list` commands support `--limit N` (default 30) plus
  `--json`/`--jq`. `pr create` also has `--json`/`--jq`.
- No `--author`, `--mine`, or `--reviewer @me` filter — Bitbucket's
  REST API doesn't expose those.
- `pr create --head` defaults to the current local branch.
- `pr merge` supports `--merge`, `--squash`, and `--rebase` for immediate merges.
  `--delete-branch` removes the source branch on the remote after an
  immediate merge (Cloud only auto-deletes locally; Server/DC needs a
  separate `git push`).
- `pr merge --auto` requests automatic merge; strategy defaults to `merge`.
  Pass `--squash` or `--rebase` to override. On Bitbucket Cloud, it adds the
  PR to an active merge queue; the destination branch must have an active queue
  configured. Merge queues require a paid Standard or Premium plan, Pipelines,
  and queue configuration in `bitbucket-pipelines.yml`. Without an active
  queue, the command returns `pr.merge.queue_required` before submitting a merge.
- On Server/DC, `--auto` uses the classic `autoMerge` field in the versioned
  merge request to ask the server to merge when checks pass. `--auto-off`
  cancels that request. On Cloud, `--auto-off` removes the PR from its merge
  queue. Check the PR state because a queued merge may already have completed.
- On Cloud, running a regular `pr merge` when the PR is already queued
  returns `pr.merge.pending` and preserves queue membership. On Server/DC,
  a TTY prompts before cancelling automatic merge, and non-TTY cancels the
  automatic merge before submitting the regular merge.
- `pr view` shows queue membership when the provider exposes it. Bitbucket
  Cloud does not expose the queued merge strategy through the PR read API.
- `pr request-changes` is Cloud-only — Server/DC has no API for it.

## Automation pattern

Whenever the agent is feeding PR data into another step, prefer JSON:

```bash
# All open PRs as a stream of objects
bitbottle pr list --json --jq '.[]|{id,title}'

# A single PR's body for inspection
bitbottle pr view 42 --json --jq '.body'

# Conditional: merge if mergeable
bitbottle pr view 42 --json --jq '.mergeable' \
  | grep -q true && bitbottle pr merge 42 --squash --delete-branch
```

`--json` is boolean (emits the full object). Use `--jq EXPR` to filter
fields. Don't pass `--json title,body` — that's a positional arg, not a
field selector. See SKILL.md safety rule 4.

## Destructive ops

`pr merge` and `pr decline` follow the canonical destructive-op rule
in SKILL.md (safety rule 2). State the irreversible effect explicitly
("merges and deletes the source branch", "declines and cannot be
undone via the API") before asking for confirmation.

## PR default reviewers

`pr default-reviewer` manages the per-repository list of users automatically
added as reviewers when a PR is created. Both Cloud and Server/DC are
supported.

```bash
bitbottle pr default-reviewer list MYPROJ/my-service
bitbottle pr default-reviewer add  MYPROJ/my-service jsmith
bitbottle pr default-reviewer remove MYPROJ/my-service jsmith
```

- **Server/DC**: USER is the user slug (e.g. `jsmith`).
- **Cloud**: USER is the account ID (UUID) or nickname.

MCP tools: `list_default_reviewers`, `add_default_reviewer`, `remove_default_reviewer`.
Each accepts `repo` (required) and `hostname` (optional).

## PR reviewer groups (Server/DC only)

`pr reviewer-group` manages named reviewer-group conditions on Bitbucket Server / Data
Center. Each condition maps a source matcher to a set of required reviewers. Cloud returns
`host.unsupported`.

```bash
bitbottle pr reviewer-group list MYPROJ/my-service
bitbottle pr reviewer-group add  MYPROJ/my-service --name team-a --users alice,bob
bitbottle pr reviewer-group add  MYPROJ/my-service --name team-a --users alice,bob --required-approvals 2
bitbottle pr reviewer-group remove MYPROJ/my-service team-a
bitbottle pr reviewer-group remove MYPROJ/my-service --id 7
```

- `list` shows: ID, NAME, REQUIRED APPROVALS, REVIEWERS.
- `add` uses `--name` as the source-matcher label. Users are comma-separated slugs.
  `--required-approvals` defaults to 1.
- `remove` looks up by name and deletes the condition. Pass `--id` to bypass the
  name lookup.

MCP tools: `pr_reviewer_group_list`, `pr_reviewer_group_add`, `pr_reviewer_group_remove`.
`pr_reviewer_group_add` accepts `repo`, `name`, `users` (comma-separated slugs),
`required_approvals` (optional, default 1), and `hostname`. `pr_reviewer_group_remove`
accepts `repo`, `id` (numeric condition ID), and `hostname`.

## pr ready / pr unready — draft state

`pr ready PR_ID` promotes a draft pull request to open/ready-for-review state.
`pr unready PR_ID` converts an open pull request back to draft state — inverse of `pr ready`.

Both commands accept `--hostname HOST` and work on Cloud and Server/DC.

- **Cloud**: both operations issue `PUT /repositories/{ws}/{slug}/pullrequests/{id}` with
  `{"draft": false}` (ready) or `{"draft": true}` (unready).
- **Server/DC**: both operations GET the full PR body, flip `draft`, then PUT it back
  (Bitbucket Server 8.0+ required for draft support).

MCP tools: `ready_pr` and `unready_pull_request`. Both accept `project`, `slug`, `id`,
and optional `hostname`; both return the updated PR object.

## Common failures

- *PR ID exists but `pr approve` errors* → you may already be the
  author. Bitbucket forbids self-approval. Use a different account
  or skip approval.
- *`pr merge` rejects with "not mergeable"* → unresolved comments,
  failing checks, or required reviewers. Run `pr view ID --web` to
  inspect.
- *`pr request-review` adds a reviewer but they can't see it* → on
  Server/DC the username is the slug, not the display name; on Cloud
  it's the workspace member nickname.
