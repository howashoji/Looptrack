# Administration

[Guide contents](../README.md) · [Server edition](README.md) · Related: [Getting started with the server](getting-started.md) · [Updating the server and the CLI](updating.md)

An administrator is simply a user whose role is `admin`.
`looptrack setup` creates the first one.
The admin pages live under `<server URL>/admin/…`.

Admin commands (`looptrack user …`, `looptrack project …`, …) connect straight to storage. So load `LOOPTRACK_DSN` from `.env` into the environment before you run them (step 4 of [Getting started](getting-started.md)).
On a team server, run them as `docker compose run --rm --no-deps looptrack …`.

## Users

Page: `<server URL>/admin/users`

| Action | What the page lets you do |
| -- | -- |
| Add | Login (letters, digits, `. _ -`), display name, initial password, role (admin / member) |
| Change | Change role, disable / enable, reset password, reset two-factor auth, revoke access tokens |
| Project permissions | Grant or remove viewer / editor / admin per project |

- You can't change your own role or disable yourself. Any change that would leave no active administrator is refused too.
- Disabling a user ends their sessions. Their tokens stop working as well.
- Each user changes their own password, and issues or revokes their own access tokens, at `<server URL>/account`.
- When adding a user or resetting a password, you can tick "Generate the password" instead of typing one.
  The page shows the generated password once, right after the action. Copy it then and pass it on to the user over a safe channel.
  It is never written to the logs, and the database keeps only its hash.

Admin commands do the same:

```bash
looptrack user list
looptrack user add alice --name "Alice"          # prompts for the password twice
looptrack user add bob --generate                # generates the password and prints it once
looptrack user passwd alice --generate           # resets with a generated password
looptrack user disable alice
looptrack user totp-reset alice
```

## Permissions

| Role | Can |
| -- | -- |
| viewer | Read only (cannot comment or leave feedback) |
| editor | Create, comment, change status, change assignee |
| admin (project) | Write, the same as editor |

- Permissions are per project.
- A system administrator can only read projects they haven't joined. Want to write? Add yourself to the project as editor or admin.
- `<server URL>/admin/projects` lists every project's members and roles, and you can change them right there.
- If the person you remove or downgrade to viewer is assigned to open issues, you'll be asked to pick a replacement assignee.

```bash
looptrack member set demo alice --role editor
looptrack member list demo
looptrack member remove demo alice --reassign -    # leave their issues unassigned
```

## Projects

```bash
looptrack project create demo --prefix DEMO --name "Demo" --description "One-line description" --order 100
looptrack project list
looptrack project rename demo "Demo (new name)"   # change the display name only
looptrack project archive demo                    # archive ("delete" on the page)
looptrack project list --archived                 # list only the archived ones
looptrack project unarchive demo                  # restore
```

- A slug is lowercase letters, digits, and hyphens.
- `--prefix` and `--width` can't be changed later: issued IDs would break. Neither can the slug. Only the display name can change (`project rename`).
- `<server URL>/admin/projects` also lets you rename and archive each project, under "Display name and archiving". It's for administrators only.
- **Archiving doesn't erase anything.** The project drops out of the listings of the hub, the API, MCP and the CLI, and new issues, updates and comments are refused. But the issues, comments and history all stay.
  Before archiving, the page asks you to type the slug to confirm. Restore it and it's listed again, with its members and roles as they were.
  To restore, press "Restore" under "Archived projects" at the bottom of the page, or use `project unarchive`. The slug and the prefix are never reused.
- You can also register a per-project operating document. `guide` (CLI and MCP) then returns it to agents together with the common rules.

```bash
looptrack project guide set demo ./demo-rules.md --source demo-rules.md
looptrack project guide show demo
```

## Two-factor auth: required or optional

| Setting | Behaviour |
| -- | -- |
| Required | Everyone must register an authenticator app (TOTP). The first sign-in sends them to the registration page |
| Optional | Only people who registered are asked for a code at sign-in. Each user registers or removes it at `<server URL>/account` |

- You pick the initial setting in step ⑤ of `looptrack setup`.
- To change it later, use `<server URL>/admin/security` or the commands below. Turning "required" off asks for your password again, and for your code too if you registered one.
- Switching from optional to required invalidates any session that didn't pass two-factor auth.
- Registered TOTP secrets survive either switch.
- Access tokens for the CLI and MCP aren't affected.

