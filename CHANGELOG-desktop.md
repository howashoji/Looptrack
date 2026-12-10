# Changelog: Looptrack desktop app

This file records the changes that matter to people who use the Looptrack
desktop app, including the CLI that comes with it and the AI agents connected
to it. Changes for people who run a server, administer one, or connect to one
are in [CHANGELOG.md](CHANGELOG.md). Both editions share one version number and
one tag, and a change that affects both is written in both files.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

---

このファイルは Looptrack のデスクトップ版の変更履歴です。同梱の CLI と、アプリにつないだ AI エージェントに効く変更もここに入ります。サーバを動かす人・管理する人と、CLI や AI エージェントでチームのサーバにつなぐ人に向けた変更は、別のファイル [CHANGELOG.md](CHANGELOG.md) に分けて記録しています。2 つの版は版番号とタグを共有するので、両方に効く変更は両方のファイルに書きます。

形式は [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) に基づき、版の付け方は [Semantic Versioning](https://semver.org/spec/v2.0.0.html) に従います。

## [Unreleased]

Nothing yet.

## [2.0.6] - 2026-12-10

2.0.6 stops the change-scope hook from blocking an agent in a worktree because of another issue in progress that waits for approval. It becomes the Latest release on GitHub Releases and takes the `latest` tag on GHCR. No migrations were added after 2.0.5, so upgrading from 2.0.5 needs no extra steps. The fix is in the hook of the CLI bundled with the app: once the app runs 2.0.6, run `looptrack issue init` again in each workspace to get the updated working-discipline rules.

### Fixed

- The hook `pre-tool-scope-guard` no longer stops an agent in a worktree because a different issue in progress waits for approval. With two or more issues in progress, the change scope and the pending approval are judged only by the issues whose ID appears in the branch name of the worktree that holds the file (e.g. `fix/ABC-0123-...`). If the branch name narrows nothing, the edit is stopped when all of them wait for approval and confirmed when only some do. Before, a subagent, whose hook carries its parent's session ID, was stopped by the approval of any issue its parent had in progress. The fix is in the CLI; run `looptrack issue init` again to get the updated working-discipline rules.

---

2.0.6 では着手中の別のイシューの承認待ちで変更範囲の hook が worktree の担当を止める不具合を直しました。GitHub Releases の Latest と GHCR の `latest` はこの版になります。マイグレーションは 2.0.5 から増えていません。2.0.5 から上げるときに追加の手順は要りません。直したのはアプリに入っている CLI の hook です。アプリを 2.0.6 にした後で各作業場所の `looptrack issue init` をやり直すと、作業規律の rules の追記も入ります。

### 修正

- hook `pre-tool-scope-guard` が着手中の別のイシューの承認待ちで worktree の担当を止めないようにしました。着手中が 2 件以上なら、編集するファイルの作業ツリーのブランチ名に ID があるイシューだけで変更範囲と承認待ちを判定します（例 `fix/ABC-0123-…`）。ブランチ名で絞れないときは全件が承認待ちなら止め、一部だけなら確認します。これまではサブエージェントの hook が親のセッション ID を持つので、親が着手中のどれか 1 件が承認待ちなら止めていました。直したのは CLI です。作業規律の rules の追記は `looptrack issue init` をやり直すと入ります。

## [2.0.5] - 2026-12-10

2.0.5 stops old timeline requests from piling up as unacknowledged items in every new session. It becomes the Latest release on GitHub Releases and takes the `latest` tag on GHCR. No migrations were added after 2.0.4, so upgrading from 2.0.4 needs no extra steps. The fix is in the server built into the app: once the app runs 2.0.5, a request stored before this release also expires 7 days after its latest version.

### Fixed

- A timeline request no longer stays in force forever. A request posted without an expiry now expires 7 days after it is posted, whichever way it is posted (REST, MCP or the CLI). A request with an attached issue (`--issue`) stops applying once that issue is Done or Canceled, and leaves the unacknowledged items, the summary count and the turn-end check. A request saved earlier without an expiry is treated as expiring 7 days after its latest version; the stored rows are not rewritten. Before, a request sent to the project or to the others came back as unacknowledged in every new session and kept the turn from ending. Holds, notes and updates keep their expiry rules.

---

2.0.5 では古いタイムラインの依頼が新しいセッションのたびに未了解として溜まる不具合を直しました。GitHub Releases の Latest と GHCR の `latest` はこの版になります。マイグレーションは 2.0.4 から増えていません。2.0.4 から上げるときに追加の手順は要りません。直したのはアプリに入っているサーバの側です。アプリを 2.0.5 にすると、この版より前に保存した依頼も最新の版の時刻から 7 日で切れます。

### 修正

- タイムラインの依頼が効き続けたままにならないようにしました。期限を省いた依頼は出した時点から 7 日で切れます。REST・MCP・CLI のどの経路で出しても同じです。イシューを添えた依頼（`--issue`）はそのイシューが Done か Canceled になると効力を失い、未了解・summary の件数・ターンの終わりの確認から外れます。期限を持たずに保存済みの依頼は最新の版の時刻から 7 日で切れるものとして扱います。保存した行は書き換えません。これまではプロジェクト宛てや自分以外宛ての依頼が新しいセッションのたびに未了解に戻り、ターンの終わりで止め続けていました。待機・知らせ・近況の期限の扱いは変えていません。

## [2.0.4] - 2026-12-09

2.0.4 checks a question that asks for a decision before your user sees it. It becomes the Latest release on GitHub Releases and takes the `latest` tag on GHCR. No migrations were added after 2.0.3, so upgrading from 2.0.3 needs no extra steps. The check works once both the server and the CLI are on this release, and each workspace gets the new hook when you run `looptrack issue init` again.

### Fixed

- A question that asks for a decision with the question tool is now checked before your user sees it. The new core hook `pre-ask-decision-check` (PreToolUse, Claude Code only) sends the question and its option labels to the new route `POST …/decisions/{id}/prompt-check`. The server judges them with the same rules as an answer on the `prompt` route and records nothing. A reworded question, a broken opening, an option the request does not have, a multiple-choice question, or a closed request is stopped, with the right opening as the reason. Before, the question was checked only after your user answered, so a mismatched question had to be answered twice. When the check cannot tell, for example with a server older than this release, the question is not stopped. `looptrack issue init` wires the hook; run it again in each workspace to add it.

---

2.0.4 では判断の依頼を尋ねる問いを利用者に見せる前に照合するようにしました。GitHub Releases の Latest と GHCR の `latest` はこの版になります。マイグレーションは 2.0.3 から増えていません。2.0.3 から上げるときに追加の手順は要りません。照合が効くのはサーバと CLI の両方をこの版にしてからです。各作業場所では `looptrack issue init` をやり直すと新しい hook が加わります。

### 修正

- 質問のツールで判断の依頼を尋ねる問いを利用者に見せる前に照合するようにしました。core の hook `pre-ask-decision-check`（PreToolUse・Claude Code だけ）を足しました。問いと選択肢の label を新しい経路 `POST …/decisions/{id}/prompt-check` に送ります。サーバは経路 `prompt` の回答と同じ規則で判定し何も記録しません。依頼を言い換えた問い・崩れた書き出し・依頼に無い選択肢・複数選択の問い・閉じた依頼は、正しい書き出しを理由にして止めます。これまでは利用者が答えた後にしか照合しなかったので、ずれた問いには 2 回答えることになっていました。この版より古いサーバのように判定できないときは止めません。hook は `looptrack issue init` が配線します。各作業場所でやり直すと加わります。

## [2.0.3] - 2026-12-08

2.0.3 fixes how the answer to a decision request asked with the question tool is recorded. It becomes the Latest release on GitHub Releases and takes the `latest` tag on GHCR. No migrations were added after 2.0.2, so upgrading from 2.0.2 needs no extra steps.

### Fixed

- When the agent asks for a decision with the question tool and opens the question with the mark but not in the set form, the answer is no longer passed over in silence. A question that puts a note between the mark and the colon (`Decision #45 (p.1): …`), or lists several IDs (`Decision #48, #49 …`), now gets one line per ID in the agent's context: the answer was not recorded, and here is the opening to ask again with. Before, nothing was said, and the agent guessed and asked the same approval again. An answer to a request that is already answered or withdrawn is now refused as closed before the form of the question is checked, so the agent is not told to ask it again.
- `looptrack decision ask` now prints the guidance on how to ask (with the opening of the question) right after its first line. Before, it came last, and an agent that cut the output short with `grep` or `head` never saw the opening.
- An answer whose label ends with ` (Recommended)` is now recorded as the option without that mark. The question tool of Claude Code marks the recommended option this way, so the answer did not match the request's options and was dropped.

---

2.0.3 では質問のツールで尋ねた判断の依頼の答えを記録する扱いを直しました。GitHub Releases の Latest と GHCR の `latest` はこの版になります。マイグレーションは 2.0.2 から増えていません。2.0.2 から上げるときに追加の手順は要りません。

### 修正

- AI が質問のツールで判断の依頼を尋ねたとき、問いの先頭に印があっても決まった形でない問いの答えを黙って見送らなくなりました。印の後ろに注記を挟んだ問い（`判断 #45（p.1）: …`）と ID を並べた問い（`判断 #48・#49 …`）には、記録しなかったことと尋ね直す書き出しを ID ごとに 1 行ずつ AI に返します。これまでは何も出さず、AI が推し量って同じ承認を尋ね直していました。答えの済んだ依頼と取り下げた依頼への答えは、問いの形を見る前に閉じた依頼として拒みます。AI に尋ね直しを促さないためです。
- `looptrack decision ask` は尋ね方の案内（問いの書き出しを含む）を 1 行目の直後に出します。これまでは末尾にあり、AI が出力を `grep` や `head` で絞ると書き出しが切れていました。
- 選択肢の label の末尾に ` (Recommended)` が付いた答えを、印を外した選択肢として記録します。Claude Code の質問のツールは推奨の選択肢にこの印を付けるので、依頼の選択肢と一致せずに落ちていました。

## [2.0.2] - 2026-12-07

2.0.2 changes the layout of the summary on the hub and renames the box "Your turn" to "Your work". It becomes the Latest release on GitHub Releases and takes the `latest` tag on GHCR. No migrations were added after 2.0.1, so upgrading from 2.0.1 needs no extra steps.

### Changed

- On the project list (the hub), the four boxes of the summary across projects (Your work, Work in progress, Open bugs and Recent activity) are now stacked in one column, each as wide as the page. Before, they sat side by side in narrow columns, so each box grew tall and the titles of its rows wrapped onto a second line.
- On the hub, the first of those boxes is now titled "Your work" instead of "Your turn" (in Japanese, 「あなたの作業」 instead of 「あなたの番」). The box counts what waits for you across projects: decisions, reviews and unanswered feedback. The section of the same name at the top of a project's dashboard, which lists the decision requests waiting for your answer, is renamed the same way.

---

2.0.2 では、ハブの要約の並べ方を変え、区画の見出し「あなたの番」を「あなたの作業」に改めました。GitHub Releases の Latest と GHCR の `latest` はこの版になります。マイグレーションは 2.0.1 から増えていません。2.0.1 から上げるときに追加の手順は要りません。

### 変更

- プロジェクトの一覧の画面（ハブ）で、全プロジェクトの要約の 4 区画を 1 列に積むようにしました。区画は画面の横幅いっぱいに広がります。対象は「あなたの作業」「進行中の作業」「未解決の bug」「最近の動き」です。これまでは細い列で横に並んでいたので区画が縦に長く伸びていました。行の題名も 2 行に折り返していました。
- ハブの最初の区画の見出しを「あなたの番」から「あなたの作業」に改めました（英語は Your turn から Your work）。この区画はプロジェクトをまたいで自分を待つ判断・レビュー・未応答のフィードバックを数えます。プロジェクトのダッシュボードの先頭にある同じ名前の区画も、同じ見出しに改めました。そちらは自分の回答を待つ判断の依頼を並べます。

## [2.0.1] - 2026-12-07

2.0.1 fixes how a decision request tells the AI where the user answers, and stops a duplicate injection of rules in Copilot. It becomes the Latest release on GitHub Releases and takes the `latest` tag on GHCR. No migrations were added after 2.0.0, so upgrading from 2.0.0 needs no extra steps.

### Fixed

- `looptrack decision ask` now finds the hook that records answers when the request is made from a worktree created with `git worktree add`. It also reads the settings of the main worktree, because Claude Code runs the hooks that the main worktree's settings wire. Before, when the wiring was only in the main worktree (for example, uncommitted when the worktree was created), the command told the AI to have the user answer in the web inbox.
- The guidance for a decision request no longer tells the user to answer only on the web screen. Since a request can be answered through the question tool in the prompt, the message for a missing approval at a gate, the note for the decision requests feature, the help of `looptrack decision` and the guide's rule name both ways: the question tool, or the web inbox when there is no question tool or hook. Before, an AI that read the gate message asked its user to approve on the web screen.

### Changed

- In Copilot, the hook `session-start-rules` no longer injects the sections of rules that Copilot already reads at startup. Copilot CLI lists AGENTS.md and the five files in `.claude/rules/looptrack-loop/` as its instructions (`copilot instruction list --json`, checked with 1.0.109). The same discipline reached Copilot three times: through AGENTS.md, through the rules, and through the hook, which added 40,330 bytes per session start. The rule is the same as for Claude Code. The hook still injects for a rules file with `paths:` or `applyTo:` in its frontmatter, because Copilot may not read such a file as body text. It also still injects for rules embedded in the binary when a project has none, for a `LOOPTRACK_LOOP_RULES_DIR` outside `.claude/rules/`, and for wiring without `--agent`. Codex keeps the injection. Codex cuts AGENTS.md at 32,766 bytes by default, so some sections reach it only through the hook. The self-check of `looptrack issue init` no longer expects the injection for Copilot.
  A project that is already set up gets this by replacing the `looptrack` binary. There is no need to run `looptrack issue init` again. Running it again only updates the notes at the top of the placed rules.

---

2.0.1 では、判断の依頼で利用者がどこで答えるかの案内を直しました。Copilot で rules が重ねて注入されることもなくなります。GitHub Releases の Latest と GHCR の `latest` はこの版になります。マイグレーションは 2.0.0 から増えていません。2.0.0 から上げるときに追加の手順は要りません。

### 修正

- 作業ツリー（`git worktree add` で切ったもの）の中から `looptrack decision ask` で尋ねたときも、答えを記録する hook の配線を見つけるようになりました。Claude Code は本体の作業ツリーの設定にある hook を動かすので、本体の設定も読みます。これまでは配線が本体にだけある（作業ツリーを切ったときに未コミットだった）と、Web の受信箱で答えてもらうよう AI に案内していました。
- 判断の依頼の案内は Web の画面で答えることだけを書かなくなりました。依頼にはプロンプトの質問のツールでも答えられます。ゲートで承認が無いときの文面・判断の依頼の機能の説明・`looptrack decision` の help・guide の規則の 4 つが、両方の経路を書くようになりました。質問のツールで答え、質問のツールか hook が無いときは Web の受信箱で答えます。これまではゲートの文面を読んだ AI が、利用者に Web の画面での承認を求めていました。

### 変更

- Copilot では、hook `session-start-rules` が Copilot の読む rules の節を注入しなくなりました。Copilot CLI は AGENTS.md と `.claude/rules/looptrack-loop/` の 5 本を指示として読みます（1.0.109 の `copilot instruction list --json` で確かめました）。同じ規律が AGENTS.md・rules・hook の 3 回入っていて、hook の分はセッションの開始ごとに 40,330 バイトでした。判定は Claude Code と同じです。frontmatter に `paths:` か `applyTo:` のある rules の節は入れます。Copilot がその本文を読まないことがあるからです。導入先に rules が無く実行ファイルに埋め込んだ rules を使うときも入れます。`LOOPTRACK_LOOP_RULES_DIR` が `.claude/rules/` の外を指すときと `--agent` の無い配線も同じです。Codex にはこれまでどおり注入します。Codex は AGENTS.md を既定で 32,766 バイトで切るので、注入でしか届かない節があるからです。`looptrack issue init` の自己診断も Copilot では注入を求めません。
  導入済みのプロジェクトは `looptrack` を置き換えれば効きます。`looptrack issue init` を流し直す必要はありません。流し直すと置いた rules の冒頭の注記だけが新しくなります。

## [2.0.0] - 2026-12-06

2.0.0 is a stable release. Nothing changed after `v2.0.0-rc.9`. If you
upgrade from `v1.9.1`, read the sections of the release candidates below,
from 2.0.0-rc.1 to 2.0.0-rc.9, and start with "Moving from 1.x to 2.0" in the
desktop update guide. The app runs migrations 0021, 0022, 0023, 0025 and 0026
on the first start of the new version. Unlike the release candidates,
2.0.0 becomes the Latest release on GitHub Releases. A project that is
already set up gets the hooks of 2.0.0 when `looptrack issue init` is run
again with this version.

---

2.0.0 は正式版です。`v2.0.0-rc.9` の後に変えたものはありません。`v1.9.1` から上げるときは下の 2.0.0-rc.1〜2.0.0-rc.9 の節を読んでください。最初に読むのはデスクトップ版の更新ガイドの「1.x から 2.0 への更新」です。アプリは新しい版の初回の起動でマイグレーション 0021・0022・0023・0025・0026 を流します。候補版と違って 2.0.0 は GitHub Releases の Latest になります。この版で `looptrack issue init` を流し直すと、導入済みのプロジェクトにも 2.0.0 の hook が配線されます。

## [2.0.0-rc.9] - 2026-12-06

Ninth release candidate for 2.0.0, relative to `v2.0.0-rc.8`. It is published
as a pre-release, so `v1.9.1` stays the Latest release on GitHub Releases.
A project that is already set up gets this change by replacing the `looptrack` binary with this version. There is no need to run `looptrack issue init` again.

### Changed

- In Claude Code, the hook `session-start-rules` no longer injects the sections of rules that Claude Code already reads in full at startup. Claude Code loads the markdown under `<root>/.claude/rules/` when a session starts, and the loop kit places its rules in `.claude/rules/looptrack-loop/`. The hook added the same sections a second time, about 39,000 bytes per session start. A Claude Code session now gets 0 bytes from this hook there. The hook still injects for Codex and Copilot, for rules embedded in the binary when a project has none, for a `LOOPTRACK_LOOP_RULES_DIR` outside `.claude/rules/`, for a rules file with `paths:` in its frontmatter, and for wiring without `--agent`. The short points for every turn (`user-prompt-rules`) still go in for every agent. The self-check of `looptrack issue init` no longer expects the injection for Claude Code.
  A project that is already set up gets this by replacing the `looptrack` binary. There is no need to run `looptrack issue init` again. Running it again only updates one note line in each of three placed rules.

---

2.0.0 の 9 つ目のリリース候補で `v2.0.0-rc.8` からの差分です。プレリリースとして公開するので、GitHub Releases の Latest は `v1.9.1` のままです。hook はバイナリの `looptrack` が動かすので、導入済みのプロジェクトはこの版の `looptrack` に置き換えれば効きます。`looptrack issue init` を流し直す必要はありません。

### 変更

- Claude Code では、hook `session-start-rules` が Claude Code の読む rules の節を注入しなくなりました。Claude Code はセッションの開始時に `<ルート>/.claude/rules/` の下の Markdown を全文読み込みます。loop の kit も rules を `.claude/rules/looptrack-loop/` に置きます。そのため hook は同じ節をもう一度入れていて、その量はセッションの開始ごとに約 39,000 バイトでした。この置き場では Claude Code にこの hook から入る文は 0 バイトです。Codex と Copilot にはこれまでどおり注入します。導入先に rules が無く実行ファイルに埋め込んだ rules を使うときは Claude Code にも注入します。`LOOPTRACK_LOOP_RULES_DIR` が `.claude/rules/` の外を指すときと `--agent` の無い配線も同じです。frontmatter に `paths:` のある rules の節も入れます。毎ターンの短い要点（`user-prompt-rules`）はどの AI にも入れます。`looptrack issue init` の自己診断も Claude Code では注入を求めません。
  導入済みのプロジェクトは `looptrack` を置き換えれば効きます。`looptrack issue init` を流し直す必要はありません。流し直すと、置いた rules のうち 3 本で注記の行が 1 行ずつ新しくなります。

## [2.0.0-rc.8] - 2026-12-06

Eighth release candidate for 2.0.0, relative to `v2.0.0-rc.7`. It is published
as a pre-release, so `v1.9.1` stays the Latest release on GitHub Releases.
A project that is already set up gets the fix by replacing the `looptrack` binary with this version. There is no need to run `looptrack issue init` again.

### Fixed

- The hook `post-ask-decision-answer` now reads a decision request's mark only at the start of the question text, as `判断 #<ID>:` or `Decision #<ID>:`. Before, it also picked up a mark that only turned up partway through a question, such as a mention of another project's request. It sent the answer to that number and told the agent to have your user answer from the web inbox, although there was nothing to answer. A question that does not start with the mark now sends nothing and prints nothing.

---

2.0.0 の 8 つ目のリリース候補で `v2.0.0-rc.7` からの差分です。プレリリースとして公開するので、GitHub Releases の Latest は `v1.9.1` のままです。hook はバイナリの `looptrack` が動かすので、導入済みのプロジェクトはこの版の `looptrack` に置き換えれば直ります。`looptrack issue init` を流し直す必要はありません。

### 修正

- hook `post-ask-decision-answer` が判断の依頼の印を読むのは、問いの文の先頭の `判断 #<ID>:` か `Decision #<ID>:` だけになりました。これまでは文の途中に出てくる印も拾っていました。別のプロジェクトの依頼に触れただけの問いでもその番号へ答えを送り、答える必要の無い依頼を Web の受信箱から答えてもらうよう案内していました。先頭に印の無い問いでは何も送らず何も出しません。

## [2.0.0-rc.7] - 2026-12-06

Seventh release candidate for 2.0.0, relative to `v2.0.0-rc.6`. It is published
as a pre-release, so `v1.9.1` stays the Latest release on GitHub Releases.
A project that is already set up gets the moved hook when `looptrack issue init` is run again with this version.

### Fixed

- A Claude Code project without the loop kit can now have a decision request answered in the prompt. The hook `post-ask-decision-answer`, which records the answer chosen with `AskUserQuestion`, has moved from the loop kit to core, so `looptrack issue init` wires it whether or not the loop kit is installed. Before, a project that declined the loop kit never got the hook, and the request stayed waiting after your user answered. Running `looptrack issue init` again on a project that already has the hook keeps it as a single entry, and `--remove-loop` leaves it in place. Codex and Copilot are still not wired.
- `looptrack decision ask` now checks whether the workspace has that hook wired in `.claude/settings.json` or `.claude/settings.local.json`. When it does not, the steps for the question tool are replaced with guidance to have your user answer from the web inbox. When the server already returns its own inbox guidance, that text is shown as it is.

---

2.0.0 の 7 つ目のリリース候補で `v2.0.0-rc.6` からの差分です。プレリリースとして公開するので、GitHub Releases の Latest は `v1.9.1` のままです。導入済みのプロジェクトでは、この版で `looptrack issue init` を流し直すと移した hook が配線されます。

### 修正

- loop の kit を入れていない Claude Code のプロジェクトでも、判断の依頼にプロンプトで答えられるようになりました。`AskUserQuestion` で選んだ答えを記録する hook `post-ask-decision-answer` を loop の kit から core に移し、`looptrack issue init` が loop の有無に関わらず配線します。これまでは loop を入れなかったプロジェクトに hook が配線されず、利用者が答えても依頼は待ったままでした。既に配線のあるプロジェクトで `looptrack issue init` をやり直しても配線は 1 本のままで、`--remove-loop` でも外れません。Codex と Copilot にはこれまでどおり配線しません。
- `looptrack decision ask` は作業場所の `.claude/settings.json` か `.claude/settings.local.json` にこの hook の配線があるかを確かめます。配線が無ければ、質問のツールの手順の代わりに Web の受信箱から答えてもらう案内を出します。サーバが受信箱の案内を返したときは、その文面をそのまま出します。

## [2.0.0-rc.6] - 2026-12-06

Sixth release candidate for 2.0.0, relative to `v2.0.0-rc.5`. It is published
as a pre-release, so `v1.9.1` stays the Latest release on GitHub Releases.

### Added

- The project list page (the hub) now shows a summary across every project you belong to, above the cards, in four sections: your turn, work in progress, open bugs and recent activity. Your turn counts decisions waiting, reviews waiting and unanswered feedback per project, the same way as the cards. Work in progress lists the issues In Progress and the sessions that are working or waiting for a reply. Work in progress and open bugs list up to 8 rows and show the rest as a count, and recent activity shows the latest 8. The summary is read again every 20 seconds, and a project that cannot be read is named while the rest is still shown. The same data is available from `GET /api/v1/overview`. The project cards behave the same way: a project that cannot be read is left out and named, and the rest of the cards are still shown (until now the whole list failed).

- A decision inbox for all projects at `/decisions` gathers the decision requests of every project you belong to. As in a project's inbox, requests for you come with an answer form and requests for others are folded. `?kind=` narrows the list to approvals or decisions, and after you answer you come back to `/decisions`. The Your turn section of the hub links to it.

### Changed

- Dependencies are updated: github.com/go-sql-driver/mysql v1.11.0,
  github.com/modelcontextprotocol/go-sdk v1.9.0, modernc.org/sqlite v1.64.0,
  golang.org/x/crypto v0.59.0, golang.org/x/sys v0.50.0, golang.org/x/term
  v0.48.0, golang.org/x/text v0.44.0 and gopdf v0.38.7.

### Fixed

- The project list page no longer starts a new refresh every 4 seconds while the previous one is still loading. It now schedules the next refresh only after the previous one has finished, as the board already does, so requests no longer pile up on a slow server or connection.

---

2.0.0 の 6 つ目のリリース候補で `v2.0.0-rc.5` からの差分です。プレリリースとして公開するので、GitHub Releases の Latest は `v1.9.1` のままです。

### 追加

- プロジェクトの一覧の画面（ハブ）のカードの上に、参加しているプロジェクト全体の要約を 4 つの区画で出します。あなたの番・進行中の作業・未解決の bug・最近の動きです。あなたの番はプロジェクトごとの判断待ち・レビュー待ち・未応答のフィードバックの件数で、カードと同じ数え方です。進行中の作業には In Progress のイシューと、作業中か返答待ちのセッションが並びます。進行中の作業と未解決の bug は 8 行までで残りは件数だけを出し、最近の動きは新しい 8 件を出します。要約は 20 秒ごとに読み直し、読めなかったプロジェクトは名前を挙げて残りを出します。同じ中身は `GET /api/v1/overview` で取れます。プロジェクトのカードも同じ扱いにしました。読めなかったプロジェクトはカードから外して名前を挙げ、残りのカードを出します（これまでは一覧全体が出ませんでした）。

- 参加しているすべてのプロジェクトの判断の依頼を 1 か所に集めた受信箱 `/decisions` を足しました。プロジェクトの受信箱と同じく自分宛てには回答のフォームが付き、ほかの人宛ては畳んで並びます。`?kind=` で承認か判断に絞れます。答えた後は `/decisions` に戻ります。ハブの「あなたの番」の区画から開けます。

### 変更

- 依存を上げました。github.com/go-sql-driver/mysql v1.11.0・github.com/modelcontextprotocol/go-sdk v1.9.0・modernc.org/sqlite v1.64.0・golang.org/x/crypto v0.59.0・golang.org/x/sys v0.50.0・golang.org/x/term v0.48.0・golang.org/x/text v0.44.0・gopdf v0.38.7 です。

### 修正

- プロジェクトの一覧の画面は、前の取得が終わる前でも 4 秒ごとに次の取得を始めていました。いまはボードと同じく前の取得が終わってから次を予約するので、サーバや回線が遅くても要求が重なりません。

## [2.0.0-rc.5] - 2026-12-05

Fifth release candidate for 2.0.0, relative to `v2.0.0-rc.4`. It is published
as a pre-release, so `v1.9.1` stays the Latest release on GitHub Releases.

### Changed

- Reorganized how the source code is split into packages and files. The client side (the hooks, the CLI and `looptrack issue init`) no longer pulls in the server's internals, and the account lockout check is shared by every sign-in and password entry point. Behavior does not change.

### Fixed

- A decision request made with `decision ask` from a desktop app window that passes only `CLAUDE_CODE_HOST_SESSION_ID` used to tell the AI to ask with AskUserQuestion. The answer was then always refused, because the hook sends the conversation's session ID and that never matches the window ID. The response now says that a prompt answer cannot be recorded for such a request and points to the web inbox instead. The CLI output, the REST `prompt_howto` and the MCP `decision_ask` result give the same guidance.

- For the same requests, the guidance now also says that an answer given in the web inbox does not reach the AI on the next turn, and asks it to check the answer with `looptrack decision show <ID>`. The answer is delivered to the session that made the request, while the hooks and MCP read with the conversation's session ID. Windows that pass only the window ID have only been seen in versions before 2026-09-28, so the delivery is not rewired. The user guide and `docs/server/DESIGN.md` say the same.

- Showing a diff no longer crashes with `slice bounds out of range` when the text contains bytes that are not valid UTF-8, such as a lone 0x85. This hit the diff from `looptrack issue init` and the diff that `looptrack issue push` prints when it runs into a conflict. The lines are now split without changing any byte.

---

2.0.0 の 5 つ目のリリース候補で `v2.0.0-rc.4` からの差分です。プレリリースとして公開するので、GitHub Releases の Latest は `v1.9.1` のままです。

### 変更

- ソースコードのパッケージとファイルの分け方を整理しました。hook・CLI・`looptrack issue init` のクライアント側はサーバの内部を取り込まなくなり、アカウントの締め出しの判定はサインインとパスワードの入口のすべてで同じ処理を使います。振る舞いは変わりません。

### 修正

- `CLAUDE_CODE_HOST_SESSION_ID` だけが渡るデスクトップ版の窓で `decision ask` を出すと、AskUserQuestion で尋ねる案内が出ていました。hook が送るのは会話のセッション ID で窓の ID とは一致しないので、その答えはいつも拒まれていました。いまはプロンプトの答えを記録できないことを伝え、Web の受信箱から答えてもらう案内を出します。CLI の出力と REST の `prompt_howto` と MCP の `decision_ask` の結果は同じ案内になります。

- 同じ依頼の案内に、Web の受信箱で答えても回答は次のターンの AI に届かないことを足しました。答えは `looptrack decision show <ID>` で確かめるよう伝えます。届け先は依頼を出したセッションで、hook と MCP は会話のセッション ID で引くからです。窓の ID だけが渡る窓は 2026-09-28 より前の版でしか観測されていないので、届けの仕組みは変えていません。利用者ガイドと `docs/server/DESIGN.md` にも同じことを書きました。

- 正しい UTF-8 でないバイト（たとえば単独の 0x85）を含む本文の差分を出すときに `slice bounds out of range` で落ちていた問題を直しました。落ちていたのは `looptrack issue init` の差分と `looptrack issue push` が衝突したときに出す差分です。バイトは 1 つも変えずに行へ分けます。

## [2.0.0-rc.4] - 2026-12-05

Fourth release candidate for 2.0.0, relative to `v2.0.0-rc.3`. It is published
as a pre-release, so `v1.9.1` stays the Latest release on GitHub Releases.

### Changed

- The project tabs and the New issue button now use a color for each feature. The board is blue, the dashboard is teal and the decision inbox is orange, each tab carries a dot in its color, and the tab you are on gets an underline and a light background in that color. New issue is a filled green button. Every text color keeps a contrast ratio of at least 4.5:1 in both the light and the dark theme.
- A prompt answer to a decision request is now recorded only when the question starts with the mark, a colon and the first line of the request's question, as in `Decision #12: Which plan do we take?`. A question that merely mentions the mark, such as one asking whether to withdraw the request, no longer records an answer. Answers from a multiple-choice question are refused, because a decision request takes a single choice. The answer from `decision ask` shows the exact opening to use, and the hook still works against a 2.0.0-rc.3 server.
- The project list no longer reads every waiting decision request each time it refreshes. It counts them with a single query instead, so the count stays the same while the load on the database drops.
- The project summary now returns the same number of items over REST and MCP: 10 by default and at most 100. The limit applies to the lists of issues ready to start, unanswered feedback and requirements ready to close. Over REST the default rose from 5 to 10, a limit of 101 or more is rounded down to 100 instead of falling back to the default, and `limit=0` returns no items. The MCP tool `project_summary` had no upper bound and now stops at 100. The CLI always sends a limit, so its output does not change.

- Updated the documentation.

### Fixed

- The weekly open count on the dashboard no longer shifts for past weeks when an issue was recorded with a clock running ahead of the server.

---

2.0.0 の 4 つ目のリリース候補で `v2.0.0-rc.3` からの差分です。プレリリースとして公開するので、GitHub Releases の Latest は `v1.9.1` のままです。

### 変更

- プロジェクトのタブと起票のボタンを機能ごとの色にしました。色はボードが青・ダッシュボードが青緑・判断の受信箱が橙です。タブには機能の色の丸い印が付き、いま開いているタブはその色の下線と薄い背景で示します。起票は緑の塗りつぶしのボタンになりました。文字の色は明るい表示と暗い表示のどちらでもコントラスト比 4.5:1 以上を保ちます。
- 判断の依頼へのプロンプトでの回答を記録するのは、問いが印とコロンと依頼の問いの 1 行目で始まるときだけになりました（例は `判断 #12: どちらの案で進めますか`）。依頼を取り下げるかを尋ねる問いのように、印を含むだけの問いの答えは記録しません。判断の依頼は単一の選択なので、複数選択の問いの答えは拒みます。使う書き出しは `decision ask` の結果に出ます。hook は 2.0.0-rc.3 のサーバにもこれまでどおり送れます。
- プロジェクトの一覧を読み込むたびに回答待ちの判断の依頼を全部読むのをやめました。いまは 1 回の問い合わせで件数だけを数えるので、件数は同じまま DB の負荷が下がります。
- プロジェクトの summary が返す件数を REST と MCP でそろえ、既定を 10 件・上限を 100 件にしました。件数が効くのは着手可能・未応答のフィードバック・閉じられる要件の一覧です。REST では既定が 5 件から 10 件に増え、101 以上の指定は既定に戻さずに 100 件に丸めます。`limit=0` は 0 件です。MCP の `project_summary` には上限が無かったので 100 件で止めます。CLI はいつも件数を送るので出力は変わりません。

- ドキュメントを最新に更新しました。

### 修正

- 時計が進んだ端末で記録されたイシューがあると、ダッシュボードの週ごとの未クローズの数が過去の週でずれていました。ずれないように直しました。

## [2.0.0-rc.3] - 2026-12-04

Third release candidate for 2.0.0, relative to `v2.0.0-rc.2`. It is published
as a pre-release, so `v1.9.1` stays the Latest release on GitHub Releases.

### Added

- A decision request can now be answered in the prompt. On Claude Code, the agent asks with `AskUserQuestion` and puts the mark `Decision #<ID>` into the question, and the new loop kit hook `post-ask-decision-answer` records the chosen option through the `prompt` route. The server records it only from the session that made the request, only for the answerer in person, and only when the choice matches one of the options exactly. The answer passes the approval stage of the gates in the same way as an answer from the web inbox, which stays as the fallback. The answer from `decision_ask` and `looptrack decision ask` now carries these steps. Codex and Copilot are not wired, so their users answer in the web inbox. The hook sends with the agent's own token, so this stops an agent answering its own request by slip, not on purpose (see §9-12 of `docs/server/DESIGN.md`).
- The board, the dashboard and the decision inbox of a project now share the same tabs at the top of the page, and the tab for the page you are on is underlined. The Decision inbox tab shows how many requests are waiting for an answer, counted for everyone in the project, and shows nothing when there are none. The Dashboard link on the board's bar and the back link on the dashboard are replaced by these tabs.
- When you open an issue on the board and it has a decision request waiting for an answer, the question and a link to the inbox appear above the details.
- Each project card on the project list now has a Dashboard link next to the link to the board.
- On the project list, a project with decisions waiting, reviews waiting or unanswered feedback now gets a colored frame and a count for each kind, and comes first. Each count links to the inbox, the board or the dashboard. The count of decisions waiting matches the dashboard tile. The project list API returns the same counts as `attention`.
- The dashboard now draws charts. At the top are five number tiles (decisions waiting, reviews waiting, in progress, ready to start, open bugs) and stacked bars of the open issues by status, type and priority. A line chart shows issues opened and closed per week over the last 8 weeks, with the number still open at the end of each week. Each issue in Stage progress gets a progress bar, the wait time and the In Review time become gauges against the 90th percentile of the period, and a bar chart shows the tokens used per day. Every chart carries its numbers as text, the figures are recounted every 10 minutes, and nothing is loaded from outside the server.

---

2.0.0 の 3 つ目のリリース候補で `v2.0.0-rc.2` からの差分です。プレリリースとして公開するので、GitHub Releases の Latest は `v1.9.1` のままです。

### 追加

- 判断の依頼にプロンプトで答えられるようになりました。Claude Code では AI が `AskUserQuestion` の問いに印 `判断 #<ID>` を入れて尋ね、選んだ答えをループ kit の新しい hook `post-ask-decision-answer` が経路 `prompt` で記録します。サーバが記録するのは依頼を出したセッションから回答者本人が選択肢のどれかをそのまま選んだときだけです。ゲートの承認の段も Web の受信箱での回答と同じに通ります。受信箱は答えられないときの代わりとして残ります。`decision_ask` と `looptrack decision ask` の応答にこの手順が付きます。Codex と Copilot には配線していないので、受信箱から答えてください。hook は AI と同じトークンで送るので、止められるのはうっかりの自己回答までです（設計は `docs/server/DESIGN.md` の §9-12）。
- プロジェクトのボード・ダッシュボード・判断の受信箱の上に、同じ形のタブを置きました。いまの画面のタブには下線が付きます。受信箱のタブには回答待ちの依頼の件数がプロジェクト全員分で出て、0 件なら出ません。ボードの帯の「ダッシュボード」とダッシュボードの「ボードへ」はこのタブに置き換えました。
- 回答待ちの判断の依頼のあるイシューをボードで開くと、問いと受信箱へのリンクが詳細の上に出ます。
- プロジェクトの一覧のカードに、ボードへのリンクと並べてダッシュボードへのリンクを置きました。
- プロジェクトの一覧で、判断待ち・レビュー待ち・未応答のフィードバックが 1 件でもあるプロジェクトには色の付いた枠と種類ごとの件数が出て、先頭に並びます。件数は受信箱・ボード・ダッシュボードへのリンクです。判断待ちの数はダッシュボードのタイルと一致します。プロジェクトの一覧の API も同じ数を `attention` で返します。
- ダッシュボードにグラフを足しました。上には判断待ち・レビュー待ち・進行中・着手可能・未解決の不具合の 5 つのタイルと、未クローズのイシューを状態・型・優先度で分けた帯グラフが出ます。直近 8 週の起票とクローズは折れ線で、週の終わりの未クローズの数も添えます。工程の進みの各行には進捗バーが付き、待ち時間と In Review の時間は期間の 90% 点に対するゲージになり、日ごとのトークン消費は棒グラフで出ます。どのグラフにも数を文字で添えていて、数は 10 分ごとに数え直します。外部からは何も読み込みません。

## [2.0.0-rc.2] - 2026-12-04

Second release candidate for 2.0.0, relative to `v2.0.0-rc.1`. It is published
as a pre-release, so `v1.9.1` stays the Latest release on GitHub Releases.

### Fixed

- `looptrack grants apply` can now connect as an administrative MySQL user that requires TLS. The administrative connection is built from `LOOPTRACK_DSN`, so it used plain text when that DSN had no `tls` parameter, and a user created with `REQUIRE SSL` was refused with `Error 1045`. When `LOOPTRACK_DSN` has no `tls` parameter, the administrative connection now uses `tls=preferred`: it uses TLS when the server offers it and goes on in plain text when it does not. A `tls` parameter in `LOOPTRACK_DSN` is used as it is, and the app's own connection does not change. The connection for `migrate` (`LOOPTRACK_SETUP_MIGRATE_DSN`) is the DSN you build, so add `tls=preferred` or `tls=true` to it yourself when that user requires TLS.

---

2.0.0 の 2 つ目のリリース候補で、`v2.0.0-rc.1` からの差分です。プレリリースとして公開するので、GitHub Releases の Latest は `v1.9.1` のままです。

### 修正

- `looptrack grants apply` が TLS 必須の MySQL の管理用の利用者で接続できるようにしました。管理用の接続は `LOOPTRACK_DSN` から組むので、その DSN に `tls` の指定が無いと平文で接続していました。`REQUIRE SSL` の利用者は `Error 1045` で拒まれます。いまは `LOOPTRACK_DSN` に `tls` の指定が無ければ、管理用の接続だけ `tls=preferred` を使います。サーバが TLS を持てば使い、持たなければ平文で続けます。`LOOPTRACK_DSN` に `tls` の指定があればそのまま使い、アプリ自身の接続は変わりません。`migrate` の接続先（`LOOPTRACK_SETUP_MIGRATE_DSN`）は運用者が組む DSN です。その利用者が TLS 必須なら `tls=preferred` か `tls=true` を自分で付けてください。

## [2.0.0-rc.1] - 2026-12-04

First release candidate for 2.0.0. It is published as a pre-release, so
`v1.9.1` stays the Latest release on GitHub Releases. The changes below are
relative to `v1.9.1`.

This version is about agent sessions asking a person to decide, and about the
stages an issue passes through on its way to Done. A new project now starts
with decision requests, stage reading and the gates per flow type turned on,
and projects that already exist keep their rules (see Changed).

The app upgrades its database on the first start of the new version
(migrations 0021, 0022, 0023 and 0025). What changes for your projects is in
"Moving from 1.x to 2.0" of the desktop update guide.

### Added

- **A dashboard page shows the state of a project's loops on one page.** Open it from the Dashboard link on the board's bar, or at `/p/{slug}/dashboard`. It lists the issues in progress and ready to start, the In Review issues with how long each has waited, unanswered feedback, and the sessions with their state. An issue that has waited more than 48 hours is marked. It also shows three baseline figures for the last four completed weeks: the median wait, the median time to leave In Review, and the AI time per human input. The page uses the same counting as `summary`, the presence page and `baseline`, and it only reads the records. Anyone who can view the project can open it. The server keeps the baseline figures for 10 minutes, so they can lag the records by up to 10 minutes. If the baseline figures cannot be computed, the rest of the page is still shown.
- **Agent sessions can now ask a person to decide, for projects that turn on the project rule `decision.requests` (on in new projects from 2.0.0; see Changed).** A request names the issue it blocks, a question, two to five options, the recommended option and the reason for it, and what happens if no answer comes: `wait` keeps waiting, and `recommended` goes ahead with the recommended option once a due time passes. Ask with `looptrack decision ask` or the MCP tool `decision_ask`. Read and withdraw with `looptrack decision list`, `show` and `withdraw` and the MCP tools `decision_list`, `decision_status` and `decision_withdraw`. Only the named answerer can answer, from the decision request inbox at `/p/{slug}/decisions`. The CLI, MCP and the API cannot answer, so an agent cannot answer its own request. The inbox has a table of requests for you, with a form, and a read-only table of requests for others. Both are sorted by how many issues a request holds up, then by how long it has waited. An answer adds a `Decision:` comment to the blocking issue. The dashboard gets a Your turn section with the top five requests for you, and on the presence page and the dashboard the state of a session waiting for a reply links to the inbox. The answer reaches the session that asked. With the loop kit, the SessionStart and UserPromptSubmit hooks add it to the agent's context, and the responses of the MCP tools `next` and `set_status` carry it at the end. The MCP tool `project_summary` only reads, so it shows just the number of answers waiting. The server records delivery before handing an answer over, so a session gets each answer once even if the hooks and MCP overlap. If the hook stops between the record and the injection, read the answer again with `decision_status` or `looptrack decision show <id>`. `looptrack decision show <id> --json` and `decision_status` show where it was delivered in `receipts`. A person can also be notified by webhook (see below); there is no email. The desktop app's screen needs no sign-in, so an agent on the same PC can open a web session and answer. This is not blocked, so keep it in mind when you rely on an answer.
- Migration 0021 adds the tables `decision_requests`, `decision_request_events` and `decision_request_receipts`.
- **An issue's stages can now be read for projects that turn on the project rule `stages.view` (on in new projects from 2.0.0; see Changed).** Each issue gets a flow from its type: bug and test follow red, fix, green, CI and merge; requirement and task follow solution, design, red, implement, green, CI, PR and merge; design follows implement, check and merge. A label `flow:bug`, `flow:feature`, `flow:docs` or `flow:irreversible` overrides it, and an epic has no stages. The server derives the stages at read time from answers to decision requests, verify records, commits and PR, CI and merge facts, so there is no field that holds them and no way to mark a stage as passed. Read them with `looptrack issue stages <ID>`, the MCP tool `issue_stages`, or `GET /api/v1/issues/{id}/stages`; the dashboard gets a Stage progress section for the top five issues in progress. The CI, PR and merge stages are judged from the PR, CI and merge facts linked to the issue, only in a project that also turns on the rule `vcs.facts`; elsewhere they come back with `available: false`. If the dashboard cannot read the stages, the section says so and the rest of the page is still shown. A commit counts toward an issue when the session that sent it had that issue In Progress at the time, so a session holding two issues In Progress at once counts its commits toward both. `looptrack decision ask` takes `--stage` and `--approve-choice` to say which stage an approval is for and which option approves it.
- Migration 0022 adds the columns `stage` and `approve_choice` to `decision_requests`.
- **PR, CI and merge facts can now be recorded on issues for projects that turn on the project rule `vcs.facts` (off by default).** The local `looptrack` reads them with gh and git and sends them. The server never contacts GitHub and holds no GitHub token. `looptrack vcs sync` reads the PR and its CI with `gh pr view` when the remote points at `github.com` or at the host in `GH_HOST`, and reads the merge SHA from git. `looptrack vcs record <ID> --pr <URL>` or `--merge <SHA>` adds one by hand, which is how a PR on GitLab or another host gets in. Read them with `looptrack vcs show <ID>`, the MCP tool `issue_vcs` or `GET /api/v1/issues/{id}/vcs`. With the loop kit, the existing hooks run `vcs sync` in the background after a successful `git push`, `gh pr create`, `gh pr merge` or `gh pr checks`, and after the fetch at the start of a session. If gh is missing, the agent is told in one line, at most once every 10 minutes per session. When no issue is named, a fact is linked by the ID in the branch name, then by the issue that the session sending commits to that branch had In Progress, then by an ID in the PR title or a commit subject. A fact that matches none of them is not recorded. CI results are accepted only when read with gh. Each record keeps its source (`gh`, `git` or `manual`), but the server does not check that a fact is genuine: a fake gh on the PATH can send fake facts. The records are the evidence for the CI, PR and merge stages.
- Migration 0023 adds the append-only table `issue_vcs_events`.
- **Moving an issue to Done can now require the evidence for the stages of its flow type, for projects that turn on the project rule `gates.enforce` (on in new projects from 2.0.0; see Changed).** By default a bug needs red and green, a feature needs the design approval and green, docs need check, and an irreversible operation needs the plan approval and confirm. `gates.require` changes the stages per flow type. A flow type takes at most one human approval, recorded as an answer to a decision request, and bug and docs take none. Done without the evidence is refused, and the message gives the next step for each missing stage. `--override "reason"` lets it through, and the override is counted per rule in `looptrack issue baseline`. With the loop kit, the `pre-tool-scope-guard` hook stops Edit and Write on an issue still waiting for its approval. Writes through Bash are not stopped. Projects that leave the rule off behave as before.
- **You can now get a webhook notification when a decision request names you as the answerer.** Set the URL in the "Decision request notifications (webhook)" section of the account settings page; nothing is set by default, and nothing is sent until you set it. The server posts JSON once per request, with a one-line summary of the question, the issue ID and the project, in `text` and `content` so a chat incoming webhook can show it as it is. A link to the inbox is added only when the server has `LOOPTRACK_PUBLIC_URL` set. It never carries the issue body, the options or the rationale. Only `https://` URLs are accepted. The server refuses a URL with a user name or password, and it does not connect to loopback, private or link-local addresses, checked at the address it actually connects to. It does not follow redirects or use a proxy, and gives up after 5 seconds. A failed send is not retried: the request is recorded either way, the failure goes to the server log and to the record, and the account settings page shows the last result. The page shows only the host of the URL.
- Migration 0025 adds the tables `user_notify_webhooks` and `decision_notifications`.

### Changed

- **A new project now starts with the project rules `decision.requests`, `stages.view` and `gates.enforce` turned on.** This is the change that makes the version 2.0. It applies to the first project of the first-run screen and to the projects you create later. Projects you made with 1.x keep their rules, and updating the app adds nothing to them. `vcs.facts` and `session.transcripts` stay off. The steps are in "Moving from 1.x to 2.0" of the desktop update guide.
- **The presence page and the sessions section of the dashboard show each session's state: working, waiting for a reply, or stopped.** A session that sent within the last 15 minutes is working. After that it no longer disappears from these two pages but shows as stopped, with the time since it last sent, for up to 24 hours. A session waiting for a person to answer a decision request shows as waiting for a reply, with the number of open requests. The list in `summary` and MCP `project_summary` still holds only the other sessions that sent within the last 15 minutes. This applies to every project, whatever the `decision.requests` rule says.

### Fixed

- The breadcrumb in the page header no longer leaves a wide gap after a short project or page name before the next "/".
- The session start notice now shows the server's error code when it refuses an automatic transcript upload, with guidance when the per-user transcript limit is reached.
- Issues in In Review are no longer counted as ready to start. Until now an issue waiting on a human showed up both under waiting on a human and under ready to start. This applies to `looptrack issue ready`, `summary`, the MCP tools `ready_issues` and `project_summary`, the Ready mark and filter on the board, the ready count on the project list, and the dashboard. `next` never took In Review issues, so it behaves as before. Backlog issues are still ready to start.
- On the board's bar, Leases, Presence, Memory, Messages and Token report now sit in a **More** menu, and only New issue and Dashboard stay on the bar. At a window width of 1280 the bar used to wrap onto two rows, and the issue count and time under the project name were cut off with "…". Like the account menu, the More menu opens without JavaScript.
- At window widths of about 601 to 760 pixels, the account menu on the board no longer drops to the second row of the bar. The board now shows only the avatar there and hides the display name. With the name shown, the first row did not fit.
- At window widths of 601 to 1000 pixels, an action on the bar now sits right next to the account menu, such as Board on the dashboard. A gap used to open between them.

---

2.0.0 の最初のリリース候補です。プレリリースとして公開するので、GitHub Releases の Latest は `v1.9.1` のままです。以下は `v1.9.1` からの変更です。

この版の中心は AI のセッションが人に判断を求める仕組みと、イシューが Done までに通る工程の段階です。新しく作ったプロジェクトは判断の依頼・工程の段階の表示・工程の型ごとのゲートを入れた状態で始まります。既にあるプロジェクトのルールは変わりません（下の「変更」）。

データベースは新しい版の最初の起動で更新されます（マイグレーション 0021・0022・0023・0025）。プロジェクトにとって何が変わるかは、デスクトップ版の更新のガイドの「1.x から 2.0 への更新」にあります。

### 追加

- **プロジェクトのループの状態を 1 枚で見るダッシュボードの画面を足しました。** ボードの帯の「ダッシュボード」か `/p/{slug}/dashboard` で開きます。進行中と着手可能のイシュー・In Review のイシューと待っている時間・未応答のフィードバック・セッションとその状態が並びます。48 時間を超えて待っているイシューには印が付きます。直近の完了した 4 週の実測として、待ちの中央値・In Review を出るまでの中央値・人の入力 1 回あたりの AI の所要も出します。数え方は `summary`・在席の画面・`baseline` と同じで、画面は記録を読むだけです。プロジェクトを閲覧できる人なら誰でも開けます。実測の値はサーバが 10 分のあいだ持つので、記録より最大 10 分遅れることがあります。基準値を集計できないときもほかの区画は見られます。
- **プロジェクト別ルール `decision.requests`（2.0.0 から新しいプロジェクトでは入。下の「変更」）を入れたプロジェクトで、AI のセッションが人に判断を求められるようにしました。** 依頼には止めているイシュー・問い・2〜5 個の選択肢・推奨の案とその理由・答えが無いときの扱いを書きます。`wait` は待ち続け、`recommended` は期限を過ぎたら推奨の案で進みます。依頼を出すのは `looptrack decision ask` か MCP の `decision_ask` です。読むのと取り下げは `looptrack decision list`・`show`・`withdraw` と MCP の `decision_list`・`decision_status`・`decision_withdraw` で行います。答えられるのは回答者に指定された本人だけで、`/p/{slug}/decisions` の判断の依頼の受信箱から答えます。CLI・MCP・API からは答えられないので、AI が自分の依頼に自分で答えることはできません。受信箱には回答のフォームが付く自分宛ての表と、読むだけのほかの人宛ての表が並びます。並びは止めているイシューの多い順で、同じなら待っている時間の長い順です。回答すると止めているイシューに「判断:」のコメントが付きます。ダッシュボードには自分宛ての上位 5 件を出す「あなたの番」の区画が付き、在席の画面とダッシュボードでは返答待ちのセッションの状態の文が受信箱へのリンクになります。回答は依頼を出したセッションに届きます。ループ kit を入れていれば SessionStart と UserPromptSubmit の hook が AI の文脈に差し込み、MCP の `next`・`set_status` の応答も末尾に添えます。読むだけの MCP の `project_summary` には届いていない件数だけが出ます。サーバは届いた記録を先に付けてから回答を渡すので、hook と MCP が重なっても同じセッションに届くのは 1 回だけです。記録の後で注入の前に hook が落ちたときは `decision_status` か `looptrack decision show <id>` で読み直せます。届いた先は `looptrack decision show <id> --json` と `decision_status` の `receipts` で確かめられます。人への知らせは画面と Webhook（下の項目）で、メールはありません。デスクトップ版の画面はログインが要らないので、同じ PC で動く AI も Web のセッションを作って答えられます。塞いではいないので、回答を根拠にするときはこの点を踏まえてください。
- マイグレーション 0021 で表 `decision_requests`・`decision_request_events`・`decision_request_receipts` を足しました。
- **プロジェクト別ルール `stages.view`（2.0.0 から新しいプロジェクトでは入。下の「変更」）を入れたプロジェクトで、イシューごとの工程の段階を読めるようにしました。** 工程の型はイシューの型から決まります。bug と test は赤・修正・緑・CI・マージ、requirement と task は解決案・設計・赤・実装・緑・CI・PR・マージ、design は実装・検査・マージの順に通ります。ラベル `flow:bug`・`flow:feature`・`flow:docs`・`flow:irreversible` で上書きでき、epic は段を持ちません。段は判断の依頼の回答・検証の記録・コミット・PR と CI とマージの事実からサーバが読む時点で導きます。書き込む欄は無いので段を通ったことにする手段もありません。読むのは `looptrack issue stages <ID>`・MCP の `issue_stages`・`GET /api/v1/issues/{id}/stages` で、ダッシュボードには進行中の上位 5 件の「工程の進み」の区画が出ます。CI・PR・マージの段はイシューに結んだ PR・CI・マージの事実から判定します。判定するのはルール `vcs.facts` も入れたプロジェクトだけで、ほかでは `available: false` で返ります。ダッシュボードで段階を読み取れなかったときは区画に取れなかったことが出て、ほかの区画はそのまま見られます。コミットは送ったセッションがその時刻に In Progress にしていたイシューに結ぶので、2 件を同時に In Progress にしたセッションのコミットは両方に数えます。`looptrack decision ask` に、承認する段を示す `--stage` と承認に当たる選択肢を示す `--approve-choice` を足しました。
- マイグレーション 0022 で `decision_requests` に列 `stage` と `approve_choice` を足しました。
- **プロジェクト別ルール `vcs.facts`（既定は切）を入れたプロジェクトで、PR・CI・マージの事実をイシューに記録できるようにしました。** 事実は手元の `looptrack` が gh と git で読んで送ります。サーバは GitHub に問い合わせず、GitHub のトークンも持ちません。`looptrack vcs sync` は remote が `github.com` か `GH_HOST` のホストを指すときに `gh pr view` で PR と CI を読み、マージの SHA は git で読みます。手で足すのは `looptrack vcs record <ID> --pr <URL>` か `--merge <SHA>` で、GitLab などの PR はこれで入れます。読むのは `looptrack vcs show <ID>`・MCP の `issue_vcs`・`GET /api/v1/issues/{id}/vcs` です。ループ kit を入れていれば既にある hook が裏で `vcs sync` を起こします。契機は `git push`・`gh pr create`・`gh pr merge`・`gh pr checks` の成功と、セッションの開始の fetch の成功です。gh が無いときは AI に 1 行で知らせ、同じ知らせは 1 セッションに 10 分に 1 回までです。イシューを示さなければ、ブランチ名の中の ID・そのブランチにコミットを送ったセッションが着手中だったイシュー・PR の題とコミットの件名の中の ID の順に結びます。どれにも当たらない事実は記録しません。CI の結果は gh で読んだものだけを受けます。記録には出どころ（`gh`・`git`・`manual`）が残ります。サーバは事実が本物かを確かめないので、偽の gh を PATH に置けば偽の事実を送れます。記録は工程の段階の CI・PR・マージの段の根拠になります。
- マイグレーション 0023 で追記専用の表 `issue_vcs_events` を足しました。
- **プロジェクト別ルール `gates.enforce`（2.0.0 から新しいプロジェクトでは入。下の「変更」）を入れたプロジェクトで、Done に工程の型ごとの段の証跡を求められるようにしました。** 既定では bug は赤と緑、機能は設計の承認と緑、文書は検査、取り返しのつかない操作は計画の承認と確認を求めます。求める段は `gates.require` で型ごとに変えられます。人の承認は判断の依頼の回答で記録し、型ごとに 1 回までです。bug と文書には課しません。証跡の欠けた Done は拒み、文面に欠けた段ごとの次の行動を出します。`--override "理由"` で通すと、上書きは `looptrack issue baseline` の規則ごとの回数に出ます。ループ kit を入れていれば、承認を待っているイシューの Edit・Write を hook `pre-tool-scope-guard` が止めます。Bash での書き込みは止めません。ルールを入れていないプロジェクトの動きは変わりません。
- **あなたが回答者の判断の依頼が出たときに、Webhook で知らせを受け取れるようにしました。** 送り先はアカウント設定画面の「判断の依頼の知らせ（Webhook）」で設定します。既定では送り先が無いので設定するまで何も送りません。サーバは依頼ごとに JSON を 1 回送ります。中身は問いの 1 行目の要約・イシューの ID・プロジェクトで、チャットの受け口がそのまま表示できるよう `text` と `content` に同じ文を入れます。受信箱へのリンクはサーバに `LOOPTRACK_PUBLIC_URL` が設定されているときだけ付けます。イシューの本文・選択肢・根拠は載せません。受け付けるのは `https://` の URL だけです。利用者名やパスワードを含む URL は拒み、ループバック・私設・リンクローカルの宛先には実際に接続する IP で確かめて接続しません。リダイレクトとプロキシは使わず 5 秒で諦めます。送信に失敗してもやり直しません。依頼はどちらでも記録され、失敗はサーバのログと記録に残り、アカウント設定画面に最後の結果が出ます。画面には URL の host だけを出します。
- マイグレーション 0025 で表 `user_notify_webhooks` と `decision_notifications` を足しました。

### 変更

- **新しく作ったプロジェクトがプロジェクト別ルール `decision.requests`・`stages.view`・`gates.enforce` を入れた状態で始まるようにしました。** この版を 2.0 と呼ぶのはこの変更のためです。初回の画面で作る最初のプロジェクトにも、後から作るプロジェクトにも効きます。1.x で作ったプロジェクトのルールは変わらず、アプリを更新しても何も足しません。`vcs.facts` と `session.transcripts` は切のままです。手順はデスクトップ版の更新のガイドの「1.x から 2.0 への更新」にあります。
- **在席の画面とダッシュボードのセッションの区画に、作業中・返答待ち・停止の状態を出すようにしました。** 15 分以内に送ってきたセッションは作業中です。15 分を超えても 2 つの画面からは消えず、24 時間まで停止と経過時間つきで並びます。判断の依頼に人の回答を待っているセッションは返答待ちになり、未回答の依頼の件数が付きます。`summary` と MCP の `project_summary` に載るのはこれまでどおり 15 分以内に送ったほかのセッションだけです。ルールのキー `decision.requests` に関わらず全プロジェクトで変わります。

### 修正

- 画面の上部のパンくずで、短いプロジェクト名や画面名の後ろ、次の「/」の前に広い空白が出なくなりました。
- 会話記録の自動送信がサーバに拒まれたとき、セッション開始の知らせにサーバのエラーのコードを出すようにしました。1 利用者の上限に達したときは対処を案内します。
- In Review のイシューを着手可能に数えないようにしました。これまでは人の判断待ちのイシューが「人の判断待ち」と「着手可能」の両方に並んでいました。対象は `looptrack issue ready`・`summary`・MCP の `ready_issues` と `project_summary`・ボードの着手可能の印と絞り込み・プロジェクトの選択の画面の件数・ダッシュボードです。`next` はもともと In Review を取らないので変わりません。Backlog のイシューは引き続き着手可能に出ます。
- ボードの帯の「占有」「在席」「記憶」「連絡」「レポート作成」を「その他」のメニューに畳みました。帯に残るのは「起票」と「ダッシュボード」です。これまでは幅 1280 の画面で帯が 2 段に折り返し、プロジェクト名の下の件数と時刻が「…」で切れていました。メニューは利用者メニューと同じく JS を使わずに開きます。
- 幅 601〜760px 前後のボードで、利用者メニューが帯の 2 行目へ落ちないようにしました。この幅では表示名を畳んでアバターだけを出します。表示名を出すと 1 行目に収まりませんでした。
- 幅 601〜1000px の帯で、画面の操作が利用者メニューのすぐ左に付くようにしました。ダッシュボードの「ボード」などが当たります。これまでは 2 つの間に隙間が空いていました。

## [1.9.1] - 2026-12-02

1.9.1 fixes the Japanese wording of the "Limits of the data" section of
`looptrack issue baseline`. It becomes the Latest release on GitHub Releases.

### Fixed

- The Japanese text of the "Limits of the data" section of `looptrack issue baseline` no longer repeats the word for "record" after the name of the red-to-green value. Only the wording changed; the figures are the same.

---

1.9.1 では `looptrack issue baseline` の「データの限界」の日本語の文面を直しました。GitHub Releases の Latest はこの版になります。

### 修正

- `looptrack issue baseline` の「データの限界」で、「赤から緑までの記録の記録」のように「記録」が重なって出ていた日本語の文面を直しました。変わったのは文面だけで、数値は変わりません。

## [1.9.0] - 2026-12-01

1.9.0 adds `looptrack issue baseline`, which reports baseline figures from the
v1 records, and fixes how token usage counts human messages from Claude Code.
It becomes the Latest release on GitHub Releases. The desktop app was unchanged
in 1.8.1, so the changes below are relative to `v1.8.0`.

### Added

- **`looptrack issue baseline` reports baseline figures from the v1 records (experimental).** For a project and a period it adds up five values: human instructions and waiting time, time in In Review, send-backs and overrides, red to green, and operations by channel. Each value comes with its count, its first and last record and a weekly breakdown. Two metrics and the limits of the data are shown with them. The default period is the last four completed weeks, and weeks start on Monday. The same figures are available at `GET /api/v1/projects/{slug}/baseline`. The counting may still change, so the response carries the version of its definition.

### Fixed

- Token usage now counts a human message that Claude Code writes as a list of blocks. A message with an image attached, and one that Claude Code prefixed with a system reminder, were not treated as instructions. `human.pure` came out low, and the responses and work time that followed were added to the previous instruction. Token totals and conversation IDs do not change, so snapshots already sent stay in the same conversation. The count rises from the next snapshot a conversation sends, and older snapshots are not rewritten. Answers to a question dialog and messages from other sessions are still not counted.

---

1.9.0 では v1 の記録から基準値を集計する `looptrack issue baseline` を足し、トークン計測で Claude Code の人の発言を数え漏らしていた不具合を直しました。GitHub Releases の Latest はこの版になります。デスクトップ版は 1.8.1 で変わっていません。以下は `v1.8.0` からの変更です。

### 追加

- **`looptrack issue baseline` で v1 の記録から基準値を集計できるようになりました（実験的）。** プロジェクトと期間を指定すると 5 つの値を出します。人の指示の回数と待ち時間・In Review の滞留・差し戻しと上書き・赤から緑まで・操作の経路ごとの件数です。値ごとに件数と最初と最後の記録と週ごとの内訳が付き、2 つの指標とデータの限界も並びます。既定の期間は直近の完了した 4 週で、週は月曜に始まります。同じ集計は `GET /api/v1/projects/{slug}/baseline` からも読めます。数え方はまだ変わることがあるので、応答に定義の版を入れました。

### 修正

- Claude Code がブロックの並びで書く人の発言もトークン計測で 1 回の指示に数えるようになりました。画像を付けた発言と、Claude Code が system-reminder を前に付けた発言は指示として扱われていませんでした。そのため `human.pure` が実際より小さく出て、後に続く応答と所要は前の指示に付いていました。トークンの累計と会話 ID は変わらないので、送信済みのスナップショットは同じ会話のままです。件数は会話が次に送るスナップショットから増え、過去のスナップショットは書き換えません。質問の画面の回答とほかのセッションからの連絡は、これまでどおり数えません。

## [1.8.0] - 2026-11-30

1.8.0 is a stable release. It carries the same changes as `v1.8.0-rc.1`, and
nothing was added after the release candidate. It becomes the Latest release
on GitHub Releases. The changes below are relative to `v1.7.0`.

This version is mostly fixes to the hooks. Their messages now follow your
display language, the context size warning reaches sessions driven by other
sessions, and the hook record keeps its `deny` and `ask` lines through a long
offline spell. One default changes: `looptrack issue init` places the loop
rules in one language only, so run it again in each project. Upgrading from
1.7.0 needs no extra steps.

### Changed

- When the handoff freshness check runs with the `command` backend and the
  command answers "stale" (exit code 1), the block message now carries the
  command's standard output after the fixed line, so the agent can read what
  is stale. The output is masked for credentials and cut at 5 lines and 400
  characters; an empty output leaves the message as before.
- `looptrack issue init` now places the loop rules in the language of the installation only, as `.claude/rules/looptrack-loop/<name>.md`, and no longer places `en/`. Claude Code reads every md under `.claude/rules/`, subdirectories included, so with both languages in place both entered the context in every session (the five English files alone are about 100,000 characters). The next init removes an `en/` left by an earlier init when it still matches the kit, and keeps one edited by hand with a note. The language of the installation is decided the same way as the hooks' messages: `LOOPTRACK_LANG`, then the display language last received from that server, then `LC_ALL`, `LC_MESSAGES` and `LANG`, then English. Run `looptrack issue init` again after changing the language.

### Fixed

- The context size warning now reaches a session that runs only on messages from other sessions. It used to skip every prompt that was a task notification, a message from another session, a subagent's report or a Stop hook's send-back, so a child session started by a coordinating session got no warning however large its context grew. The warning measures the transcript and never reads the words of the prompt, so it now judges those prompts as well. It still warns again only after the context grows by another 100,000 tokens.
- A long offline spell no longer pushes the `deny` and `ask` lines out of the hook verdict record. The hooks now write `error` and `timeout` lines to their own file, `hook-log-errors.jsonl`, next to `hook-log.jsonl`, and each file is rotated separately at 1 MiB. `looptrack issue failures` reads both files, and the lines already in `hook-log.jsonl` are still counted.
- The hooks' injections and block messages now follow your display language, as the CLI already did. A session started from the desktop app has no `LANG`, so they used to come out in English even when your display language was Japanese. The CLI keeps the language the app's server declares, and the hooks read it. The order is now the same as the CLI's: `LOOPTRACK_LANG`, then that language, then `LC_ALL`, `LC_MESSAGES` and `LANG`. To get the hooks in English, set `LOOPTRACK_LANG=en`.
- `looptrack hook <name>` with a name the binary does not know no longer crashes when `LOOPTRACK_HOOK_DEBUG=1` is set. It used to exit with code 2, which Claude Code treats as a block. An unknown name still passes with exit code 0 and prints nothing, and it is now recorded as an `error` in the hook log, so a misspelled hook name in the wiring can be found afterwards.

### Added

- Moving a bug with no verify commands to In Review or Done now returns a note when the issue has neither an attachment nor a verify record. Nothing is rejected, and the record and the Done check stay the same. The evidence check only looks at issues with verify commands, so a project that never writes them used to close bugs without the check ever firing. The note names the two ways to clear it: attach the test output with `looptrack issue attach <ID> <file>`, or write the section and record it with `looptrack issue verify <ID> --attach-output`. It arrives in the same places as the other evidence note: `messages` and `evidence_notice` over REST, the text and `evidence_notice` over MCP, the CLI output, and the web form. The guide's "Evidence" section now asks for the section on a bug as well.

---

1.8.0 は正式版です。中身は `v1.8.0-rc.1` と同じで、リリース候補の後に足した変更はありません。GitHub Releases の Latest はこの版になります。以下は `v1.7.0` からの変更です。

この版は hook の修正が中心です。hook の文面が表示の言語に従うようになり、文脈の大きさの警告は他のセッションからの連絡だけで動くセッションにも届きます。オフラインが続いても hook の記録から `deny` と `ask` の行が押し出されません。既定の動きが 1 つ変わります。`looptrack issue init` が loop の rules を 1 つの言語だけ置くようになったので、各プロジェクトで `looptrack issue init` をやり直してください。1.7.0 から上げるときに追加の手順は要りません。

### 変更

- 引き継ぎの鮮度ガードが `command` バックエンドで、判定コマンドが「古い」（終了コード 1）と答えたとき、差し戻しの文に固定の 1 行に続けて判定コマンドの標準出力を添えるようにしました。何が古いのかを AI が読めます。出力は資格情報をマスクして 5 行・400 字で切ります。出力が空なら文面は従来のままです。
- `looptrack issue init` は loop の rules を導入時の言語の 1 本だけ `.claude/rules/looptrack-loop/<名前>.md` に置き、`en/` を置かなくなりました。Claude Code は `.claude/rules/` の下の md を階層ごと読むので、両方を置くと両方が毎セッション文脈に入っていました（英語の 5 本だけで約 10 万字）。以前の init が置いた `en/` は配布物と同じ内容なら次の init で片付けます。手で変えたものは残して注意を出します。導入時の言語は hook の文面と同じ決め方で、`LOOPTRACK_LANG` → その接続先から最後に受け取った表示の言語 → `LC_ALL`・`LC_MESSAGES`・`LANG` → 英語の順に決まります。言語を変えたら `looptrack issue init` をもう一度実行してください。

### 修正

- 文脈の大きさの警告が他のセッションからの連絡だけで動くセッションにも届くようになりました。タスクの通知・他セッションからの連絡・サブエージェントの報告・Stop の差し戻しの理由をプロンプトとして受けたときは判定しない作りでした。だから取りまとめ役が起こした子のセッションには、文脈がどれだけ膨らんでも警告が出ませんでした。警告は会話記録の大きさを測るだけでプロンプトの語は読まないので、これらのプロンプトでも判定します。再警告はこれまでどおり 10 万トークン増えるごとです。
- オフラインが続いても hook の判定の記録から deny と ask の行が押し出されなくなりました。`error` と `timeout` の行は `hook-log.jsonl` の隣の `hook-log-errors.jsonl` に書き、1 MiB で回すのもファイルごとです。`looptrack issue failures` は両方を読みます。すでに `hook-log.jsonl` にある行も数えます。
- hook の注入と block の文面が、CLI と同じく表示の言語に従うようになりました。デスクトップアプリから起動したセッションには `LANG` が無いので、表示の言語が日本語でも英語で出ていました。CLI がアプリのサーバの宣言した言語を残し、hook がそれを読みます。順は CLI と同じ `LOOPTRACK_LANG` → その言語 → `LC_ALL`・`LC_MESSAGES`・`LANG` です。hook だけを英語にしたいときは `LOOPTRACK_LANG=en` を指定してください。
- `looptrack hook <名前>` に実行ファイルの知らない名前を渡したとき、`LOOPTRACK_HOOK_DEBUG=1` を立てていても落ちなくなりました。以前は終了コード 2 で終わり、Claude Code はこれを差し戻しとして扱っていました。知らない名前はこれまでどおり何も出さずに終了コード 0 で通ります。今回から hook の記録に `error` として残るので、配線の名前の打ち間違いを後から見つけられます。

### 追加

- 検証コマンドが無い bug を In Review か Done にしたとき、そのイシューに添付も verify の記録も無ければ注意を返すようにしました。拒否はせず記録と Done の判定も変わりません。エビデンスの関門は検証コマンドのあるイシューしか見ないので、検証コマンドを書かないプロジェクトでは関門が 1 回も働かないまま bug が閉じていました。注意には消し方を 2 つ書いています。`looptrack issue attach <ID> <ファイル>` でテストの出力を添付するか節を書いて `looptrack issue verify <ID> --attach-output` で記録します。届く場所はほかのエビデンスの注意と同じで、REST の `messages` と `evidence_notice`・MCP の本文と `evidence_notice`・CLI の出力・Web のフォームです。guide の「エビデンス」にも、bug に節を書くよう促す 1 項目を足しました。

## [1.7.0] - 2026-11-29

1.7.0 adds two ways to keep an AI agent inside its task: an issue's change
scope and a per-project list of commands that cannot be undone. Two defaults
change, so read Changed first: hook verdicts are now recorded on the local
machine, and the git guard denies a command that puts an irreversible form
after a confirming one. Upgrading from 1.6.2 needs no extra steps. Run
`looptrack issue init` again in each project to wire the new hooks.

### Changed

- Hook verdicts are now recorded by default. The hooks append the deny, ask, block, error and timeout verdicts (and panics) to `<state dir>/.looptrack-freshness/hook-log.jsonl`, and the record stays on the local machine. A line holds seven fields only: `ts`, `hook`, `event`, `decision`, `session`, `subagent` and `kind`. The command, the prompt, the wording of the reason and paths are never written. `LOOPTRACK_LOOP_HOOK_LOG=1` records every verdict, pass included, and `LOOPTRACK_LOOP_HOOK_LOG=0` records nothing. Past 1 MiB the file is rotated to `.1`, one generation only, and a failed write never changes the verdict. When a hook lets things through because of an internal failure, the record says `error` instead of `pass`. Examples are a file it could not read, a git or server failure, and running out of time. `kind` names the failure, such as `remote-sync: fetch_failed`, and the output and the exit code stay the same. A missing server or git setting is not counted as a failure.
- The git guard is stricter about a command that chains a confirming form and an irreversible one. A command such as `git add -A && git reset --hard` is now stopped with `deny`. It used to stop at the first `ask` form and return `ask`, so in bypass permissions mode, where `ask` is not confirmed, the `git reset --hard` after it ran without a check. The guard still returns the `ask` when no `deny` form follows, including when the search runs out of time on a large command.
- The git guard's refusal of a write through `git -C`, `--work-tree` or `--git-dir` that points outside the current worktree now says how to write to a worktree you created yourself: `cd` into it first and run the command there without `-C`. The refusal itself is unchanged.

### Added

- A new per-project rule key `irreversible` registers, as regular expressions, the commands that cannot be undone, such as a deploy script or a migration. Each entry has `pattern`, `decision` (`deny` or `ask`; `deny` when left out) and an optional `message`. `looptrack project rules set` rejects an invalid regular expression, a pattern that matches the empty string, more than 50 entries and a field over 500 characters. The server itself refuses nothing. The summary response carries the list as `irreversible_commands`, `looptrack issue summary` keeps a copy on the machine when it knows the conversation's session, and the loop git guard (`pre-tool-git-guard`) reads that copy to stop a matching Bash command or ask first. The command is read the same way as for the git checks, so prefix words, `bash -c` and `eval` are unwrapped. Exempt a command with `LOOPTRACK_LOOP_IRREVERSIBLE_ALLOW`. `LOOPTRACK_LOOP_GIT_GUARD_ALLOW` still turns off the git checks alone and leaves the pattern check in place. When the server cannot be reached, the previous copy is used. With no copy at all, commands go through and the SessionStart summary says so in one line (only when loop is installed and a token is set). Codex does not wire the git guard, so nothing is stopped there.
- An issue body can carry a `## Change scope` section with `touch:` and `do not touch:` lines listing paths from the top of the worktree (`**`, `*`, `?` and `[…]` globs; the Japanese heading `## 変更範囲` with `触る:` and `触らない:` works too). A path with parentheses or square brackets, such as `app/(admin)/**` or `app/[id]/**`, is read as written, and `**` works only as a whole level. `next` returns the section as `change_scope` and shows it in its text, and the summary adds `change_scope` to each issue in progress that has one. The loop hook `pre-tool-scope-guard` reads a local copy of the scopes this session has in progress and asks the user before an Edit or Write (NotebookEdit and MultiEdit included) touches a path that matches any "do not touch" or none of the "touch" entries. Nothing is checked while no issue is in progress or while any issue in progress has no section. Handoff files, the memory store and looptrack's own state files are never checked. After `next`, `status`, `close` and `push` (and next, set_status and update_issue over MCP) the copy is fetched again before the next edit, and a copy older than 10 minutes is fetched again too; with no copy and no server in reach, edits go through. Writes through Bash are not checked, and Codex and Copilot do not wire this hook.
- Claude Code sessions are now less likely to lose their in-progress issues and decisions across compaction. The new `pre-compact-instructions` hook (PreCompact) tells the summary to keep the IDs of the in-progress issues, what was decided and the options that were dropped. The new `session-start-compact` hook (SessionStart, only when the source is `compact`) re-injects the title and acceptance criteria of the issues this session has in progress. When the server is slow, the IDs and titles still come back, and acceptance criteria that did not arrive in time are replaced by a pointer to read the issue again. The newest handoff sections come back through `session-start-memories` as before. Neither hook stops compaction. Codex and Copilot are not wired.
- `looptrack issue verify <ID> --expect-fail` records the commands that fail before the change as a red record, kept apart from ordinary verify records (exit code 0 when recorded, 3 when no command failed (fail or timeout) and nothing was recorded). Over MCP, set `expect_fail` of `report_verify`. A red record does not count as the latest verify, so `verify.require_on_close` and the evidence check behave as before. A server without this feature answers 404, and nothing is recorded.
- New per-project rule keys `verify.require_red_first` (off by default) and `verify.red_first_types` (bug and test when left out). With the rule on, Done is rejected for an issue of those types unless at least one of its verify commands was red first and green after. Red and green are matched by the command string, and the rejection can be overridden with a reason.
- When the same verify command fails three times in a row, the response of `looptrack issue verify` and of `report_verify` over MCP carries a notice (`repeat_notice`) naming the command, the count and `looptrack issue status <ID> "In Review" --comment "…"`, so that the AI stops adding fixes and asks a person. The per-project rule key `verify.repeat_fail_threshold` changes the count (1 to 200). The notice blocks nothing: the record is kept and the Done check does not change. Red records are not counted, and the count starts over when the command passes or the issue moves to In Review. Below the threshold the response is the same as before.
- The project rule `usage` takes `budget`, a token budget per issue type (or `default`), and `weights` for converting the four kinds of tokens to input-equivalent tokens (defaults: input 1, output 5, cache creation 1.25, cache read 0.1; a weight over 1000 is rejected). Once an issue is over its budget, `next`, status changes and `verify` records return a note with the overrun and the command that moves it to In Review; nothing is refused. `looptrack issue usage show` and the MCP tool `issue_usage` show the input-equivalent total and the budget.
- `looptrack issue failures` counts hook verdicts and bugs side by side for a period. It counts the hook verdict record by hook and by verdict, and the bugs filed in the period by their `harness:` label for the missing element (`harness:contract`, `harness:map`, `harness:tool`, `harness:state`, `harness:sensor`, `harness:exit`, `harness:wall`). The tally runs locally and sends nothing new to the server; when the server cannot be reached, only the hook tally is shown. The output holds counts and nothing else. With no record, the command says there are 0 entries and how to turn recording back on when `LOOPTRACK_LOOP_HOOK_LOG=0` has turned it off, and that `LOOPTRACK_LOOP_HOOK_LOG=1` adds the pass verdicts. The iteration discipline in the kit now asks for one of these labels when filing a bug.
- The token report now has a "Bugs by missing element" table. `looptrack issue usage report --json` counts the bugs filed from the start of the report's period up to its data end by their `harness:` label, on the local machine, and adds the counts as `bugs_by_harness`. It reads the existing issue list only, so an older server works too. With zero bugs the table still lists every element at 0. When the bugs cannot be read, the figures and the report are still made, and the PDF says so where the table would be.

### Fixed

- If the task-mode hook cannot record the detected mode (the state directory is not writable), it now says so in a system message with the path. It used to continue in silence, so review mode stopped blocking edits without anyone noticing.
- If the hook that records a completed task (a commit, or an issue moved to Done) cannot write its mark to the state directory, it now says so in a system message with the path. It used to drop the mark in silence, so the handoff freshness guard never asked for an update.
- The issue freshness check no longer clears its record of referenced issues when it could not reach the server. It still lets the turn end, as before, but it used to forget the referenced issues too, so the next check after the server came back missed issues that were never updated. The record is cleared only when the server answered and nothing was stale.
- `looptrack gates` now stops with exit code 2 and a message when `LOOPTRACK_LOOP_GATES_STAGES` holds only whitespace. It used to run no stage and exit 0, which read as all gates green. An empty value still falls back to the default stages (build lint test).
- In a Claude Code session whose hooks keep their record under the main worktree, `looptrack issue-freshness ack` run inside a worktree made with `git worktree add` now reaches that record. It used to look only under the worktree it ran in, so the ack landed in another session's record and the issue freshness check kept asking for the update.
- `looptrack timeline list --help` now describes `--pending` as showing only what is undelivered or unacknowledged for this session. It used to show the description of `--pending` for `looptrack timeline commit`.

---

1.7.0 では AI エージェントを作業の範囲の中に留める仕組みを 2 つ足しました。イシューの変更範囲と、プロジェクトごとの取り消せないコマンドの一覧です。既定の動きが 2 つ変わるので先に「変更」を読んでください。hook の判定を手元に記録するようになり、git ガードは確認の形の後ろに取り返しのつかない形を並べたコマンドを `deny` で止めます。1.6.2 から上げるときに追加の手順は要りません。各プロジェクトで `looptrack issue init` をやり直すと新しい hook が配線されます。

### 変更

- hook の判定の記録が既定で入になりました。deny・ask・block・error・timeout の判定と panic を `<state dir>/.looptrack-freshness/hook-log.jsonl` に追記し、記録は手元に残ります。1 行に入るのは `ts`・`hook`・`event`・`decision`・`session`・`subagent`・`kind` の 7 欄だけです。コマンド・プロンプト・理由の文面・パスは書きません。`LOOPTRACK_LOOP_HOOK_LOG=1` で pass を含むすべての判定を記録し、`LOOPTRACK_LOOP_HOOK_LOG=0` で何も記録しません。1 MiB を超えたら `.1` へ 1 世代だけ回し、書けなくても判定は変えません。hook が内部の失敗で何もせずに通したときは、記録の判定が pass でなく error になります。ファイルを読めない・git やサーバが失敗した・時間切れといった場合で、`kind` に `remote-sync: fetch_failed` のような種類の語が入ります。出力と終了コードは変わりません。サーバや git の設定が無いことは失敗に数えません。
- git ガードの判定が厳しくなりました。`git add -A && git reset --hard` のように確認の形の後ろに取り返しのつかない形を並べたコマンドは `deny` で止まります。以前は最初の `ask` の形で判定を終えて `ask` を返していました。bypass permissions では `ask` が確認されずに通るので、後ろの `git reset --hard` が確認なしで走っていました。後ろに `deny` の形が無ければ `ask` を返します。大きなコマンドで探すのが時間切れになったときも同じです。
- いまの作業ツリーの外を指す `git -C`・`--work-tree`・`--git-dir` の書き込みを git ガードが止めたときの理由に、自分で作った作業ツリーへ書く方法を足しました。先にその作業ツリーへ `cd` してから `-C` を付けずに実行します。止める範囲は変えていません。

### 追加

- プロジェクト別ルール `irreversible` を足しました。配置のスクリプトやマイグレーションのような取り消せないコマンドの型を正規表現で登録します。要素は `pattern`・`decision`（`deny` か `ask`。省略すると `deny`）・任意の `message` です。不正な正規表現・空の文字列に一致する型・50 件を超える並び・500 文字を超える欄は `looptrack project rules set` が拒否します。サーバ自体は何も拒否しません。summary の応答が並びを `irreversible_commands` で返し、会話のセッションが分かるときは `looptrack issue summary` が手元に写しを置きます。loop の git ガード（`pre-tool-git-guard`）はその写しを読み、型に当たる Bash のコマンドを止めるか確認を求めます。コマンドの読み方は git の判定と同じで、前置の語・`bash -c`・`eval` をほどきます。例外は `LOOPTRACK_LOOP_IRREVERSIBLE_ALLOW` です。`LOOPTRACK_LOOP_GIT_GUARD_ALLOW` はこれまでどおり git の判定だけを外し、型の判定は残します。サーバに届かないときは前の写しで判定します。写しが無ければコマンドを通し、SessionStart の要約でそのことを 1 行知らせます（loop が入っていてトークンがあるときだけ）。Codex は git ガードを配線していないので止まりません。
- イシューの本文に「## 変更範囲」節を書けるようにしました。「触る:」と「触らない:」の行に、作業ツリーの最上位からのパスを `**`・`*`・`?`・`[…]` のグロブで並べます。英語の見出し `## Change scope` と行の `touch:`・`do not touch:` でも書けます。括弧を含むパス（`app/(admin)/**`・`app/[id]/**`）は書いたとおりに読みます。`**` は段まるごとのときだけ使えます。`next` は節を `change_scope` として返して文面にも出し、summary は節のある着手中のイシューに `change_scope` を付けます。loop の hook `pre-tool-scope-guard` はこのセッションの着手中の範囲の写しを読み、Edit・Write（NotebookEdit・MultiEdit を含む）がどれかの「触らない」に当たるか、どの「触る」にも当たらないパスを編集する前に利用者に確認を求めます。着手中のイシューが無いときと、節の無いイシューが 1 件でも着手中のときは何も確かめません。引き継ぎのファイル・記憶の置き場・looptrack の状態の置き場は確かめません。`next`・`status`・`close`・`push`（MCP は next・set_status・update_issue）の後と、写しが 10 分より古いときは次の編集の前に写しを取り直します。写しが無くサーバにも届かなければ編集を通します。Bash での書き込みは見ません。Codex と Copilot にはこの hook を配線していません。
- Claude Code で、コンパクションをまたいでも着手中のイシューと決めたことを失いにくくしました。新しい hook `pre-compact-instructions`（PreCompact）が、要約に着手中のイシューの ID・決めたこと・捨てた案を残すよう指示します。新しい hook `session-start-compact`（SessionStart）は `source` が `compact` のときだけ動き、コンパクションの後にこのセッションが着手中のイシューの題と受け入れ条件を入れ直します。サーバが遅いときも ID と題は必ず入れ、間に合わなかった受け入れ条件は読み直しの案内に替えます。引き継ぎの新しい節はこれまでどおり `session-start-memories` が入れます。どちらもコンパクションは止めません。Codex と Copilot には配線していません。
- `looptrack issue verify <ID> --expect-fail` で、変更の前に失敗したコマンドを着手時の赤として記録できます。通常の verify の記録とは別に残ります（記録したら終了コード 0、失敗（fail か timeout）したコマンドが 1 行も無くて記録しなかったら 3）。MCP では `report_verify` の `expect_fail` を使います。赤の記録は直近の verify に数えないので、`verify.require_on_close` とエビデンスの網の判定は変わりません。この機能の無いサーバは 404 を返して何も記録しません。
- プロジェクト別ルールに `verify.require_red_first`（既定は切）と `verify.red_first_types`（省略時は bug と test）を足しました。入にすると、その型のイシューは検証コマンドのうち 1 行以上で先に赤・後に緑がそろわないと Done にできません。赤と緑はコマンドの文字列で結び、理由を付ければ上書きできます。
- 同じ検証コマンドが 3 回続けて失敗すると、`looptrack issue verify` と MCP の `report_verify` の応答に知らせ（`repeat_notice`）が付きます。知らせはコマンドと回数と `looptrack issue status <ID> "In Review" --comment "…"` を示し、AI が直しを重ねずに人に諮るよう促します。回数はプロジェクト別ルールの `verify.repeat_fail_threshold` で 1 から 200 の間で変えられます。知らせは何も拒否せず、記録は残り Done の判定も変わりません。着手時の赤は数えず、そのコマンドが成功したときと In Review にしたときに数え直します。しきい値に届かない応答はこれまでと同じです。
- プロジェクト別ルール `usage` に `budget` と `weights` を足しました。`budget` はイシューの型ごとか `default` のトークンの上限で、`weights` は 4 種類のトークンを入力に換算する重みです。重みの既定は入力 1・出力 5・キャッシュ作成 1.25・キャッシュ読取 0.1 で、1000 を超える重みは拒否します。上限を超えたイシューでは `next`・状態の変更・`verify` の記録の応答に、超えた量と In Review に回すコマンドが出ます。拒否はしません。`looptrack issue usage show` と MCP の `issue_usage` は入力換算と上限を出します。
- `looptrack issue failures` で期間内の hook の判定と bug を並べて数えられます。hook の判定の記録は hook ごと・判定ごとに数え、期間内に起票した bug は欠けていた要素の `harness:` のラベルごとに数えます。ラベルは `harness:contract`・`harness:map`・`harness:tool`・`harness:state`・`harness:sensor`・`harness:exit`・`harness:wall` の 7 つです。集計は手元で行い、サーバへ新しく送るものはありません。サーバに届かないときは hook の集計だけを出します。出力に載るのは件数だけです。記録が無いときは 0 件であることを出します。`LOOPTRACK_LOOP_HOOK_LOG=0` で切っている場合の戻し方と pass も数えるときの `LOOPTRACK_LOOP_HOOK_LOG=1` も案内します。kit のイテレーションの規律には、bug の起票でこのラベルを付ける手順を足しました。
- トークンレポートに「欠けていた要素ごとの bug」の表が入りました。`looptrack issue usage report --json` がレポートの期間の始まりからデータ終端までに起票した bug を `harness:` のラベルごとに手元で数え、`bugs_by_harness` として集計に足します。読むのは既存のイシューの一覧だけなので古いサーバでも動きます。0 件でも要素ごとに 0 の行を出します。bug を読めなかったときも集計とレポートは作り、PDF の表の場所にその旨を書きます。

### 修正

- タスクモードの hook は判定したモードを状態の置き場に書けないと、システムメッセージで置き場のパスを知らせます。以前は黙って進んだので、確認モードの編集止めが効かなくなっても気づけませんでした。
- 作業の完了（コミットや、イシューを Done にしたこと）を記録する hook は、状態の置き場に印を書けないと、システムメッセージで置き場のパスを知らせます。以前は黙って捨てたので、引き継ぎの鮮度ガードが更新を求めませんでした。
- イシューの鮮度ガードはサーバに聞けなかったときに、参照したイシューの記録を消さないようにしました。これまでどおり止めずに通します。以前は記録まで消えたので、サーバが戻ったあとの検査で更新していないイシューを見逃していました。記録を消すのは、サーバが答えて古いイシューが無かったときだけです。
- `looptrack gates` は `LOOPTRACK_LOOP_GATES_STAGES` が空白だけのとき、メッセージを出して終了コード 2 で止まります。以前は 1 段も実行せずに 0 で終わり、全段が緑だったと読まれました。値が空文字のときはこれまでどおり既定の段（build lint test）を使います。
- Claude Code のセッションの hook が本体の作業ツリーの下に記録を置いているとき、`git worktree add` で作った作業ツリーの中で実行した `looptrack issue-freshness ack` がその記録に届くようにしました。以前は実行した作業ツリーの下だけを見ていました。そのため ack は別のセッションの記録に入り、イシューの鮮度ガードは更新を求め続けていました。
- `looptrack timeline list --help` の `--pending` の説明を「このセッションの未達と未了解だけを出す」に直しました。以前は `looptrack timeline commit` の `--pending` の説明が出ていました。

## [1.6.2] - 2026-11-21

1.6.2 makes the hooks that `looptrack issue init` wires with an absolute path
work on Windows without Git Bash, and keeps a failed install notice from going
unnoticed. The CLI bundled with the app on Windows now gives PATH advice that
matches where it lives. Run `looptrack issue init` again in each project to
rewrite the hooks.

### Fixed

- Hooks that `looptrack issue init` wires for Claude Code with an absolute
  path (when looptrack is not on PATH, in `.claude/settings.local.json`) now
  use Claude Code's exec form: the executable goes in `command` and the
  arguments in `args`. On Windows without Git Bash, Claude Code runs hooks in
  PowerShell, which rejected the old quoted path followed by words, so every
  tool call was blocked. Re-running init rewrites the old entries in place.
  This needs Claude Code 2.1.139 or later.
- When the CLI bundled with the desktop app on Windows runs `looptrack issue
  init` or `looptrack doctor`, the PATH advice now points to the tray menu's
  "Make the CLI available" and to `%LOCALAPPDATA%\Programs\looptrack`. The
  bundled CLI's own folder is not on PATH, and the old advice named a folder
  that the menu had not created yet.
- The SessionStart hook now gives its install notice up to 4 seconds instead of
  the summary's 2. On a slow machine, or when the local SQLite server was busy
  with the other SessionStart hooks, the notice timed out and was dropped in
  silence, so the install stayed at "Waiting for hook approval" even though
  the hook ran. When the notice still does not arrive, the last failure is kept on
  this machine and shown in the session summary and in
  `looptrack issue installed`.

### Added

- `looptrack doctor` suggests re-running init when the kit recorded in
  `.claude/.looptrack-kit.json` differs from the kit embedded in the running
  looptrack. Only installs made from the embedded kit are checked.
- On Windows, the steps that the MCP `setup` tool returns for Claude Code say
  that `looptrack issue verify` needs Git for Windows to run verification
  commands. Hooks work without it.

### Changed

- `looptrack doctor` run from the bundled CLI no longer says that the server
  has no looptrack for the platform. It prints one information line instead,
  because the bundled CLI is updated together with the app.

---

1.6.2 では `looptrack issue init` が絶対パスで配線するフックが、Git Bash の無い Windows でも動くようにしました。フックの導入済み通知が届かないまま気づかれない不具合も直しています。Windows のアプリに同梱の CLI は、置き場に合った PATH の案内を出すようになりました。各プロジェクトで `looptrack issue init` をやり直すとフックが書き直されます。

### 修正

- PATH に looptrack が無い端末で `looptrack issue init` が Claude Code に絶対パスで配線する hook（`.claude/settings.local.json`）を、Claude Code の exec form で書くようにしました。実行ファイルを `command` に引数を `args` に分けて書きます。Git Bash の無い Windows では Claude Code が hook を PowerShell で実行します。以前の書き方はそこで構文エラーになり、ツールの呼び出しがすべて止まっていました。init をやり直すと以前の配線をその場で書き換えます。Claude Code 2.1.139 以降が必要です。
- Windows のデスクトップ版に同梱の CLI で `looptrack issue init` や `looptrack doctor` を実行したとき、PATH の案内がトレイメニューの「CLI を使えるようにする」と `%LOCALAPPDATA%\Programs\looptrack` を示すようにしました。同梱の CLI のフォルダは PATH に入っていません。以前の案内はメニューを実行するまで無いフォルダを名指ししていました。
- SessionStart のフックが送る導入済み通知の打ち切りを、要約と同じ 2 秒から 4 秒に延ばしました。遅い PC や、ローカルの SQLite のサーバがほかの SessionStart のフックの書き込みで混んでいると、通知は時間切れになり黙って捨てられていました。フックは動いていても導入は未完了のままでした。それでも届かないときは最後の失敗をこの PC に残し、セッションの要約と `looptrack issue installed` に出します。

### 追加

- `.claude/.looptrack-kit.json` に記録した kit が実行中の looptrack に埋め込まれた kit と違うと、`looptrack doctor` が init のやり直しを促します。埋め込みの kit で入れた導入だけが対象です。
- Windows の Claude Code 向けに MCP の `setup` ツールが返す手順に、`looptrack issue verify` の検証コマンドには Git for Windows が要ることを書きました。hook は Git for Windows が無くても動きます。

### 変更

- 同梱の CLI で実行した `looptrack doctor` はサーバにその OS 向けの looptrack が無いという注意を出さなくなりました。同梱の CLI はアプリと一緒に更新されるので、代わりに情報の行を 1 行出します。

## [1.6.1] - 2026-11-16

1.6.1 fixes `looptrack issue init` for projects whose Codex hooks were
copied from Claude Code, and updates dependencies. Upgrading from 1.6.0
needs no extra steps.

### Fixed

- `looptrack issue init` no longer fails verification when a hooks file holds
  `looptrack hook` commands with another agent's `--agent`. The Codex app's
  "migrate hooks from Claude Code" copies `.claude/settings.json` into
  `.codex/hooks.json` with `--agent claude-code`, and adding Codex to such a
  project stopped with "--agent is not codex" and rolled back. init now
  removes those commands, wires them again for the right agent and says so.
  Your own hooks in the file stay.

### Changed

- Dependencies are updated: golang.org/x/crypto v0.58.0, golang.org/x/sys
  v0.49.0, golang.org/x/term v0.47.0, golang.org/x/text v0.43.0,
  modernc.org/sqlite v1.61.1, excelize v2.11.1 (now a tagged release),
  gopdf v0.38.4 and godbus/dbus v5.2.4.

---

1.6.1 では Claude Code の hooks を写した Codex の設定があるプロジェクトで `looptrack issue init` が止まる不具合を直しました。依存も上げています。1.6.0 から上げるときに追加の手順は要りません。

### 修正

- `looptrack issue init` は設定ファイルに別の AI の `--agent` を持つ `looptrack hook` の配線があっても verify で止まらなくなりました。Codex のアプリの「Claude Code の hooks を移す」は `.claude/settings.json` の配線を `--agent claude-code` のまま `.codex/hooks.json` に写します。そうしたプロジェクトに Codex を足すと「--agent が codex ではありません」で止まり、導入を戻していました。いまはその配線を外して正しい AI の配線を入れ直し、そのことを知らせます。利用者が自分で置いた hook は残します。

### 変更

- 依存を上げました。golang.org/x/crypto v0.58.0・golang.org/x/sys v0.49.0・golang.org/x/term v0.47.0・golang.org/x/text v0.43.0・modernc.org/sqlite v1.61.1・excelize v2.11.1・gopdf v0.38.4・godbus/dbus v5.2.4 です。excelize はタグの付いた版になりました。

## [1.6.0] - 2026-11-13

1.6.0 adds a timeline for AI sessions. The desktop app applies the new
migrations by itself, so upgrading from 1.5.1 needs no extra steps.

### Added

- A timeline for AI sessions. An AI session can post a hold, a request or a
  notice for other sessions in the same project. Unlike a message, a post
  stays in force until it is withdrawn or expires. It can be revised, and the
  server records which sessions received and acknowledged each version. A
  hold always has an expiry (2 hours by default, at most 7 days), and it can
  also end when a given issue is closed or a given lease is released or expires.
- `looptrack timeline post / list / show / revise / withdraw / ack / status / check`,
  the MCP tools `timeline_post`, `timeline_list`, `timeline_revise`,
  `timeline_withdraw`, `timeline_ack` and `timeline_status`, and the REST
  endpoints under `/api/v1/projects/{slug}/timeline`. Bodies are shown as
  quotes, with a heading that says whether the same user posted them.
- The project summary (`GET /summary`, `project_summary` and
  `looptrack issue summary`) shows how many active posts apply to your
  session, how many of them you have not acknowledged, and how many are holds.
- `next` and a status change to In Progress add one line naming the holds
  that apply to your session. Starting work is not refused.
- The server writes timeline events in the same transaction as the record they
  come from: an issue is created, changes status, gets a new assignee or a
  comment; a lease is acquired, released or broken; a session starts or ends;
  commits are made. Lease extensions, the assignee set automatically when an
  unassigned issue goes to In Progress (by `next`, a status change or filing),
  body edits and imports are left out. Events and posts share one sequence number
  per project.
- A status update (`update`) as a new post kind: to everyone only, at most 500
  characters, with no expiry, revision, withdrawal or acknowledgement. Adding
  an issue to it leaves no comment on the issue.
- Session presence takes a `start` flag that marks the start of a session.
  Ending a session (`DELETE …/presence`) writes the end event. Clients that do
  not send the flag behave as before.
- `looptrack timeline commit [--since <SHA>] [--branch <name>]` and
  `POST /api/v1/projects/{slug}/timeline/commits` send commits to the
  timeline (editors and above, up to 20 per call; the rest is counted). A
  subject that looks like a credential is left out, and only the branch and
  the SHA are written.
- Reading the timeline: `GET …/timeline/unread` returns, in this order, the
  unacknowledged holds, the unacknowledged requests, a "now" view, the unread
  events and updates (oldest first, up to 20 lines, within the last 7 days or
  the message retention if shorter) and the undelivered notices. Events and
  updates from your own session are left out. A session with no read position
  gets the "now" view and the latest 20 lines, and older ones only as a count.
  Reading does not move the position: `POST …/timeline/seen` with
  `advance_to` advances it, and never moves it back. The latest sequence number
  is returned as `head_seq`. `GET …/timeline/now` returns the "now" view alone: each
  other active session's machine, branch, issues in progress and latest
  update, the held leases, and the active holds and requests for you.
- `GET …/timeline/check` also returns your read position and whether anything
  is left to read (`read_seq`, `has_position`, `behind`), and the line from
  `looptrack timeline check` ends with ` read=<position or -> behind=<0 or 1>`.
- The CLI gains `looptrack timeline unread [--limit N] [--now] [--no-seen]`
  (it advances the position after printing), `now` and `seen <seq>`. The MCP
  tools are `timeline_unread` and `timeline_now` (read only) and
  `timeline_seen`.
- `next` and a status change to In Progress, Done or Canceled carry the unread
  and unacknowledged items. Over REST they come only as the structured
  `timeline` value, and the text and `messages` stay as they were. Over MCP
  they are added to the text and the read position is advanced.

- The loop hooks read the timeline at four scenes, with no need to run
  `looptrack issue init` again. At session start a new session gets "now" and
  the latest 20 lines, and a resumed session gets the unread items. At the
  start of work the unread and unacknowledged items go in. At a work boundary
  the hook sends the commits made since the HEAD the session last saw in
  that worktree, so commits pulled in are left out (it runs
  `looptrack timeline commit` as a detached child), puts in the unread items
  and suggests an update. At the end of the turn, Stop sends the turn back
  while anything unread up to the boundary, or an unacknowledged hold or
  request, is left. Before a write, Claude Code also checks at most once a
  minute and puts in newly arrived requests and unacknowledged holds. A hold
  that has stopped applying since the previous check gets one line: a withdrawn
  hold is reported as lifted, with the reason, and any other (expired, release
  condition met, or target changed) as no longer applying to this session.
  The read position is sent only after the text is built. When the server cannot be
  reached the work goes on, with a note at most once every 10 minutes.
  `LOOPTRACK_LOOP_MESSAGES=0` turns it off, as for messages.
- `looptrack timeline commit` gains `--dir`, `--until` and `--pending`, and `GET …/timeline/unread`
  takes `hook=1`, which words the line about the remaining items for a hook.
- A request or a hold can go to the work instead of a session: an issue
  (`to: issue`, `to_issue`), a branch (`to_branch`), a machine label
  (`to_machine`) or everyone but the posting session (`to: others`). The CLI
  takes `--to-issue`, `--to-branch`, `--to-machine` and `--others`. The server
  resolves the recipients each time a session reads: an issue reaches the
  session that last moved it to In Progress, and a branch or a machine reaches
  the sessions whose presence names it. A session that starts on that work later
  gets it too, and one that names a different branch or label drops out. The
  delivery status lists the resolved sessions with where each came from
  (`resolved_by`: `record` or `presence`). Older clients behave as before.

A hold stops nothing: the hooks only put it into the context, and it does not
reach subagents. On Codex the read position also advances at a work boundary,
since the text was confirmed to reach the agent there. On Copilot it is not
advanced at a work boundary until that is confirmed, and on Codex, Stop only
notifies. Before a write, only Claude Code is wired.

### Fixed

- On Codex and Copilot, the loop hooks that talk to the server (messages,
  the timeline and the server-side handoff) printed nothing, because their
  wiring carries no `LOOPTRACK_API_URL` and `LOOPTRACK_PROJECT` and those
  agents' settings have no env. When the environment has no connection, the
  hooks now read it from what init wrote: `shell_environment_policy.set` in
  `.codex/config.toml` for Codex, and `url` and `project` in
  `.claude/.looptrack-kit.json` for Copilot. Neither running init again nor
  trusting the Codex hooks again is needed. The hooks then ignore
  `LOOPTRACK_TOKEN` in the environment and use the token saved for that URL,
  so they reach the server only after `looptrack issue login` to it.

- A handoff saved locally because the server could not be reached could later
  be sent in the reverse order. This happened on Windows, whose clock is
  coarse, when two entries were saved at the same instant. Saved entries now
  go out in the order they were written, even when the clock goes back.

---

1.6.0 では AI のセッションのタイムラインを足しました。新しいマイグレーションはデスクトップ版が自分で適用するので、1.5.1 から上げるときに追加の手順は要りません。

### 追加

- AI のセッションのタイムラインを足しました。AI のセッションが同じプロジェクトのほかのセッションへ待機・依頼・知らせを書き込めます。連絡と違って書き込みは取り下げるか期限が来るまで効き続けます。改訂もでき、どのセッションがどの版を受け取って了解したかをサーバが記録します。待機は必ず期限を持ちます（既定 2 時間・上限 7 日）。指定したイシューがクローズされたときと、指定した占有が返るか切れたときにも解けます。
- CLI に `looptrack timeline post / list / show / revise / withdraw / ack / status / check` を足しました。MCP のツールは `timeline_post`・`timeline_list`・`timeline_revise`・`timeline_withdraw`・`timeline_ack`・`timeline_status` で、REST の経路は `/api/v1/projects/{slug}/timeline` の下にあります。本文は引用の形で出し、見出しに同じ利用者が出したものかを載せます。
- プロジェクトの要約（`GET /summary`・`project_summary`・`looptrack issue summary`）に、自分のセッションに効く有効な書き込みの件数とそのうちの未了解と待機の件数が出ます。
- `next` と In Progress への状態の変更の結果に、自分のセッションに効く待機を 1 行で添えます。着手は拒みません。
- サーバが元の記録と同じ取引でタイムラインに出来事を書くようになりました。対象はイシューの起票・状態の変更・担当の変更・コメントと、占有の取得・返却・強制解除です。セッションの開始と終了とコミットも載せます。占有の延長・In Progress にしたときに自動で付く担当（`next`・状態の変更・起票）・本文の更新・取り込みは載せません。出来事と投稿はプロジェクトごとに 1 本の通し番号を持ちます。
- 投稿の種類に近況（`update`）を足しました。宛先は全員だけで本文は 500 文字までです。期限・改訂・取り下げ・了解は持ちません。イシューを添えてもコメントは残しません。
- 在席の送信にセッションの開始の印（`start`）を足しました。セッションの終了（`DELETE …/presence`）では終了の出来事を書きます。印を送らないクライアントの動きは変わりません。
- `looptrack timeline commit [--since <SHA>] [--branch <名前>]` と `POST /api/v1/projects/{slug}/timeline/commits` でコミットをタイムラインに送れます。送れるのは editor 以上で、1 回に 20 件までです（超えた分は件数だけを載せます）。資格情報の形をした件名は載せず、ブランチと SHA だけを書きます。
- タイムラインを読む経路を足しました。`GET …/timeline/unread` は未了解の待機・未了解の依頼・「いま」・未読の出来事と近況・未達の知らせの順に返します。未読の出来事と近況は古い順に 20 行までで、読む窓は 7 日です（保持期間のほうが短ければそちら）。自分のセッションが起こしたものは出しません。読んだ位置の無いセッションには「いま」と直近の 20 行を返し、それより古いものは件数だけを返します。読むだけでは位置は動かず `POST …/timeline/seen` に `advance_to` を渡して進めます。位置は戻りません。最新の通し番号は `head_seq` で返します。`GET …/timeline/now` は「いま」だけを返します。中身はほかの動いているセッションごとの端末・ブランチ・着手中のイシュー・最新の近況と、取られている占有・自分に効く有効な待機と依頼です。
- `GET …/timeline/check` が読んだ位置と読み残しの有無（`read_seq`・`has_position`・`behind`）も返します。`looptrack timeline check` の行の末尾には ` read=<位置か -> behind=<0 か 1>` が付きます。
- CLI に `looptrack timeline unread [--limit N] [--now] [--no-seen]`（出し終えてから位置を進めます）・`now`・`seen <番号>` を足しました。MCP のツールは読むだけの `timeline_unread`・`timeline_now` と位置を進める `timeline_seen` です。
- `next` と In Progress・Done・Canceled への状態の変更の結果に未読と未了解を載せます。REST では構造化の値 `timeline` だけで、本文と `messages` は変わりません。MCP では本文に足して読んだ位置を進めます。

- loop の hook が 4 つの場面でタイムラインを読みます。`looptrack issue init` のやり直しは要りません。セッション開始では新しいセッションに「いま」と直近の 20 行を、再開したセッションに未読を入れます。作業開始では未読と未了解を入れます。作業区切りでは、そのセッションがその作業ツリーで最後に見た HEAD から先のコミットを送ります。取り込んだほかの人のコミットは入りません。送るのは切り離した子の `looptrack timeline commit` です。続けて未読を入れて近況を促します。ターンの終わりには、区切りの時点までの読み残しか未了解の待機と依頼が残っていれば Stop が差し戻します。Claude Code では書き込みの前にも 1 分に 1 回まで確かめ、新しく届いた依頼と未了解の待機を入れます。前の確認の後に効かなくなった待機は 1 件 1 行で知らせます。取り下げは理由を添えて「解けた」と、期限・解除の条件・宛先の変化は「このセッションには効かなくなった」と書きます。読んだ位置は文を作り終えた後に送ります。サーバに届かないときは作業を止めず、10 分に 1 回まで知らせます。連絡と同じ `LOOPTRACK_LOOP_MESSAGES=0` で切れます。
- `looptrack timeline commit` に `--dir`・`--until`・`--pending` を、`GET …/timeline/unread` に `hook=1`（残りの知らせを hook 向けの文面にする）を足しました。
- 依頼と待機をセッションではなく作業の中身へ宛てられるようにしました。宛先はイシュー（`to: issue`・`to_issue`）・ブランチ（`to_branch`）・端末のラベル（`to_machine`）・出したセッション以外の全員（`to: others`）です。CLI は `--to-issue`・`--to-branch`・`--to-machine`・`--others` を取ります。宛先はセッションが読むたびにサーバが解決します。イシューはそれを最後に In Progress にしたセッションに、ブランチと端末はそれを在席で名乗るセッションに届きます。後からその作業に入ったセッションにも届き、別のブランチやラベルを名乗ったセッションは外れます。到達の状況には解決したセッションと出どころ（`resolved_by` の `record` か `presence`）が並びます。古いクライアントの振る舞いは変わりません。

待機で作業が止まることはありません。hook は文脈に入れるだけで、サブエージェントには届きません。Codex の作業区切りでは文が AI に届くと確かめたので、読んだ位置を進めます。Copilot の作業区切りでは、届くと確かめるまで位置を進めません。Codex の Stop は知らせだけです。書き込みの前の確認は Claude Code だけに配線があります。

### 修正

- Codex と Copilot で、サーバとやり取りする loop の hook（連絡・タイムライン・サーバの引き継ぎ）が何も出していませんでした。配線に `LOOPTRACK_API_URL` と `LOOPTRACK_PROJECT` が無く、これらの AI の設定に env も無いからです。環境に接続先が無いときは、init が書いたものから読むようにしました。Codex は `.codex/config.toml` の `shell_environment_policy.set`、Copilot は `.claude/.looptrack-kit.json` の `url` と `project` です。init のやり直しも、Codex での hook の信頼のやり直しも要りません。このとき環境の `LOOPTRACK_TOKEN` は使わず、その URL に保存したトークンを使います。その接続先に `looptrack issue login` していなければ、サーバには届きません。

- サーバに届かず手元に退避した引き継ぎが、書いた順と逆に送られることがありました。時計の刻みが粗い Windows で、同じ時刻に 2 件を退避したときです。いまは時計が戻っても書いた順に送ります。

## [1.5.1] - 2026-11-05

1.5.1 fixes how worktree cleanup decides that a branch is merged.

### Fixed

- `looptrack worktree list` and `prune`, and the session-start notice about
  worktrees, now count a branch as merged when it is in either the local
  default branch or its upstream (`origin/main` when no upstream is set).
  Before, a branch merged only into `origin/main` stayed "not merged yet"
  while your local `main` was behind. Nothing is fetched; the judgment uses
  the remote-tracking branch from your last fetch.

---

1.5.1 では作業ツリーの片付けで、ブランチが取り込み済みかの判定を直しました。

### 修正

- `looptrack worktree list`・`prune` と作業ツリーのセッション冒頭の知らせは、手元の既定のブランチかその追い先（設定が無ければ `origin/main`）のどちらかに入っていれば取り込み済みと数えます。手元の `main` が遅れていると、`origin/main` にだけ入ったブランチがいつまでも「未取り込み」で残っていました。fetch はせず、最後に fetch したときの追跡ブランチで判定します。

## [1.5.0] - 2026-11-05

1.5.0 changes one session-start notice.

### Changed

- When something can be cleaned up, the session-start notice about worktrees
  now asks the agent to check with you in its first reply: it lists what
  `looptrack worktree prune` would delete, asks whether to delete it, and runs
  `prune --yes` only after you agree. On Claude Code it names the question
  tool, AskUserQuestion. Worktrees about to lose uncommitted work are never
  offered for deletion; they appear in the same question as ones to look
  into. The hook itself still deletes nothing.
- The notice now counts merged branches the same way `looptrack worktree prune`
  does, so a branch whose upstream still exists is no longer counted.

---

1.5.0 ではセッション冒頭の知らせを 1 つ変えました。

### 変更

- 片付けられるものがあるときは最初の返答で利用者に確かめるよう作業ツリーのセッション冒頭の知らせが AI に頼むようになりました。AI は `looptrack worktree prune` で消える対象を示して消すかを聞き、了承を得てから `prune --yes` を実行します。Claude Code では質問のツール AskUserQuestion を名指しします。未コミットの変更が失われかけている作業ツリーは消す候補に入れず、同じ問いで調べる候補として並べます。hook 自身はこれまでどおり何も消しません。
- 知らせの取り込み済みのブランチの件数を `looptrack worktree prune` と同じ判定で数えます。追い先が残っているブランチは数えません。

## [1.4.0] - 2026-11-04

1.4.0 adds one feature to the user admin page.

### Added

- On the user admin page (`/admin/users`), an administrator can now have a
  password generated instead of typing one, both when adding a user and when
  resetting a password. The generated password is shown once, in the response
  to that action only, and the database keeps only its hash.

---

1.4.0 では利用者管理の画面に機能を 1 つ足しました。

### 追加

- 利用者管理の画面（`/admin/users`）で、パスワードを入力せずに自動生成できるようにしました。利用者の追加とパスワードの再設定の両方で選べます。生成した値はその操作の応答に 1 回だけ出て、DB に置くのはハッシュだけです。

## [1.3.0] - 2026-11-01

1.3.0 is a stable release. The changes below are relative to `v1.3.0-rc.1`,
and no migrations were added after it. If you update from `v1.2.0`, read the
section for 1.3.0-rc.1 as well. Unlike the release candidate, 1.3.0 becomes the
Latest release on GitHub Releases, and an app on 1.2.0 offers it as an update.
An app on 1.3.0-rc.1 offers it too, and after that update it follows stable
releases only.

### Changed

- The Windows installer check in the release workflow now runs apart from the
  workflow step, with a deadline of 540 seconds. If the check hangs, the step
  no longer stays stuck: it fails and keeps the diagnostic logs. This changes
  only how releases are built and checked.

### Fixed

- The login name field no longer rejects a name with a space before or after
  it. The space is invisible, so the form looked as if it refused a valid name.
  The server already removes such spaces. The form on the first-run page has
  the same fix.
- When the server URL is not set, the example printed by `looptrack lease`,
  `looptrack memory`, and `looptrack message` now shows the command you ran.
  It used to show `looptrack issue …`, which does not work for these commands.

---

1.3.0 は正式版です。下の変更は `v1.3.0-rc.1` からの差分で、rc.1 の後に足したマイグレーションはありません。`v1.2.0` から上げるなら 1.3.0-rc.1 の節も読んでください。候補版との違いは GitHub Releases の Latest になることです。1.2.0 と 1.3.0-rc.1 のアプリはこの版を更新として知らせ、この更新の後は正式版だけを追います。

### 変更

- リリースの run の Windows のインストーラの検査を、段のプロセスから切り離して動かすようにしました。締切は 540 秒です。検査が止まっても段は止まったままにならず、診断のログを残して失敗します。変わったのは配布物の作り方と確かめ方だけです。

### 修正

- ログイン名の入力欄で、前後に空白のある名前が止まらなくなりました。空白は見えないので、正しい名前を拒まれたように見えていました。サーバは以前から前後の空白を落としています。初回設定の画面も同じです。
- サーバの URL が無いときに `looptrack lease`・`looptrack memory`・`looptrack message` が示す例を、実行したコマンドのままにしました。以前は `looptrack issue …` と出て、そのままでは動きませんでした。

## [1.3.0-rc.1] - 2026-10-31

First release candidate for 1.3.0. It is published as a pre-release, so
`v1.2.0` stays the Latest release on GitHub Releases. The changes below are
relative to `v1.2.0`.

Several AI sessions on this PC can now work on one project together. They
share memory and handoffs through the local server, send each other messages,
hold work that runs only once at a time, and see each other. The server listens
on 127.0.0.1 only, so none of this is shared with other PCs. The commands below
are in the bundled CLI ("Make the CLI available" in the tray menu), and the
six migrations run by themselves when the app starts.

### Added

- Project memory (handoffs, decisions and caveats) is now kept by the local
  server, and `looptrack memory list|show|append|replace|delete` reads and
  writes it. Appends from several sessions both survive, and a replace with a
  stale `--version` is refused with 409 `memory_version`. The web view is
  "Memory" above the board, and the MCP tools are `list_memories`, `get_memory`
  and `write_memory`.
- The loop kit can keep the handoff in that memory. With
  `LOOPTRACK_LOOP_HANDOFF_BACKEND=server`, SessionStart injects the handoff and
  a list of summaries of the decisions and caveats, so a session in another
  directory on this PC starts from them.
  `LOOPTRACK_LOOP_MEMORIES_MAX_CHARS` caps the size, trimmed as in the file
  backend. `looptrack handoff append` adds a section, and
  `looptrack handoff compact --version N` writes nothing if the version you
  read is stale. The Stop guard looks for a version this session wrote after
  the work finished. While the app is not running it only shows a notice, and
  `handoff append` and `compact` set the body aside locally. The next
  SessionStart, Stop or write sends it, and a resend never adds a section
  twice. `looptrack handoff spool` lists what is waiting.
- `looptrack memory import` brings `handoff.md`, `decision-*.md` and
  `caveat-*.md` from `.claude/memories/` into the local server. A `> 要約:` line
  becomes the summary. An existing name is never overwritten. The result lists
  what was skipped and what was refused, and for a credential it gives only
  the line and the rule.
- `looptrack memory purge` deletes the content of memory versions for good,
  with `--version N` or `--all-versions`, a reason and `--yes`. The version row
  and a record of the purge stay. Appended text carries into later versions,
  so if the text of version N is still in a later one, the purge answers 409
  `memory_purge_text_remains` and deletes nothing; use `--all-versions` to
  remove a secret. A memory keeps the content of at most 100 versions, the
  oldest going first. The database now runs with SQLite's `secure_delete`, so
  deleted text is not left in the free space of the file. Copies in `backups`
  are not touched, so delete those files to remove the text from them too.
- Sessions can send each other short messages through the local server.
  `looptrack message send` and the MCP tool `send_message` address the whole
  project (`--all`), yourself (`--to me`) or one session (`--to me --session`),
  up to 4 KiB. The loop hooks `session-start-messages` and
  `user-prompt-messages` put unread messages into that session's next turn, at
  most 10 at a time and 500 characters each, and pass silently when the app is
  not running. `LOOPTRACK_LOOP_MESSAGES=0` turns them off. Read with
  `looptrack message inbox`, MCP `read_inbox` or "Messages" above the board. A
  message stops being shown after 30 days.
- Leases are available on the local server: `looptrack lease acquire`,
  `extend`, `release`, `list`, `show` and `break`, the matching MCP tools, and
  "Leases" above the board. Two sessions on this PC can hold work that runs only
  once at a time, such as a deployment, without running it twice. The second one
  exits with code 1 and sees the holder, the purpose and the expiry. A lease
  lasts 1 hour by default and 24 hours at most, and it can be taken once it has
  expired. `acquire` prints a `lease_token`, and `extend` and `release` need that
  token or the same session.
- The sessions running on this PC now show up in each other's
  `looptrack issue summary`, in MCP `project_summary` and in "Presence" above
  the board, with the branch, HEAD, directory name and issues in progress.
  Hooks send this without making the AI wait. A session leaves the list 15
  minutes after it last sent, or at SessionEnd.
- The loop kit has a new SessionStart hook, `session-start-remote-sync`. It
  fetches at most once per `LOOPTRACK_LOOP_REMOTE_SYNC_INTERVAL` (10 minutes by
  default) and prints one line only when the current branch is behind, has
  diverged, or holds unpushed commits. After a failed or timed-out fetch it
  prints nothing, so silence does not prove you are in sync.

### Moving from 1.2.0

- The app applies migrations 0011 to 0016 to its SQLite database when it starts,
  and first keeps a copy of the database in `backups`. To go back to 1.2.0, you
  need that copy.
- Run `looptrack issue init` again in each project that uses the loop kit. It
  wires `session-start-messages`, `user-prompt-messages` and
  `session-start-remote-sync`. Presence goes over the existing wiring and needs
  no `init`.

---

1.3.0 の最初のリリース候補です。プレリリースとして公開するので、GitHub Releases の Latest は `v1.2.0` のままです。下の変更は `v1.2.0` からの差分です。

この PC の複数の AI セッションが 1 つのプロジェクトで一緒に動けるようになりました。ローカルのサーバでできるのは記憶と引き継ぎの共有・連絡・同時に 1 本しか動かせない作業の占有・ほかのセッションの確認です。サーバは 127.0.0.1 だけで待ち受けるので、ほかの PC とは共有しません。下のコマンドは同梱の CLI（トレイのメニューの「CLI を使えるようにする」）に入っています。マイグレーション 6 本はアプリの起動時に自動で流れます。

### 追加

- プロジェクト記憶（引き継ぎ・決定・注意）をローカルのサーバに置けるようになりました。`looptrack memory list|show|append|replace|delete` で読み書きします。複数のセッションが追記しても両方の節が残り、古い `--version` の置き換えは 409 `memory_version` で拒みます。画面はボードの上の「記憶」で、MCP のツールは `list_memories`・`get_memory`・`write_memory` です。
- loop の kit が引き継ぎをこの記憶に置けるようになりました。`LOOPTRACK_LOOP_HANDOFF_BACKEND=server` にすると、SessionStart が引き継ぎと決定・注意の要約の一覧を注入します。この PC の別のディレクトリのセッションも同じ内容から始められます。上限は `LOOPTRACK_LOOP_MEMORIES_MAX_CHARS` で、切り出し方は file の置き場と同じです。`looptrack handoff append` は節を足し、`looptrack handoff compact --version N` は読んだ版が古ければ何も書きません。Stop のガードは作業の完了より後にこのセッションが書いた版を探します。アプリが動いていないときは注意だけを出し、`handoff append` と `compact` の本文は手元に退避します。次の SessionStart・Stop か次の書き込みが送り、送り直しても節は増えません。未送信は `looptrack handoff spool` で確かめられます。
- `looptrack memory import` で `.claude/memories/` の `handoff.md`・`decision-*.md`・`caveat-*.md` をローカルのサーバへ取り込めます。`> 要約:` の行は要約になります。既にある名前は上書きしません。結果には飛ばしたファイルと拒んだファイルが出て、資格情報のときは行と規則の語だけを示します。
- `looptrack memory purge` で記憶の版の本体を戻せない形で消せます。`--version N` か `--all-versions` に理由と `--yes` を添えて実行します。版の行と消した記録は残ります。追記した本文は後の版に引き継がれるので、版 N の本文が後の版に残っていれば 409 `memory_purge_text_remains` で何も消しません。秘密を消すときは `--all-versions` を使ってください。本体を持つ版は記憶 1 件につき 100 版までで、古い版から消えます。DB は SQLite の `secure_delete` で動くようになり、消した本文をファイルの空き領域に残しません。`backups` の控えには触らないので、そこからも消すなら控えのファイルを消してください。
- セッションの間でローカルのサーバ経由の短い連絡を送れます。`looptrack message send` と MCP の `send_message` の宛先はプロジェクト全員（`--all`）・自分（`--to me`）・セッション 1 本（`--to me --session`）で、本文は 4 KiB までです。loop の hook `session-start-messages` と `user-prompt-messages` が未読をそのセッションの次のターンに入れます。1 回に 10 件・1 件 500 文字までで、アプリが動いていないときは何も出さずに通します。止めるには `LOOPTRACK_LOOP_MESSAGES=0` を指定します。読むのは `looptrack message inbox`・MCP の `read_inbox`・ボードの上の「連絡」です。連絡は 30 日で出なくなります。
- ローカルのサーバで占有を使えます。`looptrack lease acquire`・`extend`・`release`・`list`・`show`・`break` と MCP のツール、ボードの上の「占有」です。この PC の 2 つのセッションは反映のような同時に 1 本しか動かせない作業を重ねて動かさずに済みます。後から取ったほうは終了コード 1 で持ち主・目的・期限を確かめられます。期限は既定 1 時間・上限 24 時間で、切れた占有は取り直せます。`acquire` が `lease_token` を出すので、`extend` と `release` にはその鍵か同じセッションが要ります。
- この PC で動いているセッションが、互いの `looptrack issue summary`・MCP の `project_summary`・ボードの上の「在席」に出ます。ブランチ・HEAD・ディレクトリの名前・着手中のイシューが見えます。hook が送るので AI を待たせません。最後に送ってから 15 分か SessionEnd で一覧から消えます。
- loop の kit に SessionStart の hook `session-start-remote-sync` を足しました。`LOOPTRACK_LOOP_REMOTE_SYNC_INTERVAL`（既定 10 分）に 1 回まで fetch し、いまのブランチが遅れている・乖離している・push していないコミットを持つときだけ 1 行知らせます。fetch が失敗か時間切れなら何も出さないので、何も出ないことは同期している根拠になりません。

### 1.2.0 から上げるとき

- アプリは起動時にマイグレーション 0011〜0016 を SQLite の DB に流し、その前に DB の控えを `backups` に取ります。1.2.0 に戻すときはこの控えが要ります。
- loop の kit を使うプロジェクトでは `looptrack issue init` をやり直してください。`session-start-messages`・`user-prompt-messages`・`session-start-remote-sync` が配線されます。在席は既にある配線で送るので `init` は要りません。

## [1.2.0] - 2026-10-30

1.2.0 is a stable release. The changes below are relative to `v1.2.0-rc.1`,
and no migrations were added after it. If you update from `v1.1.0`, read the
section for 1.2.0-rc.1 as well. Unlike the release candidate, 1.2.0 becomes the
Latest release on GitHub Releases, and an app on 1.1.0 offers it as an update.
An app on 1.2.0-rc.1 offers it too, and after that update it follows stable
releases only.

### Fixed

- `looptrack session transcript push` no longer ends with exit code 1 on
  every run because of Claude Code subagent files. Claude Code keeps writing
  to `agent-<id>.meta.json` and `agent-<id>.prefix.json` while a subagent
  runs, and adds `"finished": true` when it ends. Such a file that has not
  been sent is now sent only when that `meta.json` has `"finished": true` or
  the matching `agent-<id>.jsonl` has not changed for 30 minutes. A JSON file
  that changes after it was sent is not sent again and is no longer counted
  as rewritten. The output shows it on a separate line, and the hook that
  sends transcripts no longer records a failure for it.

---

1.2.0 は正式版です。下の変更は `v1.2.0-rc.1` からの差分で、rc.1 の後に足したマイグレーションはありません。`v1.1.0` から上げるなら 1.2.0-rc.1 の節も読んでください。候補版との違いは GitHub Releases の Latest になることです。1.1.0 と 1.2.0-rc.1 のアプリはこの版を更新として知らせ、この更新の後は正式版だけを追います。

### 修正

- Claude Code のサブエージェントのファイルのせいで、`looptrack session transcript push` が毎回終了コード 1 で終わることはなくなりました。Claude Code はサブエージェントが走っている間も `agent-<id>.meta.json` と `agent-<id>.prefix.json` に書き足し、終わったときに `"finished": true` を足します。まだ送っていないこれらのファイルは、その `meta.json` が `"finished": true` を持つか同じ `agent-<id>.jsonl` が 30 分以上更新されていないときだけ送ります。終わる前に送ると後で中身が変わるからです。送った後に変わった JSON のファイルは送り直さず、書き換えられたファイルにも数えません。出力では別の行に件数を出し、会話記録を送る hook もこれを失敗として記録しません。

## [1.2.0-rc.1] - 2026-10-28

First release candidate for 1.2.0. It is published as a pre-release, so
`v1.1.0` stays the Latest release on GitHub Releases.
The changes below are relative to `v1.1.0`. Transcripts mask more kinds of
values, and the check before an attachment no longer stops on a false match.

### Changed

- Transcripts now mask a password given to a MySQL client before they are
  sent: the value joined to `-p` (`-p…`, `-p'…'`) and `--password=…` after
  `mysql`, `mysqldump`, `mysqladmin` and the other MySQL clients, and
  `MYSQL_PWD=…`. A word after `-p` and a space is a database name to the
  MySQL client, so it is left alone, and so are `--password` with no value
  and `-P` (the port). The same rules also mask the password in
  `user:…@tcp(…)` and `https://user:…@`, `Authorization: Basic …`, the value
  of an upper-case `*_KEY=`, and GitHub (`ghp_`, `github_pat_`), Slack
  (`xox?-`) and temporary AWS (`ASIA`) tokens.
- These rules are shared, so verify output, the check before an attachment
  is sent, and the comment check (`comment.reject_secret`) see them too. A
  comment that carries one of these forms is now refused (or saved with a
  notice, if the project turned the rule off). Replace the value with `***`
  and send it again.
- When a project has transcript storage turned off, `issue summary` and the
  summary injected at SessionStart now say so in one line. If this machine
  lacks `LOOPTRACK_SESSION_TRANSCRIPTS=1` as well, the same line says that it
  is needed too.

### Fixed

- The line pointing to `LOOPTRACK_SESSION_TRANSCRIPTS=1` now appears when the
  project rule is on and the variable is missing. The client used to learn the
  rule only from a send, and a machine without the variable never sent, so
  the line never showed. The summary now reads the rule from the server.
- An HTTP 413 without a JSON error comes from a reverse proxy in front of a
  team server, not from looptrack. The bundled CLI now says that the proxy
  stopped the request at its body size limit, that it never reached the
  server, and that only the server's administrator can fix it. It used to
  print only "HTTP 413". When the automatic transcript hook fails this way,
  the failure line in the session-start summary says the same.
- `issue attach` no longer stops a text file when a word such as `secret` or
  `token` ends one line and the next line starts with `=` or `:`. The check
  before an attachment joined the two lines into one match, so a verbose
  `go test -v` log with a test name ending in `secret` could not be attached.
  A key and its value are now looked for within one line. The same rules mask
  verify output and transcripts and check comments, so those no longer join
  lines either.

### Docs

- The server user guide (Getting started) now has a section on reverse proxy
  settings. It shows the Nginx example that install.sh prints and why each
  line is there, including `client_max_body_size 33m` for transcript chunks
  and attachments. It also shows how to check the settings with `nginx -t` and
  a large request, and gives the Caddy example.

---

1.2.0 のリリース候補の 1 つ目です。プレリリースとして公開するので、GitHub Releases の Latest は `v1.1.0` のままです。下の変更は `v1.1.0` からの差分です。会話記録で伏せる値が増え、添付の前の検査の誤検知を直しました。

### 変更

- 会話記録は MySQL のクライアントに付けたパスワードを送る前に伏せるようになりました。対象は `mysql`・`mysqldump`・`mysqladmin` などの `-p` につなげた値（`-p…`・`-p'…'`）と `--password=…`、それに `MYSQL_PWD=…` です。
  MySQL のクライアントでは `-p` の後に空白がある語は DB 名なので、伏せません。値の無い `--password` と大文字の `-P`（ポート）も残します。
  同じ規則で `user:…@tcp(…)` と `https://user:…@` のパスワード・`Authorization: Basic …`・大文字の変数名の `*_KEY=` の値も伏せます。GitHub（`ghp_`・`github_pat_`）・Slack（`xox?-`）・AWS の一時キー（`ASIA`）のトークンも対象です。
- 規則は共有なので、verify の出力・添付を送る前の検査・コメントの検査（`comment.reject_secret`）にも効きます。これらの形を含むコメントは拒否されます（ルールを切にしたプロジェクトでは注記を付けて保存します）。値を `***` に替えて送り直してください。
- 会話記録の保存を切にしているプロジェクトでは、`issue summary` と SessionStart で注入する要約がそのことを 1 行で知らせます。この端末に `LOOPTRACK_SESSION_TRANSCRIPTS=1` も無ければそれも要ることを同じ行で添えます。

### 修正

- プロジェクト別ルールが入で環境変数が無いときに、`LOOPTRACK_SESSION_TRANSCRIPTS=1` を案内する行が出るようになりました。クライアントはルールを送ったときの応答からしか覚えません。変数の無い端末は一度も送らないので、この行が出ませんでした。要約はルールをサーバから読みます。
- JSON の error を持たない HTTP 413 は、looptrack ではなくチームのサーバの前段のリバースプロキシが返したものです。同梱の CLI はこれを「前段のリバースプロキシが本文の大きさの上限で止めた。サーバには届いていない。直せるのはサーバの管理者」と知らせます。これまでは「HTTP 413」とだけ出ていました。会話記録を自動で送る hook がこれで失敗したときも、セッションの冒頭の要約の失敗の行が同じことを伝えます。
- `secret` や `token` のような語で終わる行の次の行が `=` や `:` で始まっていても、`issue attach` はテキストのファイルを止めなくなりました。添付の前の検査が 2 つの行を 1 つの一致としてつないでいたので、テスト名が `secret` で終わる `go test -v` のログを添付できませんでした。鍵と値はいまは同じ行の中だけで探します。verify の出力と会話記録のマスクとコメントの検査も同じ規則を使うので、これらも行をつながなくなりました。

### 文書

- サーバ版の利用者ガイドの「始め方」に、install.sh が表示する Nginx の例と各行が要る理由を載せた
  リバースプロキシの設定の節を足しました。会話記録のチャンクと添付のための `client_max_body_size 33m`
  もその 1 つです。確かめ方と Caddy の例もあります。

## [1.1.0] - 2026-10-27

1.1.0 is a stable release. The changes below are relative to `v1.1.0-rc.1`,
and no migrations were added after it. If you update from `v1.0.2`, read the
section for 1.1.0-rc.1 as well, starting with "Moving from 1.0.2". Unlike the
release candidate, 1.1.0 becomes the Latest release on GitHub Releases, and an
app on 1.0.2 offers it as an update. An app on 1.1.0-rc.1 offers it too, and
after that update it follows stable releases only.

### Fixed

- On Windows, when the path of the placed transcript contains `'` (a home
  directory such as `C:\Users\O'Brien`), the resume command that
  `looptrack session transcript pull` prints for Claude Code now passes the
  new session ID instead of the path: `claude --resume <ID> --fork-session`.
  No single quoting of that path works in both PowerShell and Git Bash, and an
  ID needs no quoting. Other paths and other OSes print the same command as
  before.
- A project that turned transcript sending on but has no Stop / SessionEnd
  hook wired for it is now told so. This happens to a project set up with
  `looptrack issue init` from 1.0.2 or earlier when only the CLI was
  replaced. Where `issue summary` and the summary injected at SessionStart
  used to say that sending was on, they now ask you to run
  `looptrack issue init` again.

---

1.1.0 は正式版です。下の変更は `v1.1.0-rc.1` からの差分で、rc.1 の後に足したマイグレーションはありません。`v1.0.2` から上げるなら 1.1.0-rc.1 の節も読み、まず「1.0.2 から上げるとき」を確かめてください。候補版との違いは GitHub Releases の Latest になることです。1.0.2 と 1.1.0-rc.1 のアプリはこの版を更新として知らせ、この更新の後は正式版だけを追います。

### 修正

- Windows で置いた会話記録のパスに `'` を含むとき（`C:\Users\O'Brien` のようなホーム）は、`looptrack session transcript pull` が出す Claude Code の再開のコマンドで、パスの代わりに新しいセッション ID を渡します（`claude --resume <ID> --fork-session`）。そのパスは 1 つの引用で PowerShell と Git Bash の両方を満たせません。ID なら引用が要りません。ほかのパスとほかの OS では出力は変わりません。
- 会話記録の自動送信を入れたのに Stop・SessionEnd の hook が配線されていないプロジェクトに、そのことを知らせるようにしました。1.0.2 以前の `looptrack issue init` で入れたまま CLI だけを置き換えるとこの状態になります。`issue summary` と SessionStart で注入する要約は、これまで「自動送信: 入」と出していた行で `looptrack issue init` のやり直しを案内します。

## [1.1.0-rc.1] - 2026-10-27

First release candidate for 1.1.0. It is published as a pre-release, so
`v1.0.2` stays the Latest release on GitHub Releases.
The changes below are relative to `v1.0.2`. The main addition is working on
one project from several machines: an AI session leaves a session digest on
the issue it holds, and a project can let you carry the raw transcript to
another machine of your own. Comments that look like they carry a credential
are now rejected by default. The app migrates its database when the new
version first starts; read "Moving from 1.0.2" before you update.

### Added

- **Session digests.** A comment whose first line starts with `セッション要約:`
  or `Session digest:` is a session digest: a short record an AI session
  leaves on the issue it holds (what was asked, what was decided, where it
  stopped) so that a session on another machine can pick the work up. The
  server checks the header (a machine label, then `branch:`, `head:` and
  `ai:` within the first 8 lines), rewrites the machine-specific paths the
  client reports in `path_hints` to `./`, `~` and `<machine-local>`, caps the
  body at 16 KiB, and rejects a body that looks like it carries a credential
  (422 `comment_secret`, naming only the line and the rule). The desktop app's built-in server applies the same rule to REST, MCP
  (`add_comment`) and the bundled CLI. A
  digest cannot ride on a status change (422 `digest_on_status`). Comments
  without the lead word are untouched.
- **`looptrack issue attachment get <attachment ID> [--out PATH]`** downloads an
  attachment. It verifies the bytes against the SHA-256 the server records,
  never overwrites an existing file, uses only the last path component of the
  name the server sends, and refuses a purged attachment with exit code 1.

- **`looptrack session digest <ID> [-|<file>]` and `looptrack session pull <ID>`.**
  `digest` posts a session digest as a comment: it fills in the header lines
  the body lacks (the lead word with a machine label from
  `LOOPTRACK_MACHINE_LABEL` or the host name, `branch:`, `head:` and `ai:`),
  sends the machine-specific paths as `path_hints`, and on a rejection prints
  only the line number and the rule. `pull` writes the latest digests of an
  issue to `.claude/.looptrack-work/<ID>-digest.md` and prints them.
- **`summary` and `next` carry the latest digest of each issue in progress**
  (`latest_digest`: excerpt, machine label, age, session, and whether it came
  from another session). The CLI, the SessionStart hook and MCP
  `project_summary` / `next` show the digests written by other sessions, so a
  terminal on another machine starts with the context the last one left.

- **Handoff backend `issue`** (loop kit, `LOOPTRACK_LOOP_HANDOFF_BACKEND=issue`).
  The Stop guard checks that every issue this session holds In Progress has a
  session digest written by this session after the last completion marker; if
  not, it sends the turn back once, naming the command
  `looptrack session digest <ID> -`. When the server cannot be reached it
  prints a notice and lets the turn end (fail-open). The summary response now
  tells each In Progress item whether it was started by the requesting
  session (`own_session`).
- **Project rule `session.digest_required`** (default off). When on, the Stop
  guard requires a fresh digest whatever handoff backend is configured. The
  server does not reject anything for this rule; the hook reads the value from
  the summary response (`session_digest_required`), after the backend's own
  check and only within the time the hook has left.

- **`looptrack issue attach` looks inside archives.** A gzip, zip or tar
  file (including `.tar.gz` / `.tgz`, two layers at most) is expanded in
  memory and every text member gets the same secret check as a plain file;
  one hit stops the whole attach and names the archive, the member, the line
  and the rule, never the value. Expansion is capped (64 MiB of expanded
  bytes, 10,000 members); an archive over the cap, a deeper nesting, or a
  broken or encrypted archive is not sent either. Other binary formats are
  still sent unchecked, and the guide says so.
- **Transcript discovery honours `CLAUDE_CONFIG_DIR` and `CODEX_HOME`**
  (token measurement, the auto-memory handoff backend and the path hints of
  session digests).

- **Groundwork for transferring raw AI transcripts between machines**
  (DESIGN §2-5 / §9-8). Migration 0009 adds the per-user transcript store
  tables (`transcripts`, `transcript_chunks`, `transcript_purges`,
  append-only; `deploy/grants.sql` gains their SELECT/INSERT lines) and the
  settings `transcript_max_chunk_bytes` / `transcript_max_user_bytes` /
  `transcript_retention_days` (defaults 32 MiB, 2 GiB, 90 days). The project
  rule `session.transcripts` (default off) is recognised and listed by
  `guide`. Token measurement counts Codex rollouts that Codex compressed to
  `.jsonl.zst` and says it did not read them instead of ignoring them silently.
  Migration 0010 adds `transcript_locks` (one row per user). An append now
  renames and fsyncs the body before its transaction opens, and no longer
  locks the `users` row, so its write transaction is shorter. The desktop
  app's SQLite database still runs one write transaction at a time; the
  per-user lock row matters only on a MySQL server.
  Removing a body (a purge, `purge-transcripts`, `repair-transcripts
  --apply`, or the cleanup after a rejected append) no longer races an append
  of the same content in another process (for example `purge-transcripts`
  run beside the desktop app): an append leaves a marker in the store's
  `.tmp` from placing the body until its record commits, and removal moves
  the body aside, then puts it back if it finds such a marker or a new
  reference. An append must now record its chunk within 10 minutes of placing
  the body; past that it fails without recording.
  `repair-transcripts --apply` also picks up what an interrupted removal or
  append left in `.tmp`: a body moved aside goes back to its path if that
  path is free and its content matches (then the usual orphan rules apply),
  otherwise it is dropped (only a body moved aside more than an hour ago, so
  a removal still running elsewhere is left alone), and markers older than an
  hour are deleted; the counts appear on one line of the output. If such a
  check puts back a body that a purge is removing, the purge reports it as a
  body it could not remove instead of silently keeping it. `purge-transcripts` now finishes
  the body it is removing when interrupted (Ctrl-C, SIGTERM) and then stops.

- **Transcript store directory and `looptrack repair-transcripts`.** The
  server resolves the per-user transcript store's disk root from
  `LOOPTRACK_TRANSCRIPT_DIR`, then `$STATE_DIRECTORY/transcripts`, then the
  directory next to a SQLite database, and keeps it apart from the
  attachments root (a nested configuration disables the transcript API and
  leaves attachments working). `install.sh` writes the variable to `.env`,
  `setup`'s compose file mounts it, and the desktop app places it beside its
  data. `repair-transcripts` reports (or with `--apply` removes) unreferenced
  bodies the way `repair-attachments` does; neither command touches the other
  store's bodies.

- **Transcript store API and admin screen** (the server side of carrying raw
  AI transcripts between machines). Six routes under
  `/api/v1`: register a transcript, append chunks (append-only, `If-Match`
  sequence, `X-Looptrack-Transcript-*` headers, gzip bodies, per-value secret
  check and fail-closed on unreadable lines), list, get, stream a chunk body
  (sandboxed, `Content-Disposition: attachment`) and purge. Only the owner can
  see a transcript; everyone else, project admins included, gets 404.
  Registering and appending need the project rule `session.transcripts` on
  (reading and purging work with it off). `/admin/transcripts` shows the three
  limits (editable) and per-user usage without any transcript content.
  Housekeeping purges the content of transcripts whose last chunk is older
  than `transcript_retention_days`.

- **`looptrack session transcript push | list | purge | pull`.** `push`
  finds the current Claude Code or Codex transcript (the main file, subagent
  files and tool results), rewrites machine-specific paths to reversible
  placeholders, masks credential-shaped values per string, re-reads every
  line as JSON and sends the result to the per-user store in append-only
  chunks; it remembers what it sent and continues from there next time, and
  `--dry-run` prints counts only. `pull` restores a transcript on another
  machine under a NEW session id (so you fork, never append to the original),
  refuses a transcript whose original id already exists locally or whose OS
  family differs, and prints the resume command (`claude --resume <path>
  --fork-session` / `codex fork <id>`) without running it. Codex placement
  still needs checking on a real machine.
- **The transcript hook.** `looptrack issue init` wires a hook on Stop and
  SessionEnd for Claude Code and Codex (not Copilot) that sends the current
  transcript the same way `session transcript push` does. It sends only when
  both the project rule `session.transcripts` and the per-machine
  `LOOPTRACK_SESSION_TRANSCRIPTS=1` are on, at most once per 10 minutes on
  Stop (`LOOPTRACK_TRANSCRIPT_THROTTLE_MIN`), in a detached child so the turn
  is never held. A transcript the server refuses as a secret or that cannot
  be read is recorded once and not retried by the hook; a manual push still
  works. The SessionStart summary says whether sending is on, which setting
  is missing, or what the last failure was. `looptrack issue init
  --no-transcript` leaves the hook out.
- **`looptrack purge-transcripts --user <login> [--transcript <id>] --reason <text> --yes`**
  is the operator's way to delete another user's transcripts (the admin page
  has no purge button). Without `--yes` it only reports how many would be
  purged and their size.

### Docs

- The user guide (AI agents → working from several machines) and the kit's
  working discipline now describe how to work on one project from several
  machines: one terminal is one issue and one branch, push before switching,
  never resume the same conversation in two places (fork instead), and which
  vendor features show one chat on several devices.
- The user guide gains a "Session digests" section (AI agents → working from
  several machines) and the rule's row in the server admin pages; the loop
  kit's `session-handoff` skill carries the digest procedure.
- The user guide gains a "Carrying the raw transcript" section (AI agents →
  working from several machines: what the client rewrites and masks, how to
  push, pull and fork, the hook, and the limits), and the server admin pages
  gain the transcript settings, the per-user usage page and the operator's
  `purge-transcripts`.

### Changed

- **Comments are checked for secrets** (project rule `comment.reject_secret`,
  default on). A comment whose text looks like it carries a credential (the
  same rules as verify output: `token=`, `Bearer …`, private keys and the
  like) is rejected with 422 `comment_secret` on every path (REST, MCP, CLI,
  the web form and the comment of a status change), naming only the line and
  the rule. A project that turns the rule off stores the comment and returns
  a notice instead. Session digests are rejected whatever the rule says. The
  check may fire on prose that merely mentions such a word; replace the value
  with `***` and send again.
- `next` with a comment that is rejected (a secret, or a digest on a status
  change) now returns that 422 instead of silently starting nothing.

### Fixed

- A session digest posted after a `フィードバック:` / `Feedback:` comment no
  longer counts as a response: the feedback stays in "pending feedback" in
  `summary` and `list --has-feedback` until a person or a plain comment
  answers it. The lead words the store matches now come from one list in the
  domain package.
- **`looptrack gates --help` and `-h` print the usage and exit.** An unknown
  argument that starts with `-` is now an error (exit code 2). Before, `--help`
  went to make as a stage name, make read it as one of its own options, and
  gates reported every stage green.
- The hook `pre-tool-subagent-model` also looks for agent definitions under
  `agents/` in `CLAUDE_CONFIG_DIR` (falling back to `~/.claude`), so a type
  whose definition there carries `model:` is no longer stopped.
- **`session transcript push` rewrites more fields of Codex rollouts.** The
  absolute paths in fields found in real rollouts are now rewritten and
  restored on the importing machine: the new form of the writable roots (the
  `entries` of `file_system_sandbox_policy` and `permission_profile`),
  `workspace_roots`, the `input` of `custom_tool_call`, `item.command` and the
  keys of `item.changes`, among others. When the keys of `changes` could
  collide on the importing machine, they are left as they are.
- **MCP `setup` on the desktop app (local mode) no longer shows the login
  step**, because the bundled CLI connects without a token. When the app has
  no `looptrack` to hand out, the fetch step asks you to choose "Make the CLI
  available" from the tray menu instead of asking an administrator to
  distribute it.
- **Removing an attachment body no longer races another process placing the
  same body (for example `repair-attachments` run beside the desktop
  app).** The orphan cleanup of `repair-attachments --apply` and an admin
  purge now remove bodies the same guarded way as transcripts: an attach
  leaves a marker in the store's `.tmp` from placing its body until its record
  commits, and removal puts the body back if it finds such a marker or a new
  reference. `repair-attachments` also counts what an interrupted removal left
  in `.tmp`; with `--apply` it puts such a body back or drops it, and deletes
  markers older than an hour. An attach now places its body before its
  transaction and must record it within 10 minutes; past that it fails
  without recording.
- **On Windows, the Codex transcript search no longer picks an older rollout
  of the same thread.** Windows records modification times coarsely, so two
  rollouts written one after the other can share one. The search then took
  whichever the listing gave first, which could be the older rollout. It now
  picks the one whose name carries the later time. This affects token
  measurement and `session transcript push`.
- **On Windows, refreshing a login no longer fails when another request is
  reading the saved credentials.** Windows cannot replace a file while it is
  open for reading, so saving the new tokens could fail with "Access is
  denied" while a hook and a command refreshed at the same time. The next
  request then reused the old refresh token, and the server rejected it. The
  save now waits up to 2 seconds for the reader to close the file.
- **Dependencies with known vulnerabilities are updated.** excelize, which
  builds the `.xlsx` files of the issue export and the token usage report,
  moves to v2.11.1-0.20260915055537-22f76f9acb94, the version that fixes
  GO-2026-6688 and GO-2026-6684. It is an untagged version (a Go
  pseudo-version). golang.org/x/net, which excelize uses, moves to v0.60.0.
- **`looptrack --help` lists every subcommand that exists.** The list was
  missing `session transcript`, `grants check`,
  `project rename|archive|unarchive` and `project guide set|show|clear`. Both
  the Japanese and the English text are fixed.

### Moving from 1.0.2

- Update the app as a whole, as usual. When the new version first starts,
  it copies `looptrack.db` into the `backups` folder of the data folder and
  then applies migrations 0009 and 0010 (the transcript store tables).
- After that, the 1.0.2 app doesn't start on the database. To go back,
  restore the newest copy in `backups` ("Update" in the desktop pages of the
  user guide).
- If a project turns on `session.transcripts`, the transcripts you send are
  kept in the `transcripts` folder of the data folder. Copy it along with
  `looptrack.db` and `attachments` when you back up.
- Comments are now checked for secrets by default. A project that wants the
  old behavior sets `"comment": {"reject_secret": false}`; such a comment is
  then stored with a notice.
- A project set up with the `looptrack issue init` of 1.0.2 or earlier has no
  wiring for the transcript hook (Stop and SessionEnd of Claude Code and
  Codex). Replacing `looptrack` alone doesn't add it, and neither the summary
  nor the server's notice tells you. To send transcripts automatically, run
  `looptrack issue init --project <slug> --url <server URL> --agent <agent>`
  once more in each project with the new `looptrack`. Session digests and a
  manual `session transcript push` work without it.

---

1.1.0 のリリース候補の 1 つ目です。プレリリースとして公開するので、GitHub Releases の Latest は `v1.0.2` のままです。下の変更は `v1.0.2` からの差分です。中心は 1 つのプロジェクトを複数の端末で進める機能です。AI のセッションは持っているイシューにセッション要約を残せます。プロジェクトで有効にすれば、会話記録そのものを自分の別の端末へ運べます。資格情報らしい文字列を含むコメントは、既定で拒否するようになりました。新しい版は最初の起動で DB を移行するので、更新の前に「1.0.2 から上げるとき」を読んでください。

### 追加

- **セッション要約。** 先頭が `セッション要約:` か `Session digest:` のコメントはセッション要約として扱います。AI のセッションが、持っているイシューに残す短い記録（頼まれたこと・決めたこと・どこまで進んだか）で、別の端末のセッションが続きから取れるようにするものです。サーバは見出し（端末のラベルと、8 行目までの `branch:`・`head:`・`ai:`）を確かめ、クライアントが `path_hints` で伝えた端末固有のパスを `./`・`~`・`<machine-local>` に書き換え、本文を 16 KiB に制限し、資格情報らしい文字列を含む本文を拒否します（422 `comment_secret`。理由には行番号と規則の語だけを出します）。デスクトップ版に内蔵のサーバでも、REST・MCP（`add_comment`）・同梱の CLI のどれから送っても同じです。状態変更のコメントには載せられません（422 `digest_on_status`）。印の無いコメントには手を加えません。
- **`looptrack issue attachment get <添付ID> [--out PATH]`** で添付を手元に落とせます。サーバが記録した SHA-256 と照合し、既にあるファイルは上書きせず、サーバが送る名前は最後の要素だけを使い、消去済みの添付は終了コード 1 で断ります。

- **`looptrack session digest <ID> [-|<ファイル>]` と `looptrack session pull <ID>`。** `digest` はセッション要約をコメントとして送ります。本文に無い見出しの行（印と端末のラベル。ラベルは `LOOPTRACK_MACHINE_LABEL` かホスト名。`branch:`・`head:`・`ai:`）を埋め、端末固有のパスを `path_hints` で伝え、拒否されたときは行番号と規則の語だけを出します。`pull` はイシューの最新の要約を `.claude/.looptrack-work/<ID>-digest.md` に書いて表示します。
- **`summary` と `next` が、着手中のイシューごとに最新の要約を載せます**（`latest_digest`: 抜粋・端末のラベル・経過・セッション・別のセッションのものか）。CLI・SessionStart の hook・MCP の `project_summary` / `next` は別のセッションが書いた要約を表示するので、別の端末のターミナルは前の端末が残した文脈から始められます。

- **引き継ぎの backend `issue`**（loop kit・`LOOPTRACK_LOOP_HANDOFF_BACKEND=issue`）。Stop のガードが、このセッションが In Progress にしているイシューのすべてに、最後の完了の印より新しい自分の要約があるかを確かめます。無ければ 1 回だけ差し戻し、`looptrack session digest <ID> -` のコマンドを示します。サーバに届かないときは注記を出して通します（fail-open）。summary の応答は、In Progress の各項目に、要求したセッションが着手したものかを `own_session` で示すようになりました。
- **プロジェクト別ルール `session.digest_required`**（既定 off）。on にすると、引き継ぎの backend に関わらず Stop のガードが新鮮な要約を求めます。サーバはこのルールで何も拒否しません。hook は値を summary の応答（`session_digest_required`）から読みます。読むのは backend 自身の判定の後で、hook に残った時間の範囲だけです。

- **`looptrack issue attach` が書庫の中を見ます。** gzip・zip・tar（`.tar.gz` / `.tgz` を含む。入れ子は 2 段まで）をメモリ内で展開し、テキストの要素にふつうのファイルと同じ秘密の検査を当てます。1 件でも当たれば添付全体を止め、書庫・要素・行・規則だけを示します（値は出しません）。展開には上限（展開後 64 MiB・要素 10,000）があり、超えた書庫・深い入れ子・壊れた書庫や暗号化された書庫も送りません。ほかのバイナリ形式はこれまでどおり検査せずに送ります（ガイドに明記）。
- **会話記録の探索が `CLAUDE_CONFIG_DIR` と `CODEX_HOME` を見ます**（トークンの計測・auto-memory の引き継ぎの backend・セッション要約の path_hints）。

- **会話記録を端末間で運ぶ機能の下準備**（DESIGN §2-5 / §9-8）。マイグレーション 0009 で利用者ごとの会話記録の置き場の表（`transcripts`・`transcript_chunks`・`transcript_purges`。追記専用。`deploy/grants.sql` に SELECT / INSERT の行）と設定 `transcript_max_chunk_bytes` / `transcript_max_user_bytes` / `transcript_retention_days`（既定 32 MiB・2 GiB・90 日）を足しました。プロジェクト別ルール `session.transcripts`（既定 off）を認識し `guide` に載せます。トークンの計測は、Codex が `.jsonl.zst` に圧縮した rollout を黙って無視せず、読まなかった件数を知らせます。
  マイグレーション 0010 で `transcript_locks`（1 利用者 1 行）を足しました。追記は本体の rename と fsync をトランザクションの前に済ませ、`users` の行を握らなくなったので、書き込みのトランザクションが短くなります。デスクトップ版の SQLite はこれまでどおり書き込みのトランザクションを 1 つずつ実行します。利用者ごとのロックの行が効くのは MySQL のサーバだけです。本体を消す処理（消去・`purge-transcripts`・`repair-transcripts --apply`・拒まれた追記の片付け）は、別のプロセス（たとえばデスクトップ版の隣で動かす `purge-transcripts`）で同じ内容を追記している途中の本体を消さなくなりました。追記は本体を置いてから記録を確定するまで置き場の `.tmp` に印を置き、消す側は本体を脇へ外してから、その印か新しい参照があれば本体を戻します。追記は本体を置いてから 10 分以内に記録を確定しなければならず、越えたら記録せずに失敗します。`repair-transcripts --apply` は、途中で止まった削除や追記が `.tmp` に残したものも拾います。外したまま残った本体は、本体のパスが空いていて中身が合えば戻し（その後はふつうの規則で扱う）、そうでなければ捨て（外して 1 時間を過ぎたものだけ。ほかで動いている削除には触れない）、1 時間より古い印を消します。消去の途中の本体をこの検査が戻したときは、消去は黙って残さず、消せなかった本体として知らせます。件数は出力の 1 行に出ます。`purge-transcripts` は割り込み（Ctrl-C・SIGTERM）を受けると、消している途中の本体を片付けてから止まります。

- **会話記録の置き場と `looptrack repair-transcripts`。** サーバは利用者ごとの会話記録の置き場を `LOOPTRACK_TRANSCRIPT_DIR` → `$STATE_DIRECTORY/transcripts` → SQLite の DB の隣、の順で決め、添付の置き場とは分けます（入れ子の設定では会話記録の API だけが使えなくなり、添付は動きます）。`install.sh` は `.env` にこの変数を書き、`setup` の compose は volume を付け、デスクトップ版はデータの隣に置きます。`repair-transcripts` は `repair-attachments` と同じ形で、どこからも指されない本体を報告（`--apply` で削除）します。どちらのコマンドも相手の置き場の本体には触りません。

- **会話記録の置き場の API と管理者の画面**（会話記録を端末間で運ぶ機能のサーバ側）。`/api/v1` の下に 6 経路: 登録・チャンクの追記（追記専用。`If-Match` の連番・`X-Looptrack-Transcript-*` ヘッダ・gzip の本文・値ごとの秘密の検査・読めない行は送らせない）・一覧・取得・チャンクの本体のストリーム（sandbox・`Content-Disposition: attachment`）・消去。会話記録は持ち主だけが読め、プロジェクトの管理者を含む他の利用者には 404。登録と追記はプロジェクト別ルール `session.transcripts` が on のときだけ使えます（読み出しと消去は off でもできます）。`/admin/transcripts` は上限 3 つ（変更可）と利用者ごとの使用量を、会話の中身を出さずに示します。定期処理が、最後の送信から `transcript_retention_days` を過ぎた記録の本体を消します。

- **`looptrack session transcript push | list | purge | pull`。** `push` は現在の Claude Code / Codex の会話記録（本体・サブエージェント・ツールの結果）を見つけ、端末固有のパスを可逆なプレースホルダに書き換え、資格情報らしい値を文字列ごとにマスクし、全行を JSON として読み直してから、利用者ごとの置き場へ追記専用のチャンクで送ります。送った位置を覚えて次回は続きから送り、`--dry-run` は件数だけを出します。`pull` は別の端末で会話記録を**新しいセッション ID**の下に復元し（必ず fork する。元の記録には追記しない）、元の ID が手元にある記録や OS の系統が違う記録は拒み、再開のコマンド（`claude --resume <パス> --fork-session` / `codex fork <id>`）を表示するだけで実行しません。Codex の置き方は実機での確認が残っています。
- **会話記録を自動で送る hook。** `looptrack issue init` が Claude Code と Codex（Copilot は対象外）の Stop と SessionEnd に、現在の会話記録を `session transcript push` と同じやり方で送る hook を配線します。送るのは、プロジェクト別ルール `session.transcripts` と端末ごとの `LOOPTRACK_SESSION_TRANSCRIPTS=1` がどちらも入のときだけです。Stop では 10 分に 1 回まで（`LOOPTRACK_TRANSCRIPT_THROTTLE_MIN`）、送るのは切り離した子プロセスなのでターンを止めません。サーバが秘密として拒んだ記録と読めない記録は失敗として 1 回だけ記録し、hook は送り直しません（手で打つ push はこれまでどおり使えます）。SessionStart の要約に、自動送信が入か・どの設定が足りないか・最後の失敗が出ます。`looptrack issue init --no-transcript` で配線ごと外せます。
- **`looptrack purge-transcripts --user <login> [--transcript <id>] --reason <理由> --yes`。** 運用者がほかの利用者の会話記録を消す唯一の経路です（管理者の画面に消去のボタンはありません）。`--yes` が無いときは、消える件数と大きさを出すだけで何も変えません。

### 文書

- 利用者ガイド（AI エージェント → 複数の端末で使う）と kit の作業規律に、複数の端末で 1 つのプロジェクトを進めるときの決まりを書きました。1 端末 1 イシュー 1 ブランチ、切り替える前に push、同じ会話を 2 か所で再開しない（続けるなら fork）、1 つの会話を複数の端末で見るためのベンダーの仕組み、です。
- 利用者ガイドに「セッション要約」の節（AI エージェント → 複数の端末で使う）と、管理者のページのルールの行を足しました。loop kit の skill `session-handoff` に要約の手順を書きました。
- 利用者ガイドに「会話記録をそのまま運ぶ」の節（AI エージェント → 複数の端末で使う。クライアントが書き換えてマスクするもの・push と pull と fork・hook・限界）を、管理者のページに会話記録の設定と利用者ごとの使用量の画面、運用者の `purge-transcripts` を足しました。

### 変更

- **コメントに秘密の検査がかかります**（プロジェクト別ルール `comment.reject_secret`。既定は入）。資格情報らしい文字列（verify の出力と同じ規則: `token=`・`Bearer …`・秘密鍵など）を含むコメントは、どの経路（REST・MCP・CLI・Web のフォーム・状態変更のコメント）でも 422 `comment_secret` で拒否され、理由には行番号と規則の語だけが出ます。ルールを切ったプロジェクトでは保存して注記を返します。セッション要約はルールに関わらず拒否します。語を含むだけの散文にも当たることがあるので、値を `***` に替えて送り直してください。
- 拒否されるコメント（秘密、または状態変更に載せた要約）を付けた `next` は、黙って何も始めずに終わる代わりに、その 422 を返すようになりました。

### 修正

- `フィードバック:` のコメントの後にセッション要約が付いても、応答とは数えません。人かふつうのコメントが応えるまで、`summary` の「外からの反応」と `list --has-feedback` に残ります。store が照合する先頭語は domain の 1 つの一覧から作るようになりました。
- **`looptrack gates --help` と `-h` は使い方を出して終わります。** `-` で始まる未知の引数はエラーにします（終了コード 2）。以前は `--help` を段の名前として make に渡していました。make はそれを自分の選択肢と読むので、gates は「全段グリーン」と出していました。
- hook `pre-tool-subagent-model` はエージェントの定義を `CLAUDE_CONFIG_DIR` の下の `agents/` でも探します（無ければ `~/.claude`）。そこに `model:` を書いた定義の型は止めません。
- **`session transcript push` が書き換える Codex の rollout の欄を増やしました。** 実際の rollout で見つかった欄の絶対パスも書き換え、取り込む端末で戻します。対象は新しい形の書き込める根（`file_system_sandbox_policy` と `permission_profile` の `entries`）・`workspace_roots`・`custom_tool_call` の `input`・`item.command`・`item.changes` のキーなどです。`changes` のキーが取り込む端末で重なりうるときは、キーを元のまま残します。
- **デスクトップ版（ローカルモード）の MCP の `setup` が login の手順を出さなくなりました。** 同梱の CLI はトークンなしでつながるからです。配る looptrack がアプリに無いときの取得の手順は、管理者への依頼ではなくトレイのメニューの「CLI を使えるようにする」を選ぶ案内になります。
- **添付の本体を消す処理が別のプロセス（たとえばデスクトップ版の隣で動かす `repair-attachments`）で同じ本体を置いている途中の添付の本体を消さなくなりました。** 対象は `repair-attachments --apply` の孤児の片付けと管理者の消去で、会話記録と同じ手順で消します。添付は本体を置いてから記録を確定するまで置き場の `.tmp` に印を置き、消す側はその印か新しい参照を見つけたら本体を戻します。`repair-attachments` は途中で止まった削除が `.tmp` に残した本体も数えます。`--apply` を付ければそれを戻すか捨てて 1 時間より古い印も消します。添付は本体をトランザクションの前に置くようにしました。置いてから 10 分以内に記録を確定できなければ、記録せずに失敗します。
- **Windows で、Codex の会話記録の探索が同じスレッドの古い rollout を選ばなくなりました。** Windows はファイルの更新時刻の刻みが粗く、続けて書いた 2 つの rollout の更新時刻がそろうことがあります。そのとき探索は一覧で先に出たほうを取り、古い rollout を返すことがありました。いまは名前の時刻が新しいほうを選びます。効くのはトークンの計測と `session transcript push` です。
- **Windows で、ほかの要求が保存した資格情報を読んでいてもログインの更新が失敗しなくなりました。** Windows は読み取りのために開かれているファイルを置き換えられません。そのため hook とコマンドが同時に更新すると、新しいトークンの保存が「Access is denied」で失敗することがありました。次の要求は古い更新トークンを使い直し、サーバに拒否されていました。いまは読み手がファイルを閉じるまで最大 2 秒待って保存します。
- **脆弱性が見つかった依存を上げました。** 課題管理表とトークンの集計の xlsx を作る excelize を、GO-2026-6688 と GO-2026-6684 が直った v2.11.1-0.20260915055537-22f76f9acb94 にしました。この版はタグの無い版（Go の擬似版）です。excelize が使う golang.org/x/net は v0.60.0 に上げています。
- **`looptrack --help` の一覧に実装のサブコマンドがすべて載ります。** `session transcript`・`grants check`・`project rename|archive|unarchive`・`project guide set|show|clear` が抜けていたので足しました。日本語と英語の両方を直しています。

### 1.0.2 から上げるとき

- いつもどおりアプリごと更新します。新しい版は最初の起動で `looptrack.db` をデータのフォルダの `backups` フォルダへ写し、それからマイグレーション 0009 と 0010（会話記録の置き場の表）を適用します。
- その後は 1.0.2 のアプリはこの DB では起動しません。戻すときは `backups` の最も新しい控えを戻します（利用者ガイドのデスクトップ版の「更新」）。
- プロジェクトが `session.transcripts` を入れると、送った会話記録はデータのフォルダの `transcripts` フォルダに置かれます。バックアップでは `looptrack.db` と `attachments` と一緒にこのフォルダも写してください。
- コメントには既定で秘密の検査がかかります。これまでの動きのままにしたいプロジェクトは `"comment": {"reject_secret": false}` を設定します。当たったコメントは注記つきで保存されます。
- 1.0.2 以前の `looptrack issue init` で入れたプロジェクトには、会話記録を自動で送る hook（Claude Code と Codex の Stop・SessionEnd）の配線がありません。`looptrack` を置き換えるだけでは配線は増えず、summary もサーバの案内もそれを知らせません。自動で送るなら、新しい `looptrack` で `looptrack issue init --project <slug> --url <サーバの URL> --agent <AI>` を各プロジェクトでもう一度実行してください。セッション要約と手で打つ `session transcript push` は配線が無くても使えます。

## [1.0.2] - 2026-10-06

1.0.2 is a stable release. The changes below are relative to `v1.0.1`.

### Added

- **The app's web UI links to the user guide.** "Guide" sits below "Account
  settings" in the user menu and opens the guide website in a new browser
  tab. The link goes to the pages for the version of the app, at
  `https://howashoji.github.io/Looptrack/<version>/`. Release candidates get
  their own pages too. When the page language is Japanese, `ja/` is added. A build
  whose version is not a release tag opens `latest/`.

### Docs

- Updated the documentation.

---

1.0.2 は正式版で、下の変更は `v1.0.1` からの差分です。

### 追加

- **アプリの画面から利用者ガイドを開けます。** 利用者メニューの「アカウント設定」の次に「ガイド」が付き、ガイドの Web サイトをブラウザの新しいタブで開きます。行き先はアプリの版のページで、URL は `https://howashoji.github.io/Looptrack/<版>/` です。リリース候補の版も同じです。画面の言語が日本語なら `ja/` が付きます。版がリリースのタグの形でない手元のビルドは `latest/` を開きます。

### 文書

- ドキュメントを最新に更新しました。

## [1.0.1] - 2026-10-05

1.0.1 is a stable release with the same contents as 1.0.1-rc.1. Nothing
changed after that release candidate, so the changes below are relative to
`v1.0.0`. Unlike the release candidate, it becomes the Latest release on
GitHub Releases, and an app on 1.0.0 offers it as an update.

### Changed

- **The SQLite driver goes up to `modernc.org/sqlite` 1.60.1.** The app keeps
  your data in a single SQLite file and reads and writes it with this driver.
  It moved up from 1.59.0, and `modernc.org/libc` from 1.75.7 to 1.77.1. The
  new driver ships its own list of third-party licenses
  (`LICENSE-3RD-PARTY.md`), and `NOTICE` carries it in full.

### Moving from 1.0.0 / 1.0.1-rc.1

- Update the app as a whole, as usual. Choose "Update to version 1.0.1" at
  the top of the tray menu, or leave it to "Install updates automatically".
  On Windows, too, the 1.0.0 app replaces itself in place.
- An app on 1.0.1-rc.1 already runs the same contents and offers 1.0.1 as
  well. After that update it follows stable releases only.

---

1.0.1 は正式版で、中身は 1.0.1-rc.1 と同じです。その候補版の後に変更は無く、下の変更は `v1.0.0` からの差分になります。候補版との違いは GitHub Releases の Latest になることです。1.0.0 のアプリもこの版を更新として知らせます。

### 変更

- **SQLite のドライバを `modernc.org/sqlite` 1.60.1 に上げました。** アプリはデータを 1 つの SQLite のファイルに置き、このドライバで読み書きします。前の版は 1.59.0 です。あわせて `modernc.org/libc` も 1.75.7 から 1.77.1 に上がりました。新しいドライバには第三者のライセンスの一覧（`LICENSE-3RD-PARTY.md`）が付いています。`NOTICE` にもその全文を収めました。

### 1.0.0 / 1.0.1-rc.1 から上げるとき

- いつもどおりアプリごと更新します。トレイのメニューのいちばん上の「新しい版 1.0.1 に更新する」を選ぶか、「新しい版を自動で入れる」に任せてください。Windows でも 1.0.0 のアプリはその場で置き換わります。
- 1.0.1-rc.1 のアプリは既に同じ中身で動いていて、1.0.1 も知らせます。この更新の後は正式版だけを追います。

## [1.0.1-rc.1] - 2026-10-05

First release candidate for 1.0.1, relative to `v1.0.0`. Because it comes
after 1.0.0, it is published as a pre-release, and `v1.0.0` stays the Latest
release on GitHub Releases. An app on 1.0.0 follows stable releases, so it
does not offer this version. To try it, download it from the release page.

### Changed

- **The SQLite driver goes up to `modernc.org/sqlite` 1.60.1.** The app keeps
  your data in a single SQLite file and reads and writes it with this driver.
  It moved up from 1.59.0, and `modernc.org/libc` from 1.75.7 to 1.77.1. The
  new driver ships its own list of third-party licenses
  (`LICENSE-3RD-PARTY.md`), and `NOTICE` carries it in full.

---

1.0.1 のリリース候補の 1 つ目で、下の変更は `v1.0.0` からの差分です。1.0.0 の後に出す版はプレリリースとして公開します。GitHub Releases の Latest は `v1.0.0` のままです。1.0.0 のアプリは正式版だけを追うため、この版を知らせません。試すときはリリースのページから取得してください。

### 変更

- **SQLite のドライバを `modernc.org/sqlite` 1.60.1 に上げました。** アプリはデータを 1 つの SQLite のファイルに置き、このドライバで読み書きします。前の版は 1.59.0 です。あわせて `modernc.org/libc` も 1.75.7 から 1.77.1 に上がりました。新しいドライバには第三者のライセンスの一覧（`LICENSE-3RD-PARTY.md`）が付いています。`NOTICE` にもその全文を収めました。

## [1.0.0] - 2026-10-03

1.0.0 is the first release that is not a release candidate. The changes below
are relative to `v1.0.0-rc.5`; "What 1.0.0 ships" at the end of this section
is an overview of the whole desktop app, and the sections of the release
candidates below record what changed between them. The biggest change since
rc.5 is evidence: issues can carry attached files, and closing an issue that
has verify commands needs one by default. On Windows, install this one update
by hand from the release page ("Moving from 1.0.0-rc.5" below).

### Added

- **Attach evidence files to an issue in the app.** Test output, screenshots
  and generated reports can be attached to an issue as files, with who
  attached them and when. From the app's CLI, use
  `looptrack issue attach <ID> <file>...`, or `--attach <file>` on
  `issue comment` and `issue verify`; `verify --attach-output` puts the full,
  untruncated output on the verify record. `verify --list` and `--last` can't
  be combined with `--attach` or `--attach-output`; the CLI says so and sends
  nothing. The MCP tools take no files, so an
  agent sends them with the CLI and passes the IDs in `attachments` of
  `report_verify` or `add_comment`. In the app's window the comment box takes a
  file you pick, drop or paste, and the drawer lists the attachments and shows
  images in place. The CLI refuses to send a text file that looks like it holds
  a secret. The files go in the `attachments` folder inside the data folder,
  next to `looptrack.db`, which only holds their names and sizes, so copy that
  folder too when you back up. `looptrack export` with
  `LOOPTRACK_DSN=sqlite:<path to looptrack.db>` writes the attachment files and
  a manifest (`<slug>/attachments.json`) next to the Markdown, taking the files
  from the `attachments` folder beside the database, and `looptrack
  verify-files` checks them; `looptrack import` doesn't carry attachments.
  Attachments can't be deleted; the admin page `/admin/attachments` purges a
  file and sets the limits (20MiB per file and 1GiB per project by default).
- Windows: "Update to version <version>" replaces the app, too. On
  Windows the tray menu and the strip in the web UI used to open the release
  page; with this release they update the app in place, as on macOS and Linux, and "Install
  updates automatically" appears in the tray. If you used the installer, the
  app downloads the new `Looptrack_<version>_windows_<arch>_setup.exe`, checks
  it against the signed `SHA256SUMS`, and runs it with no window. Your options
  ("Start at login", "Make the CLI available") carry over. The installer starts
  the app again when it finishes, and if it fails and rolls back, it starts the
  previous version; the reason is in `updates\setup.log` in the data folder. If
  you extracted the zip, the app downloads the new zip, checks it the same way,
  and replaces `Looptrack.exe`, `cli\looptrack.exe`, `NOTICE` and
  `OFL-BIZUDGothic.txt` one by one, keeping each old file as `.prev` beside it.
  If any of them can't be replaced, the ones already done are put back. When the
  folder isn't writable, the release page opens as before. The Windows files
  carry no code signature, so the check is the signed SHA-256. Whether Smart
  App Control, Microsoft Defender or SmartScreen stops such an update hasn't
  been tried on a real PC yet; if an update doesn't finish, update by hand.
- CLI: `looptrack self-update` checks GitHub releases instead of stopping
  with "No server URL". With neither `--url` nor `LOOPTRACK_API_URL`, the
  CLI picks a version from the GitHub release list the same way the desktop app
  and the server do (semver tags only, never `/releases/latest`, rcs too when
  you run an rc). What that means for the app's CLI depends on the OS. On macOS
  and Linux the CLI is the app itself, which still refuses to replace itself:
  update the whole app, and use `looptrack self-update --check` to see whether
  a newer release exists. On Windows the CLI in the zip (`cli\looptrack.exe`,
  and the copy the app places in `%LOCALAPPDATA%\Programs\looptrack`) is a
  plain CLI build, so `self-update` can replace that copy with the newer
  release's `looptrack`; the app itself is still updated as a whole. The
  replacement takes the server archive for your OS and CPU, checks it against
  the signed `SHA256SUMS`, extracts only the `looptrack` inside, and checks
  that file against its own line in the same `SHA256SUMS` before it replaces
  the running one (`.old` on Windows, as before). The signature is mandatory: a
  build without the public key stops without contacting GitHub, and so does any
  build with `LOOPTRACK_UPDATE_CHECK=off`. This path replaces the file only when
  a newer version exists, so it refuses `--force` (exit code 2).
  `--from github|server` picks the source explicitly, and a failure on one never
  falls back to the other. With `--url` or `LOOPTRACK_API_URL`, nothing changes.
- The board in the app remembers how you left it. The view, the search
  words and the filters (type, priority, ready only, hide closed, unanswered
  feedback, label and assignee) are kept per project in localStorage and come
  back the next time you open that project. The sort order was already kept.
  A label or an assignee the project no longer has is dropped when the board
  loads.
- The browser tab shows the app's icon. Every page of the app's web UI
  links the same picture as the app's icon.

### Changed

- **Closing an issue as Done needs evidence by default, in the app too.** On an
  issue whose body holds at least one verify command, the app's local server
  rejects Done unless the latest verify record for the current body carries an
  attachment, and it rejects a missing record too. This is the new per-project
  rule `verify.require_evidence`, on by default even in a project with no rules
  at all. It applies on every path (CLI, MCP, REST, Web) and can be overridden
  with a reason (`--override "reason"`, `override_reason` over MCP), which
  leaves a `rule_override` with `rule: verify_evidence_required`. A project
  that wants the old behavior sets `"verify": {"require_evidence": false}` with
  `looptrack project rules set` and gets a note instead of a rejection. The
  guide, the MCP instructions, the verify plan, the close step of `next` and the
  kit tell the AI to attach the full test output, screenshots and generated
  files.
  An issue created directly as Done with a verify command in its body is
  rejected the same way, since it can't have a record yet. A record whose
  attachment is purged later still counts as having evidence. Versions up to 1.0.0-rc.5 have no `--attach`, `--attach-output` or
  `issue attach`, and a version older than this one rejects rules that contain
  the key, so remove it before going back to an older version.
- Windows: `Looptrack.exe` and `cli\looptrack.exe` carry version
  information. Both exes in the desktop zip have a VERSIONINFO resource. Its
  ProductName is `Looptrack` and its ProductVersion is the build version as
  is, release candidates included. The release build reads both values back
  from every exe it makes and stops if either is missing or wrong. The tool
  that writes the resource changed from rsrc to go-winres (0BSD, build-only).
  The desktop exes keep their icon.
- The app rejects comments with no text and no attachment, too. The
  server inside the app answers a comment whose text is empty or only
  whitespace, with no attachment, with a 400 (`comment_empty`), whether it
  comes from the app, the CLI or an AI agent. Comments cannot be deleted, so
  one empty comment would stay for good. A script of your own that sent empty
  comments will get that error from this version on. Attachment-only comments still work (over
  REST, send `"text": ""`). When you change an issue's status with a
  whitespace-only comment, no comment is created: the status changes and the
  response has no "Comment added" line.
- The Japanese text that `init` writes, and the kit's rules and skills,
  use one consistent style. The section `looptrack issue init` puts into
  `CLAUDE.md` and `AGENTS.md`, the five rules of the loop layer and the
  `issue`, `iterate` and `session-handoff` skills were rewritten in the polite
  form throughout, with asides in parentheses turned into sentences.
  Commands, paths and line counts are unchanged, so the next init or kit
  update changes only that wording. The English working-discipline rule had
  the same asides rewritten.

### Fixed

- **macOS: the app's small icon no longer shows as noise in Finder.** In the
  small views (16 and 32 px, such as list view), `Looptrack.app` showed a
  garbled picture instead of the icon. The two smallest sizes in the icon file
  were stored in a form macOS reads as raw pixels, not as images. This release
  stores them in the form macOS reads correctly, and the larger sizes are unchanged.
  Update the app as a whole, as usual.
- The issue drawer in an English browser shows the comments heading in
  English. Background, Details and the other sections already followed the
  screen's language, but the comments section kept its Japanese heading. The
  stored body still uses that heading as the marker that separates the body
  from the comments, so only the browser swaps it for the screen's language
  when it draws the drawer. Nothing stored changes.
- The project picker in English says "1 project" when there is one. The
  line under the heading read "1 projects". The fix uses the singular for one
  project and the plural otherwise. The Japanese line is unchanged.
- English messages say "1 issue", not "1 issues", when the count is one.
  More than 30 messages in the CLI, the REST API, the MCP tools and the
  reports printed a count of one in the plural, such as "1 issues" or "1 files".
  Each of them uses the singular for one and keeps the plural for zero and
  for two or more. Messages already written with "(s)" and all the Japanese text are
  unchanged.
- AI agent hooks: the guards catch commands hidden behind a heredoc,
  `$'…'` or a comment, and decide on long commands too. The git, secrets,
  wait-loop and scope guards dropped the line after a `<<` that the shell
  does not read as a heredoc: part of `<<<`, inside quotes or a comment, or
  inside `$((…))` and `${…}`. They also dropped the body of `cat <<EOF | sh`
  and `bash <<EOF`, which the shell runs, and lost track of quotes after
  `$'…'` or an apostrophe in a comment. The scope guard didn't look past a
  pipe with no space around it (`echo a|git …`). In each case a real command
  went through unchecked. Each guard reads a command in several more ways and
  stops it when any of them matches, so nothing it stopped before goes through.
  Unwrapping a nested shell took time in proportion to the number of quotes
  times the length, so a command of 20 to 30 KB reached the 4-second limit
  and went through with no decision. After the rewrite, a 300 KB command was
  decided in under a second and a 1 MB one in 2.3 seconds on the machine it
  was measured on; a command that still runs past the limit goes through, as
  before. The body of a heredoc whose terminator is quoted with a backslash
  (`<<\EOF`) is still checked word by word, so if that stops you, write
  `<<'EOF'`.
- AI agent hooks: the handoff hook no longer misses a `close`. The hook
  that notices finished work, so that the handoff check asks for an update,
  skipped a `close` on the line after a comment, after a `<<` inside quotes
  or arithmetic, or in the body of `cat <<EOF | sh`. It reads heredocs and
  comments the same way as the guards do.
- `looptrack handoff -h` and `--help` print the usage. `handoff append -h`
  used to append `-h` to the handoff and succeed. `-h` and `--help`, before or
  after the subcommand, print the usage and write nothing, and a word like
  `-x` is rejected as a mistyped option. Anything after `--` still goes in as
  text.
- In a clone of Looptrack's own repository, setup and `init` no longer end
  in an error. There, `init` used to fail, so the setup tool's
  download-and-init command ended in an error even though `looptrack` had
  already been replaced. For that repository the setup tool returns only the
  download step, and `init` writes nothing, says it isn't needed and
  exits with 0. `doctor` no longer suggests running it.
- `init` writes the guidance section in CLAUDE.md and AGENTS.md in English
  for English users. The section went in Japanese whatever the language. Instead, it
  follows the language of the rest of `init`'s output, read from
  `LOOPTRACK_LANG`, `LC_ALL`, `LC_MESSAGES` and `LANG` in that order. Running
  `init` again in the other language replaces the section rather than adding
  a second one, and anything written outside it stays.
- The admin project list in English reads "your role here: admin". It
  said "you are a admin here", because the article was wrong for any role
  that starts with a vowel. The Japanese line is unchanged.

### Docs

- **Windows: what to do when it blocks the unsigned app outright.** Getting
  started, the README, the FAQ and the desktop guide cover Smart App Control on
  Windows 11, which blocks unsigned apps with no "Run anyway" and no way to
  allow a single app, and PCs whose administrator blocks unsigned apps by
  policy. The FAQ also points to checking `SHA256SUMS` itself against
  `SHA256SUMS.minisig`.
- Windows: the guide says the CLI can be updated with `self-update`, and
  what that leaves behind. On Windows, `looptrack self-update` replaces the
  CLI (`cli\looptrack.exe` and the copy in `%LOCALAPPDATA%\Programs\looptrack`)
  with the newest release's `looptrack`, and never touches `Looptrack.exe`. On
  macOS and Linux it refuses, because the CLI is the app itself. A replaced
  Windows copy is no longer refreshed when you update the app, so the CLI and
  the app can end up on different versions. Uninstalling doesn't remove it
  either. The desktop update page covers this, including how to delete the
  copy or go back to the one that comes with the app, and the server update
  page and the design document no longer say the desktop app never uses
  `self-update`. Nothing in the app's behavior changes.
- Screenshots in the user guide and the README. Getting started for the
  desktop app and the server, the daily-use page and the README show the
  screens they describe, in the language of each page. Every picture is taken
  by `deploy/dev/screenshots.sh` from a throwaway server that holds only
  made-up data.
- The desktop app has its own pages in the user guide. They are under
  `docs/guide/desktop/`: getting started, using, updating and
  troubleshooting, split out of the one desktop page. The old pages remain as
  short pages that link to the new ones, so links in the installers and
  READMEs up to rc.5 still work.
- Two changelogs. Changes for the server are in `CHANGELOG.md` and those
  for the desktop app in `CHANGELOG-desktop.md`, and a change that affects
  both is in both. A GitHub release takes the same version from both files
  and shows them under "Server" and "Desktop app".

### Moving from 1.0.0-rc.5

- Update the app as a whole, as usual. On Windows the rc.5 app still opens
  the release page for this update, so install 1.0.0 from there by hand.
  Updating in place works from the next update on.
- When you back up, copy the `attachments` folder in the data folder along
  with `looptrack.db`.

### What 1.0.0 ships

- **Desktop edition.** A double-clickable application for macOS, Windows and
  Linux that starts the server locally, keeps a tray / menu-bar entry, offers to
  put the CLI on `PATH`, and can start at login without administrator rights.
  The server it starts is a single-user server bound to 127.0.0.1 with SQLite
  and no sign-in.
- Cross-project issue tracking. The app holds the issues of many projects.
  Each project has its own ID prefix and zero-padded width (`MYP-0001`), its own
  rules and its own guide document. The database is the source of truth; nothing
  is committed into the source repositories being tracked.
- Loop-shaped workflow. `next` picks the issue to work on and enforces the
  rules for starting it; `verify` runs the commands written in the issue and
  records the result; `summary` reports three nested loops at the start of every
  session (the current round, decisions waiting for a human, feedback coming from
  outside). Comments and events are append-only, and closed issues are immutable.
- Per-project rules. Required comments, forbidden status transitions and
  `verify.require_on_close` apply to every access path (REST, MCP, CLI, Web)
  because they are checked in one place.
- MCP for AI agents, including a `setup` tool that wires a project up from
  the MCP connection alone, and `guide` / `review` / `loop` prompts.
- Web UI: project picker, board / list / trace views, forms to create
  issues, change their status, comment and attach files, and account
  settings.
- CLI (`looptrack issue`): create, edit, comment, status, close, list, show,
  next, verify, summary, guide, export, and `init` to wire a project up in one
  command.
- Hooks and the distribution kit. The `core` layer (session summary, issue
  freshness guard, token accounting) is always installed; the optional `loop`
  layer adds output/working/iteration discipline rules, task-mode and scope
  guards, handoff freshness and a runaway-process guard. Wiring is described by
  a manifest and generated for Claude Code, Codex and GitHub Copilot.
- Token accounting. Usage is recorded per session, per agent and per stage of
  the loop, attributed to issues, and rendered as a PDF report
  (`looptrack report pdf`) with an embedded font.
- Signed release artifacts. `SHA256SUMS` signed with minisign, and macOS
  binaries signed with a Developer ID and notarized. Every artifact ships a
  `NOTICE` with the full license texts of the third-party components.
- Worktree housekeeping. `looptrack worktree list` shows every git worktree
  with what you need to decide on it: merged or not, uncommitted changes
  (ignoring build leftovers), locked, and when it last moved.
  `looptrack worktree prune` cleans up. It never deletes anything unless you pass
  `--yes`, never touches the main worktree, and keeps anything that moved
  recently, because another session may still be inside it.
- Markdown export. `looptrack export --out <dir>` writes issues back out as
  Markdown, so the data is never locked in. Give it the app's database with
  `LOOPTRACK_DSN=sqlite:<path to looptrack.db in the data folder>` and it writes
  out what the app holds.

---

1.0.0 はリリース候補ではない最初の版です。下の変更は `v1.0.0-rc.5` からの差分で、この節の最後の「1.0.0 の全体像」にデスクトップ版の全体をまとめました。rc の間に何が変わったかは下の各 rc の節にあります。rc.5 からのいちばん大きな変更はエビデンスの添付です。イシューにファイルを添付できるようになり、検証コマンドのあるイシューを Done にするには既定で添付が要ります。Windows ではこの版への更新だけはリリースのページから手で入れてください（下の「1.0.0-rc.5 から上げるとき」）。

### 追加

- **アプリでもイシューにエビデンスのファイルを添付できます。** テストの出力・画面のスクリーンショット・生成したレポートを、ファイルのままイシューに付けられるようになりました。誰がいつ付けたかも残ります。アプリの CLI では `looptrack issue attach <ID> <ファイル>...` か `issue comment`・`issue verify` の `--attach <ファイル>` を使います。`verify --attach-output` は切る前の出力の全文を verify の記録に付けます。`verify --list`・`--last` と `--attach`・`--attach-output` は一緒に使えず、CLI はそう伝えて何も送りません。MCP のツールはファイルを受け取らないので、AI は CLI で送って返った ID を `report_verify` か `add_comment` の `attachments` に渡します。アプリの画面ではコメントの欄でファイルを選ぶ・ドロップする・貼り付けるのどれでも添付できます。ドロワーに一覧が出て画像はその場で見られます。テキストのファイルに秘密らしいものがあれば、CLI は送らずに止まります。本体はデータのフォルダの中の `attachments` フォルダに入り、`looptrack.db` には名前や大きさの記録しかありません。バックアップではこのフォルダも一緒に写してください。`LOOPTRACK_DSN=sqlite:<looptrack.db のパス>` で `looptrack export` を実行すると、DB の隣の `attachments` フォルダから添付の本体と目録（`<slug>/attachments.json`）も書き出します。書き出したものは `looptrack verify-files` で確かめられます。`looptrack import` は添付を運びません。添付は消せません。管理者の画面 `/admin/attachments` で本体を消去でき、上限（既定は 1 ファイル 20MiB・1 プロジェクト 1GiB）もそこで変えます。
- Windows でも「新しい版 <版> に更新する」でアプリが置き換わります。これまで Windows のトレイのメニューと画面の帯はリリースのページを開くだけでした。この版からは macOS・Linux と同じくその場で置き換わり、トレイに「新しい版を自動で入れる」も出ます。インストーラで入れた人は新しい `Looptrack_<版>_windows_<arch>_setup.exe` を取得して署名つきの `SHA256SUMS` で照らしてから画面を出さずに実行します。「ログイン時に起動する」「CLI を使えるようにする」の選択肢はそのまま。インストーラは終わったところでアプリを起動し直し、失敗して元に戻したときは前の版を起動します。理由はデータのフォルダの `updates\setup.log` に残ります。zip を展開して使っている人は新しい zip を同じように確かめてから `Looptrack.exe`・`cli\looptrack.exe`・`NOTICE`・`OFL-BIZUDGothic.txt` を 1 つずつ置き換えます。前のファイルは隣に `.prev` を付けて残します。どれかを置き換えられなければ済んだ分を元に戻します。フォルダに書き込めないときはこれまでどおりリリースのページを開きます。Windows のファイルにはコード署名が無いので、確かめるのは署名された SHA-256 です。スマート アプリ コントロール・Microsoft Defender・SmartScreen がこの更新を止めるかどうかは、まだ実機で確かめていません。更新が終わらないときは手で置き換えてください。
- CLI: `looptrack self-update` が「サーバの URL がありません」で止まらずに GitHub のリリースを確かめます。`--url` も `LOOPTRACK_API_URL` も無いとき、CLI はデスクトップ版やサーバと同じ選び方で GitHub のリリースの一覧から版を決めます。semver のタグだけを見て `/releases/latest` は使わず、rc を動かしていれば rc も追います。アプリの CLI にとっての意味は OS で違います。macOS と Linux では CLI はアプリそのもので、これまでどおり自分を置き換えません。アプリごと更新し、新しいリリースがあるかは `looptrack self-update --check` で確かめられます。Windows の zip の CLI（`cli\looptrack.exe` と、アプリが `%LOCALAPPDATA%\Programs\looptrack` に置くコピー）は普通の CLI のビルドです。そのため `self-update` でそのコピーを新しいリリースの `looptrack` に置き換えられますが、アプリ本体はこれまでどおりアプリごと更新します。置き換えるときは自分の OS と CPU に合うサーバ版の書庫を取り、署名つきの `SHA256SUMS` で照合したうえで中の `looptrack` だけを取り出します。置き換える前には同じ `SHA256SUMS` にある自分の行とも照らし合わせます。Windows ではこれまでどおり `.old` に退けます。署名は必須です。公開鍵を持たないビルドは GitHub に問い合わせずに止まり、`LOOPTRACK_UPDATE_CHECK=off` のビルドも問い合わせません。この経路は新しい版があるときだけ置き換えるので、`--force` を受け付けません（終了コード 2）。取得元は `--from github|server` で明示でき、片方で失敗してももう一方へは切り替えない作りです。`--url` か `LOOPTRACK_API_URL` があるときの動きは変わりません。
- アプリのボードが前回の表示のまま開きます。表示形式・検索語・絞り込み（型・優先度・着手可能・クローズ済みを隠す・未応答の反応・ラベル・担当）を、プロジェクトごとに localStorage に残します。次にそのプロジェクトを開くと残した条件で表示します。並び順は以前から残っていました。プロジェクトに無くなったラベルや担当は、ボードを読み込んだときに外します。
- ブラウザのタブにアプリのアイコンが出ます。アプリの Web の画面のどのページも、アプリのアイコンと同じ絵を指します。

### 変更

- **アプリでもイシューを Done にするには既定でエビデンスが要ります。** 本文に検証コマンドが 1 つ以上あるイシューでは、いまの本文に対する最新の verify の記録に添付が無いと、アプリの中のサーバが Done を拒否します。記録そのものが無いときも拒否です。検証コマンドを書いた本文を Done のまま起票しても、まだ記録が無いので同じく拒否されます。記録の後で添付を消去してもその記録は添付ありとして数えます。新しいプロジェクト別ルール `verify.require_evidence` の働きで、ルールを何も設定していないプロジェクトでも既定で入っています。CLI・MCP・REST・Web のどの経路にも効き、理由を付ければ上書きできます（`--override "理由"`。MCP は `override_reason`）。上書きすると `rule: verify_evidence_required` の `rule_override` が残ります。これまでの動きのままにしたいプロジェクトは、`looptrack project rules set` で `"verify": {"require_evidence": false}` を設定してください。拒否の代わりに注意だけが返ります。guide・MCP の案内文・verify の計画の文面・`next` の close の段・kit も、テストの出力の全文やスクリーンショット、生成物を添付するよう AI に指示するようになりました。1.0.0-rc.5 までの版には `--attach`・`--attach-output`・`issue attach` がありません。このキーを知らない旧版はキーを含む rules を拒否します。前の版に戻すときは先にキーを外してください。
- Windows: `Looptrack.exe` と `cli\looptrack.exe` が版の情報を持つように。デスクトップ版の zip の 2 つの exe に VERSIONINFO の資源を入れました。ProductName は `Looptrack` です。ProductVersion はビルドの版そのままで、rc でも入ります。リリースのビルドは作った exe から 2 つの値を読み戻し、無いか違えば止まります。資源を書く道具は rsrc から go-winres（0BSD。ビルドにだけ使う）に替えました。デスクトップ版の exe のアイコンはそのままです。
- アプリでも本文の無いコメントは 400 で断られます。アプリの中で動くサーバが、本文が空か空白だけで添付も無いコメントを `comment_empty` の 400 で拒否します。アプリの画面・CLI・AI エージェントのどこから送っても同じです。コメントは消せないので、空のものが 1 件入ると残り続けるからです。空のコメントを送っていた自作のスクリプトは、エラーが返ります。添付だけのコメントはこれまでどおり通ります（REST では `"text": ""` を付けてください）。状態の変更に空白だけのコメントを付けたときは、コメントを作らずに状態だけが変わります。応答に「コメント追記」の行は出ません。
- `init` が書く日本語と、kit の rules・skill の日本語の文体をそろえました。対象は `looptrack issue init` が `CLAUDE.md`・`AGENTS.md` に入れる案内節と、loop の層の rules 5 本と skill の `issue`・`iterate`・`session-handoff` です。地の文は です・ます にし、括弧の補足は本文の文に直しました。コマンド・パス・行数は変えていません。次に init や kit を更新したときに変わるのは文面だけ。英語の working-discipline の rules も、同じ箇所の括弧の補足を文に直しています。

### 修正

- **macOS: アプリの小さいアイコンが、Finder でノイズの絵になる問題を直しました。** 一覧表示などの小さい表示（16・32px）で、`Looptrack.app` がアイコンの代わりに崩れた絵を出していました。アイコンのファイルのいちばん小さい 2 つの大きさが、macOS が画像ではなく生の画素として読む形で入っていたためです。2 つとも、macOS が正しく読める形に入れ直しました。ほかの大きさは変わりません。更新はいつもどおりアプリごと行ってください。
- 英語の画面ではイシューの詳細のコメント節も英語の見出しで描きます。背景・内容などの節は画面の言語に合わせて出ていましたが、コメント節の見出しだけが日本語のままでした。保存した本文ではこの見出しは本文とコメントを分ける目印なので訳しません。ブラウザが画面の言語の見出しに替えるのは描くときだけです。保存した内容は変わりません。
- 英語のプロジェクト選択の画面: 1 件なら「1 project」と単数に。見出しの下の行が「1 projects」になっていました。1 件のときは単数、それ以外は複数で出します。日本語の行は変わりません。
- 英語の文言で件数が 1 のときに単数で出るようになりました。CLI・REST・MCP・帳票の英語の文言のうち 30 件あまりが、「1 issues」「1 files」のように 1 件でも複数形で出ていました。1 件のときは単数にし、0 件と 2 件以上は複数のままです。日本語の文面と、「(s)」で書いていた文言には手を入れていません。
- AI エージェントの hook: ヒアドキュメント・`$'…'`・コメントの陰に置いたコマンドをガードが見落とさず、長いコマンドも判定します。git・秘密・待ちループ・scope の 4 つのガードは、シェルがヒアドキュメントと読まない `<<` の次の行を落としていました。`<<<` の一部・引用符やコメントの中・`$((…))` や `${…}` の中の `<<` がこれに当たります。シェルが実行する `cat <<EOF | sh`・`bash <<EOF` の本文も落とし、`$'…'` やコメントの中のアポストロフィの後ろでは引用符の組を見失っていました。scope のガードは空白を挟まないパイプ（`echo a|git …`）の後ろを見ていません。どれも本物のコマンドが確かめられずに通る形です。ガードには読み方を足し、どれか 1 つで当たれば止める形にしました。以前に止めていた形が通るようにはなっていません。入れ子のシェルをほどく段は引用符の数と長さの積に比例して遅くなっていました。20〜30 KB のコマンドで 4 秒の打ち切りに届き、判定しないまま通していたわけです。書き直した後の実測では 300 KB のコマンドを 1 秒未満で、1 MB を 2.3 秒で判定しました。打ち切りを越えたコマンドはこれまでどおり通します。終端をバックスラッシュで引用したヒアドキュメント（`<<\EOF`）の本文は、いまも語として判定します。それで止まったら `<<'EOF'` に書き換えてください。
- AI エージェントの hook: 引き継ぎの hook が `close` を取りこぼさなくなりました。終わった作業に気づき、引き継ぎの更新を求めさせる hook のことです。コメントの次の行・引用符や算術の中の `<<` の後ろ・`cat <<EOF | sh` の本文にある `close` を数えていませんでした。ヒアドキュメントとコメントの読み方は、ガードと同じものにそろえました。
- `looptrack handoff -h`・`--help` が使い方を出します。これまでの `handoff append -h` は `-h` を本文として引き継ぎに足して、成功で終わっていました。`-h`・`--help` はサブコマンドの前でも後でも使い方を出すだけで、何も書きません。`-x` のような語は選択肢の打ち間違いとして止めます。`--` の後ろの語はこれまでどおり本文です。
- Looptrack 自身のリポジトリの clone で、setup と `init` がエラーで終わらなくなりました。そこでは `init` が失敗していたので、setup ツールの取得と init のコマンドは `looptrack` を置き換えた後でエラーになっていました。そのリポジトリに対して、setup ツールは取得の段だけを返します。`init` は何も書かず、要らない旨を出して終了コード 0 で終わります。`doctor` も init を勧めません。
- `init` が CLAUDE.md・AGENTS.md に書く案内の節が、英語の利用者には英語で入ります。言語に関わらず日本語だった節を `init` のほかの出力と同じ言語で選ぶようにしました。言語を見る順は `LOOPTRACK_LANG`・`LC_ALL`・`LC_MESSAGES`・`LANG` です。別の言語で打ち直しても節は 2 つにならず、丸ごと差し替わります。節の外に書いた本文は残ります。
- 英語の管理画面のプロジェクト一覧が、「your role here: admin」と出ます。以前は「you are a admin here」で、母音で始まる役割では冠詞が誤っていました。日本語の行は変わりません。

### 文書

- **Windows が署名の無いアプリをそのまま止めるときの案内。** 始め方・README・FAQ・デスクトップ版のガイドに、Windows 11 のスマート アプリ コントロールと、管理者が方針で署名の無いアプリを止めている PC のことを書きました。スマート アプリ コントロールには「実行」の道も、アプリごとに許可する手段もありません。FAQ からは `SHA256SUMS` 自体を `SHA256SUMS.minisig` で確かめる手順にも案内します。
- Windows の CLI を `self-update` で新しくできることと、その後に残るもの。Windows では、`looptrack self-update` が CLI（`cli\looptrack.exe` と `%LOCALAPPDATA%\Programs\looptrack` の写し）を最新のリリースの `looptrack` に置き換えます。`Looptrack.exe` には触りません。macOS と Linux では CLI がアプリそのものなので、断られます。置き換えた Windows の写しはアプリを更新しても新しくならず、CLI とアプリの版がずれることがあります。アンインストールでも消えません。デスクトップ版の更新のページに、この動きと写しの消し方・アプリ同梱のものに戻す方法を足しました。サーバ版の更新のページと設計文書も、「デスクトップ版は `self-update` を使わない」とだけ書くのをやめています。アプリの動きは変わりません。
- 利用者ガイドと README にスクリーンショットを入れました。デスクトップ版とサーバ版の始め方・日々の使い方・README に、説明している画面の画像をページの言語に合わせて載せています。画像はどれも架空のデータだけを入れた使い捨てのサーバから `deploy/dev/screenshots.sh` で撮ったものです。
- 利用者ガイドにデスクトップ版のページができました。1 本だったデスクトップ版のページを `docs/guide/desktop/` の始め方・使い方・更新・困ったときの 4 本に分けています。元のページは移った先へのリンクだけを持つ短いページとして残しました。rc.5 までのインストーラや README のリンクも切れません。
- 変更履歴は 2 本です。サーバ版の変更は `CHANGELOG.md` に、デスクトップ版の変更は `CHANGELOG-desktop.md` に書きます。両方に効く変更は両方に載せます。GitHub のリリースの本文は 2 本の同じ版の節を「Server」「Desktop app」の 2 節に並べたもの。

### 1.0.0-rc.5 から上げるとき

- いつもどおりアプリごと更新します。Windows では rc.5 のアプリがこの更新でもリリースのページを開くので、1.0.0 はそこから手で入れてください。その場での置き換えが効くのは次の更新からです。
- バックアップではデータのフォルダの `attachments` フォルダも `looptrack.db` と一緒に写してください。

### 1.0.0 の全体像

- **デスクトップ版。** macOS・Windows・Linux 向けのダブルクリックで起動するアプリケーションです。サーバを手元で起動してトレイ / メニューバーに常駐し、CLI を `PATH` に置くかを尋ねます。管理者の権限なしでログイン時に起動することもできます。起動するのは 127.0.0.1 に結び付けた、SQLite を使うサインインなしの 1 人用のサーバ。
- プロジェクト横断のイシュー管理。アプリが多くのプロジェクトのイシューを持ちます。プロジェクトごとに ID のプレフィックスとゼロ埋めの桁数（`MYP-0001`）・ルール・ガイドの文書を持ちます。正はデータベースで、管理対象のソースのリポジトリには何もコミットしません。
- ループの形をした進め方。`next` は取り組むイシューを選んで着手の規則を守らせます。`verify` はイシューに書いたコマンドを実行して結果を記録します。`summary` は毎セッションの初めに、入れ子になった 3 つのループを報告します。いまの回・人の判断を待つ決定・外から届くフィードバックの 3 つです。コメントとイベントは追記のみで、閉じたイシューは変更できません。
- プロジェクト別のルール。必須のコメント・禁止した状態の遷移・`verify.require_on_close` は 1 か所で確かめるので、REST・MCP・CLI・Web のどの経路にも効きます。
- AI エージェント向けの MCP。MCP の接続だけでプロジェクトを配線できる `setup` ツールと、`guide` / `review` / `loop` のプロンプトがあります。
- Web UI: プロジェクトの選択とボード / 一覧 / トレースの表示。イシューの起票・状態の変更・コメント・ファイルの添付と、アカウントの設定。
- CLI（`looptrack issue`）: 作成・編集・コメント・状態・close・一覧・表示・next・verify・summary・guide・export と、プロジェクトを 1 つのコマンドで配線する `init`。
- hook と配布の kit。`core` の層（セッションの要約・イシューの鮮度ガード・トークンの集計）は必ず入ります。任意の `loop` の層は出力・作業・イテレーションの規律の rules を足します。タスクモードと範囲のガード・引き継ぎの鮮度・暴走プロセスのガードもこの層が足します。配線はマニフェストで記述し、Claude Code・Codex・GitHub Copilot 向けに生成します。
- トークンの集計。使用量をセッション・エージェント・ループの段階ごとに記録し、イシューに帰属させます。結果はフォントを埋め込んだ PDF のレポート（`looptrack report pdf`）になります。
- 署名したリリースの成果物。`SHA256SUMS` は minisign で署名し、macOS のバイナリは Developer ID で署名して公証を受けています。どの成果物にも第三者のコンポーネントのライセンスの全文を収めた `NOTICE` が付きます。
- 作業ツリーの片付け。`looptrack worktree list` はすべての git の作業ツリーを並べ、それぞれについて決めるのに要ることも一緒に出します。マージ済みかどうか・未コミットの変更（ビルドの残りは無視する）・ロック・最後に動いた時刻です。片付けは `looptrack worktree prune` で行います。`--yes` を渡さない限り何も消さず、本体の作業ツリーには決して触れません。ほかのセッションがまだ中にいるかもしれないので、最近動いたものは残します。
- Markdown へのエクスポート。`looptrack export --out <dir>` がイシューを Markdown に書き戻します。だからデータが閉じ込められることはありません。アプリのデータフォルダにある `looptrack.db` を `LOOPTRACK_DSN=sqlite:<looptrack.db のパス>` で渡せば、アプリが持つデータをそのまま書き出せます。

## [1.0.0-rc.5] - 2026-10-01

Fifth release candidate for 1.0.0, relative to `v1.0.0-rc.4`. Most of this
version is for server users; for the desktop app it changes the PATH hint, a
few commands the AI agent setup returns, and the secrets guard of the AI agent
hooks. Update the app as a whole, as usual.

### Fixed

- **The hint for a CLI place that is not on the PATH shows the command that
  adds it.** The desktop app's hint no longer tells you to edit `~/.zshrc` or
  `~/.bashrc`. It shows the same command that `looptrack doctor` shows to add
  the place to the PATH.
- If you also connect to a team server: its setup replaces the app's CLI
  link. The AI agent setup of a team server downloads its own `looptrack`
  whenever the file in `~/.local/bin` (on Windows,
  `%LOCALAPPDATA%\Programs\looptrack`) differs from the one it distributes. The
  desktop app's symbolic link there (on Windows, its marked copy) is such a
  file, so the server setup replaces it with the distributed one. A symbolic
  link is replaced, and the file it points to is left alone.
- Setup commands for Codex and Copilot no longer leave environment variables
  in your shell. Some setup commands pass `LOOPTRACK_API_URL` and
  `LOOPTRACK_PROJECT`: every command for Codex and Copilot, and the PowerShell
  command that reports an `other` agent as installed. They set them with
  `export` in sh or `$env:` in PowerShell. Pasting one into a terminal left them
  set, and a later `looptrack` in another project silently pointed at this one.
  A chained command exports them inside a subshell, a single command takes them
  as a plain prefix (`LOOPTRACK_API_URL=… LOOPTRACK_PROJECT=… …`), and
  PowerShell restores the previous values when the command ends (saved under
  names that the wrapped command does not use).
- The "[Update the distributed files]" notice tells you to call the setup
  tool. It used to show an init command without `--url`; the notice at session
  start and in MCP tool results shows no command any more.
- AI agent hooks: the secrets guard and the work record read quotes and line
  continuations the way a shell does. The secrets guard and the freshness
  guard's record of work read quotes both the POSIX way (outside quotes and
  inside double quotes, `\"` neither opens nor closes a pair) and the Windows
  way (`\` is an ordinary character, as in PowerShell), and act when either
  reading matches. A command that hid a `cat` of a secret file behind `\"` is
  confirmed, and nothing that was confirmed or recorded before goes through. A
  line ending in an even number of backslashes no longer joins the next line
  onto it; as in the shell, only an odd number counts as a continuation. The
  git guard is unchanged.

---

1.0.0 のリリース候補の 5 つ目で、下の変更は `v1.0.0-rc.4` からの差分です。この版の大半はサーバ版の利用者向けです。デスクトップ版では PATH の案内・AI エージェントの導入が返すいくつかのコマンド・AI エージェントの hook の秘密のガードが変わります。更新はいつもどおりアプリごと行ってください。

### 修正

- **CLI の置き場が PATH に無いときの案内が、足すためのコマンドを示します。** デスクトップ版の案内は `~/.zshrc`・`~/.bashrc` に足すよう伝えるのをやめました。代わりに `looptrack doctor` が示すのと同じ、置き場を PATH に足すコマンドを示します。
- チームのサーバにもつなぐ人へ: そのサーバの setup が、アプリの CLI のリンクを置き換えます。チームのサーバの AI エージェントの導入は、`~/.local/bin`（Windows は `%LOCALAPPDATA%\Programs\looptrack`）のファイルが自分の配るものと違えば配布物を取得して置き換えます。デスクトップ版がそこに置く symlink（Windows は印つきのコピー）もこれに当たり、サーバ版の setup が配布物に置き換えることになります。symlink ならリンクを置き換え、リンクの先には触りません。
- Codex と Copilot 向けの setup のコマンドが、シェルに環境変数を残さなくなりました。`LOOPTRACK_API_URL`・`LOOPTRACK_PROJECT` を渡す setup のコマンドがあります。Codex・Copilot 向けのすべてのコマンドと、other の導入済みを知らせる PowerShell のコマンドです。これらは値を sh では `export`・PowerShell では `$env:` で置いていたので、端末に貼れば値が残りました。そのまま同じ端末で別のプロジェクトに移ると、そちらの `looptrack` が黙ってこのプロジェクトに向いていたわけです。いまは `&&` でつないだコマンドならサブシェルの中で export します。単純コマンドは export の無い前置（`LOOPTRACK_API_URL=… LOOPTRACK_PROJECT=… …`）で渡し、PowerShell は終わったら前の値に戻します。退避の変数名には、包む中身が使わない名前を選びました。
- 【配布スクリプトの更新】の案内は、setup ツールを呼ぶよう伝えます。これまでは `--url` の無い init のコマンドを示していました。セッションの開始時と MCP のツールの結果に出る案内は、もうコマンドを示しません。
- AI エージェントの hook: 秘密のガードと作業の記録が、引用符と行末の継続をシェルと同じように読みます。秘密のガードと鮮度ガードの作業の記録は、引用符を 2 通りに読みます。posix の読み方では引用符の外と二重引用符の中の `\"` が組を開きも閉じもしません。Windows の読み方では PowerShell と同じく `\` はただの文字です。どちらかで当たれば確認・記録します。`\"` の陰に秘密のファイルの `cat` を隠したコマンドも確認になり、これまで確認・記録していたものが素通りになることはありません。偶数本のバックスラッシュで終わる行は、もう次の行とつなぎません。継続とみなすのはシェルと同じく奇数本のときだけです。git ガードは変えていません。

## [1.0.0-rc.4] - 2026-09-30

Fourth release candidate for 1.0.0, relative to `v1.0.0-rc.3`. The desktop app
works as it did. The MCP fix in this version is for servers behind a reverse
proxy; without a public URL, as on the desktop app, MCP still accepts only
loopback host names.

### Docs

- **Plainer wording across the documents.** The README, the user guides
  (the desktop guide among them), the kit README, the AI guide and the other
  guides were rewritten in plainer, more direct language, in both languages
  where a document has English and Japanese versions. The facts, the strength
  of each requirement and the meaning of both languages were kept as they were.

---

1.0.0 のリリース候補の 4 つ目で、下の変更は `v1.0.0-rc.3` からの差分です。デスクトップ版の動きは変わりません。この版の MCP の修正はリバースプロキシの後ろのサーバ向けで、デスクトップ版のように公開の URL が無いときは、これまでどおりループバックのホスト名だけを通します。

### 文書

- **文書の言い回しを平易に。** README・利用者ガイド（デスクトップ版のガイドを含む）・kit の README・AI 向けのガイドなどを、より平易で率直な言い回しに書き直しました。英語と日本語の両方がある文書は両方です。事実・各要件の強さ・日英の意味はそのままにしてあります。

## [1.0.0-rc.3] - 2026-09-29

Third release candidate for 1.0.0, relative to `v1.0.0-rc.2`. The desktop app
tells you about new versions, updates itself in one click on macOS and Linux,
backs up its database before upgrading it, and appears in the Linux app list.
Read "Moving from 1.0.0-rc.1 / rc.2" at the end before you go back to an
older version.

### Added

- **New-version notices in the app.** The app checks the list of releases on
  GitHub at startup and every 24 hours, and tells you only about a version
  whose `SHA256SUMS` signature checks out and whose release carries the file
  for your OS and CPU. It follows the kind of version you run (an rc hears
  about rcs too, a stable release only about stable releases), and a failed
  check (offline, say) keeps the previous notice. The notice appears at the top
  of the tray menu and in a strip in the web UI. Clearing "Check for updates" in
  the tray stops checking, and so does `LOOPTRACK_UPDATE_CHECK=off` (no
  connection to GitHub). `LOOPTRACK_UPDATE_CHANNEL` (`stable` or `prerelease`)
  chooses what to follow, and `LOOPTRACK_UPDATE_URL` points the check at
  another `https://` endpoint of the same form. A build you made yourself
  (`dev`) is not checked.
- macOS and Linux: update the app in one click. "Update to version
  <version>" at the top of the tray menu, or "Update now" in the strip in the
  web UI, downloads the new version, checks it against the signed `SHA256SUMS`
  (on macOS also with `spctl` and `codesign`, requiring the same identifier and
  signing team), replaces the app while keeping the previous one under a
  `.prev` name, and restarts; if the new version does not start, the previous
  one is put back. "Install updates automatically" in the tray does the same by
  itself when a new version is found (off by default). On Windows, or where the
  app's location cannot be written to, download the new version from the
  release page (on macOS the verified dmg is opened for you).
- A backup before each database upgrade. Before a new version migrates
  existing data in the local SQLite database, the app copies `looptrack.db`
  into the `backups` folder of the data folder (`looptrack.db.<UTC time>`) and
  keeps the two newest copies. If the copy cannot be made, it neither migrates
  nor starts.
- Linux: the app is listed in the app list. The AppImage puts
  `~/.local/share/applications/looptrack.desktop` and its icon in place when it
  starts, so it can be started from the launcher and the activities search, and
  the entry follows the AppImage when it moves. Clearing "Show in the app list"
  in the tray removes the entry and keeps it off.
- CLI: `-` reads the text from standard input.
  `looptrack issue comment <ID> -`, `issue new --body -` and `--comment -` of
  `issue status`, `issue close` and `issue next` read the text from standard
  input, as `looptrack handoff append` already did; empty input is refused
  without sending anything. Before, `-` was saved as the text itself.
- Starting an issue whose acceptance criteria are still the template returns
  a note. In a project with `acceptance.require_on_close`, setting an issue to
  In Progress (including through `next`) while its "## Acceptance criteria" are
  still the template returns a note that closing it will be refused as it
  stands. The start itself is not blocked. The note appears in the CLI, in REST
  responses (`acceptance_notice`), in MCP `set_status` and `next`, and in the
  web UI.
- Claude Code: your own MCP start is told apart from another
  conversation's. A new core hook, `looptrack hook issue-session-bind`
  (PreToolUse on `mcp__.*`), hands the app the tool call's ID and the
  conversation's session ID right before a looptrack MCP tool runs, so MCP
  `next` and the lists can tell a start by another conversation from your own,
  even over the same MCP connection. It is cut off after 1.5 seconds and lets
  the call through on any failure; `looptrack issue init --no-session-bind`
  leaves it out. When the token-accounting hook sends the snapshot for an MCP
  call, the app also ties that start to the conversation (migration
  `0006_issue_event_sessions`), so the CLI can tell the two apart as well.
  Other agents are not affected.
- AI agent hooks: `LOOPTRACK_LOOP_HOOK_LOG=1` records hook verdicts. Every
  verdict (the core hooks included) is appended as one JSONL line to
  `<state dir>/.looptrack-freshness/hook-log.jsonl`, holding only the time, the
  hook, the event, the decision, the session and a word for the kind of reason.
  It never records the command, the prompt, the wording of the reason or a path. It rotates
  at 1 MiB. Off by default.

### Changed

- **The desktop app's release assets keep their names.** From this version
  GitHub Releases ship the server binaries as archives, but the desktop app's
  files are named as before, and `SHA256SUMS` still lists them.
- Verification records follow your language. The comment that `verify`
  (and MCP `report_verify`) leaves is written in the recorder's language,
  chosen the same way as everything else shown to that user; records already
  stored are unchanged. In English, the mark for a result reported over MCP
  reads "self-reported via MCP" everywhere.
- Loop kit: `pre-tool-subagent-bound` also asks subagents to check
  identifiers. The cautions it appends to a subagent's instructions include
  cross-checking every identifier in them (a variable or function name, a
  commit SHA, a line number, a file path) against the real thing with
  `git show` / `git grep` before use, and reporting any mismatch in one line.
  `background-process.md` carries the same line for agents where nothing is
  appended automatically.
- Loop kit: more working discipline in the rules. `working-discipline.md`
  gains rules on counting both sides of a shared component, re-checking with a
  different method, what a green summary does and does not prove, controls for
  "X does not happen" tests, probing guards for the forms they miss, running
  the goldens a change records, running the build and type check right after a
  rebase, and pushing rules and state down to subagents (with a template to copy
  into their instructions).

### Fixed

- **An older app no longer runs on a database migrated by a newer one.** The
  desktop app refuses a database that has applied migrations it does not know,
  instead of using data in the newer shape. To go back, restore the database
  from a backup taken before the newer version migrated it.
- AI agent setup no longer replaces the `looptrack` that is already
  installed, so the app's CLI link stays. When `~/.local/bin/looptrack` (on
  Windows, `%LOCALAPPDATA%\Programs\looptrack\looptrack.exe`) exists, the
  command that MCP `setup` returns neither downloads nor replaces it and only
  runs `init` with it. The link the app places there (on Windows, its copy of
  the CLI) is left alone, and a server that distributes an older version can no
  longer downgrade it (the next `setup` suggests `self-update` when the local
  one is older). 1.0.0-rc.5 changes this for a file that differs from the one
  the server distributes.
