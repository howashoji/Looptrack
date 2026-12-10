# Changelog: Looptrack server

This file records the changes that matter to people who run a Looptrack server,
administer one, or connect to one with the CLI and AI agents. Changes to the
desktop app are in [CHANGELOG-desktop.md](CHANGELOG-desktop.md). Both editions
share one version number and one tag, and a change that affects both is written
in both files.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

---

このファイルは Looptrack のサーバ版の変更履歴です。サーバを動かす人・管理する人と、CLI や AI エージェントでサーバにつなぐ人に関係する変更をここに記録しています。デスクトップ版の変更の置き場は [CHANGELOG-desktop.md](CHANGELOG-desktop.md) です。2 つの版は版番号とタグを共有するので、両方に効く変更は両方のファイルに書きます。

形式は [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) に基づき、版の付け方は [Semantic Versioning](https://semver.org/spec/v2.0.0.html) に従います。

## [Unreleased]

Nothing yet.

## [2.0.6] - 2026-12-10

2.0.6 stops the change-scope hook from blocking an agent in a worktree because of another issue in progress that waits for approval. It becomes the Latest release on GitHub Releases and takes the `latest` tag on GHCR. No migrations were added after 2.0.5, so upgrading from 2.0.5 needs no extra steps. The fix is in the CLI's hook: update the CLI with `looptrack self-update`, and run `looptrack issue init` again in each workspace to get the updated working-discipline rules.

### Fixed

- The hook `pre-tool-scope-guard` no longer stops an agent in a worktree because a different issue in progress waits for approval. With two or more issues in progress, the change scope and the pending approval are judged only by the issues whose ID appears in the branch name of the worktree that holds the file (e.g. `fix/ABC-0123-...`). If the branch name narrows nothing, the edit is stopped when all of them wait for approval and confirmed when only some do. Before, a subagent, whose hook carries its parent's session ID, was stopped by the approval of any issue its parent had in progress. The fix is in the CLI; run `looptrack issue init` again to get the updated working-discipline rules.

---

2.0.6 では着手中の別のイシューの承認待ちで変更範囲の hook が worktree の担当を止める不具合を直しました。GitHub Releases の Latest と GHCR の `latest` はこの版になります。マイグレーションは 2.0.5 から増えていません。2.0.5 から上げるときに追加の手順は要りません。直したのは CLI の hook です。CLI を `looptrack self-update` で上げ、各作業場所で `looptrack issue init` をやり直すと作業規律の rules の追記も入ります。

### 修正

- hook `pre-tool-scope-guard` が着手中の別のイシューの承認待ちで worktree の担当を止めないようにしました。着手中が 2 件以上なら、編集するファイルの作業ツリーのブランチ名に ID があるイシューだけで変更範囲と承認待ちを判定します（例 `fix/ABC-0123-…`）。ブランチ名で絞れないときは全件が承認待ちなら止め、一部だけなら確認します。これまではサブエージェントの hook が親のセッション ID を持つので、親が着手中のどれか 1 件が承認待ちなら止めていました。直したのは CLI です。作業規律の rules の追記は `looptrack issue init` をやり直すと入ります。

## [2.0.5] - 2026-12-10

2.0.5 stops old timeline requests from piling up as unacknowledged items in every new session. It becomes the Latest release on GitHub Releases and takes the `latest` tag on GHCR. No migrations were added after 2.0.4, so upgrading from 2.0.4 needs no extra steps. The fix is on the server: a request stored before this release expires 7 days after its latest version once the server runs 2.0.5, and the CLI needs no update for it.

### Fixed

- A timeline request no longer stays in force forever. A request posted without an expiry now expires 7 days after it is posted, whichever way it is posted (REST, MCP or the CLI). A request with an attached issue (`--issue`) stops applying once that issue is Done or Canceled, and leaves the unacknowledged items, the summary count and the turn-end check. A request saved earlier without an expiry is treated as expiring 7 days after its latest version; the stored rows are not rewritten. Before, a request sent to the project or to the others came back as unacknowledged in every new session and kept the turn from ending. Holds, notes and updates keep their expiry rules.

---

2.0.5 では古いタイムラインの依頼が新しいセッションのたびに未了解として溜まる不具合を直しました。GitHub Releases の Latest と GHCR の `latest` はこの版になります。マイグレーションは 2.0.4 から増えていません。2.0.4 から上げるときに追加の手順は要りません。直したのはサーバの側です。サーバを 2.0.5 にすると、この版より前に保存した依頼も最新の版の時刻から 7 日で切れます。CLI を上げなくても効きます。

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

2.0.0 is a stable release. Nothing changed after `v2.0.0-rc.9`, and no
migrations were added after it. If you upgrade from `v1.9.1`, read the
sections of the release candidates below, from 2.0.0-rc.1 to 2.0.0-rc.9, and
start with "Moving from 1.x to 2.0" in the server update guide. Five
migrations come with 2.0.0: 0021, 0022, 0023, 0025 and 0026. On MySQL, an app
user with the minimum grants needs new grants for 0021, 0023 and 0025.
Unlike the release candidates, 2.0.0 becomes the Latest release on GitHub
Releases and takes the `latest` tag on GHCR, so the one-line installer
installs it. A project that is already set up gets the hooks of 2.0.0 when
`looptrack issue init` is run again with this version.

---

2.0.0 は正式版です。`v2.0.0-rc.9` の後に変えたものは無く、マイグレーションも増えていません。`v1.9.1` から上げるときは下の 2.0.0-rc.1〜2.0.0-rc.9 の節を読んでください。最初に読むのはサーバの更新ガイドの「1.x から 2.0 への更新」です。2.0.0 で入るマイグレーションは 0021・0022・0023・0025・0026 の 5 本です。MySQL のアプリ用の利用者を最小権限にしているときは 0021・0023・0025 の権限を足します。候補版と違って 2.0.0 は GitHub Releases の Latest になり、GHCR の `latest` タグも付きます。1 行のインストーラが入れるのもこの版です。この版で `looptrack issue init` を流し直すと、導入済みのプロジェクトにも 2.0.0 の hook が配線されます。

## [2.0.0-rc.9] - 2026-12-06

Ninth release candidate for 2.0.0, relative to `v2.0.0-rc.8`. It is published
as a pre-release, so `v1.9.1` stays the Latest release on GitHub Releases and keeps the `latest`
tag on GHCR. There is no new migration.
A project that is already set up gets this change by replacing the `looptrack` binary with this version. There is no need to run `looptrack issue init` again.

### Changed

- In Claude Code, the hook `session-start-rules` no longer injects the sections of rules that Claude Code already reads in full at startup. Claude Code loads the markdown under `<root>/.claude/rules/` when a session starts, and the loop kit places its rules in `.claude/rules/looptrack-loop/`. The hook added the same sections a second time, about 39,000 bytes per session start. A Claude Code session now gets 0 bytes from this hook there. The hook still injects for Codex and Copilot, for rules embedded in the binary when a project has none, for a `LOOPTRACK_LOOP_RULES_DIR` outside `.claude/rules/`, for a rules file with `paths:` in its frontmatter, and for wiring without `--agent`. The short points for every turn (`user-prompt-rules`) still go in for every agent. The self-check of `looptrack issue init` no longer expects the injection for Claude Code.
  A project that is already set up gets this by replacing the `looptrack` binary. There is no need to run `looptrack issue init` again. Running it again only updates one note line in each of three placed rules.

---

2.0.0 の 9 つ目のリリース候補で `v2.0.0-rc.8` からの差分です。プレリリースとして公開するので、GitHub Releases の Latest は `v1.9.1` のままです。新しいマイグレーションはありません。hook はバイナリの `looptrack` が動かすので、導入済みのプロジェクトはこの版の `looptrack` に置き換えれば効きます。`looptrack issue init` を流し直す必要はありません。

### 変更

- Claude Code では、hook `session-start-rules` が Claude Code の読む rules の節を注入しなくなりました。Claude Code はセッションの開始時に `<ルート>/.claude/rules/` の下の Markdown を全文読み込みます。loop の kit も rules を `.claude/rules/looptrack-loop/` に置きます。そのため hook は同じ節をもう一度入れていて、その量はセッションの開始ごとに約 39,000 バイトでした。この置き場では Claude Code にこの hook から入る文は 0 バイトです。Codex と Copilot にはこれまでどおり注入します。導入先に rules が無く実行ファイルに埋め込んだ rules を使うときは Claude Code にも注入します。`LOOPTRACK_LOOP_RULES_DIR` が `.claude/rules/` の外を指すときと `--agent` の無い配線も同じです。frontmatter に `paths:` のある rules の節も入れます。毎ターンの短い要点（`user-prompt-rules`）はどの AI にも入れます。`looptrack issue init` の自己診断も Claude Code では注入を求めません。
  導入済みのプロジェクトは `looptrack` を置き換えれば効きます。`looptrack issue init` を流し直す必要はありません。流し直すと、置いた rules のうち 3 本で注記の行が 1 行ずつ新しくなります。

## [2.0.0-rc.8] - 2026-12-06

Eighth release candidate for 2.0.0, relative to `v2.0.0-rc.7`. It is published
as a pre-release, so `v1.9.1` stays the Latest release on GitHub Releases and keeps the `latest`
tag on GHCR. There is no new migration.
A project that is already set up gets the fix by replacing the `looptrack` binary with this version. There is no need to run `looptrack issue init` again.

### Fixed

- The hook `post-ask-decision-answer` now reads a decision request's mark only at the start of the question text, as `判断 #<ID>:` or `Decision #<ID>:`. Before, it also picked up a mark that only turned up partway through a question, such as a mention of another project's request. It sent the answer to that number and told the agent to have your user answer from the web inbox, although there was nothing to answer. A question that does not start with the mark now sends nothing and prints nothing.

---

2.0.0 の 8 つ目のリリース候補で `v2.0.0-rc.7` からの差分です。プレリリースとして公開するので、GitHub Releases の Latest は `v1.9.1` のままです。新しいマイグレーションはありません。hook はバイナリの `looptrack` が動かすので、導入済みのプロジェクトはこの版の `looptrack` に置き換えれば直ります。`looptrack issue init` を流し直す必要はありません。

### 修正

- hook `post-ask-decision-answer` が判断の依頼の印を読むのは、問いの文の先頭の `判断 #<ID>:` か `Decision #<ID>:` だけになりました。これまでは文の途中に出てくる印も拾っていました。別のプロジェクトの依頼に触れただけの問いでもその番号へ答えを送り、答える必要の無い依頼を Web の受信箱から答えてもらうよう案内していました。先頭に印の無い問いでは何も送らず何も出しません。

## [2.0.0-rc.7] - 2026-12-06

Seventh release candidate for 2.0.0, relative to `v2.0.0-rc.6`. It is published
as a pre-release, so `v1.9.1` stays the Latest release on GitHub Releases and keeps the `latest`
tag on GHCR. There is no new migration.
A project that is already set up gets the moved hook when `looptrack issue init` is run again with this version.

### Fixed

- A Claude Code project without the loop kit can now have a decision request answered in the prompt. The hook `post-ask-decision-answer`, which records the answer chosen with `AskUserQuestion`, has moved from the loop kit to core, so `looptrack issue init` wires it whether or not the loop kit is installed. Before, a project that declined the loop kit never got the hook, and the request stayed waiting after your user answered. Running `looptrack issue init` again on a project that already has the hook keeps it as a single entry, and `--remove-loop` leaves it in place. Codex and Copilot are still not wired.
- `looptrack decision ask` now checks whether the workspace has that hook wired in `.claude/settings.json` or `.claude/settings.local.json`. When it does not, the steps for the question tool are replaced with guidance to have your user answer from the web inbox. When the server already returns its own inbox guidance, that text is shown as it is.

---

2.0.0 の 7 つ目のリリース候補で `v2.0.0-rc.6` からの差分です。プレリリースとして公開するので、GitHub Releases の Latest は `v1.9.1` のままです。新しいマイグレーションはありません。導入済みのプロジェクトでは、この版で `looptrack issue init` を流し直すと移した hook が配線されます。

### 修正

- loop の kit を入れていない Claude Code のプロジェクトでも、判断の依頼にプロンプトで答えられるようになりました。`AskUserQuestion` で選んだ答えを記録する hook `post-ask-decision-answer` を loop の kit から core に移し、`looptrack issue init` が loop の有無に関わらず配線します。これまでは loop を入れなかったプロジェクトに hook が配線されず、利用者が答えても依頼は待ったままでした。既に配線のあるプロジェクトで `looptrack issue init` をやり直しても配線は 1 本のままで、`--remove-loop` でも外れません。Codex と Copilot にはこれまでどおり配線しません。
- `looptrack decision ask` は作業場所の `.claude/settings.json` か `.claude/settings.local.json` にこの hook の配線があるかを確かめます。配線が無ければ、質問のツールの手順の代わりに Web の受信箱から答えてもらう案内を出します。サーバが受信箱の案内を返したときは、その文面をそのまま出します。

## [2.0.0-rc.6] - 2026-12-06

Sixth release candidate for 2.0.0, relative to `v2.0.0-rc.5`. It is published
as a pre-release, so `v1.9.1` stays the Latest release on GitHub Releases and keeps the `latest`
tag on GHCR. There is no new migration.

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

2.0.0 の 6 つ目のリリース候補で `v2.0.0-rc.5` からの差分です。プレリリースとして公開するので、GitHub Releases の Latest は `v1.9.1` のままです。新しいマイグレーションはありません。

### 追加

- プロジェクトの一覧の画面（ハブ）のカードの上に、参加しているプロジェクト全体の要約を 4 つの区画で出します。あなたの番・進行中の作業・未解決の bug・最近の動きです。あなたの番はプロジェクトごとの判断待ち・レビュー待ち・未応答のフィードバックの件数で、カードと同じ数え方です。進行中の作業には In Progress のイシューと、作業中か返答待ちのセッションが並びます。進行中の作業と未解決の bug は 8 行までで残りは件数だけを出し、最近の動きは新しい 8 件を出します。要約は 20 秒ごとに読み直し、読めなかったプロジェクトは名前を挙げて残りを出します。同じ中身は `GET /api/v1/overview` で取れます。プロジェクトのカードも同じ扱いにしました。読めなかったプロジェクトはカードから外して名前を挙げ、残りのカードを出します（これまでは一覧全体が出ませんでした）。

- 参加しているすべてのプロジェクトの判断の依頼を 1 か所に集めた受信箱 `/decisions` を足しました。プロジェクトの受信箱と同じく自分宛てには回答のフォームが付き、ほかの人宛ては畳んで並びます。`?kind=` で承認か判断に絞れます。答えた後は `/decisions` に戻ります。ハブの「あなたの番」の区画から開けます。

### 変更

- 依存を上げました。github.com/go-sql-driver/mysql v1.11.0・github.com/modelcontextprotocol/go-sdk v1.9.0・modernc.org/sqlite v1.64.0・golang.org/x/crypto v0.59.0・golang.org/x/sys v0.50.0・golang.org/x/term v0.48.0・golang.org/x/text v0.44.0・gopdf v0.38.7 です。

### 修正

- プロジェクトの一覧の画面は、前の取得が終わる前でも 4 秒ごとに次の取得を始めていました。いまはボードと同じく前の取得が終わってから次を予約するので、サーバや回線が遅くても要求が重なりません。

## [2.0.0-rc.5] - 2026-12-05

Fifth release candidate for 2.0.0, relative to `v2.0.0-rc.4`. It is published
as a pre-release, so `v1.9.1` stays the Latest release on GitHub Releases and keeps the `latest`
tag on GHCR. There is no new migration.

### Changed

- Reorganized how the source code is split into packages and files. The client side (the hooks, the CLI and `looptrack issue init`) no longer pulls in the server's internals, and the account lockout check is shared by every sign-in and password entry point. Behavior does not change.

### Fixed

- A decision request made with `decision ask` from a desktop app window that passes only `CLAUDE_CODE_HOST_SESSION_ID` used to tell the AI to ask with AskUserQuestion. The answer was then always refused, because the hook sends the conversation's session ID and that never matches the window ID. The response now says that a prompt answer cannot be recorded for such a request and points to the web inbox instead. The CLI output, the REST `prompt_howto` and the MCP `decision_ask` result give the same guidance.

- For the same requests, the guidance now also says that an answer given in the web inbox does not reach the AI on the next turn, and asks it to check the answer with `looptrack decision show <ID>`. The answer is delivered to the session that made the request, while the hooks and MCP read with the conversation's session ID. Windows that pass only the window ID have only been seen in versions before 2026-09-28, so the delivery is not rewired. The user guide and `docs/server/DESIGN.md` say the same.

- Showing a diff no longer crashes with `slice bounds out of range` when the text contains bytes that are not valid UTF-8, such as a lone 0x85. This hit the diff from `looptrack issue init` and the diff that `looptrack issue push` prints when it runs into a conflict. The lines are now split without changing any byte.

---

2.0.0 の 5 つ目のリリース候補で `v2.0.0-rc.4` からの差分です。プレリリースとして公開するので、GitHub Releases の Latest は `v1.9.1` のままです。新しいマイグレーションはありません。

### 変更

- ソースコードのパッケージとファイルの分け方を整理しました。hook・CLI・`looptrack issue init` のクライアント側はサーバの内部を取り込まなくなり、アカウントの締め出しの判定はサインインとパスワードの入口のすべてで同じ処理を使います。振る舞いは変わりません。

### 修正

- `CLAUDE_CODE_HOST_SESSION_ID` だけが渡るデスクトップ版の窓で `decision ask` を出すと、AskUserQuestion で尋ねる案内が出ていました。hook が送るのは会話のセッション ID で窓の ID とは一致しないので、その答えはいつも拒まれていました。いまはプロンプトの答えを記録できないことを伝え、Web の受信箱から答えてもらう案内を出します。CLI の出力と REST の `prompt_howto` と MCP の `decision_ask` の結果は同じ案内になります。

- 同じ依頼の案内に、Web の受信箱で答えても回答は次のターンの AI に届かないことを足しました。答えは `looptrack decision show <ID>` で確かめるよう伝えます。届け先は依頼を出したセッションで、hook と MCP は会話のセッション ID で引くからです。窓の ID だけが渡る窓は 2026-09-28 より前の版でしか観測されていないので、届けの仕組みは変えていません。利用者ガイドと `docs/server/DESIGN.md` にも同じことを書きました。

- 正しい UTF-8 でないバイト（たとえば単独の 0x85）を含む本文の差分を出すときに `slice bounds out of range` で落ちていた問題を直しました。落ちていたのは `looptrack issue init` の差分と `looptrack issue push` が衝突したときに出す差分です。バイトは 1 つも変えずに行へ分けます。

## [2.0.0-rc.4] - 2026-12-05

Fourth release candidate for 2.0.0, relative to `v2.0.0-rc.3`. It is published
as a pre-release, so `v1.9.1` stays the Latest release on GitHub Releases and keeps the `latest`
tag on GHCR. There is no new migration.

### Changed

- The project tabs and the New issue button now use a color for each feature. The board is blue, the dashboard is teal and the decision inbox is orange, each tab carries a dot in its color, and the tab you are on gets an underline and a light background in that color. New issue is a filled green button. Every text color keeps a contrast ratio of at least 4.5:1 in both the light and the dark theme.
- A prompt answer to a decision request is now recorded only when the question starts with the mark, a colon and the first line of the request's question, as in `Decision #12: Which plan do we take?`. A question that merely mentions the mark, such as one asking whether to withdraw the request, no longer records an answer. Answers from a multiple-choice question are refused, because a decision request takes a single choice. The answer from `decision ask` shows the exact opening to use, and the hook still works against a 2.0.0-rc.3 server.
- The project list no longer reads every waiting decision request each time it refreshes. It counts them with a single query instead, so the count stays the same while the load on the database drops.
- The project summary now returns the same number of items over REST and MCP: 10 by default and at most 100. The limit applies to the lists of issues ready to start, unanswered feedback and requirements ready to close. Over REST the default rose from 5 to 10, a limit of 101 or more is rounded down to 100 instead of falling back to the default, and `limit=0` returns no items. The MCP tool `project_summary` had no upper bound and now stops at 100. The CLI always sends a limit, so its output does not change.

- Updated the documentation.

### Fixed

- The weekly open count on the dashboard no longer shifts for past weeks when an issue was recorded with a clock running ahead of the server.

---

2.0.0 の 4 つ目のリリース候補で `v2.0.0-rc.3` からの差分です。プレリリースとして公開するので、GitHub Releases の Latest は `v1.9.1` のままです。新しいマイグレーションはありません。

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
as a pre-release, so `v1.9.1` stays the Latest release on GitHub Releases and keeps the `latest`
tag on GHCR. Migration 0026 comes with it and needs no new grants.

### Added

- A decision request can now be answered in the prompt. On Claude Code, the agent asks with `AskUserQuestion` and puts the mark `Decision #<ID>` into the question, and the new loop kit hook `post-ask-decision-answer` records the chosen option through the `prompt` route. The server records it only from the session that made the request, only for the answerer in person, and only when the choice matches one of the options exactly. The answer passes the approval stage of the gates in the same way as an answer from the web inbox, which stays as the fallback. The answer from `decision_ask` and `looptrack decision ask` now carries these steps. Codex and Copilot are not wired, so their users answer in the web inbox. The hook sends with the agent's own token, so this stops an agent answering its own request by slip, not on purpose (see §9-12 of `docs/server/DESIGN.md`). Migration 0026 adds `prompt` to the routes allowed in `decision_request_events`.
- The board, the dashboard and the decision inbox of a project now share the same tabs at the top of the page, and the tab for the page you are on is underlined. The Decision inbox tab shows how many requests are waiting for an answer, counted for everyone in the project, and shows nothing when there are none. The Dashboard link on the board's bar and the back link on the dashboard are replaced by these tabs.
- When you open an issue on the board and it has a decision request waiting for an answer, the question and a link to the inbox appear above the details.
- Each project card on the project list now has a Dashboard link next to the link to the board.
- On the project list, a project with decisions waiting, reviews waiting or unanswered feedback now gets a colored frame and a count for each kind, and comes first. Each count links to the inbox, the board or the dashboard. The count of decisions waiting matches the dashboard tile. The project list API returns the same counts as `attention`.
- The dashboard now draws charts. At the top are five number tiles (decisions waiting, reviews waiting, in progress, ready to start, open bugs) and stacked bars of the open issues by status, type and priority. A line chart shows issues opened and closed per week over the last 8 weeks, with the number still open at the end of each week. Each issue in Stage progress gets a progress bar, the wait time and the In Review time become gauges against the 90th percentile of the period, and a bar chart shows the tokens used per day. Every chart carries its numbers as text, the figures are recounted every 10 minutes, and nothing is loaded from outside the server.

---

2.0.0 の 3 つ目のリリース候補で `v2.0.0-rc.2` からの差分です。プレリリースとして公開するので、GitHub Releases の Latest は `v1.9.1` のままです。マイグレーション 0026 が入りますが、権限の追加は要りません。

### 追加

- 判断の依頼にプロンプトで答えられるようになりました。Claude Code では AI が `AskUserQuestion` の問いに印 `判断 #<ID>` を入れて尋ね、選んだ答えをループ kit の新しい hook `post-ask-decision-answer` が経路 `prompt` で記録します。サーバが記録するのは依頼を出したセッションから回答者本人が選択肢のどれかをそのまま選んだときだけです。ゲートの承認の段も Web の受信箱での回答と同じに通ります。受信箱は答えられないときの代わりとして残ります。`decision_ask` と `looptrack decision ask` の応答にこの手順が付きます。Codex と Copilot には配線していないので、受信箱から答えてください。hook は AI と同じトークンで送るので、止められるのはうっかりの自己回答までです（設計は `docs/server/DESIGN.md` の §9-12）。マイグレーション 0026 が `decision_request_events` の経路に `prompt` を足します。
- プロジェクトのボード・ダッシュボード・判断の受信箱の上に、同じ形のタブを置きました。いまの画面のタブには下線が付きます。受信箱のタブには回答待ちの依頼の件数がプロジェクト全員分で出て、0 件なら出ません。ボードの帯の「ダッシュボード」とダッシュボードの「ボードへ」はこのタブに置き換えました。
- 回答待ちの判断の依頼のあるイシューをボードで開くと、問いと受信箱へのリンクが詳細の上に出ます。
- プロジェクトの一覧のカードに、ボードへのリンクと並べてダッシュボードへのリンクを置きました。
- プロジェクトの一覧で、判断待ち・レビュー待ち・未応答のフィードバックが 1 件でもあるプロジェクトには色の付いた枠と種類ごとの件数が出て、先頭に並びます。件数は受信箱・ボード・ダッシュボードへのリンクです。判断待ちの数はダッシュボードのタイルと一致します。プロジェクトの一覧の API も同じ数を `attention` で返します。
- ダッシュボードにグラフを足しました。上には判断待ち・レビュー待ち・進行中・着手可能・未解決の不具合の 5 つのタイルと、未クローズのイシューを状態・型・優先度で分けた帯グラフが出ます。直近 8 週の起票とクローズは折れ線で、週の終わりの未クローズの数も添えます。工程の進みの各行には進捗バーが付き、待ち時間と In Review の時間は期間の 90% 点に対するゲージになり、日ごとのトークン消費は棒グラフで出ます。どのグラフにも数を文字で添えていて、数は 10 分ごとに数え直します。外部からは何も読み込みません。

## [2.0.0-rc.2] - 2026-12-04

Second release candidate for 2.0.0, relative to `v2.0.0-rc.1`. It is published
as a pre-release, so `v1.9.1` stays the Latest release on GitHub Releases and keeps the `latest`
tag on GHCR.

### Fixed

- `looptrack grants apply` can now connect as an administrative MySQL user that requires TLS. The administrative connection is built from `LOOPTRACK_DSN`, so it used plain text when that DSN had no `tls` parameter, and a user created with `REQUIRE SSL` was refused with `Error 1045`. When `LOOPTRACK_DSN` has no `tls` parameter, the administrative connection now uses `tls=preferred`: it uses TLS when the server offers it and goes on in plain text when it does not. A `tls` parameter in `LOOPTRACK_DSN` is used as it is, and the app's own connection does not change. The connection for `migrate` (`LOOPTRACK_SETUP_MIGRATE_DSN`) is the DSN you build, so add `tls=preferred` or `tls=true` to it yourself when that user requires TLS.

---

2.0.0 の 2 つ目のリリース候補で、`v2.0.0-rc.1` からの差分です。プレリリースとして公開するので、GitHub Releases の Latest は `v1.9.1` のままです。

### 修正

- `looptrack grants apply` が TLS 必須の MySQL の管理用の利用者で接続できるようにしました。管理用の接続は `LOOPTRACK_DSN` から組むので、その DSN に `tls` の指定が無いと平文で接続していました。`REQUIRE SSL` の利用者は `Error 1045` で拒まれます。いまは `LOOPTRACK_DSN` に `tls` の指定が無ければ、管理用の接続だけ `tls=preferred` を使います。サーバが TLS を持てば使い、持たなければ平文で続けます。`LOOPTRACK_DSN` に `tls` の指定があればそのまま使い、アプリ自身の接続は変わりません。`migrate` の接続先（`LOOPTRACK_SETUP_MIGRATE_DSN`）は運用者が組む DSN です。その利用者が TLS 必須なら `tls=preferred` か `tls=true` を自分で付けてください。

## [2.0.0-rc.1] - 2026-12-04

First release candidate for 2.0.0. It is published as a pre-release, so
`v1.9.1` stays the Latest release on GitHub Releases and keeps the `latest`
tag on GHCR. The changes below are relative to `v1.9.1`.

This version is about agent sessions asking a person to decide, and about the
stages an issue passes through on its way to Done. A new project now starts
with decision requests, stage reading and the gates per flow type turned on,
and projects that already exist keep their rules (see Changed).

Four migrations come with it: 0021, 0022, 0023 and 0025 (there is no 0024).
On MySQL, an app user with the minimum grants needs new grants for 0021, 0023
and 0025, and an unattended upgrade (`--yes`) does not swap the binary while
any of them is pending. Read "Moving from 1.x to 2.0" in the server update
guide before upgrading.

### Added

- **A dashboard page shows the state of a project's loops on one page.** Open it from the Dashboard link on the board's bar, or at `/p/{slug}/dashboard`. It lists the issues in progress and ready to start, the In Review issues with how long each has waited, unanswered feedback, and the sessions with their state. An issue that has waited more than 48 hours is marked. It also shows three baseline figures for the last four completed weeks: the median wait, the median time to leave In Review, and the AI time per human input. The page uses the same counting as `summary`, the presence page and `baseline`, and it only reads the records. Anyone who can view the project can open it. The server keeps the baseline figures for 10 minutes, so they can lag the records by up to 10 minutes. If the baseline figures cannot be computed, the rest of the page is still shown.
- **Agent sessions can now ask a person to decide, for projects that turn on the project rule `decision.requests` (on in new projects from 2.0.0; see Changed).** A request names the issue it blocks, a question, two to five options, the recommended option and the reason for it, and what happens if no answer comes: `wait` keeps waiting, and `recommended` goes ahead with the recommended option once a due time passes. Ask with `looptrack decision ask` or the MCP tool `decision_ask`. Read and withdraw with `looptrack decision list`, `show` and `withdraw` and the MCP tools `decision_list`, `decision_status` and `decision_withdraw`. Only the named answerer can answer, from the decision request inbox at `/p/{slug}/decisions`. The CLI, MCP and the API cannot answer, so an agent cannot answer its own request. The inbox has a table of requests for you, with a form, and a read-only table of requests for others. Both are sorted by how many issues a request holds up, then by how long it has waited. An answer adds a `Decision:` comment to the blocking issue. The dashboard gets a Your turn section with the top five requests for you, and on the presence page and the dashboard the state of a session waiting for a reply links to the inbox. The answer reaches the session that asked. With the loop kit, the SessionStart and UserPromptSubmit hooks add it to the agent's context, and the responses of the MCP tools `next` and `set_status` carry it at the end. The MCP tool `project_summary` only reads, so it shows just the number of answers waiting. The server records delivery before handing an answer over, so a session gets each answer once even if the hooks and MCP overlap. If the hook stops between the record and the injection, read the answer again with `decision_status` or `looptrack decision show <id>`. `looptrack decision show <id> --json` and `decision_status` show where it was delivered in `receipts`. A person can also be notified by webhook (see below); there is no email.
- Migration 0021 adds the append-only tables `decision_requests`, `decision_request_events` and `decision_request_receipts`. A MySQL app user with the minimum grants needs SELECT and INSERT on all three. `looptrack grants check` shows what is missing and `looptrack grants apply` grants it, and `install.sh --upgrade` asks for the administrative credentials and grants it. An unattended upgrade (`--yes`) on MySQL does not swap the binary while this migration is pending.
- **An issue's stages can now be read for projects that turn on the project rule `stages.view` (on in new projects from 2.0.0; see Changed).** Each issue gets a flow from its type: bug and test follow red, fix, green, CI and merge; requirement and task follow solution, design, red, implement, green, CI, PR and merge; design follows implement, check and merge. A label `flow:bug`, `flow:feature`, `flow:docs` or `flow:irreversible` overrides it, and an epic has no stages. The server derives the stages at read time from answers to decision requests, verify records, commits and PR, CI and merge facts, so there is no field that holds them and no way to mark a stage as passed. Read them with `looptrack issue stages <ID>`, the MCP tool `issue_stages`, or `GET /api/v1/issues/{id}/stages`; the dashboard gets a Stage progress section for the top five issues in progress. The CI, PR and merge stages are judged from the PR, CI and merge facts linked to the issue, only in a project that also turns on the rule `vcs.facts`; elsewhere they come back with `available: false`. If the dashboard cannot read the stages, the section says so and the rest of the page is still shown. A commit counts toward an issue when the session that sent it had that issue In Progress at the time, so a session holding two issues In Progress at once counts its commits toward both. `looptrack decision ask` takes `--stage` and `--approve-choice` to say which stage an approval is for and which option approves it.
- Migration 0022 adds the columns `stage` and `approve_choice` to `decision_requests`. `install.sh --upgrade` runs it while it swaps the binary, and the MySQL app user with the minimum grants needs nothing new. An unattended upgrade (`--yes`) on MySQL does not swap the binary while this migration is pending.
- **PR, CI and merge facts can now be recorded on issues for projects that turn on the project rule `vcs.facts` (off by default).** The local `looptrack` reads them with gh and git and sends them. The server never contacts GitHub and holds no GitHub token. `looptrack vcs sync` reads the PR and its CI with `gh pr view` when the remote points at `github.com` or at the host in `GH_HOST`, and reads the merge SHA from git. `looptrack vcs record <ID> --pr <URL>` or `--merge <SHA>` adds one by hand, which is how a PR on GitLab or another host gets in. Read them with `looptrack vcs show <ID>`, the MCP tool `issue_vcs` or `GET /api/v1/issues/{id}/vcs`. With the loop kit, the existing hooks run `vcs sync` in the background after a successful `git push`, `gh pr create`, `gh pr merge` or `gh pr checks`, and after the fetch at the start of a session. If gh is missing, the agent is told in one line, at most once every 10 minutes per session. When no issue is named, a fact is linked by the ID in the branch name, then by the issue that the session sending commits to that branch had In Progress, then by an ID in the PR title or a commit subject. A fact that matches none of them is not recorded. CI results are accepted only when read with gh. Each record keeps its source (`gh`, `git` or `manual`), but the server does not check that a fact is genuine: a fake gh on the PATH can send fake facts. The records are the evidence for the CI, PR and merge stages.
- Migration 0023 adds the append-only table `issue_vcs_events`. A MySQL app user with the minimum grants needs SELECT and INSERT on it. `looptrack grants check` shows what is missing and `looptrack grants apply` grants it, and `install.sh --upgrade` asks for the administrative credentials and grants it. An unattended upgrade (`--yes`) on MySQL does not swap the binary while this migration is pending.
- **Moving an issue to Done can now require the evidence for the stages of its flow type, for projects that turn on the project rule `gates.enforce` (on in new projects from 2.0.0; see Changed).** By default a bug needs red and green, a feature needs the design approval and green, docs need check, and an irreversible operation needs the plan approval and confirm. `gates.require` changes the stages per flow type. A flow type takes at most one human approval, recorded as an answer to a decision request, and bug and docs take none. Done without the evidence is refused, and the message gives the next step for each missing stage. `--override "reason"` lets it through, and the override is counted per rule in `looptrack issue baseline`. With the loop kit, the `pre-tool-scope-guard` hook stops Edit and Write on an issue still waiting for its approval. Writes through Bash are not stopped. Projects that leave the rule off behave as before.
- **You can now get a webhook notification when a decision request names you as the answerer.** Set the URL in the "Decision request notifications (webhook)" section of the account settings page; nothing is set by default, and nothing is sent until you set it. The server posts JSON once per request, with a one-line summary of the question, the issue ID and the project, in `text` and `content` so a chat incoming webhook can show it as it is. A link to the inbox is added only when the server has `LOOPTRACK_PUBLIC_URL` set. It never carries the issue body, the options or the rationale. Only `https://` URLs are accepted. The server refuses a URL with a user name or password, and it does not connect to loopback, private or link-local addresses, checked at the address it actually connects to. It does not follow redirects or use a proxy, and gives up after 5 seconds. A failed send is not retried: the request is recorded either way, the failure goes to the server log and to the record, and the account settings page shows the last result. The page shows only the host of the URL.
- Migration 0025 adds the table `user_notify_webhooks` and the append-only table `decision_notifications`. A MySQL app user with the minimum grants needs SELECT, INSERT, UPDATE and DELETE on the first and SELECT and INSERT on the second. `looptrack grants check` shows what is missing and `looptrack grants apply` grants it, and `install.sh --upgrade` asks for the administrative credentials and grants it. An unattended upgrade (`--yes`) on MySQL does not swap the binary while this migration is pending.

### Changed

- **A new project now starts with the project rules `decision.requests`, `stages.view` and `gates.enforce` turned on.** This is the change that makes the version 2.0. The rules are written when the project is created, whether by `looptrack project create`, the MCP tool `create_project`, `/admin/projects` or the first project of `looptrack setup`. Projects that already exist keep their rules: no migration adds anything to them, and a project with no rules still has all of them off. `vcs.facts` and `session.transcripts` stay off, because they send things from your machine. To use the new defaults on an existing project, add them with `looptrack project rules set`; to turn them off on a new one, run `looptrack project rules clear <slug>`. The steps are in "Moving from 1.x to 2.0" of the server update guide. The notice from `looptrack features` now says these three were added in 2.0.0.
- **The presence page and the sessions section of the dashboard show each session's state: working, waiting for a reply, or stopped.** A session that sent within the last 15 minutes is working. After that it no longer disappears from these two pages but shows as stopped, with the time since it last sent, for up to 24 hours. A session waiting for a person to answer a decision request shows as waiting for a reply, with the number of open requests. The list in `summary` and MCP `project_summary` still holds only the other sessions that sent within the last 15 minutes. This applies to every project, whatever the `decision.requests` rule says.

### Fixed

- The breadcrumb in the page header no longer leaves a wide gap after a short project or page name before the next "/".
- The session start notice now shows the server's error code when it refuses an automatic transcript upload, with guidance when the per-user transcript limit is reached.
- Issues in In Review are no longer counted as ready to start. Until now an issue waiting on a human showed up both under waiting on a human and under ready to start. This applies to `looptrack issue ready`, `summary`, the MCP tools `ready_issues` and `project_summary`, the Ready mark and filter on the board, the ready count on the project list, and the dashboard. `next` never took In Review issues, so it behaves as before. Backlog issues are still ready to start.
- On the board's bar, Leases, Presence, Memory, Messages and Token report now sit in a **More** menu, and only New issue and Dashboard stay on the bar. At a window width of 1280 the bar used to wrap onto two rows, and the issue count and time under the project name were cut off with "…". Like the account menu, the More menu opens without JavaScript.
- At window widths of about 601 to 760 pixels, the account menu on the board no longer drops to the second row of the bar. The board now shows only the avatar there and hides the display name. With the name shown, the first row did not fit.
- At window widths of 601 to 1000 pixels, an action on the bar now sits right next to the account menu, such as Board on the dashboard. A gap used to open between them.

---

2.0.0 の最初のリリース候補です。プレリリースとして公開するので、GitHub Releases の Latest と GHCR の `latest` は `v1.9.1` のままです。以下は `v1.9.1` からの変更です。

この版の中心は AI のセッションが人に判断を求める仕組みと、イシューが Done までに通る工程の段階です。新しく作ったプロジェクトは判断の依頼・工程の段階の表示・工程の型ごとのゲートを入れた状態で始まります。既にあるプロジェクトのルールは変わりません（下の「変更」）。

マイグレーションは 0021・0022・0023・0025 の 4 つで、0024 はありません。MySQL のアプリ用の利用者を最小権限にしているときは、0021・0023・0025 の分の権限を足す必要があります。MySQL の無人の更新（`--yes`）は、これらが未適用の間は実行ファイルを置き換えません。上げる前にサーバの更新のガイドの「1.x から 2.0 への更新」を読んでください。

### 追加

- **プロジェクトのループの状態を 1 枚で見るダッシュボードの画面を足しました。** ボードの帯の「ダッシュボード」か `/p/{slug}/dashboard` で開きます。進行中と着手可能のイシュー・In Review のイシューと待っている時間・未応答のフィードバック・セッションとその状態が並びます。48 時間を超えて待っているイシューには印が付きます。直近の完了した 4 週の実測として、待ちの中央値・In Review を出るまでの中央値・人の入力 1 回あたりの AI の所要も出します。数え方は `summary`・在席の画面・`baseline` と同じで、画面は記録を読むだけです。プロジェクトを閲覧できる人なら誰でも開けます。実測の値はサーバが 10 分のあいだ持つので、記録より最大 10 分遅れることがあります。基準値を集計できないときもほかの区画は見られます。
- **プロジェクト別ルール `decision.requests`（2.0.0 から新しいプロジェクトでは入。下の「変更」）を入れたプロジェクトで、AI のセッションが人に判断を求められるようにしました。** 依頼には止めているイシュー・問い・2〜5 個の選択肢・推奨の案とその理由・答えが無いときの扱いを書きます。`wait` は待ち続け、`recommended` は期限を過ぎたら推奨の案で進みます。依頼を出すのは `looptrack decision ask` か MCP の `decision_ask` です。読むのと取り下げは `looptrack decision list`・`show`・`withdraw` と MCP の `decision_list`・`decision_status`・`decision_withdraw` で行います。答えられるのは回答者に指定された本人だけで、`/p/{slug}/decisions` の判断の依頼の受信箱から答えます。CLI・MCP・API からは答えられないので、AI が自分の依頼に自分で答えることはできません。受信箱には回答のフォームが付く自分宛ての表と、読むだけのほかの人宛ての表が並びます。並びは止めているイシューの多い順で、同じなら待っている時間の長い順です。回答すると止めているイシューに「判断:」のコメントが付きます。ダッシュボードには自分宛ての上位 5 件を出す「あなたの番」の区画が付き、在席の画面とダッシュボードでは返答待ちのセッションの状態の文が受信箱へのリンクになります。回答は依頼を出したセッションに届きます。ループ kit を入れていれば SessionStart と UserPromptSubmit の hook が AI の文脈に差し込み、MCP の `next`・`set_status` の応答も末尾に添えます。読むだけの MCP の `project_summary` には届いていない件数だけが出ます。サーバは届いた記録を先に付けてから回答を渡すので、hook と MCP が重なっても同じセッションに届くのは 1 回だけです。記録の後で注入の前に hook が落ちたときは `decision_status` か `looptrack decision show <id>` で読み直せます。届いた先は `looptrack decision show <id> --json` と `decision_status` の `receipts` で確かめられます。人への知らせは画面と Webhook（下の項目）で、メールはありません。
- マイグレーション 0021 で追記専用の表 `decision_requests`・`decision_request_events`・`decision_request_receipts` を足しました。MySQL のアプリ用の利用者を最小権限にしているときは、3 つの表の SELECT と INSERT が要ります。足りない権限は `looptrack grants check` で分かります。付けるのは `looptrack grants apply` で、`install.sh --upgrade` は管理用の資格情報を尋ねて付けます。MySQL の無人の更新（`--yes`）はこのマイグレーションが未適用の間は実行ファイルを置き換えません。
- **プロジェクト別ルール `stages.view`（2.0.0 から新しいプロジェクトでは入。下の「変更」）を入れたプロジェクトで、イシューごとの工程の段階を読めるようにしました。** 工程の型はイシューの型から決まります。bug と test は赤・修正・緑・CI・マージ、requirement と task は解決案・設計・赤・実装・緑・CI・PR・マージ、design は実装・検査・マージの順に通ります。ラベル `flow:bug`・`flow:feature`・`flow:docs`・`flow:irreversible` で上書きでき、epic は段を持ちません。段は判断の依頼の回答・検証の記録・コミット・PR と CI とマージの事実からサーバが読む時点で導きます。書き込む欄は無いので段を通ったことにする手段もありません。読むのは `looptrack issue stages <ID>`・MCP の `issue_stages`・`GET /api/v1/issues/{id}/stages` で、ダッシュボードには進行中の上位 5 件の「工程の進み」の区画が出ます。CI・PR・マージの段はイシューに結んだ PR・CI・マージの事実から判定します。判定するのはルール `vcs.facts` も入れたプロジェクトだけで、ほかでは `available: false` で返ります。ダッシュボードで段階を読み取れなかったときは区画に取れなかったことが出て、ほかの区画はそのまま見られます。コミットは送ったセッションがその時刻に In Progress にしていたイシューに結ぶので、2 件を同時に In Progress にしたセッションのコミットは両方に数えます。`looptrack decision ask` に、承認する段を示す `--stage` と承認に当たる選択肢を示す `--approve-choice` を足しました。
- マイグレーション 0022 で `decision_requests` に列 `stage` と `approve_choice` を足しました。`install.sh --upgrade` が実行ファイルの入れ替えと一緒に流します。最小権限の MySQL のアプリ用の利用者に足す権限はありません。MySQL の無人の更新（`--yes`）はこのマイグレーションが未適用の間は実行ファイルを置き換えません。
- **プロジェクト別ルール `vcs.facts`（既定は切）を入れたプロジェクトで、PR・CI・マージの事実をイシューに記録できるようにしました。** 事実は手元の `looptrack` が gh と git で読んで送ります。サーバは GitHub に問い合わせず、GitHub のトークンも持ちません。`looptrack vcs sync` は remote が `github.com` か `GH_HOST` のホストを指すときに `gh pr view` で PR と CI を読み、マージの SHA は git で読みます。手で足すのは `looptrack vcs record <ID> --pr <URL>` か `--merge <SHA>` で、GitLab などの PR はこれで入れます。読むのは `looptrack vcs show <ID>`・MCP の `issue_vcs`・`GET /api/v1/issues/{id}/vcs` です。ループ kit を入れていれば既にある hook が裏で `vcs sync` を起こします。契機は `git push`・`gh pr create`・`gh pr merge`・`gh pr checks` の成功と、セッションの開始の fetch の成功です。gh が無いときは AI に 1 行で知らせ、同じ知らせは 1 セッションに 10 分に 1 回までです。イシューを示さなければ、ブランチ名の中の ID・そのブランチにコミットを送ったセッションが着手中だったイシュー・PR の題とコミットの件名の中の ID の順に結びます。どれにも当たらない事実は記録しません。CI の結果は gh で読んだものだけを受けます。記録には出どころ（`gh`・`git`・`manual`）が残ります。サーバは事実が本物かを確かめないので、偽の gh を PATH に置けば偽の事実を送れます。記録は工程の段階の CI・PR・マージの段の根拠になります。
- マイグレーション 0023 で追記専用の表 `issue_vcs_events` を足しました。MySQL のアプリ用の利用者を最小権限にしているときは、この表の SELECT と INSERT が要ります。足りない権限は `looptrack grants check` で分かります。付けるのは `looptrack grants apply` で、`install.sh --upgrade` は管理用の資格情報を尋ねて付けます。MySQL の無人の更新（`--yes`）はこのマイグレーションが未適用の間は実行ファイルを置き換えません。
- **プロジェクト別ルール `gates.enforce`（2.0.0 から新しいプロジェクトでは入。下の「変更」）を入れたプロジェクトで、Done に工程の型ごとの段の証跡を求められるようにしました。** 既定では bug は赤と緑、機能は設計の承認と緑、文書は検査、取り返しのつかない操作は計画の承認と確認を求めます。求める段は `gates.require` で型ごとに変えられます。人の承認は判断の依頼の回答で記録し、型ごとに 1 回までです。bug と文書には課しません。証跡の欠けた Done は拒み、文面に欠けた段ごとの次の行動を出します。`--override "理由"` で通すと、上書きは `looptrack issue baseline` の規則ごとの回数に出ます。ループ kit を入れていれば、承認を待っているイシューの Edit・Write を hook `pre-tool-scope-guard` が止めます。Bash での書き込みは止めません。ルールを入れていないプロジェクトの動きは変わりません。
- **あなたが回答者の判断の依頼が出たときに、Webhook で知らせを受け取れるようにしました。** 送り先はアカウント設定画面の「判断の依頼の知らせ（Webhook）」で設定します。既定では送り先が無いので設定するまで何も送りません。サーバは依頼ごとに JSON を 1 回送ります。中身は問いの 1 行目の要約・イシューの ID・プロジェクトで、チャットの受け口がそのまま表示できるよう `text` と `content` に同じ文を入れます。受信箱へのリンクはサーバに `LOOPTRACK_PUBLIC_URL` が設定されているときだけ付けます。イシューの本文・選択肢・根拠は載せません。受け付けるのは `https://` の URL だけです。利用者名やパスワードを含む URL は拒み、ループバック・私設・リンクローカルの宛先には実際に接続する IP で確かめて接続しません。リダイレクトとプロキシは使わず 5 秒で諦めます。送信に失敗してもやり直しません。依頼はどちらでも記録され、失敗はサーバのログと記録に残り、アカウント設定画面に最後の結果が出ます。画面には URL の host だけを出します。
- マイグレーション 0025 で表 `user_notify_webhooks` と追記専用の表 `decision_notifications` を足しました。MySQL のアプリ用の利用者を最小権限にしているときは、前者の SELECT・INSERT・UPDATE・DELETE と後者の SELECT・INSERT が要ります。足りない分は `looptrack grants check` で分かり、`looptrack grants apply` で与えられます。`install.sh --upgrade` は管理用の資格情報を尋ねて与えます。MySQL で無人の更新（`--yes`）をするときは、このマイグレーションが残っている間は実行ファイルを入れ替えません。

### 変更

- **新しく作ったプロジェクトがプロジェクト別ルール `decision.requests`・`stages.view`・`gates.enforce` を入れた状態で始まるようにしました。** この版を 2.0 と呼ぶのはこの変更のためです。ルールはプロジェクトを作る時点で書き込みます。作り方は `looptrack project create`・MCP の `create_project`・`/admin/projects`・`looptrack setup` の最初のプロジェクトのどれでも同じです。既にあるプロジェクトのルールは変わりません。マイグレーションで足すものは無く、ルールの無いプロジェクトはこれまでどおりどれも切です。`vcs.facts` と `session.transcripts` は手元から送るものがあるので切のままです。既にあるプロジェクトで新しい既定を使うときは `looptrack project rules set` で足します。新しいプロジェクトで外すときは `looptrack project rules clear <slug>` です。手順はサーバの更新のガイドの「1.x から 2.0 への更新」にあります。`looptrack features` の知らせはこの 3 つを 2.0.0 で足した機能として出します。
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
`looptrack issue baseline`. It becomes the Latest release on GitHub Releases
and takes the `latest` tag on GHCR. No migrations were added after 1.9.0, so
upgrading from 1.9.0 needs no extra steps.

### Fixed

- The Japanese text of the "Limits of the data" section of `looptrack issue baseline` no longer repeats the word for "record" after the name of the red-to-green value. Only the wording changed; the figures are the same.

---

1.9.1 では `looptrack issue baseline` の「データの限界」の日本語の文面を直しました。GitHub Releases の Latest と GHCR の `latest` はこの版になります。マイグレーションは 1.9.0 から増えていません。1.9.0 から上げるときに追加の手順は要りません。

### 修正

- `looptrack issue baseline` の「データの限界」で、「赤から緑までの記録の記録」のように「記録」が重なって出ていた日本語の文面を直しました。変わったのは文面だけで、数値は変わりません。

## [1.9.0] - 2026-12-01

1.9.0 adds `looptrack issue baseline`, which reports baseline figures from the
v1 records, and fixes how token usage counts human messages from Claude Code.
It becomes the Latest release on GitHub Releases and takes the `latest` tag on
GHCR. No migrations were added after 1.8.1, so upgrading from 1.8.1 needs no
extra steps.

### Added

- **`looptrack issue baseline` reports baseline figures from the v1 records (experimental).** For a project and a period it adds up five values: human instructions and waiting time, time in In Review, send-backs and overrides, red to green, and operations by channel. Each value comes with its count, its first and last record and a weekly breakdown. Two metrics and the limits of the data are shown with them. The default period is the last four completed weeks, and weeks start on Monday. The same figures are available at `GET /api/v1/projects/{slug}/baseline`. The counting may still change, so the response carries the version of its definition.

### Fixed

- Token usage now counts a human message that Claude Code writes as a list of blocks. A message with an image attached, and one that Claude Code prefixed with a system reminder, were not treated as instructions. `human.pure` came out low, and the responses and work time that followed were added to the previous instruction. Token totals and conversation IDs do not change, so snapshots already sent stay in the same conversation. The count rises from the next snapshot a conversation sends, and older snapshots are not rewritten. Answers to a question dialog and messages from other sessions are still not counted.

---

1.9.0 では v1 の記録から基準値を集計する `looptrack issue baseline` を足し、トークン計測で Claude Code の人の発言を数え漏らしていた不具合を直しました。GitHub Releases の Latest と GHCR の `latest` はこの版になります。マイグレーションは 1.8.1 から増えていません。1.8.1 から上げるときに追加の手順は要りません。

### 追加

- **`looptrack issue baseline` で v1 の記録から基準値を集計できるようになりました（実験的）。** プロジェクトと期間を指定すると 5 つの値を出します。人の指示の回数と待ち時間・In Review の滞留・差し戻しと上書き・赤から緑まで・操作の経路ごとの件数です。値ごとに件数と最初と最後の記録と週ごとの内訳が付き、2 つの指標とデータの限界も並びます。既定の期間は直近の完了した 4 週で、週は月曜に始まります。同じ集計は `GET /api/v1/projects/{slug}/baseline` からも読めます。数え方はまだ変わることがあるので、応答に定義の版を入れました。

### 修正

- Claude Code がブロックの並びで書く人の発言もトークン計測で 1 回の指示に数えるようになりました。画像を付けた発言と、Claude Code が system-reminder を前に付けた発言は指示として扱われていませんでした。そのため `human.pure` が実際より小さく出て、後に続く応答と所要は前の指示に付いていました。トークンの累計と会話 ID は変わらないので、送信済みのスナップショットは同じ会話のままです。件数は会話が次に送るスナップショットから増え、過去のスナップショットは書き換えません。質問の画面の回答とほかのセッションからの連絡は、これまでどおり数えません。

## [1.8.1] - 2026-11-30

1.8.1 fixes a server that failed to start when MySQL was not yet ready after
a host reboot. It becomes the Latest release on GitHub Releases and takes the
`latest` tag on GHCR. No migrations were added after 1.8.0, so upgrading from
1.8.0 needs no extra steps. The desktop app is unchanged in this version.

### Fixed

- **`looptrack serve` now waits for MySQL to accept connections when it starts.**
  Right after a host reboot, the systemd service could start before MySQL in
  Docker and exit with `connection refused` or `invalid connection`. The server
  now retries every few seconds for up to 60 seconds, logging that it is
  waiting, and gives up with the last error as the reason. Set the limit with
  `LOOPTRACK_DB_WAIT_SEC` (`0` turns the retry off). A wrong password, a
  missing database, a host name that does not resolve, a mistyped port, and
  SQLite still fail at once.

---

1.8.1 ではホストの再起動の直後に MySQL の準備が整っておらず、サーバが起動できなかった不具合を直しました。GitHub Releases の Latest と GHCR の `latest` はこの版になります。1.8.0 の後に足したマイグレーションは無いので、1.8.0 から上げるときに追加の手順は要りません。デスクトップ版はこの版で変わっていません。

### 修正

- **`looptrack serve` が起動時に MySQL の受け付けを待つようになりました。**
  ホストの再起動の直後は systemd のサービスが Docker の MySQL より先に起動することがあり、`connection refused` や `invalid connection` で終了していました。
  いまは数秒ごとに最大 60 秒まで待ち直し、待っていることをログに残します。上限を超えたら最後の誤りを理由に付けて終了します。
  上限は `LOOPTRACK_DB_WAIT_SEC` で変えます。`0` にすると待ちません。パスワードの誤り・DB が無いとき・名前の引けないホスト・ポート番号の誤り・SQLite は、これまでどおり待たずに失敗します。

## [1.8.0] - 2026-11-30

1.8.0 is a stable release. It carries the same changes as `v1.8.0-rc.1`, and
nothing was added after the release candidate. It becomes the Latest release
on GitHub Releases and takes the `latest` tag on GHCR. The changes below are
relative to `v1.7.0`.

This version is mostly fixes to the hooks. Their messages now follow your
display language, the context size warning reaches sessions driven by other
sessions, and the hook record keeps its `deny` and `ask` lines through a long
offline spell. One default changes: `looptrack issue init` places the loop
rules in one language only, so run it again in each project. No migrations
were added after 1.7.0, so upgrading from 1.7.0 needs no extra steps.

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
- The hooks' injections and block messages now follow your display language on the server, as the CLI already did. They used to decide from the environment alone, so a session without `LANG` (one started from the desktop app, for instance) got them in English even when your display language was Japanese. The CLI keeps the language each server declares, and the hooks read the one for the server in their `LOOPTRACK_API_URL`. The order is now the same as the CLI's: `LOOPTRACK_LANG`, then that language, then `LC_ALL`, `LC_MESSAGES` and `LANG`. To get the hooks in English, set `LOOPTRACK_LANG=en`.
- `looptrack hook <name>` with a name the binary does not know no longer crashes when `LOOPTRACK_HOOK_DEBUG=1` is set. It used to exit with code 2, which Claude Code treats as a block. An unknown name still passes with exit code 0 and prints nothing, and it is now recorded as an `error` in the hook log, so a misspelled hook name in the wiring can be found afterwards.

### Added

- Moving a bug with no verify commands to In Review or Done now returns a note when the issue has neither an attachment nor a verify record. Nothing is rejected, and the record and the Done check stay the same. The evidence check only looks at issues with verify commands, so a project that never writes them used to close bugs without the check ever firing. The note names the two ways to clear it: attach the test output with `looptrack issue attach <ID> <file>`, or write the section and record it with `looptrack issue verify <ID> --attach-output`. It arrives in the same places as the other evidence note: `messages` and `evidence_notice` over REST, the text and `evidence_notice` over MCP, the CLI output, and the web form. The guide's "Evidence" section now asks for the section on a bug as well.

---

1.8.0 は正式版です。中身は `v1.8.0-rc.1` と同じで、リリース候補の後に足した変更はありません。GitHub Releases の Latest と GHCR の `latest` はこの版になります。以下は `v1.7.0` からの変更です。

この版は hook の修正が中心です。hook の文面が表示の言語に従うようになり、文脈の大きさの警告は他のセッションからの連絡だけで動くセッションにも届きます。オフラインが続いても hook の記録から `deny` と `ask` の行が押し出されません。既定の動きが 1 つ変わります。`looptrack issue init` が loop の rules を 1 つの言語だけ置くようになったので、各プロジェクトで `looptrack issue init` をやり直してください。1.7.0 の後に足したマイグレーションは無いので、1.7.0 から上げるときに追加の手順は要りません。

### 変更

- 引き継ぎの鮮度ガードが `command` バックエンドで、判定コマンドが「古い」（終了コード 1）と答えたとき、差し戻しの文に固定の 1 行に続けて判定コマンドの標準出力を添えるようにしました。何が古いのかを AI が読めます。出力は資格情報をマスクして 5 行・400 字で切ります。出力が空なら文面は従来のままです。
- `looptrack issue init` は loop の rules を導入時の言語の 1 本だけ `.claude/rules/looptrack-loop/<名前>.md` に置き、`en/` を置かなくなりました。Claude Code は `.claude/rules/` の下の md を階層ごと読むので、両方を置くと両方が毎セッション文脈に入っていました（英語の 5 本だけで約 10 万字）。以前の init が置いた `en/` は配布物と同じ内容なら次の init で片付けます。手で変えたものは残して注意を出します。導入時の言語は hook の文面と同じ決め方で、`LOOPTRACK_LANG` → その接続先から最後に受け取った表示の言語 → `LC_ALL`・`LC_MESSAGES`・`LANG` → 英語の順に決まります。言語を変えたら `looptrack issue init` をもう一度実行してください。

### 修正

- 文脈の大きさの警告が他のセッションからの連絡だけで動くセッションにも届くようになりました。タスクの通知・他セッションからの連絡・サブエージェントの報告・Stop の差し戻しの理由をプロンプトとして受けたときは判定しない作りでした。だから取りまとめ役が起こした子のセッションには、文脈がどれだけ膨らんでも警告が出ませんでした。警告は会話記録の大きさを測るだけでプロンプトの語は読まないので、これらのプロンプトでも判定します。再警告はこれまでどおり 10 万トークン増えるごとです。
- オフラインが続いても hook の判定の記録から deny と ask の行が押し出されなくなりました。`error` と `timeout` の行は `hook-log.jsonl` の隣の `hook-log-errors.jsonl` に書き、1 MiB で回すのもファイルごとです。`looptrack issue failures` は両方を読みます。すでに `hook-log.jsonl` にある行も数えます。
- hook の注入と block の文面が、CLI と同じくサーバの表示の言語に従うようになりました。これまでは環境変数だけで決めていたので、`LANG` の無いセッション（デスクトップアプリから起動したセッションなど）では表示の言語が日本語でも英語で出ていました。CLI がサーバごとに宣言された言語を残し、hook は自分の `LOOPTRACK_API_URL` のサーバの分を読みます。順は CLI と同じ `LOOPTRACK_LANG` → その言語 → `LC_ALL`・`LC_MESSAGES`・`LANG` です。hook だけを英語にしたいときは `LOOPTRACK_LANG=en` を指定してください。
- `looptrack hook <名前>` に実行ファイルの知らない名前を渡したとき、`LOOPTRACK_HOOK_DEBUG=1` を立てていても落ちなくなりました。以前は終了コード 2 で終わり、Claude Code はこれを差し戻しとして扱っていました。知らない名前はこれまでどおり何も出さずに終了コード 0 で通ります。今回から hook の記録に `error` として残るので、配線の名前の打ち間違いを後から見つけられます。

### 追加

- 検証コマンドが無い bug を In Review か Done にしたとき、そのイシューに添付も verify の記録も無ければ注意を返すようにしました。拒否はせず記録と Done の判定も変わりません。エビデンスの関門は検証コマンドのあるイシューしか見ないので、検証コマンドを書かないプロジェクトでは関門が 1 回も働かないまま bug が閉じていました。注意には消し方を 2 つ書いています。`looptrack issue attach <ID> <ファイル>` でテストの出力を添付するか節を書いて `looptrack issue verify <ID> --attach-output` で記録します。届く場所はほかのエビデンスの注意と同じで、REST の `messages` と `evidence_notice`・MCP の本文と `evidence_notice`・CLI の出力・Web のフォームです。guide の「エビデンス」にも、bug に節を書くよう促す 1 項目を足しました。

## [1.7.0] - 2026-11-29

1.7.0 adds two ways to keep an AI agent inside its task: an issue's change
scope and a per-project list of commands that cannot be undone. Two defaults
change, so read Changed first: hook verdicts are now recorded on the local
machine, and the git guard denies a command that puts an irreversible form
after a confirming one. No migrations were added after 1.6.2, so upgrading
from 1.6.2 needs no extra steps. Run `looptrack issue init` again in each
project to wire the new hooks.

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

1.7.0 では AI エージェントを作業の範囲の中に留める仕組みを 2 つ足しました。イシューの変更範囲と、プロジェクトごとの取り消せないコマンドの一覧です。既定の動きが 2 つ変わるので先に「変更」を読んでください。hook の判定を手元に記録するようになり、git ガードは確認の形の後ろに取り返しのつかない形を並べたコマンドを `deny` で止めます。1.6.2 の後に足したマイグレーションは無いので、1.6.2 から上げるときに追加の手順は要りません。各プロジェクトで `looptrack issue init` をやり直すと新しい hook が配線されます。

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
unnoticed. No migrations were added after 1.6.1, so upgrading from 1.6.1
needs no extra steps. Run `looptrack issue init` again in each project to
rewrite the hooks.

### Fixed

- Hooks that `looptrack issue init` wires for Claude Code with an absolute
  path (when looptrack is not on PATH, in `.claude/settings.local.json`) now
  use Claude Code's exec form: the executable goes in `command` and the
  arguments in `args`. On Windows without Git Bash, Claude Code runs hooks in
  PowerShell, which rejected the old quoted path followed by words, so every
  tool call was blocked. Re-running init rewrites the old entries in place.
  This needs Claude Code 2.1.139 or later.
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

---

1.6.2 では `looptrack issue init` が絶対パスで配線するフックが、Git Bash の無い Windows でも動くようにしました。フックの導入済み通知が届かないまま気づかれない不具合も直しています。1.6.1 の後に足したマイグレーションは無いので、1.6.1 から上げるときに追加の手順は要りません。各プロジェクトで `looptrack issue init` をやり直すとフックが書き直されます。

### 修正

- PATH に looptrack が無い端末で `looptrack issue init` が Claude Code に絶対パスで配線する hook（`.claude/settings.local.json`）を、Claude Code の exec form で書くようにしました。実行ファイルを `command` に引数を `args` に分けて書きます。Git Bash の無い Windows では Claude Code が hook を PowerShell で実行します。以前の書き方はそこで構文エラーになり、ツールの呼び出しがすべて止まっていました。init をやり直すと以前の配線をその場で書き換えます。Claude Code 2.1.139 以降が必要です。
- SessionStart のフックが送る導入済み通知の打ち切りを、要約と同じ 2 秒から 4 秒に延ばしました。遅い PC や、ローカルの SQLite のサーバがほかの SessionStart のフックの書き込みで混んでいると、通知は時間切れになり黙って捨てられていました。フックは動いていても導入は未完了のままでした。それでも届かないときは最後の失敗をこの PC に残し、セッションの要約と `looptrack issue installed` に出します。

### 追加

- `.claude/.looptrack-kit.json` に記録した kit が実行中の looptrack に埋め込まれた kit と違うと、`looptrack doctor` が init のやり直しを促します。埋め込みの kit で入れた導入だけが対象です。
- Windows の Claude Code 向けに MCP の `setup` ツールが返す手順に、`looptrack issue verify` の検証コマンドには Git for Windows が要ることを書きました。hook は Git for Windows が無くても動きます。

## [1.6.1] - 2026-11-16

1.6.1 fixes `looptrack issue init` for projects whose Codex hooks were
copied from Claude Code, and updates dependencies. No migrations were added
after 1.6.0, so upgrading from 1.6.0 needs no extra steps.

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

1.6.1 では Claude Code の hooks を写した Codex の設定があるプロジェクトで `looptrack issue init` が止まる不具合を直しました。依存も上げています。1.6.0 の後に足したマイグレーションは無いので、1.6.0 から上げるときに追加の手順は要りません。

### 修正

- `looptrack issue init` は設定ファイルに別の AI の `--agent` を持つ `looptrack hook` の配線があっても verify で止まらなくなりました。Codex のアプリの「Claude Code の hooks を移す」は `.claude/settings.json` の配線を `--agent claude-code` のまま `.codex/hooks.json` に写します。そうしたプロジェクトに Codex を足すと「--agent が codex ではありません」で止まり、導入を戻していました。いまはその配線を外して正しい AI の配線を入れ直し、そのことを知らせます。利用者が自分で置いた hook は残します。

### 変更

- 依存を上げました。golang.org/x/crypto v0.58.0・golang.org/x/sys v0.49.0・golang.org/x/term v0.47.0・golang.org/x/text v0.43.0・modernc.org/sqlite v1.61.1・excelize v2.11.1・gopdf v0.38.4・godbus/dbus v5.2.4 です。excelize はタグの付いた版になりました。

## [1.6.0] - 2026-11-13

1.6.0 adds a timeline for AI sessions. Migrations 0017 to 0020 add its
tables, so read "Moving from 1.5.1" before upgrading a server whose MySQL
app user has the minimum grants.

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

### Moving from 1.5.1

- Migrations 0017, 0018, 0019 and 0020 add the tables and columns for the timeline. A MySQL app user
  with the minimum grants needs these:

  | Table | Grants |
  | -- | -- |
  | `timeline_posts`, `timeline_post_events`, `timeline_post_receipts`, `timeline_events`, `timeline_reads` | SELECT, INSERT |
  | `timeline_heads` | SELECT, INSERT, UPDATE |

  `looptrack grants check` shows what is missing, and `looptrack grants apply`
  grants it.

---

1.6.0 では AI のセッションのタイムラインを足しました。表を足すマイグレーション 0017〜0020 が入ります。MySQL のアプリ用の利用者を最小権限にしているサーバは、上げる前に「1.5.1 から上げるとき」を読んでください。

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

### 1.5.1 から上げるとき

- マイグレーション 0017・0018・0019・0020 がタイムラインの表と列を足します。MySQL のアプリ用の利用者を最小権限にしているときは、次の権限が要ります。

  | 表 | 権限 |
  | -- | -- |
  | `timeline_posts`・`timeline_post_events`・`timeline_post_receipts`・`timeline_events`・`timeline_reads` | SELECT・INSERT |
  | `timeline_heads` | SELECT・INSERT・UPDATE |

  足りない権限は `looptrack grants check` で分かります。付けるのは `looptrack grants apply` です。

## [1.5.1] - 2026-11-05

1.5.1 fixes how worktree cleanup decides that a branch is merged. No migrations
were added after 1.5.0, so upgrading from 1.5.0 needs no extra steps.

### Fixed

- `looptrack worktree list` and `prune`, and the session-start notice about
  worktrees, now count a branch as merged when it is in either the local
  default branch or its upstream (`origin/main` when no upstream is set).
  Before, a branch merged only into `origin/main` stayed "not merged yet"
  while your local `main` was behind. Nothing is fetched; the judgment uses
  the remote-tracking branch from your last fetch.

---

1.5.1 では作業ツリーの片付けで、ブランチが取り込み済みかの判定を直しました。1.5.0 の後に足したマイグレーションは無いので、1.5.0 から上げるときに追加の手順は要りません。

### 修正

- `looptrack worktree list`・`prune` と作業ツリーのセッション冒頭の知らせは、手元の既定のブランチかその追い先（設定が無ければ `origin/main`）のどちらかに入っていれば取り込み済みと数えます。手元の `main` が遅れていると、`origin/main` にだけ入ったブランチがいつまでも「未取り込み」で残っていました。fetch はせず、最後に fetch したときの追跡ブランチで判定します。

## [1.5.0] - 2026-11-05

1.5.0 changes one session-start notice. No migrations were added after
1.4.0, so upgrading from 1.4.0 needs no extra steps.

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

1.5.0 ではセッション冒頭の知らせを 1 つ変えました。1.4.0 の後に足したマイグレーションは無いので、1.4.0 から上げるときに追加の手順は要りません。

### 変更

- 片付けられるものがあるときは最初の返答で利用者に確かめるよう作業ツリーのセッション冒頭の知らせが AI に頼むようになりました。AI は `looptrack worktree prune` で消える対象を示して消すかを聞き、了承を得てから `prune --yes` を実行します。Claude Code では質問のツール AskUserQuestion を名指しします。未コミットの変更が失われかけている作業ツリーは消す候補に入れず、同じ問いで調べる候補として並べます。hook 自身はこれまでどおり何も消しません。
- 知らせの取り込み済みのブランチの件数を `looptrack worktree prune` と同じ判定で数えます。追い先が残っているブランチは数えません。

## [1.4.0] - 2026-11-04

1.4.0 adds one feature for administrators. No migrations were added after
1.3.0, so upgrading from 1.3.0 needs no extra steps.

### Added

- Administrators can have a password generated instead of typing one. Tick
  the new box when adding a user or resetting a password on the admin pages,
  or pass `--generate` to `looptrack user add` and `looptrack user passwd`.
  The generated password is shown once, in the response to that action only
  (the command prints it to standard output). It never goes into the logs or
  a URL, and the database keeps only its hash.

---

1.4.0 では管理者向けの機能を 1 つ足しました。1.3.0 の後に足したマイグレーションは無いので、1.3.0 から上げるときに追加の手順は要りません。

### 追加

- 管理者がパスワードを入力せずに自動生成できるようにしました。管理画面では利用者の追加とパスワードの再設定の欄に選択肢があり、管理コマンドでは `looptrack user add` と `looptrack user passwd` に `--generate` を付けます。生成した値はその操作の応答に 1 回だけ出ます（コマンドは標準出力に出します）。ログや URL には残らず、DB に置くのはハッシュだけです。

## [1.3.0] - 2026-11-01

1.3.0 is a stable release. The changes below are relative to `v1.3.0-rc.1`,
and no migrations were added after it. If you upgrade from `v1.2.0`, read the
section for 1.3.0-rc.1 as well, above all "Moving from 1.2.0", because six
migrations come with it. Unlike the release candidate, 1.3.0 becomes the
Latest release on GitHub Releases and takes the `latest` tag on GHCR, so the
one-line installer installs it. A server on 1.2.0 tells you about it, and so
does one on 1.3.0-rc.1; once on 1.3.0, a server follows stable releases only.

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

1.3.0 は正式版で、下の変更は `v1.3.0-rc.1` からの差分です。rc.1 の後に足したマイグレーションはありません。`v1.2.0` から上げるなら 1.3.0-rc.1 の節も読んでください。マイグレーションが 6 本あるので、特に「1.2.0 から上げるとき」が要ります。候補版と違って 1.3.0 は GitHub Releases の Latest になり、GHCR の `latest` タグも付きます。1 行のインストーラが入れるのもこの版です。1.2.0 と 1.3.0-rc.1 のサーバはこの版を知らせます。1.3.0 に上げた後は正式版だけを追います。

### 変更

- リリースの run の Windows のインストーラの検査を、段のプロセスから切り離して動かすようにしました。締切は 540 秒です。検査が止まっても段は止まったままにならず、診断のログを残して失敗します。変わったのは配布物の作り方と確かめ方だけです。

### 修正

- ログイン名の入力欄で、前後に空白のある名前が止まらなくなりました。空白は見えないので、正しい名前を拒まれたように見えていました。サーバは以前から前後の空白を落としています。初回設定の画面も同じです。
- サーバの URL が無いときに `looptrack lease`・`looptrack memory`・`looptrack message` が示す例を、実行したコマンドのままにしました。以前は `looptrack issue …` と出て、そのままでは動きませんでした。

## [1.3.0-rc.1] - 2026-10-31

First release candidate for 1.3.0. It is published as a pre-release, so
`v1.2.0` stays the Latest release on GitHub Releases and keeps the `latest`
tag on GHCR. The changes below are relative to `v1.2.0`.

This version is about several sessions working on one project from different
machines or under different users. They can share memory and handoffs through
the server, send each other messages, hold work that runs only once at a time,
and see who else is running. Six migrations come with it, so read "Moving from
1.2.0" before you upgrade.

### Added

- Project memory (handoffs, decisions and caveats) now lives on the server,
  and concurrent writes lose nothing. `looptrack memory append` adds a section
  whatever the version, so two appends both survive.
  `looptrack memory replace --version N` rewrites the whole text only while N
  is the current version, and otherwise answers 409 `memory_version`. A
  `project` memory is read by every member and written by editors and admins.
  A `personal` memory belongs to its owner, and anyone else gets 404, an
  administrator included. Every write keeps a version with the user, the
  machine label and the session. Text that looks like a credential is refused
  without echoing the value. The REST routes are under
  `/api/v1/projects/{slug}/memory`: an append takes an `Idempotency-Key`
  header, a write can carry `written_at`, and the list reports `can_write`.
  The MCP tools are `list_memories`, `get_memory` and `write_memory`, and the
  web view is "Memory" above the board.
- The loop kit can keep the handoff in that memory. With
  `LOOPTRACK_LOOP_HANDOFF_BACKEND=server`, SessionStart injects the handoff and
  a list of summaries of the decisions and caveats, so a session on another
  machine or under another user starts from them.
  `LOOPTRACK_LOOP_MEMORIES_MAX_CHARS` caps the size, trimmed as in the file
  backend. `looptrack handoff append` adds a section, and
  `looptrack handoff compact --version N` writes nothing if the version you
  read is stale. The Stop guard looks for a version this session wrote after
  the work finished. When the server cannot be reached it only shows a notice,
  and `handoff append` and `compact` set the body aside locally. The next
  SessionStart, Stop or write sends it, and a resend never adds a section
  twice. `looptrack handoff spool` lists what is waiting.
- `looptrack memory import` brings `handoff.md`, `decision-*.md` and
  `caveat-*.md` from `.claude/memories/` into the server. A `> 要約:` line
  becomes the summary. An existing name is never overwritten. The result lists
  what was skipped and what was refused, and for a credential it gives only
  the line and the rule.
- The content of memory versions can now be purged for good, and its growth
  has limits. `looptrack memory purge` is for a project admin, a server
  administrator, or the owner of a personal memory. `looptrack purge-memory` is
  for the operator, reaches other users' personal memory, and only reports the
  count and size until you pass `--yes`. Both take `--version N` or
  `--all-versions`, plus a reason. The version row stays, the content answers
  404 `memory_version_purged`, and each purge is recorded in the append-only
  `memory_purges`. Appended text carries into later versions, so if the text of
  version N is still in a later one, the purge answers 409
  `memory_purge_text_remains` and deletes nothing; use `--all-versions` to
  remove a secret. Purging the current version moves the version on, so a
  replace based on an earlier read is refused. A memory keeps the content of at
  most 100 versions, the oldest going first.
  `looptrack settings memory-retention` sets a retention of up to 36500 days.
  The default, 0, means no limit, and the current version is never deleted.
  SQLite now runs with `secure_delete`, so deleted text is not left in the free
  space of the file. Copies in backups have to be removed from the backups.
- Sessions, machines and users can send each other short messages through the
  server. `looptrack message send` and the MCP tool `send_message` address the
  whole project (`--all`), one user (`--to`) or one session (`--to` with
  `--session`), up to 4 KiB. A message to the project reaches every member, and
  any other message only its recipient and its sender. With `--issue`, a
  comment stays on that issue as well. The loop hooks `session-start-messages`
  and `user-prompt-messages` put unread messages into the next turn, at most 10
  at a time and 500 characters each, and pass silently when the server cannot
  be reached. `LOOPTRACK_LOOP_MESSAGES=0` turns them off. Read with
  `looptrack message inbox`, MCP `read_inbox` or "Messages" above the board.
  Editors and admins can send, viewers cannot, and text that looks like a
  credential is refused. A message stops being shown after
  `message_retention_days` (30 by default; `looptrack settings message-retention`
  takes 0 for no limit, or up to 36500), but its row stays.
- Leases let a project hold work that can run only once at a time, such as a
  production deployment, a public pull request or a release tag.
  `looptrack lease acquire deploy.dev --purpose "..." --ttl 30m` takes a lease
  for 1 hour by default and 24 hours at most. If it is already held, the
  command exits with code 1 and names the holder, the purpose and the expiry;
  the REST answer is 409 `lease_held`. `acquire` prints a `lease_token`, and
  `extend` and `release` need that token or the same session. Any editor or
  admin can take a lease once it has expired, and can take a stuck one away
  with `looptrack lease break --reason`. The previous holder gets a message,
  and every action stays in a record. Holders show up in
  `looptrack issue summary`, MCP `project_summary` and "Leases" above the
  board. The REST routes are under `/api/v1/projects/{slug}/leases`, and the
  MCP tools are `list_leases`, `acquire_lease`, `extend_lease`, `release_lease`
  and `break_lease`.
- Members can see the sessions running in a project. `looptrack issue summary`,
  MCP `project_summary` and "Presence" above the board show each session's
  user, machine, kind of AI, branch, HEAD, worktree directory name and issues
  in progress. Hooks send this at SessionStart and Stop, and at most every 5
  minutes during a turn, without ever making the AI wait. A session leaves the
  list 15 minutes after it last sent, or at SessionEnd, and its row is deleted
  after 7 days. The absolute worktree path is never sent. The REST routes are
  `POST` and `DELETE /api/v1/projects/{slug}/presence`.
- The loop kit has a new SessionStart hook, `session-start-remote-sync`. It
  fetches at most once per `LOOPTRACK_LOOP_REMOTE_SYNC_INTERVAL` (10 minutes by
  default) and prints one line only when the current branch is behind, has
  diverged, or holds unpushed commits. After a failed or timed-out fetch it
  prints nothing, so silence does not prove you are in sync.

### Changed

- Transcript retention now has the same upper limit as messages and memory,
  36500 days, wherever it is set or read. A stored value above it is ignored
  and the default applies.

### Moving from 1.2.0

- Migrations 0011 to 0016 add the tables for all of the above. A MySQL app user
  with the minimum grants needs these:

  | Table | Grants |
  | -- | -- |
  | `memories`, `leases` | SELECT, INSERT, UPDATE |
  | `memory_versions`, `memory_purges`, `messages`, `message_reads`, `lease_events` | SELECT, INSERT |
  | `memory_bodies` | SELECT, INSERT, DELETE |
  | `session_presence` | SELECT, INSERT, UPDATE, DELETE |

  `looptrack grants check` shows what is missing, and `looptrack grants apply`
  grants it. `install.sh --upgrade` checks this and, if anything is missing,
  asks for the admin credentials on the terminal.
- On MySQL, run the `--upgrade` from a terminal. The automatic upgrade (the
  timer of `--auto-upgrade on`) doesn't replace a version with pending
  migrations, so it leaves the server on the version it has. With the minimum
  grants the app user can't create tables, so pass a connection that can in
  `LOOPTRACK_SETUP_MIGRATE_DSN` ("更新（--upgrade）" in `docs/server/DEPLOY.md`).
- Run `looptrack issue init` again in each project that uses the loop kit. It
  wires `session-start-messages`, `user-prompt-messages` and
  `session-start-remote-sync`. Presence goes over the existing wiring and needs
  no `init`.
- Upgrade the server before relying on the new CLI. Against an older server,
  `looptrack memory`, `message` and `lease` say the server does not support
  them.

---

1.3.0 の最初のリリース候補です。プレリリースとして公開するので、GitHub Releases の Latest と GHCR の `latest` タグは `v1.2.0` のままです。下の変更は `v1.2.0` からの差分です。

この版では別の端末や別の利用者のセッションが 1 つのプロジェクトで一緒に動けます。できるのは記憶と引き継ぎの共有・連絡・同時に 1 本しか動かせない作業の占有・ほかのセッションの確認です。マイグレーションが 6 本あるので、上げる前に「1.2.0 から上げるとき」を読んでください。

### 追加

- プロジェクト記憶（引き継ぎ・決定・注意）をサーバに置けるようになり、同時に書いても消えません。`looptrack memory append` は版を問わず節を足すので 2 つの追記はどちらも残ります。`looptrack memory replace --version N` が全文を置き換えるのは N が今の版のときだけで、違えば 409 `memory_version` を返します。`project` の記憶を読むのは参加者全員で書くのは editor と admin です。`personal` の記憶は持ち主のものなので、管理者を含むほかの利用者には 404 を返します。書くたびに利用者・端末のラベル・セッションを版に残します。資格情報の形の本文は値を出さずに拒みます。REST は `/api/v1/projects/{slug}/memory` の下にあります。追記は `Idempotency-Key` ヘッダを受け取り、書き込みには `written_at` を添えられます。一覧の応答には `can_write` が入ります。MCP のツールは `list_memories`・`get_memory`・`write_memory` で、画面はボードの上の「記憶」です。
- loop の kit が引き継ぎをこの記憶に置けるようになりました。`LOOPTRACK_LOOP_HANDOFF_BACKEND=server` にすると、SessionStart が引き継ぎと決定・注意の要約の一覧を注入します。別の端末や別の利用者のセッションも同じ内容から始められます。上限は `LOOPTRACK_LOOP_MEMORIES_MAX_CHARS` で、切り出し方は file の置き場と同じです。`looptrack handoff append` は節を足し、`looptrack handoff compact --version N` は読んだ版が古ければ何も書きません。Stop のガードは作業の完了より後にこのセッションが書いた版を探します。サーバに届かないときは注意だけを出し、`handoff append` と `compact` の本文は手元に退避します。次の SessionStart・Stop か次の書き込みが送り、送り直しても節は増えません。未送信は `looptrack handoff spool` で確かめられます。
- `looptrack memory import` で `.claude/memories/` の `handoff.md`・`decision-*.md`・`caveat-*.md` をサーバへ取り込めます。`> 要約:` の行は要約になります。既にある名前は上書きしません。結果には飛ばしたファイルと拒んだファイルが出て、資格情報のときは行と規則の語だけを示します。
- 記憶の版の本体を戻せない形で消せるようにし、増え方に上限を設けました。`looptrack memory purge` を使えるのはプロジェクトの admin・サーバの管理者・personal の持ち主です。運用者向けの `looptrack purge-memory` はほかの利用者の personal にも届き、`--yes` を付けるまでは数と大きさを示すだけです。どちらも `--version N` か `--all-versions` と理由を指定します。版の行は残り本体を読むと 404 `memory_version_purged` を返します。消した記録は追記専用の `memory_purges` に残ります。追記した本文は後の版に引き継がれるので、版 N の本文が後の版に残っていれば 409 `memory_purge_text_remains` で何も消しません。秘密を消すときは `--all-versions` を使ってください。今の版を消すと版が進むので、前に読んだ版からの置き換えは拒まれます。本体を持つ版は記憶 1 件につき 100 版までで、古い版から消えます。保持日数は `looptrack settings memory-retention` で 36500 日まで指定できます。既定の 0 は無期限です。どの設定でも今の版は消えません。SQLite は `secure_delete` で動くようになり、消した本文をファイルの空き領域に残しません。バックアップの中の本体はバックアップの側で消してください。
- セッション・端末・利用者の間でサーバ経由の短い連絡を送れます。`looptrack message send` と MCP の `send_message` の宛先はプロジェクト全員（`--all`）・利用者 1 人（`--to`）・セッション 1 本（`--to` と `--session`）で、本文は 4 KiB までです。プロジェクト宛ては参加者全員に届き、それ以外を読めるのは宛先と送り手だけです。`--issue` を付けるとそのイシューにコメントも残ります。loop の hook `session-start-messages` と `user-prompt-messages` が未読を次のターンに入れます。1 回に 10 件・1 件 500 文字までで、サーバに届かないときは何も出さずに通します。止めるには `LOOPTRACK_LOOP_MESSAGES=0` を指定します。読むのは `looptrack message inbox`・MCP の `read_inbox`・ボードの上の「連絡」です。送れるのは editor と admin だけです。資格情報の形の本文も拒みます。`message_retention_days` を過ぎた連絡は出なくなりますが行は残ります。既定は 30 日で、`looptrack settings message-retention` には 0（無期限）か 36500 日までの値を渡せます。
- 本番への反映・公開の PR・リリースのタグのように同時に 1 本しか動かせない作業を、期限つきで占有できます。`looptrack lease acquire deploy.dev --purpose "…" --ttl 30m` で取ります。期限は既定 1 時間・上限 24 時間です。取られていれば終了コード 1 で持ち主・目的・期限を出し、REST は 409 `lease_held` を返します。`acquire` が `lease_token` を出すので、`extend` と `release` にはその鍵か同じセッションが要ります。期限が切れた占有は editor と admin なら誰でも取れます。止まった占有も `looptrack lease break --reason` で外せます。外された者には連絡が届き、操作はすべて記録に残ります。持ち主は `looptrack issue summary`・MCP の `project_summary`・ボードの上の「占有」に出ます。REST は `/api/v1/projects/{slug}/leases` の下にあり、MCP のツールは `list_leases`・`acquire_lease`・`extend_lease`・`release_lease`・`break_lease` です。
- プロジェクトで動いているセッションを参加者が見られます。`looptrack issue summary`・MCP の `project_summary`・ボードの上の「在席」に、利用者・端末・AI の種類・ブランチ・HEAD・作業ツリーのディレクトリの名前・着手中のイシューが出ます。hook が SessionStart と Stop のほかターンの途中でも 5 分に 1 回まで送るので、AI を待たせません。最後に送ってから 15 分か SessionEnd で一覧から消え、行は 7 日で消えます。作業ツリーの絶対パスは送りません。REST は `POST`・`DELETE /api/v1/projects/{slug}/presence` です。
- loop の kit に SessionStart の hook `session-start-remote-sync` を足しました。`LOOPTRACK_LOOP_REMOTE_SYNC_INTERVAL`（既定 10 分）に 1 回まで fetch し、いまのブランチが遅れている・乖離している・push していないコミットを持つときだけ 1 行知らせます。fetch が失敗か時間切れなら何も出さないので、何も出ないことは同期している根拠になりません。

### 変更

- 会話記録の保持日数にも連絡と記憶と同じ 36500 日の上限が付きました。設定と読み出しのどちらでも効きます。保存された値が上限を超えていれば既定の値を使います。

### 1.2.0 から上げるとき

- マイグレーション 0011〜0016 が上の機能の表を足します。MySQL のアプリ用の利用者を最小権限にしているときは、次の権限が要ります。

  | 表 | 権限 |
  | -- | -- |
  | `memories`・`leases` | SELECT・INSERT・UPDATE |
  | `memory_versions`・`memory_purges`・`messages`・`message_reads`・`lease_events` | SELECT・INSERT |
  | `memory_bodies` | SELECT・INSERT・DELETE |
  | `session_presence` | SELECT・INSERT・UPDATE・DELETE |

  足りない権限は `looptrack grants check` で分かります。与えるのは `looptrack grants apply` です。`install.sh --upgrade` は足りないときに管理用の資格情報を端末で尋ねます。
- MySQL では `--upgrade` を端末で実行してください。自動の置き換え（`--auto-upgrade on` の timer）は未適用のマイグレーションがある版を置き換えないので、サーバは今の版のまま動きます。最小権限のアプリ用の利用者は表を作れません。表を作れる接続先を `LOOPTRACK_SETUP_MIGRATE_DSN` で渡します（`docs/server/DEPLOY.md` の「更新（--upgrade）」）。
- loop の kit を使うプロジェクトでは `looptrack issue init` をやり直してください。`session-start-messages`・`user-prompt-messages`・`session-start-remote-sync` が配線されます。在席は既にある配線で送るので `init` は要りません。
- 新しい CLI の機能を使う前にサーバを上げてください。古いサーバには `looptrack memory`・`message`・`lease` が対応していないと出ます。

## [1.2.0] - 2026-10-30

1.2.0 is a stable release. The changes below are relative to `v1.2.0-rc.1`,
and no migrations were added after it. If you upgrade from `v1.1.0`, read the
section for 1.2.0-rc.1 as well. Unlike the release candidate, 1.2.0 becomes the
Latest release on GitHub Releases and takes the `latest` tag on GHCR, so the
one-line installer installs it. A server on 1.1.0 tells you about it, and so
does one on 1.2.0-rc.1; once on 1.2.0, a server follows stable releases only.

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

1.2.0 は正式版で、下の変更は `v1.2.0-rc.1` からの差分です。rc.1 の後に足したマイグレーションはありません。`v1.1.0` から上げるなら 1.2.0-rc.1 の節も読んでください。候補版と違って 1.2.0 は GitHub Releases の Latest になり、GHCR の `latest` タグも付きます。1 行のインストーラが入れるのもこの版です。1.1.0 と 1.2.0-rc.1 のサーバはこの版を知らせます。1.2.0 に上げた後は正式版だけを追います。

### 修正

- Claude Code のサブエージェントのファイルのせいで、`looptrack session transcript push` が毎回終了コード 1 で終わることはなくなりました。Claude Code はサブエージェントが走っている間も `agent-<id>.meta.json` と `agent-<id>.prefix.json` に書き足し、終わったときに `"finished": true` を足します。まだ送っていないこれらのファイルは、その `meta.json` が `"finished": true` を持つか同じ `agent-<id>.jsonl` が 30 分以上更新されていないときだけ送ります。終わる前に送ると後で中身が変わるからです。送った後に変わった JSON のファイルは送り直さず、書き換えられたファイルにも数えません。出力では別の行に件数を出し、会話記録を送る hook もこれを失敗として記録しません。

## [1.2.0-rc.1] - 2026-10-28

First release candidate for 1.2.0. It is published as a pre-release, so
`v1.1.0` stays the Latest release on GitHub Releases and keeps the `latest`
tag on GHCR.
The changes below are relative to `v1.1.0`. The main additions tell
administrators about features that are off by default, and check whether the
reverse proxy in front lets a conversation transcript through. This version
adds no migrations.

### Added

- **The server tells administrators about a feature that is off by default
  and still off in every project.** Rules such as `session.transcripts`
  (added in 1.1.0) stay off after an upgrade, and until now nothing said so.
  When no project that isn't archived has such a rule on, the server writes a
  warning to its startup log and shows a notice at the top of
  `/admin/projects`, each with how to turn it on.
- **`looptrack features`** is a new server command. For each feature that is
  off by default it prints how many projects have it on, and how to turn it
  on when none do. The exit code is always 0.
- **`looptrack check-proxy [--url <base URL>]`** checks whether the reverse
  proxy in front lets one conversation transcript chunk through. It sends a
  32MiB body without credentials to the transcript route under
  `LOOPTRACK_PUBLIC_URL` plus `LOOPTRACK_BASE_PATH` from `.env`, and reports
  one of three results: enough, stopped by the proxy with HTTP 413, or
  could not tell. Nothing is stored, and the exit code is 0.
- install.sh runs `looptrack check-proxy` once the service is up, both on a
  fresh install and after `--upgrade`. After `--upgrade` it also runs
  `looptrack features`. A failing check prints a warning and the run goes on.
  `LOOPTRACK_LOCAL_MODE=1` skips the proxy check, and `--no-start` skips both.
- The summary response carries `session_transcripts`, the value of the
  project rule of that name.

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
- An HTTP 413 without a JSON error comes from the reverse proxy in front, not
  from looptrack. The CLI now says that the proxy stopped the request at its
  body size limit, that it never reached the server, and that only the
  server's administrator can fix it (with nginx, `client_max_body_size 33m`
  or more). It used to print only "HTTP 413". When the automatic transcript
  hook fails this way, the failure line in the session-start summary says the
  same.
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