```bash
looptrack settings two-factor              # current setting and change history
looptrack settings two-factor required
```

**If you lose `LOOPTRACK_SECRET_KEY` in `.env`, nobody's TOTP works any more.** Database backups don't include it. Keep a separate copy.

## Message retention

By default a message stops being readable after 30 days. 0 means no limit. The rows stay in the database, so removing them takes the administrative credentials.

```bash
looptrack settings message-retention       # current number of days
looptrack settings message-retention 90
```

## Memory version retention

Old versions of project memory are kept with no limit by default. Set a number of days (up to 36500) and the server deletes the content of older versions, and of deleted memories, once it has passed that age. It checks every hour.
The current version is never deleted. 0 means no limit.

```bash
looptrack settings memory-retention       # current number of days
looptrack settings memory-retention 180
```

A memory keeps the content of at most 100 versions. Past that, the oldest content goes first.

When a secret has slipped in, purge the content of that memory's versions.

```bash
looptrack purge-memory --project <slug> --kind decision --name <name> --all-versions      # only reports the count and size
looptrack purge-memory --project <slug> --kind decision --name <name> --all-versions --reason <reason> --yes
```

For a single version, pass `--version <n>` instead of `--all-versions`. `--user <login>` points at that user's personal memory.
Appended sections carry over into later versions, so purge every version when you remove a secret. If the text of the version given to `--version` is still in a later version, the purge is refused and nothing is deleted.
Each purge is recorded in `memory_purges`. Purging the current version moves the version on, so a replace based on a version read earlier is refused.
Content inside a backup has to be removed from the backup. Whether it stays in the binary log of a MySQL server that has one enabled is unconfirmed.

## Setting project rules

### require_on_close and verify

Rules are written in JSON and registered with `looptrack project rules set`.
**This command replaces the whole rule set.** Any rule missing from the file is gone.
So if you manage rules in a file, put every rule you use into it.

```json
{
  "verify": { "require_on_close": true },
  "usage": { "require_on_close": true }
}
```

```bash
looptrack project rules set demo ./demo-rules.json
looptrack project rules show demo
looptrack project rules clear demo
```