- Codex: MCP `setup` prefixes the environment variables. Codex picks up
  the variables `init` writes into `.codex/config.toml` only after a restart,
  so, as for Copilot, the returned commands (including the token check) carry
  `LOOPTRACK_API_URL` and `LOOPTRACK_PROJECT`.
- Token accounting covers every operation that records an event. Tokens are
  also attached to MCP `next` (when it starts an issue), `report_verify` and
  `assign_issue`, and to the CLI's `issue assign` when the assignee changes, so
  these no longer show up as unattributed. A snapshot that failed to send and was
  resent later is attached to the original operation even after the attach
  window has passed (migration `0005_usage_snapshots_attempted_at`). Unsent
  snapshots are kept per server and project and resent only to the project they
  came from (older ones without that information are not resent and are dropped
  after 7 days). Send failures are no longer silent: the session-start summary
  reports the last failure and how many snapshots are waiting.
- AI agent hooks see through wrapped commands. The issue freshness guard
  and the handoff completion record recognise `git commit` / `push` / `merge`,
  `looptrack issue …` calls and completions (`close`, `status Done`) wrapped in
  `bash -c` / `sh -c` / `eval`, behind prefix words such as `sudo`, `env`,
  `nohup` and `xargs`, inside a `function`, or split by a line continuation
  (the nested shells and prefix words are unwrapped the same way as in the git
  and secrets guards). A commit of only the handoff file made in another
  worktree is told apart correctly.