1.2.0 のリリース候補の 1 つ目です。プレリリースとして公開するので、GitHub Releases の Latest と GHCR の `latest` タグは `v1.1.0` のままです。下の変更は `v1.1.0` からの差分です。中心は既定で切の機能を管理者に知らせることと、前段のリバースプロキシが会話記録を通すかを確かめることです。この版はマイグレーションを足しません。

### 追加

- **既定で切のままどのプロジェクトでも切の機能を、サーバが管理者に知らせます。** 1.1.0 で足した `session.transcripts` のようなルールは版を上げても切のままで、これまでは誰にも知らされませんでした。アーカイブしていないどのプロジェクトでも切なら、起動時のログに警告を残して `/admin/projects` の上にも知らせを出します。どちらにも入れ方を添えます。
- **`looptrack features`** はサーバの管理用の新しいコマンドです。既定で切の機能ごとに入のプロジェクトの数を出し、どこでも切なら入れ方も出します。終了コードはいつも 0 です。
- **`looptrack check-proxy [--url <基点>]`** は前段のリバースプロキシが会話記録の 1 チャンクを通すかを確かめます。`.env` の `LOOPTRACK_PUBLIC_URL` と `LOOPTRACK_BASE_PATH` の下の会話記録の経路へ 32MiB の本文を認証なしで送ります。結果は「足りている」「前段が HTTP 413 で止めた」「確かめられなかった」のどれかです。何も保存せず終了コードは 0 です。
- install.sh はサービスの起動を確かめた後に `looptrack check-proxy` を実行します。新しく入れたときと `--upgrade` の後の両方です。`--upgrade` の後には `looptrack features` も実行します。確かめが失敗しても注意を出して続けます。`LOOPTRACK_LOCAL_MODE=1` では前段の確かめを飛ばし、`--no-start` ではどちらも実行しません。
- summary の応答に、同じ名前のプロジェクト別ルールの値 `session_transcripts` を足しました。

