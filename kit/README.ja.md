# kit — 各プロジェクトへ配る hook / rules / skill（core / loop）

*English: [README.md](README.md)*

Looptrack は AI コーディングエージェントの外部記憶となり、ループエンジニアリングを実現するイシュー管理ツールです（[README](../README.ja.md)）。kit はコーディング AI をその記憶につなぐ部品です。`core` はセッションの冒頭で作業単位の課題を読ませます。更新を後回しにさせないのも作業ごとのトークンを記録するのも core の役目です。`loop` はその上に、AI が自分でループを回すための規律を足します。設計は [docs/server/DESIGN.md](../docs/server/DESIGN.md) を見てください。

ここに置けるのは**どのプロジェクトでも同じように効くもの**だけです。`looptrack issue init` と MCP の setup ツールが
ここから各プロジェクトへ配ります。プロジェクト固有の分岐は入れません。汎用でないものはそもそもここに置かないでください。
固有の運用はサーバのプロジェクト別ルール（`looptrack project rules set`）か、そのプロジェクトの運用文書に置きます。

| 層 | 何が入るか | 入れ方 |
| -- | -- | -- |
| **core** | 汎用で、かつイシュー管理サーバの活用に不可欠 | init / setup が無条件に入れる |
| **loop** | 汎用だがサーバ無しでも成り立つ規律。core と組み合わせると「起票 → 着手 → 実装 → 検証 → クローズ → 次へ」を AI が自走する基盤になる | 利用者が AI を介して要 / 不要を選ぶ（`init --loop` / `--no-loop` / `--remove-loop`） |
| 対象外 | 特定のプロジェクト・スタック・外部ツールに依存するもの | 配らない |

「効くループ」の列は、その項目が 3 層のループのどれを回すかを示します（① AI の作業・② 人の判断・③ 外からの反応。
[DESIGN.md](../docs/server/DESIGN.md)）。
② の「人の判断待ち」と ③ の「外からの反応」を AI に持ちかけさせる指示と `summary` の 3 層表示は、このシステム無しでは成り立ちません。
そのため core に入れてあります。

サーバの prompt `review` / `loop` と `guide`（共通規則）も、実は ②③ に効いています。こちらはサーバから直接 AI に届くもので、配布物ではありません。

## core — 無条件に配るもの

| 何を配るか | 種類 | 何をする | なぜ汎用か | 検証 | 効くループ |
| -- | -- | -- | -- | -- | -- |
| `looptrack issue`・`looptrack hook` | CLI・フック本体（配布物の実行ファイル） | イシュー操作・鮮度ガード・トークン付与 | サーバの API を叩くだけで、プロジェクトの中身を知らない | `internal/clitest`・`internal/client/hook/core` | ①②③（`next`・`verify`・`list --status "In Review"`・`list --has-feedback`・`summary`） |
| SessionStart の `summary --agent` | hook | 3 層の要約（① いまの周・② 人の判断待ち・③ 外からの反応）と通知（未付与・依頼・導入状態）を冒頭に注入し、導入済みを通知する | サーバが返す summary をそのまま出す。既定の slug と URL は `LOOPTRACK_PROJECT` / `LOOPTRACK_API_URL` から取る | `internal/client/hook/core` | ①②③（3 層の見出しを毎セッション注入する） |
| 鮮度ガード（UserPromptSubmit / PostToolUse の mark・Stop の check） | hook | 参照したのに更新していないイシューがあれば Stop を差し戻す | 判定はサーバの更新イベントだけを見る。言語もスタックも問わない | `internal/client/hook/core` | ① |
| トークン計測（`looptrack hook usage`。PostToolUse `mcp__.*`・Stop・SessionEnd） | hook | MCP 操作・ターン終了・セッション終了のトークン消費を送る | 会話記録の読み取りは AI ごとのアダプタに閉じていて、プロジェクトには依存しない | `internal/client/usagesnap` | ①（計測。どの層の消費も記録する） |
| 会話記録の自動送信（`looptrack hook transcript`。Stop・SessionEnd・**Claude Code と Codex**） | hook | 端末のオプトイン `LOOPTRACK_SESSION_TRANSCRIPTS=1` とプロジェクトのルール `session.transcripts` の**両方が入**のときだけ、このセッションの会話記録を自分だけが読める置き場へ送る（Stop は 10 分に 1 回まで。切り離した子プロセスが `session transcript push` と同じ本体で送る。送れなければ「どれを送るか」だけを退避する。`init --no-transcript` で入れない） | 探し方と変換は AI ごとのアダプタと `internal/client/transcript` に閉じていて、プロジェクトには依存しない | `internal/client/hook/core` | —（別の端末で前の会話を fork して続きから読む） |
| MCP の呼び出しの合鍵（`looptrack hook issue-session-bind`。PreToolUse `mcp__.*`・**Claude Code だけ**） | hook | looptrack の MCP のツールを呼ぶ直前に、ツール呼び出しの ID と会話のセッション ID をサーバへ届ける（同期・1.5 秒で打ち切り・失敗しても何も出さずに通す。`init --no-session-bind` で入れない） | 送るのは hook の入力の 2 つの値だけで、プロジェクトの中身を知らない | `internal/client/hook/core`・`internal/server` | ①（`next`・一覧が、同じ利用者の別の会話の着手を見分ける） |
| 判断の依頼の答えの記録（`looptrack hook post-ask-decision-answer`。PostToolUse `AskUserQuestion`・**Claude Code だけ**。手順は skill `issue` の「判断の依頼にプロンプトで答えてもらう」） | hook | 問いの文が判断の依頼の印とコロン（`判断 #<ID>:` か `Decision #<ID>:`）で始まる質問だけを見ます。文の途中に印が出てくるだけの質問では何も送らず、何も出しません。印の後ろに括弧の注記か ID の並びを挟んでからコロンを置いた質問は、印の ID ごとに送ってサーバに問いの形で拒ませ、記録しなかったことと正しい書き出しを 1 行ずつ文脈に入れます。利用者が選んだ label を問いの文と複数選択かどうかと合わせて経路 prompt の回答としてサーバに送り、記録できたかを 1 行で文脈に入れます。印の無い質問では何も送りません。loop の kit の有無に関わらず配線するので、loop を入れていないプロジェクトでもプロンプトで答えられます。配線の無い作業場所では、`looptrack decision ask` が質問のツールの代わりに Web の受信箱を案内します | 印で依頼を決めるのでプロジェクトに依らない。送り先のサーバとプロジェクトは CLI の設定です。依頼を出したセッション・回答者本人・依頼から作った書き出しの問い・単一の選択・選択肢と同じ文字列がそろわないとサーバが拒み、拒まれたときは Web の受信箱へ案内します。問いの形で拒まれたときだけは、返された書き出しで尋ね直すよう案内します | `internal/client/hook/core`・`internal/client/kitinit` | ②（承認の画面を探させずに、作業中のプロンプトで判断の依頼に答える） |
| 判断の依頼の問いを見せる前の照合（`looptrack hook pre-ask-decision-check`。PreToolUse `AskUserQuestion`・**Claude Code だけ**） | hook | 答えの記録と同じ規則で選んだ問い（先頭の印と書き出しの崩れ）を、利用者に見せる前にサーバの `prompt-check` で照合します。問いの形・選択肢の label・複数選択・閉じた依頼のどれかで答えを記録できないと返れば、正しい書き出しを理由にして `deny` で止めます。照合では何も記録しません。サーバに届かない・経路の無い古いサーバ・別のセッションの依頼のように判定できないときは止めません | 判定はサーバの経路 prompt の回答と同じ関数が行うので、答えた後の拒否と食い違いません | `internal/client/hook/core`・`internal/client/kitinit` | ②（ずれた問いに利用者が答えてから拒まれ、同じ依頼に 2 回答えるのを防ぐ） |
| `core/skills/issue/SKILL.md` | skill | 起票 → 進める → 閉じる → 次を選ぶ の手順と禁止事項 | どのプロジェクトも同じ CLI・同じ規則を使う。固有の運用（ラベル規約・文書 ID 体系など）は書かず、`looptrack issue guide` が返すプロジェクトの運用文書へ送る | — | ①②③（人の判断待ち・外からの反応の手順を含む） |
| `core/skills/token-report/SKILL.md` | skill | トークン消費のレポート（PDF）を作って渡す手順 | 集計はサーバが持つ。skill は依頼の仕方だけを書く | — | ①（計測） |
| CLAUDE.md / AGENTS.md の案内節 | 文書 | サーバの URL・CLI の呼び方・guide の読み方 | 書く内容はサーバの設定から決まる | `internal/client/kitinit` | — |