- Loop kit, runaway-process guard: an unquoted `ps` line is judged as a wait
  loop. `ps` drops the quotes from a command line
  (`/bin/bash -c while true; do sleep 1; done`), which used to slip past the
  shorter threshold for unbounded wait loops.
- Loop kit, task-mode hook: a subagent's report no longer switches the
  mode. Claude Code passes a subagent's final report through UserPromptSubmit
  wrapped in `<agent-message …>`; the words in it no longer switch between
  investigate and execute mode, and issue IDs in it no longer count as
  mentioned by the user for the freshness guard.
- AI agent hooks: a regular expression that Go (RE2) cannot read is
  reported. `LOOPTRACK_LOOP_TASK_MODE_EXEC_RE`, `_INVEST_RE`,
  `LOOPTRACK_LOOP_RUNAWAY_ALLOW` and `LOOPTRACK_MCP_SERVER` were silently
  ignored when written with lookahead and the like. The hook shows the variable
  name and the error as a message and carries on without it (the default words
  and exemptions still apply; `LOOPTRACK_MCP_SERVER` matches nothing and is
  reported on MCP tool calls only). The guides say these are RE2.
- CLI: `looptrack issue init` no longer adds a redundant `.gitignore`
  line. When `.claude/.looptrack-freshness/` is already ignored by a
  non-negated rule in a `.gitignore` inside the working tree, init leaves the
  top-level `.gitignore` alone (rules only in `.git/info/exclude` or a global
  excludes file do not count, since other clones do not share them).