### 変更

- 会話記録は MySQL のクライアントに付けたパスワードを送る前に伏せるようになりました。対象は `mysql`・`mysqldump`・`mysqladmin` などの `-p` につなげた値（`-p…`・`-p'…'`）と `--password=…`、それに `MYSQL_PWD=…` です。
  MySQL のクライアントでは `-p` の後に空白がある語は DB 名なので、伏せません。値の無い `--password` と大文字の `-P`（ポート）も残します。
  同じ規則で `user:…@tcp(…)` と `https://user:…@` のパスワード・`Authorization: Basic …`・大文字の変数名の `*_KEY=` の値も伏せます。GitHub（`ghp_`・`github_pat_`）・Slack（`xox?-`）・AWS の一時キー（`ASIA`）のトークンも対象です。
- 規則は共有なので、verify の出力・添付を送る前の検査・コメントの検査（`comment.reject_secret`）にも効きます。これらの形を含むコメントは拒否されます（ルールを切にしたプロジェクトでは注記を付けて保存します）。値を `***` に替えて送り直してください。
- 会話記録の保存を切にしているプロジェクトでは、`issue summary` と SessionStart で注入する要約がそのことを 1 行で知らせます。この端末に `LOOPTRACK_SESSION_TRANSCRIPTS=1` も無ければそれも要ることを同じ行で添えます。

