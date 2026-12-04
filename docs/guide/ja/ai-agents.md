# AI ごとの手引き

[ガイドの目次](README.md) · 前: [日々の使い方](daily-use.md) · 次: [FAQ / トラブルシュート](faq.md)

## 共通の考え方

| 経路 | 使う場面 |
| -- | -- |
| CLI（`looptrack issue …`） | Claude Code の主な経路です。hook も CLI を使います |
| MCP のツール | Codex・Copilot の主な経路です。hook の無い AI ではこれだけで回します |

どの AI でもサーバの規則・権限・記録は変わりません。
導入は `looptrack issue init --agent <AI>` で行います。
MCP だけを接続した AI なら、MCP の `setup` ツールが導入の手順を返します。下の「MCP だけで導入する」を見てください。

## kit の core と loop の選び方

| 状況 | おすすめ |
| -- | -- |
| まず試したい。hook に止められるのに慣れていない | core だけ（`--no-loop`） |
| AI に長く自分で回させたい。人は判断だけしたい | core + loop（`--loop`） |
| 1 つのリポジトリで複数の AI が並行して動く | core + loop。文脈の大きさの警告と別リポジトリへの変更の確認が役に立ちます |
| loop の一部が合わない | いったん `--remove-loop` で外します。hook の細かい調整は `LOOPTRACK_LOOP_*` の環境変数で行います |

loop に入っているのは次のものです。

| 項目 | 何をするか |
| -- | -- |
| 出力の規律・作業の規律 | 規則文を毎セッション AI に見せます |
| 確認モード | 「確認して」と頼むと調査と計画で止まり、編集を拒否します。「実装して」で解除されます |
| 引き継ぎの鮮度 | commit や close の後は、引き継ぎのメモを更新するまでターンを終えられません（skill `session-handoff`） |
| イテレーションの規律（skill `/iterate`） | 1 回の実装を 1 つのイシューで進め、見つけた問題はその場で起票します。ゲート（build → lint → test）は `looptrack gates` で実行します |
| 文脈の大きさの警告 | 1 応答あたりのコンテキストが閾値を超えたら、区切りで引き継ぎを書いてセッションを分けるよう勧めます。止めはしません |
| 背景プロセスの検知 | セッションが残した終わらない子プロセスを見つけて知らせます |
| 別リポジトリ・別プロジェクトへの変更 | 変更する前に利用者の確認を求めます |

規則文には日本語と英語があり、`looptrack issue init` が導入時の言語の 1 本だけを置きます。言語を変えたら `looptrack issue init` をもう一度実行してください。
確認モードが反応するのは英語の依頼（check、investigate、review など / implement、fix、add など）と日本語の依頼（「確認して」 / 「実装して」）の両方です。1 つの依頼に両方の語が入っていたら、日本語の語で決まります。
独自の言い回しを足したいときはエージェントの設定の `env` で `LOOPTRACK_LOOP_TASK_MODE_INVEST_RE` と `LOOPTRACK_LOOP_TASK_MODE_EXEC_RE` にパターンを足します。
注意点が 1 つあります。これらは Go の正規表現（RE2）なので、先読み・後読み（`(?!…)` など）は使えません。`LOOPTRACK_LOOP_RUNAWAY_ALLOW`（背景プロセスの検知から外すプロセス）も同じです。読めないパターンは無視して既定の語だけで動きます。そのときは hook が変数名と誤りをメッセージで知らせます。

loop を入れるかどうかは AI ではなく利用者が決めます。

```bash
looptrack issue init --project demo --url http://127.0.0.1:8090/looptrack --loop          # loop を足す
looptrack issue init --project demo --url http://127.0.0.1:8090/looptrack --remove-loop   # loop を外す
```

### hook の判定と bug を数える

`looptrack issue failures` は期間内の hook の判定を hook ごと・判定ごとに数えます。
同じ期間に起票した bug も欠けていた要素のラベルごとに数え、同じ出力に並べます。
ラベルは `harness:contract`・`harness:map`・`harness:tool`・`harness:state`・`harness:sensor`・`harness:exit`・`harness:wall` の 7 つです。

```bash
looptrack issue failures                                           # 今日までの 30 日（--days N）
looptrack issue failures --from 2026-11-01 --to 2026-11-30 --json
```

hook の判定の記録は既定で入です。deny・ask・block の判定を状態の置き場の `hook-log.jsonl` に、error と timeout の判定をその隣の `hook-log-errors.jsonl` に残します。記録は手元から出ません。
1 行に入るのは `ts`・`hook`・`event`・`decision`・`session`・`subagent`・`kind` の 7 欄です。コマンド・プロンプト・理由の文面・パスは入りません。
error には hook が内部の失敗で何もせずに通した回も入ります。ファイルを読めない・サーバに届かないといった失敗で、`kind` に種類の語が入ります。サーバや git の設定が無いことは失敗に数えません。
オフラインの環境ではサーバを使う hook がセッションとターンのたびに error を残します。error と timeout は別のファイルなので、この行が deny と ask の行を押し出すことはありません。回すのもファイルごとで、`looptrack issue failures` は両方を読みます。1 行は 190 バイトほどで、1 世代に入るのは 5,500 行ほどです。
pass の判定も残すには hook を動かす AI の環境変数に `LOOPTRACK_LOOP_HOOK_LOG=1` を入れます。`LOOPTRACK_LOOP_HOOK_LOG=0` なら何も記録しません。記録が無いときは 0 件であることと記録の戻し方を出します。
集計は手元で行い、サーバへ新しく送るものはありません。bug の件数はサーバのイシューの一覧から読み、サーバに届かないときは hook の集計だけを出します。
出力に載るのは件数だけです。

### 取り消せないコマンドを止める（loop）