- The English refusal of `self-update` in the app's CLI names a heading that
  exists: "Update" in the desktop guide.

### Docs

- **New "Token reports" guide.** What is recorded, when it is sent and what is
  never sent, how to turn it off, attribution and recovering unattributed usage,
  report requests, building the PDF by hand, the ledger, and the settings. The
  README links to it.
- The "Updating" guide covers the new-version notices and the one-click
  update of the desktop app.
- README and guide introductions describe Looptrack as external memory for
  AI coding agents that makes loop engineering possible, and the README's
  description of the web UI matches the current screens.

### Moving from 1.0.0-rc.1 / rc.2

- This version adds migrations `0005` and `0006`, which the app applies to its
  database. Once it has done so, do not put rc.1 or rc.2 back on that
  database: they predate the check for newer migrations and would run on data
  in the newer shape. Restore the backup taken before the update instead.
- After updating, run `looptrack issue init` again in each project so that
  Claude Code projects get the new `issue-session-bind` hook
  (`--no-session-bind` leaves it out).

---

1.0.0 のリリース候補の 3 つ目で、下の変更は `v1.0.0-rc.2` からの差分です。デスクトップ版は新しい版を知らせ、macOS と Linux ではワンクリックで更新できるようになりました。DB を移行する前に控えを取り、Linux ではアプリの一覧にも載ります。古い版に戻す前に、最後の「1.0.0-rc.1 / rc.2 から上げるとき」を読んでください。