### 修正

- プロジェクト別ルールが入で環境変数が無いときに、`LOOPTRACK_SESSION_TRANSCRIPTS=1` を案内する行が出るようになりました。クライアントはルールを送ったときの応答からしか覚えません。変数の無い端末は一度も送らないので、この行が出ませんでした。要約はルールをサーバから読みます。
- JSON の error を持たない HTTP 413 は、looptrack ではなく前段のリバースプロキシが返したものです。CLI はこれを「前段のリバースプロキシが本文の大きさの上限で止めた。サーバには届いていない。直せるのはサーバの管理者」と知らせます（nginx なら `client_max_body_size` を 33m 以上にします）。これまでは「HTTP 413」とだけ出ていました。会話記録を自動で送る hook がこれで失敗したときも、セッションの冒頭の要約の失敗の行が同じことを伝えます。
- `secret` や `token` のような語で終わる行の次の行が `=` や `:` で始まっていても、`issue attach` はテキストのファイルを止めなくなりました。添付の前の検査が 2 つの行を 1 つの一致としてつないでいたので、テスト名が `secret` で終わる `go test -v` のログを添付できませんでした。鍵と値はいまは同じ行の中だけで探します。verify の出力と会話記録のマスクとコメントの検査も同じ規則を使うので、これらも行をつながなくなりました。

### 文書

- サーバ版の利用者ガイドの「始め方」に、install.sh が表示する Nginx の例と各行が要る理由を載せた
  リバースプロキシの設定の節を足しました。会話記録のチャンクと添付のための `client_max_body_size 33m`
  もその 1 つです。確かめ方と Caddy の例もあります。

## [1.1.0] - 2026-10-27

1.1.0 is a stable release. The changes below are relative to `v1.1.0-rc.1`,
and no migrations were added after it. If you upgrade from `v1.0.2`, read the
section for 1.1.0-rc.1 as well, starting with "Moving from 1.0.2". Unlike the
release candidate, 1.1.0 becomes the Latest release on GitHub Releases and
takes the `latest` tag on GHCR, so the one-line installer installs it. A
server on 1.0.2 tells you about it, and so does one on 1.1.0-rc.1; once on
1.1.0, a server follows stable releases only.

One change needs your own hands. The nginx example that install.sh prints now
sets `client_max_body_size 33m;`, and the Caddy example in DEPLOY.md sets
`max_size 33MiB`, so a transcript chunk of the default limit (32MiB) gets
through. A proxy you set up from the old `20m` / `20MiB` example keeps its old
limit. If you use transcripts, change it yourself.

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
- The nginx example that install.sh prints sets `client_max_body_size 33m;`
  (it was `20m`), so a transcript chunk of the default limit (32MiB) gets
  through. The Caddy example in DEPLOY.md now sets `max_size 33MiB` (it was
  `20MiB`) for the same reason. A proxy already set up from the old example
  still needs the change described under "Moving from 1.0.2" in 1.1.0-rc.1.

---

1.1.0 は正式版で、下の変更は `v1.1.0-rc.1` からの差分です。rc.1 の後に足したマイグレーションはありません。`v1.0.2` から上げるなら 1.1.0-rc.1 の節も読み、まず「1.0.2 から上げるとき」を確かめてください。候補版と違って 1.1.0 は GitHub Releases の Latest になり、GHCR の `latest` タグも付きます。1 行のインストーラが入れるのもこの版です。1.0.2 と 1.1.0-rc.1 のサーバはこの版を知らせます。1.1.0 に上げた後は正式版だけを追います。

運用者が手で直すものが 1 つあります。install.sh が示す nginx の例を `client_max_body_size 33m;` に、DEPLOY.md の Caddy の例を `max_size 33MiB` にしました。既定の上限（32MiB）の会話記録のチャンクが通る値です。前の `20m`・`20MiB` の例を写したプロキシは古い上限のまま残ります。会話記録を使うなら自分で直してください。

### 修正

- Windows で置いた会話記録のパスに `'` を含むとき（`C:\Users\O'Brien` のようなホーム）は、`looptrack session transcript pull` が出す Claude Code の再開のコマンドで、パスの代わりに新しいセッション ID を渡します（`claude --resume <ID> --fork-session`）。そのパスは 1 つの引用で PowerShell と Git Bash の両方を満たせません。ID なら引用が要りません。ほかのパスとほかの OS では出力は変わりません。
- 会話記録の自動送信を入れたのに Stop・SessionEnd の hook が配線されていないプロジェクトに、そのことを知らせるようにしました。1.0.2 以前の `looptrack issue init` で入れたまま CLI だけを置き換えるとこの状態になります。`issue summary` と SessionStart で注入する要約は、これまで「自動送信: 入」と出していた行で `looptrack issue init` のやり直しを案内します。
- install.sh が示す nginx の例を `client_max_body_size 33m;` にしました（これまでは `20m`）。既定の上限（32MiB）の会話記録のチャンクが通ります。DEPLOY.md の Caddy の例も `max_size 33MiB` にしました（これまでは `20MiB`）。前の例を写した設定は 1.1.0-rc.1 の「1.0.2 から上げるとき」のとおりに直す必要があります。

## [1.1.0-rc.1] - 2026-10-27

First release candidate for 1.1.0. It is published as a pre-release, so
`v1.0.2` stays the Latest release on GitHub Releases and keeps the `latest`
tag on GHCR.
The changes below are relative to `v1.0.2`. The main addition is working on
one project from several machines: an AI session leaves a session digest on
the issue it holds, and a project can let each user carry the raw transcript
to another machine of their own. Comments that look like they carry a
credential are now rejected by default. This version adds migrations 0009
and 0010, and a MySQL app user with the minimum grants needs new ones. If you
upgrade a server from 1.0.2, read "Moving from 1.0.2" first.

### Added

- **Session digests.** A comment whose first line starts with `セッション要約:`
  or `Session digest:` is a session digest: a short record an AI session
  leaves on the issue it holds (what was asked, what was decided, where it
  stopped) so that a session on another machine can pick the work up. The
  server checks the header (a machine label, then `branch:`, `head:` and
  `ai:` within the first 8 lines), rewrites the machine-specific paths the
  client reports in `path_hints` to `./`, `~` and `<machine-local>`, caps the
  body at 16 KiB, and rejects a body that looks like it carries a credential
  (422 `comment_secret`, naming only the line and the rule). The rule lives in
  one place and applies to REST, MCP (`add_comment`) and the CLI alike. A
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
  Migration 0010 adds `transcript_locks` (one row per user;
  `deploy/grants.sql` gains its SELECT/INSERT/UPDATE line, so run
  `looptrack grants` again). An append now renames and fsyncs the body before
  its transaction opens, and no longer locks the `users` row. On MySQL,
  appends and purges of one user's transcripts take turns on that user's
  `transcript_locks` row instead, so logins, language saves and token or
  session issuance for that user no longer wait behind an append. SQLite runs
  one write transaction at a time anyway; there the change only shortens the
  append's transaction.
  Removing a body (a purge, `purge-transcripts`, `repair-transcripts
  --apply`, or the cleanup after a rejected append) no longer races an append
  of the same content in another process (a second server, or
  `purge-transcripts` beside the server): an append leaves a marker in the
  store's `.tmp` from placing the body until its record commits, and removal
  moves the body aside, then puts it back if it finds such a marker or a new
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
- **Removing an attachment body no longer races another process placing the
  same body.** The orphan cleanup of `repair-attachments --apply` and an
  admin purge now remove bodies the same guarded way as transcripts: an attach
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

- This version adds migration 0009 (`transcripts`, `transcript_chunks` and
  `transcript_purges`) and migration 0010 (`transcript_locks`). A MySQL app
  user with the minimum grants needs SELECT and INSERT on the first three,
  and SELECT, INSERT and UPDATE on `transcript_locks`. After the migration,
  `--upgrade` checks the grants on every table and, if any are missing, asks
  for the admin credentials on the terminal and grants them again.
  `looptrack grants check` shows what is missing, and `looptrack grants apply`
  grants it.
- On MySQL, run the `--upgrade` from a terminal. The automatic upgrade (the
  timer of `--auto-upgrade on`) doesn't replace a version that adds
  migrations on MySQL, so it leaves the server on 1.0.2. With the minimum
  grants the app user can't create the new tables, so pass a connection that
  can in `LOOPTRACK_SETUP_MIGRATE_DSN` ("更新（--upgrade）" in
  `docs/server/DEPLOY.md` shows how to pass it through `sudo`).
- A server set up with `looptrack setup` alone runs `looptrack migrate` by
  hand, as before. With MySQL and the minimum grants, run
  `looptrack grants check` after it and `looptrack grants apply` if anything
  is missing, then start the server.
- Transcripts need a directory of their own. On a systemd server,
  `install.sh --upgrade` adds `LOOPTRACK_TRANSCRIPT_DIR` to `.env`. A
  `compose.yaml` written by an earlier `setup` has no such line: with SQLite
  the store falls to `/data/transcripts` next to the database, and with MySQL
  you add `LOOPTRACK_TRANSCRIPT_DIR: /data/transcripts` to the `environment`
  of `services.looptrack` (the `./data:/data` volume is needed too; see
  "会話記録の置き場" in `docs/server/DEPLOY.md`) and run `docker compose up -d`.
  Without a directory
  the server runs and only transcripts are unavailable. Nothing is sent until
  a project turns on `session.transcripts`.
- If you turn transcripts on, raise the body limit of the proxy in front
  above the chunk limit (32MiB by default; `client_max_body_size 33m;` in
  nginx). The nginx example that install.sh prints still sets `20m`, the
  attachment limit.
- Back up the transcript directory after the database, as with attachments.
  The backup that `--upgrade` takes doesn't include it.
- Comments are now checked for secrets by default. A project that wants the
  old behavior sets `"comment": {"reject_secret": false}`; such a comment is
  then stored with a notice.
- Update the server before clients send session digests. A server up to
  1.0.2 doesn't know the `path_hints` that `looptrack session digest` sends
  and refuses the comment with 400 (`invalid_json`). `session transcript`
  needs this version on the server too.
- Once this version has migrated the database, 1.0.2 refuses to start on
  it. To go back, restore the backup taken before the upgrade.
- A project set up with the `looptrack issue init` of 1.0.2 or earlier has no
  wiring for the transcript hook (Stop and SessionEnd of Claude Code and
  Codex). Replacing `looptrack` alone doesn't add it, and neither the summary
  nor the server's notice tells you. To send transcripts automatically, run
  `looptrack issue init --project <slug> --url <server URL> --agent <agent>`
  once more in each project with the new `looptrack`. Session digests and a
  manual `session transcript push` work without it.

---

1.1.0 のリリース候補の 1 つ目です。プレリリースとして公開するので、GitHub Releases の Latest と GHCR の `latest` タグは `v1.0.2` のままです。下の変更は `v1.0.2` からの差分です。中心は 1 つのプロジェクトを複数の端末で進める機能です。AI のセッションは持っているイシューにセッション要約を残せます。プロジェクトで有効にすれば、利用者は会話記録そのものを自分の別の端末へ運べます。資格情報らしい文字列を含むコメントは、既定で拒否するようになりました。この版はマイグレーション 0009 と 0010 を足すので、MySQL のアプリ用の利用者を最小権限にしているなら新しい権限が要ります。1.0.2 のサーバを上げるなら、先に「1.0.2 から上げるとき」を読んでください。

### 追加

- **セッション要約。** 先頭が `セッション要約:` か `Session digest:` のコメントはセッション要約として扱います。AI のセッションが、持っているイシューに残す短い記録（頼まれたこと・決めたこと・どこまで進んだか）で、別の端末のセッションが続きから取れるようにするものです。サーバは見出し（端末のラベルと、8 行目までの `branch:`・`head:`・`ai:`）を確かめ、クライアントが `path_hints` で伝えた端末固有のパスを `./`・`~`・`<machine-local>` に書き換え、本文を 16 KiB に制限し、資格情報らしい文字列を含む本文を拒否します（422 `comment_secret`。理由には行番号と規則の語だけを出します）。規則は 1 か所にあり、REST・MCP（`add_comment`）・CLI のどれから送っても同じです。状態変更のコメントには載せられません（422 `digest_on_status`）。印の無いコメントには手を加えません。
- **`looptrack issue attachment get <添付ID> [--out PATH]`** で添付を手元に落とせます。サーバが記録した SHA-256 と照合し、既にあるファイルは上書きせず、サーバが送る名前は最後の要素だけを使い、消去済みの添付は終了コード 1 で断ります。

- **`looptrack session digest <ID> [-|<ファイル>]` と `looptrack session pull <ID>`。** `digest` はセッション要約をコメントとして送ります。本文に無い見出しの行（印と端末のラベル。ラベルは `LOOPTRACK_MACHINE_LABEL` かホスト名。`branch:`・`head:`・`ai:`）を埋め、端末固有のパスを `path_hints` で伝え、拒否されたときは行番号と規則の語だけを出します。`pull` はイシューの最新の要約を `.claude/.looptrack-work/<ID>-digest.md` に書いて表示します。
- **`summary` と `next` が、着手中のイシューごとに最新の要約を載せます**（`latest_digest`: 抜粋・端末のラベル・経過・セッション・別のセッションのものか）。CLI・SessionStart の hook・MCP の `project_summary` / `next` は別のセッションが書いた要約を表示するので、別の端末のターミナルは前の端末が残した文脈から始められます。

- **引き継ぎの backend `issue`**（loop kit・`LOOPTRACK_LOOP_HANDOFF_BACKEND=issue`）。Stop のガードが、このセッションが In Progress にしているイシューのすべてに、最後の完了の印より新しい自分の要約があるかを確かめます。無ければ 1 回だけ差し戻し、`looptrack session digest <ID> -` のコマンドを示します。サーバに届かないときは注記を出して通します（fail-open）。summary の応答は、In Progress の各項目に、要求したセッションが着手したものかを `own_session` で示すようになりました。
- **プロジェクト別ルール `session.digest_required`**（既定 off）。on にすると、引き継ぎの backend に関わらず Stop のガードが新鮮な要約を求めます。サーバはこのルールで何も拒否しません。hook は値を summary の応答（`session_digest_required`）から読みます。読むのは backend 自身の判定の後で、hook に残った時間の範囲だけです。

- **`looptrack issue attach` が書庫の中を見ます。** gzip・zip・tar（`.tar.gz` / `.tgz` を含む。入れ子は 2 段まで）をメモリ内で展開し、テキストの要素にふつうのファイルと同じ秘密の検査を当てます。1 件でも当たれば添付全体を止め、書庫・要素・行・規則だけを示します（値は出しません）。展開には上限（展開後 64 MiB・要素 10,000）があり、超えた書庫・深い入れ子・壊れた書庫や暗号化された書庫も送りません。ほかのバイナリ形式はこれまでどおり検査せずに送ります（ガイドに明記）。
- **会話記録の探索が `CLAUDE_CONFIG_DIR` と `CODEX_HOME` を見ます**（トークンの計測・auto-memory の引き継ぎの backend・セッション要約の path_hints）。

- **会話記録を端末間で運ぶ機能の下準備**（DESIGN §2-5 / §9-8）。マイグレーション 0009 で利用者ごとの会話記録の置き場の表（`transcripts`・`transcript_chunks`・`transcript_purges`。追記専用。`deploy/grants.sql` に SELECT / INSERT の行）と設定 `transcript_max_chunk_bytes` / `transcript_max_user_bytes` / `transcript_retention_days`（既定 32 MiB・2 GiB・90 日）を足しました。プロジェクト別ルール `session.transcripts`（既定 off）を認識し `guide` に載せます。トークンの計測は、Codex が `.jsonl.zst` に圧縮した rollout を黙って無視せず、読まなかった件数を知らせます。
  マイグレーション 0010 で `transcript_locks`（1 利用者 1 行。`deploy/grants.sql` に SELECT / INSERT / UPDATE の行。`looptrack grants` を流し直してください）を足しました。追記は本体の rename と fsync をトランザクションの前に済ませ、`users` の行を握らなくなりました。MySQL では、同じ利用者の会話記録の追記と消去がその利用者の `transcript_locks` の行で順番を待つので、その利用者のログイン・言語の保存・トークンやセッションの発行が追記を待ちません。SQLite はもともと書き込みのトランザクションを 1 つずつ実行するので、変わるのは追記のトランザクションが短くなることだけです。本体を消す処理（消去・`purge-transcripts`・`repair-transcripts --apply`・拒まれた追記の片付け）は、別のプロセス（2 つ目のサーバや、サーバの隣で動かす `purge-transcripts`）で同じ内容を追記している途中の本体を消さなくなりました。追記は本体を置いてから記録を確定するまで置き場の `.tmp` に印を置き、消す側は本体を脇へ外してから、その印か新しい参照があれば本体を戻します。追記は本体を置いてから 10 分以内に記録を確定しなければならず、越えたら記録せずに失敗します。`repair-transcripts --apply` は、途中で止まった削除や追記が `.tmp` に残したものも拾います。外したまま残った本体は、本体のパスが空いていて中身が合えば戻し（その後はふつうの規則で扱う）、そうでなければ捨て（外して 1 時間を過ぎたものだけ。ほかで動いている削除には触れない）、1 時間より古い印を消します。消去の途中の本体をこの検査が戻したときは、消去は黙って残さず、消せなかった本体として知らせます。件数は出力の 1 行に出ます。`purge-transcripts` は割り込み（Ctrl-C・SIGTERM）を受けると、消している途中の本体を片付けてから止まります。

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
- **添付の本体を消す処理が別のプロセスで同じ本体を置いている途中の添付の本体を消さなくなりました。** 対象は `repair-attachments --apply` の孤児の片付けと管理者の消去で、会話記録と同じ手順で消します。添付は本体を置いてから記録を確定するまで置き場の `.tmp` に印を置き、消す側はその印か新しい参照を見つけたら本体を戻します。`repair-attachments` は途中で止まった削除が `.tmp` に残した本体も数えます。`--apply` を付ければそれを戻すか捨てて 1 時間より古い印も消します。添付は本体をトランザクションの前に置くようにしました。置いてから 10 分以内に記録を確定できなければ、記録せずに失敗します。
- **Windows で、Codex の会話記録の探索が同じスレッドの古い rollout を選ばなくなりました。** Windows はファイルの更新時刻の刻みが粗く、続けて書いた 2 つの rollout の更新時刻がそろうことがあります。そのとき探索は一覧で先に出たほうを取り、古い rollout を返すことがありました。いまは名前の時刻が新しいほうを選びます。効くのはトークンの計測と `session transcript push` です。
- **Windows で、ほかの要求が保存した資格情報を読んでいてもログインの更新が失敗しなくなりました。** Windows は読み取りのために開かれているファイルを置き換えられません。そのため hook とコマンドが同時に更新すると、新しいトークンの保存が「Access is denied」で失敗することがありました。次の要求は古い更新トークンを使い直し、サーバに拒否されていました。いまは読み手がファイルを閉じるまで最大 2 秒待って保存します。
- **脆弱性が見つかった依存を上げました。** 課題管理表とトークンの集計の xlsx を作る excelize を、GO-2026-6688 と GO-2026-6684 が直った v2.11.1-0.20260915055537-22f76f9acb94 にしました。この版はタグの無い版（Go の擬似版）です。excelize が使う golang.org/x/net は v0.60.0 に上げています。
- **`looptrack --help` の一覧に実装のサブコマンドがすべて載ります。** `session transcript`・`grants check`・`project rename|archive|unarchive`・`project guide set|show|clear` が抜けていたので足しました。日本語と英語の両方を直しています。

### 1.0.2 から上げるとき

- この版はマイグレーション 0009（`transcripts`・`transcript_chunks`・`transcript_purges`）と 0010（`transcript_locks`）を足します。MySQL のアプリ用の利用者を最小権限にしているなら、前の 3 つの表の SELECT・INSERT と、`transcript_locks` の SELECT・INSERT・UPDATE が要ります。`--upgrade` は migrate の後に全部の表の権限を確かめ、足りなければ管理用の資格情報を端末で尋ねて与え直します。足りない権限は `looptrack grants check` で分かります。与えるのは `looptrack grants apply` です。
- MySQL では `--upgrade` を端末で実行してください。自動の置き換え（`--auto-upgrade on` の timer）は、MySQL でマイグレーションを足す版を置き換えません。サーバは 1.0.2 のまま残ります。最小権限のアプリ用の利用者は新しい表を作れないので、表を作れる接続先を環境変数 `LOOPTRACK_SETUP_MIGRATE_DSN` で渡します。`sudo` を通す渡し方は `docs/server/DEPLOY.md` の「更新（--upgrade）」にあります。
- `looptrack setup` だけで立ち上げたサーバはこれまでどおり `looptrack migrate` を手で実行します。MySQL を最小権限で使うならその後に `looptrack grants check` を実行します。足りなければ `looptrack grants apply` で与えてから起動します。
- 会話記録には専用の置き場が要ります。systemd のサーバなら `install.sh --upgrade` が `.env` に `LOOPTRACK_TRANSCRIPT_DIR` を足します。以前の `setup` が書いた `compose.yaml` にはこの行がありません。SQLite なら DB の隣の `/data/transcripts` に決まります。MySQL なら `services.looptrack` の `environment` に `LOOPTRACK_TRANSCRIPT_DIR: /data/transcripts` を足して `docker compose up -d` を実行します。`./data:/data` の volume も要ります（`docs/server/DEPLOY.md` の「会話記録の置き場」）。置き場が無くてもサーバは動き、会話記録だけが使えません。プロジェクトが `session.transcripts` を入れるまでは何も送られません。
- 会話記録を使うなら、前段のプロキシの本文の上限をチャンクの上限（既定 32MiB）より大きくします。nginx なら `client_max_body_size 33m;` です。install.sh が示す nginx の例は添付の上限の `20m` のままです。
- 会話記録の置き場も添付と同じく DB の後に控えます。`--upgrade` が取る控えには入りません。
- コメントには既定で秘密の検査がかかります。これまでの動きのままにしたいプロジェクトは `"comment": {"reject_secret": false}` を設定します。当たったコメントは注記つきで保存されます。
- クライアントがセッション要約を送る前に、サーバを更新してください。1.0.2 までのサーバは `looptrack session digest` が送る `path_hints` を知らず、そのコメントを 400（`invalid_json`）で拒否します。`session transcript` もサーバにこの版が要ります。
- この版が DB を移行した後は 1.0.2 はその DB では起動しません。戻すときは更新の前に取った控えを戻してください。
- 1.0.2 以前の `looptrack issue init` で入れたプロジェクトには、会話記録を自動で送る hook（Claude Code と Codex の Stop・SessionEnd）の配線がありません。`looptrack` を置き換えるだけでは配線は増えず、summary もサーバの案内もそれを知らせません。自動で送るなら、新しい `looptrack` で `looptrack issue init --project <slug> --url <サーバの URL> --agent <AI>` を各プロジェクトでもう一度実行してください。セッション要約と手で打つ `session transcript push` は配線が無くても使えます。

## [1.0.2] - 2026-10-06

1.0.2 is a stable release. The changes below are relative to `v1.0.1`,
and this version adds no migrations.

### Added

- **The web UI links to the user guide.** "Guide" sits below "Account
  settings" in the user menu and opens the guide website in a new tab. The
  link goes to the pages for the version the server runs, at
  `https://howashoji.github.io/Looptrack/<version>/`. Release candidates get
  their own pages too. When the page language is Japanese, `ja/` is added. A build
  whose version is not a release tag opens `latest/`.

### Docs

- Updated the documentation.

---

1.0.2 は正式版で、下の変更は `v1.0.1` からの差分です。この版にマイグレーションはありません。

### 追加

- **Web 画面から利用者ガイドを開けます。** 利用者メニューの「アカウント設定」の次に「ガイド」が付き、ガイドの Web サイトを新しいタブで開きます。行き先はサーバが動いている版のページで、URL は `https://howashoji.github.io/Looptrack/<版>/` です。リリース候補の版も同じです。画面の言語が日本語なら `ja/` が付きます。版がリリースのタグの形でない手元のビルドは `latest/` を開きます。

### 文書

- ドキュメントを最新に更新しました。

## [1.0.1] - 2026-10-05

1.0.1 is a stable release with the same contents as 1.0.1-rc.1. Nothing
changed after that release candidate, so the changes below are relative to
`v1.0.0`. Unlike the release candidate, 1.0.1 becomes the Latest release on
GitHub Releases and takes the `latest` tag on GHCR. The one-line installer
installs it, and a server on 1.0.0 tells you about it. For a running server,
the one change is a newer SQLite driver. A server that stores its data in
MySQL does not use that driver.

### Changed

- **The SQLite driver goes up to `modernc.org/sqlite` 1.60.1.** It is what a
  server that keeps its data in SQLite (`LOOPTRACK_DSN=sqlite:<file>`) reads
  and writes the database with. It moved up from 1.59.0, and
  `modernc.org/libc` from 1.75.7 to 1.77.1. The new driver ships its own list
  of third-party licenses (`LICENSE-3RD-PARTY.md`), and `NOTICE` carries
  it in full.
- Contributors: `deploy/public-scan.sh` reads its list of internal names
  from outside the published tree. In a clone of the public repository the
  list is not there, so the scan prints one line saying it skipped that check
  and goes on with the others. The check for issue IDs still runs.
  `CONTRIBUTING.md` describes it.

### Moving from 1.0.0 / 1.0.1-rc.1

- This version adds no migrations.
- A server on 1.0.0 shows the new version in a banner at the top of the web
  UI for admins, in `looptrack doctor` and in the startup log. The upgrade is one line:
  `curl -fsSL https://raw.githubusercontent.com/howashoji/looptrack/main/deploy/install.sh | sudo sh -s -- --upgrade`.
  With `--auto-upgrade on`, the daily timer replaces the server by itself.
  There are no migrations, so that includes servers on MySQL.