MCP の着手を会話に結ぶ（トークン計測の副次の効果）: 接続設定がセッション ID を送れないと、MCP から着手したイシューは
CLI から「別の経路（CLI / MCP）で着手されています。同じセッションかは判定できません」と見えてしまいます。ここでトークン計測の hook が
同じツール呼び出しのスナップショットを送ると、サーバはその着手を会話のセッション ID に結びます。すると CLI から「自分の着手」か
「別のセッションが着手しています」かを見分けられます（仕組みは [docs/server/DESIGN.md](../docs/server/DESIGN.md) の §6「MCP の操作を会話に結ぶ」）。
**効くのは Claude Code に限ります**。ツール呼び出しの ID を MCP の要求に入れるのが、Claude Code だけだからです。それと、トークン計測の hook に依存します
（入れていなければ結ばれず、注記は従来どおり）。

MCP から呼んだ側の「自分」を見分ける（合鍵）: 上の結びでは、MCP から呼んだ側のセッションまでは分かりません。
そこで合鍵の hook の出番です。呼び出しの直前に会話のセッション ID を届け、サーバは `_meta` のツール呼び出しの ID でそれを引きます。これで MCP の `next`・一覧が
自分の会話の着手と、同じ利用者の別の会話の着手（同じ MCP の接続でも）を見分けます（仕組みは DESIGN の §6「セッションの見分け方」）。

限界もあります。効くのは Claude Code だけです。`claudecode/toolUseId` は公開の仕様ではありません。サーバはメモリにしか持たないので、再起動をまたいだものと
複数台の別の台に届いたものは引けません。従来どおり（接続 ID か空）に戻ります。MCP の呼び出しごとに REST が 1 往復増えます。

## loop — 利用者が選んで配るもの