### 追加

- **アプリが新しい版を知らせます。** 起動したときと 24 時間ごとに、GitHub のリリースの一覧を確かめます。知らせるのは `SHA256SUMS` の署名が正しく、しかもそのリリースに自分の OS と CPU 向けのファイルがある版に限ります。どの種類の版を追うかは動かしている版に合わせます。rc なら rc も知らせます。安定版なら安定版しか知らせません。オフラインなどで確認に失敗したときは、前のお知らせを残します。お知らせはトレイのメニューの先頭と Web UI の帯に出ます。トレイの「新しい版を確認する」を外すと確認しなくなり、`LOOPTRACK_UPDATE_CHECK=off` でも同じです（GitHub に接続しない）。`LOOPTRACK_UPDATE_CHANNEL`（`stable` か `prerelease`）で追うものを選べます。`LOOPTRACK_UPDATE_URL` を使えば、確認先を同じ形の別の `https://` のエンドポイントに向けられます。自分でビルドしたもの（`dev`）は確認しません。
- macOS と Linux: アプリをワンクリックで更新できます。トレイのメニューの先頭にある「新しい版 <version> に更新する」か、Web UI の帯の「更新する」を押すと新しい版をダウンロードします。ダウンロードしたものは署名つきの `SHA256SUMS` で照合します。macOS では `spctl` と `codesign` でも確かめ、識別子と署名のチームが同じであることを求めます。そのうえで前の版を `.prev` の名前で残してアプリを入れ替え、起動し直す流れです。新しい版が起動しなければ前の版を戻します。トレイの「新しい版を自動で入れる」にチェックを入れると、新しい版が見つかったときに同じことを自分でやります（既定では無効）。アプリの置き場所に書き込めない環境と Windows では、リリースのページから新しい版をダウンロードしてください。macOS では検証済みの dmg を開いてくれます。
- DB を移行する前に控えを取ります。新しい版がローカルの SQLite のデータベースにある既存のデータを移行する前に、アプリは `looptrack.db` をデータフォルダの `backups` フォルダへ写します（`looptrack.db.<UTC time>`）。控えは新しいほうから 2 つを残します。写せなかったときは移行も起動もしません。
- Linux: アプリの一覧に載ります。AppImage は起動したときに `~/.local/share/applications/looptrack.desktop` とそのアイコンを置きます。ランチャーやアクティビティの検索から起動できるのは、このためです。AppImage を別の場所へ動かすと項目も追いかけます。トレイの「アプリ一覧に登録する」を外すと、項目を消してその後も置きません。
- CLI: `-` で標準入力から本文を読みます。標準入力から本文を読むようになったのは `looptrack issue comment <ID> -` と `issue new --body -`、それに `issue status`・`issue close`・`issue next` の `--comment -` です。`looptrack handoff append` が前からしていたのと同じです。空の入力は何も送らずに拒否します。これまでは `-` という文字そのものが本文として保存されていました。
- 雛形の受け入れ条件のまま着手すると注記が返ります。`acceptance.require_on_close` のあるプロジェクトで、「## 受け入れ条件」が雛形のままのイシューを In Progress にしたときの話です（`next` による着手も含む）。このままでは close が拒否される、という注記を返すようになりました。着手そのものは止めません。注記は CLI・REST の応答（`acceptance_notice`）・MCP の `set_status` と `next`・Web UI に出ます。
- Claude Code: 自分の MCP の着手と、ほかの会話の着手を見分けます。新しい core の hook `looptrack hook issue-session-bind`（`mcp__.*` の PreToolUse）が、looptrack の MCP のツールが動く直前に、ツール呼び出しの ID と会話のセッション ID をアプリに渡します。同じ MCP の接続を通っていても MCP の `next` と一覧はほかの会話による着手を自分の着手と区別できるようになりました。1.5 秒で打ち切ります。どんな失敗でも呼び出しは通します。`looptrack issue init --no-session-bind` ならこの hook を入れません。トークンの集計の hook が MCP の呼び出しのスナップショットを送ると、アプリはその着手を会話に結び付けます（移行 `0006_issue_event_sessions`）。これで CLI でも 2 つを見分けられます。ほかのエージェントには影響しません。
- AI エージェントの hook: `LOOPTRACK_LOOP_HOOK_LOG=1` で判定を記録します。core の hook を含むどの判定も、JSONL の 1 行として `<state dir>/.looptrack-freshness/hook-log.jsonl` に追記します。残すのは時刻・hook・イベント・決定・セッションと、理由の種類を表す語。コマンド・プロンプト・理由の文面・パスは決して残しません。1 MiB でローテーションします。既定は無効です。

