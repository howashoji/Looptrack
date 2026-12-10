# Daily use

[Guide contents](README.md) · Previous: [Getting started with the server](server/getting-started.md) · [Getting started with the desktop app](desktop/getting-started.md) · Next: [Agent-specific notes](ai-agents.md)

This page uses CLI commands.
But the MCP tools do the same things (`create_issue`, `next`, `add_comment`, `set_status`, and so on), and the server applies the same checks either way.

## Your first loop

Once your agent is connected ([server](server/getting-started.md), [desktop app](desktop/getting-started.md)), both editions take the same path. Run one loop from start to finish.
The commands below run in a terminal where `LOOPTRACK_API_URL` and `LOOPTRACK_PROJECT` point at your server and project. Step 9 of [Getting started with the server](server/getting-started.md) sets them; for the desktop app, see [Use the CLI](desktop/using.md#use-the-cli). The examples use the project `demo`, whose ID prefix is `DEMO`.
Rather not use a terminal? Ask your agent to file the issue as well.

File your first issue and walk through one turn by hand.

```bash
looptrack issue new "Write an overview in README" --type task --body "$(cat <<'EOF'
Write a three-line overview of this repository in README.md.

## 受け入れ条件

- [ ] README.md exists
- [ ] It has three lines of overview

## 検証コマンド

- `test -f README.md`
- `test "$(grep -c . README.md)" -ge 3`
EOF
)"
looptrack issue next
```

`next` moves `DEMO-0001` to In Progress and shows its body and acceptance criteria.
`## 受け入れ条件` (acceptance criteria) and `## 検証コマンド` (verify commands) are the section headings the server looks for. You can write them in English instead: `## Acceptance criteria` and `## Verify commands` (case does not matter).
From here on, it's the agent's turn.
Open Claude Code and ask:

> Take the next issue and do one full loop. Verify the acceptance criteria before you close it.

The agent does the work, runs the verify commands with `verify`, records the results, and closes the issue.
Last, check the result yourself:

```bash
looptrack issue show DEMO-0001
looptrack issue verify DEMO-0001 --last
looptrack issue summary
```

If `show` lists the comments and the status is Done, your first loop is complete.
The same issue is in the browser too, on the project's page (`<server URL>/p/demo/`).
Select its card and the detail opens, with the comments, the verify result and the attachments in order.

![The detail of DEMO-0001, Done: the plan comment, the verify result, the closing comment and the attached full output](images/en/issue-done.png)

PowerShell has no here-documents. Write the body to a file and pass it with `--body (Get-Content -Raw body.md)`.

## A typical day

1. When an agent session starts, a hook shows the agent the `summary` (all three loops)
2. If anything is waiting for you (②) or an outside reaction is unanswered (③), the agent raises it first. It records your answer as a comment
3. The agent picks up work with `next` and repeats work → verify → close
4. Anything that needs a decision collects In Review. Answer them in one batch, whenever it suits you
5. When you hear how people are using the product, tell the agent so it records the reaction on the issue

The board in the browser puts issues in a column per status. The In Review column holds what is waiting for you.

![The board: columns from Backlog to Canceled, with cards marked ready, feedback or waiting](images/en/board.png)

Three tabs sit at the top of the project pages: Board, Dashboard and Decision inbox. The tab for the page you are on is underlined.
Each card in the project list also has a Dashboard link.
On the project list page (the hub), a summary across every project you belong to sits above the cards, in four sections. Projects you have not joined are left out, for administrators too.

- Your work: the counts of decisions waiting, reviews waiting and unanswered feedback, one row per project. They are counted the same way as on the cards and take you to the same places. The link at the bottom of the section opens the inbox for all projects ([Answering in the inbox](#answering-in-the-inbox))
- Work in progress: the issues In Progress, and the sessions that are working or waiting for a reply. The state of a session waiting for a reply links to that project's inbox, and a working one links to the presence page
- Open bugs: the bugs that are not closed
- Recent activity: the 8 most recently updated issues, closed ones included

Work in progress and open bugs list up to 8 issues, highest priority first, and show the rest only as a count (and N more).
The summary is read again every 20 seconds. When a project could not be read, its name appears above the sections and the rest is shown.

![The project list page. Above the demo card sit the Your work, Work in progress, Open bugs and Recent activity sections](images/en/hub.png)

A project with at least one decision waiting, review waiting or unanswered feedback gets a colored frame and a count for each kind on its card, and moves to the top of the list. Each count takes you to the inbox, the board or the outside reactions section of the dashboard. Decisions waiting is counted the same way as the dashboard tile.
The Dashboard opens the state of the loops on one page. It lists the issues in progress and ready to start, the In Review issues with how long each has waited, unanswered feedback, and the sessions with their state (working, waiting for a reply or stopped). An issue that has waited more than 48 hours gets a mark, by the same rule as `summary`. The last section shows three baseline figures for the last four completed weeks. The page only reads the records, so nothing can be changed from it.
The At a glance section at the top shows number tiles and a breakdown of the open issues. The five tiles count decisions waiting, reviews waiting, in progress, ready to start and open bugs, and each one takes you to the inbox, the board or the matching section.
Decisions waiting is the number of decision requests in the inbox still waiting for an answer, for everyone. The breakdown is a stacked bar of the open issues by status, type and priority.
The next section draws issues opened and closed over the last 8 weeks as lines, plus the number still open at the end of each week. Each point carries its number, and Show the numbers in a table opens the same figures.
After that, the Your work section lists the decision requests waiting for your answer ([Decision requests](#decision-requests)).
The Measurements section shows the wait time and the In Review time as gauges of the median. The right end of each gauge is the 90th percentile of the period. AI time has no distribution, so only its value is shown.
Below it, a bar chart shows the tokens used per day in the period, counted the same way as the token report.
The chart figures are recounted every 10 minutes. A section with no records shows a line saying so instead of a chart.

![The dashboard: at a glance, opened and closed over the last 8 weeks, your work, the current loop, stage progress, waiting for a person, outside reactions, sessions, and measurements with tokens used per day](images/en/dashboard.png)

In a project with the project rule `stages.view` turned on, a Stage progress section follows Current loop ([Admin guide](server/admin.md#setting-project-rules)).
For the top five issues in progress it shows the flow (bug, feature, documents and small fixes, or irreversible operation) and its stages (red, implement, green and so on) from left to right.
Each row carries a progress bar with one segment per stage, and a line giving how many stages have passed and the current one. Open Show each stage in a table to read the state of each stage.
Each stage reads passed, current, not yet, no evidence source, or current (no evidence source).
The server derives the stages from decision answers, verify records, commits and PR, CI and merge facts, so neither an agent nor a person can mark a stage as passed by hand.
The CI, PR and merge stages are judged only in a project that also turns on the project rule `vcs.facts`; elsewhere they show no evidence source. How the facts come in is under PR, CI and merge facts below.
If the stages cannot be read, this section says so and the other sections are still shown.

To look at one issue, run `looptrack issue stages <ID>`. It prints whether each stage was passed and the evidence for it (the name of the table that holds the record, and the record's ID).
An agent reads the same thing with the MCP tool `issue_stages`.

Want to check things yourself? These commands help:

```bash
looptrack issue summary                    # the three-part summary
looptrack issue list --status "In Review"  # waiting for a person
looptrack issue list --has-feedback        # issues with unanswered reactions
looptrack issue ready                      # ready to start
looptrack issue list --assignee me         # assigned to you
```

## How big an issue should be

- One issue = something one piece of work can close. That's the unit you can finish by checking every acceptance criterion.
- Rule of thumb: one session, one issue.
- Make a large goal an `epic` or `requirement` and list `task`s under it. By default `next` never picks an epic, and it won't pick a parent whose children are still open either.
- File bugs, separate problems, and open questions as soon as you find them. Don't let them live only in chat.
- Types are `requirement` / `design` / `task` / `bug` / `test` / `epic`. Priorities run from `P0` (right now) to `P3`.

```bash
looptrack issue new "Add a show/hide toggle to the password field" --type task --priority P2 \
  --labels "ui,login" --traces DEMO-0003 --body "$(cat <<'EOF'
Users often mistype their password, so let them see what they are typing.

## 受け入れ条件
- [ ] Clicking the eye icon shows the password in plain text
- [ ] Clicking it again masks it
- [ ] All existing end-to-end tests pass
EOF
)"
```

The `--body` text goes into the issue's description section. If it contains a `## 受け入れ条件` section, that becomes the acceptance criteria as written.
Passing a body through the shell? Wrap it in a quoted here-document (`<<'EOF'`).
Inside double quotes, the shell runs backticks and `$( )`, and that corrupts the text.

## Writing acceptance criteria

Acceptance criteria are what the agent checks, one by one, before marking an issue Done.
So write them in a form you can test. That's the whole point.

| Weak | Better |
| -- | -- |
| Make it faster | The list renders 1,000 rows within 500 ms |
| Make it easier to use | You can save in three clicks or fewer |
| Make it work properly | `make test` passes and there are at least two new tests |

- They go under the `## 受け入れ条件` heading in the body, as a checkbox list.
- Steer clear of vague words such as "fast" or "easy".
- Anything that needs human eyes is decided by a person through In Review.

## The verify-commands section

Give the body a `## 検証コマンド` section, and `verify` runs those commands on your machine and records the result on the issue.

```markdown
## 検証コマンド

- `make lint`
- `make test`
```

A fenced code block works too.

- One command per line. Line continuations (a trailing `\`) and here-documents aren't supported. Need several lines? Put them in a script and call that.
- Inside a code block, lines starting with `#` are skipped. Outside a code block, only list items that are entirely inline code are read.
- Limits: 20 commands, 1,000 characters per command.
- Commands run in order from the git root. A failure doesn't stop the rest.
- Each command gets up to 600 seconds, and the whole run 1,800 seconds (`--timeout`, `--total-timeout`).
- On Windows this needs Git Bash. Commands run under `bash -c`, and there's no fallback to `cmd.exe` or
  PowerShell, because a POSIX command line would mean something else there. Install Git for Windows
  (`winget install --id Git.Git -e`). `looptrack doctor` tells you whether it found a shell.

```bash
looptrack issue verify DEMO-0004 --list   # show the commands and the latest record without running
looptrack issue verify DEMO-0004          # run and record (0 all passed, 1 some failed, 2 no section)
looptrack issue verify DEMO-0004 --last   # show the latest record with output
looptrack issue verify DEMO-0004 --expect-fail   # run before the fix and record the failures as red (0 recorded, 3 when nothing failed and nothing was recorded)
```

Editing the body invalidates earlier records.
In a project with `verify.require_on_close`, you have to run `verify` again after editing before the issue can be marked Done.

`--expect-fail` keeps a record that the commands were red before the fix and turned green after it.
When a command fails, the run is recorded as red before the change. When no command failed (fail or timeout), nothing is recorded and the exit code is 3.
A red record does not count as the latest verify, so `--last` and `verify.require_on_close` behave as before.
In a project with `verify.require_red_first`, an issue of type bug or test can't be marked Done unless at least one command was red first and green after ([Admin guide](server/admin.md#setting-project-rules)).

When the same command keeps failing, a notice appears right after the line that confirms the record. By default it appears at the third failure in a row, and `verify.repeat_fail_threshold` changes the count.
The notice names the command, the count and `looptrack issue status <ID> "In Review" --comment "…"`. Stop adding fixes, move the issue to In Review and ask a person to decide.
The notice blocks nothing: the record is kept and whether the issue can be marked Done does not change. The count starts over when that command passes and when the issue moves to In Review.

The server finds the sections by their headings. Write them as `## Verify commands` and `## Acceptance criteria` (case doesn't matter), or in Japanese as `## 検証コマンド` and `## 受け入れ条件`.

## The change-scope section

Write a `## Change scope` section in the body, and the loop hook asks the user before a session working on that issue edits a file outside the scope.

```markdown
## Change scope

- touch: `internal/domain/**`, internal/service/date*.go
- do not touch: internal/store/migrations/**
```

- Write paths from the top of the worktree. Separate them with "," (or the Japanese "、"); backquotes around a path are dropped when read.
- `**` matches any number of directory levels, and `*` and `?` match within one level. A path with no wildcard, and a path ending in `/`, also match everything under it.
- A path containing `..` cannot be used. The reason for any word that could not be read is shown in the output of `next`.
- A path with parentheses or square brackets (`app/(admin)/**`, `app/[id]/**`) is read as written.
- A word containing a space or a full-width parenthesis is taken as a trailing note, and the whole word is not read as a pattern. `internal/** (to discuss)` shows the reason in `next`, and the path does not take effect either.
- `**` works only as a whole level. A note attached right after `**`, as in `internal/store/**(to-discuss)`, is reported as an error in `next`. A note in half-width parentheses attached to any other level with no space is read as part of the path. Put notes on a line of their own.
- `none` (and the Japanese `なし`) is read as an empty entry.
- The Japanese heading is `## 変更範囲`, with the lines `触る:` and `触らない:`.
- On macOS and Windows, upper and lower case are not distinguished.

Once you start the issue, the scope is shown in the output of `next`, after the verify commands. After changing the scope, send the body with `looptrack issue push`. The new scope applies from the next edit.
What is confirmed and what goes through is in [Agent-specific notes](ai-agents.md#confirming-edits-outside-the-change-scope-loop).

## Attachments (evidence)

You can attach the evidence of a check to an issue as files.
That means the full test output, screenshots of the screens, generated reports and the like. The file itself stays on the server along with who attached it and when, so there's no need to settle for a path written in a comment.

```bash
looptrack issue attach DEMO-0004 screenshot.png report.html   # attach and print the attachment IDs
looptrack issue comment DEMO-0004 "Fixed the screen" --attach after.png
looptrack issue verify DEMO-0004 --attach-output              # put the full, untruncated output on the verify record
looptrack issue verify DEMO-0004 --attach coverage.html       # put other files on the record too (repeatable)
looptrack issue attachment get 12 --out ./evidence/           # save an attachment's body here (never overwrites an existing file)
```

- An agent can't send a file through the MCP tools. It sends it with the CLI's `issue attach` and passes the IDs that come back in `attachments` of `report_verify` or `add_comment`. The guide and the MCP instructions tell the agent to do exactly that.
- `issue attachment get <attachment ID>` saves the body to the file's own name in the current directory, or to `--out` (an existing directory gets the attachment's name inside it). It never overwrites an existing file, and it checks the saved bytes against the sha256 the server recorded and saves nothing if they differ. A purged attachment prints the reason and exits with 1.
- In the browser, the comment box takes a file three ways: pick it, drag and drop it, or paste a screenshot. The drawer lists the attachments, and images show right there.
- If a text file holds something that looks like a secret (the shape of a token or a password), the CLI stops without sending any of the files. The server can't mask what's inside.
- gzip (`.gz`, `.tgz`), zip and tar are expanded in memory by the CLI, and every file inside gets the same check. The reason it stops names the archive, the path inside it and the line. Archives are expanded two deep (a `.tar.gz`, a `.gz` inside a zip and the like). The limits per attachment are 64 MiB expanded in total and 10,000 files inside; an archive over a limit, a broken one that can't be read, or one nested deeper can't be checked, so the CLI doesn't send it. Other binary files (images, PDF, xz, bzip2, 7z and the like) are sent without their contents being checked. To attach compressed text, use one of those three formats, or attach the text as it is.
- Attachments can't be deleted. If you attached a secret by mistake, ask an administrator to purge the file ([Administration](server/admin.md#attachment-limits-and-purging)).
- By default the limits are 20MiB per file and 1GiB per project.

Here an agent has attached a screenshot of the screen it built and is asking for a decision In Review.

![The detail of an issue In Review: a "Needs your decision:" comment, and the attached image shown in place](images/en/in-review.png)

**Marking an issue Done needs evidence by default.**
On an issue whose body has verify commands, the server rejects Done unless the latest verify record for the current body carries an attachment. It rejects a missing record too.
Run `verify` with `--attach-output` or `--attach` and it goes through. An attachment added with `issue attach` alone isn't on the verify record, so it doesn't count.
To turn this off for a project, set the project rule `verify.require_evidence` to `false` ([Administration](server/admin.md#setting-project-rules)).
A bug without verify commands isn't rejected. Move it to In Review or Done with neither an attachment nor a verify record, and a note line comes back.
Attach a file with `issue attach`, or write the section and record it with `verify --attach-output`, and the note stops.

## Comment types

Comments are append-only. Nobody can edit or delete them.
What a comment means comes from its leading keyword.

| Starts with | Written by | When | Example |
| -- | -- | -- | -- |
| (nothing) | agent or person | as soon as a cause, decision, or plan is known | `Cause: the date conversion ignored the time zone. Fix: store in UTC` |
| `Decision:` (`判断:`) | the agent, recording a person's answer | the answer to an In Review item is an approval or instruction | `Decision: This wording is fine. Mark it Done` |
| `Changes requested:` (`差し戻し:`) | the agent, recording a person's answer | the answer asks for rework | `Changes requested: Put the button top right and match the existing colour` |
| `Feedback:` (`フィードバック:`) | the agent, recording what it was told | a participant or tester reacted | `Feedback: Tester A (18 Sep, while saving) could not find the save button` |
| `Session digest:` (`セッション要約:`) | the agent (sent with `looptrack session digest`) | before switching machines, or at a break in the work | `Session digest: home-mac` (the CLI adds the header lines) |

- Put the keyword at the very start, with no leading spaces or line breaks. Case doesn't matter for the English keywords. The Japanese keywords also accept a full-width colon (`：`).
- On `判断:`, move the issue to Done (`close --comment "判断: …"`). On `差し戻し:`, move it to Todo (`status <ID> Todo --comment "差し戻し: …"`).
- A `フィードバック:` comment counts as answered once a comment without a keyword, or a status change, follows it.
- A `Session digest:` comment hands the context of the work to a session on another machine, and does not count as an answer to `フィードバック:`. How to write and read one is in [Working with several people and machines](ai-agents.md#session-digests).
- `looptrack session transcript`, which carries the transcript itself to another machine of yours, leaves no comment. How to use it is in [Carrying the raw transcript](ai-agents.md#carrying-the-raw-transcript).
- A comment that looks like it carries a credential (`token=`, `Bearer …`, a private key and the like) is refused with 422 `comment_secret`, whichever way it is sent. The reason names only the line number and the rule. Replace the value with `***` and send it again. This is the project rule `comment.reject_secret`, on by default ([Administration](server/admin.md#setting-project-rules)).
- Don't save it all up and write only the conclusion at the end. Write the cause when you find it, and the history survives even if the work stops half-way.

```bash
looptrack issue comment DEMO-0004 "Cause: the date conversion ignored the time zone. Fix: store in UTC"
looptrack issue status DEMO-0004 "In Review" --comment "Please decide: two wordings prepared, A or B?"
looptrack issue close DEMO-0004 --comment "判断: A approved. All three acceptance criteria checked"
looptrack issue status DEMO-0004 Todo --comment "差し戻し: Use B, and match the existing button colour"
looptrack session digest DEMO-0004 digest.md   # send a session digest (- reads standard input)
looptrack session pull DEMO-0004               # write the latest digests to .claude/.looptrack-work/DEMO-0004-digest.md
looptrack session transcript push              # send the current session's transcript to your own store (--dry-run: counts only)
looptrack session transcript list              # list your transcripts
looptrack session transcript pull 42           # place it on another machine under a new session id and show the fork command
looptrack session transcript purge 42          # purge a transcript's content (cannot be undone)
```

## Assignees

Each issue has one assignee.
Why? So several people, or several agent sessions, don't end up working on the same issue at once.

- Moving an issue to In Progress makes you the assignee if nobody is assigned.
- An issue assigned to someone else can't be moved to In Progress or have its body edited (the server refuses). Ask them in a comment instead.
- To take it over, check with the assignee first, then add `--override "reason"`. The reason is recorded.
- `next` only picks issues assigned to you or to nobody.

```bash
looptrack issue assign DEMO-0004 me                          # assign to yourself (- to unassign)
looptrack issue assign DEMO-0004 alice --override "Taking over while Bob is on leave"
looptrack issue new "…" --assignee me                          # assign when filing
```

## Waiting on other issues (blocked_by)

When an issue has to wait for another to finish, put that other issue in `blocked_by`.
Until the blocker is Done or Canceled, the issue won't appear in `ready` or `next`.
Just writing "waiting" in a comment? That doesn't do it.

```bash
looptrack issue new "Build the checkout page" --type task --blocked-by DEMO-0010,DEMO-0011
```

## Requirements and traces

`traces` points to the requirement issue that this issue fulfils.
Give `design` / `task` / `test` / `bug` issues `--traces <requirement ID>`.

- Only IDs of issues that exist go in `traces`.
- IDs from documents such as specs (e.g. `FR-001`) go in `--refs`. `list --ref FR-001` looks them up in reverse.
- `matrix` prints the requirement → design → implementation → test table, plus warnings.

```bash
looptrack issue new "End-to-end test for the login page" --type test --traces DEMO-0003
looptrack issue matrix
```

The trace view in the browser shows the same table.

![The trace view: from requirement DEMO-0002 to its design, implementation and test issues, each with its status](images/en/trace.png)

When every issue tracing a requirement is closed, the close response says so ("Every child of requirement <ID> is finished").
That's your cue. Check the requirement's acceptance criteria, and if they're met, close the requirement too.

## PR, CI and merge facts

In a project with the project rule `vcs.facts` turned on, PR, CI and merge facts can be recorded on issues ([Admin guide](server/admin.md#setting-project-rules)).
The local `looptrack` reads the facts. It reads them with gh and git and sends them to the server, which never contacts GitHub.

With the loop kit installed, the facts usually come in without any command from you.
A hook reads them again in the background when `git push`, `gh pr create`, `gh pr merge` or `gh pr checks` succeeds, and when the fetch at the start of a session succeeds.
The hook reads them only when the remote points at `github.com` or at the host in the environment variable `GH_HOST`, and only when you are on a branch.
If gh is not found, the agent is told in one line. The work still goes on, and only the merge SHA git can tell is sent.

To read them again or add one by hand, use these commands:

```bash
looptrack vcs sync                                    # read again from the local git and gh and send (the server picks the issue)
looptrack vcs sync DEMO-0012                          # send, naming the issue to link
looptrack vcs record DEMO-0012 --pr https://gitlab.example.com/group/app/-/merge_requests/7
looptrack vcs record DEMO-0012 --merge 3f9c2a1b7d4e   # record a merge SHA by hand
looptrack vcs show DEMO-0012                          # the recorded PRs, CI and merges, with their source
```

- Without an issue, the server links a fact by the ID in the branch name, then by the issue the session that sent commits to that branch had In Progress, then by an ID in the PR title or a commit subject. A fact that matches none of them is not recorded.
- On a host other than GitHub, gh is not used, so add the PR with `vcs record --pr`.
- git alone cannot tell a fast-forward, squash or rebase merge. When gh cannot read it, add it with `vcs record --merge`.
- CI results are accepted only when read with gh. There is no way to enter one by hand.

Each record keeps its source (`gh`, `git` or `manual`).
Still, a fact is what the local machine reports, and the server does not check that it is genuine. A fake gh can send fake facts, so read the records as reports.
An agent reads the same records with the MCP tool `issue_vcs`. The records are the evidence for the CI, PR and merge stages of an issue.

## Decision requests

In a project with the project rule `decision.requests` turned on, an agent can stop and ask a person to decide ([Admin guide](server/admin.md#setting-project-rules)).
The person usually answers the agent's question right in the prompt, and the answer reaches the session that asked.
When the prompt is not an option, the answer is given in the web inbox.
It suits a choice the agent should not make on its own, such as which of two designs to take.

### Asking

A request names the issue it blocks, a question, two to five options, the recommended option and the reason for it, and what happens if no answer comes.
`wait` keeps waiting. `recommended` goes ahead with the recommended option once the due time passes, so it needs a due time.
The answerer must be a participant with editor or above. Left out, it is the person who asked.

```bash
looptrack decision ask DEMO-0012 "Which storage should the export use?" \
  --option "Local files" --option "S3" --recommended 1 \
  --rationale "No cloud account is set up yet" --on-timeout wait
looptrack decision list                            # the project's requests and their state
looptrack decision show 41                         # one request (reading it records nothing)
looptrack decision withdraw 41 --note "No longer needed"
```

An agent asks with the MCP tool `decision_ask`, and reads with `decision_list` and `decision_status`.
Only the person who asked can withdraw a request.

### Answering in the prompt

On Claude Code, the agent that made the request goes on to ask you with the question tool `AskUserQuestion`.
The question starts with the request's mark, a colon and the first line of the request's question (for example `Decision #12: Which plan do we take?`; `判断 #12: …` in Japanese), followed by a summary of the design to approve, or the path to its document.
The options are the same strings as the request's options. A trailing " (Recommended)" on the recommended option is removed before matching.

When you choose, the core hook `post-ask-decision-answer` records the answer on the server through the `prompt` route.
`looptrack issue init` wires this hook into a Claude Code project even when the loop kit is not installed.
It is recorded only from the same session that made the request, only for the answerer in person, and only when the choice matches one of the options exactly. An answer to a question that does not start that way, or to a multiple-choice question, is not recorded.
When the question puts a note between the mark and the colon, or lists several IDs, the hook tells the agent that nothing was recorded and gives the right opening, and the agent asks again with it.
The question is also checked before you see it. The core hook `pre-ask-decision-check` checks the question and its options against the server and stops one whose answer could not be recorded: a reworded question, an option the request does not have, or a request that is already answered. The agent fixes the question before asking, so you do not answer the same request twice.
The blocking issue gets the same `Decision:` comment as an answer from the inbox, with one line saying it was answered in the prompt.
The approval stage of the gates passes on this answer too.

Answer in the inbox in these cases:

- You want to give an answer that is not among the options
- You chose more than one option (it matches none of them, so nothing is recorded)
- The agent has no such hook wired, as with Codex and Copilot
- The workspace has no such hook wired (`looptrack decision ask` points to the inbox instead of the steps for the question tool)

When the hook could not record the answer, the agent tells you so.

### Answering in the inbox

Open the inbox with the Decision inbox tab on the project pages, or at `/p/{slug}/decisions`. The Your work section of the dashboard also links to it.
While requests are waiting for an answer, the tab shows how many there are for everyone in the project.
When you open an issue on the board and it has a request waiting for an answer, the question and a link to the inbox appear above the details.
On the presence page and in the sessions section of the dashboard, the state of a session waiting for a reply also links to the inbox.

- The inbox has two tables. Requests for you to answer come with a form; requests for others to answer are read-only.
- Requests are sorted by how many issues they hold up, then by how long they have waited. The count takes in the blocking issue and the open issues that wait on it through `blocked_by`.
- An overdue request stays in the inbox, marked Overdue, and can still be answered.
- Choose an option, or send only a note to give an answer that is not among the options.
- The answer adds a `Decision:` (`判断:`) comment to the blocking issue, written in your language.

The Your work section shows the top five of your table, and the rest as a count with a link to the inbox.

The requests of every project you belong to are gathered in the inbox for all projects, at `/decisions`. The Your work section of the hub links to it.

- The two tables and the order are the same as in a project's inbox. Requests for others to answer are folded; open them to read.
- Each request carries the name of its project, which links to that project's inbox.
- The Kind links narrow the list to approvals or to decisions.
- When you answer here, you come back to this page, with the kind you chose still applied.

![The inbox for all projects. Below the kind filter, one request for you to answer, with its project name and the answer form](images/en/decisions.png)

Answers come only from the prompt hook and the web screen. The CLI and MCP have no operation to answer.
The hook sends with the same token as the agent, so an agent that called the server's API directly could still make an answer. What this stops is an agent answering its own request by slip. The design is in [DESIGN.md](../server/DESIGN.md) §9-12.
In a project with the rule turned off, the inbox still opens with a line saying so, and the remaining requests can be answered.

### How the answer reaches the agent

The answer goes to the session that asked, by two paths.

- With the loop kit, the hooks at session start and on each prompt add the answers and the overdue requests after messages and the timeline. A turn takes up to 20 of each; the rest come on the next turn.
- The responses of the MCP tools `next` and `set_status` carry them as well, so an agent without hooks gets them too. When the session that asked reads a request with `decision_status`, that is recorded as delivery too.

An older desktop app window that passes only the window ID (`CLAUDE_CODE_HOST_SESSION_ID`) to the CLI is the exception. A request made with `looptrack decision ask` there is tied to the window ID, while the hooks and MCP read with the conversation's session ID, so the answer does not reach the agent even when you answer in the inbox. The response to the request says so; check the answer with `looptrack decision show <ID>`. Such windows have only been seen in versions before 2026-09-28.

The MCP tool `project_summary` only reads, so it is not a path. It shows one line with the number of undelivered answers and overdue requests, nothing of their contents, and records no delivery.

The server records delivery before it hands an answer over, so the same session gets each answer only once. Even if a hook and an MCP tool read it at almost the same moment, only one of them receives it.
In exchange, if the hook stops after the record and before it adds the text, the answer is recorded as delivered without having reached the agent. Read it again with `decision_status` or `looptrack decision show <ID>`. The injected text also gives this way to read it again in one sentence.
An overdue request reaches the agent once as overdue, and if an answer comes later, that answer reaches it again.
To see where an answer has reached, run `looptrack decision show <id> --json` and read `receipts` (the session, the kind and the time).

### Getting a notification

To hear about a request without keeping the screen open, set a webhook URL in the "Decision request notifications (webhook)" section of the account settings page.
When a request names you as the answerer, the server posts JSON to that URL once.
Nothing is set by default, and nothing is sent until you set it.

- The post carries a one-line summary of the question, the issue ID and the project. A link to the inbox is added only when the server has `LOOPTRACK_PUBLIC_URL` set, so the desktop app sends no link. It never carries the issue body, the options or the rationale.
- The same sentence is in both `text` and `content`, so a chat incoming webhook that reads either one can show it as it is.
- Only `https://` URLs are accepted. A URL with a user name or password, `localhost`, a private or loopback IP, or a host written as a number such as `2130706433` is refused.
- The server checks the address it actually connects to, and does not send to an internal address even when a name resolves to one. It does not follow redirects or use a proxy, and gives up after 5 seconds.
- A failed send is not retried. The request itself is recorded either way, and the account settings page shows the time and result of the last send.
- The page shows only the host of the URL, since a chat webhook URL works as a key. Clear it with "Remove destination".

### Limits

- Besides the screen, the only notice to a person is the webhook above. There is no email or desktop notification.
- The desktop app's screen needs no sign-in. An agent running on the same PC can open a web session too, so the app cannot firmly tell you apart from the agent when an answer comes in. This is not blocked; keep it in mind when you rely on answers in the desktop app.
- An answer is delivered by session ID. If an agent's hooks and its MCP connection carry different session IDs, the answer to a request sent through MCP may not reach the hooks.

## Gates per flow type

Turn the project rule `gates.enforce` on and moving an issue to Done requires the evidence for the stages set for its flow type.
The evidence is derived from the same records as the issue stages, so there is no way for an agent to write that it has passed a stage.
When a stage is missing, Done is refused and the message lists the next step for each missing stage.

```json
{"decision": {"requests": true}, "gates": {"enforce": true, "require": {"bug": ["red", "green"], "feature": ["design", "green"]}}}
```

A flow type left out of `gates.require` requires the default stages below. A flow type given an empty array requires nothing.

| Flow type | Stages required by default | Records that pass them |
| -- | -- | -- |
| `bug` | `red`, `green` | the red from `looptrack issue verify <ID> --expect-fail`, and a passing record with evidence attached |
| `feature` | `design`, `green` | an approving answer to an approval request for the stage `design`, and a passing record with evidence attached |
| `docs` | `check` | a passing record with evidence attached |
| `irreversible` | `plan`, `confirm` | an approving answer for the stage `plan`, and a passing record with evidence attached |

A human approval is recorded as an answer to a decision request (`decision.requests`). A flow type takes at most one approval stage, and `bug` and `docs` take none.
If a flow type requires an approval stage while `decision.requests` is off, saving the rules is refused, since nothing could pass that stage.
Turn `decision.requests` on as well, or drop the approval stage from that flow type in `gates.require`.
To require `ci`, `pr` or `merge`, turn `vcs.facts` on as well. `execute` has no source of evidence and cannot be required.

When the user tells you to close an issue without the evidence, override with `--override "reason"`.
The override is recorded under the rule `gate_stages_required` and shows up per rule in the override count of `looptrack issue baseline`.
Filing an issue straight as Done is refused by the same rule.

### Stopping edits before the approval

While you are working on an issue whose flow type requires an approval stage, the hook `pre-tool-scope-guard` stops Edit and Write until the approval is in.
It reads `gate_pending` on the items of `in_progress` in the summary. Once the approval is in, the hook fetches a copy older than 30 seconds again before letting the edit through.
The hook is an early warning; the final word is the server's gate on Done.

With two or more issues in progress, the hook judges only by the issues whose ID appears in the branch name of the worktree that holds the file.
When you hand work to an AI agent in a worktree, put the issue ID in the branch name (e.g. `fix/ABC-0123-...`).
If the branch name narrows nothing, the edit is stopped when all of them wait for approval, and you are asked to confirm when only some do.

Some forms are not stopped. These are the ones known:

- writes through Bash (redirection, `sed -i`, `cp` and the like)
- the handoff and memory files and looptrack's own state directories (the same exclusions as the change-scope check)
- agents with no hook wiring, and agents where the change-scope check does not work (Codex and Copilot; see the table in the kit README)
- operations with no session ID, and setups where the API URL or the project is not known
- a stale copy without the mark, when the copy cannot be fetched again

The other way round, while the copy carries the mark and the server cannot be reached, the hook keeps stopping edits, because it judges by the mark in the old copy.
To get out, make the server reachable again or get the approval on the decision request. Once it is reachable, the next edit fetches the copy again and goes through.

## Editing an issue body

```bash
looptrack issue edit DEMO-0004    # writes a working copy to .claude/.looptrack-work/DEMO-0004.md
# edit the working copy
looptrack issue push DEMO-0004    # apply it (the working copy is removed)
```

If someone updated the issue in the meantime, `push` stops and shows the difference.
Merge that difference into your working copy, then apply it with `push --rebase`.

The body of a closed issue (Done / Canceled) can't be edited.
To reopen a topic, file a new issue and reference the old one in its body.

## Cleaning up worktrees

Work on one issue per git worktree, and merged worktrees and their branches pile up. Sooner or later
nobody can tell which ones are still alive. `looptrack worktree` collects the facts you need to decide.

```bash
looptrack worktree list          # every worktree: merged?, uncommitted changes?, locked?, when it last moved
looptrack worktree prune         # show what would go. Nothing is deleted
looptrack worktree prune --yes   # actually delete
looptrack worktree mark          # record that this session is using this worktree
looptrack worktree mark --yes    # overwrite it even when another session's marker is there
```

A worktree is removed only if **all** of these hold: it isn't the main worktree, it's merged into
the default branch (either your local copy or its upstream, such as `origin/main`), it has no uncommitted changes, it isn't locked, its branch isn't published to a
remote, and it hasn't moved for at least `--min-age` (30 minutes by default, since another session may
still be inside it). Anything else is kept, with the reason printed next to it.

Tracking branches are a bit different. A worktree whose branch tracks a remote branch that still exists
is treated as a permanent one (the kind you deploy or cut over from) and is never cleaned up. Once the
upstream is gone, it's an ordinary temporary branch again. Build leftovers (`node_modules`, `.DS_Store`,
interpreter caches and friends) don't count as uncommitted changes. A worktree with uncommitted changes
older than a day is reported as "about to be lost", so you move the work somewhere safe
instead of forgetting it. Branches left behind by a removed worktree are listed too.

`mark` never overwrites another session's marker. If one is already there, it fails with exit
code 1 and prints `Another session's marker exists (<session>, <time>). Not overwriting (pass --yes
to overwrite).` Read that as "somebody else is inside this worktree". Ask them first, and only then
take it over with `looptrack worktree mark --yes`. A marker that can't be read or parsed gets
the same treatment (`Could not read the existing marker ...`), because there's no telling whose it is.
Marking again with your own session isn't a failure, though. Neither is the main worktree: it prints
`This is the main worktree, so no marker is written (several sessions use it at the same time).` and
exits 0.

With the loop layer installed, a session-start hook tells you when there's something to clean up or
something about to be lost, and says nothing otherwise. It never deletes anything.
When something can be deleted, it asks the agent to check with you in its first reply, and nothing goes without your agreement.
Don't want the notice? Set `LOOPTRACK_LOOP_WORKTREE_NOTICE=0`.

## Things not to do

- Starting work without an issue
- Marking an issue Done without checking the acceptance criteria
- Getting around a rule rejection by another path (MCP or edit)
- Writing access tokens into chat, commits, issues, or logs
- Pasting production data into issues (mask it or write only IDs)

## Language (English / Japanese)

Everything you read comes out in English or Japanese. Set it explicitly with
`LOOPTRACK_LANG`, or just leave it to your terminal and browser:

```bash
LOOPTRACK_LANG=en looptrack issue list   # this command only
export LOOPTRACK_LANG=ja                 # this shell
```

| Order | Command line | Web pages and MCP |
| -- | -- | -- |
| 1 | `LOOPTRACK_LANG` | `?lang=ja` / `?lang=en`, for that one request |
| 2 | The display language the server declares (the hooks use the one the CLI last received from that server) | `LOOPTRACK_LANG`, which the CLI sends as an explicit choice |
| 3 | `LC_ALL`, then `LC_MESSAGES`, then `LANG` | The display language you pick on `/account` (it can be left unset) |
| 4 | English | `Accept-Language` |
| 5 | — | English |

Pick a display language on `/account`, and even a connection that can't send headers (MCP) comes back in it.
Set it back to unset and it follows your browser and terminal again, exactly as before.

The same goes for what an AI agent reads. The MCP `instructions`, the `guide` bodies and the tool
descriptions come back in the same language, picked for each connection. For the rules and skills
installed into your project, `looptrack issue init` places only the one in the language of the
installation (decided the same way as the hooks' messages, for the server you install against). Run it again after changing the language.
The hooks pick the language of their own messages at run time by the same order. The hooks never ask the server, so they use the display language the CLI last received from
the server in `LOOPTRACK_API_URL`. That works in a session started from the desktop app, which has no `LANG`.
It also beats `LANG`, so to get the hooks in English, set `LOOPTRACK_LANG=en`.