- A server on 1.0.1-rc.1 already runs the same contents. It follows release
  candidates as well, so it tells you about 1.0.1 too, and the same
  `--upgrade` takes it there. Once on 1.0.1, it follows stable releases only;
  set `LOOPTRACK_UPDATE_CHANNEL=prerelease` to keep seeing release candidates.

---

1.0.1 は正式版で、中身は 1.0.1-rc.1 と同じです。その候補版の後に変更は無く、下の変更は `v1.0.0` からの差分になります。候補版と違うのは公開のされ方です。1.0.1 は GitHub Releases の Latest になり、GHCR の `latest` タグも付きます。1 行のインストーラが入れるのはこの版で、1.0.0 のサーバもこの版を知らせます。動いているサーバにとっての変更は、SQLite のドライバが新しくなったことだけです。データを MySQL に置くサーバは、このドライバを使いません。

### 変更

- **SQLite のドライバを `modernc.org/sqlite` 1.60.1 に上げました。** データを SQLite に置くサーバ（`LOOPTRACK_DSN=sqlite:<ファイル>`）は、このドライバで DB を読み書きします。前の版は 1.59.0 です。あわせて `modernc.org/libc` も 1.75.7 から 1.77.1 に上がりました。新しいドライバには第三者のライセンスの一覧（`LICENSE-3RD-PARTY.md`）が付いています。`NOTICE` にもその全文を収めました。
- 開発に加わる人向け: `deploy/public-scan.sh` は内部の名前の一覧を公開物の外から読みます。公開リポジトリの clone にはこの一覧が無いので、検査はその項目を飛ばしたことを 1 行出して残りの項目を続けます。イシューの ID の検査はこれまでどおり。説明は `CONTRIBUTING.md` にあります。

### 1.0.0 / 1.0.1-rc.1 から上げるとき

- この版にマイグレーションはありません。
- 1.0.0 のサーバは管理画面の上部の帯・`looptrack doctor`・起動時のログでこの版を知らせます。上げるときの 1 行は `curl -fsSL https://raw.githubusercontent.com/howashoji/looptrack/main/deploy/install.sh | sudo sh -s -- --upgrade` です。`--auto-upgrade on` にしたサーバでは 1 日 1 回の timer が自分で置き換えます。マイグレーションが無いので MySQL のサーバも同じです。
- 1.0.1-rc.1 のサーバは既に同じ中身で動いています。リリース候補も追う設定なので 1.0.1 も知らせ、同じ `--upgrade` で上がります。1.0.1 に上げた後は正式版だけを追います。リリース候補も見続けたいときは `LOOPTRACK_UPDATE_CHANNEL=prerelease` を設定してください。

## [1.0.1-rc.1] - 2026-10-05

First release candidate for 1.0.1, relative to `v1.0.0`. Because it comes
after 1.0.0, it is published as a pre-release: `v1.0.0` stays the Latest
release on GitHub Releases and keeps the `latest` tag on GHCR, so the one-line
installer still installs 1.0.0. For a running server, the one change is a newer
SQLite driver. A server that stores its data in MySQL does not use that driver.

### Changed

- **The SQLite driver goes up to `modernc.org/sqlite` 1.60.1.** It is what a
  server that keeps its data in SQLite (`LOOPTRACK_DSN=sqlite:<file>`) reads
  and writes the database with. It moved up from 1.59.0, and
  `modernc.org/libc` from 1.75.7 to 1.77.1. The new driver ships its own list
  of third-party licenses (`LICENSE-3RD-PARTY.md`), and `NOTICE` carries
  it in full.
- Contributors: `deploy/public-scan.sh` reads its list of internal names
  from outside the published tree. In a clone of the public repository the
  list is not there, so the scan prints one line saying it skipped that check
  and goes on with the others. The check for issue IDs still runs.
  `CONTRIBUTING.md` describes it.

### Moving from 1.0.0

- This version adds no migrations.
- A server on 1.0.0 follows stable releases and does not tell you about this
  release candidate. To try it, upgrade to it by version:
  `curl -fsSL https://raw.githubusercontent.com/howashoji/looptrack/main/deploy/install.sh | sudo sh -s -- --upgrade --version v1.0.1-rc.1`.
  Set `LOOPTRACK_UPDATE_CHANNEL=prerelease` if you want the new-version notice
  to include release candidates.

---

1.0.1 のリリース候補の 1 つ目で、下の変更は `v1.0.0` からの差分です。1.0.0 の後に出す版はプレリリースとして公開します。GitHub Releases の Latest と GHCR の `latest` タグは `v1.0.0` のままです。1 行のインストーラも 1.0.0 を入れます。動いているサーバにとっての変更は、SQLite のドライバが新しくなったことだけです。データを MySQL に置くサーバは、このドライバを使いません。

### 変更

- **SQLite のドライバを `modernc.org/sqlite` 1.60.1 に上げました。** データを SQLite に置くサーバ（`LOOPTRACK_DSN=sqlite:<ファイル>`）は、このドライバで DB を読み書きします。前の版は 1.59.0 です。あわせて `modernc.org/libc` も 1.75.7 から 1.77.1 に上がりました。新しいドライバには第三者のライセンスの一覧（`LICENSE-3RD-PARTY.md`）が付いています。`NOTICE` にもその全文を収めました。
- 開発に加わる人向け: `deploy/public-scan.sh` は内部の名前の一覧を公開物の外から読みます。公開リポジトリの clone にはこの一覧が無いので、検査はその項目を飛ばしたことを 1 行出して残りの項目を続けます。イシューの ID の検査はこれまでどおり。説明は `CONTRIBUTING.md` にあります。

### 1.0.0 から上げるとき

- この版にマイグレーションはありません。
- 1.0.0 のサーバは正式版だけを追うので、このリリース候補を知らせません。試すなら版を指定して上げてください: `curl -fsSL https://raw.githubusercontent.com/howashoji/looptrack/main/deploy/install.sh | sudo sh -s -- --upgrade --version v1.0.1-rc.1`。新しい版の知らせにリリース候補も含めたいときは、`LOOPTRACK_UPDATE_CHANNEL=prerelease` を設定します。

## [1.0.0] - 2026-10-03

1.0.0 is the first release that is not a release candidate. The changes below
are relative to `v1.0.0-rc.5`; "What 1.0.0 ships" at the end of this section
is an overview of the whole server and CLI, and the sections of the release
candidates below record what changed between them. The biggest change since
rc.5 is evidence: issues can carry attached files, and closing an issue that
has verify commands needs one by default. If you upgrade a server from rc.5,
read "Moving from 1.0.0-rc.5" first. A MySQL app user with the minimum grants
needs new ones.

### Added

- **Attach evidence files to an issue.** Test output, screenshots and
  generated reports can be attached to an issue as files and kept on the
  server, with who attached them and when. From the CLI, use
  `looptrack issue attach <ID> <file>...`, or `--attach <file>` on
  `issue comment` and `issue verify`; `verify --attach-output` puts the full,
  untruncated output on the verify record. `verify --list` and `--last` can't
  be combined with `--attach` or `--attach-output`; the CLI says so and sends
  nothing. The MCP tools take no files, so an
  agent sends them with the CLI and passes the IDs in `attachments` of
  `report_verify` or `add_comment`, and `get_issue` lists them. In the browser
  the comment box takes a file you pick, drop or paste, and the drawer lists
  the attachments and shows images in place. The REST API gains
  `POST /api/v1/issues/{id}/attachments` (the body is the file, the name goes
  in `X-Looptrack-Filename`), `GET /api/v1/issues/{id}/attachments`,
  `GET /api/v1/attachments/{id}` and `POST /api/v1/attachments/{id}/purge`.
  The CLI refuses to send a text file that looks like it holds a secret, since
  the server can't mask it. Attachments can't be deleted; an administrator
  purges the file itself on the new admin page `/admin/attachments`, which
  also sets the limits (20MiB per file and 1GiB per project by default) and
  shows the usage per project.
- Attachments live on disk, so backups come in two parts. The records
  go into the database (migration 0007 adds `attachments` and
  `attachment_purges`, and `deploy/grants.sql` gives the app user SELECT and
  INSERT on both) and the files into a directory: `LOOPTRACK_ATTACH_DIR`, else
  `$STATE_DIRECTORY/attachments`, else `attachments` next to a SQLite
  database. With none of them, the server runs and only attachments are
  unavailable. install.sh adds
  `LOOPTRACK_ATTACH_DIR='/var/lib/looptrack/attachments'` to `.env` on install
  and on `--upgrade`. The compose.yaml from `looptrack setup` now mounts
  `./data:/data` with MySQL too and sets `/data/attachments`; a MySQL
  compose.yaml written by an earlier setup has no writable volume, so
  `--upgrade` leaves it alone and prints what to do: add `- ./data:/data` to
  the volumes and `LOOPTRACK_ATTACH_DIR: /data/attachments` to the
  environment, create `data` owned by 65534:65534, and run
  `docker compose up -d`. Until then only attachments are unavailable. Back up the database first and
  the attachment directory second. The backup `--upgrade` takes doesn't include
  attachments. `looptrack export` writes the attachment files to
  `<slug>/attachments/<sha256>` and a manifest to `<slug>/attachments.json`
  (file name, size, SHA-256, author, time, issue, and the comment or verify
  record it was attached to), and `looptrack verify-files` checks the files
  against the SHA-256 in the manifest. An attachment whose file can't be
  exported is listed as `missing` and `export` exits with 1. `looptrack import`
  doesn't carry attachments and says so when it finds a manifest.
  `looptrack repair-attachments` reports files missing from the directory and
  files nothing points to; `--apply` removes the latter once they are an hour
  old. A least-privilege MySQL app user needs grants on the two new tables.
  After the migration, `install.sh --upgrade` checks every table in
  `deploy/grants.sql` with the new `looptrack grants check`, and when some
  lack grants it asks for the admin credentials on the terminal and grants
  them again. On a systemd server, `LOOPTRACK_INSTALL_DB_ADMIN_PASSWORD_FILE`
  passes the password instead. You can also run `looptrack grants apply`
  yourself. Raise the body limit of the proxy in front to
  the per-file limit, since nginx's `client_max_body_size` defaults to 1MB.
  See "添付の置き場とバックアップ" in `docs/server/DEPLOY.md`.
- `looptrack grants check` tells whether the MySQL app user has every grant
  it needs. It checks each table in `deploy/grants.sql` for the user in
  `LOOPTRACK_DSN`. With every grant in place it exits with 0; otherwise it
  prints the tables and the missing privileges and exits with 3. With SQLite
  there is nothing to check, and it exits with 0. `install.sh` runs it after
  the migration, and the last check of `looptrack grants apply` looks at
  every table too.
- CLI: `looptrack self-update` updates from GitHub releases when no server
  URL is set. With neither `--url` nor `LOOPTRACK_API_URL`, it no longer
  stops with "No server URL". It picks a version from the GitHub release list
  the same way the desktop app and the server do (semver tags only, never
  `/releases/latest`, rcs too when you run an rc) and downloads the server
  archive for your OS and CPU. The archive is checked against the signed
  `SHA256SUMS`; only the `looptrack` inside is extracted, and that file is
  checked against its own line in the same `SHA256SUMS` before it replaces the
  running one (`.old` on Windows, as before). The signature is mandatory: a
  build without the public key stops without contacting GitHub, and so does any
  build with `LOOPTRACK_UPDATE_CHECK=off`. This path replaces the file only when
  a newer version exists, so it refuses `--force` (exit code 2).
  `--from github|server` picks the source explicitly, and a failure on one never
  falls back to the other. With `--url` or `LOOPTRACK_API_URL`, nothing changes.
- The web UI remembers how you left the board. The view, the search
  words and the filters (type, priority, ready only, hide closed, unanswered
  feedback, label and assignee) are kept per project in the browser's
  localStorage and come back the next time you open that project. The sort
  order was already kept. A label or an assignee the project no longer has is
  dropped when the board loads.
- The browser tab shows the Looptrack icon. Every page, the first-run
  setup page included, links the same picture as the desktop app's icon, and
  the server answers `favicon.ico` under its base path without sign-in.
- The web sign-in page has a "Keep me signed in" checkbox. It is off by
  default, and a session without it works as before: it ends 7 days after
  sign-in, or after 12 hours without use. A session with it is not ended for
  being idle. Its expiry, on the cookie and in the database, moves to 400 days
  after the last access each time the last access is recorded (every 5
  minutes); 400 days is the longest cookie lifetime Chrome accepts. The choice
  carries through the two-factor step, registering and removing two-factor
  auth on the account page, and a password change. Signing out, disabling the
  user, making two-factor auth required and an administrator revoking
  sessions all still end it. Migration 0008 adds the `persistent` column to
  `web_sessions`; the grants in `deploy/grants.sql` do not change.

### Changed

- **Closing an issue as Done needs evidence by default.** On an issue whose body
  holds at least one verify command, the server rejects Done unless the latest
  verify record for the current body carries an attachment, and it rejects a
  missing record too. This is the new per-project rule
  `verify.require_evidence`, on by default even in a project with no rules at
  all. It applies on every path (CLI, MCP, REST, Web) and can be overridden
  with a reason (`--override "reason"`, `override_reason` over MCP), which
  leaves a `rule_override` with `rule: verify_evidence_required`. A project
  that wants the old behavior sets `"verify": {"require_evidence": false}` with
  `looptrack project rules set` and gets a note instead of a rejection. The
  guide, the MCP instructions, the verify plan, the close step of `next` and the
  kit tell the AI to attach the full test output, screenshots and generated
  files.
  An issue created directly as Done with a verify command in its body is
  rejected the same way, since it can't have a record yet. A record whose
  attachment is purged later still counts as having evidence.
  Clients up to 1.0.0-rc.5 have no `--attach`, `--attach-output` or
  `issue attach`, even though the server's wording names them, so they can only
  close such an issue with an override. Update the clients first. A server older
  than this one rejects rules that contain the key, so remove it before going
  back to an older version (see the upgrade section of `docs/server/DEPLOY.md`).
- Windows: the server and client `looptrack.exe` carry version
  information. Both the amd64 and the arm64 `looptrack.exe` have a
  VERSIONINFO resource. Its ProductName is `Looptrack` and its ProductVersion
  is the build version as is, release candidates included. The release build
  reads both values back from every exe it makes and stops if either is missing
  or wrong. The tool that writes the resource changed from rsrc to go-winres
  (0BSD, build-only). `looptrack.exe` still has no icon.
- The server rejects comments with no text and no attachment. A comment
  whose text is empty or only whitespace, with no attachment, gets a 400
  (`comment_empty`) from REST, MCP, the CLI and the web UI alike. Comments
  cannot be deleted, so one empty comment would stay for good. An older client
  or your own script that sent empty comments will get that error from this version on.
  Attachment-only comments still work (over REST, send `"text": ""`). When you
  change an issue's status with a whitespace-only comment, no comment is
  created: the status changes and the response has no "Comment added" line.
- The compose.yaml from `looptrack setup` no longer names a file that isn't
  there. Its header said it was based on `deploy/compose.yaml`, which the
  repository doesn't have. That sentence is gone; the rest of the header is
  unchanged.
- The Japanese text that `init` writes, and the kit's rules and skills,
  use one consistent style. The section `looptrack issue init` puts into
  `CLAUDE.md` and `AGENTS.md`, the five rules of the loop layer and the
  `issue`, `iterate` and `session-handoff` skills were rewritten in the polite
  form throughout, with asides in parentheses turned into sentences.
  Commands, paths and line counts are unchanged, so the next init or kit
  update changes only that wording. The English working-discipline rule had
  the same asides rewritten.

### Fixed

- **The issue drawer in an English browser shows the comments heading in
  English.** Background, Details and the other sections already followed the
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
- The `compose.yaml` that setup writes no longer pulls an image of the same
  name from a registry. With Compose v5.5.1, `docker compose up` tried to
  pull `looptrack:latest` before building, although the comment in the file
  said that never happens. The file sets `pull_policy: build`, so the
  image is always built from the Dockerfile next to it. On a server you set
  up earlier, add `pull_policy: build` under `build:` in `compose.yaml`.
- The admin project list in English reads "your role here: admin". It
  said "you are a admin here", because the article was wrong for any role
  that starts with a vowel. The Japanese line is unchanged.

### Docs

- **Windows: what to do when it blocks the unsigned binaries outright.**
  Getting started, the README and the FAQ cover Smart App Control on Windows 11,
  which blocks unsigned apps with no "Run anyway" and no way to allow a single
  app, and PCs whose administrator blocks unsigned apps by policy. The FAQ also
  points to checking `SHA256SUMS` itself against `SHA256SUMS.minisig`.
- Screenshots in the user guide and the README. Getting started for the
  desktop app and the server, the daily-use page and the README show the
  screens they describe, in the language of each page. Every picture is taken
  by `deploy/dev/screenshots.sh` from a throwaway server that holds only
  made-up data.
- The user guide has one entrance per edition. The pages for the server
  are under `docs/guide/server/` and those for the desktop app under
  `docs/guide/desktop/`; the desktop page is split into getting started,
  using, updating and troubleshooting. The old pages (`desktop.md`,
  `getting-started.md`, `admin.md` and `updating.md`) remain as short pages
  that link to the new ones, so links in installers and READMEs up to rc.5
  still work.
- Two changelogs. Changes for the server are in `CHANGELOG.md` and those
  for the desktop app in `CHANGELOG-desktop.md`, and a change that affects
  both is in both. A GitHub release takes the same version from both files
  and shows them under "Server" and "Desktop app".

### Moving from 1.0.0-rc.5

- This version adds migration 0007 (`attachments` and `attachment_purges`)
  and migration 0008 (a `persistent` column on `web_sessions`). A MySQL app
  user with the minimum grants needs SELECT and INSERT on the two new tables;
  0008 needs no new grant, because the app user already has UPDATE on
  `web_sessions`.
  After the migration, `--upgrade` checks the grants on every table and, if
  any are missing, asks for the admin credentials on the terminal and grants
  them again; on a systemd server `LOOPTRACK_INSTALL_DB_ADMIN_PASSWORD_FILE`
  can pass the password. `looptrack grants check` shows what is missing, and
  `looptrack grants apply` grants it.
- On MySQL, run the `--upgrade` from a terminal. The automatic upgrade (the
  timer of `--auto-upgrade on`) doesn't replace a version that adds
  migrations on MySQL, so it leaves the server on rc.5. With the minimum
  grants the app user can't create the tables of 0007 or run the ALTER TABLE
  of 0008, so pass a connection that can in `LOOPTRACK_SETUP_MIGRATE_DSN`.
  Without it, `--upgrade` lists the pending migrations and asks whether to
  stop the service and go on. The default answer is no, and `--yes` takes the
  default, so it ends without changing anything. `sudo` drops environment variables; "更新（--upgrade）"
  in `docs/server/DEPLOY.md` shows how to pass it.
- Attachments need a directory. On a systemd server, `install.sh --upgrade`
  adds `LOOPTRACK_ATTACH_DIR` to `.env`. With a `compose.yaml` that has no
  place for them (a MySQL one written by an earlier setup), `--upgrade`
  prints the steps: two lines to add, then `mkdir` and `chown` for `data`.
- Raise the body limit of the proxy in front to the per-file limit (20MiB by
  default). nginx's `client_max_body_size` is 1MB unless you set it; the
  nginx example that install.sh prints already sets
  `client_max_body_size 20m;`.
- Update the clients first. Clients up to rc.5 can't attach files, so they
  can close an issue with verify commands only with an override. A project
  that wants the old behavior sets `"verify": {"require_evidence": false}`.
- Back up the database first and the attachment directory second. The backup
  that `--upgrade` takes doesn't include attachments.

### What 1.0.0 ships

- **Cross-project issue tracking.** One server holds the issues of many projects.
  Each project has its own ID prefix and zero-padded width (`MYP-0001`), its own
  rules and its own guide document. The database is the source of truth; nothing
  is committed into the source repositories being tracked.
- Loop-shaped workflow. `next` picks the issue to work on and enforces the
  rules for starting it; `verify` runs the commands written in the issue and
  records the result; `summary` reports three nested loops at the start of every
  session (the current round, decisions waiting for a human, feedback coming from
  outside). Comments and events are append-only, and closed issues are immutable.
- Per-project rules enforced by the server. Required comments, forbidden
  status transitions and `verify.require_on_close` apply to every access path
  (REST, MCP, CLI, Web) because they are checked in one place.
- REST API at `/looptrack/api/v1` with per-user access tokens (expiry,
  revocation, last-used time).
- Remote MCP server at `/looptrack/mcp`, reachable with OAuth 2.1 or a token,
  including a `setup` tool that wires a project up from the MCP connection alone,
  and `guide` / `review` / `loop` prompts.
- Web UI: project picker, board / list / trace views, forms to create
  issues, change their status, comment, assign them and attach files,
  account settings (tokens, password), and user administration.
  Sign-in is ID + password (argon2id) with TOTP, required or optional per server.
  A "Keep me signed in" checkbox on the sign-in page ends the idle timeout.
- CLI (`looptrack issue`): create, edit, comment, status, close, list, show,
  next, verify, summary, guide, export, and `init` to wire a project up in one
  command. `looptrack issue login --browser` signs in through the browser and
  refreshes the token from then on.
- Hooks and the distribution kit. The `core` layer (session summary, issue
  freshness guard, token accounting) is always installed; the optional `loop`
  layer adds output/working/iteration discipline rules, task-mode and scope
  guards, handoff freshness and a runaway-process guard. Wiring is described by
  a manifest and generated for Claude Code, Codex and GitHub Copilot.
- Token accounting. Usage is recorded per session, per agent and per stage of
  the loop, attributed to issues, and rendered as a PDF report
  (`looptrack report pdf`) with an embedded font.
- Setup and installation. `looptrack setup` asks a handful of questions and
  writes `.env` (and `compose.yaml` for a team server) plus the first
  administrator. `deploy/install.sh` (POSIX sh) does fetch → setup → start →
  health check on a fresh Linux server, prints nginx and Caddy examples, and also
  handles `--upgrade` and `--uninstall`. A Dockerfile and a Compose file are
  provided as well.
- Local mode. A single-user server bound to 127.0.0.1 with SQLite and no
  sign-in, for people who do not want to run a shared server. The desktop app
  (see its own changelog) is built on it.
- Signed release artifacts. `SHA256SUMS` signed with minisign, macOS binaries
  signed with a Developer ID and notarized, and `looptrack self-update` verifying
  the signature before replacing the binary. Every artifact ships a `NOTICE` with
  the full license texts of the third-party components.
- Markdown export. `looptrack export` writes issues back out as Markdown, so
  the data is never locked in.
- Worktree housekeeping. `looptrack worktree list` shows every git worktree
  with what you need to decide on it: merged or not, uncommitted changes
  (ignoring build leftovers), locked, and when it last moved.
  `looptrack worktree prune` cleans up. It never deletes anything unless you pass
  `--yes`, never touches the main worktree, and keeps anything that moved
  recently, because another session may still be inside it.

---

1.0.0 はリリース候補ではない最初の版です。下の変更は `v1.0.0-rc.5` からの差分で、この節の最後の「1.0.0 の全体像」にサーバと CLI の全体をまとめました。rc の間に何が変わったかは下の各 rc の節にあります。rc.5 からのいちばん大きな変更はエビデンスの添付です。イシューにファイルを添付できるようになり、検証コマンドのあるイシューを Done にするには既定で添付が要ります。rc.5 のサーバを上げるなら、先に「1.0.0-rc.5 から上げるとき」を読んでください。MySQL のアプリ用の利用者を最小権限にしているなら、新しい権限が要ります。

### 追加

- **イシューにエビデンスのファイルを添付できます。** テストの出力・画面のスクリーンショット・生成したレポートを、ファイルのままイシューに付けてサーバに残せるようになりました。誰がいつ付けたかも残ります。CLI では `looptrack issue attach <ID> <ファイル>...` か `issue comment`・`issue verify` の `--attach <ファイル>` を使います。`verify --attach-output` は切る前の出力の全文を verify の記録に付けます。`verify --list`・`--last` と `--attach`・`--attach-output` は一緒に使えず、CLI はそう伝えて何も送りません。MCP のツールはファイルを受け取らないので、AI は CLI で送って返った ID を `report_verify` か `add_comment` の `attachments` に渡します。添付の一覧は `get_issue` にも載ります。ブラウザではコメントの欄でファイルを選ぶ・ドロップする・貼り付けるのどれでも添付できます。ドロワーに一覧が出て画像はその場で見られます。REST には `POST /api/v1/issues/{id}/attachments`（本文はファイルそのもので、名前は `X-Looptrack-Filename`）・`GET /api/v1/issues/{id}/attachments`・`GET /api/v1/attachments/{id}`・`POST /api/v1/attachments/{id}/purge` が増えました。テキストのファイルに秘密らしいものがあれば、CLI は送らずに止まります。サーバでは中身を隠せないからです。添付は消せません。管理者が新しい画面 `/admin/attachments` で本体を消去します。同じ画面で上限（既定は 1 ファイル 20MiB・1 プロジェクト 1GiB）を変え、プロジェクトごとの使用量も見られます。
- 添付の本体はディスクに置くので、バックアップが 2 系統になります。記録は DB に入ります。migration 0007 が `attachments` と `attachment_purges` を作り、`deploy/grants.sql` はアプリ用の利用者に 2 つの表の SELECT・INSERT だけを与えます。本体の置き場は `LOOPTRACK_ATTACH_DIR` です。無ければ `$STATE_DIRECTORY/attachments` に、それも無ければ SQLite の DB の隣の `attachments` に置きます。どれにも当たらないとき、サーバは動いたまま添付だけが使えません。install.sh は入れるときと `--upgrade` のときに `.env` へ `LOOPTRACK_ATTACH_DIR='/var/lib/looptrack/attachments'` を足します。`looptrack setup` の compose.yaml は MySQL でも `./data:/data` を入れ、置き場を `/data/attachments` に決めるようになりました。以前の setup が書いた MySQL の compose.yaml には書ける volume が無いので、`--upgrade` はそのファイルに触らずに直し方を示します。volumes への `- ./data:/data` と environment への `LOOPTRACK_ATTACH_DIR: /data/attachments` を足し、`data` を作って 65534:65534 の持ち物にしてから `docker compose up -d` を実行する手順です。それまでは添付だけが使えません。控えは DB を先に取ってから添付の置き場を取ります。`--upgrade` が取る控えに添付は入りません。`looptrack export` は添付の本体を `<slug>/attachments/<sha256>` に書き出します。目録の書き出し先は `<slug>/attachments.json` です。目録にはファイル名・大きさ・SHA-256・作者・日時・イシューと、どのコメントや verify の記録に付いたかが入ります。`looptrack verify-files` は、本体が目録の SHA-256 と一致するかを確かめます。書き出せなかった添付は目録に `missing` として載り、`export` は終了コード 1 で終わります。`looptrack import` は添付を運びません。目録があればそう知らせます。`looptrack repair-attachments` は置き場から欠けた本体と、どこからも指されない本体を報告します。`--apply` を付ければ、後者のうち書かれて 1 時間を過ぎたものを消します。MySQL のアプリ用の利用者を最小権限にしているなら、2 つの新しい表の権限が要ります。`install.sh --upgrade` は migrate の後に、新しい `looptrack grants check` で `deploy/grants.sql` の全部の表を確かめます。権限の足りない表があれば、管理用の資格情報を端末で尋ねて与え直します。systemd のサーバでは `LOOPTRACK_INSTALL_DB_ADMIN_PASSWORD_FILE` でパスワードを渡せば尋ねません。`looptrack grants apply` を自分で実行してもかまいません。前段のプロキシの本文の上限も 1 ファイルの上限まで上げてください。nginx の `client_max_body_size` は既定で 1MB です。手順は `docs/server/DEPLOY.md` の「添付の置き場とバックアップ」にあります。
- `looptrack grants check` で、MySQL のアプリ用の利用者に要る権限がそろっているかを確かめられます。`LOOPTRACK_DSN` の利用者について `deploy/grants.sql` の全部の表の権限を見ます。そろっていれば終了コード 0、足りなければ表と足りない権限を出して 3 で終わります。SQLite では確かめるものが無く 0 で終わります。`install.sh` は migrate の後にこれを使い、`looptrack grants apply` の最後の確かめも全部の表を見ます。
- CLI: サーバの URL が無くても、`looptrack self-update` が GitHub のリリースから更新します。`--url` も `LOOPTRACK_API_URL` も無いときに「サーバの URL がありません」で止まらなくなりました。版の選び方はデスクトップ版やサーバと同じです。semver のタグだけを見て `/releases/latest` は使わず、rc を動かしていれば rc も追います。取るのは自分の OS と CPU に合うサーバ版の書庫で、署名つきの `SHA256SUMS` で照合したうえで中の `looptrack` だけを取り出します。置き換える前には同じ `SHA256SUMS` にある自分の行とも照らし合わせます。Windows ではこれまでどおり `.old` に退けます。署名は必須です。公開鍵を持たないビルドは GitHub に問い合わせずに止まり、`LOOPTRACK_UPDATE_CHECK=off` のビルドも問い合わせません。この経路は新しい版があるときだけ置き換えるので、`--force` を受け付けません（終了コード 2）。取得元は `--from github|server` で明示でき、片方で失敗してももう一方へは切り替えない作りです。`--url` か `LOOPTRACK_API_URL` があるときの動きは変わりません。
- Web の画面がボードを前回の表示のまま開きます。表示形式・検索語・絞り込み（型・優先度・着手可能・クローズ済みを隠す・未応答の反応・ラベル・担当）を、プロジェクトごとにブラウザの localStorage に残します。次にそのプロジェクトを開くと残した条件で表示します。並び順は以前から残っていました。プロジェクトに無くなったラベルや担当は、ボードを読み込んだときに外します。
- ブラウザのタブに Looptrack のアイコンが出ます。初回設定の画面も含めたすべてのページが、デスクトップ版のアイコンと同じ絵を指します。ベースパスの下の `favicon.ico` もサインインなしで返します。
- Web のログイン画面に「ログインしたままにする」のチェックボックスが付きました。既定はチェックなしです。付けないセッションはこれまでどおりログインから 7 日か無操作 12 時間で切れます。付けたセッションは無操作では切れません。期限は Cookie と DB の両方で、最終アクセスを記録するたび（5 分おき）に最終アクセスから 400 日へ延びます。400 日は Chrome が受け付ける Cookie の期限の上限です。チェックは二段階認証の段・アカウント画面の TOTP の登録と解除・パスワードの変更でも引き継ぎます。ログアウト・利用者の無効化・二段階認証の必須化・管理者による破棄では、これまでどおり切れます。migration 0008 が `web_sessions` に `persistent` の列を足します。`deploy/grants.sql` の権限は変わりません。