### 変更

- **デスクトップ版のリリースの添付物は、名前が変わりません。** この版から GitHub Releases のサーバのバイナリは書庫になりましたが、デスクトップ版のファイルの名前はこれまでどおり。`SHA256SUMS` にも引き続き載っています。
- 検証の記録は記録した利用者の言語で書きます。`verify`（と MCP の `report_verify`）が残すコメントは、記録した人の言語で書かれます。言語の選び方はその利用者に見せるほかのものと同じです。既に保存された記録は変わりません。英語では MCP 経由で報告された結果の印が、どこでも「self-reported via MCP」になりました。
- loop kit: `pre-tool-subagent-bound` がサブエージェントに識別子の照合も求めます。サブエージェントの指示文に足す注意に 1 つ加わりました。中の識別子（変数名や関数名・コミットの SHA・行番号・ファイルのパス）はどれも使う前に `git show` / `git grep` で実物と照合し、食い違いは 1 行で報告すること、です。自動では何も足されないエージェントのために、`background-process.md` にも同じ一文を載せています。
- loop kit: rules に作業規律が増えました。`working-discipline.md` に加わった規律は次のとおりです。共有の部品の両側を数えること・方法を変えて確かめ直すこと・集計の緑が何を示し何を示さないか・「X は起きない」テストの対照・ガードが取りこぼす形を探ること。変更が記録する golden を回すこと、rebase の直後にビルドと型の検査を回すこと、rules と状態をサブエージェントへ降ろすこと（指示文に写す定型つき）も入っています。