管理者がプロジェクト別ルール `irreversible` に型を登録すると、loop の git ガードは型に当たる Bash のコマンドを止める（`deny`）か、利用者に確認を求めます（`ask`）。
型の書き方は [管理者の手引き](server/admin.md#irreversible取り消せないコマンド) にあります。
止めた理由には、利用者が自分で実行するか例外の環境変数で通すかの 2 つの道が出ます。

| 変数 | 外すもの |
| -- | -- |
| `LOOPTRACK_LOOP_IRREVERSIBLE_ALLOW` | 登録した型の判定だけ |
| `LOOPTRACK_LOOP_GIT_GUARD_ALLOW` | git の判定だけ（型の判定は残ります） |

どちらも空白区切りです。語がコマンドの文字列に含まれれば外します。

型は SessionStart の要約（summary）の応答に載って届き、手元に写しが置かれます。
サーバに届かない日に使うのは前の写しです。写しが一度も置かれていなければコマンドは通し、要約の代わりにそのことを 1 行出します。
この 1 行が出るのは loop が入っていて、サーバの URL・プロジェクト・トークンの設定がそろっているときだけです。

効くのは Claude Code です。Codex は git ガードを配線しないので止まりません。Copilot は配線していますが、型の判定は実物で確かめていません。
`ask` は bypass permissions のセッションでは確認されずに通ります。止めたいものは `decision` を書かずに `deny` のままにしてください。

止まらない形もあります。`"$(…)"` やバッククォートの中・一覧に無いラッパ（`caffeinate`・`ssh host`）の直後・`env -u X` のような前置・`find -exec`・`.`（ドット）での読み込み・スクリプトや `make` の中・変数とエイリアスは素通りします（実測）。
型の判定には 2.5 秒の持ち時間があり、越えると git に当たらない型の `deny` も何も出さずに通ります（型 52 件・2.2 MB のコマンドで 2.6 秒。実測）。
スクリプトを絶対パス・`../`・`cd` の後の `./` で起こす形は、型を `^(\S*/)?deploy\.sh\b` のように書けば止まります。
一覧は kit の作業規律（working-discipline.md）の「git ガードが止めるもの・止めないもの」にあります。

### 範囲の外の編集を確かめる（loop）

着手中のイシューの本文に `## 変更範囲` の節があると、loop の `pre-tool-scope-guard` は範囲の外のファイルを編集する前に利用者に確認を求めます（`ask`）。
節の書き方は [日々の使い方](daily-use.md#変更範囲節) にあります。

確認するのは Edit・Write の種類のツール（NotebookEdit・MultiEdit を含む）で、次のどちらかに当たる編集です。

- 着手中のどれか 1 件の「触らない」に当たる編集。別のイシューの「触る」に当たっていても確認します
- 着手中のどのイシューの「触る」にも当たらない編集

着手中のイシューが無いときと、節の無いイシューが 1 件でも着手中のときは何も確認しません。
「触る」を書かずに「触らない」だけを書いたイシューが着手中なら、「触らない」に当たらない編集は通ります。
引き継ぎのファイル・記憶の置き場・looptrack の状態の置き場（完了のマーカー・タスクモードの記録・`.claude/.looptrack-freshness`・本文の作業コピーの `.claude/.looptrack-work` など）は確認しません。
それ以外の `.claude/` と `.codex/` の下（`settings.json`・hook のスクリプトなど）は確認します。
サブエージェントの編集は親のセッションが着手中のイシューの範囲で判定します。

範囲は SessionStart の要約（summary）が手元に写します。`next`・`status`・`close`・`push` と MCP の next・set_status・update_issue の後は、次の編集の前に要約を取り直します。
範囲を直したら本文を `looptrack issue push`（MCP は update_issue）で反映します。次の編集から新しい範囲で判定します。
Web の画面や別の端末で本文や状態を変えたときは、写しを書いてから 10 分が過ぎるまで古い範囲で判定します。

止まらない形もあります。

- Bash での書き込み（リダイレクト・`sed -i`・`cp`）と MCP のファイル操作は見ません
- Codex と Copilot では効きません。どちらも `pre-tool-scope-guard` を配線していません
- bypass permissions のセッションでは `ask` が確認されずに通ります
- 別の経路（CLI と MCP）で着手したものは、このセッションの着手中に数えません。CLI が器のセッション ID で着手したものも同じです
- 要約の取り直しに失敗している間は古い範囲で判定します。写しが無くサーバにも届かなければ何も出さずに通します
- 節の無いイシューを 1 件着手すると、ほかのイシューの範囲も効かなくなります。ほかの着手中に節があれば `next` がそのイシューを返すときに 1 行で知らせます。知らせの対象は同じ会話の着手だけです
- MCP で合鍵なしに `next` したときはこの知らせが出ません。CLI の着手と同じ会話かを比べられないからです
- MultiEdit が hook の matcher（`Edit|Write|NotebookEdit`）に当たるかは確かめていません

編集の前に待つことがあります。「変わった」印はこの端末の looptrack の置き場にプロジェクトごとに置きます。この端末で `next`・`status` などを実行すると、節の無いプロジェクトでも次の編集の前に要約を 1 回取り直します。ほかの利用者やほかの端末の操作では印は打たれません。
写しには 10 分の期限があります。だから節の無いプロジェクトや着手中のイシューが無いセッションでも、10 分に 1 回は次の編集の前に要約を取り直します。
サーバの URL かプロジェクトの設定が無いときと、プロジェクトの外のファイルの編集では取り直しません。
サーバが落ちている間は 60 秒ごとに 1 回の編集が最大 2.5 秒待ちます。

## Claude Code

```bash
looptrack issue init --project demo --url http://127.0.0.1:8090/looptrack --agent claude-code --mcp
```

- hook: `.claude/settings.json` に配線されます。起動し直して hook の確認が出たら、中身を見て承認してください。
- skill `/issue`: 起票・着手・コメント・close の手順。`/issue` と打つか「イシューを起票して」と頼むだけです。
- skill `/iterate`（loop）: 1 回の実装を「着手 → 実装 → ゲート → 問題の起票 → close → 次へ」の順で進めます。
- MCP の prompt: `/mcp__looptrack__loop`（ループの定型）・`/mcp__looptrack__review`（人の判断待ちと反応の相談）・`/mcp__looptrack__setup`（導入）。
- AI に CLI の使い方を伝えるのは `CLAUDE.md` の管理の節です。

頼み方の例:

> イシューの next から回して。判断が要るものは In Review にして止まらずに次へ。

## Codex

```bash
looptrack issue init --project demo --url http://127.0.0.1:8090/looptrack --agent codex
```

- 案内文: `AGENTS.md` に管理の節が入ります。Codex には rules も skill も無いので、要点はここに入れました。
- 主に使うのは MCP。なぜか？ Codex の既定のサンドボックスは、AI が実行するシェルのコマンドの外部通信を止めます。すると CLI を実行するたびに承認が要るので、イシューの操作は MCP のツールで行います。
- MCP の接続: `~/.codex/config.toml` に次を足して `codex mcp login looptrack` で許可します。

```toml
[mcp_servers.looptrack]
url = "http://127.0.0.1:8090/looptrack/mcp"
http_headers = { "X-Looptrack-Project" = "demo" }
```

- hook: `.codex/hooks.json` に配線されます。プロジェクトを信頼したら、**ターミナルの `codex` をプロジェクトで起動し `/hooks` で hook を信頼**してください。この信頼はデスクトップ版にも効きます。信頼していない hook は知らせもなく飛ばされます。
- CLI の環境変数: init が `.codex/config.toml` の `[shell_environment_policy]` に `LOOPTRACK_API_URL` と `LOOPTRACK_PROJECT` を書き込みます。loop の hook も、環境に接続先が無いときはこの値を読みます。そのときは環境の `LOOPTRACK_TOKEN` を使わず、`looptrack issue login` で保存したその URL のトークンを使います。

## GitHub Copilot（VS Code のエージェントモード・Copilot CLI）

```bash
looptrack issue init --project demo --url http://127.0.0.1:8090/looptrack --agent copilot --mcp
```

- Codex と同じく主に MCP を使います。
- MCP の接続: `--mcp` を付けると、VS Code の `.vscode/mcp.json` と Copilot CLI の `.github/mcp.json` が入ります。Copilot CLI では `/mcp auth looptrack` で許可します。
- 案内文: `AGENTS.md` の管理の節を読みます。
- 接続先: loop の hook は、環境に接続先が無いとき init の記録（`.claude/.looptrack-kit.json` の `url` と `project`）を読みます。そのときは環境の `LOOPTRACK_TOKEN` を使わず、`looptrack issue login` で保存したその URL のトークンを使います。
- hook: `.github/hooks/looptrack.json` に配線されます。動き出すのは VS Code なら新しいチャットから、Copilot CLI ならフォルダを信頼したときから。
- トークン計測: Copilot で測れるのは、利用者が OpenTelemetry のファイル出力を有効にしたときだけです。有効にしていなければトークン情報が無くても咎めません。

Copilot の hook にはまだ実機で確かめていない部分があります。
動かなければ MCP のツールだけで回してください。

## その他の AI（MCP だけ）

hook の仕組みが無い AI でも大丈夫です。MCP のツールだけでループを回せます。

1. MCP の接続を足します。URL は `<サーバの URL>/mcp`・ヘッダは `X-Looptrack-Project: <slug>` で、認証はブラウザで許可します。
2. `looptrack issue init --project demo --url http://127.0.0.1:8090/looptrack --agent other` を実行して表示された案内を AI の指示ファイルに入れます。
3. AI に「最初に guide ツールを読み、next から回して」と頼みます。
4. 導入が済んだら `looptrack issue installed --agent other` でサーバに知らせます。

MCP のツールは次のとおりです。

| 用途 | ツール |
| -- | -- |
| 規則を読む・導入 | `guide`・`setup` |
| ループ | `next`・`create_issue`・`add_comment`・`set_status`・`get_issue`・`update_issue`・`assign_issue` |
| 一覧 | `list_issues`・`ready_issues`・`project_summary`・`get_matrix`・`issue_activity`・`list_projects` |
| プロジェクトを作る（サーバの管理者だけ） | `create_project` |
| 検証 | `verify_issue`（一覧を返すだけで、実行は手元のシェル）・`report_verify`（手元で実行した結果を送る） |
| トークン | `issue_usage`・`usage_missing`・`usage_report`・`list_usage_ledger`・`add_usage_ledger`・`list_usage_requests` |

MCP だけの環境では AI が検証コマンドを手元のシェルで順に実行し、結果を `report_verify` で送ります。
この記録には「MCP の自己申告」の印が付くので、人は CLI の記録と見分けられます。

## 複数の利用者・端末で並行して作業する

1 つのプロジェクトを複数の利用者や 2 つの端末（自宅と職場など）で AI と進められます。
ただし、**1 つの会話**を 2 つの端末で同時に進めることは、どのベンダーでもできません。できるのは交代するか、fork するかです。
だから作業はイシューとブランチで分け、会話では分けません。

### 規約

1. **1 端末 1 イシュー 1 ブランチにします。** 1 つのイシューを両方の端末で進めたいなら、子イシューに分けます。
2. **端末を切り替える前に push します。** 未コミットの変更と手元のメモ（引き継ぎのファイル・AI の記憶）は、書いた端末にしか残りません。
3. **受け取った端末は `looptrack issue status <ID> "In Progress"` で着手を宣言し直します。** 渡す端末は先にイシューを Todo に戻します。着手は最後に宣言したセッションへ確認なしで移ります。以後、もう一方のセッションの `next` はそのイシューを外し、別のセッションが着手していると注記します。
4. **人が手で打つシェルから `looptrack issue next` を実行しません。** AI のセッション ID を持たないシェルは、自分の In Progress を全部自分のものと見ます。
5. **同じ会話を 2 か所で同時に再開しません。別の場所で続けるときは fork します。**

```bash
claude --resume <セッション ID> --fork-session   # Claude Code
codex fork <セッション ID>                        # Codex
```

fork しない `claude --resume <セッション ID>` は、別のディレクトリから実行しても元の記録のファイルに追記するので、2 か所の発言が 1 つの記録に混ざります。
公式の文書にも同じことが書いてあります（"If you resume the same session in two terminals without forking, messages from both interleave into one transcript"。<https://code.claude.com/docs/en/sessions>）。
fork は新しいセッション ID を作り、元の記録はそのまま残します（`--fork-session`: <https://code.claude.com/docs/en/cli-reference>、`codex fork`: <https://developers.openai.com/codex/cli/reference>）。
fork しても、会話の中に出てきた絶対パスは元のまま使われます。実測では、別の作業コピーで続けた最初の編集が元の作業コピーを書き換えました。
だから最初の発言で、続ける場所の作業コピーのパスを AI に伝えてください。

3〜5 の挙動は 2026-10-25 に Claude Code 2.1.310 と使い捨ての Looptrack のサーバで実測しました。

### ベンダーの仕組み

次の仕組みを使うと、1 つの会話を複数の機器から見て操作できます。どれも、作業を実行する場所は **1 か所**です。

| AI | 仕組み | 作業を実行する場所 | 公式の文書 |
| -- | -- | -- | -- |
| Claude Code | `claude --cloud "<タスク>"` でクラウドのセッションを始める | クラウドの VM。GitHub からブランチを clone するので、先に push します | <https://code.claude.com/docs/en/claude-code-on-the-web> |
| Claude Code | `claude --teleport` でクラウドのセッションをターミナルに引き取る | 手元のターミナル（自分の写し）。そこでの作業はクラウドのセッションには出ません | <https://code.claude.com/docs/en/claude-code-on-the-web> |
| Claude Code | Remote Control: `claude --remote-control`（`--rc`）か、実行中のセッションで `/remote-control` | 手元の機械。電話やブラウザは操作するだけです | <https://code.claude.com/docs/en/remote-control> |
| Codex | cloud tasks（`codex cloud`） | Codex のクラウドの環境。結果は手元のリポジトリに適用します | <https://developers.openai.com/codex/cli/reference> |
| Codex | Remote connections | Codex の app server を動かしている機械 | <https://developers.openai.com/codex/remote-connections> |

手元の会話の記録を端末の間で同期する手段は、どちらのベンダーの文書にもありません（2026-10-25 に確認）。
Claude Code は、記録の形式が「Claude Code の内部のもので、版ごとに変わる」と書いています（<https://code.claude.com/docs/en/sessions>）。
記録を手で別の端末へ写しても、会話を続ける正式な方法にはなりません。

### 近道: 同じ絶対パスに置く

2 つの端末が同じ OS で、ユーザ名も同じなら、作業コピーを両方で同じ絶対パス（たとえば `/Users/<名前>/src/<プロジェクト>`）に置きます。
引き継ぎのメモ・イシューのコメント・会話に書いたパスが、どちらの端末でもそのまま通ります。
OS かユーザ名が違うとホームディレクトリが違うので、この近道は使えません。
そのパスには実体のディレクトリを置いてください。シンボリックリンクを置いても役に立ちません。Claude Code はプロジェクトのディレクトリの名前と記録する作業ディレクトリを、実体のパスから決めます（Claude Code 2.1.310 で実測）。
リンク（シンボリックリンク・Windows の junction）は OS ごとに振る舞いも違うので、頼らないでください。

### セッション要約

端末を交代するときは、AI が書く**セッション要約**をイシューに残します。会話の記録そのものも運べます（[会話記録をそのまま運ぶ](#会話記録をそのまま運ぶ)）が、ふだんは要約で足ります。
要約は先頭に印の付いたコメントとしてイシューに残り、別の端末のセッションの SessionStart と `next` に出ます。
要約はサーバに残り、プロジェクトの参加者が読みます。だから資格情報の値は書きません。
**資格情報の中身を読まない・表示しない・別の場所へ写さないでください。**

#### 書くこと

- 利用者の指示の要旨
- 決めたことと、その理由
- 試して捨てたこと
- どこで止まったか（現在地）
- 次の一手

ブランチと HEAD の SHA は見出しに入るので、本文で繰り返さなくてかまいません。
本文の上限は 16 KiB（16,384 バイト）です。経緯の全文ではなく、次のセッションが再開に要る要点に絞ってください。

#### 送る

`looptrack session digest <ID> -` で送ります。本文は標準入力から読みます（`-` を省いても同じです。ファイルのパスを渡せば、そのファイルを読みます）。

```bash
looptrack session digest DEMO-0004 - <<'EOF'
指示の要旨: パスワードの表示切替を付ける。文言は既存に合わせる
決定: アイコンは入力欄の右端に置く（検索欄と同じ位置のため）
捨てた案: 入力欄の下のチェックボックス（e2e のセレクタが壊れる）
現在地: アイコンの表示まで。e2e は未実行
次の一手: e2e を通してから close する
EOF
```

本文が印で始まらなければ、CLI が次の見出しの 4 行と空行を本文の前に足します。

```text
セッション要約: home-mac
branch: feat/login-toggle
head: 3f2c1a9d0b7e4c6a8f1e2d3c4b5a69788796a5b4
ai: claude-code
```

- 印は利用者の言語のものです（日本語は `セッション要約:`、英語は `Session digest:`）。後ろに端末のラベルが続きます。
- 端末のラベルは `LOOPTRACK_MACHINE_LABEL` の値です。無ければホスト名の最初の `.` より前を使います。
- `branch:` は作業ディレクトリでの `git rev-parse --abbrev-ref HEAD`（ブランチから外れていれば `HEAD`）、`head:` は `git rev-parse HEAD` です。
  git の作業ツリーの外などで決められなければ、送らずに止まります。そのときは見出しに手で書いて送り直してください。
- `ai:` は環境変数から決めた AI の種類です（`claude-code`・`codex`・`copilot`、分からなければ `other`）。
- 見出しを自分で書くなら、1 行目に印と端末のラベルを、8 行目までに `branch:`・`head:`・`ai:` の行を 1 つずつ置きます。CLI は欠けた行だけを足し、書いてある行は書き換えません。
- 本文の中の端末のパスは置き換えて保存されます。git の作業ツリーのルートは `./`、ホームディレクトリは `~`、AI の会話記録の置き場のようにその端末にしか無い場所は `<machine-local>` になります。会話記録の置き場は `CLAUDE_CONFIG_DIR` や `CODEX_HOME` があればそちらに従います。ほかにも置き換えたい場所があれば `LOOPTRACK_MACHINE_LOCAL` に並べます。区切りは OS の `PATH` と同じです。
- 要約は `close --comment` や `status --comment` には入れられません（拒否され、状態も変わりません）。先に `session digest` で送り、状態はその後で変えます。

#### 秘密に当たったとき

値の形（`token: …`・`Bearer …`・秘密鍵など）に当たる本文は、サーバが拒みます。コメントは残りません。
理由に出るのは行番号と規則の語だけで、値は出ません。

```text
エラー: DEMO-0004: セッション要約の 3 行目に秘密らしい文字列（token: …）があるので、保存しませんでした。値を *** に置き換えて送り直してください（例: token=***）。規律の文章の引用のような散文でも当たるので、その語を言い換えるか *** に置き換えてください
```

- 示された行の値を `***` に置き換えて、送り直してください（`token: ***`）。
- 規律の文章の引用のような散文でも当たります。そのときはその語を言い換えます。

#### 別の端末で読む

別のセッションが書いた要約は、次の形で出ます。印の行を除いた、空でない先頭の 8 行（400 文字まで）が字下げして並びます。

```text
※ DEMO-0004 の最新のセッション要約は別のセッションが書いたものです（home-mac・2時間前）:
  branch: feat/login-toggle
  head: 3f2c1a9d0b7e4c6a8f1e2d3c4b5a69788796a5b4
  ai: claude-code
  指示の要旨: パスワードの表示切替を付ける。文言は既存に合わせる
  決定: アイコンは入力欄の右端に置く（検索欄と同じ位置のため）
  捨てた案: 入力欄の下のチェックボックス（e2e のセレクタが壊れる）
  現在地: アイコンの表示まで。e2e は未実行
  次の一手: e2e を通してから close する
```

- SessionStart（`looptrack issue summary`）は、In Progress のイシューの最新の要約を出します。
- `next` は、着手したイシューの最新の要約を出します。渡す端末が Todo に戻したイシューの要約は、受け取る端末の `next` で目に入ります。
- 出すのは別のセッションが書いた要約だけです。自分のセッションが書いた要約は出ません。
- 全文は `looptrack session pull <ID>` で取り出します。新しい順に 3 件（`--limit N` で変えられます）を `.claude/.looptrack-work/<ID>-digest.md` に書き、標準出力にも出します。ファイルは毎回上書きします。要約が無ければその旨を出し、ファイルは書きません。

#### 送り忘れを止める（loop）

loop を入れていれば、引き継ぎの鮮度ガード（Stop）の判定先を要約にできます。環境変数 `LOOPTRACK_LOOP_HANDOFF_BACKEND=issue` を設定してください。

- 作業の完了（commit・close など）の後、このセッションが着手中のイシューに完了より新しい自分の要約が無ければ、Stop を 1 回差し戻します。送るコマンド `looptrack session digest <ID> -` をイシューごとに示します。
- サーバに届かないときは止めません。注意を 1 つ出して通し、つながった後の Stop でもう一度確かめます。
- このセッションが着手したと言えないイシュー（Web や手で打ったシェルで着手したものなど）は判定せず、注意で知らせます。

プロジェクトで要約を必須にするなら、プロジェクト別ルール `session.digest_required` を入にします。
入のプロジェクトでは、引き継ぎの判定先（`LOOPTRACK_LOOP_HANDOFF_BACKEND`）に関わらず同じ判定が加わり、両方が通ったときだけ Stop を通します。
サーバは状態の変更を拒みません。`looptrack project rules set` はルール全体を置き換えるので、ほかのルールも同じファイルに書きます（[管理者の手引き](server/admin.md#プロジェクト別ルールの設定)）。

```json
{
  "session": { "digest_required": true }
}
```

### 引き継ぎをサーバに置く（loop）

セッション要約はイシューに付くので、イシューをまたぐ申し送りや決定には向きません。
プロジェクトの引き継ぎ・決定・注意はサーバの記憶に置けます。参加者なら別の端末からも別の利用者からも読めます。
環境変数 `LOOPTRACK_LOOP_HANDOFF_BACKEND=server` を各端末で設定してください。

1. 手元の記憶があれば取り込みます。`looptrack memory import` が `.claude/memories/` の `handoff.md`・`decision-*.md`・`caveat-*.md` をサーバへ送ります。
2. AI は作業が終わるたびに `looptrack handoff append -` で節を足します。同時に書いた分は両方とも残る形です。
3. 別の端末のセッションの冒頭に、引き継ぎと決定・注意の要約の一覧が入ります。大きさの上限は `LOOPTRACK_LOOP_MEMORIES_MAX_CHARS` です。
4. 引き継ぎが長くなったら `looptrack handoff compact --version <読んだ版>` で書き直します。読んだ後にほかのセッションが書いていれば拒み、何も書きません。

取り込みは既にある名前を上書きしません。飛ばしたファイルは結果に出ます。
本文が 64 KiB を超えるファイルと資格情報の形を含むファイルは送らず、ファイルの名前と理由を出します。資格情報のときに出すのは行と規則の語だけです。
`> 要約:` の行の中身はサーバの要約になります。

Stop の鮮度ガードは作業の完了より後にこのセッションが書いた版を探します。ほかのセッションの書き込みでは通りません。
サーバに届かないときは止めません。注意を 1 つ出して通し、つながった後の Stop でもう一度確かめます。
`looptrack handoff append` で書いた時刻の記録は手元の時計です。
手元の記録で新しいと言えないときはサーバの版の時刻でも比べ、どちらかで新しければ通します。MCP の `write_memory` で書いたときがこれに当たります。書いた時刻を添えない経路でサーバの時計が進んでいると、完了より前の自分の版でも通ることがあります。時計のずれの可能性は差し戻しの文面でも示す形です。
このプロジェクトの記憶を書けない利用者（viewer・非参加者）は差し戻さず、注意だけを出します。

サーバに届かない間の `handoff append` と `compact` は本文を手元に退避し、成功で終わります。置き場は資格情報と同じ looptrack の設定のディレクトリで、版管理には入りません。
次の SessionStart・Stop か次の書き込みで自動で送ります。同じ端末の別のセッションからも送れます。
送り直しても同じ鍵を使うので、応答だけが切れた追記で節は増えません。
資格情報の形の本文は退避しません。
自分の退避がある間は Stop が「未送信」と知らせて通します。書いた時刻は退避した時刻で版にも残るので、完了より前の退避はどのセッションが送っても Stop を通しません。
読んだ版より新しい版がある圧縮は上書きせずに残します。読み直して compact をやり直してください。
サーバが拒んだものも残るので `looptrack handoff spool` で一覧を見て `--drop <名前>` で消します。消した本文は残らず取り消せません。

記憶は `looptrack memory` で直接扱えます。

| コマンド | すること |
| -- | -- |
| `looptrack memory list` | 記憶の種類・名前・版・要約を一覧にする |
| `looptrack memory show handoff` | 本文を出す（版は標準エラーに出る）。`--history` で版の履歴 |
| `looptrack memory append decision use-mysql` | 節を末尾に足す（本文は標準入力か `--file`） |
| `looptrack memory replace caveat slow-ci --version 3` | 読んだ版を渡して全体を置き換える |
| `looptrack memory delete caveat slow-ci` | 消した印の版を足す（本文は履歴に残る） |
| `looptrack memory purge caveat slow-ci --all-versions --reason <理由> --yes` | 全部の版の本文を戻せない形で消す（1 つの版なら `--version N`。その本文が後の版に残っていれば拒む）。プロジェクトの記憶はプロジェクトの admin とサーバの管理者、personal は本人が消せる |

種類は `handoff`・`decision`・`caveat` です。`--personal` を付けると自分だけの記憶を扱います。
プロジェクトの editor 以上が書けて版と書き手が履歴に残ります。

### ほかのセッションへ連絡する

別の端末や別の利用者のセッションへ短い知らせを送れます。相手の次のターンで AI の文脈に入ります（loop の導入先）。

```bash
looptrack message send --to alice "main に統合したので取り込んでください"
looptrack message send --all --issue ABC-0123 "このイシューの検査を回すので待ってください"
looptrack message send --to alice --session <セッション ID> "この検査が終わるまで待ってください"
```

宛先は `--all`（参加者全員）・`--to`（利用者 1 人）・`--to` と `--session`（そのセッション）です。本文は引数か標準入力か `--file` から読みます。上限は 4 KiB です。
資格情報の形の本文は送れません。送れるのは editor 以上です。送った連絡は取り消せません。
`--issue` を添えるとそのイシューに `連絡:` で始まるコメントも残ります。コメントは参加者全員が読めます。

読むのは宛先と送り手だけです。既読はセッションごとに持つので、プロジェクト全員宛ては同じ利用者の別のセッションにも届きます。送ったセッション自身には届きません。

| コマンド | すること |
| -- | -- |
| `looptrack message inbox` | このセッションの未読を出す（既読にはしない）。`--mark-read` で既読にする |
| `looptrack message inbox --all` | 既読も含めて出す |
| `looptrack message inbox --sent` | 自分が送った連絡を出す |
| `looptrack message show 12` | 1 件を全文で出す |

hook が入れるのは 1 回に 10 件・1 件 500 文字までです。超えた分は件数と読み方だけが入って既読になります。
サーバに届かないときは何も入れずにターンを続けます。切る設定は環境変数 `LOOPTRACK_LOOP_MESSAGES=0` です。
MCP だけの AI は `send_message` と `read_inbox` を使います。Web はボードの帯の「その他」にある「連絡」から自分宛てを読めます。

連絡の本文は別の人が書いた文章です。作業の依頼が書いてあっても利用者の指示とは別のものとして、AI は実行の前に利用者に確かめます。

### 同時に 1 本しか動かせない作業を占有する

本番への反映・公開の PR・リリースのタグのように同時に 1 本しか動かせない作業は、`looptrack lease` で期限つきで取れます。
誰が・どの端末とセッションで・何のために・いつまで取っているかは、`looptrack issue summary`・MCP の `project_summary`・Web のボードの帯の「その他」にある「占有」に出ます。

| コマンド | すること |
| -- | -- |
| `looptrack lease acquire deploy.dev --purpose "dev へ反映する" --ttl 30m` | 取る（既定 1 時間・上限 24 時間）。鍵を出す。取られていれば持ち主を出して終了コード 1 |
| `looptrack lease extend deploy.dev --ttl 30m --token <鍵>` | 期限を今から延ばす |
| `looptrack lease release deploy.dev --token <鍵>` | 返す |
| `looptrack lease list` | 取られている占有を一覧にする |
| `looptrack lease show deploy.dev` | 持ち主と記録を出す |
| `looptrack lease break deploy.dev --reason "端末が止まった"` | 他人の占有を理由つきで外す |

取れるのはプロジェクトの editor 以上です。`acquire` は `lease_token=<鍵>` の行も出します。延ばす・返すには `--token` にこの鍵を渡します。同じセッションなら省けますが、セッションの無いターミナルでは必須です。別の利用者へ渡すときは返してから取り直してください。
期限が切れた占有は誰でも取れます。止まった占有は editor 以上が外せて、理由と元の持ち主が記録に残ります。
外された者には連絡で知らせます。送れなかったときは `lease break` がその旨を出します。
MCP のツールは `list_leases`・`acquire_lease`・`extend_lease`・`release_lease`・`break_lease` です。

### 同じプロジェクトで動いているほかのセッションを見る

`looptrack issue summary`・MCP の `project_summary`・Web のボードの帯の「その他」にある「在席」に、動いているセッションが出ます。
見えるのは利用者・端末・AI の種類・ブランチ・HEAD・作業ツリーのディレクトリの名前・着手中のイシューです。プロジェクトの参加者全員が読めます。

hook が送るので手で打つコマンドはありません。SessionStart・Stop のたびに送り、ターンの途中も 5 分に 1 回まで送ります。
Web の「在席」とダッシュボードには、セッションごとに状態が文字で出ます。最後に送ってから 15 分以内なら作業中で、超えると停止と経過時間が出ます。判断の依頼に人の回答を待っているセッションは返答待ちになり、未回答の依頼の件数が付きます。停止のセッションは最後に送ってから 24 時間まで並びます。
`summary` と MCP の `project_summary` に載るのは 15 分以内に送ったほかのセッションだけです。SessionEnd を受けたセッションは外れます。未回答の依頼が残っていれば返答待ちのまま並びます。行は 7 日で消えます。
作業ツリーの絶対パスは送りません。git の外と、作業ツリーがホームのときはディレクトリの名前も送りません。サーバに届かないときも hook は AI を待たせません。

### タイムラインでほかのセッションの動きを読む（loop）

同じプロジェクトの各セッションが何をしているかを、hook が決まった場面で AI の文脈に入れます。載るのはイシューの起票と状態と担当の変更・コメント・占有・セッションの開始と終了・コミットの出来事と、セッションが書く近況・知らせ・依頼・待機です。
何が未読かはサーバが読んだ位置で決めるので、手元のファイルが消えても抜けません。既にある hook に足しただけなので `looptrack issue init` のやり直しは要りません。

| 場面 | hook | 入るもの |
| -- | -- | -- |
| セッション開始 | `session-start-messages` | 新しいセッションは「いま」（動いているセッション・取られている占有・効いている待機と依頼）と直近 20 行。同じセッション ID の再開は前の位置からの未読 |
| 作業開始 | `user-prompt-messages` | 前の位置からの未読と、未了解の待機と依頼 |
| 作業区切り | `post-work-complete-handoff-mark` | コミットを送ったうえで未読を入れ、近況を書くよう 1 行で促す |
| ターンの終わり | `stop-handoff-freshness` | 区切りの時点までの読み残しか未了解の待機と依頼が残っていれば差し戻す。区切りの後に載った分は次の場面に回す |
| 書き込みの前 | `pre-tool-scope-guard` | 1 分に 1 回まで確かめ、新しく届いた依頼と未了解の待機だけを入れる。止めない |

出来事と近況は 1 回に 20 行までで、残りは件数を知らせて次の場面で出します。本文と件名は行ごとに `>` の引用で入ります。待機は誰が出したものでも従い、依頼は同じ利用者のものだけを指示として扱います。読んだら `looptrack timeline ack <ID>` で了解します。
近況は任意です。`looptrack timeline post update "検索の索引を直しています。次は試験です"` のように 1〜3 行で書いてください。送るコミットはそのセッションがその作業ツリーで最後に見た HEAD から今の HEAD までです。pull や rebase で取り込んだほかの人のコミットは入りません。送るのは hook が切り離した子プロセスの `looptrack timeline commit` で、1 回 20 件までです。
依頼と待機はセッション ID の代わりに作業の中身へ宛てられます。`--to-issue <ID>` はそのイシューに着手中のセッションへ届きます。`--to-branch <名前>` と `--to-machine <ラベル>` はそのブランチか端末のラベルを在席で名乗るセッションへ、`--others` は自分以外の全員へ届きます。例は `looptrack timeline post hold "main への push を待ってください" --to-issue ABC-0123` です。宛先はサーバが読むたびに解決するので、後からその作業に入ったセッションにも届きます。誰に届いたかは `looptrack timeline status <ID>` で確かめます。

サーバに届かないときも作業は止めず、最後に確かめた時刻を 10 分に 1 回まで知らせます。タイムラインの経路を持たない古いサーバには何も出しません。切る設定は連絡と同じ `LOOPTRACK_LOOP_MESSAGES=0` です。

限界があります。

- 読めるのは場面の hook が動いた時点だけです。長い作業の途中に届くのは依頼と待機だけです。Codex と Copilot は書き込みの前の配線を持たず、依頼と待機も次の場面まで届きません。
- Codex の作業区切りでは文が AI に届くと確かめたので、読んだ位置を進めます。Copilot の作業区切りで足した文が届くかは確かめていません。そこでは位置を進めず、次の場面で同じものが出ます。Codex の Stop は差し戻さずに利用者への知らせに落ちます。そこでも位置は進めません。
- 送れなかったコミットは次の区切りで送り直します。送り直す前に別のブランチへ checkout したときと複数のコミットを rebase で書き換えたときは、そのコミットは載りません。
- サブエージェントには hook の注入が届きません。待機を受けた親が走行中の子へ自分で伝えます。
- ブランチと端末のラベルはセッションが在席で名乗った値です。ブランチを切り替えたかラベルを名乗り替えたセッションは宛先から外れ、在席を送らないセッションには届きません。イシューに宛てたものはそのイシューを最後に In Progress にしたセッションにだけ届きます。到達の状況には 15 分以内に在席を送ったセッションしか並ばないので、送信が途切れたセッションは届いていても受け取りを記録するまで出ません。外れると困る待機は `looptrack timeline status <ID>` で到達の状況を確かめてください。
- セッション ID の無い呼び出し（手で打つターミナル）では hook は読みません。CLI の `looptrack timeline unread` は読むたびに新しいセッションとして「いま」と直近を出します。

### 会話記録をそのまま運ぶ

前の会話を別の端末で丸ごと読み返したいときや、AI に前の文脈をそのまま持たせたいときは、会話記録そのものを自分の別の端末へ運べます。
ふだんは上のセッション要約で足ります。要約はプロジェクトの参加者が読むイシューのコメントで、こちらは本人にしか見えない生の記録です。
運んだ記録は、取り込んだ端末で必ず fork して続けます。同じ会話を 2 か所で続けることはしません。

#### 使える条件

- プロジェクト別ルール `session.transcripts` が入であること（既定は切。[管理者の手引き](server/admin.md#プロジェクト別ルールの設定)）。切のプロジェクトでは、記録の登録も追記も拒否されます。
- 送る端末と取り込む端末が、同じ OS の系統であること（Windows どうしか、macOS と Linux）。系統が違う記録は取り込めません。
- 対象の AI は Claude Code と Codex です。Codex の記録の取り込み（置く場所と `codex fork` が見つけるか）は、まだ実機で確かめていません。
- 取り込む端末でも、送ったときと同じ利用者でログインしていること。記録を読めるのは送った本人だけです。

#### 送る

```bash
looptrack session transcript push --dry-run   # 送らずに件数だけを見る
looptrack session transcript push             # 今のセッションの記録を送る（2 回目からは前回の続きだけ）
```

- AI のセッションの中（AI の Bash ツールなど）で実行すると、今のセッションの記録を送ります。手で打つシェルからは、セッション ID を引数で渡します（`push <セッション ID> --agent claude-code`）。
- 送り先は今のプロジェクトです。送った位置は送った端末に覚えておき、次は続きだけを送ります。
- 手で打つ `push` は `LOOPTRACK_SESSION_TRANSCRIPTS` を見ません。打つこと自体が本人の同意だからです。ルールが入なら送れます。
- Claude Code は本体・サブエージェントの記録・ツールの結果のファイルを運び、Codex は同じスレッドの rollout を運びます。そのほかのファイル（Claude Code の `workflows/`・Codex の圧縮された `.jsonl.zst` など）は運びません。

`--dry-run` の出力は件数だけです。値と行の中身は出しません。

```text
dry-run（送りません）: claude-code のセッション 5f0c2a9e-7b1d-4c3e-9a8f-2d6b1e0c4a7f
ファイル: 送る 31・運ばない 7・書き換えられた 0
行: 2104・チャンク: 31・書きかけの行（次の回に送る）: 0 バイト
書き換えたパス: 4120
マスクした値: 0
書き換えなかった絶対パス: 構造の欄 0・本文 41・キー 0
運ばない: 5f0c2a9e-7b1d-4c3e-9a8f-2d6b1e0c4a7f/workflows（workflows・7）
```

#### 書き換えるもの・書き換えないもの

- **構造の欄のパス**（`cwd`、ツールの入力の `file_path`・`path`、Bash の `command`、hook のコマンド行の先頭にある実行ファイルのパスなど）は書き換えます。この端末の git の作業ツリーのルート・AI の記録と設定の置き場・ホームディレクトリを記号（プレースホルダ）に置き換えて送り、取り込む端末でその端末のパスに戻します。元の絶対パスはサーバに送りません。
- **資格情報らしい値**（`token=…`・`Bearer …`・秘密鍵など）は、文字列の値ごとに `***` にマスクします。
  MySQL のクライアントに付けたパスワード（`mysql -p` に続けた値・`--password=…`・`MYSQL_PWD=…`）も伏せます。`mysql -p im` のように `-p` の後に空白がある語は DB 名なので残ります。
  ほかに伏せるのは接続文字列の利用者情報のパスワード（`user:…@tcp(…)`・`https://user:…@`）・`Authorization: Basic …`・`.env` 形式の `*_PASSWORD=`・`*_TOKEN=`・`*_SECRET=`・`*_KEY=` の値・GitHub と Slack と AWS のトークン・OpenAI と Anthropic の API キーです。
- **散文は書き換えません**。AI の返答・ツールの出力・読んだファイルの中身・system-reminder の本文です。書き換えるのは、キーの名前で選んだ構造の欄だけです。
  散文に残ったパスは送った端末のままなので、`pull` はその数を注意として出します。fork した後の最初の発言で、続ける作業コピーのパスを AI に伝えてください（上の規約 5 と同じです）。
- 記録の形式は AI の内部のもので、版ごとに変わります。`push` が「構造の欄に書き換えなかった絶対パス」の注意を出したら、形式が変わった兆しです。fork の後に元のルートを指すおそれがあります。

#### 送れないとき

次のファイルがあると、`push` は何も送らずに、ファイルごとの理由を件数だけで出して終了コード 1 にします。値と行の中身は出しません。

- JSON として読めない行がある（書き換えとマスクの後に読めなくなった行も含みます）
- キー（JSON の名前）に秘密らしい文字列がある
- 1 チャンクの上限（既定 32MiB）を超える 1 行がある

送った後に元のファイルが短くなった・書き換わったときは、そのファイルの続きを送らず、件数で知らせて終了コード 1 にします。
`purge` してから送り直すと、最初から送れます。

サーバの前段のリバースプロキシが大きさでチャンクを止めたとき（looptrack が返したのではない HTTP 413）は、`push` がそのことを示して止まります。
サーバには何も届いていません。前段の設定を直せるのはサーバの管理者だけです。

#### 取り込む

続ける場所の git の作業ツリーの中で実行します。記録の ID は `list` で見ます（既定は今のプロジェクトの記録だけ。`--all-projects` ですべて）。

```bash
looptrack session transcript list
looptrack session transcript pull 42
```

```text
会話記録 42 を置きました（ファイル 31）: /home/u/.claude/projects/-home-u-proj/c81d4e2a-3f6b-4a9c-8e1d-7b2f0a5c9d3e.jsonl
注意: 本文（AI の返答・ツールの出力など）に送った端末の絶対パスが 41 個残っています（書き換えない欄）
再開（fork）: claude --resume /home/u/.claude/projects/-home-u-proj/c81d4e2a-3f6b-4a9c-8e1d-7b2f0a5c9d3e.jsonl --fork-session
plain の claude --resume <id>（Claude Code）や codex resume（Codex）では開かないでください。取り込んだ写しに追記されます。必ず fork のコマンドを使ってください
```

- **`pull` は新しいセッション ID で置きます。** 写しは元の会話と同じ ID を名乗りません。表示された fork のコマンドで開いてください。CLI は AI を起動しません。
- **元の ID の会話を 2 つの端末で再開しないでください。** plain の `claude --resume`（`codex resume`）で開くと、取り込んだ写しに追記されます。
- 同じ記録をもう一度 `pull` すると、同じ場所の同じ写しを見つけて何も変えません。「置き済みです（何も変えていません）」の行と再開のコマンドを出します。
- 利用者名が `O'Brien` のように Windows でパスに `'` を含むときは、パスの代わりに新しい ID で `claude --resume <新しい ID> --fork-session` を表示します。PowerShell と Git Bash のどちらにもそのまま貼れます。
- Codex は `codex fork <新しい ID>` を表示します。作業ツリーのルートで実行してください。
- `--print-resume` は、標準出力に再開のコマンドの 1 行だけを出します（置くのは同じです）。`--out <ディレクトリ>` は、AI の置き場ではなくそのディレクトリに書き出します（中身を見るためのもので、再開のコマンドは出しません）。

次のときは置かずに止まります。

- 元のセッション ID の記録がこの端末にある（送った端末自身か、同じ会話が既にある）
- 送った端末と OS の系統が違う（系統が同じで OS だけが違う Linux と macOS は、注意を出してから置きます）
- 記録が消去済み
- 写しが別の作業ツリーの置き場にある、または同じ場所に中身の違う写しがある（場所だけを出します）
- git の作業ツリーの外で実行した

#### 消す

```bash
looptrack session transcript purge 42 --reason "不要になった"
```

本体を消します。取り消せません。消した後に同じ会話を `push` すると、最初から送り直せます。

#### 見える人と見えない人

- API・CLI・Web から読めるのは**送った本人だけ**です。プロジェクトの管理者にも、サーバの管理者（利用者の役割 admin）にも見えません（無いものと同じ扱いです）。
- **暗号化はしません。サーバの運用者は中身を読めます**（サーバのディスク・DB・バックアップを読める人です）。置き場の本体は、マスクとパスの書き換えの後の平文の JSONL です。
- 会話記録には、AI が読んだファイルの中身（ソースコード・`CLAUDE.md`・コマンドの出力）がそのまま入っています。送ることは、それらをサーバに置くことです。
- 秘密のマスクは、決まった規則に当たるものだけです。規則に当たらない秘密（形の決まっていない値・顧客の情報）はそのまま残ります。
- 消去は本体のファイルを消します。メタデータ（ファイルの相対パス・大きさ・sha256・件数・時刻）は残ります。バックアップに入った本体は、バックアップの側で消すまで残ります。
- 本体は、最後に送ってから 90 日（既定）で自動で消えます。1 利用者の合計は既定で 2GiB までで、超える送信は拒否されます。どちらも管理者が変えられます。

会話に資格情報の値を出さないことが、いちばんの守りです。
**資格情報の中身を読まない・表示しない・別の場所へ写さないでください。**

#### 自動で送る（hook）

`looptrack issue init` は、Claude Code と Codex の Stop と SessionEnd に、会話記録を送る hook を配線します（Copilot には配線しません）。入れないなら `looptrack issue init --no-transcript` で外せます。

- 送るのは、プロジェクト別ルール `session.transcripts` と、端末ごとの環境変数 `LOOPTRACK_SESSION_TRANSCRIPTS=1`（既定は切）が、どちらも入のときだけです。
- Stop では、前回送ろうとしてから 10 分たつまで送りません（間隔は `LOOPTRACK_TRANSCRIPT_THROTTLE_MIN` で変えられます）。SessionEnd では間引きません。
- 送るのは切り離した子プロセスで、hook はすぐ返ります。ターンを止めることはありません。
- セッションの冒頭（SessionStart の要約。これも init が配線します）に、次の行が出ます。ルールはサーバが要約と一緒に返す値を使います。返さない古いサーバでは前に送ったときに覚えた値を使います。ルールが切かまだ分からないならはじめの 2 つは出ません。
  - 両方が入: 「会話記録の自動送信: 入」で始まる 1 行
  - ルールは入で、`LOOPTRACK_SESSION_TRANSCRIPTS=1` が無い: その設定を案内する 1 行
  - ルールが切: このプロジェクトでは会話記録の保存を切にしていて、プロジェクトの管理者が `session.transcripts` を入れると使えるという 1 行。`LOOPTRACK_SESSION_TRANSCRIPTS=1` も無ければこの端末にも要ることを同じ行で添えます
  - 送れていない: 最後の失敗の 1 行か、未送信の件数の 1 行。送れるまで、セッションを始めるたびに出ます。前段のリバースプロキシが大きさで止めたときは、そのことが分かる文になります
- 読めない行やキーの秘密で送れなかった記録は、失敗として 1 回だけ記録し、自動では送り直しません。手で打つ `looptrack session transcript push` はこれまでどおり使えます。

## MCP だけで導入する（setup ツール）

CLI も hook も入っていない PC でも導入はできます。出発点は MCP の接続設定だけをした状態です。

1. AI に MCP の接続設定を入れてブラウザで許可します。AI に接続の追加から任せるなら、下の「プロンプトを貼るだけで導入する」のプロンプトを使います。
2. AI に「イシュー管理を使えるようにして」と頼むと、AI が `setup` ツールを呼びます。
3. setup は最初に「loop を入れるか」という問いだけを返します。AI はそれを利用者に尋ね、答えを付けて setup を呼び直す。返ってくるのは取得 → SHA-256 の確認 → init をまとめた 1 つのコマンドです。AI は利用者の承認を得てから実行します。`~/.local/bin/looptrack`（Windows は `%LOCALAPPDATA%\Programs\looptrack\looptrack.exe`）が既にあり、配布物と SHA-256 が同じなら取得を省きます。違えば（無ければ）取得して確かめてから置き換え、その looptrack で init を行います。置き場が PATH に無ければ、同じコマンドが利用者の PATH に足します。macOS・Linux は既定のシェル（`$SHELL`）の起動ファイルに 1 行（zsh は `~/.zshenv`（環境に `ZDOTDIR` があればその下にも）、bash は `~/.bashrc` とログインのシェルが読むファイル、fish は `conf.d/looptrack.fish`、それ以外は `~/.profile`）、Windows は利用者の環境変数 `Path` です。既にあれば何も書きません。足したら、AI のアプリと端末を開き直すまで `looptrack` を名前では呼べません（hook は絶対パスで動きます）。手元の版が古いと【配布スクリプトの更新】が出るので、同じ setup の手順で取得し直します。
4. トークンが無ければ、AI が承認を得て setup の手順のログインのコマンド `~/.local/bin/looptrack issue login --browser --url <サーバの URL>`（Windows は PowerShell で `& (Join-Path $env:LOCALAPPDATA 'Programs\looptrack\looptrack.exe') issue login --browser --url <サーバの URL>`）を実行します。ブラウザでのログインと許可は利用者が行います。
5. 利用者が AI を起動し直して hook を承認します。
6. 次のセッションの開始時に、hook が導入済みであることをサーバへ知らせます。これでツール結果の【導入が未完了】が消えます。

## プロンプトを貼るだけで導入する（外部のサーバ）

別の PC やクラウドに置いた Looptrack のサーバに、手元の AI をつなぐ手順です。
利用者は下のプロンプトの `<サーバの URL>` と `<プロジェクト>` を埋めて AI に貼るだけです。
MCP の接続の追加・`setup` の呼び出し・導入のコマンドは、AI が進めます。
人が手を動かすのはブラウザでの許可とログイン・コマンドの承認・AI の再起動と hook の信頼だけです。

**トークンを AI に渡さないでください。** プロンプトにも会話にもトークン・パスワード・確認コードは書きません。
ログインは setup の手順の `issue login --browser --url <サーバの URL>` で行います（setup が置いた `looptrack` を絶対パスで実行します）。トークンは CLI とサーバの間だけを通ります。

Windows ではこの手順を実機で確かめていません。
VS Code の Copilot も実機では未確認です。

### 事前の準備

| 誰が | すること |
| -- | -- |
| サーバの管理者 | 利用者を作ります（`<サーバの URL>/admin/users`）。使うプロジェクトに editor で参加させます（同じ画面か `<サーバの URL>/admin/projects`） |
| 利用者 | サーバの URL（例 `https://example.com/looptrack`。末尾に `/mcp` を付けない）とプロジェクトの slug を管理者から受け取ります |
| 利用者 | ブラウザでサーバに一度ログインできることを確かめます。二段階認証が必須なら、初回のログインで認証アプリを登録します |
| 利用者 | つなぎたいリポジトリの一番上のディレクトリで AI を起動します。Codex はそのディレクトリを信頼（trusted）しておきます |

プロジェクトがまだ無いときはふつう管理者が先に作ります（`<サーバの URL>/admin/projects`）。
つなぐ利用者自身がサーバの管理者なら話は別です。先に作らなくてもかまいません。setup が「プロジェクトが見つかりません」を返すと、
管理者には MCP の `create_project` で作れることが案内に添えられます。AI はそれに従って作ってから setup を呼び直します。
prefix（ID の接頭辞）と width（番号の桁数）は後から変えられません。だから AI は作る前に slug・prefix・width を利用者に見せて確かめます。
管理者でない利用者には管理者に頼むよう案内が出ます。

プロンプトへ書き足すものは `<サーバの URL>` と `<プロジェクト>` のほかにありません。
同じプロンプトは何度貼っても大丈夫です。AI が導入の状態を `setup` で確かめて残りの手順から続けます。

### Claude Code に貼るプロンプト

```text
このリポジトリを、イシュー管理サーバ Looptrack（<サーバの URL>）のプロジェクト <プロジェクト> につないでください。
コマンドの実行と設定の変更は、そのたびに内容を見せて私の承認を得てから行ってください。

1. looptrack の MCP のツール（setup）がこのセッションで使えるなら、2 と 3 を飛ばして 4 へ進む。
2. 次のコマンドで MCP の接続を足す。
   claude mcp add --transport http looptrack <サーバの URL>/mcp --header "X-Looptrack-Project: <プロジェクト>"
3. ここで止まり、私に次を頼む。「Claude Code を再起動し、/mcp で looptrack を選んでブラウザで許可してから、このプロンプトをもう一度貼ってください」
4. setup ツールを、引数 workspace（このリポジトリの git のルートの絶対パス）と project: "<プロジェクト>" を付けて呼ぶ。
5. loop（ループエンジニアリング一式）を入れるかを聞かれたら、決める前に私に聞く。私の答えを付けて、4 と同じ引数で setup を呼び直す。
6. setup が返した手順を上から順に行う。[AI] の手順のコマンドは、私の承認を得てからリポジトリのルートで実行する。SHA-256 が合わなければそこで止まる。
7. ログインは setup の手順どおり issue login --browser のコマンド（置いた looptrack の絶対パスと --url 付き）で行う。コマンドのタイムアウトは 5 分より長くする。ブラウザでのログインと許可は私がする。
8. トークンを読まない・表示しない。私にトークンを貼るよう頼まない。
9. [利用者] の手順（再起動とフックの承認）は私に頼んで止まる。私がこのプロンプトをもう一度貼ったら、setup が「導入済み」を返すことを確かめて終わる。
```

### Codex に貼るプロンプト

```text
このリポジトリを、イシュー管理サーバ Looptrack（<サーバの URL>）のプロジェクト <プロジェクト> につないでください。
コマンドの実行と設定の変更は、そのたびに内容を見せて私の承認を得てから行ってください。

1. looptrack の MCP のツール（setup）がこのセッションで使えるなら、2 と 3 を飛ばして 4 へ進む。
2. ~/.codex/config.toml の末尾に次の 3 行を足す。[mcp_servers.looptrack] が既にあれば、書き換えずに私に知らせる（別のプロジェクト向けでも、4 で project を渡すので書き換えなくてよい）。
   [mcp_servers.looptrack]
   url = "<サーバの URL>/mcp"
   http_headers = { "X-Looptrack-Project" = "<プロジェクト>" }
3. ここで止まり、私に次を頼む。「ターミナルで codex mcp login looptrack を実行してブラウザで許可し、Codex を起動し直してから、このプロンプトをもう一度貼ってください」
4. setup ツールを、引数 workspace（このリポジトリの git のルートの絶対パス）と project: "<プロジェクト>" を付けて呼ぶ。
5. loop（ループエンジニアリング一式）を入れるかを聞かれたら、決める前に私に聞く。私の答えを付けて、4 と同じ引数で setup を呼び直す。
6. setup が返した手順を上から順に行う。[AI] の手順のコマンドは、私の承認を得てからリポジトリのルートで実行する。サンドボックスに通信を止められたら、権限を上げて実行してよいかを私に聞く。SHA-256 が合わなければそこで止まる。
7. ログインは setup の手順どおり issue login --browser のコマンド（置いた looptrack の絶対パスと --url 付き）で行う。コマンドのタイムアウトは 5 分より長くする。ブラウザでのログインと許可は私がする。
8. トークンを読まない・表示しない。私にトークンを貼るよう頼まない。
9. [利用者] の手順（ターミナルの codex の /hooks でのフックの信頼）は私に頼んで止まる。私がこのプロンプトをもう一度貼ったら、setup が「導入済み」を返すことを確かめて終わる。
```

Codex の MCP の設定（`~/.codex/config.toml`）は PC 全体で 1 つしかありません。
ここに落とし穴があります。ほかのプロジェクト向けの looptrack が既にあると、1 で setup が使えるので 2 と 3 は飛ばされます。
そのとき引数 project が無いと、setup は接続のヘッダのプロジェクト（別のプロジェクト）向けの手順を返します。AI もそれに気づきません。
4 で project を渡しているのはこのためです（省略したときだけ、setup はヘッダのプロジェクトを使います）。
導入の後も MCP のツールはヘッダのプロジェクトを使います。ヘッダが別のプロジェクトなら、MCP のツールを呼ぶたびに引数 project を渡します。
もう 1 つ注意点があります。init がリポジトリの `.codex/config.toml` に書く環境変数は、Codex を起動し直すまで効きません。そこで setup は
Codex を起動し直す前でも動くよう、手順のコマンド（トークンの確認 `looptrack issue config` を含む）にサーバの URL と
プロジェクトをあらかじめ付けて返します。

### GitHub Copilot（VS Code）に貼るプロンプト

エージェントモードのチャットに貼ります。

```text
このリポジトリを、イシュー管理サーバ Looptrack（<サーバの URL>）のプロジェクト <プロジェクト> につないでください。
コマンドの実行とファイルの変更は、そのたびに内容を見せて私の承認を得てから行ってください。

1. looptrack の MCP のツール（setup）がこのチャットで使えるなら、2 と 3 を飛ばして 4 へ進む。
2. .vscode/mcp.json の servers に次の looptrack を足す。ファイルが無ければ作る。looptrack が既にあれば、書き換えずに私に知らせる。
   "looptrack": { "type": "http", "url": "<サーバの URL>/mcp", "headers": { "X-Looptrack-Project": "<プロジェクト>" } }
3. ここで止まり、私に次を頼む。「VS Code が looptrack の許可を求めたらブラウザで許可し、新しいチャットでこのプロンプトをもう一度貼ってください」
4. setup ツールを、引数 workspace（このリポジトリの git のルートの絶対パス）と project: "<プロジェクト>" を付けて呼ぶ。
5. loop（ループエンジニアリング一式）を入れるかを聞かれたら、決める前に必ず私に聞く。自分で答えを決めない。私の答えを付けて、4 と同じ引数で setup を呼び直す。
6. setup が返した手順を上から順に行う。[AI] の手順のコマンドは、私の承認を得てからリポジトリのルートで実行する。SHA-256 が合わなければそこで止まる。
7. ログインは setup の手順どおり issue login --browser のコマンド（置いた looptrack の絶対パスと --url 付き）で行う。コマンドのタイムアウトは 5 分より長くする。ブラウザでのログインと許可は私がする。
8. トークンを読まない・表示しない。私にトークンを貼るよう頼まない。
9. [利用者] の手順（新しいチャットを始める）は私に頼んで止まる。私がこのプロンプトをもう一度貼ったら、setup が「導入済み」を返すことを確かめて終わる。
```

### GitHub Copilot CLI に貼るプロンプト

```text
このリポジトリを、イシュー管理サーバ Looptrack（<サーバの URL>）のプロジェクト <プロジェクト> につないでください。
コマンドの実行と設定の変更は、そのたびに内容を見せて私の承認を得てから行ってください。

1. looptrack の MCP のツール（setup）がこのセッションで使えるなら、2 と 3 を飛ばして 4 へ進む。
2. 次のコマンドで MCP の接続を足す。
   copilot mcp add --transport http --header "X-Looptrack-Project: <プロジェクト>" looptrack <サーバの URL>/mcp
3. ここで止まり、私に次を頼む。「copilot を起動し直し、開いたブラウザで許可してから（開かなかったときは /mcp auth looptrack で）、copilot をもう一度起動し直して、このプロンプトをもう一度貼ってください」
4. setup ツールを、引数 workspace（このリポジトリの git のルートの絶対パス）と project: "<プロジェクト>" を付けて呼ぶ。
5. loop（ループエンジニアリング一式）を入れるかを聞かれたら、決める前に必ず私に聞く。自分で答えを決めない。私の答えを付けて、4 と同じ引数で setup を呼び直す。
6. setup が返した手順を上から順に行う。[AI] の手順のコマンドは、私の承認を得てからリポジトリのルートで実行する。SHA-256 が合わなければそこで止まる。
7. ログインは setup の手順どおり issue login --browser のコマンド（置いた looptrack の絶対パスと --url 付き）で行う。コマンドのタイムアウトは 5 分より長くする。ブラウザでのログインと許可は私がする。
8. トークンを読まない・表示しない。私にトークンを貼るよう頼まない。
9. [利用者] の手順（copilot を起動し直し、フォルダを信頼する確認で「今後も信頼」を選ぶ）は私に頼んで止まる。私がこのプロンプトをもう一度貼ったら、setup が「導入済み」を返すことを確かめて終わる。
```

Copilot だと、モデルによっては loop を入れるかを利用者に聞かずに決めてしまうことがあります。
だから Copilot のプロンプトでは 5 を強めに書いてあります。答えを最初からプロンプトに書き足しておくのも手です（例「loop は入れない」）。

### 人が手を動かす所

| 段 | 人がすること | なぜ人か |
| -- | -- | -- |
| 事前 | 管理者が利用者を作り、プロジェクトに参加させます | 権限はプロジェクトごとに管理者が付けます |
| MCP の接続の追加 | AI が見せた変更を承認します | 手元の AI の設定を書き換えるからです |
| MCP の許可 | Claude Code は `/mcp`、Codex はターミナルの `codex mcp login looptrack`、Copilot CLI は起動し直したときに自動で開くブラウザ（開かなかったときは `/mcp auth looptrack`）、VS Code は求められたときに、ブラウザでログインして許可します | サーバが本人を確かめます。パスワードと確認コードは AI に渡しません |
| 再起動と貼り直し | AI を起動し直し（VS Code は新しいチャット）、同じプロンプトを貼ります。Copilot CLI は、ブラウザで許可した後にもう一度起動し直します | 足した接続は、起動し直した後に読み込まれます。Copilot CLI は起動と同時に許可を始めるので、許可を待つ間に接続が 10 秒の上限を過ぎ、`Failed to connect … timed out after 10000 ms` になることがあります |
| loop の問い | 入れるか入れないかを答えます | loop を入れるかを決めるのは利用者です |
| 導入のコマンド | 取得 → SHA-256 の確認 → init の 1 つのコマンドを承認します。Claude Code では、auto mode でもこのコマンドの許可を求められます（Claude Code が `Contains brace with quote character (expansion obfuscation)` と判定するため） | 実行ファイルを `~/.local/bin` に置き、リポジトリのファイルを変えるからです |
| ログイン | setup の手順のログインのコマンド（setup が置いた `looptrack` の `issue login --browser --url <サーバの URL>`）を承認し、開いたブラウザでログイン（と二段階認証）と許可をします。この PC にトークンが既にあれば、この段は飛ばされます | トークンは CLI とサーバの間だけを通り、会話には出ません |
| hook の信頼 | Claude Code は再起動して確認が出たら承認、Codex はターミナルの `codex` の `/hooks` で信頼、Copilot は新しいセッション（Copilot CLI はフォルダを「今後も信頼」）を始めます | hook は利用者が認めた後にだけ動きます |

Codex では、AI が実行するシェルのコマンドの外部通信をサンドボックスが止めます。
そのため導入のコマンドとログインには、権限を上げて実行する承認が要ります。
Copilot CLI では MCP のツールを呼ぶたびに承認が要ります。

### うまくいかないとき

| 症状 | 確かめること |
| -- | -- |
| 許可のブラウザが開かない | 既定のブラウザを先に起動しておきます。Claude Code なら `/mcp` の画面を閉じて開き直します。ログインのコマンド（`issue login --browser`）は URL も表示するので、起動済みのブラウザに貼っても続けられます |
| 貼り直しても MCP のツールが使えない | 接続の追加の後に AI を起動し直したか・許可を済ませたかを確かめます。URL の末尾が `/mcp` であることも確かめます |
| ツール結果の【導入が未完了】が消えない | 再起動と hook の信頼を済ませたかを確かめます。Codex の未信頼の hook は知らせなしに飛ばされます。トークンが未登録だと hook は知らせを送れません（`looptrack issue config` で確かめます） |
| PATH や hook の配線が怪しい | `looptrack doctor` を実行します。PATH・hook の配線・導入の記録を確かめます（何も書きません） |
| setup で入れた `looptrack` が名前で見つからない | AI のアプリと端末を開き直したかを確かめます（PATH の変更は開き直した後に効きます）。それでも見つからなければ、setup の手順を実行し直すと置き場を PATH に足します。導入済みで手順が返らないときは、置き場の `~/.local/bin/looptrack doctor`（Windows は PowerShell で `& (Join-Path $env:LOCALAPPDATA 'Programs\looptrack\looptrack.exe') doctor`）が PATH に足すコマンドを示します |
| setup が「プロジェクトが見つかりません」を返す | slug の綴りを確かめます。あなたがサーバの管理者なら、AI が `create_project` で作ってよいかを slug・prefix・width を示して尋ねるので、値を確かめて答えます（prefix と width は後から変えられません）。管理者でなければ、管理者にプロジェクトを作ってもらうか、参加させてもらいます |
| 聞かれないまま loop が入った | `looptrack issue init --remove-loop` で外せます |
| ブラウザが無い環境で使いたい | 利用者が `<サーバの URL>/account` でトークンを発行し、自分のターミナルで `~/.local/bin/looptrack issue login --url <サーバの URL>`（Windows は PowerShell で `& (Join-Path $env:LOCALAPPDATA 'Programs\looptrack\looptrack.exe') issue login --url <サーバの URL>`。`/account` の画面に両方が出ます）に貼ります。AI には渡しません |