### 変更

- **イシューを Done にするには既定でエビデンスが要ります。** 本文に検証コマンドが 1 つ以上あるイシューでは、いまの本文に対する最新の verify の記録に添付が無いとサーバが Done を拒否します。記録そのものが無いときも拒否です。検証コマンドを書いた本文を Done のまま起票しても、まだ記録が無いので同じく拒否されます。記録の後で添付を消去してもその記録は添付ありとして数えます。新しいプロジェクト別ルール `verify.require_evidence` の働きで、ルールを何も設定していないプロジェクトでも既定で入っています。CLI・MCP・REST・Web のどの経路にも効き、理由を付ければ上書きできます（`--override "理由"`。MCP は `override_reason`）。上書きすると `rule: verify_evidence_required` の `rule_override` が残ります。これまでの動きのままにしたいプロジェクトは、`looptrack project rules set` で `"verify": {"require_evidence": false}` を設定してください。拒否の代わりに注意だけが返ります。guide・MCP の案内文・verify の計画の文面・`next` の close の段・kit も、テストの出力の全文やスクリーンショット、生成物を添付するよう AI に指示するようになりました。
  1.0.0-rc.5 までのクライアントには `--attach`・`--attach-output`・`issue attach` がありません。サーバの文面はこれらを案内するのに旧版では使えず、この網の掛かるイシューは上書きでしか Done にできない状態です。クライアントを先に更新してください。このキーを知らない旧版のサーバは、キーを含む rules を拒否します。前の版に戻すときは先にキーを外してください（`docs/server/DEPLOY.md` の更新の節）。
- Windows: サーバ版とクライアントの `looptrack.exe` が版の情報を持つように。amd64・arm64 の `looptrack.exe` に VERSIONINFO の資源を入れました。ProductName は `Looptrack` です。ProductVersion はビルドの版そのままで、rc でも入ります。リリースのビルドは作った exe から 2 つの値を読み戻し、無いか違えば止まります。資源を書く道具は rsrc から go-winres（0BSD。ビルドにだけ使う）に替えました。`looptrack.exe` にはこれまでどおりアイコンを入れません。
- サーバが本文の無いコメントを 400 で断るようになりました。本文が空か空白だけで添付も無いコメントは、REST・MCP・CLI・Web のどこから送っても `comment_empty` の 400 になります。コメントは消せないので、空のものが 1 件入ると残り続けるからです。旧版のクライアントや自作のスクリプトが空のコメントを送っていたなら、エラーが返ります。添付だけのコメントはこれまでどおり通ります（REST では `"text": ""` を付けてください）。状態の変更に空白だけのコメントを付けたときは、コメントを作らずに状態だけが変わります。応答に「コメント追記」の行は出ません。
- `looptrack setup` が書き出す compose.yaml の見出しが、無いファイルを名乗らなくなりました。見出しには「deploy/compose.yaml を元にした雛形」とありましたが、リポジトリにそのファイルはありません。外したのはこの 1 文だけで、見出しのほかの行は変えていません。
- `init` が書く日本語と、kit の rules・skill の日本語の文体をそろえました。対象は `looptrack issue init` が `CLAUDE.md`・`AGENTS.md` に入れる案内節と、loop の層の rules 5 本と skill の `issue`・`iterate`・`session-handoff` です。地の文は です・ます にし、括弧の補足は本文の文に直しました。コマンド・パス・行数は変えていません。次に init や kit を更新したときに変わるのは文面だけ。英語の working-discipline の rules も、同じ箇所の括弧の補足を文に直しています。

### 修正

- **英語の画面ではイシューの詳細のコメント節も英語の見出しで描きます。** 背景・内容などの節は画面の言語に合わせて出ていましたが、コメント節の見出しだけが日本語のままでした。保存した本文ではこの見出しは本文とコメントを分ける目印なので訳しません。ブラウザが画面の言語の見出しに替えるのは描くときだけです。保存した内容は変わりません。
- 英語のプロジェクト選択の画面: 1 件なら「1 project」と単数に。見出しの下の行が「1 projects」になっていました。1 件のときは単数、それ以外は複数で出します。日本語の行は変わりません。
- 英語の文言で件数が 1 のときに単数で出るようになりました。CLI・REST・MCP・帳票の英語の文言のうち 30 件あまりが、「1 issues」「1 files」のように 1 件でも複数形で出ていました。1 件のときは単数にし、0 件と 2 件以上は複数のままです。日本語の文面と、「(s)」で書いていた文言には手を入れていません。
- AI エージェントの hook: ヒアドキュメント・`$'…'`・コメントの陰に置いたコマンドをガードが見落とさず、長いコマンドも判定します。git・秘密・待ちループ・scope の 4 つのガードは、シェルがヒアドキュメントと読まない `<<` の次の行を落としていました。`<<<` の一部・引用符やコメントの中・`$((…))` や `${…}` の中の `<<` がこれに当たります。シェルが実行する `cat <<EOF | sh`・`bash <<EOF` の本文も落とし、`$'…'` やコメントの中のアポストロフィの後ろでは引用符の組を見失っていました。scope のガードは空白を挟まないパイプ（`echo a|git …`）の後ろを見ていません。どれも本物のコマンドが確かめられずに通る形です。ガードには読み方を足し、どれか 1 つで当たれば止める形にしました。以前に止めていた形が通るようにはなっていません。入れ子のシェルをほどく段は引用符の数と長さの積に比例して遅くなっていました。20〜30 KB のコマンドで 4 秒の打ち切りに届き、判定しないまま通していたわけです。書き直した後の実測では 300 KB のコマンドを 1 秒未満で、1 MB を 2.3 秒で判定しました。打ち切りを越えたコマンドはこれまでどおり通します。終端をバックスラッシュで引用したヒアドキュメント（`<<\EOF`）の本文は、いまも語として判定します。それで止まったら `<<'EOF'` に書き換えてください。
- AI エージェントの hook: 引き継ぎの hook が `close` を取りこぼさなくなりました。終わった作業に気づき、引き継ぎの更新を求めさせる hook のことです。コメントの次の行・引用符や算術の中の `<<` の後ろ・`cat <<EOF | sh` の本文にある `close` を数えていませんでした。ヒアドキュメントとコメントの読み方は、ガードと同じものにそろえました。
- `looptrack handoff -h`・`--help` が使い方を出します。これまでの `handoff append -h` は `-h` を本文として引き継ぎに足して、成功で終わっていました。`-h`・`--help` はサブコマンドの前でも後でも使い方を出すだけで、何も書きません。`-x` のような語は選択肢の打ち間違いとして止めます。`--` の後ろの語はこれまでどおり本文です。
- Looptrack 自身のリポジトリの clone で、setup と `init` がエラーで終わらなくなりました。そこでは `init` が失敗していたので、setup ツールの取得と init のコマンドは `looptrack` を置き換えた後でエラーになっていました。そのリポジトリに対して、setup ツールは取得の段だけを返します。`init` は何も書かず、要らない旨を出して終了コード 0 で終わります。`doctor` も init を勧めません。
- `init` が CLAUDE.md・AGENTS.md に書く案内の節が、英語の利用者には英語で入ります。言語に関わらず日本語だった節を `init` のほかの出力と同じ言語で選ぶようにしました。言語を見る順は `LOOPTRACK_LANG`・`LC_ALL`・`LC_MESSAGES`・`LANG` です。別の言語で打ち直しても節は 2 つにならず、丸ごと差し替わります。節の外に書いた本文は残ります。
- setup が書く `compose.yaml` は同じ名前のイメージをレジストリから引かなくなりました。Compose v5.5.1 では、`docker compose up` がビルドの前に `looptrack:latest` を引きにいきました。ファイルの注釈は引くことはないと書いていました。ファイルに `pull_policy: build` を入れたので、いつも隣の Dockerfile からイメージを作ります。以前に setup したサーバでは `compose.yaml` の `build:` の下に `pull_policy: build` を足してください。
- 英語の管理画面のプロジェクト一覧が、「your role here: admin」と出ます。以前は「you are a admin here」で、母音で始まる役割では冠詞が誤っていました。日本語の行は変わりません。

### 文書

- **Windows が署名の無い版をそのまま止めるときの案内。** 始め方・README・FAQ に、Windows 11 のスマート アプリ コントロールと、管理者が方針で署名の無いアプリを止めている PC のことを書きました。スマート アプリ コントロールには「実行」の道も、アプリごとに許可する手段もありません。FAQ からは `SHA256SUMS` 自体を `SHA256SUMS.minisig` で確かめる手順にも案内します。
- 利用者ガイドと README にスクリーンショットを入れました。デスクトップ版とサーバ版の始め方・日々の使い方・README に、説明している画面の画像をページの言語に合わせて載せています。画像はどれも架空のデータだけを入れた使い捨てのサーバから `deploy/dev/screenshots.sh` で撮ったものです。
- 利用者ガイドの入口を版ごとに分けました。サーバ版のページは `docs/guide/server/`、デスクトップ版のページは `docs/guide/desktop/` にあります。デスクトップ版のページは始め方・使い方・更新・困ったときの 4 本に分けました。元のページ（`desktop.md`・`getting-started.md`・`admin.md`・`updating.md`）は移った先へのリンクだけを持つ短いページとして残しています。rc.5 までのインストーラや README のリンクも切れません。
- 変更履歴は 2 本です。サーバ版の変更は `CHANGELOG.md` に、デスクトップ版の変更は `CHANGELOG-desktop.md` に書きます。両方に効く変更は両方に載せます。GitHub のリリースの本文は 2 本の同じ版の節を「Server」「Desktop app」の 2 節に並べたもの。

### 1.0.0-rc.5 から上げるとき

- この版はマイグレーション 0007（`attachments`・`attachment_purges`）と 0008（`web_sessions` の `persistent` の列）を足します。MySQL のアプリ用の利用者を最小権限にしているなら、新しい 2 つの表の SELECT・INSERT が要ります。0008 に新しい権限は要りません。アプリ用の利用者は `web_sessions` の UPDATE を既に持っているからです。`--upgrade` は migrate の後に全部の表の権限を確かめ、足りなければ管理用の資格情報を端末で尋ねて与え直します。systemd のサーバならパスワードは `LOOPTRACK_INSTALL_DB_ADMIN_PASSWORD_FILE` でも渡せます。足りない権限は `looptrack grants check` で分かります。与えるのは `looptrack grants apply` です。
- MySQL では `--upgrade` を端末で実行してください。自動の置き換え（`--auto-upgrade on` の timer）は、MySQL でマイグレーションを足す版を置き換えません。サーバは rc.5 のまま残ります。最小権限のアプリ用の利用者は 0007 の表を作れず、0008 の ALTER TABLE も実行できないので、表を作れる接続先を環境変数 `LOOPTRACK_SETUP_MIGRATE_DSN` で渡します。渡さずに上げると `--upgrade` は未適用のマイグレーションを示し、サービスを止めて続けるかを尋ねます。既定の答えは「続けない」です。`--yes` でもこの答えになり何も変えずに止まります。`sudo` は環境変数を落とすので、渡し方は `docs/server/DEPLOY.md` の「更新（--upgrade）」を見てください。
- 添付には置き場が要ります。systemd のサーバなら `install.sh --upgrade` が `.env` に `LOOPTRACK_ATTACH_DIR` を足します。置き場の無い `compose.yaml`（以前の setup が書いた MySQL のもの）では、`--upgrade` が直し方を示します。足す 2 行と `data` の `mkdir`・`chown` の手順です。
- 前段のプロキシの本文の上限を 1 ファイルの上限（既定は 20MiB）まで上げます。nginx の `client_max_body_size` は設定しなければ 1MB です。install.sh が示す nginx の例には `client_max_body_size 20m;` が入っています。
- クライアントを先に更新してください。rc.5 までのクライアントはファイルを添付できず、検証コマンドのあるイシューを上書きでしか Done にできません。これまでの動きのままにしたいプロジェクトは、`"verify": {"require_evidence": false}` を設定します。
- 控えは DB を先に取ってから添付の置き場を取ります。`--upgrade` が取る控えに添付は入りません。

### 1.0.0 の全体像

- **プロジェクト横断のイシュー管理。** 1 つのサーバが多くのプロジェクトのイシューを持ちます。プロジェクトごとに ID のプレフィックスとゼロ埋めの桁数（`MYP-0001`）・ルール・ガイドの文書を持ちます。正はデータベースで、管理対象のソースのリポジトリには何もコミットしません。
- ループの形をした進め方。`next` は取り組むイシューを選んで着手の規則を守らせます。`verify` はイシューに書いたコマンドを実行して結果を記録します。`summary` は毎セッションの初めに、入れ子になった 3 つのループを報告します。いまの回・人の判断を待つ決定・外から届くフィードバックの 3 つです。コメントとイベントは追記のみで、閉じたイシューは変更できません。
- サーバが強制するプロジェクト別のルール。必須のコメント・禁止した状態の遷移・`verify.require_on_close` は 1 か所で確かめるので、REST・MCP・CLI・Web のどの経路にも効きます。
- REST API。`/looptrack/api/v1` にあり、利用者ごとのアクセストークン（期限・失効・最後に使った時刻）を使います。
- リモートの MCP サーバ。`/looptrack/mcp` にあり OAuth 2.1 かトークンでつなげます。MCP の接続だけでプロジェクトを配線できる `setup` ツールと、`guide` / `review` / `loop` のプロンプトもあります。
- Web UI: プロジェクトの選択とボード / 一覧 / トレースの表示。イシューの起票・状態の変更・コメント・担当の変更・ファイルの添付。アカウントの設定（トークン・パスワード）と利用者の管理。サインインは ID とパスワード（argon2id）に TOTP を組み合わせ、TOTP を必須にするか任意にするかはサーバごとに決めます。ログイン画面の「ログインしたままにする」を付けると、無操作では切れません。
- CLI（`looptrack issue`）: 作成・編集・コメント・状態・close・一覧・表示・next・verify・summary・guide・export と、プロジェクトを 1 つのコマンドで配線する `init`。`looptrack issue login --browser` はブラウザでサインインし、以後はトークンを更新し続けます。
- hook と配布の kit。`core` の層（セッションの要約・イシューの鮮度ガード・トークンの集計）は必ず入ります。任意の `loop` の層は出力・作業・イテレーションの規律の rules を足します。タスクモードと範囲のガード・引き継ぎの鮮度・暴走プロセスのガードもこの層が足します。配線はマニフェストで記述し、Claude Code・Codex・GitHub Copilot 向けに生成します。
- トークンの集計。使用量をセッション・エージェント・ループの段階ごとに記録し、イシューに帰属させます。結果はフォントを埋め込んだ PDF のレポート（`looptrack report pdf`）になります。
- セットアップとインストール。`looptrack setup` がいくつかの質問をして、`.env`（チームのサーバなら `compose.yaml` も）と最初の管理者を書き出します。`deploy/install.sh`（POSIX sh）はまっさらな Linux のサーバで取得 → setup → 起動 → ヘルスチェックまでを行い、nginx と Caddy の例を示します。`--upgrade` と `--uninstall` も扱います。Dockerfile と Compose のファイルも用意しています。
- ローカルモード。127.0.0.1 に結び付けた、SQLite を使うサインインなしの 1 人用のサーバです。共有のサーバを動かしたくない人に向けたもので、デスクトップ版もこの上に作ってあります。
- 署名したリリースの成果物。`SHA256SUMS` は minisign で署名し、macOS のバイナリは Developer ID で署名して公証を受けています。`looptrack self-update` はバイナリを入れ替える前に署名を確かめます。どの成果物にも第三者のコンポーネントのライセンスの全文を収めた `NOTICE` が付きます。
- Markdown へのエクスポート。`looptrack export` がイシューを Markdown に書き戻すので、データが閉じ込められることはありません。
- 作業ツリーの片付け。`looptrack worktree list` はすべての git の作業ツリーを並べ、それぞれについて決めるのに要ることも一緒に出します。マージ済みかどうか・未コミットの変更（ビルドの残りは無視する）・ロック・最後に動いた時刻です。片付けは `looptrack worktree prune` で行います。`--yes` を渡さない限り何も消さず、本体の作業ツリーには決して触れません。ほかのセッションがまだ中にいるかもしれないので、最近動いたものは残します。

## [1.0.0-rc.5] - 2026-10-01

Fifth release candidate for 1.0.0, relative to `v1.0.0-rc.4`. Most of it is
about how the working environment of a server user gets and keeps an up-to-date
`looptrack`, and about how `install.sh` upgrades a server. If you upgrade a
server from rc.4, run the one-line `--upgrade` once by hand. "Moving from
1.0.0-rc.4" at the end of this section has the line and the other steps.

### Fixed

- **AI agent setup: one command fixes an out-of-date installation, and it
  always points at your server.** When the `looptrack` or the kit in a working
  environment was out of date, the setup tool used to return
  `looptrack self-update && looptrack issue init --project <slug> --agent <agent>`
  with no `--url`. If the loop choice had been answered, a second init with
  `--url` followed, so init ran twice. The "[Update the distributed files]"
  notice (at session start and in MCP tool results) suggested the same init
  without `--url`. Run in a terminal without `LOOPTRACK_API_URL`, that init
  pointed at the CLI's default: the local mode. The setup tool returns a single
  command instead. It downloads `looptrack`, verifies its SHA-256 and runs init
  with `--url`, `--source server` and `--dist` (plus `--loop` / `--no-loop`
  when the loop choice was answered). The notice tells you to call the setup
  tool and shows no command. The optional check after it passes the server URL
  and the project to the `looptrack` it placed, rather than relying on the
  agent's environment. No command in the setup result or the notices uses a
  bare `looptrack` from the PATH any more: the loop step, the "declined" hint,
  the token-paste hint and the `doctor` hint all use the absolute path of the
  `looptrack` it placed.
- AI agent setup replaces a `looptrack` that differs from the one your
  server distributes. It used to keep any `looptrack` already in
  `~/.local/bin` (on Windows, `%LOCALAPPDATA%\Programs\looptrack`) and only run
  init with it. The download is skipped only when the file there has the same
  SHA-256 as the distributed one; anything else is downloaded, verified and
  swapped in. A symbolic link there is replaced, and the file it points to is
  left alone. If the desktop app also lives on the machine, its symbolic link
  there (on Windows, its marked copy) is one of the files that differ, so the
  server setup replaces it with the distributed one.
- Setup commands for Codex and Copilot no longer leave environment variables
  in your shell. Some setup commands pass `LOOPTRACK_API_URL` and
  `LOOPTRACK_PROJECT`: every command for Codex and Copilot, and the PowerShell
  command that reports an `other` agent as installed. They set them with
  `export` in sh or `$env:` in PowerShell. Pasting one into a terminal left them
  set, and a later `looptrack` in another project silently pointed at this one.
  Three changes fix that: a chained command exports them inside a subshell, a
  single command takes them as a plain prefix
  (`LOOPTRACK_API_URL=… LOOPTRACK_PROJECT=… …`), and PowerShell restores the
  previous values when the command ends (saved under names that the wrapped
  command does not use).
- The setup download command leaves nothing in your shell and cleans up
  after a failed download. It was not wrapped for any agent. Pasted into a
  terminal, it left the variables `U`, `S` and `D` and a `sum` function hiding
  `/usr/bin/sum` in sh, and `$ErrorActionPreference`, `$ProgressPreference`,
  `$U` and the other variables in PowerShell. It is wrapped for every agent: in
  a subshell in sh, in `& { }` in PowerShell. If the download, the SHA-256
  check or the swap fails in sh, the `.part` file is removed, as PowerShell
  already did.
- The guide, `init`, `doctor`, `self-update` and the account page no longer
  send a server user to an init without `--url` or to a `looptrack` on the
  PATH. The guide used to say to add loop with `looptrack issue init --loop`;
  it says to call the MCP setup tool instead. After a server install (`--url`
  or `--source server`) that declined loop, `init` shows the command to add it
  with the absolute path of the running `looptrack`, `--project`, `--url`,
  `--agent` and `--source server`. `doctor` (for an install whose kit came from
  the server) and `self-update` point to the setup tool instead of re-running
  init or `self-update`, and the sign-in hint in `doctor` uses the running
  `looptrack`. The account page shows the sign-in commands with the absolute
  path where setup places `looptrack`, for macOS and Linux and for Windows.
  Init errors about a broken JSON file say to run the same init command again.
- AI agent setup adds the place of `looptrack` to your PATH. Skills, rules,
  hooks and MCP messages call `looptrack` by name, yet a server user had no
  `looptrack` on the PATH: setup placed it in `~/.local/bin` (on Windows,
  `%LOCALAPPDATA%\Programs\looptrack`) without adding that place to the PATH.
  The download-and-init command adds it when it is not on the PATH yet. On
  macOS and Linux that means one line in the startup file of your default shell
  (`~/.zshenv` for zsh, also under `ZDOTDIR` when it is set, `~/.bashrc` plus
  the file a bash login shell reads for bash, `conf.d/looptrack.fish` for fish,
  `~/.profile` otherwise). On Windows the place goes into your user environment
  variable `Path`, without `setx` and keeping the kind of the existing value.
  Nothing is written when it is already there. Reopen the agent app and the
  terminal afterwards. If `looptrack` still cannot be found on the PATH for an
  install whose kit came from the server, `doctor` and the session-start
  summary say so and show how to fix it (run the setup steps again, or the
  command that `doctor` shows to add the place to the PATH).