### 修正

- **新しい版が移行したデータベースでは、古いアプリは動きません。** デスクトップ版は自分の知らない移行が適用されたデータベースを拒否するようになりました。これまでは新しい形のデータをそのまま使っていました。戻すには、新しい版が移行する前に取った控えからデータベースを戻してください。
- AI エージェントの導入が既に入っている `looptrack` を入れ替えなくなりました。アプリの CLI のリンクも残ります。`~/.local/bin/looptrack`（Windows では `%LOCALAPPDATA%\Programs\looptrack\looptrack.exe`）があれば、MCP の `setup` が返すコマンドはそれをダウンロードも入れ替えもしません。それで `init` を実行するだけです。アプリがそこに置くリンク（Windows ではアプリの CLI のコピー）には触りません。古い版を配るサーバがそれを古い版に戻すこともできません。手元のほうが古いときは、次の `setup` が `self-update` を勧めます。1.0.0-rc.5 ではサーバが配るものと違うファイルについてこの扱いが変わりました。
- Codex: MCP の `setup` が環境変数を前に付けます。Codex は、`init` が `.codex/config.toml` に書いた変数を再起動の後でしか読みません。そこで Copilot と同じく、返すコマンド（トークンの確認を含む）に `LOOPTRACK_API_URL` と `LOOPTRACK_PROJECT` を付けるようにしました。
- トークンの集計: イベントを記録する操作は、どれも集計に入ります。MCP の `next`（イシューに着手したとき）・`report_verify`・`assign_issue` と、担当が変わったときの CLI の `issue assign` にもトークンを付けるようにしました。これらが帰属なしとして出ることはもうありません。送れずに後で送り直したスナップショットは、付けられる期間を過ぎていても元の操作に付きます（移行 `0005_usage_snapshots_attempted_at`）。未送信のスナップショットはサーバとプロジェクトごとに保ち、取ったプロジェクトにだけ送り直す仕組みです。その情報を持たない古いものは送り直さずに 7 日で捨てます。送信の失敗も黙らなくなりました。セッションの開始の要約が最後の失敗と、送信を待つスナップショットの数を知らせます。
- AI エージェントの hook が包まれたコマンドの中まで見ます。イシューの鮮度ガードと引き継ぎの完了の記録は、`git commit` / `push` / `merge` と `looptrack issue …` の呼び出しと完了（`close`・`status Done`）を見分けます。これらを次の形でも見分けるようになりました。`bash -c` / `sh -c` / `eval` で包んだもの・`sudo`・`env`・`nohup`・`xargs` のような前置の語の後ろにあるもの・`function` の中にあるもの・行の継続で分けたものです。入れ子のシェルと前置の語は git ガードや秘密のガードと同じやり方でほどきます。別の作業ツリーで引き継ぎのファイルだけをコミットした場合も、正しく見分けます。
- loop kit の暴走プロセスのガード: 引用符の無い `ps` の行を待ちループとして判定します。`ps` はコマンド行から引用符を落とします（`/bin/bash -c while true; do sleep 1; done`）。そのせいで、上限の無い待ちループ向けの短い閾値をすり抜けていました。
- loop kit のタスクモードの hook: サブエージェントの報告でモードが切り替わらなくなりました。Claude Code はサブエージェントの最終報告を `<agent-message …>` で包んで UserPromptSubmit に通します。その中の語で調査モードと実行モードが切り替わることはもうありません。その中のイシュー ID も鮮度ガードにとって利用者が触れたものには数えません。
- AI エージェントの hook: Go（RE2）が読めない正規表現を知らせます。`LOOPTRACK_LOOP_TASK_MODE_EXEC_RE`・`_INVEST_RE`・`LOOPTRACK_LOOP_RUNAWAY_ALLOW`・`LOOPTRACK_MCP_SERVER` は先読みなどを使って書くと黙って無視されていました。いまは hook が変数名とエラーをメッセージとして示し、その値を使わずに続けます。既定の語と除外は引き続き効きます。`LOOPTRACK_MCP_SERVER` は何にも一致せず、知らせるのは MCP のツールの呼び出しのときだけです。ガイドにも、これらが RE2 だと書きました。
- CLI: `looptrack issue init` が余計な `.gitignore` の行を足さなくなりました。作業ツリーの中の `.gitignore` にある否定でない規則で `.claude/.looptrack-freshness/` が既に無視されていれば、init は最上位の `.gitignore` に手を付けません。`.git/info/exclude` やグローバルの除外ファイルにしか無い規則は数えません。ほかのクローンとは共有されないからです。
- アプリの CLI での `self-update` の英語の拒否が、実在する見出しを指します。指す先はデスクトップのガイドの「Update」です。