| 何を配るか | 種類 | 何をする | なぜ汎用か | 調整 | 効くループ |
| -- | -- | -- | -- | -- | -- |
| `rules/output-discipline.md` + `hooks/session-start-rules` + `hooks/user-prompt-rules` + `hooks/stop-tool-markup-guard` | rules・SessionStart・UserPromptSubmit・Stop | ツール呼び出しの書式規律（冒頭に単独・malformed なら即再送）を毎セッション / 毎ターン注入し、素の markup が残った返答を差し戻す | 書式ミスは harness の性質で起きる。プロジェクトの中身とは無関係 | 注入するのは rules の印を付けた節だけなので、文面はファイルを直せば変わる | ① |
| `rules/working-discipline.md`（注入は上の 2 本） | rules | 応答・事実認定・検証・並行セッション・サブエージェントの共通規律を毎セッション注入 | 「緑を鵜呑みにしない」「確かめてから断定する」は、どのスタックでも同じ失敗を防ぐ | 文書成果物向けなど一部は「任意節」に分けてあり、注入するかを選べる | ① |
| `hooks/user-prompt-task-mode` + `hooks/pre-edit-task-mode-guard` | UserPromptSubmit・PreToolUse（`Edit\|Write\|NotebookEdit`） | 「確認して」は調査報告と計画で止め（investigate）、編集を deny する。「実装して」で解除（execute） | 「確認」と言われて編集を始める失敗は、どのプロジェクトでも起きる | 語の追加は `LOOPTRACK_LOOP_TASK_MODE_EXEC_RE` / `_INVEST_RE`、実行モードの文言は `_EXEC_NOTE`、例外ディレクトリは `_ALLOW_DIRS` | ②（「確認して」で止めて人の判断を待つ） |
| `hooks/post-work-complete-handoff-mark` + `hooks/stop-handoff-freshness` + `hooks/session-start-memories` + `skills/session-handoff/SKILL.md` | PostToolUse（`Bash\|mcp__.*`）・Stop・SessionStart・skill | 作業完了イベント（`git commit`・`looptrack issue close`・状態を Done / Canceled に変更）を積み、引き継ぎ記憶が更新されるまで Stop を差し戻す。ファイル版の記憶は冒頭に注入する。作業区切りではタイムラインへコミットを送り（切り離した子で `looptrack timeline commit`）、未読を入れて近況を促す。区切りの時点の番号までの読み残しか未了解の待機と依頼が残れば Stop で差し戻す（Codex は知らせだけ） | 「セッション終了時にだけ引き継ぎを書く」設計は、終了できないときに必ず失われる。これはどのプロジェクトも同じ | 鮮度判定のバックエンドは `LOOPTRACK_LOOP_HANDOFF_BACKEND`: `file`（既定）/ `auto-memory` / `command`（`_CHECK_CMD` が 0 / 1 / 他で答える。1 のときは標準出力を、マスクして 5 行・400 字で切り、理由として差し戻しの文に添える）/ `issue`（着手中のイシューのセッション要約。サーバに届かなければ注意だけで通す）/ `server`（サーバのプロジェクト記憶。冒頭の注入もサーバから読む。別の端末・別の利用者へ届く。サーバに届かなければ注意だけで通す。手元の記憶は `looptrack memory import` で取り込む。届かない間の `handoff append / compact` は looptrack の置き場へ退避し、次の SessionStart・Stop か次の書き込みで送る。`handoff spool --drop` の消去は取り消せない） | ① |
| `rules/iteration-discipline.md` + `hooks/session-start-iteration` + `skills/iterate/SKILL.md` + `looptrack gates` | rules・SessionStart・skill・コマンド | 1 イテレーション = 1 実装イシュー。見つけた問題は必ず起票し、bug を抱えたまま新しい実装を積み上げない。未解決の bug をセッション冒頭に出し、ゲート（build → lint → test）を fail-fast で回す | 「実装 → 検証 → クローズ → 次へ」の自走に必要な規律で、スタックに依らない | ゲートの段は `LOOPTRACK_LOOP_GATES_STAGES`（既定 `build lint test`）、ディレクトリは `_GATES_DIR` / `-C`。実コマンドはプロジェクト側の Makefile が持つ | ① |
| `hooks/session-scope-guard` | UserPromptSubmit | 直近の応答のコンテキストが警告の閾値を超えたら知らせる（区切りで引き継ぎを書いてセッションを分けることを勧めるだけで、**何も止めない**） | 1 セッションに複数の課題を詰めるとコンテキストが膨らみ、キャッシュ読取が総消費の大半を占める構造は AI 側の性質で、プロジェクトに依らない。勧めるだけで、セッションを 1 つの課題に束縛はしない。**束縛は並行作業を妨げる**（`rules/working-discipline.md` は並行セッションとサブエージェントへの委譲を前提にしていて、取りまとめ役のセッションは多数の課題にまたがる）ので、その部分は削除した | 閾値は `_WARN`（既定 25 万） | ① |
| `hooks/pre-tool-scope-guard` | PreToolUse（`Edit\|Write\|NotebookEdit\|Bash\|mcp__.*`） | 別の git リポジトリへの変更と、別プロジェクトのイシューの変更を、`permissionDecision: ask` で利用者に確認する。読むだけ・`git pull`・同じリポジトリの worktree・git でない場所は通す。着手中のイシューの本文に「## 変更範囲」節があれば、範囲の外のファイルへの Edit・Write も `ask` にする（Bash での書き込みは見ない）。プロジェクト別ルール `gates.enforce` が承認の段を求める着手中のイシュー（summary の `gate_pending`）があれば、承認が付くまで Edit・Write を `deny` で止める。同じ hook で書き込みの前にタイムラインを 1 分に 1 回まで確かめ、新しく届いた依頼と未了解の待機だけを出す（止めない） | 作業ツリーの取り合い・全プロジェクトに効くファイルの変更・トークンの計上先の取り違えは、どのプロジェクトでも起きる | 例外は `LOOPTRACK_LOOP_SCOPE_ALLOW_REPOS`（空白区切りの絶対パス）。deny でなく ask（利用者が頼んだ横断の作業は人の判断で通す）。入れ子のシェルと `eval` で包んだ変更（`bash -c 'cd <別> && touch a'`・`sudo sh -c '…'`・`nohup bash -c '…' &`・`setsid sh -c '…'`・`eval "…"`）も、秘密のガードと同じ処理で 1 段ほどいて素の形と同じに確認する（ask なので位置を問わない）。包んだ形でも読むだけなら通す。2 段以上の入れ子・コマンド置換は素通りする | ① |
| `rules/secrets-discipline.md` + `hooks/pre-tool-secrets-guard` | rules・PreToolUse（`Edit\|Write\|NotebookEdit\|Read\|Bash`） | 資格情報の中身を読む・出力に出す・版管理に入れる操作を `permissionDecision: ask` で確認する（キーチェーンの読み出し、`.env`・`credentials.json`・鍵を `cat`／`jq`／`git add` する、Read / Write の対象がそれら）。雛形（`.env.example`）と公開鍵（`.pub`）は通す | AI に実機の確認を任せると、認証情報の在りかを調べる過程で中身が出力に残る。出力は取り消せない。どの製品も秘密を持ち、名前の付け方も共通している | 例外は `LOOPTRACK_LOOP_SECRETS_ALLOW`（空白区切り。パスの一部に当たれば通す）。deny でなく ask（秘密のファイルを直す正当な作業はある）。名前と実行される語で見分けるので**「うっかり」を捕まえるだけ**で、捕まえない形（コマンド置換の中身・エスケープした引用符で挟む形など）は `secrets-discipline.md` の「捕まえないもの」 | ① |
| `hooks/pre-tool-git-guard`（rules は `working-discipline.md` の並行セッションの節） | PreToolUse（`Bash`） | 巻き込み（`git add -A` / `git add .` / `git commit -a`）は `ask`。取り返しのつかないもの（`git push --force`、`+` で始まる refspec（`git push origin +main`・`+HEAD:main`）、`git reset --hard`、`git clean -f…`、`git switch --discard-changes`、パス指定の `git checkout` / `git restore`、作業ツリー外を指す `-C` / `--work-tree` / `--git-dir` の書き込み）は `deny`。`git add <パス>`・`git add -u`・`--force-with-lease`・ブランチ切替・読み取り専用の操作は通す。プロジェクト別ルール `irreversible` に登録した型に当たるコマンドも、型ごとに `deny`（既定）か `ask` にする（型は SessionStart の summary が手元に置いた写しから読む。写しが無ければ通す） | 「触ったパスだけを stage する」は rules にも各プロジェクトの文書にも書かれているのに破られる。作業ツリーを共有するのはどのプロジェクトでも起きる（worktree・複数のセッション・人と AI の同居） | 例外は `LOOPTRACK_LOOP_GIT_GUARD_ALLOW`（空白区切り。コマンドの文字列に含まれれば通す）。外すのは git の判定だけで、登録した型の判定は `LOOPTRACK_LOOP_IRREVERSIBLE_ALLOW` で外す。取り返しのつくものは ask、つかないものは deny（bypass permissions モードでは `ask` が素通りすると実測で判明したため）。入れ子のシェル（`bash -c 'git reset --hard'`・`eval "git push --force"`）と前置の語（`sudo git push --force`・`env git clean -fd`）は、コマンドの位置にあるときだけ 1 段ほどいて判定する（`echo bash -c '…'`・`ssh host bash -c '…'` のような引数の位置は通す）。リダイレクト（`2>&1`・`>/dev/null`・`&>/dev/null`）は記述子と行き先を語から外して判定する（`git checkout main 2>&1` は通り、`git checkout -- <パス> 2>&1` は `deny`）。**それでも「うっかり」を捕まえるだけ**で、次は素通りする（実測）: コマンド置換（`echo "$(git reset --hard)"`）・行継続（`git push \` + 改行 + `--force`）・引用符で囲まない `\` 区切りの Windows のパス（`C:\tools\git.exe push --force`）・一覧に無いラッパ（`caffeinate bash -c 'git reset --hard'`）・2 段の入れ子。一覧は `working-discipline.md` の「git ガードが止めるもの・止めないもの」。`C:/tools/git.exe`・`/usr/bin/git` は判定する | ① |
| `hooks/session-start-worktrees` + `looptrack worktree` | SessionStart・コマンド | 作業ツリー（worktree）の残骸をセッションの冒頭に知らせる。片付けられるもの・中身が失われかけているもの（日をまたいだ未コミット）があるときだけ出し、無ければ黙る。**何も消さない**（消すのは `looptrack worktree prune --yes` を打ったときだけ）。消せるものがあるときは、最初の返答で消すかどうかを利用者に聞くよう AI に頼む（Claude Code では AskUserQuestion を名指しする） | 課題ごとに worktree を切る運用だと取り込み済みのものが溜まる。道具があっても打つきっかけが無ければ同じことが起きる。git の性質だけを見るのでプロジェクトに依らない | 切るときは `LOOPTRACK_LOOP_WORKTREE_NOTICE=0`。「使っているかもしれない」とみなす長さは `LOOPTRACK_LOOP_WORKTREE_MIN_AGE`（既定 30m）。本体の作業ツリーは対象外 | ① |
| `hooks/pre-compact-instructions` + `hooks/session-start-compact` | PreCompact・SessionStart（`compact`） | コンパクションの前に、要約へ着手中のイシューの ID・決めたこと・捨てた案を残すよう指示する（標準出力がそのまま要約への指示になる）。コンパクションの後は、このセッションが着手中のイシューの題と受け入れ条件を入れ直す。引き継ぎの新しい節は、同じ SessionStart の `session-start-memories` がこれまでどおり入れる。どちらもコンパクションは止めない。サーバに届かないときは、ID を除いた指示と確かめ方の案内だけを出す | 長いセッションのコンパクションで、決めた命名や捨てた案が要約から落ちる。引き継ぎの更新を求める Stop はターンの終わりにしか働かず、ターンの途中のコンパクションには間に合わない。Claude Code のイベントだけを使うのでプロジェクトに依らない | `source` が `compact` でない SessionStart では何も出さない。切るときは manifest の該当の 2 行を外す。受け入れ条件の節は本文の見出しに「受け入れ条件」（英語は Acceptance）を含むもの。無ければ本文の先頭 600 字を入れる | ① |
| `hooks/session-start-remote-sync` | SessionStart | セッションの開始時に fetch し、いま居るブランチが上流より遅れている・乖離している・push していないコミットを持つときだけ 1 行知らせる（上流が無いブランチは `origin/main` と比べ、上流が手元のブランチなら比べない。同期しているときは**何も出さない**し、**何も止めない**） | 別の端末・利用者の push は手元の参照に現れないので、遅れたまま書き込みを始める危険はプロジェクトに依らない。毎ターンの `user-prompt-stale-base` は fetch を打たず遅れの下限しか言えないので、書き込みの前に 1 回だけネットワークを待つ | 間隔は `LOOPTRACK_LOOP_REMOTE_SYNC_INTERVAL`（既定 `10m`）で、印はリポジトリのリモートごとに 1 つなので作業ツリーをまたいで fetch を重ねない。1 回の待ちは `_REMOTE_SYNC_FETCH_TIMEOUT`（既定 `5s`）、切るときは `_REMOTE_SYNC_NOTICE=0`。上流が無いときの基準は `_STALE_BASE_REF` で変わり、fetch するのは上流のリモート（無ければ `origin`）だけ。fetch の失敗・時間切れの後は次の間隔まで**何も出さない**ので、何も出ないこと＝同期していること、ではない | ① |
| `hooks/session-start-messages` + `hooks/user-prompt-messages` | SessionStart・UserPromptSubmit | 自分宛ての未読の連絡（`looptrack message`）を文脈に入れ、既読の印を付ける。1 回に 10 件・1 件 500 文字まで。本文は引用として入れる。同じ hook でタイムラインの未読と未了解も入れる。新しいセッションには「いま」と直近 20 行、続きのセッションと作業開始には前の位置からの未読を 20 行まで出し、残りは次の場面で出す。読んだ位置は文を作り終えた後に送る。サーバに届かなければ連絡は**何も出さず**、タイムラインは最後に確かめた時刻を 10 分に 1 回まで知らせる。**何も止めない**。サブエージェントには届かない | 別の端末や別の利用者のセッションへの知らせは、会話の外では届かない。これはどのプロジェクトも同じ | `LOOPTRACK_LOOP_MESSAGES=0` で連絡とタイムラインの両方を切る | ① |
| `hooks/user-prompt-stale-base` | UserPromptSubmit | いま居る作業ツリーの枝分かれの基点が古いまま長く走っていることを毎ターン知らせる（基準 `origin/main` からの分岐点の経過時間が閾値を超えている間だけ 1 行。作業ツリー名・基点の SHA・遅れのコミット数を出す。閾値内なら**何も出さない**し、**何も止めない**） | 長く走ったセッションが古い基点のまま判断を続ける失敗は AI の走らせ方の性質で、プロジェクトに依らない。SessionStart の 1 回では走り出しにしか出ず（そのときの基点はいつでも新しい）、`git merge` の直前では判断がもう終わっている。判定を**経過時間だけ**にしてあるのは、遅れのコミット数がプロジェクトの速度で意味を変えるため（半日で 200 コミット進むリポジトリもあれば、200 コミットが数か月分のリポジトリもある） | 閾値は `LOOPTRACK_LOOP_STALE_BASE_MAX_AGE`（既定 `4h`）、基準は `_STALE_BASE_REF`（既定は `origin/main` → `origin/master`）、切るときは `_STALE_BASE_NOTICE=0`。**hook の中で `git fetch` は打たない**（利用者の入力ごとにネットワークの待ちを乗せないため）。その代償として、誰も fetch していない間は `origin/main` 自体が古く、遅れを実際より小さく見積もる＝**何も出ないこと＝基点が新しいこと、ではない** | ① |
| `hooks/stop-runaway-background-process` + `hooks/subagent-stop-runaway-background-process` + `rules/background-process.md` | Stop・SubagentStop・rules | セッションが起こした終わらない子プロセス（長時間のポーリング等）を検知して差し戻す。**上限の無い待ちループの形**（`until` / `while` + `sleep` で上限の式が無い）のシェルだけは短い閾値（既定 10 分）で見る。子が終わった直後にも見る（SubagentStop） | 背景プロセスの放置はコーディング AI 共通の失敗 | 許可する正規表現は `LOOPTRACK_LOOP_RUNAWAY_ALLOW`（既定は MCP・docker・エディタ・dev サーバ・`--watch`）。閾値は `_THRESHOLD_MIN`（既定 30 分）、形別の閾値は `_LOOP_THRESHOLD_MIN`（既定 10 分） | ① |
| `hooks/pre-tool-wait-loop-guard`（rules は `background-process.md`） | PreToolUse（`Bash`） | 上限の無い待ちループ（`until` / `while` のループ本体に `sleep` があり、上限の式が無い）を**起動前に** `deny` で止める。`break`・`timeout`・`seq`・`SECONDS`・`date +%s`・数の比較・`--max` 等があれば通す。上限のある待ちで、待つ先の**親ディレクトリ**が無いときは止めずに注意する | Stop の検知は経過時間でしか見られず、閾値より前に作られたものは原理的に見えない（実測で 1 日に作られた 3 本は、いずれも閾値の前に人が `ps` で見つけた）。形は起動前に分かる | 例外は `LOOPTRACK_LOOP_WAITLOOP_ALLOW`（空白区切り。コマンドの文字列に含まれれば通す）。`ask` ではなく `deny`（bypass permissions では `ask` が素通りする）で、そのかわり**文面に上限つきへの書き直し方**を必ず入れる。前置の語や `eval` で包んだ待ちループ（`sudo sh -c '…'`・`nohup bash -c '…' &`・`setsid sh -c '…'`・`eval "while true; …"`）も止める（前置の語は秘密のガードと同じ一覧）。入れ子のシェルは git ガード・秘密のガードと同じ処理でほどく（コマンドの位置だけ。`sudo -u deploy sh -c '…'`・`/bin/bash -c '…'` も止める）。**それでも「うっかり」を捕まえるだけ**で、一覧に無い前置の語（`caffeinate bash -c '…'`）と引数の位置（`ssh host bash -c '…'`・`docker run img bash -c '…'`）は素通りする（残るのは Stop の経過時間による検知） | ① |
| `hooks/pre-tool-subagent-bound`（rules は `background-process.md`） | PreToolUse（`Task`\|`Agent`） | サブエージェントの起動の指示文に、サブエージェントへの共通の注意（背景で待つループの上限・scratchpad は親と全サブエージェントで共有されるので計測用のファイルを衝突しない名前にすること・指示文に出てくる識別子を使う前に実物と照合すること）を**そのまま追記する**（`updatedInput`）。**止めない**（追記だけ）。既に固定の印 `[looptrack:background-bound]` が入っていれば足さない。追記したことは `systemMessage` で利用者にも見せる | rules は親セッションにしか注入されないので、親が毎回書き写さないと子へ降りない。降りないまま同じ違反が繰り返し作られるのは、どのプロジェクトでも起きる | **ツールの入力を書き換えられると実物で確かめた AI（Claude Code）にだけ配線する**。Codex・Copilot に `updatedInput` 相当があるかは未確認なので、そこでは何も起きない（下の「Codex での対応」「Copilot での対応」） | ① |
| `hooks/pre-tool-subagent-model`（rules は `working-discipline.md` の「サブエージェント」節） | PreToolUse（`Task`\|`Agent`） | サブエージェントの起動で `model` が未指定なら `deny` で止め、理由に難しさに応じたモデルの選び方（haiku / sonnet / opus の 3 段）を示す。`model` を付けて呼び直せば通る。`subagent_type` が `fork`（モデルは親を継ぐ）・定義ファイル（作業ディレクトリの `.claude/agents/<名>.md` か、設定のディレクトリ（`CLAUDE_CONFIG_DIR`、無ければ `~/.claude`）の `agents/<名>.md`）の frontmatter に `model:` がある型は確認の対象外 | 規律（working-discipline.md）は「難しさに応じてモデルを切り替える」と求めているが、文章だけでは守られない（実例: 要約だけの調査が model 未指定のまま親と同じ重いモデルで走った） | 例外は `LOOPTRACK_LOOP_SUBAGENT_MODEL_ALLOW`（空白区切りの `subagent_type` 名。`*` で全部）。`ask` でなく `deny`（bypass permissions では `ask` が素通りする）。見るのはツールの入力・環境変数・ローカルの定義ファイルだけで、サーバへは出ない（プロジェクトの設定・サーバ接続が無いディレクトリでも同じに動く） | ① |

## 対象外（配らない）

汎用かどうかの物差しは 1 つです。**そのプロジェクトを知らなくても同じ判断ができるか**です。次のものは配りません。

| 対象 | 理由 |
| -- | -- |
| 特定の DB・スキーマ・納品物の規約に依存するガード | プロジェクトごとに正解が違う。プロジェクト別ルールか、そのプロジェクトの hook に置く |
| 特定の外部サービス（別のイシュートラッカー・ブラウザ自動化・決済など）に依存するもの | そのサービスを使わないプロジェクトでは無意味か有害 |
| 特定のフレームワーク・言語のテストやデプロイの手順 | 原則（偽緑を信用しない・skip でなく fail・内部用語を外に出さない）だけを `iteration-discipline.md`・`working-discipline.md` に一般化して入れてある |
| 特定のブランチ名・環境名・リリース手順を前提にするもの | 名前を設定で外に出せるなら loop に入れる余地があるが、前提ごと持ち込まない |

## 配置（このディレクトリ）

```
kit/
  README.md                 ← この文書の英語版
  README.ja.md              ← この文書（何を配るかの正本）
  embed.go                  ← kit/ を looptrack に埋め込む（サーバが GET /api/v1/dist で配る）
  core/
    skills/issue/SKILL.md          ← skill issue（init が .claude/skills/issue/SKILL.md に置く）
    skills/token-report/SKILL.md   ← skill token-report（同 .claude/skills/token-report/SKILL.md）
  loop/
    rules/*.md              ← output / working / iteration / secrets-discipline・background-process（5 本）
    rules/en/*.md           ← 上の英訳（同じファイル名。訳のあるものだけ）
    skills/iterate/SKILL.md  skills/session-handoff/SKILL.md
    manifest.json           ← hook の配線（イベント・matcher・timeout・順序）と Codex・Copilot での対応
```

- `kit/` を埋め込むのは `kit/embed.go`。go:embed はパッケージより上を指せないので、別のパッケージにしてあります。
  `GET /api/v1/dist` の一覧には `kit/core/…` `kit/loop/…` の名前で SHA-256 つきで出ます。
- hook の本体は Go です（`internal/client/hook/core`・`internal/client/hook/loop`）。kit にファイルはありません。
  出力の形を AI ごとに直すのは `internal/hookio` の仕事。

### 本文の言語（日英 2 言語）

**kit の本文は日本語が元の定義です。いまの場所から動かしません。英語は同じディレクトリの `en/` に、同じファイル名で置きます**
（`loop/rules/background-process.md` ↔ `loop/rules/en/background-process.md`）。

- ルートの `README.md` / `README.ja.md`・この文書（`kit/README.md` / `kit/README.ja.md`）・`docs/guide/` は向きが逆で、
  英語が上位（`ja/` が下）です。しかし、これらは配線には使われていません。
  kit のパスは事情が違います。`manifest.json`・hook の配線・`internal/client/kitinit` が参照しているので、元の定義を動かせば配線が全部動く。
  `internal/i18n` の方針（日本語が元の定義で、英語がそこに追いつく）とも、この形ならそろいます。
- rules も導入時の言語（hook の文面と同じ決め方で、導入する接続先について決まる。順は後に書きます）の 1 本だけを
  `.claude/rules/looptrack-loop/<名前>.md` に置き、`en/` は置きません。Claude Code は `.claude/rules/` の下の md を階層ごと読むので、
  日英の両方を置くと両方が毎セッション文脈に入るからです（英語の 5 本だけで約 10 万字）。hook の注入も置かれている本文を読むので、
  言語を切り替えたら `looptrack issue init` をもう一度実行してください。hook の文面の言語は実行時に、CLI と同じ
  `LOOPTRACK_LANG` → CLI が `LOOPTRACK_API_URL` のサーバから最後に受け取った表示の言語 → `LC_ALL` → `LC_MESSAGES` → `LANG` の順（`hookstate.Lang`）で決まります。以前の init が置いた `en/` は配布物と同じ内容なら
  次の init で片付きます。Codex・Copilot の `AGENTS.md` も導入時の言語で写します。
- skill は導入時の言語の 1 本だけを置きます。AI のハーネスは skill を `.claude/skills/<名前>/SKILL.md` という
  固定のパスで読むだけで、実行時に言語を選ぶ仕組みがありません。`en/SKILL.md` を横に並べても読まれずに終わります。だから init が
  導入時の言語（rules と同じ決め方）で本文を選び、その 1 本を `SKILL.md` として置く（`description` も導入時の言語になります）。
  以前の init が置いた `en/SKILL.md` は次の init で片付けます（手で変えたものは残す）。
  skill の言語を変えたいなら、`looptrack issue init` をやり直してください（`AGENTS.md` の例外と同じ）。
- 構成の一致（見出しの階層の並び・コードブロックの数・表の数・注入の印・相対リンク）を確かめるのは、
  `go test ./internal/docscheck/` の `TestKitStructure`。訳が無いファイルは落とさずに訳した分だけを見ます。

### core の置き方

| もの | 置き場（Claude Code） |
| -- | -- |
| `skills/issue/SKILL.md`・`skills/issue/en/SKILL.md` | `.claude/skills/issue/SKILL.md`。**置かれるのは導入時の言語の 1 本だけ**（英語なら `en/SKILL.md` の本文を `SKILL.md` として置く。`en/SKILL.md` は置かない）。init の印が kit の SKILL.md 自体に入っている。印の無い手で置いたものは変えない |
| `skills/token-report/SKILL.md` | `.claude/skills/token-report/SKILL.md`（同上） |

- core の hook（summary・鮮度ガード・トークン計測・MCP の呼び出しの合鍵・判断の依頼の答えの記録）は、`looptrack hook <名前>` で配線。
- **導入先にスクリプトは 1 つも置きません。** 本文に出てくる CLI の呼び方も置くときに必ず `looptrack issue` へ書き換えます
  （`internal/client/kitinit` の cliText）。
- サーバが古くて一覧に `kit/core/…` が無いときは？ skill は置かずに「配布物に kit が無い」と知らせます。

### loop の置き方

**配線の元の定義は `kit/loop/manifest.json` です。** init がこれを読んで `settings.json` / `.codex/hooks.json` /
`.github/hooks/looptrack.json` / `AGENTS.md` を書きます。

```json
{"version": 1, "layer": "loop",
 "entries": [
   {"name": "hooks/session-start-rules", "kind": "hook", "runner": "looptrack", "event": "SessionStart", "matcher": null,
    "timeout": 5, "order": 10, "codex": {"event": "SessionStart", "matcher": null}, "copilot": {"event": "SessionStart", "matcher": null}},
   {"name": "hooks/stop-handoff-freshness", "kind": "hook", …, "event": "Stop", "codex": {"event": "Stop", "matcher": null, "block": false}, …},
   {"name": "rules/output-discipline.md", "kind": "rules", "codex": null, "copilot": null},
   {"name": "skills/iterate/SKILL.md", "kind": "skill", "codex": {"agents_md": "description"}, "copilot": {"agents_md": "description"}}, …]}
```

- `name` は `kit/loop/` からの相対パス。rules・skill は kit/loop のファイルと 1 対 1 です（manifest.json 自身と `en/` の訳を除く）。
  hook は `hooks/<名前>` の形で、ファイルは持ちません（`looptrack hook <名前>` の名前で、Go の登録表と 1 対 1）。
  これを確かめるのが `internal/client/hook/loop` の `TestManifest`。
- `kind`: `hook` / `rules` / `skill`。
- `event`・`matcher`（無ければ null）・`timeout`（秒）・`order` を持つのは hook だけ。`order` は同じ event の中の順で、
  既存の hook の後ろにこの順で足していきます。`runner: "looptrack"` が示すのは、配線が
  `looptrack hook <名前> --agent <AI>`（PATH に無い端末では絶対パス。Claude Code は `.claude/settings.local.json`）になるということ。
- hook の `codex`: `{event, matcher, block?}` = `.codex/hooks.json` に配線する / null = 配線しない。
  null になっているのは PreToolUse の編集ガード（Codex の編集ツールが PreToolUse で捕まるかを確かめていない）と
  `stop-tool-markup-guard`（書式ミスは Claude に固有）です。Stop の 2 本は `block: false`。配線に `--no-block` が付きます。
  hook はやり直しを求めず、`{"systemMessage": …}`（exit 0）で知らせるだけになります。
- rules / skill の `codex`（`AGENTS.md` の `<!-- looptrack:loop:begin -->` 節に何を入れるか）: null = 入れない /
  rules の `{"agents_md": "sections"}` = その rules の `<!-- looptrack:inject session -->` の節と、全文の置き場
  （`.claude/rules/looptrack-loop/<名前>`）への 1 行 / skill の `{"agents_md": "description"}` =
  frontmatter の description の 1 行と手順のパス。`output-discipline.md` は Claude の書式に固有なので、null。
- hook の `copilot`: `{event, matcher, block?}` = `.github/hooks/looptrack.json` に配線する / null = 配線しない
  （理由は下の「Copilot での対応」）。rules / skill の `copilot` の読み方は `codex` と同じ。
  全項目に `codex` と `copilot` の列を置きます（null でもかまわない）。
- 注入の印では AI も指定できます。たとえば `<!-- looptrack:inject session claude-code -->` ならその AI のときだけ入る。Claude Code と Copilot は `.claude/rules/` の下の rules を起動時に読むので、session-start-rules はそこから読んだファイルの節をこの 2 つには入れません（frontmatter に `paths:` のあるファイル・Copilot では `applyTo:` のあるファイルも・kit に埋め込んだ rules・外を指す `LOOPTRACK_LOOP_RULES_DIR`・`--agent` の無い配線では入れます）。rules を読まない Codex には入れます。毎ターンの要点はどの AI にも入れます。

| kind | 置き場（実体のファイル。symlink は使わない＝Windows 対応） |
| -- | -- |
| hook | 置かない（`looptrack hook <名前>` を配線する） |
| rules | `.claude/rules/looptrack-loop/`。session-start-rules / user-prompt-rules はここを読む（`LOOPTRACK_LOOP_RULES_DIR` で変更可） |
| skill | `.claude/skills/iterate/`・`.claude/skills/session-handoff/`（SKILL.md に init の印が入っている） |

hook の約束: プロジェクトのルートは `CLAUDE_PROJECT_DIR` → `git rev-parse --show-toplevel` → `pwd` の順で決めます。
状態ファイル（`task-mode.d/`・`handoff-pending.d/`・`session-scope/`）の置き場は `<ルート>/.claude/` です
（`LOOPTRACK_LOOP_STATE_DIR` で変更可。`CLAUDE_PROJECT_DIR` が無く `CODEX_THREAD_ID` があれば `.codex/`）。
判定できなければ通します（fail-open）。
Claude Code 以外から `.claude/settings.json` の配線で起動されたら、何もしません（`hookio.ForeignHost`）。
プロジェクトごとの調整はどれも `LOOPTRACK_LOOP_*` の環境変数（settings.json の `env`）で済ませます。

| 環境変数 | 使う hook | 既定 |
| -- | -- | -- |
| `LOOPTRACK_LOOP_STATE_DIR` | task-mode 2 本・handoff 2 本・scope | `<ルート>/.claude` |
| `LOOPTRACK_LOOP_RULES_DIR` / `LOOPTRACK_LOOP_AGENT` | session-start-rules / user-prompt-rules | `.claude/rules/looptrack-loop` / 配線の `--agent` |
| `LOOPTRACK_LOOP_TASK_MODE_EXEC_RE` / `_INVEST_RE` / `_EXEC_NOTE` / `_ALLOW_DIRS` | task-mode 2 本 | なし。`_EXEC_RE` と `_INVEST_RE` は Go の正規表現（RE2）で、先読み・後読み（`(?!…)` など）は使えない。読めないものは無視して既定の語だけで動き、変数名と誤りを systemMessage で知らせる |
| `LOOPTRACK_LOOP_HANDOFF_BACKEND` / `_FILE` / `_MEMORY_DIR` / `_CHECK_CMD` | handoff 2 本・memories | `file` / `.claude/memories/handoff.md` |
| `LOOPTRACK_LOOP_HANDOFF_WRITER` | handoff 2 本 | `session`（本文に印があればその書き手で判定。印が無いファイルと `mtime` は更新時刻だけで判定） |
| `LOOPTRACK_LOOP_MEMORIES_DIR` / `_MAX_CHARS` | memories | `.claude/memories` / `6000`（0 以下なら全文を注入） |
| `LOOPTRACK_LOOP_GATES_DIR` / `_STAGES` | gates・iteration | `.` / `build lint test` |
| `LOOPTRACK_LOOP_ISSUE_CLI` | iteration | 実行中の `looptrack`（`looptrack issue`） |
| `LOOPTRACK_LOOP_SCOPE_WARN` | scope | 250000 |
| `LOOPTRACK_LOOP_RUNAWAY_ALLOW` / `_THRESHOLD_MIN` / `_LOOP_THRESHOLD_MIN` | runaway | なし・30・10。`_ALLOW` は Go の正規表現（RE2）で、先読み・後読み（`(?!…)` など）は使えない。読めないものは無視して既定の許可だけで動き、変数名と誤りを systemMessage で知らせる |
| `LOOPTRACK_LOOP_WAITLOOP_ALLOW` | wait-loop-guard | なし |
| `LOOPTRACK_LOOP_GIT_GUARD_ALLOW` / `LOOPTRACK_LOOP_IRREVERSIBLE_ALLOW` | git-guard | なし。どちらも空白区切りで、語がコマンドの文字列に含まれれば外す。前者は git の判定だけを、後者はプロジェクト別ルール `irreversible` の型の判定だけを外す |
| `LOOPTRACK_LOOP_HOOK_LOG` | すべて（core の hook も） | `deny`・`ask`・`block`・`error`・`timeout`・`panic` の判定だけを 1 回 1 行の JSONL で `<状態の置き場>/.looptrack-freshness/hook-log.jsonl` に追記する（記録は手元だけ）。`1` なら `pass`・`update`・`context`・`system` を含むすべての判定を記録し、`0` なら何も記録しない（ファイルも作らない）。ほかの値は未設定と同じ。項目は `ts`・`hook`・`event`・`decision`（`deny`・`block`・`ask`・`update`・`context`・`system`・`pass`・`error`・`timeout`・`panic`）・`session`・`subagent`・`kind`（理由の種類の語。例 `git-guard: reset_hard`・`secrets: show .env`）の 7 欄だけで、コマンド・プロンプト・理由の文面・パスは残さない。`error` には、hook が内部の失敗（ファイルを読めない・git やサーバに届かない・時間切れ）で何もせずに通した回も入り、`kind` に失敗の種類の語（例 `remote-sync: fetch_failed`）が入る。出力と終了コードは変えず、サーバや git の設定が無いことは失敗に数えない。別の経路で知らせる失敗（タイムラインの「届かない」の知らせ・usage と会話記録の送信の退避・compact と iteration の読み直しの案内）は `error` にしない。サーバの失敗の数え方は hook ごとに違う。messages と issue-session-bind は接続の失敗と 5xx だけ、summary は要約が空なら 401・未ログイン・404 も、issue-freshness-check は聞けなかった回を 4xx も含めて数える。デスクトップ版はアプリが止まっていると summary が `error` を残す（messages はトークンを持たないので残さない）。`error` と `timeout` の行は `hook-log.jsonl` の隣の `hook-log-errors.jsonl` に分けて書き、届かない状態が長く続いても `deny` と `ask` の行を押し出さない。どちらも 1 MiB を超えたら `.1` へ 1 世代だけ回す。書けなくても判定は変えない。`looptrack issue failures` が手元で hook ごと・判定ごとに数える。Codex の `.codex/.looptrack-freshness/`（と `LOOPTRACK_LOOP_STATE_DIR` で移した先）は導入先の `.gitignore` に入らない |

検証のコマンドは `go test ./internal/client/hook/loop/`（表駆動のテスト）です。
導入の後には自己診断（init の verify）が走ります。配線が manifest どおりか・looptrack が起動できるか・
置いた rules の印の節を session-start-rules が注入するか（Claude Code と Copilot では注入しないのが正しいので数えません）・入口が looptrack を呼べるかの 4 つを確かめます。
失敗したら？ 書いたものを元に戻して止まります（`--no-verify` で省けます）。

## Codex での対応

| kit の項目 | Codex |
| -- | -- |
| hook（SessionStart・UserPromptSubmit・PreToolUse・PostToolUse・Stop・SessionEnd） | `.codex/hooks.json` に同じイベントで配線する。**Stop のブロックの挙動は実物で未確認**なので、Stop 系（引き継ぎ鮮度・runaway）は「注入のみ」で入れる |
| `pre-tool-subagent-bound`（PreToolUse） | **配線しない**: ツールの入力を書き換える `updatedInput` 相当が Codex にあるかは**未確認**。したがって **Codex ではサブエージェントへの共通の注意は自動では降りない**。親が `background-process.md` の 3 行と識別子の照合の一文を指示文に書き写すこと |
| `pre-compact-instructions`・`session-start-compact`（PreCompact・SessionStart の `compact`） | **配線しない**: Codex には PreCompact・PostCompact と SessionStart の `source: compact` があると文書にある（2026-11-29・文書の後半は要約経由）。ただし PreCompact の出力がコンパクションにどう渡るかは**未確認**なので、manifest の `codex` は `null`。確かめたら配線する |
| `pre-tool-subagent-model`（PreToolUse） | **配線しない**: Codex にサブエージェントを起動するツール（Claude Code の `Task`\|`Agent` に当たるもの）があるかは**未確認**。対象外（manifest の `codex` は `null`）。親が working-discipline.md の「サブエージェント」節（難しさに応じてモデルを切り替える）を守ること |
| `pre-tool-scope-guard`（PreToolUse） | **配線しない**（manifest の `codex` は `null`）。別のリポジトリへの変更の確認も、イシューの変更範囲の確認も Codex では効かない |
| `post-ask-decision-answer`（PostToolUse・core） | **配線しない**（core が Claude Code にだけ配線する）。Claude Code の AskUserQuestion に当たる質問のツールと、その答えを受け取る PostToolUse を Codex では確かめていない。判断の依頼には利用者が Web の受信箱から答える |
| `pre-ask-decision-check`（PreToolUse・core） | **配線しない**（core が Claude Code にだけ配線する）。答えを記録する hook を配線しないので、見せる前の照合も要らない |
| `pre-tool-git-guard`（PreToolUse） | **配線しない**（manifest の `codex` は `null`）。git の判定もプロジェクト別ルール `irreversible` の型も Codex では効かず、コマンドは止まらない。セッションの冒頭にも何も出さない |
| rules | Codex に rules の仕組みは無い → `AGENTS.md` に `<!-- looptrack:loop:begin -->` 〜 `<!-- looptrack:loop:end -->` で節として追記（init が管理。手で直した部分は触らない） |
| skills | 無い → 案内文だけ（`/iterate` の手順は AGENTS.md の節に短く入れる） |
| `task-mode.d` 等の状態ファイル | `.claude/` ではなく `.codex/` 配下に置く（`CODEX_THREAD_ID` をセッション ID に使う） |

## Copilot での対応

対象は GitHub Copilot（VS Code のエージェントモード・Copilot CLI）です。
下の表の「確度」の見方は次のとおりです。文書は公式文書に記載があるもの、ソースは製品のソースで確認したものを指します。実物は Copilot CLI 1.0.86 で実測したものです。VS Code は未確認です。

| 前提 | 確度・出典 |
| -- | -- |
| hook は `.github/hooks/*.json` を VS Code と Copilot CLI の両方が読む（CLI は信頼したフォルダだけ。VS Code は Preview の機能）。形は `{"version": 1, "hooks": {<イベント>: [{"type": "command", "command", "timeoutSec", "matcher"?}]}}`（matcher ごとのグループは無い） | 文書: [Copilot の hooks configuration](https://docs.github.com/en/copilot/reference/hooks-configuration)・[VS Code の hooks](https://code.visualstudio.com/docs/copilot/customization/hooks) |
| イベント名を PascalCase（`SessionStart` `UserPromptSubmit` `PreToolUse` `PostToolUse` `Stop`）で書くと、CLI は「VS Code 互換の形式」になり、入力は snake_case（`session_id`・`hook_event_name`・`tool_name`・`tool_input`・`transcript_path`）。VS Code も同じ形 → kit の hook は入力の読み方を変えずに動く。CLI の PostToolUse の結果は `tool_result`（`text_result_for_llm`）で渡る | 文書: 同上 |
| **出力の形が製品で違う。** Copilot CLI はトップレベル（SessionStart・PostToolUse の `additionalContext`、PreToolUse の `permissionDecision` / `permissionDecisionReason`、Stop の `decision` / `reason`）。VS Code は `hookSpecificOutput` の中（SessionStart の `additionalContext`、PreToolUse の `permissionDecision`、**Stop の `decision` / `reason` も**。PostToolUse の `decision` だけトップレベル）。VS Code の Stop はトップレベルの `decision` を読まない | CLI: 文書（[Copilot の hooks configuration](https://docs.github.com/en/copilot/reference/hooks-configuration)）。VS Code: 文書（[VS Code の hooks reference](https://code.visualstudio.com/docs/agents/reference/hooks-reference)）とソース |
| → kit の hook は `LOOPTRACK_LOOP_AGENT=copilot`（init が前置）のとき、**両方の場所に同じ値を置く**（`additionalContext`・`permissionDecision(Reason)` をトップレベルにも写し、`decision` を `hookSpecificOutput` にも写す）。`looptrack issue summary --hook-json` も両方に置く。Claude Code・Codex の出力は変えない | 実装（テストで確かめる）。実物で両方が読むかは未確認 |
| 終了コード: CLI の SessionStart・PostToolUse・Stop は 0 以外でも続行（fail-open）。**CLI の PreToolUse は 2 で拒否、それ以外の 0 以外も拒否（fail closed）**。VS Code は 2 を「ブロックするエラー」として扱う | 文書: [Copilot の hooks configuration](https://docs.github.com/en/copilot/reference/hooks-configuration) |
| UserPromptSubmit: **CLI はトップレベルの `additionalContext` を `<system_reminder>` として利用者の指示に付ける**（公式文書の記述と違う）。同じイベントの複数の hook の `additionalContext` は最後の 1 つしか渡らないので、init は合成の hook（`looptrack hook user-prompt --parts …`）1 本で配線する | CLI: 実物。VS Code: 文書のみ |
| **VS Code は matcher を無視する**（全ツールで呼ぶ）。ツール名は VS Code 独自（シェルは `run_in_terminal`、編集は `create_file`・`replace_string_in_file` 等、入力は camelCase の `filePath`）。CLI の matcher は `toolName` に `^(?:…)$` で当て、**MCP のツールは `<サーバ>-<ツール>`**（`mcp__.*` に合わない） | 文書: 同上。VS Code の MCP のツール名は推論 |
| → hook は matcher に頼らず、**中でツール名を見て絞る**: `post-work-complete-handoff-mark` はシェル（`Bash`・`bash`・`run_in_terminal`）と MCP の `set_status`（3 通りの綴り）だけを見る。トークン計測の hook（`--client copilot`）も中で MCP のツール名を見る | 実装（テストで確かめる） |
| **Windows**: CLI は `powershell` のフィールド（PowerShell 7 以上）、VS Code は `windows` のフィールド（Windows PowerShell 5.1）で実行する。init は `powershell` / `windows` にも `command` と同じ `looptrack hook …` を置く（環境変数の前置は PowerShell の形。looptrack は Windows でも動く） | CLI: 文書。VS Code の 5.1: ソース。Windows での実物は未確認 |
| VS Code に SessionEnd は無い。Copilot CLI はシェルに `COPILOT_AGENT_SESSION_ID` を渡し、VS Code のエージェント用ターミナルには `AI_AGENT=github_copilot_vscode_agent` / `COPILOT_AGENT=1` が付く | 文書・ソース |

init が `.github/hooks/looptrack.json` に書く 1 件は
`{"type": "command", "command": <bash>, "bash": <bash>, "powershell": <Windows 用>, "windows": <Windows 用>, "timeoutSec": …}` の形をとります。
`command` と `bash` の中身は同じです。VS Code は `command` を使い、CLI はどちらでも同じものを実行します。

| kit の項目 | Copilot |
| -- | -- |
| SessionStart の 6 本（rules・memories・messages・iteration・worktrees・remote-sync） | 配線（`SessionStart`）。状態の置き場は `<ルート>/.claude/`（セッションごとのファイルは `session_id` で分かれる）。**CLI は同じイベントの複数の hook の `additionalContext` のうち最後の 1 つしか AI に渡さない**ので、core の summary と合わせて `looptrack hook session-start --parts summary,session-start-rules,session-start-memories,session-start-messages,session-start-iteration,session-start-worktrees,session-start-remote-sync` の 1 本にまとめて配線する |
| UserPromptSubmit の 5 本（rules・task-mode・scope・stale-base・messages） | 配線。同じ理由で `looptrack hook user-prompt --parts user-prompt-rules,user-prompt-task-mode,session-scope-guard,user-prompt-stale-base,user-prompt-messages` の 1 本にまとめる。Stop の差し戻しの理由（次の利用者のメッセージとして渡る）は先頭の「[Stop hook の差し戻し]」で見分け、task-mode は判定しない（scope は会話記録の大きさだけを測るので判定する） |
| `pre-edit-task-mode-guard`（PreToolUse） | 配線（matcher なし）。ガードはツールの種類で読み取り・シェル・MCP を除き、`path`・`filePath`・apply_patch の本文のファイルを見て、確認モード中のプロジェクト内の編集を `permissionDecision: deny` で止める（実物で拒否を確認）。looptrack は常に exit 0 なので CLI の fail closed に当たらない |
| `pre-tool-scope-guard`（PreToolUse） | **null**: VS Code は matcher を無視し、MCP のツール名の形が違う。確かめていない。イシューの変更範囲の確認も Copilot では効かない |
| `post-ask-decision-answer`（PostToolUse・core） | **配線しない**（core が Claude Code にだけ配線する）。Claude Code の AskUserQuestion に当たる質問のツールと、PostToolUse での答えの形を Copilot では確かめていない。判断の依頼には利用者が Web の受信箱から答える |
| `pre-ask-decision-check`（PreToolUse・core） | **配線しない**（core が Claude Code にだけ配線する）。答えを記録する hook を配線しないので、見せる前の照合も要らない |
| `post-work-complete-handoff-mark`（PostToolUse） | 配線（matcher なし）。hook の中でツール名を見る。CLI の結果は `tool_result.text_result_for_llm` からコミットの成否を見る。VS Code の `run_in_terminal` の結果の形は未確認（無ければ成否を見ずに積む） |
| `stop-handoff-freshness`（Stop） | 配線・**差し戻す**。CLI は Stop の `systemMessage` を捨てるが `decision: block` は効く（`reason` を次の利用者のメッセージとして渡して続け、2 回目は `stop_hook_active: true`）。理由の先頭に「[Stop hook の差し戻し]」を付け、同じ積み残しでは 1 回だけ差し戻す |
| `stop-tool-markup-guard` | **null**: 書式ミスは Claude に固有 |
| `stop-runaway-background-process` | **null**: 本体の特定が「祖先で claude / codex を名乗るプロセス」。Copilot の祖先の形は未確認で、見つからなければ何もしない |
| `subagent-stop-runaway-background-process`（SubagentStop） | **null**: 上と同じ理由 |
| `pre-tool-wait-loop-guard`（PreToolUse） | 配線（matcher なし）。判定はコマンドの構文だけなので AI に依らない。CLI の PreToolUse は fail closed だが looptrack は常に exit 0 |
| `pre-tool-subagent-bound`（PreToolUse） | **null**: ツールの入力を書き換える `updatedInput` 相当が Copilot にあるかは**未確認**。確かめられるまで配線しない（配線しても何も起きないのではなく、何が起きるか分からないため）。したがって **Copilot ではサブエージェントへの共通の注意は自動では降りない**。親が `background-process.md` の 3 行と識別子の照合の一文を指示文に書き写すこと |
| `pre-compact-instructions`・`session-start-compact`（PreCompact・SessionStart の `compact`） | **null**: Copilot の `preCompact` は通知だけで出力を処理せず（文書。2026-11-29）、SessionStart の `source` に `compact` が無い（`startup`・`resume`・`new`）。要約への指示も、コンパクション後の再注入もできない |
| `pre-tool-subagent-model`（PreToolUse） | **null**: Copilot にサブエージェントを起動するツール（Claude Code の `Task`\|`Agent` に当たるもの）があるかは**未確認**。対象外。親が working-discipline.md の「サブエージェント」節（難しさに応じてモデルを切り替える）を守ること |
| `pre-tool-git-guard`（PreToolUse） | 配線（matcher なし）。git の判定とプロジェクト別ルール `irreversible` の型の判定は同じ処理を通る。**型の判定は実物で未確認** |
| rules | `.claude/rules` の仕組みは無い → Codex と同じく AGENTS.md の loop 節（Copilot CLI・VS Code とも AGENTS.md を読む）。`.github/instructions/*.instructions.md` は使わない（AGENTS.md に一本化） |
| skills | 無い → 案内文だけ（AGENTS.md の loop 節に description の 1 行と手順のパス） |
| トークン計測（core） | 配線（`PostToolUse`・`Stop`・`SessionEnd`（CLI だけ）に `looptrack hook usage --agent copilot --event <イベント>`。matcher なし＝hook の中で MCP のツール名を絞る）。OTel の出力先は `$COPILOT_HOME/otel/` の下に限る（Copilot CLI は出力先を hook に渡さない）。OpenTelemetry のファイル出力を有効にした利用者だけ送る（手順は [docs/AI-GUIDE.md](../docs/AI-GUIDE.md)） |
| 鮮度ガード（core） | 配線しない（Claude Code だけ） |
| 会話記録の自動送信（core） | 配線しない（会話記録の搬送は Claude Code と Codex だけが対象） |

案内文: Copilot CLI は AGENTS.md・CLAUDE.md・`.github/copilot-instructions.md` を全部読んで合成します。
VS Code も AGENTS.md と CLAUDE.md を既定で読みます（文書）。ところが CLAUDE.md の管理節は Claude Code 向けです
（`.claude/settings.json` の `env` を前提にした CLI の案内）。そこで冒頭に
「Claude Code 向け。GitHub Copilot・Codex は AGENTS.md の節に従う」と書いておきます。

`.claude/settings.json` も読まれます: VS Code と Copilot CLI は、`.claude/settings.json`・
`.claude/settings.local.json` の hooks まで読みに行きます（両方の文書に記載）。
Copilot CLI がその hook に渡すのは `CLAUDE_PROJECT_DIR`・`COPILOT_CLI=1`・`COPILOT_PROJECT_DIR` です
（`CLAUDECODE` は無く、settings の `env` も渡りません。実物で確認）。
だから hook の判定では `COPILOT_PROJECT_DIR`・`COPILOT_CLI` を `CLAUDE_PROJECT_DIR` より先に見ています（上の「hook の約束」）。
init が書くルートは `${CLAUDE_PROJECT_DIR:-$(git rev-parse --show-toplevel 2>/dev/null || pwd)}` です。
Claude Code 以外から起動された hook は、何も出さずに exit 0 で終わります。
Claude Code と一緒に入れたときと `.claude/settings.json` に hooks があるときは、init がそのことを知らせます。
VS Code なら設定 `chat.hookFilesLocations` で外せます。ただ、VS Code の実物での動きはまだ確かめていません。