- Administrators: upgrading a server with `install.sh` also updates the
  `looptrack` it distributes to users. `install.sh --upgrade` (and the
  automatic replacement's timer) used to replace only the server's own binary.
  The distribution directory (`LOOPTRACK_DIST_DIR`) kept the old `looptrack`,
  and sessions running an old `looptrack` were never told to update. When it
  installs and on every `--upgrade`, `install.sh` fills the distribution
  directory from the release it downloaded: the binaries for all six platforms
  (taken out of the archives and checked against the signed `SHA256SUMS`), plus
  that `SHA256SUMS` and its signature. The directory is
  `/usr/local/share/looptrack/dist` under systemd and `<dir>/dist` with compose
  (setup's `compose.yaml` mounts `./dist` read-only at `/dist`). `install.sh`
  adds `LOOPTRACK_DIST_DIR` to `.env` when it is not there and leaves one that
  points elsewhere alone. To bring an existing server in line, run `--upgrade`
  once with the new `install.sh`, even on the same version. Opening the Windows
  archives needs `unzip` or `python3` on the server.
- Administrators: the server tells you when the distributed `looptrack` is
  out of date. If the distribution directory is missing, lacks a platform, or
  holds an older version than the server, `looptrack serve` says so in its
  startup log and in a banner for administrators, with the `--upgrade` line
  that fixes it. After `LOOPTRACK_DIST_DIR` is added to `.env`, the server
  distributes nothing (and the notice stays) until it is restarted. An empty
  value is different. A server whose `.env` sets `LOOPTRACK_DIST_DIR` to an
  empty value is treated as one that has decided not to distribute
  `looptrack`: it logs one line at startup, shows no warning or banner, and
  `install.sh` leaves it alone.
- `install.sh` (systemd) no longer takes another process's answer for the
  service's. The start check looked only for a `200` from `/healthz`. If
  another process (an old container left running, say) held the same port, the
  installer reported a finished install while the service had failed to bind.
  Once the service is stopped, `install.sh` stops with an error naming the port
  if something still answers there (an unattended upgrade starts the service
  again and ends as failed). After starting, it also checks that the service is
  active and that the process listening on the port is the service's main
  process. That second check needs `ss`; without it, only that the service is
  active.
- `install.sh` checks `.env` before reading it, without printing any value.
  It reads `.env` with the shell's `.`, so an unquoted value containing
  brackets, spaces or other special characters made the shell print the line (a
  password included) or run part of the value as a separate command. Every line
  has to be blank, a comment, `KEY='…'`, `KEY="…"` (with no `$`, backquote, `\`
  or `"` inside) or an unquoted value with no spaces or special characters that
  does not start with `~`. Anything else stops `install.sh` before the file is
  read, naming only the key (or the line number). The `KEY='…'` form that setup
  writes always passes.
- MySQL: a terminal `--upgrade` checks for pending migrations before it
  stops anything. Without `LOOPTRACK_SETUP_MIGRATE_DSN`, it used to fall back
  to the application user, stop the service, fail to create the new tables and
  leave the service stopped. With systemd and with compose alike, it first runs
  the new version's `migrate --check` (with compose, from the new image). When
  migrations are pending and `LOOPTRACK_SETUP_MIGRATE_DSN` is not set, it lists
  them and asks whether to go on. The default is to stop without changing
  anything, and that is also what happens with `--yes` or without a terminal.
  The unattended upgrade still leaves such a version alone; its message says
  that `LOOPTRACK_SETUP_MIGRATE_DSN` is needed.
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

### Docs

- **The guides cover the distributed `looptrack`, the checks before an
  upgrade, and signing in with the placed `looptrack`.** The deployment guide
  and the updating guides describe the distribution directory, the start check
  and the migration check before stopping. The AI agents guide shows the
  sign-in commands with the absolute path of the `looptrack` that setup placed,
  and adds what to do when that `looptrack` is not found by name. The FAQ tells
  you to fix an out-of-date `looptrack` through the setup tool.
- Contributors: development builds stay in the working tree.
  `CONTRIBUTING.md` builds into `./bin/looptrack` and says not to copy it to
  `~/.local/bin` (where the server edition's setup places the released binary)
  or to use `go install`.

### Moving from 1.0.0-rc.4

- This version adds no migrations.
- **Run the one-line `--upgrade` once by hand.** The automatic update keeps
  running the copy of `install.sh` saved on the server, so this is how the new
  one gets there:
  `curl -fsSL https://raw.githubusercontent.com/howashoji/looptrack/main/deploy/install.sh | sudo sh -s -- --upgrade`
  It also fills the distribution directory and adds `LOOPTRACK_DIST_DIR` to
  `.env`, even when the server is already on this version. Restart the service
  if it tells you to.
- With a `compose.yaml` written by an older setup, add `- ./dist:/dist:ro`
  under `services.looptrack.volumes` before that `--upgrade` (create `volumes:`
  there if it is missing, as it is with MySQL).
- If the new `install.sh` stops on a line of `.env`, put that value in single
  quotes (`KEY='…'`).
- Once the server distributes the new `looptrack`, sessions running an older
  one get "[Update the distributed files]". Have the agent call the setup tool
  and run the step it returns; it replaces `looptrack` and adds its place to
  the PATH. Reopen the agent app and the terminal afterwards.

---

1.0.0 のリリース候補の 5 つ目で、下の変更は `v1.0.0-rc.4` からの差分です。中心は 2 つです。サーバ版の利用者の作業環境が新しい `looptrack` を取って保つ仕組みと、`install.sh` によるサーバの更新を直しました。rc.4 のサーバを上げるなら、1 行の `--upgrade` を 1 度だけ手で実行してください。コマンドとほかの手順はこの節の最後の「1.0.0-rc.4 から上げるとき」にあります。

### 修正

- **AI エージェントの導入: 古い導入は 1 つのコマンドで直り、そのコマンドは必ずサーバを指します。** 作業環境の `looptrack` や kit が古いとき、以前の setup ツールは `looptrack self-update && looptrack issue init --project <slug> --agent <AI>` を `--url` 無しで返していました。loop の答えがあれば続けて `--url` 付きの init も返します。init が 2 回続く形でした。【配布スクリプトの更新】の案内も、セッションの開始時と MCP のツールの結果で同じ `--url` の無い init を示していました。`LOOPTRACK_API_URL` の無い端末で実行すると、その init は CLI の既定であるローカルモードに向きます。いまの setup ツールが返すのは 1 つのコマンドです。`looptrack` を取得して SHA-256 を確かめ、`--url`・`--source server`・`--dist` を付けて init するところまでを受け持ちます（loop の答えがあれば `--loop` / `--no-loop` も）。案内はコマンドを示さず、setup ツールを呼ぶよう伝えるだけ。その後の任意の確認も置いた `looptrack` にサーバの URL とプロジェクトを渡すので、AI の作業環境の環境変数には頼りません。setup の結果と案内に出るコマンドは、loop の手順・辞退済みの案内・トークンを貼る案内・`doctor` の案内のどれも、置いた `looptrack` の絶対パスで書いてあります。PATH 頼みの `looptrack` はもう使いません。
- AI エージェントの導入: サーバが配るものと違う `looptrack` は置き換えます。これまでは `~/.local/bin`（Windows は `%LOCALAPPDATA%\Programs\looptrack`）に `looptrack` があれば、どんなものでもそのまま使って init だけを行っていました。いまはそこにあるファイルの SHA-256 が配布物と同じときだけ取得を省きます。違えば取得して確かめてから置き換えます。symlink ならリンクを置き換え、リンクの先には触りません。同じ PC にデスクトップ版があると、その symlink（Windows は印つきのコピー）も配布物と違うファイルに当たり、サーバ版の setup が配布物に置き換えることになります。
- Codex と Copilot 向けの setup のコマンドが、シェルに環境変数を残さなくなりました。`LOOPTRACK_API_URL`・`LOOPTRACK_PROJECT` を渡す setup のコマンドがあります。Codex・Copilot 向けのすべてのコマンドと、other の導入済みを知らせる PowerShell のコマンドです。これらは値を sh では `export`・PowerShell では `$env:` で置いていたので、端末に貼れば値が残りました。そのまま同じ端末で別のプロジェクトに移ると、そちらの `looptrack` が黙ってこのプロジェクトに向いていたわけです。いまは `&&` でつないだコマンドならサブシェルの中で export します。単純コマンドは export の無い前置（`LOOPTRACK_API_URL=… LOOPTRACK_PROJECT=… …`）で渡し、PowerShell は終わったら前の値に戻します。退避の変数名には、包む中身が使わない名前を選びました。
- setup の取得のコマンドもシェルに何も残しません。失敗したら途中のファイルも消します。取得 + init のコマンドはどの AI 向けでも包まずに出ていました。端末に貼ると残るのは sh なら変数 `U`・`S`・`D` と `/usr/bin/sum` を覆い隠す関数 `sum` で、PowerShell なら `$ErrorActionPreference`・`$ProgressPreference` と `$U` などの変数です。いまはどの AI 向けでも sh はサブシェルで、PowerShell は `& { }` で包みます。sh で取得・SHA-256 の確認・置き換えのどれかに失敗したら `.part` を消す動きは、PowerShell に合わせたものです。
- guide・`init`・`doctor`・`self-update`・アカウント設定の画面は、サーバ版の利用者に `--url` の無い init や PATH の `looptrack` を案内しません。guide は loop を足すのに `looptrack issue init --loop` を案内していましたが、いまは MCP の setup ツールを呼ぶよう案内します。サーバ版（`--url` か `--source server`）で loop を辞退した `init` は、足すためのコマンドを示します。中身は実行中の `looptrack` の絶対パスに `--project`・`--url`・`--agent`・`--source server` を付けたものです。`doctor`（kit をサーバから取った導入）と `self-update` が示すのは、init の再実行や `self-update` ではなく setup ツールの手順。`doctor` のログインの案内は実行中の `looptrack` で書きます。アカウント設定の画面はログインのコマンドを setup が置く `looptrack` の絶対パスで示し、macOS・Linux 向けと Windows 向けの両方を載せます。JSON が壊れているときの init のエラーは「同じ init のコマンドを再実行」と案内します。
- AI エージェントの導入: setup の取得が、`looptrack` の置き場を PATH に足します。スキル・規律・hook・MCP の案内は `looptrack` を名前で呼ぶのに、サーバ版の利用者の PATH には `looptrack` がありませんでした。setup が `~/.local/bin`（Windows は `%LOCALAPPDATA%\Programs\looptrack`）に置くだけで、その置き場を PATH に足していなかったからです。いまは取得 + init のコマンドが、置き場が PATH に無ければ足します。macOS・Linux なら、既定のシェルの起動ファイルに 1 行を書きます。zsh は `~/.zshenv` に書きます。`ZDOTDIR` があればその下にも書きます。bash は `~/.bashrc` とログインのシェルが読むファイルに書きます。fish は `conf.d/looptrack.fish` で、それ以外は `~/.profile` です。Windows なら利用者の環境変数 `Path` に入れ、`setx` を使わずに元の値の種類を保ちます。既にあれば何も書きません。足した後は AI のアプリと端末を開き直してください。kit をサーバから取った導入で PATH から `looptrack` が見つからないときは、`doctor` とセッション開始時の要約がそれを知らせて直し方を示します。直し方は setup の手順の再実行か、`doctor` が示す PATH を足すコマンドです。
- 管理者向け: `install.sh` でサーバを上げると、利用者に配る `looptrack` も新しくなります。これまでの `install.sh --upgrade` と自動の置き換えの timer は、サーバ自身の実行ファイルだけを置き換えていました。配布ディレクトリ（`LOOPTRACK_DIST_DIR`）には古い `looptrack` が残り、古い `looptrack` を使うセッションに更新の知らせも出ません。いまの `install.sh` は入れるときと `--upgrade` のたびに、取得したリリースから配布ディレクトリをそろえます。置くのは 6 つの OS・CPU の組の実行ファイルと、その `SHA256SUMS` と署名。実行ファイルは書庫から取り出し、署名つきの `SHA256SUMS` で照合したものです。置き場は systemd が `/usr/local/share/looptrack/dist` で compose が `<dir>/dist` です。setup の `compose.yaml` は `./dist` をコンテナの `/dist` に読み取り専用で入れるようになりました。`.env` に `LOOPTRACK_DIST_DIR` が無ければ足します。別の置き場を指していれば触りません。いまのサーバは新しい `install.sh` で 1 度 `--upgrade` を実行すればそろいます。同じ版でもそろえます。Windows 向けの書庫を開くには、サーバに `unzip` か `python3` が要ります。
- 管理者向け: 配る `looptrack` が古いとサーバが知らせます。配布ディレクトリが無い・OS・CPU の組が足りない・サーバより古い版のどれかなら、`looptrack serve` が起動時のログと管理者の画面の帯で知らせます。直す `--upgrade` の 1 行も示します。`.env` に `LOOPTRACK_DIST_DIR` を足しても再起動するまでは何も配らず、知らせも消えません。`.env` で `LOOPTRACK_DIST_DIR` を空の値にしたサーバは別扱いです。`looptrack` を配らないと決めたものとみなし、起動時のログに 1 行残すだけです。警告も帯も出さず `install.sh` も触りません。
- `install.sh`（systemd）がほかのプロセスの応答をサービスの応答と取り違えなくなりました。起動の確認が見ていたのは `/healthz` の `200` だけでした。止め忘れた古いコンテナなどが同じポートを握っていると、サービスは bind に失敗しているのにインストールが終わったと報告していました。いまの `install.sh` はサービスを止めた後もそのポートに応答があれば、ポートを示して止まります。無人の更新はサービスを起動し直して失敗として終わります。起動した後はサービスが active であることに加えて、ポートで待ち受けているのがサービスのメインのプロセスであることも確かめます。この確かめには `ss` が要り、無ければ active かどうかだけを見ます。
- `install.sh` は `.env` を読む前に確かめ、値は一切出しません。`install.sh` は `.env` をシェルの `.` で読みます。だから引用符で囲まない値に括弧・空白などの特殊な文字があると、シェルがパスワードを含むその行を出力したり、値の一部を別のコマンドとして実行したりしていました。いまは次のどれにも当たらない行があると、ファイルを読む前に止まります。空行・コメント・`KEY='…'`・`KEY="…"`（中に `$`・バッククォート・`\`・`"` を含まない）・空白も特殊な文字も含まず `~` で始まらない引用なしの値、の 5 つです。止まるときに示すのはキーの名前だけで、読めなければ行番号を示します。setup が書く `KEY='…'` の形は必ず通ります。
- MySQL: 端末の `--upgrade` が何かを止める前に未適用のマイグレーションを確かめます。`LOOPTRACK_SETUP_MIGRATE_DSN` が無いと、アプリ用の利用者で接続してサービスを止めていました。新しい表を作れずに失敗し、サービスは止まったまま残っていました。いまは systemd でも compose でも、先に新しい版の `migrate --check` を実行します（compose は新しい版のイメージで）。未適用があって `LOOPTRACK_SETUP_MIGRATE_DSN` が無ければ、その一覧を示して続けるかを尋ねます。既定は続けないこと。`--yes` や端末の無いときも同じで何も変えずに止まります。無人の更新はこれまでどおりそういう版を置き換えず、理由の文面に `LOOPTRACK_SETUP_MIGRATE_DSN` が要ることを足しました。
- AI エージェントの hook: 秘密のガードと作業の記録が、引用符と行末の継続をシェルと同じように読みます。秘密のガードと鮮度ガードの作業の記録は、引用符を 2 通りに読みます。posix の読み方では引用符の外と二重引用符の中の `\"` が組を開きも閉じもしません。Windows の読み方では PowerShell と同じく `\` はただの文字です。どちらかで当たれば確認・記録します。`\"` の陰に秘密のファイルの `cat` を隠したコマンドも確認になり、これまで確認・記録していたものが素通りになることはありません。偶数本のバックスラッシュで終わる行は、もう次の行とつなぎません。継続とみなすのはシェルと同じく奇数本のときだけです。git ガードは変えていません。

### 文書

- **ガイドに、配る `looptrack`・更新の前の確かめ・置いた `looptrack` でのサインインを書きました。** 配置の文書と更新のガイドには配布ディレクトリ・起動の確認・止める前のマイグレーションの確認を書き足しています。AI エージェントのガイドはサインインのコマンドを setup が置いた `looptrack` の絶対パスで示し、その `looptrack` が名前で見つからないときの対処も足しました。FAQ は古い `looptrack` を setup ツールで直すよう案内します。
- 開発に加わる人向け: 開発版は作業ツリーに置きます。`CONTRIBUTING.md` のビルドの手順は `./bin/looptrack` に作るようになりました。`~/.local/bin`（サーバ版の setup が配布物を置く場所）に写さないことと、`go install` を使わないことも書いてあります。

### 1.0.0-rc.4 から上げるとき

- この版にマイグレーションはありません。
- **1 行の `--upgrade` を 1 度だけ手で実行してください。** 自動更新はサーバに保存した `install.sh` の写しを動かし続けるので、新しいものはこれで入れます: `curl -fsSL https://raw.githubusercontent.com/howashoji/looptrack/main/deploy/install.sh | sudo sh -s -- --upgrade`。サーバが既にこの版でも配布ディレクトリをそろえ、`.env` に `LOOPTRACK_DIST_DIR` を足します。起動し直すよう出たらそのとおりにしてください。
- 古い setup が書いた `compose.yaml` なら、その `--upgrade` の前に `services.looptrack.volumes` へ `- ./dist:/dist:ro` を足します。MySQL の構成では `volumes:` が無いので、作ってから足してください。
- `install.sh` が `.env` のある行で止まったら、その値を単引用符で囲みます（`KEY='…'`）。
- サーバが新しい `looptrack` を配り始めると、古いものを使うセッションに【配布スクリプトの更新】が出ます。AI に setup ツールを呼ばせ、返った手順を実行してください。`looptrack` が置き換わって置き場が PATH に入ります。最後に AI のアプリと端末を開き直すこと。

## [1.0.0-rc.4] - 2026-09-30

Fourth release candidate for 1.0.0, relative to `v1.0.0-rc.3`. It fixes MCP
behind a reverse proxy, `looptrack migrate` with the minimum MySQL grants, and
the rollback of the automatic server update. To get the fixed rollback, run the
one-line `--upgrade` once by hand ("Moving from 1.0.0-rc.3" below).

### Fixed

- **Behind a reverse proxy: MCP works on a server that listens on 127.0.0.1.**
  The MCP library's protection against DNS rebinding refused (403) every
  request received on a loopback address whose `Host` was not a loopback name.
  A server installed with `install.sh` (systemd) listens on 127.0.0.1 behind
  nginx or Caddy, which pass the public host name, so none of its MCP requests
  got through. The check runs in looptrack itself, before authentication: a
  request received on a loopback address is let through when its `Host`
  (without the port) is a loopback name (127.0.0.0/8, `::1`, `localhost`) or
  the host of `LOOPTRACK_PUBLIC_URL` (case-insensitive), and is refused with
  403 otherwise. `X-Forwarded-Host` is not trusted. Without a public URL (the
  desktop app), only loopback names are accepted, as before; requests received
  on other addresses (inside a container, say) are not checked, as before.
- MySQL: `looptrack migrate` works with the minimum grants when there is
  nothing to apply. MySQL asks for the `CREATE` privilege for
  `CREATE TABLE IF NOT EXISTS` even when the table already exists, so an
  application user holding only the grants in `deploy/grants.sql` (`SELECT` on
  `schema_migrations`) failed with error 1142 on every migrate. Because of
  this, the automatic update of a MySQL server failed after stopping the
  service and put the previous version back every time, even for a version
  that does not change the database. A manual `install.sh --upgrade` without
  `LOOPTRACK_SETUP_MIGRATE_DSN` failed at the same migrate as well, and left the
  service stopped. migrate creates `schema_migrations` only when it cannot see
  the table; with a migration still to apply, the missing privilege is still
  reported as an error.
- The automatic server update always puts the previous version back once it
  has stopped the service. The previous version was restored only when the
  installer stopped on one of its own error checks. A failing
  `systemctl daemon-reload` or `systemctl start`, any other command that failed
  on its way, or an interruption (`TERM`, say) left the service stopped. Every
  one of these puts the previous binary (with SQLite, also the database copy
  taken right after stopping) back once, starts it again, leaves a one-line
  reason in `journalctl -u looptrack-upgrade` and exits with a non-zero code. A
  failure to start the new version gets its own message. A manual `--upgrade`
  on a terminal still does not roll back.
- `install.sh` gives the right reason and the dnf commands. When
  `--auto-upgrade on` stops because neither `curl` nor `wget` is installed, it
  says they are needed to fetch the new release's archive, `SHA256SUMS` and
  signature once a day (the timer does not fetch `install.sh` again). The hints
  for installing `minisign` and `curl` give the dnf commands for AlmaLinux and
  similar systems (`minisign` comes from EPEL:
  `dnf install -y epel-release && dnf install -y minisign`) next to the apt
  ones in the installer's messages, and the deployment and updating guides give
  the dnf command for `minisign` too.

### Docs

- **Plainer wording across the documents.** The README, the user guides, the
  kit README, the AI guide, `CONTRIBUTING.md`, `SECURITY.md` and the other
  guides for adding projects and cloud agents were rewritten in plainer, more
  direct language (in both languages where a document has English and Japanese
  versions), with the facts, the strength of each requirement and the meaning
  of both languages kept as they were. `CHANGELOG.md` carries each version in
  English followed by Japanese, and the server design document describes the
  MCP `Host` check.

### Moving from 1.0.0-rc.3

- This version adds no migrations.
- The automatic update keeps running the copy of `install.sh` saved on the
  server and does not fetch a new one. To get the fixed rollback, run the
  one-line `--upgrade` once by hand:
  `curl -fsSL https://raw.githubusercontent.com/howashoji/looptrack/main/deploy/install.sh | sudo sh -s -- --upgrade`
  (it also refreshes the copy when the server is already on this version).
- If MCP clients were refused with 403 by a server behind a reverse proxy,
  check that `LOOPTRACK_PUBLIC_URL` holds the public URL the clients use; the
  host in it is the one that is accepted.

---

1.0.0 のリリース候補の 4 つ目で、下の変更は `v1.0.0-rc.3` からの差分です。リバースプロキシの後ろの MCP を直しました。MySQL の最小の権限での `looptrack migrate` と、サーバの自動更新の戻し方も直しています。直った戻し方を使うには 1 行の `--upgrade` を 1 度だけ手で実行します（下の「1.0.0-rc.3 から上げるとき」）。

### 修正

- **リバースプロキシの後ろ: 127.0.0.1 で待ち受けるサーバでも MCP が使えます。** MCP のライブラリが持つ DNS rebinding の対策は、ループバックのアドレスで受けた要求のうち、`Host` がループバックの名前でないものをすべて拒否していました（403）。`install.sh` で入れたサーバ（systemd）は 127.0.0.1 で待ち受け、前段の nginx や Caddy が公開のホスト名を渡します。MCP の要求は 1 つも通りませんでした。いまは looptrack 自身が認証より前に判定します。ループバックのアドレスで受けた要求は、`Host` がループバックの名前（127.0.0.0/8・`::1`・`localhost`）か `LOOPTRACK_PUBLIC_URL` のホストなら通し、それ以外は 403 で拒否します。比べるときはポートを除き、大文字小文字は問いません。`X-Forwarded-Host` は信じない作りです。公開の URL が無いときはこれまでどおりループバックの名前だけを通し、デスクトップ版はこれに当たります。コンテナの中のように、ほかのアドレスで受けた要求もこれまでどおり判定しません。
- MySQL: 最小の権限でも適用するものが無ければ `looptrack migrate` が通ります。MySQL は、表が既にあっても `CREATE TABLE IF NOT EXISTS` に `CREATE` の権限を求めます。`deploy/grants.sql` の権限（`schema_migrations` には `SELECT`）だけを持つアプリケーションのユーザでは、migrate が毎回エラー 1142 で失敗していました。その結果、MySQL のサーバの自動更新は、データベースを変えない版でもサービスを止めた後で失敗し、前の版に戻ることを毎回繰り返していました。`LOOPTRACK_SETUP_MIGRATE_DSN` を渡さずに手で実行する `install.sh --upgrade` も同じ migrate で失敗し、こちらはサービスが止まったまま残ります。いまの migrate は、`schema_migrations` が見えないときだけ作ります。適用する移行が残っていれば、権限の不足はこれまでどおりエラーとして知らせます。
- サーバの自動更新はサービスを止めた後なら必ず前の版に戻します。これまで前の版に戻るのはインストーラ自身の検査で止まったときだけでした。`systemctl daemon-reload` や `systemctl start` の失敗・途中のほかのコマンドの失敗・`TERM` などの中断では、サービスが止まったまま残っていました。いまはどの場合も前の実行ファイルを 1 回だけ戻して起動し直します。SQLite なら止めた直後に取った DB の控えも戻します。理由は 1 行 `journalctl -u looptrack-upgrade` に残ります。終了コードは 0 以外です。新しい版が起動しないときもそれと分かるメッセージを出すようになりました。端末で手動で実行する `--upgrade` はこれまでどおり戻しません。
- `install.sh` が正しい理由と dnf のコマンドを示します。`curl` も `wget` も無いために `--auto-upgrade on` が止まるとき、理由を「1 日 1 回、新しい版の書庫と `SHA256SUMS` と署名を取るのに要る」と示すようになりました。タイマは `install.sh` を取り直しません。インストーラの案内では `minisign` と `curl` の入れ方に、apt に並べて AlmaLinux などの dnf のコマンドも示します。`minisign` は EPEL から入れるもので、コマンドは `dnf install -y epel-release && dnf install -y minisign` です。配置と更新のガイドにも `minisign` の dnf のコマンドを足しました。

### 文書

- **文書の言い回しを平易に。** README・利用者ガイド・kit の README・AI 向けのガイド・`CONTRIBUTING.md`・`SECURITY.md` と、プロジェクトの追加やクラウドのエージェントのガイドを、より平易で率直な言い回しに書き直しました。英語と日本語の両方がある文書は両方です。事実・各要件の強さ・日英の意味はそのままにしてあります。`CHANGELOG.md` は各版を英語の後に日本語で載せるようになり、サーバの設計の文書には MCP の `Host` の判定を書き足しました。

### 1.0.0-rc.3 から上げるとき

- この版に移行（マイグレーション）はありません。
- 自動更新はサーバに保存した `install.sh` の写しを動かし続け、新しいものを取ってきません。直った戻し方を使うには 1 行の `--upgrade` を 1 度だけ手で実行してください: `curl -fsSL https://raw.githubusercontent.com/howashoji/looptrack/main/deploy/install.sh | sudo sh -s -- --upgrade`。サーバが既にこの版でも写しは新しくなります。
- リバースプロキシの後ろのサーバで MCP のクライアントが 403 で拒否されていたなら、`LOOPTRACK_PUBLIC_URL` にクライアントが使う公開の URL が入っていることを確かめます。通すのはその URL のホストです。

## [1.0.0-rc.3] - 2026-09-29

Third release candidate for 1.0.0, relative to `v1.0.0-rc.2`. A Linux server
can be installed and upgraded with one line, can update itself every day if you
turn that on, and tells administrators about new versions. GitHub Releases ship
the server binaries as archives, so read "Moving from 1.0.0-rc.1 / rc.2" if a
script downloads them.

### Added

- **Linux servers: a one-line installer.** On a Linux server,
  `curl -fsSL https://raw.githubusercontent.com/howashoji/looptrack/main/deploy/install.sh | sudo sh`
  runs the installer from `main`. Without `--from` it downloads the newest
  release's `looptrack_<version>_linux_<arch>_server.tar.gz` from GitHub
  Releases (`--version <version>` picks one), checks it against `SHA256SUMS` and,
  when `minisign` is installed, the signature of `SHA256SUMS`
  (`--require-signature` makes the signature mandatory), and only then unpacks
  it and installs `looptrack`. The script itself is only fetched over HTTPS and
  cannot verify itself; download and read it first if you prefer. `--from`
  still takes a local `deploy/release/dist.sh build` output or a server's
  distribution directory (bare binaries). The installer is for Linux only;
  elsewhere it stops before changing anything and points to the desktop app.
- Administrators: opt-in automatic server updates.
  `install.sh --auto-upgrade on|off` (`LOOPTRACK_INSTALL_AUTO_UPGRADE`; off by
  default; systemd only; needs `minisign`) installs a daily
  `looptrack-upgrade.timer` that runs the copy of `install.sh` kept on the
  server with `--upgrade --require-signature --yes --only-newer`. It never moves
  to an older version, and if a run fails after the service was stopped, it puts
  the previous version back and starts it again. With MySQL, a new version with
  migrations to run is not installed unattended (run `--upgrade` on a terminal).
  It is refused for compose and `--no-start` servers.
  `journalctl -u looptrack-upgrade` shows what each run did. `--only-newer` can
  also be passed by hand, and the new `looptrack migrate --check` lists pending
  migrations without applying them and exits with code 3 when there are any.
- Administrators: the server tells you about new versions. It checks the
  list of releases on GitHub at startup and every 24 hours, and tells you only
  about a version whose `SHA256SUMS` signature checks out and whose release
  carries the file for your OS and CPU. It follows the kind of version you run
  (an rc hears about rcs too, a stable release only about stable releases), and
  a failed check (offline, say) keeps the previous notice. The notice appears
  in a strip for administrators (with the one-line update command), in
  `looptrack doctor` run with an administrator's token, and in the server log.
  `LOOPTRACK_UPDATE_CHECK=off` stops checking (no connection to GitHub),
  `LOOPTRACK_UPDATE_CHANNEL` (`stable` or `prerelease`) chooses what to follow,
  and `LOOPTRACK_UPDATE_URL` points the check at another `https://` endpoint of
  the same form. The CLI does not check GitHub, and a build you made yourself
  (`dev`) is not checked. The desktop app gets the same notices in its tray.
- MySQL: `looptrack grants print|apply`. The minimum MySQL grants
  (`deploy/grants.sql`) are built into `looptrack`. `grants print` prints them
  for the database and user in `LOOPTRACK_DSN` (not only `im` and `im_app`);
  `grants apply` asks for administrative credentials on the terminal (never
  shown or stored), creates a missing database or application user after
  asking, creates the tables if they are missing, applies the grants, and
  checks that the application user can read.
- Local mode: a backup before each database upgrade. Before a new version
  migrates existing data in the local SQLite database, a server in
  `LOOPTRACK_LOCAL_MODE` (and the desktop app) copies `looptrack.db` into the
  `backups` folder of the data folder (`looptrack.db.<UTC time>`) and keeps the
  two newest copies. If the copy cannot be made, it neither migrates nor
  starts.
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
  (PreToolUse on `mcp__.*`), hands the server the tool call's ID and the
  conversation's session ID right before a looptrack MCP tool runs, so MCP
  `next` and the lists can tell a start by another conversation of the same
  user from your own, even over the same MCP connection. It is cut off after
  1.5 seconds and lets the call through on any failure;
  `looptrack issue init --no-session-bind` leaves it out. When the
  token-accounting hook sends the snapshot for an MCP call, the server also
  ties that start to the conversation (migration `0006_issue_event_sessions`),
  so the CLI can tell the two apart as well. Other agents are not affected.
- AI agent hooks: `LOOPTRACK_LOOP_HOOK_LOG=1` records hook verdicts. Every
  verdict (the core hooks included) is appended as one JSONL line to
  `<state dir>/.looptrack-freshness/hook-log.jsonl`, holding only the time, the
  hook, the event, the decision, the session and a word for the kind of reason.
  It never records the command, the prompt, the wording of the reason or a path. It rotates
  at 1 MiB. Off by default.

### Changed

- **GitHub Releases ship the server binaries as archives.** Each of the six
  targets is `looptrack_<version>_<os>_<arch>_server.tar.gz` (Linux, macOS) or
  `looptrack_<version>_windows_<arch>_server.zip` (Windows). An archive unpacks
  into a single folder, `looptrack_<version>_<os>_<arch>_server/`, holding
  `looptrack` (`looptrack.exe`), `NOTICE`, `OFL-BIZUDGothic.txt` and `LICENSE`.
  The bare binaries `looptrack_<version>_<os>_<arch>[.exe]` and the standalone
  `install.sh` and `grants.sql` are no longer release assets, and the archives
  do not contain them either. The desktop app's assets keep their names, and
  `NOTICE` and `OFL-BIZUDGothic.txt` are still attached on their own.
  `SHA256SUMS` lists the archives and, in addition, the binary inside each
  archive under its previous name (`looptrack_<version>_<os>_<arch>[.exe]`), so
  a binary taken out of an archive can still be checked against the signed
  list. Because those lines name files that are not attached, check a single
  line with `grep … | sha256sum -c -`, or use
  `sha256sum -c --ignore-missing SHA256SUMS`.
- The server's distribution directory and `self-update` are unchanged.
  `LOOPTRACK_DIST_DIR` still holds bare binaries named
  `looptrack_<version>_<os>_<arch>[.exe]`; archives placed there are not
  listed or served. To distribute an official release, take `looptrack` out
  of each archive, put it under that name, and put the release's `SHA256SUMS`
  and `SHA256SUMS.minisig` next to it as they are (see "The looptrack you
  distribute to users" in the updating guide).
- MySQL: the installer applies the grants in the same run. With MySQL and
  the minimum grants, `install.sh` used to stop after `looptrack setup` and ask
  you to run `grants.sql` yourself and then run it again. It asks for
  administrative credentials on the terminal at that point, runs
  `looptrack grants apply`, checks that the application user can read, and
  goes on to start the server and check it. If the credentials are wrong it
  stops without starting anything and, when run again, continues from the
  question. `--upgrade` does the same when a new version adds tables. Without a
  terminal (systemd only), pass `LOOPTRACK_INSTALL_DB_ADMIN_USER` and
  `LOOPTRACK_INSTALL_DB_ADMIN_PASSWORD_FILE`.
- MySQL: `looptrack setup` (and so the installer) creates a missing
  database. When the database in the connection string did not exist yet,
  setup stopped at the connection, before the migration, so the installer never
  got as far as creating it. Setup notices the missing database, asks for
  administrative credentials on the terminal (once; never shown or stored),
  asks whether to create the database (even with `--yes`), and creates it and
  the application user, the tables and the grants the same way as
  `looptrack grants apply` before carrying on. An existing database is left as
  it is. Answer no, or run without a terminal, and it stops without creating
  anything and shows the `CREATE DATABASE` statement to run yourself.
- Release candidates are the Latest release until 1.0.0 is out. Until a
  stable `vX.Y.Z` tag exists, a release candidate is published as the Latest
  release on GitHub Releases (not as a pre-release) and gets the `latest` tag on
  GHCR, so the one-line installer (which reads `releases/latest`) installs it.
  Release candidates published after 1.0.0 go back to being pre-releases.
- Verification records follow the language of the user who records them.
  The comment that `verify` (and MCP `report_verify`) leaves is written in the
  recorder's language, chosen the same way as everything else shown to that
  user; records already stored are unchanged. In English, the mark for a result
  reported over MCP reads "self-reported via MCP" everywhere.
- Administrators: creating a project fills in omitted values the same way on
  every path. `looptrack project create` no longer requires `--prefix` and
  `--name` (they default to the slug in upper case and the slug, as on the admin
  page and in MCP `create_project`), and the first project created by
  `looptrack setup` gets the default sort order (100) like the others. An
  explicit `--order 0` is kept as 0.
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

- **CLI: `self-update` checks the listed version against the signature.** It
  used to trust the version in the (unsigned) distribution listing alone, so a
  listing could pair an older release's correctly signed `SHA256SUMS` with a
  higher version number and roll the CLI back. It requires the file name in the
  signed `SHA256SUMS` (and, for a release, the version in the signature's
  trusted comment) to match the listed version, OS and CPU, and replaces nothing
  otherwise. Going back to an older version still needs `--force`.
- An older looptrack no longer runs on a database migrated by a newer one.
  `migrate`, `setup`, local mode and `serve` on a team server (and the desktop
  app) refuse a database that has applied migrations they do not know, instead
  of using data in the newer shape. To go back, restore the database from a
  backup taken before the newer version migrated it. When a migration in
  `install.sh --upgrade` fails after applying something, the installer says to
  restore the database from the backup as well.
- AI agent setup: MCP `setup` no longer replaces a `looptrack` that is
  already installed. When `~/.local/bin/looptrack` (on Windows,
  `%LOCALAPPDATA%\Programs\looptrack\looptrack.exe`) exists, the returned
  command neither downloads nor replaces it and only runs `init` with it, so a
  server distributing an older version can no longer downgrade a newer local
  one (the next `setup` suggests `self-update` when the local one is older).
- Codex: MCP `setup` prefixes the environment variables. Codex picks up
  the variables `init` writes into `.codex/config.toml` only after a restart,
  so, as for Copilot, the returned commands (including the token check) carry
  `LOOPTRACK_API_URL` and `LOOPTRACK_PROJECT`.
- Token accounting covers every operation that records an event. Tokens are
  also attached to MCP `next` (when it starts an issue), `report_verify` and
  `assign_issue`, and to the CLI's `issue assign` when the assignee changes, so
  these no longer show up as unattributed. A snapshot that failed to send and was
  resent later is attached to the original operation even after the attach
  window has passed (migration `0005_usage_snapshots_attempted_at`; a server that
  does not know the new field gets the snapshot again without it). Unsent
  snapshots are kept per server and project and resent only to the project they
  came from (older ones without that information are not resent and are dropped
  after 7 days), and snapshots taken while signed out are kept and sent after
  `looptrack issue login`. Send failures are no longer silent: the session-start
  summary reports the last failure and how many snapshots are waiting.
- Administrators: export and import respect archived projects.
  `looptrack export` leaves archived projects out unless `--archived` is given,
  and `looptrack import` refuses to import into a project that is archived
  (replacing it would erase the data kept there; unarchive it first).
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
- The English refusal of `self-update` on a server installed with
  `install.sh` points to a heading that exists: the "Server" section of the
  updating guide.

### Docs

- **New "Token reports" guide.** What is recorded, when it is sent and what is
  never sent, how to turn it off, attribution and recovering unattributed usage,
  report requests, building the PDF by hand, the ledger, and the settings. The
  README links to it.
- The "Updating" guide covers the new-version notices and the server's
  automatic updates, including when an automatic update is skipped and what
  to do then.
- README and guide introductions describe Looptrack as external memory for
  AI coding agents that makes loop engineering possible, and the README's
  description of the web UI matches the current screens.

### Moving from 1.0.0-rc.1 / rc.2

- The assets of `v1.0.0-rc.1` and `v1.0.0-rc.2` stay as they were.
- Servers installed with the `install.sh` of rc.1 or rc.2 upgrade with the new
  line: `curl -fsSL https://raw.githubusercontent.com/howashoji/looptrack/main/deploy/install.sh | sudo sh -s -- --upgrade`.
  It reads the `/etc/looptrack/install.conf`, `.env` and systemd unit (or
  `compose.yaml`) they left as they are. An old `install.sh` pointed at the new
  release with `--from` stops without replacing anything, because the release
  no longer carries bare binaries.
- Scripts that download `…/releases/download/<version>/looptrack_<version>_<os>_<arch>`
  directly must download the `_server` archive and unpack it instead (the
  getting-started guide has the steps for macOS, Linux and Windows).
- This version adds migrations `0005` (a column in `usage_snapshots`) and `0006`
  (the table `issue_event_sessions`, append-only: the application user gets
  `SELECT` and `INSERT` only). With MySQL and the minimum grants,
  `install.sh --upgrade` asks for administrative credentials and grants the new
  table; on a server set up with `looptrack setup` alone, run `looptrack migrate`
  and then `looptrack grants apply` (or the statements from
  `looptrack grants print`) before starting it.
- Once this version has migrated a database, do not put rc.1 or rc.2 back on it:
  they predate the check for newer migrations and would run on data in the newer
  shape. Restore the backup taken before the update instead.
- After `looptrack self-update`, run `looptrack issue init` again in each project
  so that Claude Code projects get the new `issue-session-bind` hook
  (`--no-session-bind` leaves it out).

---

1.0.0 のリリース候補の 3 つ目で、下の変更は `v1.0.0-rc.2` からの差分です。Linux のサーバを 1 行で入れて上げられるようになりました。選べば毎日自分で更新して新しい版を管理者に知らせます。GitHub Releases のサーバのバイナリは書庫になりました。ダウンロードするスクリプトがあるなら「1.0.0-rc.1 / rc.2 から上げるとき」を読んでください。

### 追加

- **Linux のサーバ: インストーラが 1 行に。** Linux のサーバで `curl -fsSL https://raw.githubusercontent.com/howashoji/looptrack/main/deploy/install.sh | sudo sh` を実行すると、`main` にあるインストーラが動きます。`--from` を付けなければ、最新のリリースの `looptrack_<version>_linux_<arch>_server.tar.gz` を GitHub Releases から取ってきます（`--version <version>` で版を選べる）。それを `SHA256SUMS` で照合します。`minisign` が入っていれば `SHA256SUMS` の署名も確かめます。`--require-signature` を付けると署名が必須です。そこまで通って初めて展開して `looptrack` を入れます。スクリプトそのものは HTTPS で取ってくるだけで、自分自身を検証できません。気になるなら先にダウンロードして中身を読んでください。`--from` はこれまでどおり手元の `deploy/release/dist.sh build` の出力か、サーバの配布ディレクトリ（素のバイナリ）を受け付けます。インストーラは Linux 専用です。ほかの環境では何も変えずに止まり、デスクトップ版を案内します。
- 管理者向け: サーバの自動更新を選んで有効にできます。`install.sh --auto-upgrade on|off`（`LOOPTRACK_INSTALL_AUTO_UPGRADE`）は毎日動く `looptrack-upgrade.timer` を入れます。既定は無効です。使えるのは systemd に限られ `minisign` も要ります。このタイマはサーバに残した `install.sh` の写しを `--upgrade --require-signature --yes --only-newer` 付きで実行するもの。古い版へ移ることはありません。サービスを止めた後で失敗したら、前の版を戻して起動し直します。MySQL で実行すべき移行を持つ新しい版は、無人では入れません（端末で `--upgrade` を実行する）。compose のサーバと `--no-start` のサーバでは拒否されます。各回で何をしたかは `journalctl -u looptrack-upgrade` で見られます。`--only-newer` は手で渡すこともできます。新しい `looptrack migrate --check` は未適用の移行を適用せずに並べ、1 つでもあれば終了コード 3 で終わります。
- 管理者向け: サーバが新しい版を知らせます。起動したときと 24 時間ごとに、GitHub のリリースの一覧を確かめます。知らせるのは `SHA256SUMS` の署名が正しく、しかもそのリリースに自分の OS と CPU 向けのファイルがある版に限ります。どの種類の版を追うかは動かしている版に合わせます。rc なら rc も知らせます。安定版なら安定版しか知らせません。オフラインなどで確認に失敗したときは、前のお知らせを残します。お知らせが出るのは管理者向けの帯（1 行の更新コマンドつき）・管理者のトークンで実行した `looptrack doctor`・サーバのログです。`LOOPTRACK_UPDATE_CHECK=off` で確認をやめ（GitHub に接続しない）、`LOOPTRACK_UPDATE_CHANNEL`（`stable` か `prerelease`）で追うものを選べます。`LOOPTRACK_UPDATE_URL` を使えば、確認先を同じ形の別の `https://` のエンドポイントに向けられます。CLI は GitHub を確かめず、自分でビルドしたもの（`dev`）も確認しません。デスクトップ版のトレイにも同じお知らせが出ます。
- MySQL: `looptrack grants print|apply`。MySQL の最小の権限（`deploy/grants.sql`）を `looptrack` に組み込みました。`grants print` は `LOOPTRACK_DSN` にあるデータベースとユーザに合わせて権限を出力します（`im` と `im_app` に限らない）。`grants apply` は管理者の資格情報を端末で尋ねます。表示も保存もしません。無いデータベースやアプリケーションのユーザは、尋ねてから作ります。テーブルが無ければテーブルも作ります。権限を付けて、アプリケーションのユーザが読めることを確かめます。
- ローカルモード: DB を移行する前に控えを取ります。新しい版がローカルの SQLite のデータベースにある既存のデータを移行する前に、`LOOPTRACK_LOCAL_MODE` のサーバとデスクトップ版は `looptrack.db` をデータフォルダの `backups` フォルダへ写します（`looptrack.db.<UTC time>`）。控えは新しいほうから 2 つを残します。写せなかったときは移行も起動もしません。
- CLI: `-` で標準入力から本文を読みます。標準入力から本文を読むようになったのは `looptrack issue comment <ID> -` と `issue new --body -`、それに `issue status`・`issue close`・`issue next` の `--comment -` です。`looptrack handoff append` が前からしていたのと同じです。空の入力は何も送らずに拒否します。これまでは `-` という文字そのものが本文として保存されていました。
- 雛形の受け入れ条件のまま着手すると注記が返ります。`acceptance.require_on_close` のあるプロジェクトで、「## 受け入れ条件」が雛形のままのイシューを In Progress にしたときの話です（`next` による着手も含む）。このままでは close が拒否される、という注記を返すようになりました。着手そのものは止めません。注記は CLI・REST の応答（`acceptance_notice`）・MCP の `set_status` と `next`・Web UI に出ます。
- Claude Code: 自分の MCP の着手と、ほかの会話の着手を見分けます。新しい core の hook `looptrack hook issue-session-bind`（`mcp__.*` の PreToolUse）が、looptrack の MCP のツールが動く直前に、ツール呼び出しの ID と会話のセッション ID をサーバに渡します。同じ MCP の接続を通っていても MCP の `next` と一覧は同じ利用者の別の会話による着手を自分の着手と区別できるようになりました。1.5 秒で打ち切ります。どんな失敗でも呼び出しは通します。`looptrack issue init --no-session-bind` ならこの hook を入れません。トークンの集計の hook が MCP の呼び出しのスナップショットを送ると、サーバはその着手を会話に結び付けます（移行 `0006_issue_event_sessions`）。これで CLI でも 2 つを見分けられます。ほかのエージェントには影響しません。
- AI エージェントの hook: `LOOPTRACK_LOOP_HOOK_LOG=1` で判定を記録します。core の hook を含むどの判定も、JSONL の 1 行として `<state dir>/.looptrack-freshness/hook-log.jsonl` に追記します。残すのは時刻・hook・イベント・決定・セッションと、理由の種類を表す語。コマンド・プロンプト・理由の文面・パスは決して残しません。1 MiB でローテーションします。既定は無効です。

### 変更

- **GitHub Releases のサーバのバイナリを書庫で配ります。** 6 つの対象はどれも `looptrack_<version>_<os>_<arch>_server.tar.gz`（Linux・macOS）か `looptrack_<version>_windows_<arch>_server.zip`（Windows）になりました。書庫を展開すると 1 つのフォルダ `looptrack_<version>_<os>_<arch>_server/` ができ、中身は `looptrack`（`looptrack.exe`）・`NOTICE`・`OFL-BIZUDGothic.txt`・`LICENSE` です。素のバイナリ `looptrack_<version>_<os>_<arch>[.exe]` と単独の `install.sh` と `grants.sql` はもうリリースの添付物ではありません。書庫にも入っていません。デスクトップ版の添付物は名前を変えず、`NOTICE` と `OFL-BIZUDGothic.txt` も引き続き単独で添付します。`SHA256SUMS` には書庫に加えて、各書庫の中のバイナリも前の名前（`looptrack_<version>_<os>_<arch>[.exe]`）で載せています。書庫から取り出したバイナリも署名つきの一覧で照合できます。これらの行は添付されていないファイルを指します。照合には 1 行だけを `grep … | sha256sum -c -` に渡すか `sha256sum -c --ignore-missing SHA256SUMS` を使ってください。
- サーバの配布ディレクトリと `self-update` は変わりません。`LOOPTRACK_DIST_DIR` に置くのはこれまでどおり `looptrack_<version>_<os>_<arch>[.exe]` という名前の素のバイナリです。そこに書庫を置いても一覧にも配布にも載りません。公式のリリースを配るなら、各書庫から `looptrack` を取り出してその名前で置き、リリースの `SHA256SUMS` と `SHA256SUMS.minisig` をそのまま隣に置いてください（更新のガイドの「利用者に配る looptrack（配布ディレクトリ）」）。
- MySQL: インストーラが権限を同じ流れで付けます。MySQL を最小の権限で使うとき、これまでの `install.sh` は `looptrack setup` の後で止まって `grants.sql` を自分で実行してからもう一度実行するよう求めていました。いまはその時点で管理者の資格情報を端末で尋ね、`looptrack grants apply` を実行します。アプリケーションのユーザが読めることを確かめたら、そのままサーバの起動と確認に進みます。資格情報が違っていれば何も起動せずに止まります。もう一度実行するとその問いから続きます。新しい版がテーブルを足すときは `--upgrade` も同じことをします。端末なしで動かすとき（systemd に限る）は、`LOOPTRACK_INSTALL_DB_ADMIN_USER` と `LOOPTRACK_INSTALL_DB_ADMIN_PASSWORD_FILE` を渡してください。
- MySQL: `looptrack setup` とインストーラが無いデータベースを作ります。接続文字列のデータベースがまだ無いと、setup は移行の前の接続の段階で止まっていました。インストーラはデータベースを作るところまでたどり着けませんでした。いまの setup はデータベースが無いことに気づくと、管理者の資格情報を端末で 1 度だけ尋ねます。表示も保存もしません。続けてデータベースを作るかを尋ね、これは `--yes` を付けていても尋ねます。作るときは `looptrack grants apply` と同じやり方で、データベース・アプリケーションのユーザ・テーブル・権限を作ってから先へ進みます。既にあるデータベースはそのまま。no と答えるか端末なしで実行すると、何も作らずに止まって自分で実行する `CREATE DATABASE` の文を示します。
- 1.0.0 が出るまではリリース候補を Latest にします。安定版の `vX.Y.Z` のタグができるまで、リリース候補は GitHub Releases で Latest のリリースとして公開します。プレリリースにはしません。GHCR では `latest` のタグを付けます。`releases/latest` を読む 1 行のインストーラが入れるのは、そのリリース候補です。1.0.0 の後に出すリリース候補は、プレリリースに戻ります。
- 検証の記録は記録した利用者の言語で書きます。`verify`（と MCP の `report_verify`）が残すコメントは、記録した人の言語で書かれます。言語の選び方はその利用者に見せるほかのものと同じです。既に保存された記録は変わりません。英語では MCP 経由で報告された結果の印が、どこでも「self-reported via MCP」になりました。
- 管理者向け: プロジェクトを作るとき、省いた値をどの経路でも同じように埋めます。`looptrack project create` は `--prefix` と `--name` を必須にしなくなりました。省くと管理ページや MCP の `create_project` と同じく、slug の大文字と slug になります。`looptrack setup` が作る最初のプロジェクトもほかと同じ既定の並び順（100）です。明示した `--order 0` は 0 のまま残ります。
- loop kit: `pre-tool-subagent-bound` がサブエージェントに識別子の照合も求めます。サブエージェントの指示文に足す注意に 1 つ加わりました。中の識別子（変数名や関数名・コミットの SHA・行番号・ファイルのパス）はどれも使う前に `git show` / `git grep` で実物と照合し、食い違いは 1 行で報告すること、です。自動では何も足されないエージェントのために、`background-process.md` にも同じ一文を載せています。
- loop kit: rules に作業規律が増えました。`working-discipline.md` に加わった規律は次のとおりです。共有の部品の両側を数えること・方法を変えて確かめ直すこと・集計の緑が何を示し何を示さないか・「X は起きない」テストの対照・ガードが取りこぼす形を探ること。変更が記録する golden を回すこと、rebase の直後にビルドと型の検査を回すこと、rules と状態をサブエージェントへ降ろすこと（指示文に写す定型つき）も入っています。

### 修正

- **CLI: `self-update` が一覧に載った版を署名と突き合わせます。** これまでは署名の無い配布の一覧にある版だけを信じていました。そのため一覧が古いリリースの正しく署名された `SHA256SUMS` と高い版番号を組み合わせれば、CLI を古い版へ戻せてしまいました。いまは署名つきの `SHA256SUMS` にあるファイル名が、一覧の版・OS・CPU と一致することを求めます。リリースなら、署名の trusted comment にある版も比べます。一致しなければ何も入れ替えません。古い版へ戻すにはこれまでどおり `--force` が要ります。
- 新しい looptrack が移行したデータベースでは、古い looptrack は動きません。`migrate`・`setup`・ローカルモード・チームのサーバの `serve` は、自分の知らない移行が適用されたデータベースを拒否するようになりました。デスクトップ版も同じです。これまでは新しい形のデータをそのまま使っていました。戻すには、新しい版が移行する前に取った控えからデータベースを戻してください。`install.sh --upgrade` の移行が何かを適用した後で失敗したときも、インストーラは控えからデータベースを戻すよう案内するようになりました。
- AI エージェントの導入: MCP の `setup` が、既に入っている `looptrack` を入れ替えなくなりました。`~/.local/bin/looptrack`（Windows では `%LOCALAPPDATA%\Programs\looptrack\looptrack.exe`）があれば、返すコマンドはそれをダウンロードも入れ替えもしません。それで `init` を実行するだけです。古い版を配るサーバが手元の新しい版を古い版に戻すことはもうできません。手元のほうが古いときは、次の `setup` が `self-update` を勧めます。
- Codex: MCP の `setup` が環境変数を前に付けます。Codex は、`init` が `.codex/config.toml` に書いた変数を再起動の後でしか読みません。そこで Copilot と同じく、返すコマンド（トークンの確認を含む）に `LOOPTRACK_API_URL` と `LOOPTRACK_PROJECT` を付けるようにしました。
- トークンの集計: イベントを記録する操作は、どれも集計に入ります。MCP の `next`（イシューに着手したとき）・`report_verify`・`assign_issue` と、担当が変わったときの CLI の `issue assign` にもトークンを付けるようにしました。これらが帰属なしとして出ることはもうありません。送れずに後で送り直したスナップショットは、付けられる期間を過ぎていても元の操作に付きます（移行 `0005_usage_snapshots_attempted_at`）。新しい欄を知らないサーバにはその欄を除いたスナップショットをもう一度送ります。未送信のスナップショットはサーバとプロジェクトごとに保ち、取ったプロジェクトにだけ送り直す仕組みです。その情報を持たない古いものは送り直さずに 7 日で捨てます。サインアウト中に取ったスナップショットは保っておき、`looptrack issue login` の後に送ります。送信の失敗も黙らなくなりました。セッションの開始の要約が最後の失敗と、送信を待つスナップショットの数を知らせます。
- 管理者向け: エクスポートとインポートが、アーカイブしたプロジェクトを尊重します。`looptrack export` は `--archived` を付けない限り、アーカイブしたプロジェクトを含めません。`looptrack import` はアーカイブしたプロジェクトへの取り込みを拒否します。置き換えるとそこに残したデータが消えるからです。先にアーカイブを解いてください。
- AI エージェントの hook が包まれたコマンドの中まで見ます。イシューの鮮度ガードと引き継ぎの完了の記録は、`git commit` / `push` / `merge` と `looptrack issue …` の呼び出しと完了（`close`・`status Done`）を見分けます。これらを次の形でも見分けるようになりました。`bash -c` / `sh -c` / `eval` で包んだもの・`sudo`・`env`・`nohup`・`xargs` のような前置の語の後ろにあるもの・`function` の中にあるもの・行の継続で分けたものです。入れ子のシェルと前置の語は git ガードや秘密のガードと同じやり方でほどきます。別の作業ツリーで引き継ぎのファイルだけをコミットした場合も、正しく見分けます。
- loop kit の暴走プロセスのガード: 引用符の無い `ps` の行を待ちループとして判定します。`ps` はコマンド行から引用符を落とします（`/bin/bash -c while true; do sleep 1; done`）。そのせいで、上限の無い待ちループ向けの短い閾値をすり抜けていました。
- loop kit のタスクモードの hook: サブエージェントの報告でモードが切り替わらなくなりました。Claude Code はサブエージェントの最終報告を `<agent-message …>` で包んで UserPromptSubmit に通します。その中の語で調査モードと実行モードが切り替わることはもうありません。その中のイシュー ID も鮮度ガードにとって利用者が触れたものには数えません。
- AI エージェントの hook: Go（RE2）が読めない正規表現を知らせます。`LOOPTRACK_LOOP_TASK_MODE_EXEC_RE`・`_INVEST_RE`・`LOOPTRACK_LOOP_RUNAWAY_ALLOW`・`LOOPTRACK_MCP_SERVER` は先読みなどを使って書くと黙って無視されていました。いまは hook が変数名とエラーをメッセージとして示し、その値を使わずに続けます。既定の語と除外は引き続き効きます。`LOOPTRACK_MCP_SERVER` は何にも一致せず、知らせるのは MCP のツールの呼び出しのときだけです。ガイドにも、これらが RE2 だと書きました。
- CLI: `looptrack issue init` が余計な `.gitignore` の行を足さなくなりました。作業ツリーの中の `.gitignore` にある否定でない規則で `.claude/.looptrack-freshness/` が既に無視されていれば、init は最上位の `.gitignore` に手を付けません。`.git/info/exclude` やグローバルの除外ファイルにしか無い規則は数えません。ほかのクローンとは共有されないからです。
- `install.sh` で入れたサーバでの `self-update` の英語の拒否が、実在する見出しを指します。指す先は更新のガイドの「Server」の節です。

### 文書

- **新しいガイド「トークンレポート」。** 何を記録するか・いつ送るか・何を決して送らないかを書きました。止め方・帰属と帰属なしの使用量の取り戻し方・レポートの依頼・PDF を手で作る方法・台帳・設定も説明しています。README からリンクしました。
- 「更新」のガイドで、新しい版のお知らせとサーバの自動更新を説明します。自動更新が見送られるのはどんなときか、そのときどうするかまで書きました。
- README とガイドの導入で、Looptrack をループエンジニアリングを可能にする AI のコーディングエージェントの外部記憶として説明するようにしました。README の Web UI の説明も、いまの画面に合わせています。

### 1.0.0-rc.1 / rc.2 から上げるとき

- `v1.0.0-rc.1` と `v1.0.0-rc.2` の添付物はそのまま残します。
- rc.1 や rc.2 の `install.sh` で入れたサーバは、新しい 1 行で上げます: `curl -fsSL https://raw.githubusercontent.com/howashoji/looptrack/main/deploy/install.sh | sudo sh -s -- --upgrade`。この 1 行は、それらが残した `/etc/looptrack/install.conf`・`.env`・systemd のユニット（または `compose.yaml`）をそのまま読みます。古い `install.sh` を `--from` で新しいリリースに向けても、何も入れ替えずに止まります。リリースに素のバイナリがもう無いからです。
- `…/releases/download/<version>/looptrack_<version>_<os>_<arch>` を直接ダウンロードするスクリプトは、代わりに `_server` の書庫をダウンロードして展開しなければなりません。macOS・Linux・Windows の手順は「始め方」のガイドにあります。
- この版で移行 `0005`（`usage_snapshots` の列）と `0006`（テーブル `issue_event_sessions`）が入ります。`issue_event_sessions` は追記のみで、アプリケーションのユーザが持つのは `SELECT` と `INSERT` だけです。MySQL を最小の権限で使っているなら、`install.sh --upgrade` が管理者の資格情報を尋ねて新しいテーブルに権限を付けます。`looptrack setup` だけで用意したサーバでは起動する前に `looptrack migrate` を実行し、それから `looptrack grants apply`（または `looptrack grants print` が出す文）を実行してください。
- この版がデータベースを移行したら、そこに rc.1 や rc.2 を戻さないこと。どちらも新しい移行を確かめる仕組みより前の版なので、新しい形のデータの上で動いてしまいます。代わりに更新の前に取った控えを戻します。
- `looptrack self-update` の後は各プロジェクトで `looptrack issue init` をもう一度実行してください。Claude Code のプロジェクトに、新しい `issue-session-bind` の hook が入ります（`--no-session-bind` なら入れない）。

## [1.0.0-rc.2] - 2026-09-25

Second release candidate for 1.0.0, relative to `v1.0.0-rc.1`. Administrators
can rename, archive and restore projects, and an AI agent can create a project
over MCP. MCP behind nginx no longer stalls.

### Added

- **Administrators: MCP `create_project` tool.** Creates a project and adds the
  caller as its admin in one transaction, through the same code path as the
  admin page (`POST /admin/projects`); the values follow the rules of
  `looptrack project create`. When `setup` cannot find the project, its error
  tells an administrator that `create_project` can create it (confirming the
  slug, prefix and width with the user first, since the prefix and width cannot
  be changed later) and tells anyone else to ask an administrator.
- Administrators: rename, archive and restore projects.
  `/admin/projects` gains "Display name and archiving" for each project:
  change the display name (the slug, the prefix and issued IDs stay as they
  are), or archive the project after typing its slug to confirm. Archiving is a
  soft delete: the project leaves every listing (hub, REST, MCP, CLI) and new
  issues, updates and comments are refused on every path, while its issues,
  comments and history are kept. "Archived projects" at the bottom of the page
  restores it. On the server, `looptrack project rename <slug> <display name>`
  changes the display name, `looptrack project archive|unarchive <slug>` do the
  same as the page, and `looptrack project list` hides archived projects unless
  `--archived` is given. Migration `0004_projects_archived` adds
  `projects.archived_at`; database grants are unchanged.
- Loop kit: `pre-tool-subagent-model` hook. Stops a Claude Code subagent
  launch (`Task`/`Agent`) with `deny` when no `model` is given, and shows how
  to pick one by difficulty (haiku / sonnet / opus). Skips `subagent_type:
  fork`, a type whose definition file already sets `model:`, and names listed
  in `LOOPTRACK_LOOP_SUBAGENT_MODEL_ALLOW`.

### Changed

- **The remaining Japanese-only messages are in English too.** They follow
  the language of the connection (MCP) or of the terminal (CLI,
  `LOOPTRACK_LANG`), like the rest of Looptrack: the MCP prompts (`loop`,
  `review`, `setup`) and their errors; the messages about assignment,
  membership and usage-sending settings, and the `report_verify` guidance;
  errors and warnings about credentials, keys, passwords and the local server
  (server log warnings use the language of whoever started the server); errors
  from importing and from reading Markdown and JSON; the comments in the
  `compose.yaml` and `Dockerfile` that `looptrack setup` writes, and the loop
  section `looptrack issue init` writes into `AGENTS.md`; and the hooks'
  input/output errors, the `verify` command runner and the Copilot usage hint.
  Words that are matched as input (such as the `## コメント` heading and the
  answer `はい`) are unchanged.

### Fixed

- **Behind nginx: MCP responses are no longer buffered.** The server sends
  `X-Accel-Buffering: no` on every `/mcp` response, so the SSE stream of
  `subscriptions/listen` reaches the client even when nginx keeps its default
  `proxy_buffering on` (clients such as Copilot CLI gave up after 10 seconds).
  DEPLOY.md also asks for `proxy_buffering off;` in a hand-written nginx
  configuration.
- Loop kit, git guard: an unquoted Windows absolute path to `git.exe` is
  recognised. `pre-tool-git-guard` reads the command both with POSIX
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

- **Installing on a remote server by pasting one prompt.** The AI agents guide
  gains ready-to-paste prompts for Claude Code, Codex, GitHub Copilot (VS Code)
  and Copilot CLI, what to prepare, where your hands are still needed (the
  install command in Claude Code even in auto mode, a second restart of Copilot
  CLI after authorisation, the token check in Codex before it restarts), and
  what to check when it goes wrong. The prompts pass `project` to the `setup`
  tool (Codex shares one MCP configuration across projects), and the token is
  never handed to the agent (sign-in uses `looptrack issue login --browser`).
- New "Updating" guide. What is automatic and what is manual when updating
  the CLI (`self-update` and the notice about updated distribution scripts),
  the server (`install.sh --upgrade`, or a server set up with `looptrack setup`
  alone), and the looptrack you distribute to users.

---

1.0.0 のリリース候補の 2 つ目で、下の変更は `v1.0.0-rc.1` からの差分です。管理者はプロジェクトの名前の変更・アーカイブ・復元ができるようになり、AI エージェントは MCP でプロジェクトを作れます。nginx の後ろで MCP が止まる問題も直りました。

### 追加

- **管理者向け: MCP の `create_project` ツール。** プロジェクトを作って呼び出した人をその管理者に加えるまでを、1 つのトランザクションで行います。通る道は管理ページ（`POST /admin/projects`）と同じで、値は `looptrack project create` の規則に従います。`setup` がプロジェクトを見つけられないときのエラーも変わりました。管理者には `create_project` で作れることを伝え、それ以外の人には管理者に頼むよう伝えます。プレフィックスと桁数は後から変えられないので、作る前に slug・プレフィックス・桁数を利用者に確かめるよう添えています。
- 管理者向け: プロジェクトの名前の変更・アーカイブ・復元。`/admin/projects` の各プロジェクトに「表示名とアーカイブ」が加わりました。表示名を変えるか（slug・プレフィックス・発番済みの ID はそのまま）、slug を打ち込んで確かめたうえでプロジェクトをアーカイブできます。アーカイブは論理削除です。プロジェクトはハブ・REST・MCP・CLI のどの一覧からも消え、新しいイシュー・更新・コメントはどの経路でも拒否されます。イシュー・コメント・履歴は残ります。ページの下の「アーカイブしたプロジェクト」から復元できます。サーバでは `looptrack project rename <slug> <display name>` で表示名を変えます。`looptrack project archive|unarchive <slug>` でページと同じことをします。`looptrack project list` は `--archived` を付けない限りアーカイブしたプロジェクトを出しません。移行 `0004_projects_archived` が `projects.archived_at` を足します。データベースの権限は変わりません。
- loop kit: `pre-tool-subagent-model` hook。`model` を指定せずに Claude Code のサブエージェント（`Task`/`Agent`）を起動すると `deny` で止め、難しさに応じた選び方（haiku / sonnet / opus）を示します。止めないのは `subagent_type: fork`・定義ファイルが既に `model:` を決めている型・`LOOPTRACK_LOOP_SUBAGENT_MODEL_ALLOW` に挙げた名前の 3 つです。

### 変更

- **日本語だけだった残りのメッセージにも、英語が付きました。** ほかの Looptrack と同じく、接続（MCP）か端末（CLI・`LOOPTRACK_LANG`）の言語に従います。対象は次のとおりです。MCP のプロンプト（`loop`・`review`・`setup`）とそのエラー。担当・メンバー・使用量の送信の設定についてのメッセージと、`report_verify` の案内。資格情報・鍵・パスワード・ローカルのサーバについてのエラーと警告で、サーバのログの警告はサーバを起動した人の言語になります。インポートと、Markdown・JSON の読み込みのエラー。`looptrack setup` が書く `compose.yaml` と `Dockerfile` のコメントと `looptrack issue init` が `AGENTS.md` に書く loop の節。それに hook の入出力のエラー・`verify` のコマンドの実行部・Copilot の使用量のヒント。入力として照合される語（`## コメント` の見出しや、答えの `はい` など）は変えていません。

### 修正

- **nginx の後ろ: MCP の応答をバッファしなくなりました。** サーバは `/mcp` のすべての応答に `X-Accel-Buffering: no` を付けます。だから nginx が既定の `proxy_buffering on` のままでも、`subscriptions/listen` の SSE のストリームがクライアントに届きます。Copilot CLI のようなクライアントは、これまで 10 秒で諦めていました。DEPLOY.md でも手で書く nginx の設定に `proxy_buffering off;` を求めるようにしました。
- loop kit の git ガード: 引用符の無い Windows の絶対パスの `git.exe` を認識します。`pre-tool-git-guard` はコマンドを POSIX のエスケープと Windows の規則（バックスラッシュはエスケープではない）の両方で読むようになりました。そのため `C:\tools\git.exe add -A` はすり抜けずに `git add -A` と同じように判定されます。Git Bash での動きは前とまったく同じ。空白を含むパスはこれまでどおり引用符で囲まないと認識されません。
- loop kit の秘密のガード: 名前が見えているグロブを確認します。`pre-tool-secrets-guard` は `.env*` や `id_rsa*` を読む・写すコマンドの前に尋ねるようになりました。末尾のグロブを落とした残りが秘密を名乗っているからです。`ls` のような一覧だけのコマンドには影響しません。名前を伏せるグロブ（`*`・`.e*`）はこれまでどおり捕まえません。
- loop kit の秘密のガード: 行末のコメントのアポストロフィで、雛形の例外が壊れなくなりました。`cp .env.example .env  # don't …` は閉じていない引用符と取り違えられて確認になっていました。いまは引用符の外の `#` のコメントを飛ばします。

### 文書

- **プロンプトを 1 つ貼るだけでリモートのサーバにつなげます。** 「AI ごとの手引き」のガイドに、Claude Code・Codex・GitHub Copilot（VS Code）・Copilot CLI 向けの貼るだけのプロンプトが加わりました。用意するもの・まだ手を動かす必要がある所・うまくいかないときに確かめることも書いています。手を動かす所は auto モードでも Claude Code で要るインストールのコマンド・認可の後の Copilot CLI の 2 回目の再起動・再起動の前の Codex でのトークンの確認です。プロンプトは `setup` のツールに `project` を渡します。Codex は 1 つの MCP の設定をプロジェクトの間で共有するためです。トークンはエージェントに決して渡しません（サインインには `looptrack issue login --browser` を使う）。
- 新しいガイド「更新」。更新するとき何が自動で何が手作業かは、CLI（`self-update` と、更新された配布スクリプトについてのお知らせ）・サーバ（`install.sh --upgrade`、または `looptrack setup` だけで用意したサーバ）・利用者に配る looptrack のそれぞれについて説明します。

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
[1.8.1]: https://github.com/howashoji/looptrack/releases/tag/v1.8.1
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