### 文書

- **新しいガイド「トークンレポート」。** 何を記録するか・いつ送るか・何を決して送らないかを書きました。止め方・帰属と帰属なしの使用量の取り戻し方・レポートの依頼・PDF を手で作る方法・台帳・設定も説明しています。README からリンクしました。
- 「更新」のガイドで、新しい版のお知らせとデスクトップ版のワンクリックの更新を説明します。
- README とガイドの導入で、Looptrack をループエンジニアリングを可能にする AI のコーディングエージェントの外部記憶として説明するようにしました。README の Web UI の説明も、いまの画面に合わせています。

### 1.0.0-rc.1 / rc.2 から上げるとき

- この版で移行 `0005` と `0006` が入り、アプリが自分のデータベースに適用します。適用した後のデータベースに rc.1 や rc.2 を戻さないでください。どちらも新しい移行を確かめる仕組みより前の版なので、新しい形のデータの上で動いてしまいます。代わりに更新の前に取った控えを戻します。
- 更新した後は各プロジェクトで `looptrack issue init` をもう一度実行してください。Claude Code のプロジェクトに、新しい `issue-session-bind` の hook が入ります（`--no-session-bind` なら入れない）。

## [1.0.0-rc.2] - 2026-09-25

Second release candidate for 1.0.0, relative to `v1.0.0-rc.1`. The tray menu
opens with a left-click on every OS and shows the version, projects can be
renamed, archived and restored, and the desktop guide explains how to start
without the CLI.

### Added

- **Tray menu: left-click for the menu on every OS, a Settings item, and the
  version.** The tray icon shows the menu on a left-click on Windows too
  (left-click used to open the app there, and the menu needed a
  right-click); a new Settings item opens the account settings page
  (`/account`) in the browser; and an always-visible "Version {version}" item
  shows the running build's full version string (including any `-rc.N`), so a
  release-candidate build can be told apart from the final one without
  hovering over the icon or opening a terminal.
- Rename, archive and restore projects. `/admin/projects` gains "Display
  name and archiving" for each project: change the display name (the slug, the
  prefix and issued IDs stay as they are), or archive the project after typing
  its slug to confirm. Archiving is a soft delete: the project leaves every
  listing (hub, REST, MCP, CLI) and new issues, updates and comments are
  refused on every path, while its issues, comments and history are kept.
  "Archived projects" at the bottom of the page restores it. Migration
  `0004_projects_archived` adds `projects.archived_at`.
- AI agents can create a project over MCP (`create_project`). The tool
  creates a project and adds the caller as its admin in one transaction,
  through the same code path as the admin page (`POST /admin/projects`). When
  `setup` cannot find the project, its error tells an administrator that
  `create_project` can create it, after confirming the slug, prefix and width
  with the user first, since the prefix and width cannot be changed later.
- Loop kit: `pre-tool-subagent-model` hook. Stops a Claude Code subagent
  launch (`Task`/`Agent`) with `deny` when no `model` is given, and shows how
  to pick one by difficulty (haiku / sonnet / opus). Skips `subagent_type:
  fork`, a type whose definition file already sets `model:`, and names listed
  in `LOOPTRACK_LOOP_SUBAGENT_MODEL_ALLOW`.

### Changed

- **The remaining Japanese-only messages are in English too.** They follow
  the language of the connection (MCP) or of the terminal (CLI,
  `LOOPTRACK_LANG`), like the rest of Looptrack: the desktop app's warnings and
  notices; the MCP prompts (`loop`, `review`, `setup`) and their errors; the
  messages about assignment, membership and usage-sending settings, and the
  `report_verify` guidance; errors and warnings about credentials, keys,
  passwords and the local server; errors from importing and from reading
  Markdown and JSON; the loop section `looptrack issue init` writes into
  `AGENTS.md`; and the hooks' input/output errors, the `verify` command runner
  and the Copilot usage hint. Words that are matched as input (such as the
  `## コメント` heading and the answer `はい`) are unchanged.

### Fixed

- **Loop kit, git guard: an unquoted Windows absolute path to `git.exe` is
  recognised.** `pre-tool-git-guard` reads the command both with POSIX
  escaping and with Windows rules (a backslash is not an escape), so
  `C:\tools\git.exe add -A` is judged like `git add -A` instead of slipping
  through. Git Bash behaves exactly as before. A path containing a space
  still has to be quoted to be recognised.
- Loop kit, secrets guard: a glob whose name is visible is confirmed.
  `pre-tool-secrets-guard` asks before a command that reads or copies
  `.env*` or `id_rsa*` (what remains after dropping the trailing glob names a
  secret). Listing-only commands such as `ls` are not affected, and globs that
  hide the name (`*`, `.e*`) are still not caught.
- Loop kit, secrets guard: an apostrophe in a trailing comment no longer
  breaks the template exemption. `cp .env.example .env  # don't …` was taken
  for an unterminated quote and confirmed; a `#` comment outside quotes is
  skipped.

### Docs

- **Desktop guide: "Get started without the CLI".** What to fill in on the
  first-run setup form, and how to connect an AI agent purely by chat from the
  tray's connection settings.
- New "Updating" guide. It covers what is automatic and what is manual when
  updating the desktop app.

---

1.0.0 のリリース候補の 2 つ目で、下の変更は `v1.0.0-rc.1` からの差分です。トレイのメニューはどの OS でも左クリックで開き、版も見えるようになりました。プロジェクトの名前の変更・アーカイブ・復元ができます。デスクトップ版のガイドには CLI なしで始める方法を足しました。

### 追加

- **トレイのメニュー: どの OS でも左クリックでメニュー・「設定」の項目・版の表示。** トレイのアイコンは Windows でも左クリックでメニューを出すようになりました。これまで Windows では左クリックでアプリが開き、メニューには右クリックが要りました。新しい 設定 の項目はアカウントの設定のページ（`/account`）をブラウザで開きます。いつも見えている「バージョン {version}」の項目は、動いているビルドの版の文字列を省かずに示します（`-rc.N` があればそれも）。アイコンにカーソルを合わせたり端末を開いたりしなくても、リリース候補のビルドと正式版を見分けられます。
- プロジェクトの名前の変更・アーカイブ・復元。`/admin/projects` の各プロジェクトに「表示名とアーカイブ」が加わりました。表示名を変えるか（slug・プレフィックス・発番済みの ID はそのまま）、slug を打ち込んで確かめたうえでプロジェクトをアーカイブできます。アーカイブは論理削除です。プロジェクトはハブ・REST・MCP・CLI のどの一覧からも消え、新しいイシュー・更新・コメントはどの経路でも拒否されます。イシュー・コメント・履歴は残ります。ページの下の「アーカイブしたプロジェクト」から復元できます。移行 `0004_projects_archived` が `projects.archived_at` を足します。
- AI エージェントが MCP でプロジェクトを作れます（`create_project`）。このツールはプロジェクトを作って呼び出した人をその管理者に加えるまでを、1 つのトランザクションで行います。通る道は管理ページ（`POST /admin/projects`）と同じです。`setup` がプロジェクトを見つけられないときは、エラーが管理者に `create_project` で作れることを伝えます。プレフィックスと桁数は後から変えられないので、作る前に slug・プレフィックス・桁数を利用者に確かめるよう添えています。
- loop kit: `pre-tool-subagent-model` hook。`model` を指定せずに Claude Code のサブエージェント（`Task`/`Agent`）を起動すると `deny` で止め、難しさに応じた選び方（haiku / sonnet / opus）を示します。止めないのは `subagent_type: fork`・定義ファイルが既に `model:` を決めている型・`LOOPTRACK_LOOP_SUBAGENT_MODEL_ALLOW` に挙げた名前の 3 つです。

### 変更

- **日本語だけだった残りのメッセージにも、英語が付きました。** ほかの Looptrack と同じく、接続（MCP）か端末（CLI・`LOOPTRACK_LANG`）の言語に従います。対象は次のとおりです。デスクトップ版の警告とお知らせ。MCP のプロンプト（`loop`・`review`・`setup`）とそのエラー。担当・メンバー・使用量の送信の設定についてのメッセージと、`report_verify` の案内。資格情報・鍵・パスワード・ローカルのサーバについてのエラーと警告。インポートと、Markdown・JSON の読み込みのエラー。`looptrack issue init` が `AGENTS.md` に書く loop の節。それに hook の入出力のエラー・`verify` のコマンドの実行部・Copilot の使用量のヒント。入力として照合される語（`## コメント` の見出しや、答えの `はい` など）は変えていません。

### 修正

- **loop kit の git ガード: 引用符の無い Windows の絶対パスの `git.exe` を認識します。** `pre-tool-git-guard` はコマンドを POSIX のエスケープと Windows の規則（バックスラッシュはエスケープではない）の両方で読むようになりました。そのため `C:\tools\git.exe add -A` はすり抜けずに `git add -A` と同じように判定されます。Git Bash での動きは前とまったく同じ。空白を含むパスはこれまでどおり引用符で囲まないと認識されません。
- loop kit の秘密のガード: 名前が見えているグロブを確認します。`pre-tool-secrets-guard` は `.env*` や `id_rsa*` を読む・写すコマンドの前に尋ねるようになりました。末尾のグロブを落とした残りが秘密を名乗っているからです。`ls` のような一覧だけのコマンドには影響しません。名前を伏せるグロブ（`*`・`.e*`）はこれまでどおり捕まえません。
- loop kit の秘密のガード: 行末のコメントのアポストロフィで、雛形の例外が壊れなくなりました。`cp .env.example .env  # don't …` は閉じていない引用符と取り違えられて確認になっていました。いまは引用符の外の `#` のコメントを飛ばします。

### 文書

- **デスクトップ版のガイド: 「CLI なしで利用を始める」。** 初回の設定のフォームに何を入れるか。それと、トレイの接続の設定からチャットだけで AI エージェントをつなぐ方法。
- 新しいガイド「更新」。デスクトップ版を更新するとき、何が自動で何が手作業かを説明します。

[Unreleased]: https://github.com/howashoji/looptrack/compare/v2.0.3...HEAD
[2.0.3]: https://github.com/howashoji/looptrack/compare/v2.0.2...v2.0.3
[2.0.2]: https://github.com/howashoji/looptrack/compare/v2.0.1...v2.0.2
[2.0.1]: https://github.com/howashoji/looptrack/compare/v2.0.0...v2.0.1
[2.0.0]: https://github.com/howashoji/looptrack/compare/v2.0.0-rc.9...v2.0.0
[2.0.0-rc.9]: https://github.com/howashoji/looptrack/compare/v2.0.0-rc.8...v2.0.0-rc.9
[2.0.0-rc.8]: https://github.com/howashoji/looptrack/compare/v2.0.0-rc.7...v2.0.0-rc.8
[2.0.0-rc.7]: https://github.com/howashoji/looptrack/compare/v2.0.0-rc.6...v2.0.0-rc.7
[2.0.0-rc.6]: https://github.com/howashoji/looptrack/compare/v2.0.0-rc.5...v2.0.0-rc.6
[2.0.0-rc.5]: https://github.com/howashoji/looptrack/compare/v2.0.0-rc.4...v2.0.0-rc.5
[2.0.0-rc.4]: https://github.com/howashoji/looptrack/compare/v2.0.0-rc.3...v2.0.0-rc.4
[2.0.0-rc.3]: https://github.com/howashoji/looptrack/compare/v2.0.0-rc.2...v2.0.0-rc.3
[2.0.0-rc.2]: https://github.com/howashoji/looptrack/compare/v2.0.0-rc.1...v2.0.0-rc.2
[2.0.0-rc.1]: https://github.com/howashoji/looptrack/releases/tag/v2.0.0-rc.1
[1.9.1]: https://github.com/howashoji/looptrack/releases/tag/v1.9.1
[1.9.0]: https://github.com/howashoji/looptrack/releases/tag/v1.9.0
[1.8.0]: https://github.com/howashoji/looptrack/releases/tag/v1.8.0
[1.7.0]: https://github.com/howashoji/looptrack/releases/tag/v1.7.0
[1.6.2]: https://github.com/howashoji/looptrack/releases/tag/v1.6.2
[1.6.1]: https://github.com/howashoji/looptrack/releases/tag/v1.6.1
[1.6.0]: https://github.com/howashoji/looptrack/releases/tag/v1.6.0
[1.5.1]: https://github.com/howashoji/looptrack/releases/tag/v1.5.1
[1.5.0]: https://github.com/howashoji/looptrack/releases/tag/v1.5.0
[1.4.0]: https://github.com/howashoji/looptrack/releases/tag/v1.4.0
[1.3.0]: https://github.com/howashoji/looptrack/releases/tag/v1.3.0
[1.3.0-rc.1]: https://github.com/howashoji/looptrack/releases/tag/v1.3.0-rc.1
[1.2.0]: https://github.com/howashoji/looptrack/releases/tag/v1.2.0
[1.2.0-rc.1]: https://github.com/howashoji/looptrack/releases/tag/v1.2.0-rc.1
[1.1.0]: https://github.com/howashoji/looptrack/releases/tag/v1.1.0
[1.1.0-rc.1]: https://github.com/howashoji/looptrack/releases/tag/v1.1.0-rc.1
[1.0.2]: https://github.com/howashoji/looptrack/releases/tag/v1.0.2
[1.0.1]: https://github.com/howashoji/looptrack/releases/tag/v1.0.1
[1.0.1-rc.1]: https://github.com/howashoji/looptrack/releases/tag/v1.0.1-rc.1
[1.0.0]: https://github.com/howashoji/looptrack/releases/tag/v1.0.0
[1.0.0-rc.5]: https://github.com/howashoji/looptrack/releases/tag/v1.0.0-rc.5
[1.0.0-rc.4]: https://github.com/howashoji/looptrack/releases/tag/v1.0.0-rc.4
[1.0.0-rc.3]: https://github.com/howashoji/looptrack/releases/tag/v1.0.0-rc.3
[1.0.0-rc.2]: https://github.com/howashoji/looptrack/releases/tag/v1.0.0-rc.2