| Key | Effect |
| -- | -- |
| `verify.require_on_close` | An issue with a verify-commands section cannot be marked Done unless the latest `verify` against the current body passed completely |
| `usage.require_on_close` | When an agent marks an issue Done or Canceled, refuse if there is no token info from that conversation. The CLI attaches it automatically and retries once |
| `usage.budget` | A token budget per issue, counted in input-equivalent tokens. Each key is an issue type (`task` and the like) or `default`. Once an issue goes over, starting it or changing its status returns a note with the overrun and the command that moves it to In Review. Nothing is refused ([Token reports](../token-report.md#per-issue-token-budget)) |
| `usage.weights` | The weights used to convert to input-equivalent tokens. The defaults are input 1, output 5, cache creation 1.25 and cache read 0.1; a kind you leave out keeps its default |
| `verify.require_evidence` | On by default. An issue with a verify-commands section can't be marked Done unless the latest `verify` record for the current body carries an attachment. Set it to `false` and you get a note instead of a rejection ([Daily use](../daily-use.md#attachments-evidence)) |
| `verify.require_red_first` | Off by default. Turn it on and an issue whose type is in `verify.red_first_types` can't be marked Done unless at least one command in its verify-commands section has a red record (a failure recorded with `looptrack issue verify <ID> --expect-fail`) followed by a `verify` where it passed. Red and green are matched by the command string. `--override` with a reason lets it through |
| `verify.red_first_types` | The types `require_red_first` covers, as an array. Left out, it is `["bug","test"]`. `looptrack project rules set` rejects a type that does not exist |
| `verify.repeat_fail_threshold` | 3 by default, and it applies even to a project with no rules set. When the same command fails this many times in a row in ordinary `verify` records, the verify response carries a notice to move the issue to In Review and ask a person. Nothing is rejected. `looptrack project rules set` rejects a value below 1, a value above 200 and one that is not an integer ([Daily use](../daily-use.md#the-verify-commands-section)) |
| `session.digest_required` | Off by default. When on, the Stop hook of the loop kit requires, whatever the handoff backend, that an In Progress issue held by the session has a session digest newer than the finished work (send one with `looptrack session digest <ID> -`) before the session may end. The server itself rejects nothing for this rule; the value reaches the hook through the `session_digest_required` key of the summary response |
| `session.transcripts` | Off by default. When on, users may store their conversation transcripts with an AI on this project's server (`looptrack session transcript push`); when off, registering a transcript and adding to one are rejected (reading and purging what was sent still work). For the hook to send them automatically, the user must also set `LOOPTRACK_SESSION_TRANSCRIPTS=1` on that machine. Only the owner can read a stored transcript. The value reaches the client as `transcripts_enabled` in the responses of registering a transcript and adding a chunk |
| `decision.requests` | Off by default. When on, an agent session can ask a person to decide (`looptrack decision ask` and the MCP tool `decision_ask`), and the answer reaches that session through the hooks and MCP responses. Only the named answerer can answer. They usually answer the agent's question in the prompt, and a loop kit hook records it; otherwise they answer from the decision request inbox on the web. When off, new requests are rejected and nothing is delivered through the hooks or added to MCP responses. The remaining requests can still be read, withdrawn and answered, and reading one with `decision_status` still records delivery ([Daily use](../daily-use.md#decision-requests)) |
| `stages.view` | Off by default. When on, each issue's stages (whether it has passed red, implement, green and so on) can be read with `looptrack issue stages <ID>` and the MCP tool `issue_stages`, and the dashboard gets a Stage progress section. Stages are derived at read time from decision answers, verify records and commits, so there is no field that holds them. When off, reading stages is rejected and the section is not shown ([Daily use](../daily-use.md#a-typical-day)) |
| `vcs.facts` | Off by default. When on, PR, CI and merge facts read by the local `looptrack` with gh and git are recorded on issues and can be read (`looptrack vcs sync`, `record` and `show`, and the MCP tool `issue_vcs`). The loop kit's hooks read them again in the background after a push or a `gh pr` operation. The server never contacts GitHub, so a fact stays as a report with its source (`gh`, `git` or `manual`). CI results are accepted only when read with gh. When off, both sending and reading are rejected ([Daily use](../daily-use.md#pr-ci-and-merge-facts)) |
| `gates.enforce` | Off by default. When on, moving an issue to Done requires the evidence for the stages set for its flow type; without it the move is refused with the next step for each missing stage. `gates.require` changes the stages per flow type. A flow type takes at most one human-approval stage (`solution`, `design` or `plan`), and `bug` and `docs` take none. Requiring an approval stage needs `decision.requests` on as well (with it off, saving is refused). For a flow type that requires an approval stage, the loop kit's hook stops edits before the approval ([Daily use](../daily-use.md#gates-per-flow-type)) |
| `comment.reject_secret` | On by default. A comment (including the comment that comes with a status change) whose text holds something that looks like a secret (`token=…`, `Bearer …` and the like) is rejected; only the line number and the matching rule are shown, never the value. Set it to `false` to save the comment and return a note instead. A session digest is rejected whatever this rule says |

Unknown keys and misspellings are rejected at registration.
Every override (`--override "reason"`) is recorded on the server.

A rule that is off by default can stay off everywhere after an upgrade without anyone noticing.
So when such a rule is off in every project that isn't archived, the server says so, with how to turn it on.
You see it in the server's startup log, at the top of `<server URL>/admin/projects`, and in the output of `looptrack features` (run on the server; `install.sh --upgrade` runs it for you).
Today this covers `session.transcripts`, added in 1.1.0, and `decision.requests`, `stages.view`, `vcs.facts` and `gates.enforce`, added in 2.0.0.
A project created on 2.0.0 or later starts with `decision.requests`, `stages.view` and `gates.enforce` already on (see "Rules a new project starts with" below), so the notice for those three goes away once one such project exists.

```bash
looptrack features    # for each feature that is off by default, how many projects have it on (the exit code is always 0)
```

### Rules a new project starts with

From 2.0.0, a new project starts with three rules turned on: `decision.requests`, `stages.view` and `gates.enforce`.
That holds however the project is made: `looptrack project create`, the MCP tool `create_project`, `<server URL>/admin/projects`, or the first project that `looptrack setup` and the desktop app create.
The approval stages of the gates pass on an answer to a decision request, so the two come on together.
`vcs.facts` and `session.transcripts` stay off, because they send things from your machine and that is for you to decide.

```json
{"decision":{"requests":true},"stages":{"view":true},"gates":{"enforce":true}}
```

Projects that already exist keep their rules as they are. The upgrade adds nothing to them.
To use the 2.0 defaults on one of them, add the snippet above to its rules with `looptrack project rules set` (see [Moving from 1.x to 2.0](updating.md#moving-from-1x-to-20)).
To go back to the 1.x behavior on a new project, run `looptrack project rules clear <slug>`, or set rules without these keys.

### irreversible (commands that cannot be undone)

`irreversible` registers, as regular expressions, the shapes of commands that cannot be undone and that the agent must not run on its own: a production deploy script or a database migration, say.
The server does not judge them. The git guard of the loop kit (a PreToolUse hook) stops a matching Bash command or asks for confirmation.

```json
{
  "irreversible": [
    { "pattern": "^deploy/deploy\\.sh\\b", "message": "The user runs production deploys themselves." },
    { "pattern": "^gh release create\\b", "decision": "ask" }
  ]
}
```

```bash
looptrack project rules set demo ./demo-rules.json
```

| Field | What it does |
| -- | -- |
| `pattern` | Required. A Go regular expression (RE2). The command is split into simple commands and matched without an anchor, so add `^` to tie it to the start |
| `decision` | `deny` or `ask`. Left out, it is `deny`. In a bypass permissions session `ask` goes through unconfirmed |
| `message` | Optional. Text added to the reason when the command is stopped |

Up to 50 entries can be registered, and `pattern` and `message` take up to 500 characters each.
`looptrack project rules set` rejects an invalid regular expression and a pattern that matches the empty string (`a*`, say), since that would stop every command.
A pattern that matches anything, such as `.` or `\w`, can still be registered, and once it is, every command is stopped.
The agent's machine reads the patterns from a copy of the summary response. After a rule change, the old patterns apply until the agent's session next fetches the summary.
How it behaves and its known gaps are in [Agent-specific notes](../ai-agents.md#stopping-commands-that-cannot-be-undone-loop).

## Attachment limits and purging

On the admin screen's attachment page (`<server URL>/admin/attachments`) you change the attachment limits, see how much each project uses, and purge files.
How people attach files is in [Daily use](../daily-use.md#attachments-evidence).

- There are two limits, per file (20MiB by default) and per project (1GiB by default, counting attachments that aren't purged), shared by every project. A change takes effect from the next attachment without a restart, and the record shows who made it.
- When you raise the per-file limit, raise the body limit of the proxy in front too (`client_max_body_size` in nginx, for example). A request the proxy stops gets a 413 before it ever reaches the server.
- Purging is the way out when someone attaches a secret by mistake. It deletes the file itself and records the reason and who did it.
  The record of the file name and size stays, and reading it says "purged". Other attachments pointing at the same content are purged along with it, and none of it can be undone.
- If the purged file is also in a backup, delete it from there too.

### Where attachments live and backups

The files go on the server's disk and their records go in the database. **Backups come in three parts, the database, the attachment directory and the transcript directory**, and you take the database first (the transcript directory is under "Where transcripts live" below).

| How it runs | Attachment directory |
| -- | -- |
| install.sh (systemd) | `/var/lib/looptrack/attachments` |
| compose from `looptrack setup` | `<dir>/data/attachments` (the same with MySQL as the store) |

The database backup that install.sh's `--upgrade` takes doesn't include attachments.
`looptrack export` writes the attachment files and a manifest too, and `looptrack verify-files` checks that the files match the manifest. Still, `looptrack import` doesn't carry attachments, so take backups in the three parts.
How to take and restore backups, and `looptrack repair-attachments`, which finds where the database and the directory disagree, are in ["Where attachments live and backups" in DEPLOY.md](../../server/DEPLOY.md), written for operators.

## Transcript limits and usage

Users can carry their conversation transcripts with an AI to another machine of theirs ([Carrying the raw transcript](../ai-agents.md#carrying-the-raw-transcript)). It works only in a project where the project rule `session.transcripts` is on.
On the admin screen's "Transcript management" page (`<server URL>/admin/transcripts`, opened from "Transcripts" in the user menu at the right end of the header) you change the limits and the retention, and see how much each user uses.

- There are two limits, per chunk (the uncompressed size; 32MiB by default) and per user (the total that isn't purged; 2GiB by default). The retention is a number of days since the last upload (90 by default; 0 for no limit). All of them are shared by every user; you enter the limits in MiB and the retention in days.
- A new value takes effect from the next upload, with no restart. The retention is applied by the hourly housekeeping, which deletes the content of conversations past it. Each change is recorded with the old and new values and who made it.
- The usage table shows only the number of transcripts and the space used (and its share of the limit) per user. It never shows their contents, titles, file names or session ids. Administrators cannot read transcripts through the screens or the API either.
- The page has no purge button. Transcript content is deleted by its owner (`looptrack session transcript purge`), when the retention runs out, and by an operator (`looptrack purge-transcripts` below).
- When you raise the per-chunk limit, raise the body limit of the proxy in front too (["Proxy limits in front" in DEPLOY.md](../../server/DEPLOY.md), written for operators).
- `looptrack check-proxy` tells you whether the proxy in front lets a chunk of the default size (32MiB) through. It sends that much data without credentials to the transcript route under your public URL, and nothing is stored. `install.sh` runs it after installing and after `--upgrade`; to run it by hand, pass the public URL, as in `looptrack check-proxy --url https://example.com/looptrack`. A proxy that answers before reading the whole body (one that stops on the bytes read, such as Caddy's `request_body`) can't be fully checked this way.
- A chunk the proxy stops never reaches the server, so it leaves nothing in the server's log. The user sees it instead: `push` and the summary at session start say that the reverse proxy in front stopped the request at its body size limit (HTTP 413), and that only the server's administrator can fix it.

### Where transcripts live

The content goes on the server's disk and the records go in the database. The directory is separate from the attachment directory.

| How it runs | Transcript directory |
| -- | -- |
| install.sh (systemd) | `/var/lib/looptrack/transcripts` |
| compose from `looptrack setup` | `<dir>/data/transcripts` |

- The environment variable `LOOPTRACK_TRANSCRIPT_DIR` changes the directory. When the transcript directory and the attachment directory are one inside the other (or the same), only transcripts stop working, and this page shows a warning.
- The content is plain text after masking and path rewriting, and is not encrypted. Anyone who can read the directory or its backups can read the contents.
- For backups, take the database first, then copy the attachment and transcript directories. Delete purged content from the backups too.
- Operators find where the database and the directory disagree with `looptrack repair-transcripts` (with no arguments it only reports; `--apply` deletes content nothing points at). This and taking backups are in ["Where attachments live and backups" in DEPLOY.md](../../server/DEPLOY.md), written for operators.
- The only way an operator deletes another user's transcripts is `looptrack purge-transcripts --user <login> [--transcript <id>] --reason <text> --yes` (the admin screen has no purge button). Without `--yes` it only shows how many would be purged and their size, and changes nothing. With `--yes` it deletes the content and records the purge with cause `operator`.

## Token reports

Agent token usage piles up on the server, per issue and per stage.
What gets recorded, how it's added up, how the report is made: it's all in [Token reports](../token-report.md).
You can aggregate it by period, produce a PDF report, and record it in a ledger.

1. On the project board (`<server URL>/p/<slug>/`), open "Token report" from "More" on the bar and request a report for a period
2. The request shows up at the end of `summary`. In a project with the `token-report` skill, just ask the agent to "create the token report". It goes all the way through aggregation, text, PDF, and ledger entry (`looptrack issue init` installs the skill for Claude Code at `.claude/skills/token-report/SKILL.md`; the PDF is made with `looptrack report pdf`)
3. To aggregate by hand, use these commands

```bash
looptrack issue usage requests                             # report requests made in the web UI
looptrack issue usage report --since-last --json > r.json  # usage since the last report (or --from / --to)
looptrack issue usage report --since-last --xlsx r.xlsx    # the same, as a spreadsheet
looptrack issue usage ledger add "2026-09" --from-report r.json --note report.pdf   # record in the ledger (cannot be undone)
looptrack issue usage ledger list
looptrack issue usage missing --all-users                  # agent operations without token info, and the coverage rate
```

- Build the PDF with `looptrack report pdf --report summary.json --content body.json --out report.pdf`. A Japanese font is built in.
- Prompt texts (task names) aren't sent by default. You can switch this per project at `<server URL>/admin/projects`.
