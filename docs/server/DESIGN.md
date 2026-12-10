# Looptrack サーバ設計

複数のプロジェクトのイシューを 1 つのサーバ（Go の単一バイナリ・MySQL または SQLite）で管理します。
コーディング AI には CLI・リモート MCP・hook で渡し、人はブラウザで読みます。**この文書は現在の仕様を述べます。**
製品としての説明は [README.md](../../README.md) に、AI からの使い方は [AI-GUIDE.md](../AI-GUIDE.md) にあります。

## 1. 概要

### 1-1. 設計の前提

| 項目 | 決めていること | 理由 |
| -- | -- | -- |
| 配置 | 1 台のサーバのサブパスに置きます（例 `https://example.com/looptrack/`）。コンテナか systemd で 127.0.0.1:8090 に待ち受け、前段のリバースプロキシから受けます | 既存のサイトと 1 台を共有でき、TLS はプロキシに任せられるからです |
| DB | MySQL 8.4 か SQLite です（§3-3）。MySQL は共有のサーバに DB を 1 つ作る形でもかまいません | 共有の MySQL があれば DB を増やすだけで済みます。1 人で使うならファイル 1 つで足ります |
| 言語 | **Go**（単一バイナリ・静的リンク） | メモリ 1GB のサーバでも常駐のコストが小さく、MCP の公式 Go SDK もあるからです |
| Web 認証 | ID / パスワード（argon2id）+ TOTP（RFC 6238）です。TOTP を全員に**必須**にするか**任意**にするかは、システム全体の設定で決めます（§2-1「二段階認証の設定」） | 必須にできない事情のある現場でも、登録した人には確認を求められます |
| CLI / MCP 認証 | 利用者ごとのアクセストークンです。MCP は OAuth 2.1 にも対応します。CLI も `looptrack issue login --browser` で同じ OAuth を使い、更新トークンで自動更新します（§3-2） | Claude Code の `.mcp.json` のヘッダ（環境変数の展開）とブラウザでの認可の両方で使えるようにするためです |
| 正本 | **DB が正本です。Markdown への定期的な書き出しはしません**。`export` は一時的な出力にだけ使い、バックアップは DB のダンプで取ります | 2 つの正本を同期し続ける仕組みを持たずに済むからです |
| Web 画面の範囲 | 操作の主な入口は CLI / MCP で、画面は閲覧が中心です。書き込みは**担当者の変更**（§9-2）と、**起票・状態の変更・コメントの追記の最小限のフォーム**だけです。フォームはターミナルを使わない利用者の入口で、既存の REST API を呼びます。本文の編集は画面にありません。アカウントの操作（パスワード変更・アクセストークンの発行と失効・管理者の利用者管理）は Web でできます（§3-1・§7） | 本文の編集を画面にも持つと、同じ規則を 2 か所で守ることになるからです |
| クライアント側の言語 | CLI・hook・トークンの送信・レポートの PDF も **Go** です（実行ファイルは `looptrack` 1 つ・§5-1） | Windows とデスクトップ版で、手元の依存を実行ファイル 1 つにするためです |

### 1-2. 全体構成

```
Claude Code（各プロジェクト）                         example.com（ホスト Nginx・TLS）
  ├ looptrack issue <サブコマンド>       ──HTTPS + PAT──▶ /looptrack/api/v1/…   ┐
  ├ hooks（CLI --json / activity）                                     │ looptrack serve（Go・コンテナ）
  └ MCP（.mcp.json: /looptrack/mcp） ──HTTPS + PAT/OAuth──▶ /looptrack/mcp          │   127.0.0.1:8090
ブラウザ ──HTTPS + セッション Cookie（Path=/looptrack）────────▶ /looptrack/…        ┘      │ network: mysql
                                                                             ▼
                                                                     MySQL 8.4（DB im）
```

- 単一バイナリ `looptrack`: サーバの機能は `serve` / `setup` / `migrate` / `import` / `export` / `verify` / `user` / `token` / `project` などのサブコマンドです。クライアントの `issue` / `hook` などと同じ実行ファイルに入っています。
- **ベースパス（URL の接頭辞）の下に作ります**。既定の `/looptrack` は `LOOPTRACK_BASE_PATH` で変えられます。既存の配置では `/im` を設定しています。リバースプロキシでは接頭辞を剥がさないでください。本書の経路は既定の `/looptrack` で書きます。
- **起動時の DB の接続は、MySQL がまだ受け付けていない間だけ待ち直します**（`cmd/looptrack/serve_dbwait.go`）。
  ホストの再起動の直後は、systemd の `looptrack.service` が Docker の MySQL より先に起動することがあるからです。
  待つのは 3 つの場合だけで、3 秒ごとに試します。1 つ目は dial の誤りのうち errno が接続の拒否・リセット・宛先や網に届かない・時間切れ・unix ソケットがまだ無い（Windows は対応する WSAE の番号）ものです。
  2 つ目は接続の途中の切断（`mysql.ErrInvalidConn`・`driver.ErrBadConn`・EOF）で、3 つ目は 1 回の Ping の締切（10 秒）を含む時間切れです。
  上限は `LOOPTRACK_DB_WAIT_SEC`（既定 60 秒・0 で待たない・最大 86400 秒）で、超えたら最後の誤りを理由に付けて終了します。
  認証の失敗（1045）・DB が無い（1049）・名前の引けない宛先・ポート番号や網の名前の誤り・SQLite は待たずに失敗します。管理のサブコマンドは待ちません。
- メモリの目標は常駐 30MB 以下です（`GOMEMLIMIT=64MiB`、コンテナは `mem_limit: 96m`）。
- イメージは手元で `linux/amd64` の静的リンクの実行ファイルから作ります（`deploy/build.sh`）。サーバではビルドしません。

### 1-3. Claude Code との親和性（設計の中心）

| 原則 | 具体策 |
| -- | -- |
| **手順を壊さない** | CLI の**サブコマンド・位置引数・フラグ・出力文字列・終了コード**は、版を上げても変えません。ゴールデンテストで全件を比べます。hook がコマンド文字列の形（`status <ID> "<状態>"`、`close <ID> --comment`）を正規表現で見ているからです |
| **規則はサーバが強制** | 採番・append-only・クローズ済みの不変・プロジェクト別ルール（状態の禁止など）はサーバで検証します。hook の文字列解析によるすり抜け（`new --status Done` など）と誤検知を無くすためです。拒否の理由は「次に何をすべきか」を含む日本語で返します（CLI は `エラー: …` / exit 1） |
| **機械可読** | `list` / `ready` / `show` に `--json` があります。bug の件数・コメントの件数・ラベルの検索を hook が読むためです |
| **本文編集は Read / Edit のまま** | `looptrack issue edit <ID>` が作業コピー（`.claude/.looptrack-work/<ID>.md`・gitignore 済み）を書き出します。Claude はそれを Edit で直し、`looptrack issue push <ID>` で版番号つきで更新します。競合したら 409 と差分を表示します |
| **git 操作を無くす** | pull / commit / push / counter / 一括 stage の注意とガードが要らなくなります |
| **鮮度ガードはイベントログで判定** | `looptrack issue activity <ID…> --since <epoch> --json` がサーバの更新イベント（秒精度）を返します。これで mtime による判定を置き換えます |
| **MCP** | 同じドメインロジックを MCP ツールとして公開します。hook は `mcp__looptrack__*` のツール名と構造化された入力で判定できます |
| **起動を止めない** | SessionStart 用の `looptrack hook summary` は 1 リクエストだけで 2 秒で打ち切り、失敗しても止めません。止めないのは**フックの経路だけ**です。CLI は `--agent` / `--hook-json` が付いたときに黙り、これを付けるのは init の配線です。人が手で打つ `looptrack issue summary` は、サーバの設定が無い・ログインしていない・届かないときに `list` / `ready` / `show` と同じ案内を出して exit 1 で終わります。無出力で exit 0 だと「該当なし」と区別がつかないからです |

API モードの詳細:

| 項目 | 内容 |
| -- | -- |
| 切替 | 環境変数 `LOOPTRACK_API_URL`（例 `https://example.com/looptrack`）があれば API モードになります。プロジェクト単位で切り替えるには、そのプロジェクトの `.claude/settings.json` の `env` に `LOOPTRACK_API_URL` と `LOOPTRACK_PROJECT` を書きます。Claude Code がこれを Bash ツールと hook に渡します |
| プロジェクト | `LOOPTRACK_PROJECT` です（MCP はヘッダ `X-Looptrack-Project` か引数） |
| トークン | `LOOPTRACK_TOKEN`、無ければ `~/.config/looptrack/credentials.json`（URL ごと）を使います。保存するのは `looptrack issue login --browser`（OAuth・§3-2）か `login --url`（貼る方式）で、`/me` で検証してから 0600 で書きます。グループや他者が読める権限なら拒否します。OAuth で保存したものは、期限の前と 401 のときに更新トークンから自動で取り直します。Keychain は使いません（`security` にトークンを引数で渡すとプロセスの一覧に出るため）。Go 版（looptrack）の置き場と Windows での保護は §5-1 の「資格情報の置き場」にあります |
| 送るヘッダ | `X-Looptrack-Client: cli` を送ります。`X-Looptrack-Session` の値は `LOOPTRACK_SESSION_ID` → `CLAUDE_CODE_SESSION_ID` → `CLAUDE_SESSION_ID` → `CLAUDE_CODE_HOST_SESSION_ID` → `CODEX_THREAD_ID` → `CODEX_SESSION_ID` → `COPILOT_AGENT_SESSION_ID`（`COPILOT_CLI=1` のときだけ）の順に探します。Claude Code の Bash に渡るのは `CLAUDE_CODE_SESSION_ID`、Codex のシェルに渡るのは `CODEX_THREAD_ID`、Copilot CLI は `COPILOT_AGENT_SESSION_ID` です。**`CLAUDE_CODE_HOST_SESSION_ID` はデスクトップ版のセッションの窓（器）が渡す ID です。`CLAUDE_CODE_SESSION_ID` が渡らない窓でも並行するセッションを見分けられるよう、最後に読みます。会話記録のファイル名とは一致しないので、トークン情報を引くのには使いません（`usagesnap.Detect` は読みません）。この ID を送るときは `X-Looptrack-Session-Kind: host` も送り、サーバが付与の対象から外せるようにします**（§9-5「器のセッション ID」）。`X-Looptrack-Session-Kind` は `host` のときだけ送ります（上記）。`X-Looptrack-Agent: copilot` は Copilot の下で動いているときだけ送ります。対象は VS Code のエージェント用ターミナル（`AI_AGENT=github_copilot_vscode_agent` / `COPILOT_AGENT=1`）と Copilot CLI で、既定では送りません。**hook が CLI を呼ぶとき**（SessionStart の `looptrack hook summary` と、引き継ぎの鮮度ガードが読む `summary --json`）は、`LOOPTRACK_SESSION_ID` の次に hook の入力の `session_id`（Copilot CLI は `sessionId`）を読み、その後に上の AI の環境変数を読みます（`session.WithHookSession`）。hook の環境には AI の環境変数が渡らないことがあり、そのままでは `X-Looptrack-Session` が付かず、別のセッションの要約と「別のセッションが着手しています」の 1 行が出ないからです |
| 出力を固定するもの | list / ready / show / comment / status / close と、入力の誤り・見つからない場合のエラー（stdout・stderr・終了コード）です。ゴールデンテストで全件を比べます（入力は合成フィクスチャ `internal/testdata/fixtures`） |
| 出力の決まり | `new` は `作成: <ID> <タイトル>` を出します（存在しないパスは出しません）。`index` / `matrix` はファイルを書かず、生成した Markdown を標準出力へ出します。`--labels "a, b,"` のように空白や空の要素を含む入力は、正規化して保存します（`[a, b]`） |
| 担当者（§9-2） | 担当が付いたイシューは出力が増えます。`show` の frontmatter の `assignee:` 行、`list` / `ready` / `summary` の `ASSIGNEE` 列（担当が 1 件でもある表だけ）、`status` の `担当: <ID>: <旧> → <新>` 行です。最後の行は明示の変更と引き継ぎのときだけ出し、In Progress で本人が担当になる R1 では出しません。担当の無いイシューだけの表には列を出しません |
| サブコマンド | `list` / `ready` / `show`（`--json`）、`edit` / `push [--rebase]`、`activity <ID…> [--since] [--json]`、`summary [--limit] [--json]`、`failures [--from] [--to] [--days] [--log] [--json]`（§5-1 の判定の記録）、`config [--json]`（利用者名も出す）、`login [--url] [--browser]`、`guide` / `next` / `init`（§5-2） |
| 鮮度ガード | Stop のときに `/activity`（`since` = セッション開始時刻）を 1 回呼びます。`events_since` が 0 のイシューは「参照したのに更新していない」とみなします。クローズ済みと存在しない ID は対象外です。ID の見分けに使う prefix / width は `.claude/.looptrack-freshness/project.json` に控えます（mark は毎回のツール実行で走るので、そこでは HTTP を出しません）。サーバに聞けないときは黙って通します（fail-open） |
| MCP | `/looptrack/mcp` です。公式 Go SDK の streamable HTTP を **Stateless・JSON 応答**で使い、セッションを持たないので常駐メモリが増えません。GET は 405 です。認証は Bearer のアクセストークンだけで、Cookie のセッションは使えません（401 には `WWW-Authenticate: Bearer`）。ツールは `list_projects` `create_project`（プロジェクトの作成。管理者だけ。「setup の直後にブラウザだけで起票できるようにする」の (c) と同じ `service.CreateProject`）`list_issues` `ready_issues` `get_issue` `create_issue` `add_comment` `set_status` `update_issue` `get_matrix` `project_summary` `issue_activity` `issue_stages`（工程の段階・§9-10） `issue_vcs`（PR・CI・マージの事実・§9-11） `guide` `next`（guide / next は §5-2）`assign_issue`（担当者・§9-2・`create_issue` / `set_status` / `update_issue` / `next` にも `assignee` 引数）、トークンの `issue_usage` `usage_missing` `usage_report` `list_usage_ledger` `add_usage_ledger`（§9-5）`list_usage_requests`、プロジェクト記憶の `list_memories` `get_memory` `write_memory`、連絡の `send_message` `read_inbox`、占有の `list_leases` `acquire_lease` `extend_lease` `release_lease` `break_lease`（§9-9）です。REST と同じ internal/service を呼ぶので、ルール・楽観ロック・権限・記録も同じです（`via=mcp`）。project は引数 → ヘッダ `X-Looptrack-Project` → 利用できるプロジェクトが 1 つならそれ、の順に決めます。エラーはツールの実行エラー（isError）で、文言は REST と同じです。`.mcp.json` の例: `{"mcpServers": {"looptrack": {"type": "http", "url": "https://example.com/looptrack/mcp", "headers": {"Authorization": "Bearer ${LOOPTRACK_TOKEN}", "X-Looptrack-Project": "<slug>"}}}}`。実際の Claude Code での確認は `deploy/dev/mcp-e2e.sh` で行います |
| edit / push | `edit` は `.claude/.looptrack-work/`（中に `.gitignore`）へ `<ID>.md`・`<ID>.base.md`・版番号を書きます。反映していない変更があれば、`--force` なしでは取り直しません。`push` は変更が無ければ何もせず、作業コピーを消します。409 のときは edit した時点からサーバの最新への差分を stderr に出し、最新版を `<ID>.server.md` に保存して exit 1 で終わります。差分を取り込んだら `push --rebase` で最新版に対して反映します。**作業コピーを取った後に付いたコメントはサーバ側が保持します**（全文更新のコメント節は、現在のコメントの先頭部分であればかまいません） |

### 1-4. リポジトリ構成

構成の一覧は [README.md](../../README.md) の「Repository layout」に載せました。要点は次のとおりです。

- サーバのコードは `cmd/looptrack`（`server.go`・`serve.go`・`admin.go`・`setup.go` ほか）と `internal/` にあります。HTTP は `internal/server` に REST・MCP・OAuth・画面をまとめています。
- クライアント（CLI・hook・init・usage の収集・report pdf）は `internal/client/` にあり、サーバと同じ `looptrack` の実行ファイルに入ります（§5-1）。
  **導入先に置くスクリプトは 1 つもありません**。実行ファイル 1 つだけで動き、別の処理系も bash も要りません。
- 配布では `kit/embed.go` が kit をサーバに埋め込みます（`GET /api/v1/dist`・§5-2）。AI 向けの使い方は `internal/guide` が組み立てます（共通規則は `internal/guide/common.md`）。
- 全プロジェクト共通の skill は `kit/core/skills/<名前>/` にあります（`issue`・`token-report`）。init が各プロジェクトの `.claude/skills/<名前>/SKILL.md` に置きます。
- 各プロジェクトへ配る hook / rules / skill の実体は `kit/core/`・`kit/loop/` です（§8・一覧は `kit/README.ja.md`）。
- 文書は `docs/AI-GUIDE.md`（AI からの使い方）・`docs/ADD-PROJECT.md`（プロジェクトを載せる手順）・`docs/projects/<slug>.md`（プロジェクト別の運用ルール）です。
- 比較テスト（往復一致・取り込み・ゴールデン）の入力には、合成フィクスチャ `internal/testdata/fixtures`（架空の 3 プロジェクト demo・sample・mini）だけを使います。
  実データはテストに持ち込みません。`internal/domain/testdata/golden.json` の記録と対になっています。片方だけを直さないでください。

## 2. データモデル

### 2-1. テーブル（MySQL 8.4 / utf8mb4）

Markdown で書いたイシューを取り込んでも、下のように分けて保存したものから元のバイト列に戻せます（往復一致・§2-2）。

| テーブル | 主な列 | 備考 |
| -- | -- | -- |
| `projects` | slug（一意）, prefix（一意）, width, name, description, sort_order, next_number, rules（JSON）, **archived_at**（NULL 可・`migrations/0004_projects_archived.sql`） | prefix / width は作成後に変更できません。表示名（name）だけは `looptrack project rename <slug> <表示名>` か管理画面（§3-1「プロジェクト管理」）で変えられます（管理者・`LOOPTRACK_DSN` の経路で `project create` と同じ。規則は `service.RenameProject` に置き、名前の検査は作成と同じ `store.ValidateProjectName`（空・空白だけ・255 文字超を拒否）。slug・prefix・width・採番には触れません）。`archived_at` はアーカイブ（画面の「削除」）の印で、**論理削除**です。行もイシュー・コメント・イベントも消さず（`deploy/grants.sql` は projects・issues に DELETE を与えず、comments・issue_events は追記だけのまま）、slug と prefix は一意のまま残るので使い回されません。値があると一覧と解決から外し（§3-1「一覧用と解決用」）、起票・更新・コメントを拒みます。管理者が NULL に戻せます（`looptrack project archive|unarchive <slug>`・管理画面。規則は `service.SetProjectArchived`） |
| `issues` | project_id, number, display_id（一意）, file_name（VARBINARY）, front_keys（JSON: 出現したキーの順序）, title, type, status, priority, parent（`''` 可・NULL と区別）, created / updated（CHAR(16)）, body_main（MEDIUMTEXT）, gap_nl, preamble（NULL 可）, trail_nl, version, closed_at, **assignee_user_id**（NULL 可・users への FK・マイグレーション 0008・§9-2） | 列挙値は CHECK 制約で縛ります。`version` は楽観ロックに使います。`assignee_user_id` は**サーバだけの項目**で、front_keys には入りません。取り込み・往復一致・ファイルモードには影響せず、表示のときだけ frontmatter に `assignee:` を差し込みます |
| `issue_values` | issue_id, field（labels / blocked_by / traces / refs）, pos, value | 順序を保ちます。**取り込みでは空白を含む値を分割しません**（書いてあるとおりに保つため）。キー自体が無いことは front_keys で表します。ID の項目（blocked_by / traces / refs）に空白区切りの値を新しく入れることはできません。取り込んだ既存の分は `looptrack repair-lists` で分割します（§2-3） |
| `issue_extra` | issue_id, key, value | `origin` など、モデルに無い frontmatter のキーです。位置は front_keys で持ちます |
| `comments` | issue_id, seq, ts（CHAR(16) 表示用）, created_at（DATETIME(6)・新規のみ実時刻）, author_user_id, via, content（MEDIUMTEXT・空可） | 並びは seq です。同じ分に 2 件以上あっても順序が決まります。**アプリ用の DB ユーザーには UPDATE / DELETE の権限を与えません**（append-only を DB の権限でも担保するため） |
| `issue_events` | issue_id, at（DATETIME(6)）, actor_user_id, token_id, via（cli/web/mcp/import）, session_id, kind, detail（JSON） | 全変更の監査ログで、鮮度ガードの判定元です |
| `issue_event_sessions` | event_id（PK・issue_events への FK）, user_id, session_id, snapshot_id（usage_snapshots への FK）, linked_at | MCP の操作を後から届いたスナップショットの会話に結んだ記録です（§6「MCP の操作を会話に結ぶ」・`migrations/0006_issue_event_sessions.sql`）。**アプリ用の DB ユーザーは SELECT・INSERT のみ**です（追記専用。SQLite はトリガで拒否します） |
| `users` | login, display_name, password_hash（argon2id）, totp_secret（暗号化）, totp_enabled, role（admin/member）, disabled_at | |
| `system_settings` | name（PK）, value, updated_at | システム全体の設定です。`two_factor` = `required` / `optional`（マイグレーション 0010） |
| `setting_changes` | at, name, old_value（空は未設定）, new_value, actor_user_id（NULL 可）, via（web / command / migration / cli / api / mcp）, note, ip | 設定の変更の記録です。**アプリ用の DB ユーザーは SELECT・INSERT のみ**です（追記専用）。撤去したゼロバグゲートの切り替えの記録（`zero_bug_gate:<slug>`）も、追記専用なのでそのまま残ります（§9-1「ゼロバグゲート（撤去済み・2026-09-20）」） |
| `project_members` | project_id, user_id, role（viewer / editor / admin） | 参加者だけが見られます（既定で非公開） |
| `api_tokens` | user_id, name, prefix, hash（SHA-256）, scopes, project_ids, expires_at, last_used_at, revoked_at | 平文は発行時に 1 回だけ表示します |
| `web_sessions` | id_hash, user_id, csrf_token, mfa_passed, **totp_verified**（0010）, persistent（`migrations/0008_web_sessions_persistent.sql`）, created_at, expires_at, last_seen_at, ip, user_agent | Cookie `looptrack_session`（Path=/looptrack, Secure, HttpOnly, SameSite=Strict）です。mfa_passed はログインの段階を終えたか、totp_verified はそのとき TOTP を入力したかを表します。期限は発行から 7 日で、無操作 12 時間でも切れます。persistent はログイン画面の「ログインしたままにする」で発行したセッションです。無操作では切らず、期限を最終アクセスから 400 日に延ばし続けます。400 日は Chrome が Cookie の期限を打ち切る上限です。延ばすのは最終アクセスの更新（5 分おき）と同じ時機で、そのとき Cookie も出し直します。TOTP の段の仮のセッション（10 分）もこの値を持ち、作り直すとき（TOTP の入力・登録と解除・パスワード変更）は元のセッションの値を引き継ぎます。定期の掃除は期限切れを消し、無操作 12 時間で消すのは persistent でないものだけです |
| `oauth_*` | clients（動的登録）, auth_codes（PKCE）, refresh_tokens（更新トークン・系列と対のアクセストークン・§3-2）, 発行トークンは api_tokens に kind 付きで保存 | MCP・CLI（login --browser）用です |
| `project_guides` | project_id（PK）, content（MEDIUMTEXT）, source, updated_at | プロジェクトの運用文書です（§5-2・マイグレーション 0005） |
| `mcp_connections` | id（発行した Mcp-Session-Id）, user_id, token_id, client_name, client_version, agent, protocol_version, project, user_agent, created_at, last_seen_at, closed_at | MCP の接続ごとの clientInfo です（§6・マイグレーション 0007）。30 日使われなければ消します |
| `agent_installs` | user_id + project_id + agent（一意）, source, files（JSON）, bundle_sha256, host, workspace, self_repo, first_at, reported_at, hook_at | 導入済み通知です（§6・マイグレーション 0007・`self_repo` は 0002） |

照合順序は `utf8mb4_bin` です。大文字小文字と末尾の空白を区別し、4 バイト文字もそのまま保ちます。

#### 二段階認証の設定（マイグレーション 0010）

決めていることは次の 3 つです。

1. 任意のときも TOTP を登録した利用者には確認コードを求めます。
2. 必須から任意への切り替えには操作する管理者の再認証が要ります。
3. 通常モードでの初回の決め方は管理コマンドの引数だけです。公開サーバに「最初の管理者になれる窓」を開けないためです（ローカルモードの初回設定は §3-3）。

| 項目 | 内容 |
| -- | -- |
| 値 | `system_settings.two_factor` = `required`（必須）/ `optional`（任意）です。**行が無い（未設定）ときは必須として動きます**（安全側） |
| 既定 | 利用者が 1 人以上いる DB にマイグレーション 0010 を当てると `required` が入り、`setting_changes` に via=migration で記録されます（安全側に倒します） |
| 初回 | 利用者 0 人の DB では未設定のままです。最初の利用者を作る `looptrack user add <login> --admin --two-factor required\|optional` は、`--two-factor` が無いか値が違うと**作らずに**指定方法を示して終了 1 で止まります（パスワードを聞く前に判定します）。2 人目以降に `--two-factor` を付けると拒否します（変更は下の経路で記録を残します） |
| 必須 | TOTP を登録していない利用者は、パスワードの後に登録画面へ送られます。登録するまで `mfa_passed` になりません |
| 任意 | TOTP を登録していない利用者は、パスワードだけで `mfa_passed`（`totp_verified = FALSE`）のセッションを得ます。画面・API・MCP の OAuth 認可画面のすべてで同じです。登録済みの利用者には確認コードを求めます。各自が `/looptrack/account` から登録（`/looptrack/account/totp`）と解除（`POST /looptrack/account/totp/disable`）ができます。解除はパスワードと確認コードで再認証し、必須のときは 403 です。登録・解除のたびに本人のセッションを全部破棄し、操作した画面のセッションだけ作り直します |
| 切替（画面） | `/looptrack/admin/security`（GET / POST）です。**管理者以外は 403** で、利用者管理の画面から辿ります。項目は `two_factor`・`password`・`code` です。**必須 → 任意**には操作者の再認証が要ります（パスワードと、TOTP 登録済みなら確認コードも）。失敗は `login_attempts` に `stage=reauth` で記録し、ログインと同じ回数制限をかけます。コードは使用済みのステップを進めます。任意 → 必須は再認証なしです |
| 切替（コマンド） | `looptrack settings two-factor` で表示と記録を、`looptrack settings two-factor required\|optional` で変更をします。サーバ上の操作なので再認証はありません。記録は via=command で、note に `SUDO_USER` を入れます |
| 任意 → 必須 | 切り替えのトランザクションで、`totp_verified = FALSE` のセッションと TOTP 未登録の利用者のセッションを DELETE します。加えて必須のときは、`sessionFrom` が `mfa_passed` でも `!totp_verified` か未登録の利用者のセッションを破棄して未ログインとして扱います。切り替えと同時に発行されたものや、DB を直接書き換えた場合もこれで止まります。再ログインで登録・入力を求めます |
| 変わらないもの | TOTP シークレットは変わりません（切り替えでは触らず、消えるのは本人の解除と管理者の TOTP リセットだけ）。アクセストークン（PAT・OAuth）の認証も変わりません（`bearer()` はセッションも設定も見ません） |
| 記録 | `setting_changes` に、誰が・いつ・どの値からどの値へ・経路・IP を残します。`/looptrack/admin/security` に新しい順に 50 件出します。サーバのログにも `admin` / `two_factor` を出します |
| 読まない設定 | 環境変数 `LOOPTRACK_REQUIRE_TOTP` は読みません。設定されていれば起動時に警告を出して無視します。二段階認証は DB の設定だけで決まります |

Markdown への復元規則（`internal/mdformat`）は次のとおりです。
`frontmatter（front_keys の順）` + `\n` + `body_main` + `"\n" × gap_nl` + `## コメント`
\+ （preamble があれば `\n\n` + preamble）+ 各コメント `\n\n### ` + ts（content があれば `\n\n` + content）
\+ 末尾改行を除去して `"\n" × trail_nl`。
区切りは「コードブロック外の最初の `## コメント`」と「コードブロック外の `^### \d{4}-\d{2}-\d{2} \d{2}:\d{2}$`」です。

実データの特徴（取り込むときに壊さないもの）:
- 本文とコメントの間の空行が 3 行 / ファイル末尾が `\n\n` / コメント欄冒頭の文章（preamble）/ コメント 0 件
- 日付だけのものや `##` の疑似コメントは、直前のコメントの content か preamble に含めたまま保ちます
- ファイル名が NFD のものや、title を変えて slug が合わなくなったもの。file_name は元のバイト列で保ちます
- 8 万バイトを超えるファイル（本文の列に MEDIUMTEXT が要ります）
- これらの形は合成フィクスチャ `internal/testdata/fixtures`（`generate.py` の出力）に意図して入れてあります。消えていないことは `internal/transfer` の `TestFixturesCoverage` が確かめます。フィクスチャ自体の検査を transfer に置くのは、`go test ./...` が testdata という名前のディレクトリを対象にしないからです。NFD のファイル名だけは git が NFC に揃えてしまうので、`internal/transfer` のテストの中で組み立てます

### 2-2. 取り込み・往復一致・書き出し

Markdown ファイルでイシューを管理してきたプロジェクトを、内容を失わずに載せ替えられるようにします。

- `looptrack import --root <repo>`: `config.json` → projects・`counter` → next_number・`open/` `closed/` → issues / values / extra / comments に取り込み、イベント `import` を残します。
- `looptrack verify --root <repo>`: 全ファイルを DB から Markdown に作り直し、バイト一致を確かめます（一致しなければ差分を出して非ゼロで終わります）。
  往復一致を確かめてから切り替えられるので、取り込みで情報が落ちていないことを機械で保証できます。
- 載せ替えはプロジェクト単位です。起票を止める → 最後の取り込み → verify → プロジェクト側の設定を API モードへ → hook・skill・案内の節を更新、の順に進めます。
- **載せ替えた後は DB が正本です**。Markdown への定期的な書き出しはしません。`looptrack export` でいつでも Markdown を書き出せるので、データは閉じ込められません。
  バックアップは DB のダンプで取ります。添付の本体はディスクにあるので、添付の置き場も控えます（§2-4）。`export` は添付も書き出しますが `import` は添付を運びません。
- アーカイブ済みのプロジェクト（`archived_at` が NULL でない）は `looptrack export` が既定で外します。`--archived` を付けるとそのプロジェクトも書き出します。
  `looptrack import` は取り込み先の slug がすでにアーカイブ済みなら拒否します（内容を差し替えると、アーカイブしたはずのプロジェクトが使える状態に戻ってしまうため）。

### 2-3. ID の項目の空白区切り

防ぎたいこと: `--refs 'NFR-SEC-003 NFR-SEC-004'` のような空白区切りが 1 要素のまま保存されると困ります。
`list --ref NFR-SEC-003` の逆引き・`ready` の blocked_by の判定・matrix の traces の突き合わせに出てこないからです。
ID の項目（blocked_by / traces / refs）は、どの経路でも 1 要素 = 1 ID を守ります。

入力の扱い（全経路）:

| 経路 | 扱い |
| -- | -- |
| REST・MCP（`POST /projects/{slug}/issues`・`PATCH` の項目指定・`create_issue`・`update_issue`） | blocked_by / traces / refs の要素が途中に空白（全角空白を含む Unicode の空白）を含めば、**400 で拒否します**（`service.cleanList`） |
| 全文の更新（`PATCH {markdown}` = CLI の edit → push） | 同じ項目に**新しく入った**空白入りの値を 400 で拒否します（`service.checkSpacedIDs`）。現在の値に既にあるもの（補正前の旧データ）は通します。本文だけを直す更新を妨げないためです |
| CLI | `new` は `--blocked-by` / `--traces` / `--refs` をカンマと空白の両方で区切って送ります（人がシェルで打つときは空白区切りが自然なため）。`push` は送る前に同じ検査をします（検査の無い古いサーバでも保存させないため） |
| labels | 対象外です。ラベルは名前なので、空白を含むものも正しい値です（例 `保守リスク再監査 対応`） |

分割でなく拒否にする理由:

1. カンマ・改行は既に 400 で拒否しているので（「複数の値は配列で指定」）、同じ扱いに揃います。
2. API・MCP の呼び出し側は配列を組み立てているので、空白入りの要素は呼び出し側の誤りです。黙って直すと誤りに気づけません。
3. 人がシェルで打つ CLI だけは空白区切りが自然なので、CLI 側で分けて送ります（サーバの規則は 1 つのまま）。

ID は空白を含みません（採番 ID・文書 ID ともに英数字とハイフン）。ID の項目に限れば、拒否しても正しい入力を失うことはありません。

取り込んだデータの補正（`looptrack repair-lists`）: クローズ済みの本文・項目は変更できないという規則（§4）の例外として、管理コマンドだけが補正します。
値の意味は変えず（`"A B"` → `["A", "B"]`）、逆引きから漏れるという保存形式の問題を直すだけだからです。経緯（本文・コメント・状態）は失われません。
新規に起票して参照し直す方法では、クローズ済みの refs が逆引きに出ない問題は直りません。

- 既定は dry-run です。`<slug> <ID> (<状態>) <項目>: [変更前] → [変更後]` とプロジェクト別・合計の件数を出すだけです。`--apply` を付けると書き込みます。
  対象の項目は `--fields` で選び、既定は `blocked_by,traces,refs` です。labels も指定できますが既定では触りません。slug を並べるとプロジェクトを限れます（省略すると全プロジェクト）。
- 分割は Unicode の空白で行い、分けた結果の重複は先に出たほうを残します（例 `["A B", "B"]` → `["A", "B"]`）。空白を含む要素が無い項目は触りません。
- 処理は 1 イシューずつで、行ロック → 計算し直し → 保存（版番号を進める）→ `issue_events` への記録の順です。記録は kind `repair_lists`・via `admin` で、detail は
  `{fields, before, after, status, reason}` です（append-only の監査記録で、コメントは足しません）。**updated は変えません**。利用者の更新ではないので、
  一覧の更新日時の順を乱さないためです。
- アプリ用の DB 利用者の権限（issues の UPDATE・issue_values の DELETE / INSERT・issue_events の INSERT）で動きます。
  運用中のサーバでは `looptrack repair-lists`（dry-run）→ 中身を確かめる → `looptrack repair-lists --apply` の順に実行します。
- マイグレーションでなくコマンドにした理由は 3 つです。dry-run で対象と差分を見せてから書けること・監査記録の主体（via admin）と理由を残せること・
  labels のように判断の要る項目を外せることです。スキーマの変更はありません（issue_events.kind に CHECK は無いため）。

### 2-4. 添付（エビデンスのファイル）

テストの結果をイシューに記録するとき、エビデンスのファイル（スクリーンショット・ログ・レポート）を添えられるようにします。
サーバ版とデスクトップ版の両方が対象です。Done の網（`verify.require_evidence`）の判定は §9-3 の「エビデンスの網」に、AI への指示の文面は §9-2 の「AI への案内」にあります。

それまでのテスト結果の記録（`service.RecordVerify`）は出力をマスクして 4,096 バイトに切り、`issue_events` の detail に残すだけでした。
全文はどこにも残らず、証跡はコメントにパスを書いて済ませていたのです。要求の本文も JSON だけで上限は 2MiB（`maxRequestBody`）でした。

#### 決めたこと

1. 本体はディスクに置き、メタデータは DB に置く。 DB に置けばバックアップは 1 系統で済みます。それでも DB のファイルが肥大するほうを重く見ました。
2. メタデータは追記専用で本体だけを管理者が消去できる。 秘密を誤って添付したときの逃げ道です。消去したことは `issue_events` に残します。
3. 上限は管理者の画面で設定する。 1 ファイルの上限（既定 20MiB）と 1 プロジェクトの上限（既定 1GiB）の 2 つです。
4. スキーマを足すので v1.0.0 の前に入れます。
5. AI に検証させるときはエビデンスを取って Looptrack に上げるよう指示が必ず届く経路を作る。 添付できるだけでは AI は使いません。
   経路は 1 つに頼らず、サーバが返す文面（MCP の案内文・`guide`・verify の計画の文面）と kit の rules・skill の両方に置きます。
6. エビデンスの無い検証で Done にしようとしたら拒否する。 プロジェクト別ルールの新しいキー `verify.require_evidence` の既定は入です。
   理由付きの上書きは通して記録に残し、切にしたプロジェクトでは注意だけを返します。
   対象は本文に検証コマンドがあるイシュー（`Rules.CheckVerify` が働くのと同じ範囲）で、いまの本文に対する最新の verify の記録に添付が 1 つも無ければ拒みます。
   記録そのものが無いときも拒否に含めます。添付できない旧版のクライアント（1.0.0-rc.5 まで）の利用者は、理由付きの上書きでしか Done にできなくなります。
7. 置き場が決まらなければ添付だけを使えなくする。 サーバは起動し、添付の API は「置き場が設定されていない」と返します。
   setup の対話と install.sh は置き場を既定で設定します。SQLite とデスクトップは DB の隣に自動で決まる。
8. install.sh の `--upgrade` の控えに添付の本体は含めない。本体は sha256 の名前で置いて上書きも移動もしません。DB だけが戻っても本体は残ります。
   どこからも指されなくなった本体は、整合の検査（`repair-attachments`）が報告します。
9. 上限は全プロジェクトで共通の 1 値。 プロジェクトごとには変えません。

#### データ

| テーブル | 主な列 | 備考 |
| -- | -- | -- |
| `attachments` | id, project_id, issue_id, sha256, size, filename, media_type, created_at, author_user_id, token_id, via | 添付 1 件が 1 行。**アプリ用の DB ユーザーは SELECT・INSERT のみ**（追記専用。SQLite はトリガで拒否） |
| `attachment_purges` | attachment_id, through_attachment_id, sha256, actor_user_id, via, reason | 本体を消去した記録。これも追記専用で、行を UPDATE して印を付ける形にはしない |

migrations は MySQL と SQLite の両方に足し（0007）、`deploy/grants.sql` は 2 つの表に SELECT・INSERT だけを与えます。
添付すると `issue_events` に kind=`attach`、消去すると kind=`attach_purge` が残ります。
上限の 2 つは `system_settings` に置き、変更は `setting_changes` に記録します（`two_factor` と同じ形）。値はリクエストごとに DB から読むので、変えれば再起動せずに次の添付から効きます。

本体のパスは `<置き場>/<sha256 の先頭 2 字>/<次の 2 字>/<sha256>` です。
置き場の中の `.tmp` に書いて fsync し、rename してからメタデータを入れる順です。既にある本体は上書きしません。
rename と fsync はトランザクションの前に済ませ、トランザクションは上限の判定と 1 行の記録だけにします（会話記録の追記と同じ形）。
記録に失敗したら、置いた本体がどこからも指されていなければ消します（消し方は下の `removeBlobGuarded`。消せなければ `repair-attachments` が拾う）。
同じ内容を 2 回添付すると本体は 1 つで行は 2 つになります。

消去では `attachment_purges` に 1 行を足してから、本体のファイルを消します。
本体を消すのは整合の検査と同じ `removeBlobGuarded` で、消去の後に別のプロセスの添付が同じ本体を置いて記録しようとしていれば本体を残します。
その添付の行は消去の後に記録されるので、行も本体もそのまま使えます。DB の行（消去済みにする範囲）はこの判定に左右されません。
送信が消去より前に始まり記録が消去の後になった添付もこれに当たり、消した本体と同じ内容が新しい添付として読めます。その添付も消すなら、もう一度消去します。
効くのは消去の時点で同じ本体を指していた添付すべてです（`through_attachment_id` まで）。読むと「消去済み」（`attachment_purged`）を返します。一覧には `purged` が立ちます。
秘密を消すための操作なので、同じ本体を指すほかの添付にも効くのが正しい形です。消去の後に同じ内容を添付し直したものは、消去済みに数えません。

1 ファイルの上限を超える添付（413・`attachment_too_large`）も、プロジェクトの上限（消去していない添付の size の合計）を超える添付（`attachment_quota`）も、本体とメタデータのどちらも残さずに拒みます。

#### 置き場

置き場は次の順で決まります（`service.AttachDirFromEnv`。サーバの更新の確認が状態のファイルを置く場所と同じ考え方）。

1. 環境変数 `LOOPTRACK_ATTACH_DIR`
2. `$STATE_DIRECTORY/attachments`（systemd の `StateDirectory`）
3. SQLite の DB と同じディレクトリの `attachments`

どれも無ければ添付は使えません（決めたことの 7）。MySQL でも本体はディスクに置きます。

| 動かし方 | 置き場 | 決め方 |
| -- | -- | -- |
| systemd（install.sh） | `/var/lib/looptrack/attachments` | install.sh が `.env` に `LOOPTRACK_ATTACH_DIR` を書く（入れるときと `--upgrade` のたび。既にあれば触らない）。`StateDirectory` の中なので `ProtectSystem=strict` のままで書ける |
| compose（setup） | ホストの `<dir>/data/attachments`（コンテナの `/data/attachments`） | setup の compose.yaml が `./data:/data` を入れ、`environment` に `LOOPTRACK_ATTACH_DIR` を書く。SQLite も MySQL も同じ |
| デスクトップ | `DataDir/attachments` | デスクトップ版が決める（`desktop.Paths.Attachments`） |

compose の置き場を `.env` に書かず compose.yaml に書くのは、volume と同じファイルに置くためです。
以前の setup が書いた MySQL の compose.yaml は `read_only` で書ける volume を持ちません。
そこに `.env` の置き場だけが入ると、volume の外を指したまま書けずに失敗します。compose.yaml に書けば、volume の無い compose.yaml は「置き場が無い」ままになります。

バックアップは DB と添付の 2 系統になります。手順の説明は `docs/server/DEPLOY.md` の「添付の置き場とバックアップ」です。
DB と置き場の食い違い（本体の欠け・どこからも指されない本体）は、管理者のサブコマンド `looptrack repair-attachments` が `repair-lists` と同じ形で調べます。
`--apply` が無ければ報告だけです。`--apply` はどこからも指されない本体を消しますが、書かれて 1 時間（`service.OrphanGrace`）以内のものは残します。添付の途中（rename の後・メタデータの前）の本体を消さないためです。
本体を消す手順は消去と同じく会話記録と同じ `removeBlobGuarded` です（下の「消去と保持期間」の「本体を消す順」）。指す添付と会話記録のチャンクを数えてから本体を `.tmp` へ rename して外します。続けて置いている添付の印を探し、指す行を数え直します。
印か行があるとき・触れられて `OrphanGrace` が経っていないときは本体を戻します。
添付の側は本体を置く前に印（`.tmp/inflight-<sha256>-…`）を作ります。印はメタデータを記録するトランザクションが終わってから消します。
同じ内容の本体が既にあると `placeBlob` は置くのを飛ばします。印が無ければ別のプロセスの検査が更新時刻を見た直後に本体を消すことがあり、記録した添付が無い本体を指します。
印は `OrphanGrace` より古ければ数えません。そのため添付も会話記録の追記と同じく、置いてから記録するまでを 10 分（`blobPlaceWindow`）に収め、越えたら記録せずに失敗します。
`repair-attachments` は本体を調べる前に `.tmp` を見て、外したまま残った本体と古い印を `repair-transcripts` と同じ規則で片付けます（`service.RecoverAttachmentLeftovers`。dry-run は数えるだけ）。

#### 経路

規則は `internal/service` の 1 か所（`attachments.go`）に置き、REST・CLI・MCP・Web はそれを呼びます。

- REST: 4 つの経路です（§4 の表）。
  - `POST /api/v1/issues/{id}/attachments` で添付します。本文はファイルそのものです。名前は `X-Looptrack-Filename`（UTF-8 をパーセントで符号化）で、形式は `Content-Type` で渡す。editor 以上。
  - `GET /api/v1/issues/{id}/attachments` は一覧でメタデータだけを返します。消去済みも `purged` を立てて載せる。
  - `GET /api/v1/attachments/{id}` は本体です。
  - `POST /api/v1/attachments/{id}/purge` は本体の消去で管理者だけ。本文は `{"reason": "…"}`。
  - 一覧と POST の応答の項目は `id`・`issue`・`project`・`filename`・`media_type`・`size`・`sha256`・`created_at`・`via`・`purged`・`url`・`inline` です。
    `inline` は本体の GET が画面の中に表示できる形で返るかを示します。画面はこれが真のものだけを画像として埋め込み、形式を自分で判定し直しません。
  - この経路だけ本文の上限を 1 ファイルの上限に合わせ、読み取りと書き込みの締切を 10 分に延ばします（配布物の送信の `binWriteWindow` と同じやり方）。
  - コメント（`POST /issues/{id}/comments`）と verify の記録（`POST /issues/{id}/verify`）は、本文の `attachments` に添付の ID を並べて付けます。付けた ID は `issue_events` の detail の `attachments` に残る。
- CLI: `looptrack issue attach <ID> <ファイル>...` が添付の ID を出します。`issue comment` と `issue verify` には `--attach <ファイル>`（繰り返せる）を足しました。verify には切る前の出力を全文添付する `--attach-output` も足しています。
- MCP: バイナリは受けません。AI は CLI で送って返った ID を `report_verify` か `add_comment` の `attachments` に渡す。`get_issue` は本文の末尾と構造化した結果の `attachments` に添付の一覧を載せます。
- Web: コメントのフォームでファイルを選ぶ・ドラッグ&ドロップする・スクリーンショットを貼り付けます。ドロワーに添付の一覧を出します。`inline` の画像はその場で表示する。
  管理者の画面 `/admin/attachments` に、上限の設定・使用量・本体の消去を置きます（`/admin/attachments/limits`・`/admin/attachments/{id}/purge`）。
- デスクトップ: 中のサーバが同じ画面を配るので、作るものはサーバ版と同じです。

権限の判定も `internal/service` の 1 か所です。一覧と本体を読むのは閲覧できる人です。添付は editor 以上、消去は管理者（利用者の役割 admin）が行います。
参加していない人には無いイシュー・無い添付と同じ 404 を返します。

#### 安全

- 画面の中で表示するのは png・jpeg・gif・webp だけで、申告した形式と本体の先頭から推した形式が一致するときに限ります（`service.AttachmentServeType`）。
  ほかは `application/octet-stream` と `Content-Disposition: attachment` で返します。画像を名乗る HTML をそのまま表示させないためです。
- 添付の経路のどの応答にも `Content-Security-Policy: sandbox; default-src 'none'` と `X-Content-Type-Options: nosniff` を付ける。認証の前に付けるので 401 にも付きます。
- 中身はサーバではマスクできません。CLI はテキストのファイルに検証の出力と同じ秘密の検査（`domain.FindSecret`）を当て、当たれば 1 件も送らずに止めます。止めた理由には行と規則の語だけを出し、値は出さない。
- gzip・zip・tar（中身の先頭で見分ける。gzip は `1f 8b`、zip は `PK\x03\x04`、tar は 257 バイト目の `ustar`。印の無い古い tar は拡張子が `.tar` のときだけ）は、CLI がメモリの中で展開し（標準ライブラリだけ。ディスクには書かない）、
  要素ごとに同じ検査を当てます（`internal/client/cli/attach_archive.go`）。止めた理由には書庫のパス・中のパス・行・規則の語を出します。
  展開するのは 2 重まで（tar.gz・zip や tar の中の .gz など）。上限は 1 つの添付につき展開後の要素の合計 64 MiB と要素 10,000 個です（要素がそれ自体書庫なら、その大きさは数えず中を数える）。
  読むときは残りの枠 + 1 バイトまでしか読まないので、申告の大きさを偽った書庫（zip bomb）でも枠より多くは確保しません。
  上限を超えたもの・壊れて読めないもの・3 重目の書庫は「検査できないので送らない」で止めます。検査していないものは送りません。
  そのほかのバイナリ（画像・PDF・xz・bzip2・7z など）はこれまでどおり中を見ずに送り、その限界を `issue attach -h` と利用者ガイドに書いています。
- 前段のプロキシにも本文の上限があります。nginx の `client_max_body_size` は既定で 1MB なので、1 ファイルの上限に合わせて広げる（`docs/server/DEPLOY.md`）。

#### 書き出し・取り込み

**往復で運ぶのは書き出しだけです。** `looptrack export` は添付のあるプロジェクトについて本体を `<out>/<slug>/attachments/<sha256>` に、目録を `<out>/<slug>/attachments.json` に書きます（`internal/transfer/attachments.go`）。
添付の無いプロジェクトには目録もディレクトリも書かないので、そうしたプロジェクトの書き出しはこれまでと同じ形です。

| 目録の欄 | 中身 |
| -- | -- |
| `format`・`project` | 目録の形の版（いまは 1）と slug |
| `attachments[]` | `id`・`issue`・`filename`・`media_type`・`size`・`sha256`・`created_at`（RFC 3339・UTC）・`author`（作者の login）・`via`・`purged`・`missing`・`file`（`attachments/<sha256>`。書き出さなかったものは空）・`refs` |
| `refs[]` | その添付を付けた記録。`kind`（`comment` か `verify`）・`comment`（イシューの何番目のコメントか。1 から）・`at` |

消去済みの添付は目録に載せますが本体は書きません。同じ本体を指す添付が何件あっても、本体のファイルは 1 つです。
置き場が決まっていない・本体が欠けている・本体が SHA-256 と合わないときは、その添付を `missing` として目録に載せます。書き出しは最後まで続けます。
そのうえで問題を `NG` の行で出して終了コードを 1 にします。欠けた書き出しを完全なものに見せないためです。
本体は写しながら SHA-256 を数え、合わなければ書きません。

`looptrack verify-files --root <out>` は目録を持つプロジェクトについて、書き出した本体のバイトが目録の SHA-256 と一致するかを確かめます。DB は要りません。
目録が `attachments/<sha256>` の外を指していれば読まずに `NG` にし、目録の `missing` も `NG` に数えます。
読むのは通常のファイルだけで目録の `size` までです。シンボリックリンク・ディレクトリ・デバイスと、大きさが目録と違う本体は読まずに `NG` にします（リンクをたどると書き出しの外のファイルを「一致」と数え、終わりの無いものでは止まらないため）。目録と本体のディレクトリでもリンクの先は読みません。

`looptrack import` は添付を運びません。 取り込むには作者の利用者・経路・コメントとの結び付き（`issue_events` の detail）を移し先の DB に作り直す必要があります。
`attachments.via` の CHECK も作者の外部キーも取り込みを想定していないので、DB の形を変えずにはできません。
目録があるプロジェクトを取り込むと、運ばなかったことを件数つきで 1 行出します（黙って捨てない）。
添付を含めた控えと移し替えは DB と置き場の 2 系統で取ります（`docs/server/DEPLOY.md` の「添付の置き場とバックアップ」）。

### 2-5. 会話記録の置き場（利用者ごと）

AI の生の会話記録（Claude Code の `<設定の置き場>/projects/<slug>/<sessionId>.jsonl` とその付属のファイル、Codex の rollout）を、
**同じ利用者の別の端末**へ運ぶための置き場です。運んだ記録は取り込んだ端末で **fork** して続きを読みます（同じ会話を 2 か所で続けることはしない）。
送る前の変換（パスの書き換え・秘密のマスク）・送り方・取り込み・hook・限界は §9-8 にあり、ここにはデータと置き場だけを書きます。
作業の文脈を要約で渡す §9-7 とは別のものです。要約はイシューのコメント（プロジェクトの全員に見える）で、こちらは本人にしか見えない生の記録です。

#### 添付（§2-4）との違い

本体を sha256 の名前でディスクに置き、メタデータを追記専用の表に置く作りは添付と同じです（書き込みの部品も共有する。下の「置き場」）。
違うのは、誰に見えるかと、どう増えるかです。

| 項目 | 添付（§2-4） | 会話記録 |
| -- | -- | -- |
| 見える人 | イシューを閲覧できる全員 | **持ち主だけ**。プロジェクトの管理者にも利用者の役割 admin にも、無いものと同じ 404 を返す |
| 結び付く先 | イシュー | 利用者。送ったときのプロジェクトも記録する（プロジェクト別ルールの判定と一覧の絞り込みのため。見える範囲は広げない） |
| 増え方 | 1 回の添付で 1 ファイル | 同じ記録に**追記**する（チャンクの連番と楽観ロック。会話は続く間ずっと伸びるため） |
| 中身の検査 | CLI が `domain.FindSecret` で止める（サーバは見ない） | CLI がパスを書き換え、文字列の値ごとにマスクする。サーバも値ごとに読み直し、読めない行や残った秘密があれば拒む（§9-8） |
| 消去 | 管理者（同じ本体を指す添付すべて） | 持ち主・保持期間の切れ（自動）・サーバの運用者（管理用のサブコマンド） |
| 上限 | 1 ファイル・1 プロジェクト | 1 チャンク・1 利用者・保持日数 |
| 置き場 | `LOOPTRACK_ATTACH_DIR` ほか | **別のルート**（`LOOPTRACK_TRANSCRIPT_DIR` ほか） |
| 書き出し（`looptrack export`） | 運ぶ | 運ばない（個人の記録で、プロジェクトの控えに入れるものではない） |

#### データ

| テーブル | 主な列 | 備考 |
| -- | -- | -- |
| `transcripts` | id, user_id, project_id, agent（`claude-code` / `codex`）, vendor_session_id（Claude の sessionId・Codex のスレッド ID。128 文字まで）, machine_label（64 文字まで）, origin_os（`linux` / `darwin` / `windows`）, agent_version（記録の中の版。64 文字まで）, created_at, token_id, via | 会話 1 つが 1 行。`(user_id, agent, vendor_session_id)` で一意。今の連番・ファイルごとの長さ・使用量は行に持たず、チャンクから数える（行を書き換えないため） |
| `transcript_chunks` | id, transcript_id, seq（1 から隙間なく）, file_key, file_kind（`jsonl` / `json` / `text`）, src_offset, src_length, line_count（行の数。`LINES` は MySQL の予約語なので `lines` にしない）, sha256, size, encoding（`identity` / `gzip`）, nonce, placeholders（JSON）, stats（JSON）, created_at, token_id, via | 追記 1 回分。`(transcript_id, seq)` で一意（楽観ロックはこの一意性で取る）。`file_key` は記録の置き場の中の相対パス（下）。`src_offset`・`src_length` は元のファイルの中の位置（伸ばす前の論理的なバイト数）。`sha256`・`size` は置いた本体（gzip ならその形）。`nonce` と `placeholders` はパスの書き換えの印（§9-8）で、**元の絶対パスはサーバに送らない** |
| `transcript_purges` | id, transcript_id, through_chunk_id, cause（`owner` / `retention` / `operator`）, at, actor_user_id（保持期間の切れは NULL）, via, reason | 本体を消した記録（保持期間の切れは via が `system`）。`through_chunk_id` 以下のチャンクが消去済みになる（添付の `through_attachment_id` と同じ考え方）。消去の後に同じ会話を送り直したチャンクは数えない |
| `transcript_locks` | user_id | 追記と消去を利用者ごとに 1 つずつにするためのロックの行（§9-8「送る」）。値は書き換えず、`FOR UPDATE` で握るだけ。最初の追記・消去の前にトランザクションの外で作る。`users` への外部キーは置かない（子の行を足すたびに親の行へ共有ロックが掛かり、`users` の更新を待たせるため。利用者の行は消さない） |

- `transcript_locks` を除く 3 つは**追記専用**です。マイグレーションは MySQL と SQLite の両方に次の番号で足し、SQLite は添付と同じく `append_only_unlock` を見るトリガで UPDATE・DELETE を拒みます。
  `deploy/grants.sql` は 3 つの表に SELECT・INSERT だけを与えます。`transcript_locks` には SELECT・INSERT・UPDATE を与えます（MySQL の `FOR UPDATE` は UPDATE の権限を要る）。
- **`file_key`** は端末の名前を含まない相対パスです。Claude は `projects/<slug>/` からの相対（`<sessionId>.jsonl`・`<sessionId>/subagents/<名前>`・`<sessionId>/tool-results/<名前>`）、
  Codex は `sessions/` からの相対（`<年>/<月>/<日>/rollout-…jsonl`）です。`..`・絶対パス・制御文字・255 バイト超は 400 で拒み、agent ごとに許す形（正規表現）に合わないものも拒みます（`transcript_file_key`）。
  Claude の形はその記録の `vendor_session_id` の下に限ります（ほかのセッションの名前は拒む）。読み方（`file_kind`）も形から決めます（`<sessionId>.jsonl` と `subagents/*.jsonl` は `jsonl`・`subagents/*.json` は `json`・`tool-results/*` は `text`・Codex は `jsonl`。`service.TranscriptFileKind`）。
  Codex は `history_base` がたどる元の rollout のスレッド ID が違うので、名前の中のスレッド ID は縛りません。
- **今の連番**は `MAX(seq)`、**ファイルごとの送った長さ**は最後の消去より後のチャンクの `src_offset + src_length` の最大、**利用者の使用量**は消去していないチャンクの `size` の合計です。
- `stats` はクライアントが数えた件数だけ（書き換えた値の数を欄の種類ごとに・マスクした値の数を規則の語（`SecretFinding.Label`）ごとに・書き換えなかった絶対パスの数）。値は入れません。
  規則の語は `domain.MaskSecrets` をかけた形（`password=***`・`Bearer ***`）で送ります。語そのもの（`password=…`）が秘密の規則に当たり、サーバの `stats` の検査（下の 3）に拒まれるためです（実サーバに対する CLI のテストで見つけた。マスクした形は `FindSecret` に当たらない）。

#### 置き場

本体のパスは添付と同じ形 `<置き場>/<sha256 の先頭 2 字>/<次の 2 字>/<sha256>` で、書き込みも同じ順（置き場の中の `.tmp` に書いて fsync → rename → メタデータ）です。
書き込みの部品（`internal/service/attachments.go` の `writeAttachTemp`・`placeAttachBody`・`AttachmentBodyPath`・`syncDir` と、
整合の検査の `CheckAttachments`・`RemoveOrphanBodies` の置き場を歩く部分）は、ルートを引数に取る形に切り出して添付と会話記録で共有します
（`internal/service/blobstore.go` の `writeBlobTemp`・`placeBlob`・`blobBodyPath`・`syncDir`・`walkBlobs`・`removeOrphanBlobs`。添付の 4 つの名前はこれを呼ぶ薄い包みとして残す）。

**ルートは添付と分けます。** 添付の整合の検査（`looptrack repair-attachments --apply`）は、添付の表から指されない本体を消します。
同じルートに会話記録の本体を置くと、それを「どこからも指されない本体」として消してしまいます。逆も同じなので、会話記録には別の検査
（`looptrack repair-transcripts [--apply]`。`repair-attachments` と同じ形で、`service.OrphanGrace` も同じ）を置きます。
2 つのルートの一方がもう一方の中にあるとき（同じ場所を含む。`service.BlobRootsNested`）は、サーバは起動時に会話記録の API を使えなくし、理由をログに残します（片方の検査がもう片方の本体を消さないように）。
service の側でも会話記録の操作のたびに同じ判定をし（`transcriptRoot`）、`repair-transcripts` も何も見ずに止めます。
加えて、どちらの検査も消す直前に添付の表と会話記録の表の両方を引き直し、どちらかから指されている本体は消しません（以前の設定で同じ場所に置いた本体が残っていても消さない）。

置き場は次の順で決まります（`service.AttachDirFromEnv` と同じ考え方の別の関数 `service.TranscriptDirFromEnv`）。

1. 環境変数 `LOOPTRACK_TRANSCRIPT_DIR`
2. `$STATE_DIRECTORY/transcripts`
3. SQLite の DB と同じディレクトリの `transcripts`
4. デスクトップ版は `DataDir/transcripts`（`desktop.Paths.Transcripts`。`Attachments` と並べた）

どれも無ければ会話記録の API は「置き場が設定されていない」を返し、ほかは動きます（添付の決めたことの 7 と同じ）。
install.sh・setup の compose.yaml は添付と同じやり方で置き場を書きます（systemd は `.env` に `LOOPTRACK_TRANSCRIPT_DIR='/var/lib/looptrack/transcripts'`、
compose は compose.yaml の `environment` に `LOOPTRACK_TRANSCRIPT_DIR: /data/transcripts`）。install.sh の `--upgrade` の控えに本体は含めません。
**バックアップは DB・添付・会話記録の 3 系統になります**（`docs/server/DEPLOY.md`）。

同じ内容の本体は 1 つにまとまりますが、チャンクごとに nonce が違う（§9-8）ので、別の会話や別の利用者のチャンクが同じ本体を指すことは事実上ありません。
それでも消去は、同じ本体を指す消去していないチャンクが残っていれば本体を消しません（添付と違い、ほかの利用者の記録を巻き込まないため）。

#### 上限と保持期間

`system_settings` に置き、変更は `setting_changes` に記録します（添付の上限の `store.SetAttachLimitTx` と同じ形）。値は要求ごとに DB から読みます。

| 設定名 | 既定 | 意味 |
| -- | -- | -- |
| `transcript_max_chunk_bytes` | 32MiB | 1 チャンクの**伸ばした後**の大きさ。サーバが検査のために伸ばすので、圧縮した大きさではなくこちらで縛る（gzip の爆弾を防ぐ） |
| `transcript_max_user_bytes` | 2GiB | 1 利用者の、消去していないチャンクの `size` の合計 |
| `transcript_retention_days` | 90 | 最後のチャンクからこの日数が経った会話の本体を消す（0 は無期限） |

管理者の画面（`/admin/transcripts`）に、上限の設定と利用者ごとの使用量（バイト数と会話の数だけ。中身・題名・ファイル名・セッション ID は出さない）を置きます。
上限は MiB、保持日数は日（0 は無期限）で入力し、変更は `setting_changes` に残します（規則は `service.SetTranscriptLimits`・`service.TranscriptOverview` で、管理者だけ）。
画面に消去の操作は置きません（消すのは持ち主と、運用者の `purge-transcripts`。管理者の画面の注記に、その実際の書き方を載せます）。

#### 見える人と見えない人（利用者に約束すること）

- API・CLI・Web から読めるのは**送った本人だけ**です。プロジェクトの管理者にも、サーバの管理者（利用者の役割 admin）にも見えません（無いものと同じ 404）。
- **暗号化はしません。サーバの運用者（サーバのディスク・DB・バックアップを読める人）は中身を読めます。** 置き場の本体は、マスクとパスの書き換えの後の平文の JSONL です。
- 会話記録には、AI が読んだファイルの中身（ソースコード・`CLAUDE.md`・コマンドの出力）がそのまま入っています。送ることは、それらをサーバに置くことです。
- 秘密のマスクは `domain.MaskSecrets` の規則に当たるものだけです。規則に当たらない秘密（形の決まっていない値・顧客の情報）はそのまま残ります。
- 消去は本体のファイルを消します。メタデータ（ファイルの相対パス・大きさ・sha256・件数・時刻）は追記専用の表に残ります。バックアップに入った本体は、バックアップの側で消すまで残ります。
- この約束は利用者ガイド（`docs/guide` と `docs/guide/ja`）にも同じ文で書きます。

## 3. 認証と権限

### 3-1. アカウント設定・利用者管理

各利用者が CLI 用のトークンを自分で発行・失効できるようにして、サーバ上の管理コマンドを使わずに済ませます。イシューの画面は閲覧のみです。

| 項目 | 内容 |
| -- | -- |
| 画面 | `/looptrack/account`（全利用者）と、`/looptrack/admin/users`・`/looptrack/admin/users/<login>`（管理者のみ・ほかは 404）です。ハブとボードのヘッダから辿れます |
| 変更の方式 | すべて POST です。`web()` が TOTP 済みのセッションと CSRF を検査し、違えば 403 で何も変えません。結果は同じ画面を描き直し、メッセージで伝えます。スクリプトは使いません（CSP） |
| パスワード変更 | 現在のパスワードで再認証します。argon2 の同時実行枠を使います。失敗は `login_attempts` に `stage=reauth` で記録し、ログインと同じ回数制限をかけます。成功したら全セッションを破棄し、操作した画面のセッションだけ作り直します |
| トークン発行 | 用途（必須・255 文字まで）と有効日数（30 / 90 / 180 / 365）を指定します。平文は発行した POST の応答にだけ出し、DB にはハッシュと先頭 12 文字を置きます。無期限にできるのは管理コマンド（`looptrack token create --days 0`）だけです |
| login の案内 | ブラウザでのログインと、発行したトークンを貼る login のコマンドは、setup が置いた looptrack の絶対パス（`"$HOME/.local/bin/looptrack"`・Windows は `& (Join-Path $env:LOCALAPPDATA 'Programs\looptrack\looptrack.exe')`）に `--url` を付けて示します。サーバは利用者の OS を知らないので、配っている OS ごとに両方を並べます。組み方は setup の手順と同じ（`goSetup.run`）で、配布ディレクトリにどの OS 向けも無ければ PATH の `looptrack` です |
| 失効 | 一覧には PAT と OAuth の両方が出ます。`user_id` の条件つきの UPDATE で失効させるので、他人の ID や失効済みのものは 404 で何も変えません。OAuth のアクセストークンを失効させると、対の更新トークンも使えなくなります（§3-2） |
| 利用者管理 | 追加（ログイン名は英数字と `. _ -`・初期パスワード・役割 admin / member）・役割の変更・無効化 / 有効化・パスワードの再設定・TOTP のリセット・プロジェクト権限（viewer / editor / admin / 解除）・トークンの失効ができます。無効化するとセッションを破棄し、トークンも認証時に利用者の無効を見て 401 にします |
| パスワードの自動生成 | 管理者は追加と再設定で、入力の代わりに自動生成を選べます（フォームの `generate`・管理コマンドの `looptrack user add\|passwd <login> --generate`）。規則は `auth.GeneratePassword` の 1 か所にあり、画面とコマンドはこれを呼びます。`crypto/rand` から 56 文字（読み違えやすい `0 O o 1 l I` と記号を除く）を一様に選び、長さは `auth.GeneratedPasswordLen`（20）で `auth.MinPasswordLen` 以上です。平文は生成した POST の応答に直接描き、リダイレクトの URL・フラッシュの cookie・ログ（`password_generated=true` だけを出す）には載せません。応答には `Cache-Control: no-store` を付けます。コマンドは保存の後に標準出力へ 1 回だけ出します。DB に置くのはハッシュだけです。生成を選んだときは入力欄の値を使いません |
| 自己防衛 | 管理画面から自分自身の役割変更・無効化・TOTP リセット・パスワード再設定はできません（自分のパスワードはアカウント設定で変えます）。有効な管理者が 0 人になる変更も拒否します |
| 記録 | 管理操作とトークンの発行・失効は、サーバのログ（JSON）に操作者・対象・操作を出します。秘密は出しません |
| 初回 | 最初の管理者だけは、サーバ上で `looptrack user add … --admin --two-factor required\|optional` を実行して作ります。二段階認証を必須にするか任意にするかもここで決めます（§2-1「二段階認証の設定」・DEPLOY.md） |
| 判断の依頼の知らせ | `/looptrack/account` で Webhook の送り先を設定・消去します（`POST /looptrack/account/notify`。項目は `url` と、消すときの `clear`）。検査は `service.SetNotifyWebhook` の 1 か所で、画面は URL の host だけを出します（§9-12「人への知らせ」） |
| 二段階認証 | `/looptrack/account` に登録の状態と、任意のときの登録・解除があります。`/looptrack/admin/security`（管理者のみ・ほかは 403）で必須 / 任意の切り替えと変更の記録を扱います。詳しくは §2-1「二段階認証の設定」を見てください |
| プロジェクト管理 | `/looptrack/admin/projects` です（管理者のみ・ほかは 404・メニューの「プロジェクト管理」から開く）。全プロジェクトを並べ、各プロジェクトの参加者と役割・自分が参加しているか・「開く」（`/looptrack/p/<slug>/`）を出します。付与・変更・解除は `POST /looptrack/admin/projects/<slug>/member` で行います。項目は `login`・`role`（空なら解除）と、代わりの担当者を示す `replacement` です（§9-2「参加を外すときの担当」）。利用者の画面の「プロジェクト権限」（`POST /looptrack/admin/users/<login>/member`）と同じ関数（`setProjectMember`）を通るので、結果は同じです。表示名の変更は `POST …/projects/<slug>/rename`（`name`。`service.RenameProject`）、アーカイブ（画面の「削除」）は `POST …/projects/<slug>/archive`（確認のため `confirm` に slug をそのまま入れさせ、違えば 400）、戻すのは `POST …/projects/<slug>/unarchive` です（どれも `service.SetProjectArchived` / `RenameProject` を呼ぶだけで、規則は service に置きます。管理者以外は 403）。アーカイブ済みのプロジェクトは参加者の欄を出さず、下の「アーカイブしたプロジェクト」に名前・slug・接頭辞と「戻す」だけを並べます。画面はサーバ側で描きます（JS なし・CSP）。既定で切の機能がどのプロジェクトでも切なら、一覧の上にその知らせと入れ方を出します（§5-1「既定で切の機能の知らせ」） |
| プロジェクト権限と自己防衛 | プロジェクト権限は、一覧に出るプロジェクトとそこでの役割を決めます。**管理者も、参加している（行がある）プロジェクトではその役割で動きます**（viewer なら読むだけ）。**行が無いプロジェクトは閲覧のみ**です（役割 viewer 扱い）。プロジェクトの役割によらず管理者に書かせると、viewer で参加している管理者が自分の参加を外すだけで書けてしまうからです。書きたいときは、自分をここで editor / admin として参加させます（自分自身の参加・役割も変えられます）。`/looptrack/admin/*` の管理操作はプロジェクト権限に左右されません（利用者の役割 admin だけで判定します）。利用者の役割（admin / member）と無効化には自己防衛があります（自分には使えず、有効な管理者を 0 人にしません） |

#### 一覧用と解決用

一覧に出るものと slug を指定して解決できるものを分けます。管理者は全プロジェクトを読めますが、一覧に出すのは参加している分だけです。
一覧は AI の作業場所を選ぶためのものなので、参加していないものを並べても選べないからです。
参加しているプロジェクトを解決したときの役割は、管理者でも `project_members` の値です。参加していないプロジェクトでは viewer（閲覧のみ）になります。

**読み取りは全件、書き込みは参加（editor / admin）を要します。** 参加なしで管理者に書かせると、viewer で参加している管理者が
自分の参加を外すだけで書けてしまうためです。管理の操作（`/looptrack/admin/*` の参加者・役割の変更）はプロジェクトの役割に左右されません。
書きたい管理者は自分を参加させてください。

| 用途 | 関数 | admin の利用者 | member の利用者 |
| -- | -- | -- | -- |
| 一覧（ハブ・`GET /api/v1/projects`・MCP `list_projects`・MCP の既定プロジェクト） | `store.MemberProjects` | 参加分・役割は `project_members` の値 | 参加分 |
| 解決（slug・ID を指定した操作: `/looptrack/p/<slug>/`・`/api/v1/projects/<slug>/…`・`/api/v1/issues/<id>`・`activity`・CLI の `LOOPTRACK_PROJECT`・MCP の `project` 引数と ID） | `store.AccessibleProjects` | 全件です。役割は `project_members` に行があればその値、無ければ viewer です（`store.NonMemberAdminRole`） | 参加分 |

アーカイブ済みのプロジェクト（`projects.archived_at` が NULL でない）は、どちらにも出しません。外すのは `store.UserMemberships` と `store.AccessibleProjects` の 1 か所です。
利用者の役割にかかわらず管理者の `?all=1` も同じです。そのプロジェクトは一覧（ハブ・REST・MCP・ログイン済みの CLI）に出ず、slug・ID を指定した
閲覧・書き込みは「見つからない」（404）になります。書き込みは service の入口（起票の `Create` と、既存イシューを変える `mutate`。
コメント・状態・担当・編集・検証の記録・補正がここを通る）でも、DB から読み直した `archived_at` で拒みます（`Rejected`・`project_archived`）。
一覧の解決を通らない呼び出し（サーバ側の管理コマンド）にも効かせるためです。全件を見るのは管理画面（`store.ListProjects`）と、
書き出し・補正の全件指定だけです。補正の全件指定はアーカイブ済みを外します。

- `GET /api/v1/projects?all=1`（`true` も可・`0` / `false` / 無しは既定）: 管理者だけが使えます。全プロジェクトを返し、参加していないものは
  `role: "viewer"`・`member: false` です（解決の役割と同じ）。管理者以外が付けると 403 `forbidden` になります。黙って参加分を返すと、呼び出し側が「全件」と取り違えるからです。
  それ以外の値は 400 です。プロジェクト管理の画面は同じデータをサーバ側で組み立てます（`ListProjects` + `AllMembers`）。
- 一覧と `GET /api/v1/projects/<slug>` の各プロジェクトには `member`（参加しているか）を付けます。`<slug>` の `role` は解決の役割です。
  管理者が viewer で参加していれば viewer、参加していなければ viewer・`member: false` になります。
- 一覧の各プロジェクトには `attention`（人の対応が要る数）も付けます。`decisions` は回答待ちの判断の依頼（受信箱に並ぶ全員分）、`in_review` は In Review のイシュー、
  `feedback` は未応答のフィードバックの数です。数えるのは一覧に出るプロジェクトだけで、権限の無いものは含みません。読めなかったときは `attention` を付けず、一覧は返します。
- 権限の判定は `store.AccessibleProjects` の 1 か所で行います。画面（`/looptrack/p/<slug>/` の `can_edit`・担当の変更・レポート作成依頼）・REST
  （`resolveProject` / `resolveIssue` → `canWrite`）・MCP（同じ関数）・CLI（`LOOPTRACK_PROJECT` は REST に渡るだけ）が、すべてここの役割を使います。
  `/looptrack/admin/*` はプロジェクトの役割を見ません（利用者の役割 admin だけを見ます）。
- MCP: `project` 引数も `X-Looptrack-Project` も無いときは参加しているプロジェクトが 1 つならそれを使います（管理者も参加分で数えます）。
  0 件か複数なら「project を指定してください（参加しているプロジェクト: …）」を返します。`list_projects` は参加分だけで、全件を出す引数は設けません。
  AI の作業場所を選ぶためのものだからです（全件は画面か `?all=1` で見ます）。
- CLI: `LOOPTRACK_PROJECT` はそのまま解決に使います。参加していない slug も管理者なら読め、参加していれば `project_members` の役割になります。`config` は参加していないときに
  「注意: このプロジェクトには参加していません（閲覧のみ。書くには…参加させてください）」を出し、`--json` に `member` を足します。
  文面はサーバが返す役割で分けるので、CLI だけを先に更新しても誤った案内にはなりません。

### 3-2. CLI のブラウザログインと更新トークン

CLI のログインに要る人手を 2 つだけにします。**AI が実行する `looptrack issue login --browser` と、利用者のブラウザでのログイン・承認**です。
`/account` で発行したトークンを CLI に貼り直す作業が無くなります。
MCP 用の OAuth 2.1（認可コード・PKCE・承認画面・`api_tokens` の kind=oauth）をそのまま使い、別の認可コードの発行経路は作りません。
トークンの保存は §1-3 の「API モードの詳細」の「トークン」の行のとおりです。`/me` で検証してから `credentials.json` に 0600 で書きます。トークンは CLI のプロセスとサーバの間の HTTP の本文だけを通ります。

#### 流れ（`looptrack issue login --browser [--url URL]`）

1. 認可サーバのメタデータ（`<URL>/.well-known/oauth-authorization-server`）の `grant_types_supported` に `refresh_token` が無ければ、
   「サーバの更新が必要」と出して終えます。更新トークンを持たないサーバでは、この流れが成り立たないからです。
2. `127.0.0.1` の空きポートで待ち受けます（1 回だけ・5 分で打ち切り）。戻り先は `http://127.0.0.1:<port>/callback` です。
3. クライアントは初回だけ動的登録をします（`/oauth/register`・名前は「looptrack（<ホスト名>）」・grant は authorization_code と refresh_token）。
   `client_id`（秘密ではありません）は credentials.json の URL ごとの項目に控え、以後は使い回します。打ち切りになったときは控えを消します。
   サーバに無い client_id で承認画面が出ない場合に、次の実行で登録し直すためです。
4. ブラウザで `/oauth/authorize` を開きます（開けない環境のために URL も表示します）。state は 32 バイトの乱数、PKCE は S256 です。
   `resource` は REST API の基点（`<URL>/api/v1`）です。利用者は既存のログイン（ID / パスワード + TOTP）と承認画面を通ります。
5. コールバックは `GET /callback` だけを受けます（ほかのパスは 404）。state が違えば 400 で拒否して待ち続けます（比較は定数時間）。
   ブラウザには「閉じてよい」だけを返し、要求の記録（URL に認可コードを含む）は出しません。`error`（access_denied など）なら理由を出して終えます。
6. `/oauth/token` で code と code_verifier を引き換え、`/me` で確かめます。そのうえで credentials.json（0600・ディレクトリは 0700）に
   `{token, refresh_token, expires_at, client_id, login}` を保存します。出力は「ログイン: <利用者名>（URL）。…に保存しました」だけです。

`login --url`（トークンを貼る方式）はブラウザの無い環境のために残しています。保存の形は同じです。
ブラウザを使う方式は `--browser` を明示して選びます。既定にすると既にある手順の意味が変わってしまうからです。`config` は利用者名（`/me`）も出します。

#### サーバの変更

| 項目 | 決定 |
| -- | -- |
| 戻り先の照合 | RFC 8252 §7.3 に合わせ、**ループバック（`127.0.0.1` / `::1` / `localhost`）の http だけはポート番号を問いません**。ホストの表記・パス・問い合わせは登録と同じでなければならず、利用者情報とフラグメントは認めません（`localhost` と `127.0.0.1` は別物として扱います）。https とループバック以外は完全一致のままです。承認画面の CSP（form-action）は、実際の戻り先（ポートつき）を許します。引き換えのときの redirect_uri は、認可のときの値（ポートつき）と完全に一致しなければなりません |
| resource | MCP の URL（`…/mcp`）に加えて、REST API の基点（`…/api/v1`）も受け付けます。省略もできます。認証はトークンの宛先を見ないので、どちらのトークンも REST・MCP の両方で通ります |
| 更新トークン | `refresh_token` grant を足します。認可コードの引き換えでも更新でも、アクセストークンと更新トークン（`imr_` + 乱数 30 バイト・平文は保存しない）の組を発行します。登録時の grant_types によらず発行します。メタデータの `grant_types_supported` に `refresh_token` を載せます |
| 入れ替え（rotation） | 更新のたびに、使った更新トークンを使用済みにして対のアクセストークンを失効させます。そして同じ系列（`family_id`）の新しい組を発行します（1 トランザクション・行ロック）。アカウント画面に出る有効なトークンは、系列ごとに常に 1 つです |
| 再利用の検知 | 使用済みの更新トークンがもう一度出されたら漏えいとみなします。**系列の更新トークンと系列で発行したアクセストークンをすべて失効**させ、invalid_grant を返します（失効はコミットして残します）。client_id が違うだけでは系列を止めません。ほかのクライアントの値の誤用で、利用者の系列を止めないためです |
| 失効との連動 | 更新トークンは対のアクセストークン（`access_token_id`）を持ちます。アカウント画面や管理画面でそのアクセストークンを失効させると、更新トークンも使えなくなります（出されたら系列ごと失効させます）。利用者を無効化しても使えません |
| 期限 | アクセストークンは 30 日です。**更新トークンは発行から 90 日で、使うたびに入れ替わって新しい値の 90 日が始まります（上限は設けません）** |
| テーブル | `oauth_refresh_tokens`（マイグレーション 0012）: `token_hash`（SHA-256・一意）・`family_id`・`user_id`・`client_id`・`access_token_id`・`scope`・`resource`・`expires_at`・`used_at`・`revoked_at`。アプリ用ユーザーは SELECT・INSERT・UPDATE を持ちます（行は消さない・件数は利用者 × 端末 × 30 日ごとに 1 行程度） |
| MCP クライアント | 同じ更新トークンを使えます。Claude Code は登録時に refresh_token を含めます。更新に対応したクライアントは、期限が切れると自動で取り直します |

期限の理由: 狙いは「利用者がトークン切れを意識しないで済むこと」です。CLI は期限の前と 401 のときに自動で更新するので、
アクセストークンの期限は利用者から見えません。更新トークンは使うたびに延びるので、**90 日のあいだに一度でも使う端末は切れません**。
上限（例: 1 年で必ず再ログイン）を設けないのは、定期的な再ログインが生まれるからです。代わりに止める手段を 3 つ持ちます。
アカウント画面での失効（一覧の「looptrack（ホスト名）」を失効させると、対の更新トークンも止まります）・利用者の無効化・再利用の検知です。
90 日という期限は使わなくなった端末（持ち出し・廃棄）に残った値が自然に無効になるまでの長さです。アクセストークンの既定の有効日数とも揃えてあります。
アクセストークンを 1 時間のように短くしても、ファイルが漏れた場合の防御にはなりません。credentials.json には更新トークンも並んで置かれるからです。

#### CLI の自動更新

| 項目 | 決定 |
| -- | -- |
| 対象 | credentials.json から取ったトークンのうち、`refresh_token` と `client_id` が控えてあるものです（`LOOPTRACK_TOKEN` と呼び出し側が明示したトークンは対象外） |
| 期限前 | 控えた `expires_at` まで 1 日を切っていたら、要求の前に取り直します（失敗しても今のトークンで続けます） |
| 401 | 保存した更新トークンで取り直し、credentials.json を書き換えて要求を 1 回だけやり直します。SessionStart の summary と導入済み通知もこの経路を通ります |
| 同時実行 | フックと Bash が同時に走ると、同じ更新トークンを 2 回出してしまいます。するとサーバが再利用とみなして系列を止めます。そこで `credentials.json.lock` の排他ロック（fcntl）の中で読み直し、**ほかのプロセスが先に取り直していればその値を使います**（fcntl の無い環境ではロックしません） |
| 失敗 | 更新トークンが期限切れか失効（invalid_grant）なら控えから消し、「ログインの有効期限が切れました（…）（… login --browser でログインし直してください）」で終えます。接続できないときは消しません |
| 互換 | 更新トークンの無い応答（古いサーバ）も、そのまま保存して使えます。新しいキーは credentials.json の中だけにあり、API に送る項目は増えません |

#### 安全（受け入れ条件との対応）

- 待ち受けは `127.0.0.1` だけです（`localhost` の名前解決や、全インタフェースでは待ちません）。state の検証もあります（`internal/client/cli/login_test.go`）。
- トークンはコマンドの引数・標準出力・ログ・例外のメッセージに出ません。コールバックの要求の記録も出しません（同上・`internal/server/cli_login_test.go`）。
- credentials.json は 0600 です（書き換えは一時ファイルからの置き換え）。グループや他者が読める権限なら読み込みを拒否します。
- サーバ側ではループバックのポートの照合・https の完全一致・resource・更新の入れ替え・再利用の検知・失効との連動・期限を確かめています（`internal/server/oauth_refresh_test.go`）。

#### 採らなかった案

| 案 | 理由 |
| -- | -- |
| `login` の既定をブラウザにし、貼る方式を `--token` にする | 既にある手順の意味が変わるからです（`--browser` を明示して選ぶ形にしました） |
| CLI 向けだけ無期限のトークン | 失効の手段が画面だけになり、使わなくなった端末の値が残り続けます。更新トークンの 90 日（使えば延びる）で同じ使い勝手になります |
| 更新トークンの絶対期限 | 定期的な再ログインが生まれます（上の「期限の理由」）。止める手段は失効・無効化・再利用の検知で足ります |
| 再利用の猶予時間（直前の値を数秒だけ許す） | 検知が弱くなります。CLI はロックで同時の更新を防ぎます |
| 待ち受けを `localhost` にする | 名前解決で IPv6 やほかのアドレスに向く環境があります。RFC 8252 §8.3 もループバックの IP リテラルを勧めています |

### 3-3. ローカルモードとセットアップ未完了

1 人で手元だけで使うときは認証を省いて 127.0.0.1 に固定します。ここではその実装と、管理者がいないサーバの扱いを説明します。

#### ローカルモード（`LOOPTRACK_LOCAL_MODE=1`）

| 項目 | 決定 |
| -- | -- |
| 有効化 | `looptrack serve` の環境変数 `LOOPTRACK_LOCAL_MODE=1`（`server.Config.LocalMode`）で有効になり、起動ログに `local_mode` が出ます。`looptrack serve --env-file <path>` で、`looptrack setup` が書く `.env` を読めます。形式は KEY=VALUE です。`#` の行・`export `・値の引用符を許し、展開はしません。既に決まっている環境変数が優先です |
| 待ち受け | `LOOPTRACK_LISTEN` の既定を `127.0.0.1:8090` にし、ホストは `127.0.0.1`・`::1`・`localhost` だけを許します（`server.CheckLocalListen`）。`0.0.0.0`・`:8090`（全アドレス）・LAN のアドレス・`127.0.0.2` などは**起動エラー**で、DB に触れる前に止まります |
| 既定の変更 | `LOOPTRACK_COOKIE_SECURE` の既定は false です（http で使うため）。`LOOPTRACK_TRUSTED_PROXIES` の既定は空です（前段のプロキシを置かない前提で、置くなら明示します）。HSTS は出しません |
| 利用者 | **無効化されていない管理者のうち ID が最小の人**です（`store.FirstActiveAdmin`）。要求ごとに引きます。通常モードのセッションやトークンの検証と同じく 1 回の問い合わせで、無効化や役割の変更がすぐ効きます。`looptrack setup` が作る最初の管理者が、ふつうはこれにあたります |
| Web | ログインを経ずに自動でログインします。有効なセッションが無い（または別の利用者のもの）ときは、その管理者のセッションを作って Cookie を返します（`MFAPassed`・`TOTPVerified=false`）。二段階認証の必須の検査は、ローカルモードでは見ません。`/login`・`/login/totp*` は `/looptrack/` へ転送し、ログアウトは何もせずに `/looptrack/` へ戻します（メニューにも出しません）。POST の CSRF トークンの検査は通常モードと同じです。アカウント設定・利用者管理などの画面もそのままです |
| REST API | `Authorization` を**見ません**（無効なトークンが付いていても通します）。画面のセッション Cookie があれば経路 `web` として扱い、通常モードと同じく CSRF（`X-CSRF-Token`）を検査します。無ければ経路 `api`（`X-Looptrack-Client: cli` なら `cli`）として通します。トークン ID は無し（NULL）です |
| MCP | 同じ利用者として通します。SDK の `RequireBearerToken` は Authorization が無いと検証を呼ばないので、ローカルモードでは内部で置き換えて渡します。記録の経路は `mcp` です |
| CLI | 画面・MCP と同じく、**トークンの発行もログインも要りません**。資格情報（`LOOPTRACK_TOKEN`・`credentials.json`）が無くサーバがローカルモードなら、`Authorization` を付けずに呼びます（`internal/client/api` の `Do`）。ローカルモードかどうかは、**認証の要らない `/healthz` の応答ヘッダ `X-Looptrack-Local-Mode: 1`** で確かめます。これを名乗るのはローカルモードのサーバだけで、結果はプロセスの中に覚えて 1 回しか引きません。引くのは URL がこの機械のループバックの http（待ち受け・Host の検査と同じ `127.0.0.1`・`::1`・`localhost` の 3 つ）のときだけです。それ以外の URL では名乗りを引かずに「アクセストークンがありません」と案内します。名乗らない・届かない・それでも 401 が返るサーバも、同じ案内で終えます。**認証が緩むのは、実際に認証を省いているサーバに対してだけです**。トークンがあるときも名乗りは引かず、`Authorization` を付けます。トークンの有無で分かれるほかの処理（`doctor`・SessionStart の summary・`init` の次の手順・kit の取得）も同じ判定を使います |
| 記録 | `issue_events` などの操作者はその管理者です（`actor_user_id`）。経路は上のとおりです |
| OAuth・配布・導入通知 | 認証の中間層（`api()`・`web()`・MCP の検証）で決まるので、ハンドラは同じです。`/api/v1/dist`（`bin/` を含む）・`installed`・MCP の setup ツールも管理者の名で通ります。`/setup/<券>/`（`bin/` を含む）は、通常モードと同じく券で通します |

#### ローカルモードのブラウザ経由の攻撃への備え

認証を省くと、利用者のブラウザで開いた別のサイトが `http://127.0.0.1:8090/looptrack/…` を叩けてしまいます。認証の代わりに次の対策で止めます。置き場所は ServeHTTP の先頭で全経路が対象です。

| 攻撃 | 対策 |
| -- | -- |
| DNS rebinding（攻撃者のドメインを 127.0.0.1 に向け、同一オリジンとして読む・書く） | **Host ヘッダ**のホスト名が `localhost`・`127.0.0.1`・`[::1]` 以外なら 421 を返します（読み取りと healthz も含みます）。ポートは見ません |
| 別サイトからの変更（フォームの POST・`fetch` の単純リクエスト・`text/plain` の JSON） | GET・HEAD・OPTIONS 以外について、`Sec-Fetch-Site` があり `same-origin` / `none` 以外（`cross-site`・`same-site`）なら 403 にします。`Origin` があり `scheme://Host` がこのサーバと一致しなければ、これも 403 です（`null` や同じ機械の別ポートも拒否します）。どちらも無い要求（CLI・MCP クライアントなどブラウザ以外）は通します。画面の POST は、これに加えて CSRF トークンを検査します |
| 別サイトからの読み取り | CORS のヘッダを出さないので、応答は読めません。`frame-ancestors 'none'`・`X-Frame-Options: DENY` も通常モードと同じく出します |
| 同じ機械の他の利用者・プロセス | **防ぎません**（認証を省く前提のため）。複数人で使う機械では通常モードを使ってください |

採らなかった案は次のとおりです。

- ローカル用の固定トークンをファイルに置き、CLI・MCP に渡す案。「認証を省く」ことにならず設定の手間も増えます。デスクトップ版が起動時に CLI 用のトークンを発行して置く案も、同じ理由で採りません。失効や置き場の権限の面倒も増えます。
- 利用者ガイドに「最初に一度だけ `login --browser` をする」と書くだけにする案。画面と MCP には要らないのに CLI だけ要る、という食い違いが残ります。
- ループバックの URL なら名乗りを確かめずにトークンなしで送る案。通常モードのサーバを手元で試しているときの要求まで変わってしまいます。名乗りを 1 回引けば、影響はローカルモードのサーバだけに閉じます。
- Origin が無い変更系の要求を拒否する案。CLI・MCP クライアントが通らなくなります。ブラウザは変更系に Origin か Sec-Fetch-Site を付けるので、無いものはブラウザ以外とみなせます。

#### 管理者 0 人のとき（通常モード・ローカルモードとも）

| 経路 | 応答 |
| -- | -- |
| 画面（`/looptrack/` 配下・ログイン画面・POST `/login` を含む） | 503 の「セットアップ未完了（looptrack setup を実行してください）」を返し、ログインは受け付けません。**ローカルモードでは初回設定の画面**を出します（下の「画面版の初回設定」） |
| REST API（`/looptrack/api/…`・`dist` を含む）・MCP・OAuth（`/looptrack/oauth/…`）・`/looptrack/setup/<券>/…` | 503 の JSON `{"error":{"code":"setup_required","message":"…looptrack setup を実行してください"}}` と `Retry-After: 60` を返します |
| 除外 | `/looptrack/healthz`（監視）・`/looptrack/static/…`・OAuth のメタデータ（`/.well-known/…`） |

「管理者」は無効化されていない `role = 'admin'` の利用者です（`store.CountActiveAdmins`）。一般の利用者や無効化された管理者しかいなければ、未完了のままです。
通常モードでは一度いると分かったら以後は数えません。画面は管理者を 0 人にする変更を拒否しますが、管理コマンドで 0 人にしたときは再起動まで検査しません。0 人の間は要求ごとに数えるので、`looptrack setup` で作られればサーバを再起動せずに通ります。
ローカルモードは要求ごとに利用者を引くので、その結果で判定します。テストでは `Config.AllowNoAdmin` でこの検査を外せます。serve は常に検査します。

#### setup の直後にブラウザだけで起票できるようにする

setup の直後はプロジェクトが 0 件です。プロジェクトを作っても管理者は参加（`member set`）するまで閲覧のみになります。
ターミナルを開かずに 1 件目を起票できるよう、次の 3 つを組み合わせます。

| 手当て | 決定 |
| -- | -- |
| (a) setup の⑥「最初のプロジェクト」 | slug・接頭辞・表示名を聞き、作ったら最初の管理者を admin で参加させます。対話の既定は、ローカルなら `main`（接頭辞 `MAIN`・表示名 `main`）、チームなら `-`（作らない）です。`--yes` では、`--project <slug>`（`--project-prefix`・`--project-name`）があるときだけ作ります。後の 2 つの既定は、slug を英大文字にしたものと slug です |
| (b) ローカルモードの全プロジェクトへの参加 | 要求ごとに（利用者を引いた直後）、参加の行が無いすべてのプロジェクトへローカルの利用者を admin で参加させます（`store.ProjectsWithoutMember`・`AddMemberIfAbsent`）。役割を要求ごとに計算するのではなく、**行を作ります**。担当者の候補（`AssignableMembers`）と一覧（`MemberProjects`）も参加の行で決まるからです。**既存の行は変えません**。画面で自分を viewer・editor にしたものはそのままで、外した参加は次の要求で admin に戻ります。チームのサーバ（通常モード）では行いません |
| (c) 画面からプロジェクトを作る | `POST /looptrack/admin/projects`（slug・prefix・name）です。MCP の `create_project`（slug・name・description・prefix・width）も同じ処理（`service.CreateProject`。管理者でなければ Forbidden）を呼びます。setup がプロジェクトを見つけられないときは、管理者には `create_project` で作れること（prefix と width は後から変えられないので、AI が値を利用者に確かめる）を、管理者でない利用者には管理者に頼むことを、エラーの文面に添えます。管理者だけが使え、管理者以外には 404 を返します。CSRF の検査もあります。プロジェクトの作成と作った人の admin での参加を 1 つのトランザクションで行い、そのプロジェクトのボードへ移ります。プロジェクト管理の画面に「プロジェクトを作る」を置き、ハブの空の表示と案内からそこへリンクします。チームのサーバでも使えます。権限の規則は同じです。作った人は明示的に参加し、ほかの管理者は参加するまで閲覧のみです |

最初の管理者・二段階認証の設定・最初のプロジェクト・参加の行は、`setupwiz.Provision` が 1 つのトランザクションで作ります。`looptrack setup` と画面版の初回設定が同じ関数を呼び、失敗したら何も残しません。1 つのトランザクションに収めるため、`store.SetTwoFactorPolicy` とは別に呼び出し元のトランザクションで行う `SetTwoFactorPolicyTx` があります。
`looptrack user add` はこの流れを通らずに単独で利用者を作ります（`addUser`）。

採らなかった案:

- (b) だけにする案。プロジェクトの作成に `looptrack project create` が要り、ターミナルなしでは終わりません。
- (b) を役割の計算で行う案。担当者の候補や一覧に出ずに画面ごとに扱いが分かれます。

#### 画面版の初回設定（デスクトップ版の前提）

「未設定のデスクトップ版」は、`looptrack serve` に `LOOPTRACK_LOCAL_MODE=1` と `LOOPTRACK_DSN` だけを与えた状態とみなします。

| 項目 | 決定 |
| -- | -- |
| 起動 | ローカルモードの serve は、起動時に `store.Migrate` でスキーマを最新にします。`LOOPTRACK_DSN=sqlite:…` だけではテーブルが無いからです。SQLite では、適用するものが 1 本以上あり DB に適用記録が既にあるときだけ、適用の前に DB の控えを `VACUUM INTO` で DB と同じディレクトリの `backups/<DB のファイル名>.<UTC の時刻>` に本人だけのファイルとして取り、新しいものから 2 つを残します（`localserve.Migrate`。デスクトップ版も同じ）。控えを作れなければ migrate しません（`localserve.err.backup`）。チームのサーバでは `looptrack migrate` を別に実行し、serve は起動の前に適用記録を突き合わせるだけです（`store.CheckApplied`）。**その版が知らない番号の適用記録（新しい版で migrate した DB）があれば、migrate も serve も止まります**（`store.err.migrate.newer_records`）。前の版の実行ファイルに戻したときに、古い版が新しい形の DB に書き込んで壊さないためです。前の版で使うには、新しい版で migrate する前の控えから DB を戻します。適用記録の表がまだ無い DB は、突き合わせる記録が無いので通します |
| 秘密鍵 | ローカルモード + SQLite（ファイル）で `LOOPTRACK_SECRET_KEY` が無ければ DB の隣の `<db>.secret-key` を読み、無ければ作ります。権限は本人だけです（unix は 0600・Windows は本人だけの ACL・`internal/privfile`）。DB のディレクトリも、無ければ本人だけで作ります（`privfile.MkdirAll`）。壊れた・読めないファイルは作り直さず、起動エラーにします。鍵を失うと二段階認証の登録が使えなくなるからです。それ以外（通常モード・MySQL・`sqlite::memory:`）は、鍵が無ければエラーです |
| DB のファイルの権限 | SQLite の本体・`-wal`・`-shm` は本人だけにします（パスワードのハッシュ・暗号化した TOTP の秘密・トークンのハッシュ・本文が入るため）。本体は、`store.Open` が開く前に本人だけの空のファイルとして作ります（`privfile.CreateEmpty`）。SQLite に作らせると umask のまま 0644 になるからです。unix の `-wal`・`-shm` は、SQLite が本体の mode と所有者を引き継いで作ります（fchmod で umask の分も戻す・modernc.org/sqlite で実測）。Windows の SQLite は `-wal`・`-shm` をセキュリティ記述子なしで作るので、権限はディレクトリの継承する ACE で決まります。`-wal` は閉じると消えて作り直されるので、先に作っておいても続きません。そこで setup や鍵のファイルで DB のディレクトリを新しく作るときに、本人だけの継承する ACL にします（`privfile.ProtectDir`）。既にあるディレクトリは狭めません。serve は起動時に本体・`-wal`・`-shm` のどれかを本人以外も読めれば警告し、直し方（`chmod 600 …`・Windows は icacls）を添えます。自動では直しません。サービスの利用者とグループで共有する運用を壊さないためです |
| いつ出すか | ローカルモードで有効な管理者が 0 人の間だけ、画面の経路（API・MCP・OAuth 以外）を初回設定にします。`GET /looptrack/first-run` がフォームです。ほかの GET は `/looptrack/first-run` へ 303、ほかの POST は 503 です。API・MCP は 503 の `setup_required` を返します（案内は「ブラウザで初回設定をするか looptrack setup」）。通常モードは 503 の「セットアップ未完了」だけで、初回設定の画面は出しません。公開サーバに「最初の管理者になれる窓」を開けないためです（§10） |
| 問い | ④最初の管理者（ログイン名・表示名・パスワード 2 回）⑤二段階認証（必須 / 任意・既定値で決めない）⑥最初のプロジェクト（既定 `main`・空では作らない）を聞きます。①使い方 ②保存先 ③待ち受けは、起動の設定で決まっているので聞きません。検査は `setupwiz.PlanFirstRun`（ターミナル版と同じ検査の関数）、DB の処理は `setupwiz.Provision` です。`FirstRun` では、有効な管理者が 0 人であることと同じログイン名が無いこと（無効化された管理者を含む）を、トランザクションの中で確かめます。そうしないと初回設定が出続けるからです |
| 済んだ後 | `/looptrack/first-run/done`（画面の認証の下・ローカルモードだけ）へ移ります。イシューの画面（最初のプロジェクトのボード・無ければハブ）への入口と、Claude Code・Codex・Copilot（VS Code・CLI）の MCP の接続設定を出します。文字列は `setupwiz.MCPConfigs` で作ります。`looptrack setup` の最後の案内と同じ関数で、最初のプロジェクトがあれば `X-Looptrack-Project` を付けます。`/looptrack/first-run` は経路を持たず、gate が管理者 0 人のときだけ出します。そのため管理者ができたら 404 になり、二度と出ません |

守りは次のとおりです（§10）。

| 攻撃 | 対策 |
| -- | -- |
| 同じネットワークの他の機械からの初回設定 | 接続元（`RemoteAddr`）が loopback（127.0.0.1・::1）でなければ 403 にします。表示・送信・転送のどれも同じで、X-Real-IP は見ません。待ち受けも 127.0.0.1 に固定しています（上の表） |
| DNS rebinding・別サイトからの送信 | ローカルモードの Host・Origin・Sec-Fetch-Site の検査（上の表）が先に効きます |
| CSRF（ログイン前なのでセッションが無い） | Cookie に結びつけたトークン（double submit）を使います。`GET /looptrack/first-run` で 32 バイトの乱数を作り、`looptrack_first_run` の Cookie（HttpOnly・SameSite=Strict・Path=/looptrack/first-run）とフォームに入れます。送信のときに、両者の一致を定数時間で比べます |
| 同時の送信で管理者が 2 人できる | サーバ内の mutex で 1 つずつ処理し、`Provision` もトランザクションの中で有効な管理者が 0 人であることを確かめます |

## 4. API（`/looptrack/api/v1`・JSON・Bearer トークンまたはセッション + CSRF）

| メソッド・パス | 用途 | CLI 対応 |
| -- | -- | -- |
| `GET /projects` | 一覧 + 集計（未クローズ・進行中・着手可能・不具合）。読み取れなかったプロジェクトはカードから外して `failed`（slug と name）に挙げ、残りを返します | ハブ画面 |
| `GET /overview` | 参加しているプロジェクトを横断した要約（あなたの作業・進行中の作業・未解決の bug・最近の動き。§7「ハブの横断の要約」） | ハブ画面 |
| `GET /projects/{slug}` | 設定（prefix / width / rules） | `config --json` |
| `GET /projects/{slug}/issues?status=&type=&label=&ref=&assignee=&has_feedback=&all=&sort=&reverse=` | 一覧（`assignee` は `me` / login / `-`（未設定）で §9-2、`has_feedback` は未応答のフィードバックがあるものだけで §9-3-6） | `list`（`--has-feedback`） |
| `GET /projects/{slug}/ready?assignee=&sort=&reverse=` | 着手可能 | `ready` |
| `GET /projects/{slug}/issues.xlsx?status=&type=&label=&ref=&all=&sort=&reverse=` | 課題管理表（xlsx）を絞り込みつきで書き出す | `export --xlsx` |
| `POST /projects/{slug}/issues.xlsx`（`ids=` カンマ区切り・`filter=` 説明文） | 画面が並べている順のまま書き出す | ボードの「エクスポート」 |
| `POST /projects/{slug}/issues` | 起票（採番はトランザクション内） | `new` |
| `GET /issues/{id}` | 詳細（`?format=md` で現行 `show` と同じ全文） | `show` / `edit` |
| `PATCH /issues/{id}` | 項目・本文の更新（`If-Match: <version>`） | `push` / `set` |
| `POST /issues/{id}/comments` | コメント追記（セッション要約は `path_hints` を添えられる・§9-7） | `comment` |
| `POST /issues/{id}/status` | 状態変更（`comment` 同時指定可・ルール検証・`assignee` 同時指定可） | `status` / `close` |
| `POST /issues/{id}/assign` | 担当者の変更（`{assignee, override_reason}`・§9-2） | `assign` |
| `GET /issues/{id}/verify` | 検証コマンドの一覧・本文の版・直近の記録（§9-3-3・viewer 可） | `verify --list` / `--last`・MCP `verify_issue` |
| `POST /issues/{id}/verify` | 手元で実行した検証コマンドの結果の記録（コメント + `issue_events` kind `verify`・§9-3-3・editor 以上） | `verify`・MCP `report_verify`（同じ検査・自己申告の印が付く） |
| `POST /issues/{id}/attachments` | 添付（本文はファイルそのもの・名前は `X-Looptrack-Filename` にパーセント符号化・形式は `Content-Type`・editor 以上・§2-4） | `attach`・`comment --attach`・`verify --attach` / `--attach-output` |
| `GET /issues/{id}/attachments` | 添付の一覧（メタデータだけ・消去済みは `purged`・画面に画像として出すかは `inline`・§2-4） | ドロワーの添付の一覧（MCP `get_issue` は同じ一覧を service から読む） |
| `GET /attachments/{id}` | 添付の本体（閲覧できる人・§2-4「安全」） | 画面のリンク |
| `POST /attachments/{id}/purge` | 添付の本体の消去（`{"reason"}`・管理者だけ・§2-4。管理者の画面 `/admin/attachments` は同じ処理をフォームで呼ぶ） | （CLI・MCP には無い） |
| `POST /projects/{slug}/transcripts` | 会話記録の登録（`{agent, vendor_session_id, machine_label, origin_os, agent_version}`・同じものがあれば 200 で返す・ルール `session.transcripts` が切なら 422・参加者（viewer 以上）・§2-5・§9-8） | `session transcript push` |
| `POST /transcripts/{id}/chunks` | チャンクの追記（本文はチャンクそのもの・`Content-Encoding: gzip` 可・`If-Match: "<seq>"` 必須（無ければ 428・違えば 409 `transcript_seq`）・位置と印は `X-Looptrack-Transcript-*`・サーバが値ごとに読み直して検査・持ち主だけ・§9-8） | `session transcript push`・hook `transcript` |
| `GET /transcripts?project=` | 自分の会話記録の一覧（メタデータだけ・ほかの利用者のものは載らない） | `session transcript list` |
| `GET /transcripts/{id}` | 会話記録 1 つとチャンクの一覧（持ち主だけ。ほかの人には無いものと同じ 404） | `session transcript pull` |
| `GET /transcripts/{id}/chunks/{seq}` | チャンクの本体（置いた形のまま・`X-Looptrack-Transcript-Encoding`・添付と同じ安全のヘッダ・持ち主だけ） | `session transcript pull` |
| `POST /transcripts/{id}/purge` | 会話記録の本体の消去（`{"reason"}`・持ち主だけ。運用者は管理用のサブコマンド `purge-transcripts`・§9-8） | `session transcript purge` |
| `GET /projects/{slug}/memory?deleted=1` | プロジェクト記憶の一覧（project の範囲と自分の personal。本文は含めず要約と版だけ・§9-9） | `memory list`・MCP `list_memories` |
| `POST /projects/{slug}/memory` | 記憶を作る（`{scope, kind, name, content, machine_label}`・あれば 409 `memory_exists`） | MCP `write_memory`（`op: create`） |
| `GET /projects/{slug}/memory/{kind}/{name}?scope=&version=` | 記憶 1 件と版の履歴（`ETag` に今の版）。`version` を付けるとその版の本文 | `memory show`・MCP `get_memory` |
| `POST /projects/{slug}/memory/{kind}/{name}/append?scope=` | 節を末尾に足す（`{content, machine_label}`・版を問わない・無ければ作る） | `memory append`・MCP `write_memory`（`op: append`） |
| `PUT /projects/{slug}/memory/{kind}/{name}?scope=` | 本文の全体を置き換える（`If-Match: "<版>"` が必須。無ければ 428、違えば 409 `memory_version`） | `memory replace`・MCP `write_memory`（`op: replace`） |
| `DELETE /projects/{slug}/memory/{kind}/{name}?scope=` | 消した印の版を足す（`If-Match` は任意） | `memory delete`・MCP `write_memory`（`op: delete`） |
| `POST /projects/{slug}/memory/{kind}/{name}/purge?scope=` | 版の本体を消す（`{version, reason}` か `{all_versions: true, reason}`。どちらか 1 つだけで、`version` 0 は 400。戻せない） | `memory purge`（MCP には置かない） |
| `POST /projects/{slug}/messages` | 連絡を送る（`{to, user, session, body, issue, machine_label}`・editor 以上・§9-9） | `message send`・MCP `send_message` |
| `GET /projects/{slug}/messages/{id}` | 連絡 1 件（宛先と送り手だけ。ほかの人には無いものと同じ 404） | `message show` |
| `GET /projects/{slug}/inbox?unread=1&sent=1&limit=` | 自分宛ての連絡の一覧と、このセッションの未読の件数と ID。既読の印は付けない | `message inbox`・MCP `read_inbox`・hook |
| `POST /projects/{slug}/inbox/read` | このセッションの既読の印を付ける（`{ids}`・1,000 件まで） | `message inbox --mark-read`・hook |
| `GET /projects/{slug}/leases` | 持ち主のいる占有の一覧（期限切れは `expired: true`・§9-9） | `lease list`・MCP `list_leases` |
| `GET /projects/{slug}/leases/{name}` | 占有 1 件と記録（一度も取られていなければ 404） | `lease show` |
| `POST /projects/{slug}/leases/{name}` | 取る（`{ttl_seconds, purpose, machine_label}`。応答の `lease_token` は取った者にだけ返す。取られていれば 409 `lease_held` で `error.current` に持ち主） | `lease acquire`・MCP `acquire_lease` |
| `POST /projects/{slug}/leases/{name}/extend` | 延ばす（`{ttl_seconds, machine_label, lease_token}`。取っている者だけ） | `lease extend`・MCP `extend_lease` |
| `DELETE /projects/{slug}/leases/{name}` | 返す（本文は任意で `{machine_label, lease_token}`。取っている者だけ） | `lease release`・MCP `release_lease` |
| `POST /projects/{slug}/leases/{name}/break` | 外す（`{reason, machine_label}`。editor 以上。外された者へ連絡を送り、送れなければ `notice_failed: true`） | `lease break`・MCP `break_lease` |
| `POST /projects/{slug}/presence` | 本人のセッションの在席を送る（`{agent, machine_label, branch, head_sha, directory, start}`。`start` はセッションの開始の印で、タイムラインに開始の出来事を書く。セッションは `X-Looptrack-Session`・§9-9） | hook |
| `DELETE /projects/{slug}/presence` | 本人のセッションの在席を外す（SessionEnd）。タイムラインに終了の出来事を書く | hook |
| `GET /projects/{slug}/presence` | セッションを状態つきで返す（`{sessions: [...]}`。作業中・返答待ち・停止。自分のセッションも含む・§9-9） | 参加者 |
| `GET /issues/{id}/stages` | イシュー 1 件の工程の段階（段ごとに通ったか・根拠の表と行の ID。読み取りだけ・ルール `stages.view` が切なら 422 `stages_off`・§9-10） | `issue stages`・MCP `issue_stages` |
| `GET /projects/{slug}/stages?status=In%20Progress` | In Progress のイシューの工程の段階の一覧（`{status, items, count}`・§9-10） | - |
| `POST /projects/{slug}/vcs/facts` | 手元の gh と git で読んだ PR・CI・マージの事実を送る（`{facts}`・editor 以上・ルール `vcs.facts` が切なら 422 `vcs_off`・§9-11） | `vcs sync`・`vcs record`・hook |
| `GET /issues/{id}/vcs` | イシュー 1 件に結んだ PR・CI・マージの記録と要約（読み取りだけ・ルール `vcs.facts` が切なら 422 `vcs_off`・§9-11） | `vcs show`・MCP `issue_vcs` |
| `POST /projects/{slug}/decisions` | 判断の依頼を出す（`{issue, kind, stage, question, options, recommended, approve_choice, rationale, on_timeout, expires_at, answerer, machine_label}`・editor 以上・ルール `decision.requests` が切なら 422 `decision_requests_off`・§9-12） | `decision ask`・MCP `decision_ask` |
| `GET /projects/{slug}/decisions?limit=` | プロジェクトの依頼の一覧（読む時点の状態つき・参加者なら読める） | `decision list`・MCP `decision_list` |
| `GET /projects/{slug}/decisions/pending?limit=` | 要求のセッションが出した依頼のうち、まだ届けていない回答と期限切れ（`{answers, expired}`。読むだけで届いた記録は付けず、注入の文も返さない） | テストと調べもの |
| `POST /projects/{slug}/decisions/deliver?limit=` | 届け。届いた記録を先に付け、この要求で記録できた回答と期限切れと注入の文を返す（`{answers, expired, text}`・`service.DeliverDecisions`） | hook |
| `GET /projects/{slug}/decisions/{id}` | 依頼 1 件と届いた記録（`receipts`）。読んでも記録は残さない | `decision show`・MCP `decision_status`（こちらは記録を残す） |
| `POST /projects/{slug}/decisions/{id}/withdraw` | 取り下げ（`{note, machine_label}`・依頼者本人だけ・出来事があれば 409 `decision_closed`） | `decision withdraw`・MCP `decision_withdraw` |
| `POST /projects/{slug}/decisions/{id}/answer` | 回答（`{choice, note, machine_label}`）。経路 web の回答者本人だけで、Bearer では 403 `decision_answer_web_only` | 受信箱の画面 |
| `POST /projects/{slug}/decisions/{id}/prompt-answer` | 質問のツールで利用者が選んだ答え（`{option}`）。Bearer だけで、依頼を出したセッション・回答者本人・選択肢の文字列の一致のときだけ経路 `prompt` で記録する（§9-12「プロンプトでの回答」） | hook `post-ask-decision-answer` |
| `POST /projects/{slug}/decisions/{id}/prompt-check` | 質問のツールの問いを利用者に見せる前に照合する（`{question, options, multi_select}`）。`prompt-answer` と同じ判定を通し、何も記録しない。`option` の欄は受けない（§9-12「プロンプトでの回答」） | hook `pre-ask-decision-check` |
| `GET /projects/{slug}/matrix` | トレース表 + 警告 2 種 | `matrix` / `index` |
| `GET /projects/{slug}/summary` | SessionStart 用（① 進行中・ready 上位 ② In Review と滞留 ③ 未応答のフィードバック の 3 層と、トークン情報の未付与の件数・§9-3-7） | `summary` |
| `GET /activity?ids=&since=` | ID ごとの最終更新イベント時刻 | `activity` |
| `GET /projects/{slug}/guide` | 使い方とルール（共通規則 + プロジェクト別ルール + 運用文書・`?format=md`・§5-2） | `guide` |
| `POST /projects/{slug}/next` | ループ運用の着手（§5-2） | `next` |
| `POST /projects/{slug}/session-binds` | MCP の呼び出しを会話に結ぶ合鍵（`{tool_use_id, session_id, kind}`・editor 以上・204。形の違う値は 400、閲覧のみは 403・§6「セッションの見分け方」） | hook `issue-session-bind`（PreToolUse・Claude Code だけ） |
| `GET /dist` ・ `GET /dist/{name}` | 配布するスクリプトの一覧（SHA-256）と本体（§5-2） | `init --source server` |
| `POST /projects/{slug}/install` ・ `GET /projects/{slug}/install` | 導入済み通知（配布物のハッシュ）と自分の導入状態（§6） | `summary --agent`（SessionStart）・`installed` |

エラーは `{"error": {"code": "...", "message": "日本語（次の行動を含む）"}}` の形で返します。ルール違反は 422 です。

実装の取り決め:

| 項目 | 内容 |
| -- | -- |
| 共通処理 | `internal/service` です。REST・MCP・Web が同じ処理を通ります。変更は 1 トランザクションで、行ロック → Document に復元 → `internal/domain` の変更関数 → 保存（コメントは追記のみ）→ `issue_events` の順に進みます。デッドロックは再試行します |
| 採番 | `projects` の行を `FOR UPDATE` して `counter + 1` を取ります（counter が正）。番号が既存と衝突したら 409 です |
| 時刻 | created / updated / コメントの見出しは、**プロジェクトの現地時刻（`service.Service.Loc`・既定 Asia/Tokyo）の分単位**です（人が読む値）。イベントは UTC の DATETIME(6) です |
| 時間帯の運び方 | 時刻を描く時間帯は `service.Service.Loc` の**1 か所だけ**に置きます。画面・`?format=md`・xlsx・PDF・台帳・CLI で食い違わせないためです。時刻を含む応答は、**最上位に `timezone`（IANA 名）を 1 つ**持ちます（`/issues`・`/ready`・`/summary`・`/activity`・`/issues/{id}/verify`・`/usage/requests`・`/usage/ledger`・集計 JSON）。経路ごとに別の運び方は作りません。**CLI は、応答に `timezone` が無いとき（それを載せる前のサーバ）は Asia/Tokyo で描きます**。端末のローカル時間帯には倒しません。新しい CLI と古いサーバの組み合わせで、いまの利用者の表示が黙って変わる退行を出さないためです。CLI は tzdata を埋め込むので（`_ "time/tzdata"`）、tzdata の無い環境でも IANA の名前を読めます |
| 状態コード | 入力誤り 400・未認証 401・閲覧のみの権限で変更 403・見えない / 無い 404（権限が無い場合も 404）・版の不一致 409（`error.current` に現在の全文）・規則による拒否 422・版の指定なし 428 |
| 404 の使い分け | **経路が無い**（存在しない URL）404 はコード `unknown_api` です（メッセージ `server.api.err.api_not_found`・`internal/server/server.go` のフォールバックハンドラ）。**資源が無い**（プロジェクト・イシューなどが無い、または権限が無い）404 はコード `not_found` です。分けているのは、「経路そのものが無い（= サーバがその機能を持たない古い版）」ことをクライアントが**文面ではなくコードで**機械的に判定できるようにするためです。**いまこの判定をしているクライアントはありません**。唯一の利用者だった CLI の `zero-bug-gate` は、ゼロバグゲートの撤去（§9-1）で一緒に消えました。今後これが要るときは `unknown_api` を見てください。`unknown_api` を返すより前の古いサーバは、経路が無いときも `not_found` と同じメッセージを返します。そこまで遡って支える必要があるときだけ、文面の比較を足します |
| 権限 | project_members の `viewer` は参照のみです。`editor` / `admin`（と利用者の admin）は変更できます |
| 経路の記録 | Bearer は `via=api`（`X-Looptrack-Client: cli` なら `cli`）、セッションは `web` です。`X-Looptrack-Session`（Claude Code のセッション ID、128 文字まで）は `issue_events.session_id` に記録します。`X-Looptrack-Agent`（`claude-code` / `codex` / `copilot`・ほかの値は読み捨てる）は `issue_events.detail` の `agent` に記録します。セッション ID を渡さない AI の操作の目印です。`X-Looptrack-Session-Kind`（`host` だけ・ほかの値は読み捨てて会話のセッション ID として扱う）は `issue_events.detail` の `session_kind` に記録します。トークン情報を付けられないセッション ID の目印です（§9-5「器のセッション ID」） |
| `GET /issues/{id}` | ID は大文字小文字を区別しません。`?project=<slug>` でプロジェクトの中に限れます（ファイルモードの find と同じ範囲）。`?format=md` は `show` と同じ全文です（CLI は末尾に改行を 1 つ足して表示します）。`ETag: "<version>"` を返します |
| `PATCH /issues/{id}` | `If-Match: <version>` が必須です。本文は `{"markdown": 全文}`、項目は `{"title", "type", "priority", "parent", "labels", "blocked_by", "traces", "refs"}` で送ります（併用はできません）。**id・created・status・assignee・コメント節（preamble とコメント）は変えられません**。担当は `/assign` で変えます。担当が他人なら 422 で、`override_reason` を付ければ通します（担当は替えない・§9-2）。状態は `/status`、追記は `/comments` です。送ったコメント節が現在のコメントの先頭部分なら、後から付いたコメントを保持します。クローズ済みは 422 です。updated はサーバが設定します。ファイル名（title 由来）は変えません |
| `POST /projects/{slug}/issues` | `{"title", "type", "status", "priority", "parent", "labels"[], "blocked_by"[], "traces"[], "refs"[], "body"}` です。既定値は CLI の `new` と同じです。リストの値は前後の空白を除き、空のものを捨てます。カンマ・改行は 400 です。**blocked_by / traces / refs は途中に空白を含む値も 400** です（§2-3・labels は空白可）。201 で `{"issue": 詳細, "path": "open/<ファイル名>"}` を返します |
| `POST /issues/{id}/comments` | `{"text"}` です。本文（前後の空白を除く）も添付も無いコメントは 400（`comment_empty`）で拒み、何も残しません（コメントは消せないため。判定は service の 1 か所）。添付だけのコメントは通りますが、REST では `"text":""` を付ける必要があります（`text` を省くと従来どおり 400（`invalid_argument`）で、添付があっても拒みます）。クローズ済みにも追記できます（経緯を足せるようにするため）。`message` は CLI の出力です（`コメント追記: <ID>`）。**セッション要約**（先頭が `セッション要約:` / `Session digest:`）だけは、任意の `"path_hints": {"roots": [...], "home": "...", "machine_local": [...]}` で本文の端末のパスを置き換え、見出し・秘密・上限を検査します（422 の `digest_header`・`comment_secret`・`comment_too_long`。手がかりの形の誤りは 400 の `invalid_argument`・§9-7）。ほかのコメントは `path_hints` を見ず、本文も変えません。**秘密の検査（`domain.FindSecret`）だけは要約でないコメントにも当て**、当たればプロジェクト別ルール `comment.reject_secret`（既定は入・§9-1）で決めます。入なら 422（`comment_secret`。文面は行番号と規則の語（`SecretFinding.Label`）だけで値を含まず、値を `***` に置き換えて送り直す案内を付ける）で何も残しません。切なら保存して、応答に `secret_notice`（行番号と規則の語の注記）を付けます（CLI は `コメント追記` の行の次に出し、Web はコメントのフォームの下に出す。MCP の `add_comment` は本文の次の行と `secret_notice`）。要約はルールに関わらず拒みます |
| `POST /issues/{id}/status` | `{"status", "comment"}` です。`messages` は CLI の出力行です（`<ID>: <旧> → <新>` と、コメントを作ったときだけ `コメント追記: <ID>`）。空白だけのコメントは作らず、状態の変更だけ通します（`コメント追記` の行も出しません。MCP の `set_status` も同じ）。セッション要約を `comment` に入れると 422（`digest_on_status`）で、状態も変えません（要約は `/comments` だけで受ける・§9-7）。`comment` には `/comments` と同じ秘密の検査を当てます（`comment.reject_secret`・§9-1）。入なら 422（`comment_secret`）で状態も変えず、切なら保存して `messages` の最後の行と `secret_notice` に注記を載せます（Web は状態の変更フォームの下・MCP の `set_status` は本文の行） |
| 一覧 | `list` / `ready` は `{"items": [...], "count"}` を返します。項目は frontmatter の値と `closed` `version` `file_name`、未知のキー（`extra`）です。**In Progress の項目には `other_session`（要求のセッション ID と最後に着手したイベントのセッション ID が比べられて違う）・`own_session`（比べられて同じ＝要求のセッションが着手した）・`cross_path_session`（経路が違って比べられない）と `started_ago`（着手からの経過）が付きます**（どれも当たらなければキーごと出しません）。判定は summary と同じで、CLI と MCP は「別のセッションが着手しています」の 1 行を出します。セッション ID が分からない経路では付きません。`all` / `reverse` は `1` / `true` です。`has_feedback=1` は未応答のフィードバックを持つものだけに絞り、**既定でクローズ済みも含めます**（`all` と同じ）。項目には `feedback_pending`（未応答の件数）が付きます（§9-3-6） |
| `GET /projects/{slug}/matrix` | JSON（rows / untested / orphans）を返します。`?format=md` は matrix.md と同じ文字列です |
| `GET /projects/{slug}/summary` | counts（open / in_progress / in_review / ready / open_bugs / by_status）・進行中・In Review・ready 上位（`?limit=`、既定 10・上限 100。MCP の `project_summary` の `limit` も同じ）を返します。`usage_missing` は呼び出した利用者の AI 操作のうち、直近 7 日でトークン情報が付いていないものです（count・issues・command・message・§9-5）。`usage_requests` は未完了のトークンレポート作成依頼です（§9-5）。3 層の追加キー（§9-3-7・既存のキーは変えない）は、`in_review[]` の各項目の `review_since`・`review_hours`・`review_stale`（48 時間超）・`review_age`・`verify_self_reported`、`feedback`（`count`・`issue_count`・`issues[]`: id・title・status・pending・first_at・excerpt）、`counts` の `in_review_stale`・`feedback_pending` です。`in_progress[]` の各項目には一覧と同じ `other_session`・`own_session`・`cross_path_session`・`started_ago` が付きます。**`in_progress[]` の各項目には、最新のセッション要約があれば `latest_digest`（`excerpt`・`machine_label`・`created_at`・`age`・`session_id`・`other_session`）が付きます**（無ければキーごと出しません・§9-7）。CLI の `summary`（SessionStart の注入文）と MCP の `project_summary` は、`other_session` が `true` のものだけを出します。`session_digest_required` はプロジェクト別ルール `session.digest_required` の値（既定 `false`・§9-1）で、引き継ぎの鮮度ガードがこの応答 1 本で読みます（CLI の `summary --json` も素通しで出します）。`session_transcripts` はプロジェクト別ルール `session.transcripts` の値（既定 `false`・§9-8）で、CLI の `summary` がルールの切を知らせるのに使います。`irreversible_commands` はプロジェクト別ルール `irreversible` の並び（既定は空の並び・§9-1）で、各項目は `pattern`・`decision`（既定を埋めた `deny` か `ask`）・`message` です。CLI の `summary` は会話のセッションが分かるときだけ、この並びを手元の写しに置きます（§8「取り消せないコマンドの判定」）。`in_progress[]` のうち要求のセッションが着手中の項目（`own_session`）には、本文に「## 変更範囲」節があれば `change_scope`（`touch`・`avoid`）が付きます。節が無ければキーごと出しません（§8「変更範囲の確認」）。`vcs_facts` はプロジェクト別ルール `vcs.facts` が入のときだけ `true` で載ります（切ならキーごと出しません）。CLI の `summary` がこの値を手元の写しに置き、hook が PR・CI・マージの取り込みの子を起こすかを決めます（§9-11）。`in_progress[]` のうち `own_session` の項目には、ルール `gates.enforce` が求める承認の段をまだ通っていなければ `gate_pending`（`flow`・`stage`）が付きます。通っていればキーごと出しません（§9-13） |
| 変更の応答 | 起票・コメント・状態変更・更新の応答には、AI からの操作なら `usage_notice` が付きます（トークン情報の付与の指示・§9-5 の経路 ③） |
| `GET /activity` | `?ids=A,B&since=<UNIX 秒・小数可>` で、`items[]`（id・project・last_at（RFC 3339）・last_epoch・last_kind・last_via・events_since）を返します。見つからない ID や権限の無い ID は含めません。`now_epoch` も返します |

## 5. CLI

### 5-1. クライアント（CLI・hook・レポート）の形

利用者の手元で動くもの（CLI・鮮度ガード・トークン情報の収集と送信・トークンレポートの PDF・kit の hook）は
すべて Go で書き、サーバと同じ実行ファイル `looptrack` に入れます。**手元の依存を実行ファイル 1 つにする**ためです。

- Windows に最初から入っている処理系は限られていて、bash の hook も動きません（権限の確認・プロセスグループの停止・起動名・symlink など）。
- デスクトップ版は CLI を同梱します。実行環境ごと同梱すると重くなります。

ブラウザの画面（素の JavaScript）は対象外です。

| # | 項目 | 決めていること | 理由 |
| -- | -- | -- | -- |
| Q1 | 実行ファイルの形 | **1 つ（`looptrack`）**を build tag で 2 種類にビルドします: desktop（トレイつき。macOS は cgo）と headless（cgo なし。サーバ・CI・Linux の端末） | デスクトップ版は 1 つで済みます。サーバとクライアントを分けても共通部品（`internal/usage`・`internal/xlsxreport`・kit の埋め込み）は同じです |
| Q2 | hook の配線での実行ファイルの指し方 | PATH の名前（`looptrack hook …`）。解決できない端末では**手元専用の設定**（`settings.local.json` 等）に絶対パスを書きます。Claude Code にはこのとき exec form（`command` に実行ファイル、`args` に引数）で書きます | 共有の設定に利用者ごとのパスを入れないためです。GUI から起動した AI の PATH は OS や起動のしかたで違います。Git Bash の無い Windows では Claude Code が hook を PowerShell で実行するので、引用したパスの後ろに語が続く形は動きません |
| Q3 | 配布物の置き場 | GitHub Releases（`/api/v1/dist` の経路でも配ります） | 導入する側が外部のサーバに依存せずに取れます |
| Q4 | PDF の日本語フォント | **BIZ UDGothic（SIL OFL）を埋め込む**（+約 7MB） | OS のフォントを探すと OS や言語設定で結果が変わります。すると列幅の規則が崩れます |
| Q5 | Windows のトークンの保護 | ファイル + ACL（本人だけ） | 他の OS と同じ「ファイル 1 つを本人だけ読める形で置く」形に揃います |

#### 実行ファイルの形とサブコマンド

| サブコマンド | 中身 |
| -- | -- |
| `issue …` | イシューの操作（サブコマンド・引数・`--json`・出力・終了コード・決まった文言をゴールデンテストで固定します） |
| `hook <名前> --agent <AI>` | core の hook（鮮度ガード・usage の送信と spool・summary・MCP の呼び出しの合鍵）と loop の hook 21 本・gates |
| `session digest`・`session pull` | セッション要約を送る・最新の要約を作業コピーの置き場に書き出す（§9-7） |
| `report pdf` | トークンレポートの PDF |
| `serve`・`setup`・`user`・`project` … | サーバ |
| `desktop` | デスクトップ版です。ローカルモードのサーバを上げてブラウザで開きます（`--background`・`--no-tray`・`--status`・`--quit`）。desktop ビルド（`-tags desktop`）はトレイつきです。引数なしの起動（ダブルクリック）もこれになります。headless ビルドでもサブコマンドとしては動きます。トレイは出ず、止めるには `--quit` かシグナルを使います。引数なしなら使い方を出します。§5-4 |
| `self-update`・`doctor` | 版の更新・配線と PATH の確認 |

- 実行ファイルの大きさは 30〜45MB です（PDF 用のフォント込み）。
- **イシューをファイルで持つモードはありません**。元データは DB で、比較テストは合成フィクスチャで足ります。
- 資格情報の置き場は OS で違います。全プロジェクトで共有します。
  - Windows: `%APPDATA%\looptrack\credentials.json`（`APPDATA` が無ければ `%USERPROFILE%\AppData\Roaming`）
  - 他の OS: `$XDG_CONFIG_HOME/looptrack/credentials.json`（無ければ `~/.config`）
  - ロックは flock / LockFileEx（`credentials.json.lock`）で取ります。
- Windows の保護（Q5）は `internal/privfile` に一本化しています。サーバの `.env`・SQLite の DB と同じ実装です。
  - 書くとき: 同じフォルダに一時ファイルを作ります。中身を書く前に DACL を「本人に全権」の ACE 1 つだけにし、親からの継承を切ります
    （`PROTECTED_DACL`）。書いてから rename で置き換えます（rename しても DACL は保たれます）。フォルダ（`%APPDATA%\looptrack`）には
    作ったときだけ同じ DACL を中へ継承する形で付けます。中のロックのファイルも本人だけになります。既にあるフォルダは変えません。
  - 読むとき: 本人・SYSTEM・Administrators 以外に読み取り（`FILE_READ_DATA`・`GENERIC_READ`・`GENERIC_ALL`）か権限の書き換え
    （`WRITE_DAC`・`WRITE_OWNER`）を許す ACE があれば読まずに拒否します。そのときはログインし直すよう案内します（書き直すと本人だけに戻ります）。
    SYSTEM と Administrators は OS の既定で `%USERPROFILE%` の下を読めるので許します。
  - 確かめ方: `icacls "%APPDATA%\looptrack\credentials.json"` が本人の `(F)` の 1 行だけで、`(I)` の継承の印が無ければ正しい状態です。
    テストは `internal/client/cred/fs_windows_test.go` です。CI の Windows で、本人だけの ACL と Everyone に読める ACL の拒否を確かめます。
- Windows の端末と文字:
  - 引数と環境変数は UTF-16 の API で受けます。端末（コンソール）への出力は Go が UTF-16 で書くので、コードページ（cp932）に関係なく化けません。
  - パイプとファイルへは UTF-8・LF で書きます（PowerShell で受けるときは `[Console]::OutputEncoding` を UTF-8 にします。AI-GUIDE）。
  - 読む側では作業コピーの BOM・CRLF を push の前に edit 時の形へ戻します。
  - `--from-report`・`report pdf` の入力の BOM・UTF-16（PowerShell 5.1 の `>`）は UTF-8 にします。
  - verify の出力が UTF-8 として不正なら ANSI コードページとして読み直します。
  - 表示するパスは OS の区切り（`\`）のままです。init は symlink を作りません（kit の md は copy）。

#### hook の入出力の正規化（`internal/hookio`）

- 入力は共通の Event に直します。Claude Code・Codex・Copilot の hook の入力（JSON の形・キー名）はそれぞれ違うからです。
  Event は Agent・Name・SessionID・TranscriptPath・CWD・Tool などを持ちます。hook の本体は Event だけを見ます。
  結果は共通の Result（Block・Deny・Context・SystemMessage）から AI ごとの出力の形と終了コードに直します。
- どの AI から呼ばれたかは**配線で `--agent` を必ず渡します**。入力からの推測は予備にとどめます（誤判定すると出力の形を間違えるためです）。
- 判定の記録: 既定で入です。deny・ask・block と panic の判定を 1 回 1 行の JSONL で `hook-log.jsonl` に、error と timeout の判定を隣の `hook-log-errors.jsonl`（`hookio.ErrorLogPath`）に追記し、記録は手元に置きます。どちらも 1 MiB で `.1` へ 1 世代だけ回ります。届かない状態が続いても deny と ask の行を押し出さないためです。`looptrack issue failures` は 2 本とその `.1` を合わせて数えます。
  `LOOPTRACK_LOOP_HOOK_LOG=1` なら pass を含むすべての判定を記録し、`0` なら何も記録しません。ほかの値は未設定と同じに読みます。
  項目は時刻・hook・イベント・判定・セッション・サブエージェント・理由の種類の語の 7 欄だけで、コマンド・プロンプト・理由の文面・パスは入れません。
  error には hook の本体が内部の失敗で通した回も入ります。本体は判定をそのまま続けて `hookio.NoteFailure` で失敗の語を控え、hook の枠がそれを Result の Failure に写します。
  `hookio.Run` は止める判定（deny・block・ask）が出なかった回だけ記録を error にし、kind に控えの語を書きます。出力と終了コードは変えず、サーバや git の設定が無いことは控えません。
  別の経路で知らせる失敗は控えません。タイムラインの「届かない」の知らせ・usage と会話記録の送信の退避・compact と iteration の読み直しの案内がそれに当たります。
  サーバの失敗の数え方は hook ごとに違います。messages と issue-session-bind は接続の失敗と 5xx だけを数え、4xx はサーバが答えたものとして数えません。
  summary はサーバの URL とプロジェクトがあるのに要約が空なら数えます。401・未ログイン・404 も入ります。issue-freshness-check はサーバに聞けなかった回を 4xx も含めて数えます。
  デスクトップ版は手元のサーバの URL を設定に持つので、アプリが止まっていると summary は error を残します（実測）。messages は残しません。
  トークンを持たない構成ではトークンが無い誤りとして返り、届かない失敗と見分けられないからです。
  `looptrack issue failures` はこの記録を hook ごと・判定ごとに期間で数えます。サーバのイシューの一覧からは期間内に起票した bug を読み、`harness:` のラベルごとの件数を同じ出力に並べます。
  集計は手元だけで行い、サーバへ新しく送るものはありません。サーバに届かないときは hook の集計だけを出します。出力に載るのは件数だけです。
- fail-open: panic・タイムアウト・想定外の入力でも exit 0 で終わり、作業を止めません。送信の切り離しには POSIX で setsid を、Windows で DETACHED_PROCESS を使います。
- runaway の検知では OS ごとにプロセスの木を作ります（/proc・sysctl・ToolHelp32）。verify の打ち切りには POSIX でプロセスグループを、Windows で Job Object を使います。
- kit の manifest は `runner: looptrack` で、AI ごとの欄は codex と copilot です（§8）。Windows の欄はありません。hook のケースは Go の表駆動テストで確かめます。

#### 配布と更新

- ビルドは 6 対象（linux / darwin / windows × amd64 / arm64）と `SHA256SUMS` です。形は置き場で分けます。
  公開の資産（GitHub Releases）は書庫です: `looptrack_<版>_<os>_<arch>_server.tar.gz`（windows は `.zip`）で、中は最上位のディレクトリ 1 つの下の `looptrack`・`NOTICE`・`OFL-BIZUDGothic.txt`・`LICENSE` だけです。
  素の実行ファイル・`install.sh`・`grants.sql` は Releases に上げません。`SHA256SUMS` には書庫の行に加え、書庫の中の実行ファイルを従来の名前 `looptrack_<版>_<os>_<arch>[.exe]` にした行も載せます（書庫から出して配布ディレクトリに置いても、署名つきの一覧で確かめられるように）。
  サーバの配布ディレクトリ（`LOOPTRACK_DIST_DIR`）と `self-update` は素の実行ファイルの形のままです。`/api/v1/dist` に binaries の一覧を足します（配るのは `looptrack_<版>_<os>_<arch>[.exe]` の名前だけで、書庫は置いても出しません）。
- **install.sh で入れたサーバでは、配布ディレクトリを install.sh が受け持ちます**（利用者の決定。GitHub Releases の資産を直接指す案は採りません）。
  入れるときと `--upgrade` のたび（timer の回を含む）に、取得したリリースから 6 対象の実行ファイルを取り、署名を確かめた `SHA256SUMS` の `looptrack_<版>_<os>_<arch>[.exe]` の行と照合してから置きます。
  書庫は書庫の行で照合してから展開し、取り出した実行ファイルもその行で照合します（`--require-signature` の意味は変えません）。`SHA256SUMS`・`SHA256SUMS.minisig` は取得元のものをそのまま置きます。
  置き場は systemd が `/usr/local/share/looptrack/dist`（root 0755）、compose が `<dir>/dist`（setup の compose.yaml が `./dist:/dist:ro` で入れる）です。`.env` に `LOOPTRACK_DIST_DIR` が無ければ足し、別の置き場を指していれば触りません（管理者が自分で置く配布ディレクトリ）。
  置き換えは同じディレクトリの中の rename で、実行ファイル → 署名 → `SHA256SUMS` の順です（serve は `SHA256SUMS` に載る名前だけを配るので、途中の形を配りません。compose はディレクトリをコンテナに入れているので、ディレクトリごとは入れ替えません）。
  新しい版を置くのはサーバを起動する前で、前の版の実行ファイルは起動を確かめた後に片付けます。無人の更新が止めた後に失敗して前の版に戻すときは、配布物も前の版の配布に戻します。
  取得した版が入っている版より古く `--only-newer` で置き換えない回は、配布ディレクトリにも `.env` にも触りません。同じ版の `--upgrade`（timer の回を含む）は、サーバを置き換えずに配布物だけをその版にそろえます（以前の install.sh で入れたサーバ・欠けた配布物を直す経路）。
  zip の書庫（windows）を開くには `unzip` か `python3` が要り、どちらも無ければ windows の 2 対象は置かずに注意を出します。
- 配布物がサーバの版にそろっていなければ知らせます（`server.distLagStatus`）。配布ディレクトリが無い・6 対象のどれかが無い・サーバの版より古いときに、`looptrack serve` の起動時のログ（Warn）と、admin の画面の共通ヘッダの帯（`layout.html` の `dist_notice`）に出します。
  直し方は install.sh の `--upgrade` の 1 行です（同じ版でも配布物をそろえる）。ローカルモードと、比べられない版（`dev` など）のサーバと、`LOOPTRACK_DIST_DIR` を空の値で明示した（配らないと決めた）サーバでは比べません（空の明示は起動時のログに Info の 1 行だけを残します。未設定とは `os.LookupEnv` で分けます）。サーバより新しい版を配っているのは知らせません。
- setup（MCP）は接続した AI の OS に合う取得コマンドと SHA-256 を返します。置き場は管理者権限の要らない場所です（`~/.local/bin`・`%LOCALAPPDATA%\Programs\looptrack`）。
  置き場の looptrack が配布物と SHA-256 で同じときだけ取得を省き、違えば（無ければ）取得して確かめ、`.part` から `mv -f` / `Move-Item -Force` で置き換えます（symlink はリンクの先に触らずリンクを置き換えます）。
  取得・確認・置き換えのどれかで失敗したら `.part` を消して失敗で終えます。取得 + init のコマンドはどの AI 向けでも全体を sh はサブシェル `( … )`、PowerShell は `& { … }` で包みます（端末に貼られたときに、変数 `U`・`S`・`D` と `/usr/bin/sum` を覆い隠す関数 `sum`、`$ErrorActionPreference` などを呼び出し元のシェルに残さないためです）。
  置いた後、置き場が PATH に無ければ利用者の PATH に足します（利用者の決定。kit・MCP・hook・CLI の文面と AI の許可のパターン `Bash(looptrack issue:*)` は素の `looptrack` のまま）。断片は `internal/setuppath` の 1 か所に置き、setup の手順と doctor が共有します。
  - 冪等です。いまの PATH に置き場があれば何も書きません。起動ファイルに同じ行があれば足さず、Windows は `Path` に同じ項目があれば足しません。比べるときは `%…%` を展開して末尾の `\` を外し、大小を区別しません。書けなくても init は続けます（hook は絶対パスで配線され、doctor と要約が知らせます）。
  - macOS・Linux は利用者の既定のシェル（`$SHELL`）の起動ファイルに、PATH に無いときだけ足す 1 行（`case ":$PATH:" in … esac # looptrack`）を書きます。zsh は `~/.zshenv` です（環境に `ZDOTDIR` があって HOME と違えば `$ZDOTDIR/.zshenv` にも。zsh が起動のときに読むのは環境の `ZDOTDIR` の下、無ければ HOME の下の `.zshenv` です。`~/.zshenv` の中で `ZDOTDIR` を決めている利用者のシェルから流すと `ZDOTDIR` が環境にあるので、そこにだけ書くと、`ZDOTDIR` を持たない新しい端末や GUI から起動した AI が読みません）。bash は `~/.bashrc` とログインのシェルが読むファイルです（`~/.bash_profile` → `~/.bash_login` → `~/.profile` の最初にあるもの。どれも無ければ `~/.profile`。`~/.bash_profile` を新しく作ると `~/.profile` が読まれなくなるので作りません）。fish は `${XDG_CONFIG_HOME:-$HOME/.config}/fish/conf.d/looptrack.fish`、それ以外（sh・dash・ksh・不明）は `~/.profile` です。
  - 選んだ理由（根拠）: zsh の文書（Startup/Shutdown Files）では、`.zshenv` だけがログインでも対話でもない `zsh -c` を含む全部の起動で読まれます。`.zprofile` はログイン、`.zshrc` は対話のときだけです。AI のアプリはコマンドを `$SHELL -c` か `-lc` で流します。Codex は `-lc` か `-c`（ソース `codex-rs/core/src/shell.rs`。2026-10-01 に確認）、Claude Code のデスクトップ版の Bash ツールは `/bin/zsh -c 'source <スナップショット> …'`（この開発機の `ps` で実測。2026-10-01）で、どちらも `.zshrc` を読みません。Claude Code はスナップショットの最後の `export PATH=…` で PATH を決めますが、スナップショットを作るアプリのプロセスの PATH は、`.zshrc` にだけ書いた項目を含んでいました（実測。デスクトップのアプリ本体は `PATH=/usr/bin:/bin:/usr/sbin:/sbin` で、子の claude は利用者のシェルの環境を読み直しています。対話のシェルで読み直していると推測しますが、方法は未確認）。`.zshenv` は対話のシェルでも読まれるので、この経路でも効く見込みです。rustup も zsh には `.zshenv`、bash には既存の bash の起動ファイルと `.profile` に書きます（`src/cli/self_update/shell.rs`）。
  - bash の `-c`（ログインでも対話でもない）はどの起動ファイルも読みません。この形で流す AI が頼るのは AI のアプリのプロセスの PATH（利用者のシェルの環境から作られていれば足した行が効く）です。fish を既定のシェルにしている利用者の AI のシェル（多くは bash か zsh）にはこの行が届かないことがあります（推測・未実測）。Copilot CLI と Codex の実機の確かめは未実施です。
  - Windows は利用者の環境変数 `Path`（`HKCU\Environment`）に足します。`setx` は 1024 文字で切り詰めるので使いません。`[Environment]::SetEnvironmentVariable('Path', …, 'User')` は値の種類を `REG_SZ` にして `%USERPROFILE%` のような項目を展開されなくするので、レジストリを展開せずに読み（`DoNotExpandEnvironmentNames`）元の種類（無ければ `REG_EXPAND_SZ`）のまま書きます。開いているアプリ（エクスプローラ）への通知（`WM_SETTINGCHANGE`）は `SetEnvironmentVariable` の User が書いた後に送るので、使い捨ての変数 `LOOPTRACK_PATH_REFRESH` を置いて消すことで送ります。Windows の実行時の振る舞いは CI（Windows）の実行を見るまで未実証です。
  - その場の端末: 断片は包み（サブシェル・`& { }`）の中で動くので、貼った端末の PATH は変わりません（包みの外に PATH の変更を残すと「呼び出し元に残さない」に反するため、残しません）。足したとき（または起動ファイルに既にあったとき）は「AI のアプリと端末を開き直す」を出し、setup の手順の見出しも AI にそれを利用者へ伝えさせます。
  - PATH で解決できないことを知らせるのは、控えの置き方が server のときの `looptrack doctor`（直し方と、PATH を足すだけのコマンド）と SessionStart の要約（setup の手順の再実行と doctor）です。導入済みだと setup は手順を返さないので、doctor が同じ断片を単独の形で示します。要約が見る PATH は AI のアプリが hook に渡す PATH で、AI がコマンドを流すシェルの PATH（起動ファイルを読むぶん広いことがある）とは別です。
  置き場にデスクトップ版の symlink（Windows は印つきのコピー）など配布物と違う looptrack があれば、サーバ版の setup は配布物に置き換えます（symlink はリンクだけを置き換え、リンクの先には触りません。利用者の承認済み）。
  サーバ版の利用者の手元にあるのは setup が配布物から置いた looptrack だけ、という前提です（利用者の決定）。版の新旧は比べずに配布物にそろえます。CLI から SHA-256 をサーバへ送る案（DB の列を足す）は採りません。
  版の比較は導入済み通知の側だけで行い、古ければ【配布スクリプトの更新】が setup の手順（取得 + init の 1 つ）を示します。
  デスクトップ版はアプリの中の実体を使い、メニューからこの置き場にリンクを作ります。
- 導入済み通知（§6）に `client.version` を足し、実行ファイルの版で【配布スクリプトの更新】を出します。直すのは setup の手順（取得 + init の 1 つ）です。案内と setup の手順は PATH の looptrack・CLI の既定の接続先・AI の作業環境にだけある環境変数に頼るもの（`self-update`・`--url` の無い init）を返しません（利用者の端末では手元のローカルモードに向くため）。
- macOS の CLI はブラウザ経由で取得しなければ検疫が付きません。公式の配布物の darwin の実行ファイルは配布元の Developer ID で署名・公証します。
  Windows は当面署名しません。`SHA256SUMS` は minisign で署名し、`self-update` は埋め込んだ公開鍵で確かめます（手順は [RELEASE.md](RELEASE.md)「署名」）。
  `self-update` は配布の一覧の version と署名された版（`SHA256SUMS` の中の実行ファイルの名前と、リリースの trusted comment `looptrack <版> SHA256SUMS`）を照らし合わせ、違えば置き換えません。手元より古い版へ置き換えるのは `--force` のときだけです。
  署名の確かめ方（minisign）・trusted comment の読み方・実行ファイルの名前・`SHA256SUMS` の引き方は `internal/relsig` の 1 か所に置き、`self-update` と下の「新しい版の確認」が共有します。
- `self-update` の取得元は 2 つ。`--from` が無く `--url` か `LOOPTRACK_API_URL` があればサーバの配布（`/api/v1/dist`）から取ります。`--from` が無くどちらも無ければ GitHub のリリースから取ります。
  片方の失敗でもう片方へ自動で切り替えることはしません（利用者の決定）。`--from github` と `--url` を一緒に渡すと終了コード 2。
  GitHub の経路（`internal/client/selfupdate/github.go`）は下の「新しい版の確認」の `updatecheck.Checker` で版を選んで署名と版を確かめます。資産の名前は `updatecheck.ArchiveAsset`（サーバ版の書庫）。
  書庫は上限つきで取り、署名された `SHA256SUMS` の書庫の行と照合してから `<書庫の名前から拡張子を除いたもの>/looptrack[.exe]` だけを取り出す。
  `..` を含む名前のある書庫は丸ごと拒み、別名・ふつうでないファイル・上限を超える大きさは取り出しません。
  取り出した中身は同じ `SHA256SUMS` の `relsig.BinaryName` の行と照合し直し、サーバの経路と同じ置き換え（Windows は `.old`）で入れる。
  署名は必須です。公開鍵の無いビルドは GitHub に問い合わせずに止まり、`LOOPTRACK_UPDATE_URL` で確認先を差し替えても置き換えません。`LOOPTRACK_UPDATE_CHECK=off` なら問い合わせません（サーバの経路はこの値を見ない）。
  置き換えるのは今の版より新しい版があるときだけで、`--force` は受けません（終了コード 2）。古い版へ戻す道を作らないためです。
  `.app` の中と install.sh で入れたサーバは、この経路でも置き換えません。hook の中からは呼びません。

#### 新しい版の確認（デスクトップ版・サーバ版の共通部分）

`internal/updatecheck` に置きます。知らせ方（トレイ・画面の帯・管理画面・doctor・起動時のログ）と置き換えは、デスクトップ版とサーバ版がそれぞれ受け持ちます。
呼んでいるのはデスクトップ版（§5-4「新しい版の知らせ」）・`looptrack serve`（下の「サーバ版の知らせと自動の置き換え」）・`self-update` の GitHub の経路（上の「配布と更新」）です。

| 項目 | 決定 |
| -- | -- |
| 確認先 | 既定は公開リポジトリのリリースの一覧（`https://api.github.com/repos/howashoji/looptrack/releases?per_page=100`）。`/releases/latest` は使いません。Latest が何を指すか（rc を Latest として公開することもある）に依らず、チャンネルで選ぶためです |
| 選び方 | 下書きと、`v` で始まる semver（`relver`）でないタグ（`appimage-runtime-source-20251108` など）を除き、チャンネルで追う版のうち最も新しいものを選びます。一覧の並びには依りません |
| チャンネル | `stable`（正式版だけ）と `prerelease`（rc も含める）。既定は今の版で決めます（今の版が rc なら `prerelease`）。プレリリースかどうかは、タグの版（`-rc.1` など）と GitHub の prerelease の印の**どちらか**で見ます（rc を Latest として公開しても rc として扱います） |
| 署名 | 選んだ版が今の版より新しいときだけ、そのリリースの `SHA256SUMS` と `SHA256SUMS.minisig` を取り、埋め込みの公開鍵（`selfupdate.MinisignPublicKey` を呼ぶ側が渡す）で確かめます。trusted comment が `looptrack <版> SHA256SUMS` の形なら版がタグと同じこと、呼ぶ側が資産の名前（例 `looptrack_<版>_<os>_<arch>`）を渡したなら、その名前が署名された `SHA256SUMS` とリリースの資産の両方にあることを確かめます。どちらでも版を確かめられない（版を持たない trusted comment で名前も渡さない）ときも、新しい版として扱いません。確かめられなければ前の候補へは戻らず、誤りとして残します |
| 公開鍵の無いビルド | 確認先が GitHub なら通信せず、新しい版を知らせません（`no_key`）。確認先を差し替えたときだけ、署名を確かめずに知らせます（`signed` が false） |
| 確認しない設定 | `LOOPTRACK_UPDATE_CHECK=off` か、控えのファイルの `"check": "off"`（メニューの切り替え）。**どちらかが off なら通信しません**（環境変数の `on` で控えの off は覆りません）。今の版が比べられない版（`dev`・日付-コミット ID）のときも通信しません |
| チャンネルの設定 | `LOOPTRACK_UPDATE_CHANNEL`（`stable` / `prerelease`）> 控えの `"channel"` > 今の版 |
| 確認先の差し替え | `LOOPTRACK_UPDATE_URL`（GitHub の API と同じ形の JSON を返す `https://` の URL だけ）。取得はどれも `https://` だけで、転送先も https に限ります |
| 分からない値 | 上の 3 つに分からない値があれば通信せず、誤りとして残します（取り違えた設定で通信しないため） |
| 頻度 | 起動時に 1 回、その後は 24 時間ごと（`Runner`）。メニューで入れ直したときは `Wake` で待たずに確かめます。設定は毎回読み直すので、止めれば次の回から通信しません |
| 控え | `update-check.json`（置き場は呼ぶ側が決める。所有者だけが読める権限で書く）に、利用者の設定（`check`・`channel`）と最後の結果（時刻・今の版・チャンネル・確認先・状態・見つけた版・資産の URL とハッシュ・誤りの文面を日英で・通信の失敗か（`transient`））を残します。最後に成功した結果（`up_to_date` か `available`）は `last_ok` にも残し、通信に失敗した回に前の知らせを残すのに使います（確認を止めると消します）。壊れていれば空として読みます |

#### サーバ版の知らせと自動の置き換え

`looptrack serve`（チームのサーバ・ローカルモードの serve とも。`cmd/looptrack/serve_update.go`）は、上の確認で新しい版を知らせます。**置き換えは既定では行いません**。これは利用者の決定で、自動の置き換えは `install.sh --auto-upgrade on` で有効にしたときだけ行います。コンテナのイメージは自動では置き換えずに知らせるだけです。

| 項目 | 決定 |
| -- | -- |
| 確認 | 起動時に `updatecheck.Runner` を動かします（起動時に 1 回・その後 24 時間ごと・終了で止める）。公開鍵は cmd/looptrack が `selfupdate.MinisignPublicKey` を渡します（鍵の無いビルドは GitHub に通信しません）。資産の名前は `updatecheck.ArchiveAsset`（`looptrack_<版>_<os>_<arch>_server.tar.gz`、Windows は `.zip`。release.yml の書庫と同じ）で、その書庫が署名された `SHA256SUMS` とリリースの両方に無い版は知らせません。止めるのは `.env` の `LOOPTRACK_UPDATE_CHECK=off`（サーバにメニューは無いので、控えの `check` は使いません） |
| 控えの置き場 | `$STATE_DIRECTORY`（install.sh の unit の `StateDirectory=looptrack`。`/var/lib/looptrack`。unit のサンドボックスで書けるのはここだけ）→ SQLite の DB と同じディレクトリ（compose の `/data`・ローカルモード）→ どちらも無ければ控えを書きません（MySQL の compose など。同じプロセスの中だけ `last_ok` をメモリに持ちます） |
| 知らせの決め方 | `updatecheck.NoticeFor`（今回の結果と、最後に成功した結果。起動時は控えの `last_ok`）。通信に失敗した回も前の知らせを残します（デスクトップ版と同じ） |
| 起動時のログ | 確認のたびに `update-check` の 1 行（`Result.String()`）を残し、新しい版があれば Warn で「新しい版・今の版・更新の 1 行（`updatecheck.ServerUpgradeCommand` = `curl … install.sh \| sudo sh -s -- --upgrade`）」を出します（`cmd.serve.update_available`。言語は serve の環境で決める） |
| 管理画面の帯 | 共通ヘッダの帯（`layout.html` の `update_notice`。`server.Config.UpdateNotice` と `UpdateServer`）を、**role が admin の利用者にだけ**出します（member には出しません）。新しい版・今の版・リリースのページ・更新の 1 行・止め方（`.env` の `LOOPTRACK_UPDATE_CHECK=off`）と、コンテナのイメージは自動では置き換わらないことを書きます |
| doctor | `GET /api/v1/dist` の応答に、トークンの利用者が admin のときだけ `server_update`（`version`・`current`・`url`・serve なら `command`）を付けます（member と券の一覧 `/setup/<券>/` には付けません）。`looptrack doctor` は、それがあれば注意の行でサーバの新しい版と更新の 1 行を出します（古いサーバは付けないので何も出しません） |
| 自動の置き換え | `install.sh --auto-upgrade on|off`（既定は off・印の `AUTO_UPGRADE`）。on は systemd に限り、install.sh の写し `/usr/local/lib/looptrack/install.sh`（root 0755。ディレクトリも root 0755）・`looptrack-upgrade.service`（oneshot。`ExecStart=/bin/sh <写し> --upgrade --require-signature --yes --only-newer`）・`looptrack-upgrade.timer`（`OnCalendar=daily`・`RandomizedDelaySec=1h`・`Persistent=true`）を置きます。**timer は install.sh を取り直しません。** 写しを新しくするのは人が install.sh を動かしたとき（1 行か手元のファイルで、入れる・`--upgrade`・`--auto-upgrade on`）だけで、手元のファイルならそのファイルを、1 行（`$0` がファイルでない）なら同じ URL から取り直したもの（2 行目の印と `sh -n` を確かめる）を写します。timer の回で取るのは書庫だけで、書庫は SHA256SUMS と minisign の署名で確かめます（有効にするときに minisign が要ります）。`--only-newer` は取得した版が入っている版より新しい semver のときだけ置き換えます。compose・`--no-start` では on にできません。`--upgrade` のたびに設定どおりに入れ直し、`--uninstall` で外します |
| 無人の更新 | `--yes` で尋ねる端末が無い `--upgrade`（timer の回）は、サービスを止めたままにしません。① MySQL では、止める前に新しい版の `looptrack migrate --check`（未適用があれば終了コード 3）で確かめ、未適用があれば置き換えずに 0 でない終了コードで終わります（migrate の後に新しい表の権限を与え直す資格情報を無人では尋ねられず、MySQL の DB は控えから戻せないため。サービスは今の版のまま動き、知らせは続きます）。② 止めた後の失敗（migrate・権限の欠けた表・`/healthz`）は、前の実行ファイル（`looptrack.prev`）に戻し、SQLite なら DB を止めた直後の控えに戻して、前の版で起動し直し、理由を journal に残して 0 でない終了コードで終わります（`rollback_upgrade`。印は前の版のまま。次の日の回も同じ理由なら同じく戻ります）。端末のある手動の `--upgrade`（尋ねて grants を流す）は変わりません。compose の `--upgrade` は対象外です（自動の置き換えが無いため） |

#### 既定で切の機能の知らせ

プロジェクト別ルールで入れる機能は、足した版に上げても切のままです。どこでも切なら誰も気づきません。
そこでサーバはアーカイブしていないどのプロジェクトでも切の機能を 3 か所で知らせます。
判定は `internal/service/feature_notices.go` の 1 か所に置き、見せる側はそこを呼ぶだけです。

| 項目 | 決定 |
| -- | -- |
| 対象 | `service.DefaultOffFeatures` の一覧です。いまは並びの順に会話記録の `session.transcripts`（1.1.0 で追加・§9-8）と、2.0.0 で足した `decision.requests`・`stages.view`（§9-10）・`vcs.facts`・`gates.enforce`（§9-13）の 5 件です。2.0.0 以降に作ったプロジェクトは `decision.requests`・`stages.view`・`gates.enforce` が入で始まる（§9-1 の「新しいプロジェクトのルール」）ので、そうしたプロジェクトが 1 つあればこの 3 件は知らせません。次の機能も一覧に 1 件足せば 3 か所すべてに出ます |
| 判定 | アーカイブしていないプロジェクトが 1 つ以上あり、そのどれでもルールが切のときに知らせます（`FeatureCount.OffEverywhere`）。読めないルールは切と数えます。プロジェクトが 0 件なら知らせません |
| 起動時のログ | `looptrack serve` が起動時に、該当する機能ごとに Warn を 1 行残します（`cmd.serve.feature_off`。属性は `feature` と `since`）。ルールを読めなくても起動は止めず、その旨だけを残します |
| 管理画面 | `/looptrack/admin/projects`（管理者だけ）のプロジェクトの一覧の上に、知らせと入れ方を出します（§3-1） |
| `looptrack features` | 管理用のサブコマンドです（`LOOPTRACK_DSN` の経路・`cmd/looptrack/features.go`）。機能ごとに入のプロジェクトの数を「N 件のうち M 件」の形で出し、どこでも切なら知らせと入れ方を添えます。終了コードは結果によらず 0 で、DB を開けないときだけ 1 です。install.sh の `--upgrade` が名前で呼ぶので、名前は変えません |
| 入れ方の文 | `looptrack project rules show <slug>` で今のルールを見て断片（`"session": {"transcripts": true}`）を足し、全体を `looptrack project rules set <slug> -` に渡す、と書きます。rules set はルールの全体を置き換えるので、今ある鍵を残すよう添えます。会話記録では、送る端末に `LOOPTRACK_SESSION_TRANSCRIPTS=1` も要ることを続けます |

#### 前段のプロキシの確かめ

前段のリバースプロキシの本文の上限（nginx の `client_max_body_size`。既定 1MB）が足りないと、会話記録のチャンクは前段が JSON でない 413 で止めます。
サーバには届かずログにも残らないので、管理者には知る手段がありませんでした。
`looptrack check-proxy [--url <基点>]`（`cmd/looptrack/checkproxy.go`・`internal/proxycheck`）は実際のチャンクと同じ経路へ同じ大きさの本文を送って確かめます。DB は開きません。

| 項目 | 決定 |
| -- | -- |
| 送り先 | `.env` と同じ変数 `LOOPTRACK_PUBLIC_URL` と `LOOPTRACK_BASE_PATH`（無ければ `/looptrack`）をつなぎ、後ろに `/api/v1/transcripts/0/chunks` を付けます。`--url` を渡すと、その基点（接頭辞まで含めた URL）の後ろに付けます。公開の URL が無いか http(s) でなければ、確かめなかった旨を出します |
| 送るもの | チャンクの既定の上限（`store.DefaultTranscriptMaxChunk`。32MiB）の大きさの 0 のバイトを、認証なしで POST します。`Expect: 100-continue` を付けるので、前段が見出しだけで 413 を返せば本文は流しません。転送は追わず、最初の応答で判定します。締切は 2 分です |
| 判定 | looptrack の誤りの形の JSON（`error` の鍵に `code` か `message` を持つ。looptrack の 401 など）なら、本文は looptrack まで届いたので足りています。そうでない 413 なら前段の上限が足りません。`error` を持たない JSON の 413 も前段のものとみます。クライアントが「前段の上限」と判じる形（`internal/client/api` の `ProxyBodyLimit`）と同じ境目です。nginx なら `client_max_body_size 33m;` を書いて読み込み直す旨を出します。つながらないときと、ほかの応答は「確かめられなかった」です（ホストから自分の公開 URL に届かないこともあります） |
| 確かめきれない前段 | 読んだ大きさで止める前段（Caddy の `request_body` の `max_size` など）は塞ぎません。looptrack は認証が無ければ本文を読まずに 401 を返すので、その前段は上限に届く前に後段の応答を返し、「足りている」と出ることがあります。実際の送信が前段の 413 で落ちれば利用者の `summary` に出て、その場で気づけます。足りているときの出力にもこのことを書きます |
| 書き込まないこと | looptrack は経路より先に認証を見ます。トークンの無い要求には JSON の 401 で応え、会話記録には何も書きません。ID 0 の会話記録はありません |
| 終了コード | 知らせるだけなので、どの判定でも 0 です。引数の誤りだけが 2 です |

#### install.sh の起動の後の確かめ

install.sh は起動を確かめた後に、管理用のコマンドを呼びます（`after_start_checks`）。
どれが失敗しても warn を出して続け、入れる作業と更新は止めません。

- 新しく入れたときと `--upgrade` の後にホストに置いた実行ファイルで `looptrack check-proxy --url <公開の URL>` を呼び、出力を字下げして示します。`LOOPTRACK_LOCAL_MODE=1` は前段を置かないので飛ばします。
  compose でもホストの実行ファイルで呼びます。イメージは FROM scratch で CA 証明書を持たず、コンテナの中からでは https の公開の URL に TLS でつながらないからです。DB と `.env` は読みません。
- `--upgrade` の後には `looptrack features` も呼んで既定で切の機能と入れ方を示します。DB を読むので、サービスと同じ利用者・同じ `.env` で呼びます（`app_run`）。上げても既定で切のものはここで示さないと誰にも知らされないからです。
- `--no-start` ではどちらも呼びません。

#### トークンレポートの PDF

signintech/gopdf（MIT）と BIZ UDGothic（ライセンス文を NOTICE に同梱）を使います。表のモデルは `internal/reporttable` に置いて Excel と共通にします。
列幅は実フォントの寸法で決めます。unipdf は AGPL なので使いません。

#### 互換性の確かめ方

| 対象 | 方法 |
| -- | -- |
| CLI | httptest の偽 API がフィクスチャの応答を返し、受けた要求（method・path・本文・X-Looptrack-* ヘッダ）を記録します。それを golden と比べます。golden には stdout・stderr・終了コード・要求の列・書いたファイルを記録します（全サブコマンド × 正常・401・404・409・422・通信断 × `--json` の有無）。時刻・一時パス・版・ホスト名・乱数は正規化します |
| 変更系 | 上に加えて、実サーバで同じ台本を流した最終 DB 状態（イベントを含む）を比べます |
| usage_snapshot（最重要） | 合成の会話記録（Claude Code: message.id の重複・subagents / Codex: token_count）で payload の**完全一致**を見ます。実データはリポジトリに入れません |
| hook | AI ごとの匿名化した入力のフィクスチャで、Event と Result の往復・fail-open を確かめます |
| PDF | 抽出したテキストと列幅で比べます |
| CI | 3 OS で Go のテストを実行します（linux・Windows は毎回、macOS は週次と手動の `full`。契機は手動と週次だけ。RELEASE.md「CI」） |

### 5-2. 導入・使い方・着手（init / guide / next）

AI が 1 回の操作でこのシステムの使い方とルールを理解し、ループ運用に組み込めるようにします。
回数はどれも 1 回です。導入は `looptrack issue init`・ルールの読み込みは `guide`・着手は `next` で行います。

#### guide（使い方とルールを 1 回で返す）

| 項目 | 決定 |
| -- | -- |
| 返すもの | 1 つの Markdown です。中身は下の ① ② ③ です |
| 経路 | `GET /projects/{slug}/guide`（JSON: `markdown` `common` `rules[]` `doc` `doc_source`。`?format=md` で Markdown だけ）・`looptrack issue guide [--json]`・MCP の `guide` ツール。3 つとも同じ言語で同じ Markdown を返します（テストで一致を確かめます） |
| 共通規則の置き場 | **イメージに埋め込みます**（日本語が元の定義の `internal/guide/common.md`・英語は `internal/guide/en/common.md`）。ツール名やサブコマンドに依存し、サーバの版と一緒に変わるためです。**言語は組み立てる側が決めて渡します**（REST は `reqLang`・MCP は接続の言語。`guide.Compose(lang, …)`）。運用文書（`in.Doc`）は利用者が登録した自由文です。どちらの言語でも原文のまま返します |
| 運用文書の置き場 | **DB に持ちます**（`project_guides`・マイグレーション 0005）。登録は管理者が `looptrack project guide set <slug> <file\|-> [--source 名前]`（`show` / `clear`）で行います。元の文書は従来どおりファイル（例 `docs/projects/<slug>.md`） です。直したら登録し直します（`deploy/rules/<slug>.json` → `project rules set` と同じ運用）。**イメージに埋め込まない理由**: 埋め込むと新しいプロジェクトの追加や文書の直しのたびに配置（ビルド・停止）が要ります。別リポジトリのプロジェクトが自分の文書を載せることもできません。`projects` の列にしないのは、一覧や権限判定で毎回読む行を重くしないためです |
| 権限 | プロジェクトの閲覧権限があれば読めます（viewer も可）。見えないプロジェクトは 404 です |

guide が返す Markdown の中身:

1. 共通規則: `docs/AI-GUIDE.md` の要点です。次を含みます。
   - 冒頭の「このシステムで何が整うか」（3 層のループ。文面は §9-3-8）
   - ループの 1 周（人の判断待ち・外からの反応を含む。§9-3-5）
   - 起票と編集・変えられないもの・困ったとき
2. プロジェクト別ルール: `projects.rules` をルールごとの日本語に直したものです。知らないキーは隠さず JSON をそのまま出します。
3. 運用文書: `docs/projects/<slug>.md` 相当です。見出しを 2 段下げて ① ② と構造をそろえます。

#### next（ループ運用の着手）

経路は `POST /projects/{slug}/next`（`{dry_run, comment, override_reason, types[], assignee}`）・`looptrack issue next [--dry-run] [--comment] [--type] [--override] [--assignee] [--json]`・MCP の `next` ツールです。実装は `internal/service/next.go` にあります。

| 規則 | 内容 | 理由 |
| -- | -- | -- |
| 1. 着手中を優先 | **自分が担当の In Progress**（担当者で見ます）があれば、状態を変えずにそれを返します（`resumed`）。細かい決まりは表の下の「規則 1 の詳細」にあります | 周の途中で呼び直しても作業対象が変わりません。同じ利用者の AI を並行して動かしても、他のセッションの着手中を横取りしません。§9-2 は利用者単位なので、セッションの区別はここで残します。epic は子の束ねで、作業の単位ではありません。着手中の epic を返すとループが実作業に進めません。`types` を指定しても着手中が優先されて効きませんでした |
| 2. 候補 | 着手可能（`ready`）のうち、次をすべて満たすものです。状態が **Todo**（Backlog・In Review は対象外）で、型が `types`（既定は **epic 以外**）に入ること。**未クローズの子イシューが無い**こと（子から先に着手します）。**担当が自分か未設定**であること（§9-2。他人・印付きの担当は取りません）。並びは `ready` と同じで、優先度順・同順位は ID 昇順です。ただし規則 1 の `containers` があれば、その子孫（parent を辿って届くもの）を先に見ます | 要件や epic のように子で進めるものに誤って着手しないためです。他人に割り当てたものも取りません |
| 3. ルールで見送り | 候補ごとに In Progress への変更をプロジェクト別ルールで判定します。違反する候補は見送って次を見ます（`skipped[]` に理由）。たとえば `forbid_status` が In Progress を禁じていれば、その候補は見送ります。最初に通った候補を In Progress にします（`started`・`--comment` は同時コメント）。`dry_run` は何も変えずに返します（`would_start`） | プロジェクト固有の分岐をコードに入れずにルールの意図に沿えます |
| 4. 全部見送り | 候補はあったのに全部ルールで見送ったときは、最初の違反を 422 で返します。`next --comment "…"`（コメント必須のルール）や `--override` を案内します | 次に打つコマンドを示すためです |
| 5. 二重着手の防止 | 状態の変更は、ロックした時点の状態が判定時と同じ（Todo）ときだけ行います。違えば見送って次の候補へ進みます。担当の規則（§9-2 の R2）もロックの中で判定します。他人が担当になっていれば見送ります | 同時に呼んだ 2 つの AI が同じイシューに着手しないようにします |
| 6. 担当 | 着手（started）したときに担当が未設定なら自分が担当になります（§9-2 の R1）。`assignee`（CLI は `next --assignee`）を指定すると着手と同時にその人を担当にします（resumed・dry_run では使いません） | |
| 権限 | editor 以上が要ります（dry_run も）。viewer は 403 です | |

規則 1 の詳細:

- セッション ID があるときは自分の別のセッション（または端末）が In Progress にしたものを除きます。見るのは `issue_events` の最後の着手の主体とセッションです。他の利用者が着手して自分に割り当てたものは取ります。
- **除くのは両方のセッション ID が分かっていて種類も同じときだけです**（`service.ComparableSessions`）。
- 着手のイベントにセッション ID が無いもの（画面・送らないクライアント・人の操作・取り込んだまま）は見分けられません。種類の違う ID（MCP の接続 ID）も同じです。これらは従来どおり自分の着手として扱います。
- MCP の着手を後から会話に結んだもの（§6「MCP の操作を会話に結ぶ」）は、結んだセッション ID で比べます（見る側が会話のセッション ID を名乗っているときだけ）。
- MCP から呼んだときも合鍵（§6「セッションの見分け方」）が届いていれば、呼んだ側は会話のセッション ID になります。同じ利用者の別の会話が着手したものは「別のセッション」として除き、自分の会話が着手したものは自分のものとして返します。届いていなければ従来どおり接続 ID か空です。
- ただし種類が違って比べられないとき（どちらの ID も分かっているとき）は `cross_path_sessions[]` に並べます。`text` には「別の経路（CLI / MCP）で着手されています。同じセッションかは判定できません」を出します（着手中としては返します）。
- セッションが無ければ担当が自分のものを全部見ます。担当が未設定の In Progress（取り込んだまま等）は従来どおり着手のイベントで判定します。
- 複数あれば優先度順の先頭を返して残りを `others` に並べます。
- 作業の単位でないものは着手中として返しません。未クローズの子を持つもの（束ね。epic・要件など）は `containers[]` に並べます。型が `types`（既定は epic 以外）に入らないものは `outside_types[]` に並べます。どちらも `text` に 1 行ずつ出ます。残りが無ければ規則 2 へ進みます。
- 同じ利用者の別のセッションが着手したものは `other_sessions[]` に並べ、`text` に「別のセッションが着手しています」の 1 行を出します。担当者欄は同じ利用者なので、状態からはセッション ID でしか見分けられません。

応答は次の形です。

`{action, message, issue（全文つき）, from, acceptance（「## 受け入れ条件」節）, verify（「## 検証コマンド」節。無ければ null。§9-3-1）, change_scope（「## 変更範囲」節。無ければキーごと出さない。§8「変更範囲の確認」）, related {parent, blocked_by[], traces[], children[]}（各 id・title・type・status。無い ID は missing）, others[], containers[], outside_types[], skipped[], next_steps[], text}`

返すイシューに最新のセッション要約があれば `latest_digest`（summary の項目と同じ形・§9-7）が付きます。`text` には、それが別のセッションの要約（`other_session: true`）のときだけ、メッセージの直後に端末のラベル・経過・抜粋を出します。

- `text` には受け入れ条件の後に「検証コマンド（`looptrack issue verify <ID>` で実行して記録する）」の一覧が出ます（節があるときだけ）。
- 変更範囲の節があれば、`text` の検証コマンドの後に見出しと「触る」「触らない」の 2 行が出ます。`change_scope` の `problems` は読めなかった語の理由です。
- `text` は人と AI が読む形です。CLI はこれをそのまま出します。MCP のツール結果の本文も同じです。
- 候補が無ければ `action: none` になります。`ready` / `summary` を見て利用者に相談するよう返します。
- 着手（started）したら CLI はトークンのスナップショットを送ります（§9-5 の経路 ①。op は status）。
- started の応答にも他の状態変更と同じく `usage_notice`（§9-5 の経路 ③）が載ります。CLI は付与に失敗したときだけ表示します（`after_change`）。MCP はツール結果の本文の末尾に付けます。
- In Progress への判定も `set_status` と同じ関数（`checkStatus`）を通ります。`usage.require_on_close` などトークン計測の規則も同じように効きます。In Progress は対象外。

#### init（導入の一発化）

`looptrack issue init --project <slug> [--agent claude-code|codex|copilot|other] [--url] [--dir] [--source link|copy|server] [--dry-run] [--force] [--mcp] [--no-freshness] [--no-usage] [--no-summary] [--no-session-bind] [--no-transcript] [--no-skill]`。
プロジェクトを載せるときの手作業（[ADD-PROJECT.md](../ADD-PROJECT.md) §4）を 1 回のコマンドにまとめます。

| AI | 書くもの |
| -- | -- |
| Claude Code（既定） | `.claude/settings.json` などに書きます。詳細は表の下の「Claude Code に書くもの」です |
| Codex | `.codex/hooks.json` などに書きます。詳細は表の下の「Codex に書くもの」です |
| GitHub Copilot | `.github/hooks/looptrack.json` などに書きます。詳細は表の下の「GitHub Copilot に書くもの」です |
| その他 | **案内文だけ**を出します（CLI の置き方・環境変数・指示ファイルに書くこと・MCP の URL・フックがあれば `looptrack hook usage`・`installed --agent other`）。`--source` / `--dist` を付けたときは CLI の配置だけ行います（setup ツールの手順が使います） |

Claude Code に書くもの:

- `.claude/settings.json` の `env`（`LOOPTRACK_API_URL`・`LOOPTRACK_PROJECT`）
- 同じファイルのフック
  - SessionStart の `summary --limit 12 --agent claude-code`（導入済み通知を兼ねます・§6）。`--agent` の無い古い配線には付け足します。
  - 鮮度ガード（UserPromptSubmit / PostToolUse の mark・Stop の check）
  - トークン計測（PostToolUse `mcp__.*`・Stop・SessionEnd の `usage`）
  - MCP の呼び出しの合鍵（PreToolUse `mcp__.*` の `issue-session-bind`・§6「セッションの見分け方」。`--no-session-bind` で外せます）
  - 会話記録の自動送信（Stop・SessionEnd の `transcript`・§9-8「hook」。2 つの鍵が切なら何もしません。`--no-transcript` で外せます）
  - 判断の依頼の答えの記録（PostToolUse `AskUserQuestion` の `post-ask-decision-answer`・§9-12「プロンプトでの回答」。loop の有無に関わらず書きます）
  - 判断の依頼の問いを見せる前の照合（PreToolUse `AskUserQuestion` の `pre-ask-decision-check`・§9-12「プロンプトでの回答」。loop の有無に関わらず書きます）
- コマンドのルートは `${CLAUDE_PROJECT_DIR:-$(git rev-parse --show-toplevel 2>/dev/null || pwd)}` にします。VS Code の Copilot や Copilot CLI もこの hooks を読みますが、`CLAUDE_PROJECT_DIR` を渡さないためです。hook は Claude Code 以外から起動されたと分かると何も出さずに exit 0 で終わります。
- `permissions.allow` の `Bash(looptrack issue:*)`
- **スクリプトは 1 つも置きません**。
- `.claude/skills/issue/SKILL.md`・`CLAUDE.md` の案内節・`.gitignore` の `.claude/.looptrack-freshness/`
- `--mcp` なら `.mcp.json` の `looptrack`

Codex に書くもの:

- `.codex/hooks.json` に SessionStart の `summary --agent codex` を書きます。
- 同じファイルに、PostToolUse（matcher `mcp__.*`）/ Stop / SessionEnd の `looptrack hook usage` を書きます。Codex は英数字・`_`・`|` だけの matcher を完全一致で比べます。`mcp` のような短い matcher は MCP のツール名に合いません。
- 同じファイルに、Stop / SessionEnd の `looptrack hook transcript`（会話記録の自動送信・§9-8「hook」。`--no-transcript` で外せます）を書きます。
- コマンドには `LOOPTRACK_API_URL=… LOOPTRACK_PROJECT=…` を前置します。パスは `git rev-parse --show-toplevel` から引きます（Codex の文書の推奨）。
- `AGENTS.md` の案内節も書きます。操作は MCP のツールが主で、CLI は MCP に無い操作だけに使います。
- スクリプトは Claude Code と同じ場所です。
- プロジェクトの `.codex/config.toml` には `[shell_environment_policy]` の `set`（`LOOPTRACK_API_URL`・`LOOPTRACK_PROJECT`。AI が打つ CLI 用）を書きます。無ければ末尾に足します。既にあれば書き換えずに案内します。サンドボックスのネットワークの許可は書きません。
- loop の配線には接続先を前置しません。loop の hook は環境に `LOOPTRACK_API_URL`・`LOOPTRACK_PROJECT` が無いとき、作業ディレクトリの git のルートの `.codex/config.toml` の `shell_environment_policy.set` から補います（`internal/client/hook/loop/installconn.go`。init が書く 1 行のインライン表を読み、読めなければ補いません。環境の値が優先します）。配線を書き換えると、導入先は init と hook の信頼のやり直しが要るからです。URL を補ったときは環境の `LOOPTRACK_TOKEN` を hook とその子の環境から外し、資格情報のファイルのその URL の項目だけを使います。リポジトリの中のファイルが指す URL へ環境のトークンを送らないためです。
- `~/.codex/config.toml` の `[mcp_servers.looptrack]` は案内文だけを出します。利用者の全体設定は書き換えません。
- 鮮度ガードは配線しません。Stop でのブロックの扱いを確かめていないためです。

GitHub Copilot に書くもの:

- `.github/hooks/looptrack.json` に SessionStart の `summary --agent copilot --hook-json` を書きます。このファイルは VS Code のエージェントモードと Copilot CLI の両方が読みます。
- 形は `{"version": 1, "hooks": {<イベント>: [{type, command, timeoutSec, matcher?}]}}` です。イベント名は PascalCase で書きます。CLI を VS Code 互換の入力（snake_case）にそろえます。
- VS Code は標準出力を JSON として読むので、`hookSpecificOutput.additionalContext` に包みます。
- コマンドに `LOOPTRACK_API_URL=… LOOPTRACK_PROJECT=…` を前置します。パスは `git rev-parse --show-toplevel` から引きます。
- `AGENTS.md` の案内節も書きます（操作は MCP のツールが主）。Codex と一緒なら Codex の案内に「GitHub Copilot から使うとき」を足した 1 節にします。
- トークン計測は `looptrack hook usage --agent copilot --event <イベント>` を PostToolUse・Stop・SessionEnd に matcher なしで配線します。送るのは OpenTelemetry のファイル出力を有効にした利用者だけです。
- 鮮度ガードは配線しません。
- loop の hook は、環境に接続先が無いとき `.claude/.looptrack-kit.json`（init の記録）の `url` と `project` から補います。Copilot の init は接続先をほかの設定ファイルに書かないからです（Codex と同じ部品）。補ったときは環境の `LOOPTRACK_TOKEN` を使わず、資格情報のファイルのその URL の項目だけを使います。
- `--mcp` なら VS Code の `.vscode/mcp.json` の `servers.looptrack` と Copilot CLI の `.github/mcp.json` の `mcpServers.looptrack` を書きます。
  - `tools: ["*"]` は必須です。
  - CLI は 1.0.22 から `.vscode/mcp.json` を読みません。
  - `.mcp.json` は Claude Code と共用なので使いません。
  - `~/.copilot/mcp-config.json` は案内だけです。
- hook の 1 件は `command` と同じ `bash`（CLI）を持ちます。Windows 用の `powershell`（CLI・PowerShell 7）/ `windows`（VS Code・5.1）も持ちます。`powershell` / `windows` には `command` と同じ `looptrack hook …` を置きます。環境変数の前置は PowerShell の形です（Windows での実物は未確認です）。
- CLAUDE.md の管理節は Copilot も読むので、冒頭に「Claude Code 向け。Copilot・Codex は AGENTS.md」と書きます。
- `.claude/settings.json` に hooks があれば「Copilot はそれも読む」と知らせます（kit/README.ja.md「Copilot での対応」）。

| 性質 | 内容 |
| -- | -- |
| 書くだけ | 承認は利用者が行います。Claude Code なら再起動とフックの確認です。Codex ならターミナルの `codex` の `/hooks` で信頼します（デスクトップ版にも効きます）。完全な無人化はしません |
| 冪等・マージ | 既存の設定は消しません。同じ hook がどこかのコマンドに既にあれば足しません。matcher が同じグループがあればそこへ足します。意味が変わらなければファイルを書き直しません（書式の差で差分を出しません）。再実行すると「変更はありません」と出ます |
| 案内節 | `<!-- looptrack:begin … -->` 〜 `<!-- looptrack:end -->` で囲み、再実行では節の中だけを差し替えます。本文と始まりの印は init の言語（日本語か英語）で選びます。始まりの印は日英のどちらでも同じ節と見るので、言語を変えて打ち直しても節は 1 つのまま差し替わります。手で入れた「## 課題管理（イシュー管理サーバ）」節があれば触らずに知らせます。skill は init が作ったもの（印つき）だけを上書きします |
| 衝突 | 既存の `LOOPTRACK_PROJECT` / `LOOPTRACK_API_URL` と違う値は `--force` が無ければ拒否します。壊れた JSON は直すよう案内して止まります。**Looptrack のリポジトリ自身（kit の正本）には導入しません**。何も書かずに成功で終え、正本では init が要らない旨を出します（`--dry-run`・`--remove-loop` も同じ）。失敗にしないのは、サーバが正本と判定できずに取得と init をまとめたコマンドを返したとき、取得は済んだのにコマンドが失敗で終わらないようにするためです |
| 控え | 変更するファイルとリンクは `.claude/.looptrack-init-backup/<時刻>/` に控えます（中に `.gitignore`）。`--dry-run` は差分だけを表示して何も書きません |
| kit の置き方 | `link`（手元に Looptrack のリポジトリがあるとき）は相対 symlink を張ります。`copy` は実体を置きます。`server`（手元に無いとき）は `GET /api/v1/dist` の一覧（SHA-256）と本体を取ります。**ハッシュが一致しなければ何も書かずに止まります**。取得元は `--dist <URL>`（setup ツールの期限つき URL。トークン不要）があればそこです。無ければ `/api/v1/dist`（トークンが要ります）です。copy / server は `.claude/.looptrack-kit.json` に取得元とハッシュを控えます（更新の判定用。§8） |
| 配布 | `kit/embed.go` が kit（`kit/core/…`・`kit/loop/…`）をバイナリに埋め込みます。`GET /api/v1/dist` は `{files: [{name, sha256, size}]}` を返します。`GET /api/v1/dist/{name}` は本体（`X-Looptrack-SHA256`）を返します。認証は他の API と同じでトークンが要ります。トークンの無い端末向けには、setup ツールが期限つきの取得 URL（`/looptrack/setup/<券>/`）を返します（§6） |

#### MCP

接続時の instructions で次を指示します。最後の 1 行の全文は §9-3-5 に載せています。

- 「最初に setup を 1 回呼ぶ」
- 「次に guide を 1 回呼ぶ」
- 「ループは next → 作業 → add_comment → 検証 → set_status Done → next（prompt `loop`）」
- 「In Review（人の判断待ち）や未応答のフィードバックがあれば次の next の前に利用者に示し、返答を先頭『判断:』『差し戻し:』のコメントに残して動かす（prompt `review`）。聞いた反応は先頭『フィードバック:』でコメントに残す」

検証コマンドのツールは 2 つあります。`verify_issue` は一覧と直近の記録を返すだけで、実行はしません（§9-3-2）。`report_verify` は AI が手元で実行した結果を記録し、「MCP の自己申告」の印が付きます（§9-3-2）。setup・導入済み通知・prompts は §6 で説明します。

### 5-3. 一覧の表の列の幅

`list` / `ready` / `summary` の表では ID・BLOCKED・ASSIGNEE の幅を**その一覧の中身に合わせて広げます**。既定の幅（ID 9・BLOCKED 8・ASSIGNEE 12）より狭くはしません。
固定幅だと BLOCKED に ID が 2 つ入るだけで幅を超えます。するとその行だけ ASSIGNEE と TITLE が右にずれます。
BLOCKED は 26 文字（ID 3 つ弱）を上限とし、超える値は 25 文字 +「…」に切ります。全部を見るなら `show` です。
中身が既定の幅に収まる一覧の文字列は変わらないので、ゴールデンテストの比較が保てます。CLI と MCP の `rowsText` は同じ規則を使います。

### 5-4. デスクトップ版

デスクトップ版はローカルで 1 人で使う人がターミナルを開かずに使い始められる形です。`looptrack` の desktop ビルド（`-tags desktop`・§5-1 の Q1）1 つに次を入れます。
ローカルモードのサーバ（§3-3）・ブラウザでの初回設定・トレイ / メニューバー・CLI です。コードは次の 3 か所にあります。

- `internal/client/desktop`: 起動・二重起動の防止・自動起動・CLI の置き場
- `internal/client/desktop/tray`: トレイ（desktop ビルドだけ）
- `internal/localserve`: 同じプロセスでローカルモードのサーバを動かします（`looptrack serve` と共用）

配布物の組み立ては `deploy/release/desktop.sh` です。手順は RELEASE.md「デスクトップ版」にあります。

#### 起動

| 項目 | 決定 |
| -- | -- |
| 入口 | desktop ビルドでは**引数なしの起動**（.app・AppImage・.exe のダブルクリック。古い macOS の `-psn_…` も）が `looptrack desktop` になります。headless ビルドの引数なしは従来どおり使い方を出します。`looptrack desktop` は headless でも動きます（トレイなし） |
| 起動の手順 | データの置き場を作る → ロックを取る → 127.0.0.1 で待ち受け → `localserve.Start` → `desktop.json` に pid・URL・版を書く → 既定のブラウザで `http://127.0.0.1:<port>/looptrack/` を開く → トレイ、の順です。`localserve.Start` は鍵のファイル `<db>.secret-key`・`store.Open`・migrate・`server.New`（`LocalMode`・`CookieSecure=false`）を行います。管理者が 0 人なら画面は初回設定になります（同じ gate がそのまま効きます） |
| ポート | **固定**です（既定 18090。looptrack serve の既定 8090 と重ねません）。前回のポートを `desktop.json` に残して次も使います。AI の MCP の接続設定に URL が入るので、起動ごとに変えないためです。使えなければ OS に選ばせてそれを残します（ログに「接続設定をコピーし直す」と出します）。`LOOPTRACK_DESKTOP_PORT`（0 は OS 任せ）で指定もできます。そのときは使えなければエラーにします |
| オプション | `--background`（ブラウザを開きません。ログイン時の自動起動が使います）・`--after-update`（置き換えた後の起動し直し。前のインスタンスがロックを放すのを待ちます。下の「置き換え」）・`--no-tray`・`--status`（起動中なら URL を出して 0、無ければ 1）・`--quit`。`--quit` は起動中のものを止めます。トレイが出ない環境やインストーラの逃げ道です。unix では SIGTERM を送ります。Windows ではトレイの窓（`SystrayClass`）に `WM_CLOSE` を送り、止まらなければ TerminateProcess で止めます（SQLite は WAL なので壊れません） |
| インストーラ用 | `--enable-autostart`・`--install-cli`・`--unregister` の 3 つです。前の 2 つはインストール時の選択肢で、トレイのメニューと同じ処理を 1 回行って終わります。`--unregister` はアンインストールの後始末です。このアプリが登録した Run の値と、このアプリが置いた CLI の写しだけを消します（Linux の AppImage では、この AppImage のアプリ一覧の登録も消します）。**データは消しません**。3 つともサーバを上げず、ロックもデータの置き場も作りません |
| 失敗の知らせ | ダブルクリックでは端末が無いので、起動の失敗やコピーの結果は OS の小さな知らせで出します。macOS では `osascript` の display alert を使います（文は引数で渡し AppleScript に埋め込みません）。Linux では zenity → kdialog → notify-send を使います。Windows では MessageBoxW を使います。詳細はログに出ます |
| self-update | desktop ビルド（macOS・Linux では CLI もこれと同じファイル。Windows では GUI の `Looptrack.exe`）は `self-update` を拒否します（`--check` は可）。配布の looptrack は headless なので、置き換えるとトレイとダブルクリックの起動が無くなるためです（Windows では GUI の exe がコンソールの exe に替わります）。デスクトップ版はアプリごと置き換えます。**Windows の zip の CLI（`cli\looptrack.exe`）と、アプリが写した `%LOCALAPPDATA%\Programs\looptrack\looptrack.exe` は例外**です。desktop の印を付けずに作る headless のビルドなので（`deploy/release/desktop.sh` の「build windows（CLI・headless）」）拒否せず、GitHub のサーバ版の書庫の `looptrack.exe` に置き換わります。GUI の `Looptrack.exe` は別のファイルなので、置き換えても失うものはありません。置き換えた後の写しは、ハッシュが印のファイルと食い違って `CLIOther` になり、アプリの更新でも「CLI を使えるようにする」でも上書きしません。アンインストールでも消しません（下の「CLI を使えるようにする」）。CLI がアプリより新しくなる版のずれは、起こりうるものとして残します |

#### 二重起動の防止

| 項目 | 決定 |
| -- | -- |
| 仕組み | データの置き場の `desktop.lock` に **OS のファイルロック**を起動中ずっと持ちます。unix では `flock(LOCK_EX|LOCK_NB)` を使います。Windows では `LockFileEx(EXCLUSIVE|FAIL_IMMEDIATELY)` を使います。取れなければ 2 つ目です。2 つ目は `desktop.json` の URL の `/healthz` が 200 を返すまで待ちます（最大 30 秒）。それからブラウザでその URL を開いて 0 で終わります（`--background` なら開きません） |
| ロックにした理由 | プロセスが落ちると OS がロックを外します。pid ファイルのように「古い記録が残って起動できない」ことが起きません。同時のダブルクリック（2 つがほぼ同時に起動）でも取れるのは片方だけです |
| ポートの確認と組み合わせる理由 | ロックだけでは「起動の途中（まだ待ち受けていない）」と区別できません。2 つ目は healthz が通るまで待ってから開きます |
| `--status`・`--quit` との重なり | これらも起動していないことを確かめるために一瞬ロックを取ります。そのため、ふつうの起動は取れなければ 0.1 秒おきに 2 秒まで取り直します（`desktop.json` に pid が無い間） |
| macOS | 起動中の .app をもう一度開いても macOS は 2 つ目のプロセスを立てません。Apple Event の reopen（`kAEReopenApplication`）を送るだけです。そこでトレイの起動後に reopen の処理を差し替え（`tray/reopen_darwin.m`）、画面を開きます。`open -n` や端末から打った `looptrack desktop` の 2 つ目のプロセスはロックで止まります |
| 採らなかった案 | ポートだけで判定する案（別のアプリがポートを使っていると誤ります。起動の途中も見分けられません）。pid ファイル（異常終了で残り、pid の再利用で誤ります）。名前付きミューテックスやソケットによる OS ごとの仕組み（3 OS で別の実装になります） |

#### データ・ログの置き場

| OS | データ（DB `looptrack.db`・鍵 `looptrack.db.secret-key`・`desktop.json`・`desktop.lock`） | ログ（`looptrack.log`。5MB を超えたら起動時に `.1` へ回す） |
| -- | -- | -- |
| macOS | `~/Library/Application Support/Looptrack` | `~/Library/Logs/Looptrack` |
| Windows | `%LOCALAPPDATA%\Looptrack` | `%LOCALAPPDATA%\Looptrack\logs` |
| Linux | `$XDG_DATA_HOME/looptrack`（既定 `~/.local/share/looptrack`） | `$XDG_STATE_HOME/looptrack`（既定 `~/.local/state/looptrack`） |

`LOOPTRACK_DATA_DIR` があればデータをそこに置きます。ログはその下の `logs` です（テスト・持ち運び用）。データのディレクトリは本人だけが読めます（`privfile.MkdirAll`）。
アプリ（.app・AppImage・zip の中）とデータを分けているので、アプリを置き換えてもデータは残ります（更新）。

#### トレイ / メニューバー

| 項目 | 決定 |
| -- | -- |
| 部品 | **fyne.io/systray v1.12.2** です（Apache-2.0。getlantern/systray のフォークで保守が続いています）。OS ごとの仕組みは表の下にまとめました |
| cgo | macOS だけで要ります。macOS の desktop ビルドは macOS の runner で arm64・amd64 を cgo でビルドし、`lipo` でまとめます。Linux・Windows の desktop ビルドは cgo なしのクロスビルドです（ubuntu の runner）。headless は従来どおり cgo なしです |
| クリップボード | github.com/atotto/clipboard v0.1.4（BSD-3-Clause。macOS は pbcopy / Linux は xclip / xsel / wl-copy / Windows は Win32 API） |
| メニュー | （新しい版を知らせる間だけ）新しい版 <版> に更新する（置き換えられないときは「新しい版 <版> があります」）/ 画面を開く / 設定（ブラウザでアカウント設定の画面 `/account` を開く。`App.OpenSettings`）/ AI の接続設定をコピー ▸（`setupwiz.MCPConfigs` の各項目＝画面の `/first-run/done` と同じ文字列。X-Looptrack-Project は最初のプロジェクト）・接続設定の画面を開く / CLI を使えるようにする / アプリ一覧に登録する（チェック。Linux の AppImage でだけ出す。下の「アプリ一覧への登録」）/ ログイン時に起動する（チェック）/ 新しい版を確認する（チェック）/ 新しい版を自動で入れる（チェック。置き換えられる環境でだけ出す）/ 終了。先頭と「新しい版を確認する」は下の「新しい版の知らせ」、「新しい版を自動で入れる」は「置き換え」 |
| クリック | **どの OS でも左クリックでメニューを出します**（systray の既定の動き。`SetOnTapped` は使いません。以前は Windows だけ左クリックで画面を開き、メニューは右クリックにしていましたが、どの OS でも同じ操作にする利用者の判断で改めました） |
| 終了 | 「終了」・シグナル・サーバの異常で `App.Quit` を呼びます → トレイを閉じ、サーバを `Shutdown`（15 秒）→ `desktop.json` にはポートだけを残します |
| トレイが出ない環境 | Linux でセッションの D-Bus に接続できなければトレイを出さずに動きます（systray は接続が無いまま終了の処理で止まるためです）。GNOME は拡張（AppIndicator）が無いとアイコンが見えません。どちらも `looptrack desktop --quit` で止めます（利用者ガイドに書きます） |
| アイコン | **仮のもの**です（角の丸い藍色の四角に白い輪と矢じり）。置き場は `internal/client/desktop/icon/`（`app.png`・`app_256.png`・`app.icns`・`app.ico`・`tray.png`・`tray.ico`・`tray_template.png`）で、`go run ./internal/client/desktop/icon/gen` が作ります。差し替えるときは同じ名前・形式のファイルを置くだけです（トレイは埋め込み、配布物は desktop.sh がここから取ります） |

#### 新しい版の知らせ

確認そのもの（取得・チャンネル・署名・控え）は §5-1「新しい版の確認」の `internal/updatecheck` です。デスクトップ版（`internal/client/desktop/update.go`）は結果を知らせ、確認を止める切り替えを受け持ちます。置き換えは下の「置き換え」です（macOS・Linux・Windows）。

| 項目 | 決定 |
| -- | -- |
| 確認 | 起動時（`primary`）に `updatecheck.Runner` を動かし、起動時に 1 回・その後は 24 時間ごとに確かめます。控えはデータの置き場の `update-check.json` です。終了（`App.Quit`）で止め、止まるのを待ってから終わります |
| 公開鍵 | `cmd/looptrack` が `selfupdate.MinisignPublicKey` を `desktop.Options.UpdatePublicKey` で渡します。渡さないとき（テスト）は鍵の無いビルドとして扱い、確認先が既定（GitHub）なら通信しません |
| 資産の名前 | `updatecheck.DesktopAsset` で、その OS のデスクトップ版の配布物（`Looptrack_<版>_macos_universal.dmg`・`Looptrack_<版>_linux_{x86_64,aarch64}.AppImage`・`Looptrack_<版>_windows_<arch>.zip`。名前は release.yml と同じ）を渡します。その配布物が署名された `SHA256SUMS` とリリースの両方に無い版は知らせません |
| メニューの先頭 | 結果が `available` の間だけ出します（systray は後から途中に項目を差し込めないので、先に作って隠し、`Show` / `Hide` で出し入れします）。置き換えられる（`App.UpdateReplaceable`）なら「新しい版 <版> に更新する」で、選ぶと下の「置き換え」を行います（その間は「取得しています」にして押せなくします）。置き換えられないなら「新しい版 <版> があります」で、選ぶとリリースのページ（一覧の `html_url`。`https://` のときだけ）をブラウザで開きます。無ければ画面を開きます |
| 画面の帯 | 同じ間、共通ヘッダ（`layout.html` の `appbar_row_end` の後ろの `update_notice`）の行の下に帯を出します。新しい版・今の版・リリースのページへのリンク・止め方を書きます。`localserve.Options.UpdateNotice` → `server.Config.UpdateNotice` で渡します（`looptrack serve` の帯は §5-1「サーバ版の知らせと自動の置き換え」。admin にだけ出し、案内が違います）。止め方は、トレイを出した（onReady が `App.MarkTrayShown` を呼んだ）ならメニューの「新しい版を確認する」、出していない（headless・`--no-tray`・トレイを出せない環境）なら環境変数 `LOOPTRACK_UPDATE_CHECK=off` を案内します（`server.Config.UpdateStopInTray`） |
| 帯の「更新する」 | 置き換えられる（`App.UpdateReplaceable`）間、帯に `POST {base}/update/apply` のフォーム（「更新する」/「Update now」）を出します。`localserve.Options.UpdateApplier` → `server.Config.UpdateApplier`（interface。`bannerApplier` が `App` へ渡す）で、デスクトップ版だけが渡します（`looptrack serve`・チームのサーバ・サーバ版の帯には出さず、POST は 404）。CSRF は画面のフォームと同じ（`s.web`・hidden の `csrf`。データに `CSRF` の無い画面にはボタンを出さない）。受け付けると `App.StartUpdate` がトレイと同じ置き換え（`runUpdate`）を背景で始め、同じ出どころの Referer のパスへ 303 で戻します。`updating` は同期で立てるので、戻った画面の帯は「置き換えています」を出します。失敗（取得・照合・置き換え・起動し直し・戻し）は版と理由を記録し、その版の知らせの間は帯に失敗とやり直しのボタンを出します（次の置き換えの開始で消す）。トレイの有無（`--no-tray`）に依りません |
| 確認を止める | メニューの「新しい版を確認する」（チェック・既定はあり）。外すと控えに `"check": "off"` を書き、知らせ（先頭と帯）をその場で消し、次の回から通信しません。入れ直すと控えを既定に戻し、`Runner.Wake` で待たずに確かめます。`LOOPTRACK_UPDATE_CHECK=off` のときはチェックを外した状態で押せなくし、説明に環境変数を出します |
| OS の通知 | 出しません（利用者の決定: 既定で出さない。`Options.Alert` は使いません） |
| 知らせの決め方 | `updatecheck.NoticeFor`（今回の結果と控えの `last_ok`）で決めます。今回 `available` ならその版を知らせます。今回が**通信の失敗**（取得できない・HTTP の失敗・大きすぎる・一覧を読めない。`Result.Transient`）なら、最後に成功した確認が `available` で、その版が今の版より新しいときだけ前の知らせを残します（オフラインの起動や一時的な失敗で消さないため）。消すのは、成功した確認で新しい版が無いと分かったとき・確認を止めたとき・控えの版が今の版以下になった（置き換え済み）ときと、署名や版の確認の失敗・資産が無い・設定の誤りのときです |

#### 置き換え

手順は `internal/client/desktop/replace.go`、入口（トレイの先頭の項目・自動の置き換え）は `update.go` です。利用者の決定（既定は「知らせて 1 クリック」、自動の置き換えは設定で入れた人だけ）によります。

| 項目 | 決定 |
| -- | -- |
| 対象 | macOS の `.app`（実行ファイルが `<名前>.app/Contents/MacOS/` の中にあるとき）・Linux の AppImage（`$APPIMAGE` が絶対パスのふつうのファイル）・Windows の `Looptrack.exe`（絶対パスのふつうのファイルで、隣に `cli\looptrack.exe` があるとき。zip もインストーラもこの配置で置きます）です。名前だけでは決めません。同梱の CLI（`cli\looptrack.exe`）や CLI の写し（`%LOCALAPPDATA%\Programs\looptrack\looptrack.exe`）から `desktop` を起動したときに、CLI のフォルダを置き換えないためです。Windows は実行ファイルの隣に `unins000.exe`（Inno Setup のアンインストーラ）があればインストーラで入れたもの、無ければ zip を展開したものとして扱います。それ以外の形で動いているとき（`looptrack desktop` を直に起動したなど）は置き換えず、先頭の項目はリリースのページを開きます |
| 使う結果 | 知らせの元になった確認の結果（今回か控えの `last_ok`）です。**署名を確かめた**（`Result.Signed`）結果で、資産の `https://` の URL と署名された `SHA256SUMS` の SHA-256 を持つものだけを使います。資産の名前は `updatecheck.DesktopAsset` で、Windows のインストーラ版だけは `updatecheck.DesktopInstallerAsset`（`Looptrack_<版>_windows_<arch>_setup.exe`）です。setup.exe 専用の `.minisig` は無く、署名された `SHA256SUMS` の行で確かめます。Windows では資産の名前の末尾が入れ方と合わない結果（インストーラ版に `.zip`・zip 版に `_setup.exe`。入れ直す前の `last_ok` など）を使いません。鍵の無いビルドで確認先を差し替えたときの署名なしの知らせでは置き換えません |
| 取得 | 資産を取得しながら SHA-256 を計り、署名された値と比べます（一覧の大きさを上限にします。無ければ 1GiB）。Linux は AppImage と同じディレクトリの一時のファイルに取ります。macOS と Windows のインストーラ版はデータの置き場の `updates`、Windows の zip 版は `Looptrack.exe` と同じフォルダの一時のディレクトリ（`.looptrack-update-…`）です |
| 確認（macOS） | `spctl --assess --type open --context context:primary-signature`（dmg）→ `hdiutil attach -nobrowse -readonly -noautoopen`（データの置き場の下にマウント）→ 今の `.app` と同じディレクトリの一時のディレクトリへ `ditto` → `codesign --verify --deep --strict` → `spctl --assess --type execute` → `codesign -dv` の `Identifier` が `BundleID` と同じこと・今の `.app` に `TeamIdentifier` があれば同じこと。マウントは必ず外します |
| 確認（Linux） | SHA-256 の後に ELF の頭（`\x7fELF`）を確かめ、実行の権限（0755）を付けます |
| 確認（Windows） | 署名（Authenticode）はありません。SHA-256 の後に、インストーラ版は setup.exe、zip 版は中の `Looptrack.exe` の頭が `MZ` であることを確かめます。zip から取り出すのは `Looptrack\` の下の 4 ファイル（`Looptrack.exe`・`cli\looptrack.exe`・`NOTICE`・`OFL-BIZUDGothic.txt`）だけで、規則は `self-update` の取り出しと同じです（`..` を含む項目があれば zip ごと拒む・ふつうのファイルだけ・同じ名前が 2 つあれば拒む・1 ファイル 512MiB まで・1 つでも欠ければ拒む） |
| 置き換え | 今のものを `<元の名前>.prev`（`Looptrack.app.prev`・`<AppImage のファイル名>.prev`）に改名し、新しいものを元の名前に改名します。どちらも同じディレクトリの中の rename です。前の `.prev` は先に消します（前の版は 1 つだけ残します）。2 つ目の改名に失敗したら `.prev` を戻します。AppImage のファイル名は変えません（自動起動・CLI のリンク・アプリ一覧の登録がそのまま効きます）。Windows の zip 版は 4 ファイルを 1 つずつ同じように改名します（動いている `Looptrack.exe` も改名はできます）。途中で失敗したら、済んだ分を逆順に戻します。今のフォルダに無いファイル（利用者が消した `NOTICE` など）は `.prev` を作らずに置きます。Windows のインストーラ版はここでは何も改名せず、上書きは setup.exe に任せます（`.prev` は作りません） |
| 起動し直し | macOS は `open -n <.app> --args desktop --after-update`、Linux は AppImage を `desktop --after-update` で別のセッションに起こし（`Setsid`）、今のインスタンスは `App.Quit` で終わります。Windows の zip 版は新しい `Looptrack.exe` を `desktop --after-update` で切り離して起こします（`DETACHED_PROCESS`・`CREATE_NEW_PROCESS_GROUP`）。`--after-update` は前のインスタンスがロックを放すのを最大 60 秒待ってから起動し、ブラウザを開きません。起こせなければ新しいものを消して `.prev` を元の名前に戻し、今の版のまま動き続けます |
| 起動し直し（Windows のインストーラ版） | 取得した setup.exe を `/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /SP- /RELAUNCH=1 /LOG=<updates>\setup.log` で切り離して起こし（`replace.go` の `installerArgs`）、今のインスタンスは `App.Quit` で終わります。`/TASKS` は付けません（Inno が前回の選択肢を引き継ぎます）。前のインスタンスは `Looptrack.iss` の `PrepareToInstall`（`desktop --quit`）と `CloseApplications` で止まります。`/VERYSILENT` では `[Run]` の起動が `skipifsilent` で飛ばされるので、`[Code]` の `DeinitializeSetup` が `{param:relaunch|0}` が `1` のときに `{app}\Looptrack.exe desktop --after-update` を待たずに起こします。上書きが成功しても、失敗して Inno が元に戻しても起こします（失敗の理由は `/LOG` に残ります）。setup.exe を起こせなかったときは何も変えていないので、今の版のまま動き続けます。取得した setup.exe は動いている間は消せないので残し、次の取得の前に消します |
| 書けないとき | 一時のディレクトリ・改名が権限で失敗したら（`/Applications` に書けないなど）置き換えません。macOS は確かめた dmg を開いて利用者のドラッグに任せ、Linux と Windows の zip 版はリリースのページを開きます（どれも知らせを出します） |
| 失敗したとき | 今の版と前の `.prev` に手を付けず、一時のもの（取得物・写したもの・マウント）を消して、理由を知らせます（`Options.Alert`） |
| 自動の置き換え | トレイの「新しい版を自動で入れる」（チェック・**既定は外れている**）。控え（`update-check.json`）の `"auto": true` に残します（`updatecheck.Prefs.Auto`。確認の設定には効きません）。入れていると、知らせが出たときに同じ手順を行います（同じ版は 1 回のインスタンスで 1 回だけ試します）。自動のときは書けなくても dmg やページを開かず、知らせだけを出します |
| DB | 置き換えでは触りません。新しい版の最初の起動が migrate の前に控えを取ります（「データ・ログの置き場」の `backups`） |
| テスト | 外部のコマンド（`Options.UpdateRun`）と起動し直し（`Options.UpdateStart`）を差し替え、一時ディレクトリでファイルの置き換え・改名・`.prev`・失敗時の戻しを確かめます（`replace_test.go`。Windows の 2 つの経路も `GOOS` を windows にしてどの OS でも走らせます）。動いている exe を改名して戻せることは Windows だけのテスト（`replace_windows_test.go`）、無人の上書き・起動し直し・失敗したときの起動し直しは `release.yml` の desktop-windows-installer の smoke で確かめます。実機の `codesign`・`spctl`・`hdiutil`・Gatekeeper と、実際の AppImage の起動し直しはテストしていません。Windows のスマート アプリ コントロール・Defender・SmartScreen が署名の無い setup.exe と zip 版の新しい exe を止めるか、トレイと帯の「更新する」からの通し、フォルダごとの改名が拒まれるか、arm64 の実機は確かめていません。前の版の `cli\looptrack.exe.prev` を MCP のサーバなどがまだ動かしていると、次の更新で `.prev` を消せずに書けない置き場として扱い、リリースのページを開くとみられます（実機では未確認） |

systray の OS ごとの仕組み:

- macOS: cgo（Cocoa）
- Windows: Win32 API（cgo なし）
- Linux: D-Bus の StatusNotifierItem（godbus/dbus v5・BSD-2-Clause。cgo なし・GTK 不要）

#### CLI を使えるようにする

| OS | 置き方 |
| -- | -- |
| macOS・Linux | `~/.local/bin/looptrack` からアプリの中の実体（`.app/Contents/MacOS/looptrack`・AppImage は `$APPIMAGE`）への**シンボリックリンク**を張ります。一時名で作って rename します（置き換えは原子的です） |
| Windows | `%LOCALAPPDATA%\Programs\looptrack\looptrack.exe` に、zip に同梱した **CLI の exe（`cli\looptrack.exe`。headless・コンソール）をコピー**します。印のファイル `.looptrack-desktop` に置いたものの SHA-256 を書きます |

- 置いた CLI は**トークンの発行もログインもせずにそのまま使えます**。このアプリのサーバはローカルモードで、CLI もそれに合わせるためです（§3-3 の「CLI」の行）。
  URL は `looptrack desktop --status` が出すもの（末尾の `/` を除く）を `LOOPTRACK_API_URL` に渡します。
- 既にある普通のファイル（setup・self-update で入れたもの）と利用者が自分で作ったリンクは触りません（「そのまま使える」と知らせます）。
  アンインストールの `--unregister` も同じで、self-update で新しくした写しと印のファイルは消しません。
- 起動のたびにこのアプリが作ったものが古ければ直します。古いと見なすのは次の 2 つです。
  - リンクの先が別の場所の .app / AppImage のとき（動かした場合や AppImage のファイル名に入る版が変わった場合）
  - Windows のコピーが同梱のものと違い、かつ置いたときの SHA-256 のままのとき（self-update で新しくしたものは戻しません）
- PATH は変えません。置き場が PATH に無ければ知らせに足し方を書きます。macOS・Linux の足し方は、setup の取得の手順が使う断片（`internal/setuppath`）をそのまま示します（どの起動ファイルに書くかの規則を 2 か所に書かないため。`looptrack doctor` の案内も同じ断片です）。kit の入口は既定の置き場も探します。
- Windows で symlink にしない理由: 開発者モードか管理者権限が要るためです。
- .cmd のシムにしない理由: hook がシェルを通さずに起動すると動きません。Ctrl+C で「バッチ ジョブを終了しますか」も出ます。
- デスクトップ版の exe を CLI に使わない理由: GUI の実行ファイル（`-H windowsgui`。ダブルクリックでコンソールの窓を出さないため）は標準出力が端末に出ません。
  だから Windows の zip にだけ CLI の exe を別に同梱します。大きさは 2 倍になります。

#### ログイン時の自動起動（管理者権限不要）

| OS | 登録 |
| -- | -- |
| macOS | `~/Library/LaunchAgents/<BundleID>.plist` に登録します（`ProgramArguments` = アプリの中の実体 `desktop --background`・`RunAtLoad`・`KeepAlive` なし＝「終了」で終わったら再起動しない・`AssociatedBundleIdentifiers` でログイン項目の画面にアプリ名で出す）。効くのは次のログインからです（登録のときに launchctl で読み込みません） |
| Linux | `$XDG_CONFIG_HOME/autostart/looptrack.desktop`（既定 `~/.config/autostart`。Exec は Desktop Entry の引用規則で書きます。AppImage は `$APPIMAGE`） |
| Windows | `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` の値 `Looptrack` = `"<Looptrack.exe>" desktop --background` |

メニューのチェックで登録と削除をします。起動のたびに登録を確かめて中身が今のアプリの場所と違えば書き直すので、.app や AppImage を動かしても続きます。

#### アプリ一覧への登録（Linux の AppImage）

AppImage には中の `looptrack.desktop` を外へ出す仕組みが無く、そのままではランチャーやアクティビティの検索から起動できません。代わりにアプリが自分で登録します（`internal/client/desktop/appmenu.go`）。

| 項目 | 決定 |
| -- | -- |
| 対象 | Linux で `$APPIMAGE` が絶対パスのときだけです（macOS は .app、Windows はインストーラのスタートメニューが一覧に出します） |
| 置き場 | `$XDG_DATA_HOME/applications/looptrack.desktop`（既定 `~/.local/share`）と、アイコン `$XDG_DATA_HOME/icons/hicolor/256x256/apps/looptrack.png`。アイコンは AppImage の中身（`$APPDIR/usr/share/icons/hicolor/256x256/apps/looptrack.png`、無ければ `$APPDIR/looptrack.png`）から写します。`$APPDIR` が無ければ .desktop だけを書きます |
| 中身 | `Name=Looptrack`・`Comment`（利用者の言語）・`Exec=<$APPIMAGE> desktop`（Desktop Entry の引用規則。起動中なら画面を開く）・`TryExec=<$APPIMAGE>`（AppImage が無くなったら一覧に出さない）・`Icon=looptrack`・`Terminal=false`・`StartupNotify=false`・`Categories=Development;ProjectManagement;`（AppImage の中の .desktop と同じ分類） |
| いつ書くか | 起動のたび（`App.refresh`）。外した印が無く、中身かアイコンが今のものと違えば（まだ無い・AppImage を動かした・新しい版でアイコンが変わった）一時名で書いて rename します。最初の起動で登録されます |
| 外す | トレイの「アプリ一覧に登録する」（チェック・AppImage でだけ出す）。外すと .desktop とアイコンを消し、データの置き場に印 `app-menu-off` を作ります（次の起動で登録し直さない）。入れ直すと印を消します |
| 解除 | `--unregister` は、`TryExec` がこの AppImage のパスの登録だけを消します（別の場所の AppImage の登録は残します）。手で消す方法は利用者ガイドのアンインストールにあります |
| 置き換えとの関係 | 置き換え（上の「置き換え」）は AppImage のファイル名を変えないので、登録はそのまま効きます。新しい版のアイコンは起動し直した後の `refresh` で写し直します |
| 確かめていないこと | 実機の GNOME・KDE での見え方（アイコンの読み込み・検索への反映）はテストしていません。`update-desktop-database` などは呼びません（利用者の置き場は多くのデスクトップが見張っているため） |

#### Bundle ID（仮）

`net.howashoji.looptrack` です。配布元の識別子で、macOS の署名の識別子と合わせています。置き場は `internal/client/desktop/app.go` の `BundleID` の 1 か所だけです。
`desktop.sh` はそこから読んで Info.plist の `CFBundleIdentifier` に入れ、LaunchAgent の Label にも使います。変えると既に登録した LaunchAgent は
古い名前のまま残ります。変えるときは移し替えを足してください。sign-macos.sh の `--id-prefix`（単体の実行ファイルの識別子）とは別物です。

#### 配布物

| OS | 物 | 中身 |
| -- | -- | -- |
| macOS | `Looptrack_<版>_macos_universal.dmg` | `Looptrack.app`（universal・`LSUIElement`＝Dock に出さない・最低 macOS 13＝Go の要件・アイコン `Looptrack.icns`・`NOTICE`・`OFL-BIZUDGothic.txt`）と `/Applications` へのリンクです。署名は .app → staple → dmg → dmg の署名・公証・staple の順です（sign-macos.sh） |
| Linux | `Looptrack_<版>_linux_<x86_64|aarch64>.AppImage` | AppDir を squashfs にして type2-runtime の後ろにつなぎます。詳細は表の下の「AppImage の中身と起動の条件」です |
| Windows | `Looptrack_<版>_windows_<amd64|arm64>_setup.exe` | **インストーラ**です（Inno Setup 7。下の「Windows のインストーラ」）。中身は同じ版の zip と同じ実行ファイルです |
| Windows | `Looptrack_<版>_windows_<amd64|arm64>.zip` | 持ち運び用です（インストーラを使わない形も残します）。`Looptrack\Looptrack.exe`（desktop・GUI）・`Looptrack\cli\looptrack.exe`（headless）・`NOTICE`・`OFL-BIZUDGothic.txt`。2 つの exe にはアイコンと版の情報（ProductName `Looptrack`・ProductVersion＝ビルドの版）を go-winres v0.3.3 で埋め込みます（`internal/tools/winversion`） |

AppImage の中身と起動の条件:

- AppDir の中身:
  - `AppRun` → `usr/bin/looptrack`
  - `looptrack.desktop`・256px のアイコン
  - `usr/share/doc/looptrack/` の `NOTICE`・`OFL-BIZUDGothic.txt`・`AppImage-type2-runtime-LICENSE.txt`
  - `usr/share/doc/looptrack/licenses/` の部品のライセンス文の全文と `RELINKING.md`・`runtime-components.json`
- type2-runtime は版 20251108 を SHA-256 で固定しています。libfuse3 3.15.0 を静的リンクした runtime なので libfuse2 は要りません。
- appimagetool は使いません（取るものを runtime 1 つにするためです）。
- **起動には `fusermount3`（FUSE 3 の実行ファイル。Ubuntu は `fuse3` パッケージ）が PATH に要ります**。runtime 自体は静的ですが中身を mount するときに外の `fusermount3` / `fusermount` を起動するためです。
- 無いと `No suitable fusermount binary found on the $PATH` で止まります（実測 2026-09-20）。ふつうのデスクトップ導入には入っています。起きるのは最小構成のコンテナやサーバです。
- 入れられない環境では `APPIMAGE_EXTRACT_AND_RUN=1` を付けます。または `--appimage-extract` で展開して `squashfs-root/usr/bin/looptrack` を直に動かします。どちらも実測で動きます（利用者ガイドに書きます）。

SHA256SUMS は従来どおり署名の後の最終ファイルから作ります。デスクトップ版の 7 つも入ります（release.yml の sums）。
Windows の exe とインストーラは当面署名しません。SmartScreen の「詳細情報 → 実行」を利用者ガイドに書きます。

#### Windows のインストーラ

`deploy/release/windows/Looptrack.iss` です（Inno Setup 7・7.1.0 に固定）。組み立ては `desktop.sh windows-installer` で行います
（zip の中身をそのまま入れる＝持ち運び用と同じ実行ファイル）。ISCC は Windows でしか動かないので、release.yml の
`desktop-windows-installer` ジョブで作ります。amd64 は windows-2025、arm64 は windows-11-arm を使います。

| 項目 | 決定（利用者・2026-09-20） |
| -- | -- |
| 道具 | Inno Setup 7.1.0 です（GitHub Releases から SHA-256 を照合して取ります）。商用ライセンスは当面買いません（ライセンス上は必須でないため）。公開のときに再検討します |
| 権限 | `PrivilegesRequired=lowest` です（管理者不要で、利用者ごとに導入します）。HKCU の `Uninstall\<AppId>_is1` に入るので「アプリ」の一覧から消せます |
| 置き場 | `%LOCALAPPDATA%\Programs\Looptrack Desktop`。CLI の置き場 `%LOCALAPPDATA%\Programs\looptrack` と**大小の違いだけの同名にはしません**（Windows のパスは大小を区別しないためです） |
| スタートメニュー | 必ず登録します（`DisableProgramGroupPage=yes`）。デスクトップのショートカットは出しません |
| 選択肢（Tasks） | 「ログイン時に起動する」「CLI を使えるようにする」の 2 つだけです。`[Run]` が `Looptrack.exe desktop --enable-autostart` / `--install-cli` を呼びます（トレイのメニューと同じ処理） |
| 更新 | 同じ `AppId` で上書きします。`[Code]` の `PrepareToInstall` が `desktop --quit` で止めてから置き換えます（`CloseApplications=yes` の Restart Manager との二重の備えです）。データは別の場所（`%LOCALAPPDATA%\Looptrack`）にあるので残ります |
| アンインストール | **データを消す選択肢は出しません**（データは残します。消し方は利用者ガイドにあります）。`[Code]` の `CurUninstallStepChanged(usUninstall)` は `desktop --quit` の後に `desktop --unregister` を呼びます。消すのはこのアプリが登録した Run の値と、このアプリが置いた CLI の写しだけです。CLI の資格情報（`%APPDATA%\looptrack`）も消しません。このアプリが作ったものではなく、チームのサーバへのログインも入っているためです（消し方は利用者ガイドのアンインストールに書きます） |
| arch | amd64 と arm64 で別のインストーラです（`ArchitecturesAllowed` は `x64compatible` / `arm64`）。`AppId` は共通なので入れ替えられます |
| 言語 | 日本語（`compiler:Languages\Japanese.isl`）と英語 |
| 採らなかった案 | WiX v6（Open Source Maintenance Fee と per-user の置き場の不具合の前歴があります）・NSIS（全部手書きになります）・MSIX（署名が必須で、今の署名の方針と両立しません） |

`.iss` の必須の設定は `internal/client/desktop/installer_test.go` が確かめます。対象は次の 6 点です。

- AppId が固定
- 置き場
- Tasks が 2 つ
- デスクトップのショートカットが無い
- データを消す指示が無い
- 呼ぶフラグが `desktop.Main` にある

導入からアンインストールまでの通しの確認は Windows の runner でしかできません。release.yml の smoke test で行います。

#### 依存のライセンス（desktop ビルドで増えるもの）

| 部品 | ライセンス | 入るビルド |
| -- | -- | -- |
| fyne.io/systray v1.12.2 | Apache-2.0 | desktop |
| github.com/godbus/dbus/v5 v5.1.0 | BSD-2-Clause | desktop（Linux） |
| github.com/atotto/clipboard v0.1.4 | BSD-3-Clause | desktop・headless（`internal/client/desktop` は両方に入ります。headless では使いません） |
| AppImage type2-runtime 20251108 | MIT | Linux の AppImage（実行ファイルの先頭。中に静的リンクされた部品は下の表） |
| github.com/tc-hib/go-winres v0.3.3・github.com/tc-hib/winres v0.2.1 | 0BSD | ビルドの道具だけ（成果物には入りません。作るのは資源のデータだけの .syso で、道具のコードはリンクされない。道具の依存の urfave/cli・blackfriday・go-md2man・smetrics・x/image・nfnt/resize も MIT・BSD・ISC） |

第三者のライセンス文はリポジトリのルートの `NOTICE` にまとめて全ての配布物に添えます。`looptrack licenses` でも表示します。手順の説明は RELEASE.md「2-2. NOTICE」です。
`NOTICE` は `go run ./internal/tools/notice` が作ります。材料はリリースの全ての形でリンクされるモジュールと、Go・BIZ UDGothic の OFL・AppImage の type2-runtime です。
各節にはソースの入手先の URL（リポジトリと module proxy の zip）を書きます。MPL-2.0（`github.com/go-sql-driver/mysql`）の「実行ファイルで配るときに受け取った人へソースの入手先を知らせる」義務に応えるためです。
AppImage の先頭の type2-runtime（MIT）は Go のモジュールではないので、ライセンス文の写しを `deploy/release/licenses/` に置き、NOTICE と AppImage の `usr/share/doc/looptrack/` の両方に入れます。

#### AppImage の runtime に静的リンクされた部品（LGPL-2.1 への対応）

AppImage の先頭に付く type2-runtime（`20251108`・コミット `dd6cebedcbddde9c82f89b011e8e1d40b6e43868`）は静的な実行ファイルです。上流（AppImage）が
Alpine Linux 3.21 + clang（`-static -static-pie`）で作り、次の 6 つを静的リンクしています。
一覧の元データは `deploy/release/licenses/runtime-components.json` です（版・ライセンス・著作権表示・ソースの URL と SHA-256・
ライセンス文の写しのファイル名とその SHA-256）。`go run ./internal/tools/notice` と `deploy/release/desktop.sh` が同じものを読みます。

| 部品 | 版 | ライセンス | 備考 |
| -- | -- | -- | -- |
| libfuse | 3.15.0 | **LGPL-2.1-only** | 静的リンクされるのは `include/`・`lib/`・`meson.build` だけです。上流が `patches/libfuse/mount.c.diff` で改変しています（`fusermount3` の場所を `$FUSERMOUNT_PROG` から読みます）。**libfuse2 ではなく fuse3** です |
| musl libc | 1.2.5 | MIT | ビルド環境（Alpine 3.21）の apk |
| squashfuse | 0.5.2 | BSD-2-Clause | 上流が版を固定しています（SHA-256 つき） |
| zstd（libzstd） | 1.5.6 | BSD-3-Clause | BSD-3-Clause と GPL-2.0 の二択のうち BSD-3-Clause を採ります |
| zlib | 1.3.1 | Zlib | ビルド環境の apk |
| mimalloc | 2.1.7 | MIT | runtime の `Makefile` の `-lmimalloc` です。**上流の `LICENSE` の列挙には載っていない**ので、こちらで補っています |

GPL-2.0 の `fusermount3` は同梱せずに利用者の OS に入っているものを実行するので、GPL の義務は生じません。
Looptrack 自身（`usr/bin/looptrack`）はこれらの部品と一切リンクしません。MIT の Go の実行ファイルです。

libfuse が LGPL-2.1 なので、**LGPL-2.1 §6(a) + §6(d)** で対応します。

| やること | どこに |
| -- | -- |
| LGPL-2.1 の全文・libfuse の `LICENSE`・著作権表示（LGPL-2.1 §6 の前段） | `NOTICE`（全配布物と `looptrack licenses`）と AppImage の `usr/share/doc/looptrack/licenses/` |
| 他の 5 部品の全文（同じ機会に足した） | 同上 |
| ソース（「著作物を作り直すために必要な情報」＝§6(a)） | 各部品の tarball の URL と SHA-256 をマニフェストと NOTICE に書きます。7 本（runtime + 6 部品・約 11MB）をまとめた **1 回限りのリリース**を作り、そこを指します（§6(d)＝配布物と同じ場所から同等のアクセスで取れる形）。毎回のリリースには添付しません |
| 再リンクの手段 | `deploy/release/licenses/RELINKING.md`（英日併記）です。`--appimage-offset` で payload を取り出します。自分で直した libfuse で runtime を作り直し、`cat` でつなぎます |
| 版がずれない担保 | マニフェストの `runtime.tag` が `desktop.sh` の `APPIMAGE_RUNTIME_TAG` と違えば NOTICE の生成が失敗します。写しの SHA-256 も生成時と AppImage の組み立て時に確かめます |

採らなかった案と、将来の選択肢:

| 案 | 判断 |
| -- | -- |
| (b) libfuse を動的リンクした runtime にする（LGPL-2.1 §6(b)） | **不可**です。Ubuntu 24.04 などで libfuse3 が無いと起動しなくなります（AppImage が静的 runtime にした理由そのものです） |
| (c) AppImage を配るのをやめる | 採りません。「3 つの OS でダブルクリックで始められる」を満たせなくなります |
| libfuse を使わない runtime（uruntime など）に差し替える | 採りません。候補が埋め込む squashfuse が libfuse3 を静的リンクしている可能性が高いからです。義務が移るだけになりかねません |
| **(d1) runtime を自前でビルドする** | **将来の選択肢**です（今回はやりません）。上流の `scripts/docker/build-with-docker.sh` で作れば部品の版が実測でなく記録で確定します。対応ソースも自分のビルドと 1 対 1 になります。ただ取るもの（Alpine のイメージ・各ソース）が増えます。再現性のある二進を CI で作る手間も要ります |

## 6. MCP（接続設定だけで導入する・setup・導入済み通知・prompts）

リモートの MCP サーバは利用者の端末にファイルを書けません。そこで接続時の instructions で AI に setup ツールを呼ばせます。
setup が返す 1 コマンド（`looptrack` の取得 → SHA-256 の確認 → `looptrack issue init`）は、**利用者の承認を得て AI が実行します**。
フックの承認とトークンの登録は利用者が行います。フックの承認は Claude Code なら再起動と確認で、Codex ならターミナルの `codex` の `/hooks` です（AI-GUIDE §7-2）。完全な無人化はしません。

### 流れ

```
MCP 接続（OAuth・X-Looptrack-Project）── instructions: 最初に setup
  └ setup ツール → clientInfo から AI の種類を判定 → 手順（取得・init・login・承認）と配布物の SHA-256・期限つき取得 URL
      └ [AI] curl <券 URL>/looptrack_<OS>_<CPU> → SHA-256 を確認 → ~/.local/bin/looptrack（Windows は %LOCALAPPDATA%\Programs\looptrack）に置く
             → 置き場が PATH に無ければ利用者の PATH に足す（シェルの起動ファイル・Windows は利用者の Path）
             → looptrack issue init --agent <種類> --source server --dist <券 URL>
      └ [AI] looptrack issue login --browser → [利用者] ブラウザでログインと承認（未ログイン時。§3-2）
      └ [利用者] 再起動（PATH の変更もここで効く）とフックの承認
          └ SessionStart のフック: looptrack hook summary --agent <種類> → POST /projects/{slug}/install（実行ファイルの版）
              └ 以後、MCP のツール結果の【導入が未完了】が消える。実行ファイルが古くなると【配布スクリプトの更新】が付く
```

### 接続してきた AI の判定（clientInfo）

| 項目 | 決定 |
| -- | -- |
| 問題 | `/looptrack/mcp` は stateless（要求ごとに一時セッション）です。そのため SDK は initialize の `clientInfo` を以後の要求で覚えていません |
| セッションの見分け | `X-Looptrack-Session` があればそれを使います。無ければ合鍵（PreToolUse の hook が届けた会話のセッション ID）を、それも無ければ接続 ID から作ります。詳細は表の下の「セッションの見分け方」です |
| 記録 | 認証の後・SDK の前のミドルウェアが記録します。詳細は表の下の「接続の記録」です |
| 名乗りの無い接続 | SEP-2575 の `clientInfo` は**任意**です（SDK の `validateRequestMeta`）。そのため名前の無い接続の記録も作られます。**`client_name` が空の記録は判定に使わず、下の「引き方」の ③ User-Agent へ進みます**。`other` で固定すると Copilot が `copilot` と判定されません。計測を有効にしていない利用者の操作まで付与の対象になってしまいます（§9-5） |
| 素の HTTP で要求を組むとき | 新しいプロトコル（2026-07-28 以降）の要求には、params の `_meta` に `io.modelcontextprotocol/protocolVersion` と `io.modelcontextprotocol/clientCapabilities` が要ります（`clientInfo` は任意）。さらに**ヘッダ `Mcp-Protocol-Version` と `Mcp-Method`** も要ります（`tools/call` はこれに加えて **`Mcp-Name`**）。欠けると SDK が `-32020`（例: `missing required Mcp-Method header`）で 400 を返します。SDK のクライアントは必ず `clientInfo` を載せます。**載せない要求を作るには素の HTTP で組みます**（テストの例は `TestMCPDiscoverWithoutClientInfo`） |
| 引き方 | ① 要求の `_meta` の clientInfo（2026-07-28 以降のプロトコルは要求ごとに付きます）→ ② `Mcp-Session-Id` の記録（**同じ利用者のものだけ**。他人の ID は使えません）→ ③ User-Agent → ④ 不明（`other` として扱い、setup の `agent` 引数で上書きできます） |
| 種類 | `claude-code`・`codex`・`copilot`・`other` のどれかです。名前との対応は表の下の「種類の見分け方」です |
| 終了 | DELETE（`Mcp-Session-Id` つき）は `closed_at` を記録して 204 を返します（stateless の SDK は 405 を返すので手前で受けます）。最終利用が 30 日前の記録は housekeeping が消します。最終利用時刻の更新は 1 分に 1 回までです |

セッションの見分け方:

- `X-Looptrack-Session` があればそれを使います。
  - `X-Looptrack-Session-Kind: host` が添えてあれば REST の `actor` と同じに読み、付与の対象から外します（§9-5「器のセッション ID」）。配る接続設定はセッション系のヘッダを送りません（理由は同じ節の表）。
- 無ければ、合鍵（PreToolUse の hook が届けた、そのツール呼び出しの会話のセッション ID）を使います。
  - core の hook `issue-session-bind` が looptrack の MCP のツール（サーバ名は `LOOPTRACK_MCP_SERVER`・既定 `looptrack`。値は Go の正規表現（RE2）で、読めないときは合わないものとして扱い、MCP のツールの呼び出しのときだけ変数名と誤りを 1 行で知らせます）を呼ぶ直前に、`POST /projects/{slug}/session-binds` で `tool_use_id` と hook の入力の `session_id` を届けます。MCP の呼び出しより先に届く必要があるので、切り離さずに同期で送って 1.5 秒で打ち切ります。URL が無い・届かない・時間切れ・古いサーバ（404 `unknown_api`）・拒否のどれでも、何も出さずに呼び出しを通します（fail-open）。
  - サーバは `tool_use_id` を `service.ToolUseHash` で検査・ハッシュにしたうえで、メモリの置き場に置きます。置き場には利用者 × ハッシュ → セッション ID と種類を、期限 2 分・10,000 件まで持ちます。満ちたら期限切れを掃除し、それでも満ちていれば期限の近いものから捨てます。生の値は持ちません。表にはしません。migration・grants は要らず、SQLite 版でも同じに動きます。
  - `mcpCallOf` は `_meta` の `claudecode/toolUseId` のハッシュで同じ利用者の合鍵だけを引きます。印 `mcp-conn:` は付けません。会話のセッション ID なので、CLI が名乗る値とそのまま比べられます（同じ接続の 2 つの会話も見分けられます）。
  - 引けないとき（届いていない・別の利用者が届けたもの・期限切れ・`_meta` が無い・形が違う）は、下の接続 ID か空に戻ります。
  - hook は種類（`kind`）を送りません。器の窓でも hook の入力の `session_id` は会話のセッション ID で、器の印を付けると付与できている MCP の操作まで対象から外してしまうからです（§9-5「器のセッション ID」の「MCP 経路で印を送るか」）。入力に `session_id` が無ければ送りません（環境変数には倒しません）。口は `X-Looptrack-Session-Kind` と同じ読み方で `kind` を受けます（`host` だけを印にし、知らない値は読み捨てます）。
  - 限界: 効くのは Claude Code だけです（`_meta` に ID を入れるのが Claude Code だけなので、配線も Claude Code だけに入れます。Codex・Copilot は従来どおりです）。`claudecode/toolUseId` は公開の仕様ではありません。置き場はメモリだけなので、サーバの再起動をまたいだものと複数台に振り分けて別の台に届いたものは引けません（従来どおりに戻るだけです）。MCP の呼び出しごとに REST が 1 往復増えます。
- 無ければ接続 ID（`Mcp-Session-Id` = `mcp_connections.id`）に印 `mcp-conn:` を付けてセッション ID として使います。
  - このときは器の印を付けません（サーバが発行した値なので）。
  - これで MCP の接続設定にヘッダを書けない AI でも、同じ利用者の別の接続を区別できます。接続を張り直すと値が変わります。
  - 効くのは接続 ID を送り返すクライアントだけです（下の「接続の記録」）。
- 印を付けるのはクライアントが名乗るセッション ID（環境変数由来）と種類が違うためです。
  - 同じ AI が CLI と MCP を併用すると、同じセッションでも値が違います。
  - このため種類の違う ID どうしは「同じか違うか」を比べません（`service.ComparableSessions`）。比べると自分の着手を別のセッションの扱いにしてしまいます。
- 比べられないときも黙って自分のものとして扱わず、一覧と `next` に「別の経路（CLI / MCP）で着手されています。同じセッションかは判定できません」と出します。
  - 使う名前は `cross_path_session` / `cross_path_sessions`・`server.api.issue.cross_path_note` です。
  - 判定できないことを伏せると見落としの側に倒れるからです。
- トークン情報が付いているかの判定（§9-5「その会話」）には使いません。接続 ID はスナップショットの会話と結び付かないからです。従来どおり利用者のスナップショット全体で見ます。

MCP の操作を会話に結ぶ:

- 接続 ID か空のセッション ID で着手した MCP の操作は、CLI から見ると「同じセッションか判定できない」になります。付与の hook（§9-5 の ②）が後から送るスナップショットの会話のセッション ID に、その操作を結びます。
- 突き合わせの鍵はツール呼び出しの ID です。Claude Code は `tools/call` の `_meta` の `claudecode/toolUseId` に、同じ呼び出しの PostToolUse の hook の `tool_use_id` と同じ値を入れます。付与の hook はそれをスナップショットの `tool_use_id` として送ります。
  - サーバは呼び出しの時点で値を検査し（1〜128 字の英数字・`_`・`-`）、SHA-256 の 16 進の先頭 32 字を `issue_events.detail` の `tool_use` に残します（`service.ToolUseHash`。生の値は残しません）。外れた値・キーが無い・文字列でない値は黙って捨てます。
  - `claudecode/` は公開の仕様ではありません。無ければ従来どおり（接続 ID か空のセッション ID）に倒れます。
- スナップショット（trigger `issue_op`・via `mcp`・`tool_use_id` あり）を受け取ったら、`service.LinkMCPEventSessions` が `issue_event_sessions` に結びを足します。重複の再送でも元の行で結びます。何度呼んでも結果は変わりません。
  - 結ぶのは同じプロジェクト・スナップショットを送った（認証した）利用者の `via = mcp` のイベントで、`tool_use` が同じハッシュ・セッション ID が空か `mcp-conn:` で始まるもの・送ろうとした時刻（`COALESCE(attempted_at, received_at)`）の前 `store.UsageAttachWindow` 以内のもの・まだ結ばれていないものだけです。
  - 他人のイベントは結べません。`X-Looptrack-Session` で名乗ったセッション ID のイベントも結びません（名乗った値が優先です）。
- 結びは読むときの session_id を差し替えるだけです。`issue_events` は書き換えません（追記専用のまま）。**操作の利用者・トークン・権限は変えません**。
  - 使うのは着手したセッションの判定（`store.InProgressStarters` → `service.StarterSession`。`next` の規則 1 と一覧・summary の `other_session` / `cross_path_session`）だけです。
  - 結んだ値と比べるのは、見る側が会話のセッション ID を名乗っているとき（CLI など）だけです。見る側が器の ID（`X-Looptrack-Session-Kind: host`）なら結んだ値とは比べません（種類が違うため。従来どおり「判定できない」になります）。見る側が MCP の接続 ID なら記録した値のまま比べます。
  - MCP から呼んだ側の「自分」の判定（MCP の接続から見て、CLI で着手したものが同じセッションか）は、結びでは行いません。合鍵（上の「セッションの見分け方」）が届いた呼び出しは呼び出しの時点で会話のセッション ID を持つので、その値で比べます。届いていない呼び出しは呼び出しの時点では会話のセッション ID が分からないので、従来どおり判定できません。
  - 合鍵で着手した操作は会話のセッション ID を持つので、結ぶ対象（空か `mcp-conn:`）に入りません（結ぶ必要がありません）。
- 効くのは Claude Code だけです（`_meta` に ID を入れるのが Claude Code だけのため）。付与の hook を入れていなければスナップショットが届かないので結ばれません。

接続の記録:

- ミドルウェアは POST の本文から `initialize`（2026-07-28 より前のプロトコル）か `server/discover` を見つけます。
- `server/discover` は SEP-2575 の要求です。新しいプロトコルのクライアントは `initialize` を送りません。`clientInfo` とプロトコルの版を params の `_meta` に載せます。
- 見つけたら接続 ID（16 バイトの乱数の 16 進）を発行します。`mcp_connections` に `clientInfo`・プロトコルの版・`X-Looptrack-Project`・User-Agent を記録します。
- 接続 ID は応答ヘッダ `Mcp-Session-Id` で渡します。SDK の stateless 処理はヘッダを無視するので動作は変わりません。
- ヘッダを以後の要求に付けるかはクライアントが決めます。仕様ではクライアントが ID を受け取るのは `initialize` の応答だけです。旧プロトコルのクライアントは付けて送ります。`server/discover` で始める新しいプロトコルのクライアントは付けません。go-sdk のクライアントも v1.9.0 からこの形です。付けてこない接続では上の接続 ID のセッション ID は使えず空に戻ります。
- DB に置くのでサーバを再起動しても複数台でも引けます。

種類の見分け方:

- 名前に `claude-code` / `claude code` を含めば `claude-code` です。
- `codex` を含めば `codex` です（Codex は `codex-mcp-client`）。
- 次のどれかなら `copilot` です。`copilot` を含む・`Visual Studio Code`（`Visual Studio Code - Insiders` 等）/ `Code - OSS` で始まる・`vscode` である。
  - Copilot CLI は 1.0.86 の実物では `copilot-cli` を名乗りました（2026-09-19 の実測）。`github-copilot-developer` を名乗るという説明もあります。出典は [github/copilot-cli#432](https://github.com/github/copilot-cli/issues/432) の保守者のコメントで、文書にはありません。どちらも `copilot` を含むので `copilot` です。
  - VS Code は `productService.nameLong` を名乗ります。出典は [microsoft/vscode の mcpServerRequestHandler.ts](https://github.com/microsoft/vscode/blob/main/src/vs/workbench/contrib/mcp/common/mcpServerRequestHandler.ts) です。
    [mcpServer.ts](https://github.com/microsoft/vscode/blob/main/src/vs/workbench/contrib/mcp/common/mcpServer.ts) も同じです。
  - 名前の途中に含むだけ（`my Visual Studio Code tool` 等）は `other` です。
  - VS Code は実物では未確認です。クラウド版の Copilot coding agent も CLI と同じ名前なので区別できません。
- それ以外は `other` です。

### setup ツール

入力は `{project?, agent?, cli?, os?, workspace?, loop?}` です。出力（テキストと構造化データ）は次の形です。

`{project, agent, workspace?, ask?, loop_answer?, client {name, version, agent, source}, install（下の導入状態）, steps [{who: ai|human, title, command?, command_windows?, text?}], files [{name, sha256, size, url}], dist_url, dist_url_expires_at, text}`

`ask` と `loop_answer` は下の「loop の問いの 2 段」で使います。答えごとに 2 通りのコマンドを返すことはしません。AI が自分で答えを決めてしまうからです。

| 導入状態 | 手順 |
| -- | -- |
| missing（通知が無い）・stale | 表の下の「missing と stale の手順」です |
| no_hook（手動の通知だけ） | login の確認・フックの承認・確認 |
| current | guide → next（prompt `loop`）から始めます |

missing と stale の手順:

- Claude Code / Codex:
  1. [AI] 取得 → SHA-256 確認 → 置き場に置いて `looptrack issue init --project <slug> --url <URL> --agent <種類> --source server --dist <券 URL>`。SHA-256 の確認は macOS・Linux で `shasum -a 256` / `sha256sum` を、Windows で `Get-FileHash` を使います。
     loop が未選択なら 1 回目の setup は問いだけを返します。答え（`loop`）を付けた 2 回目の ① は取得 + init に `--loop` / `--no-loop` の一方を付けた 1 つです（下の「loop の問いの 2 段」・§8）。
  2. [利用者] トークン未登録なら `login`
  3. [利用者] 再起動・フックの承認
  4. [AI] setup を呼び直して確認
- other:
  1. 取得と `init --agent other`（CLI だけ置く）
  2. [AI] 環境変数と指示ファイル
  3. login
  4. `installed --agent other`
- stale（looptrack の通知がある導入。実行ファイルの版か kit の控えが古い）:
  1. [AI] 上の 1 と同じ取得 + init です。loop の答えがあれば、その旗を付けた 1 つにします（init は 1 回だけ。`self-update` と `--url` の無い init は返しません）。
  2. [AI] 確認（任意）: 置いた looptrack に `LOOPTRACK_API_URL`・`LOOPTRACK_PROJECT` を前置した `issue installed --agent <種類>` です（AI の作業環境の環境変数に頼りません）。
- ローカルモード（デスクトップ版）: login の手順は出しません。CLI はトークンなしで通るからです（`api.Client.LocalMode` が `/healthz` の名乗りを見て Authorization を付けずに呼び、サーバの `localAPI` は Authorization を見ません）。
  配布ディレクトリに looptrack が無いときの ① は、管理者への依頼ではなくトレイのメニューの「CLI を使えるようにする」を頼む利用者の手順です。looptrack はアプリに同梱されています。

loop の問いの 2 段（利用者の判断 2026-09-19）: 1 つの結果に問いと答えごとの 2 通りのコマンドを並べていた時期がありました。すると AI が問いを示さずにコマンドを実行することがありました。Copilot CLI 1.0.86 の実物で 3 回中 2 回でした。モデルによる差があります。問いの段階を飛ばせない形にするため、setup を 2 段にしています。Claude Code・Codex・Copilot で同じ形です。

| 呼び出し | 返すもの |
| -- | -- |
| loop の選択が要る（導入状態の `loop` が none・配布物に kit/loop がある・AI が other でない。§8）で、引数 `loop` が無い | **問いだけ**を返します。詳細は表の下の「問いだけの結果」です |
| loop の選択が要る状態で、`loop` が yes / no | 今までの手順を返します。詳細は表の下の「答えつきの結果」です |
| loop の選択が済んでいる（導入済み・辞退済み）・other・配布物に kit/loop が無い | 今までどおりの手順です。`loop` は使いません（本文に「引数 loop=… は使わない」の 1 行を出します） |
| `loop` が yes / no（y / n も受ける）以外 | エラー |

問いだけの結果:

- `ask: "loop"` です。`steps` は `[{who: human, title: "ループエンジニアリング一式（loop）を入れるかを利用者に問う（…）", text: <問いの文面>}]` の 1 つです。
- 導入のコマンド・`files`（空）・`binaries`（空）・`dist_url`（空。券を発行しません）は返しません。
- 本文の先頭は次の順です。
  1. 「AI への指示: 次の問いを利用者にそのまま示し、答え（入れる / 入れない）を得る。AI が答えを決めない。」
  2. 問いの全文
  3. 「答えを得たら、setup を loop=yes / no（と今回と同じ workspace）を付けて呼び直す（…利用者に問わずに loop を付けて呼ばない）」
- 続けて接続してきた AI と状態を置きます。missing は通知の文で、それ以外は状態の語だけです。更新の文は更新のコマンドを含むので出しません。
- 最後に「この結果には導入のコマンドが無い」を置きます。

答えつきの結果:

- loop の手順は答えに合うコマンド 1 つ（`who: ai`）です。
- missing・stale では取得 + init に `--loop` / `--no-loop` の一方を付けた 1 つが最初の手順になります（承認 1 回）。
- current・no_hook では、`init … --loop` / `--no-loop` の 1 つを §8 の位置に挟みます。
- `loop_answer` には使った答えが入ります。
- 本文の先頭は「AI への指示: 利用者の答え「loop を入れる」（入れない）に合わせた手順。…」です。問いの文面は繰り返しません。
- yes には hook の承認を添えます。no の手順の見出しには辞退の説明（作業ディレクトリごとに問う）を添えます。

作業ディレクトリ単位の判定とも組み合わさります。導入済みの別の作業ディレクトリしか無ければ、その作業ディレクトリは missing・loop 未選択として扱います。1 回目は問いを返し、答え（と同じ `workspace`）を付けた 2 回目で手順を返します。
AI が利用者に問わずに `loop` を付けて呼ぶことまでは防げないので、「利用者の答えを得てから loop を付けて呼ぶ」を次の 5 か所に書いています。setup の説明・引数 `loop` の説明・本文の先頭・接続時の instructions・prompt `setup` です。
既知の限界もあります（利用者の判断 2026-09-19 で制約として受け入れました）。
2 段にした後も Copilot CLI 1.0.86 の auto で選ばれた mai-code-1.1-flash は、答えを渡さない 8 回すべてで問いを利用者に示しませんでした。自分で `loop` を決めて呼び直しています（7 回は yes）。
答えを渡した回（gpt-5.6-luna）は、答えに合うコマンドを 1 つだけ実行しようとしました。サーバの結果の形では問いの段階を強制できません（モデル依存です）。loop が意図せず入ったときは `looptrack issue init --remove-loop` で外せます。
古い呼び方: `loop` も `workspace` も付けずに呼ばれたとき、問いが要る状態なら問いだけを返します。本文の先頭に呼び直し方があり、ツールの一覧（`tools/list`）の setup にも引数 `loop` が出ます。問いを示した後に呼び直せば導入できます。`commands` を読んで実行する作りの AI は、コマンドが無いので何も実行しません（誤って導入することはありません）。

本文（text）の形と大きさ: Copilot CLI は大きなツール結果を一時ファイルに逃がし、先頭のプレビュー（実物で 500 文字）だけを AI に渡します。MCP の instructions も既定では system prompt に入りません。だから本文の先頭に見出しと AI への指示を置きます。見出しは `# イシュー管理の導入（<slug>・<AI>）: 未導入` のような状態の短い語です。問いだけの結果は上の表のとおり指示と問いの全文を先頭 500 文字に収めます。手順の結果には「[AI] の手順は承認を得てから実行・[利用者] の手順は依頼」の 1 行を置きます（答えつきなら答えも）。
配布物の一覧は本文に出しません。出すのは取得コマンドが確かめる実行ファイルのハッシュの 1 行と、件数・一覧の URL だけです。全件の SHA-256 は構造化データの `files` / `binaries` と一覧 `/setup/<券>/` にあります。init は一覧の SHA-256 で確かめます。
大きさは AI に渡る本文で測り、テストで固定しています（`TestSetupTextSize`）。

- 未導入の手順: 8 KiB 以下（Go 版で OS が分からず sh と PowerShell の両方を出すときは 16 KiB 以下）
- 問いだけの結果: 2 KiB 以下
- 実測: 問いだけで約 1.7 KB（約 760 文字）・loop=yes で約 4.5〜4.9 KB・loop=no で約 3.7〜4.0 KB
- 根拠: Copilot CLI の閾値は公式文書で 20 KiB です（`COPILOT_LARGE_OUTPUT_THRESHOLD_BYTES`。「Managing context in GitHub Copilot CLI」）。ただ MCP の結果を約 10 KB で切り詰める不具合の報告（github/copilot-cli#1732）があるので、保守的に取っています。
- 構造化データ（`_meta`）は AI に渡らない前提なので測りません（変更前: 本文 10.6 KB・結果全体 37 KB → 変更後: 本文 6.6 KB）。

作業ディレクトリの単位の判定: 導入済み通知は利用者 × プロジェクト × AI で 1 行（最後の通知）です。そのままでは同じプロジェクトの 2 つ目の作業ディレクトリ（別のリポジトリ・clone・端末）でも「導入済み」を返していました。手順も出ませんでした（Codex の実物で発生）。
対策として setup の任意の引数 `workspace` の最後の要素（ディレクトリ名）を通知の `workspace` と比べます。

- 引数は AI の作業ディレクトリの git のルートの絶対パスです。接続時の instructions・setup の説明・prompt `setup` で渡すよう案内しています。
- 通知の `workspace` は CLI が送る導入先ディレクトリの名前です（パスは送りません）。
- 比べるときは大文字小文字を区別せず、「/」「\」の区切りを受けます。引数は保存しません。

違えばその作業ディレクトリは missing として手順を返します。loop の選択もその作業ディレクトリで問い、本文に最後の通知の作業ディレクトリ・ホスト・時刻を出します。`workspace` を渡さない呼び方と、通知に `workspace` が無いとき（送らない古い CLI）は従来どおりです。
MCP のツール結果に付ける【導入が未完了】は従来の単位（利用者 × プロジェクト × AI）のままにします。要求に作業ディレクトリが無いからです。setup なら AI が引数で渡せますが、他のツールの呼び出しごとに渡させるのは重すぎます。

Copilot 向けの手順のコマンド: Copilot（CLI・VS Code）は `.claude/settings.json` の env を CLI に渡さないので、agent が copilot のときは、サーバの URL とプロジェクトの環境変数を手順のすべてのコマンドの前に置きます。login の手順の文中の `config` の確認も含みます。置くのは `LOOPTRACK_API_URL` / `LOOPTRACK_PROJECT` です。手順のコマンドは利用者の端末に貼られることがあるので、値を呼び出し元のシェルに残さない形にします。残ると同じ端末で別のプロジェクトに移ったときに、そちらの looptrack が黙ってこのプロジェクトに向きます。sh は手順のコマンド（`&&` でつないだ取得 + init を含む）をサブシェルの `(export A=… B=… && <コマンド>)` で包みます。文中に示す単純コマンド（`config` の確認・辞退済みの案内の init）と確認の `installed` は `A=… B=… <コマンド>` です。PowerShell は `& { $__ltPrevApiUrl = $env:A; $__ltPrevProject = $env:B; $env:A = '…'; $env:B = '…'; try { <コマンド> } finally { $env:A = $__ltPrevApiUrl; $env:B = $__ltPrevProject } }` で、終わったら（失敗しても）前の値に戻します。退避の変数名は包む中身（取得の手順の `$U`・`$S`・`$D`・`$B`・`$P`）と重ならない名前にします。PowerShell の変数名は大小を区別しないからです。sh の前置は環境変数の `LOOPTRACK_*` だけで、中身のシェル変数（`U`・`S`・`D`・`sum`）とは重なりません。Claude Code には付けません。例外は更新の後の確認（`installed`）と other の `installed` で、どの AI でも単純コマンドの形で付けます。
CLI（Go 版）の「サーバの URL がありません」の案内では URL を固定値（本番）で出しません。代わりに `<サーバの URL>`（MCP の接続設定の URL から末尾の `/mcp` を除いたもの）と書きます。ローカルのサーバでは固定値が誤りになるからです。

期限つきの取得 URL（券）: `/looptrack/setup/<券>/`（一覧。`GET /api/v1/dist` と同じ JSON）と `/looptrack/setup/<券>/<名前>`（本体・`X-Looptrack-SHA256`）の 2 つです。
券は「用途 dist・利用者 ID・期限」を `LOOPTRACK_SECRET_KEY` の AES-GCM で封じたものです。DB に置かず改ざんできません。**有効期間は 1 時間で配布物の取得だけ**に使えます。
無効化された利用者の券は通しません。無効・期限切れのときは 403 で「setup ツールを呼び直す」と返します。
理由: MCP の接続（OAuth）はあっても CLI のトークンがまだ無い端末があります。そうした端末でも手作業なしで配布物を取れるようにするためです。`/api/v1/dist` は公開しません（従来の決定を保ちます）。券は AI の会話に載ります。ただ 1 時間で失効し配布物の取得以外には使えません。

### 導入済み通知（`agent_installs`・マイグレーション 0007）

| 項目 | 決定 |
| -- | -- |
| 送る側 | **フック**: SessionStart の `looptrack hook summary --agent <種類>`（init が配線します）。要約の取得に続けて `POST /projects/{slug}/install` を送ります（`trigger: hook`・2 秒で打ち切り・失敗しても起動を妨げません）。古ければ要約の後に【配布スクリプトの更新】を出します。**手動**: `looptrack issue installed --agent <種類>`（`trigger: manual`・状態を表示します） |
| 送る内容 | `{agent, trigger, source（link / copy / server。symlink なら link、実体なら .looptrack-kit.json（無ければ旧 .im-dist.json）の値）, files {配布ファイル名: SHA-256}（実体＝symlink ならリンク先の内容から計算）, host（ホスト名）, workspace（導入先ディレクトリの名前。パスは送らない）, self_repo（looptrack 自身のリポジトリからの通知のときだけ true）, core {bundle_sha256}, loop {installed, declined, bundle_sha256, version}}`。`core` / `loop` は `.claude/.looptrack-kit.json` の控えから作ります（§8。無ければ送りません） |
| 保存 | 利用者 × プロジェクト × AI の種類で 1 行です（最後の通知で上書きします）。`hook_at` はフックからの通知でだけ進み、手動の通知では消えません。`bundle_sha256` は名前順の「名前 ハッシュ」行の SHA-256 です |
| 判定 | missing → **no_hook** → **stale** → current の順に見ます。missing は行が無い状態です。no_hook は claude-code / codex で `hook_at` が無い状態で、フックが承認されて動いた証拠がありません。stale は `scripts.Names` のどれかが現在の配布物と違うか、kit の core / loop の一式のハッシュが違う状態です（§8）。other はフックが無いので手動の通知で current になります |
| 自分自身 | `self_repo` が立っている導入では**kit（core / loop）を配布物と比べません**。looptrack 自身のリポジトリの kit は配布物より新しい元データなので、差が出るのが当たり前です。促された `issue init` を正本で実行しても、クライアントは何も書かずに終えます。書けば古い配布物が元データを上書きしてしまいます。判定は配置（`kit/embed.go` と `cmd/looptrack`）を見るクライアントの `cli.IsSelfRepo` の 1 か所です。`init` が何もしない判定も、要約と `doctor` が init に触れない正本用の直し方を出す判定も、同じものを使います。比べなかったことは状態の文に出します（`server.mcp.setup.state.self_repo`）。実行ファイルの古さ（`self-update`）は抑えません。ただし古いときに `setup` が返す取得の手順は、取得・置き換え・PATH の段だけで `init` を含みません（`fetchStep`。古いときの案内も `server.mcp.setup.update.refetch_self_repo` にして「取得と `init` をまとめた 1 つ」と書きません）。正本に `init` は要りません。以前のクライアントは正本での `init` を拒否したので、付けると looptrack は置き換わったのにコマンド全体が失敗で終わりました。置き換えた版は確認の手順（`issue installed`。正本からも `self_repo` と版を送る）か次のセッション開始時のフックが知らせます。この除外は loop の状態を問わず `self_repo` だけで決めます（loop が installed の正本でも `init` は何もしないため）。**loop も問いません**: 未選択でも `setup` は loop の問いを出さず、引数 `loop` を付けても `init` のコマンドを返しません（辞退の記録があっても `init --loop` を勧めません）。答えに合わせて返す `init` は正本では何もしないので、問いに答えても意味のないコマンドしか返らないからです。正本の `.claude/` は kit を指して手で配線します。loop が未選択か辞退の正本の導入を「正本として扱う」判定は `selfRepoLoop` の 1 か所で、setup の問い（`needLoopAsk`）・loop の状態の文（`loopPhrase`。`server.mcp.setup.loop.self_repo`）・辞退の勧め・guide の「次に読むもの」・prompt `loop` の選択（§8）がこれを使います。loop が installed の正本の導入は通常どおり扱います |
| 権限 | プロジェクトの閲覧権限があれば送れます（viewer も CLI とフックを使うためです）。見えないプロジェクトは 404 です。入力の検査に外れると 400 です。検査するのは agent・trigger・source の値と、files が 1〜32 件・名前に `/` を含まない・ハッシュが 16 進 64 文字であることです |
| 読む | `GET /projects/{slug}/install` → `{project, installs: [claude-code, codex, other の状態], latest_bundle_sha256}`（自分の分だけ） |

ツール結果への指示: 状態が current でなければ、MCP の受信ミドルウェアが `tools/call` の結果（エラーの結果も）に指示を足します。1 つの text content として足して `_meta` に `looptrack/notice` を付けます。
判定に使う AI は上の clientInfo です。プロジェクトは引数・`X-Looptrack-Project`・唯一のプロジェクトの順に決め、決まらない呼び出しには付けません。setup ツール自身にも付けません。
AI を判定できないときはその利用者・プロジェクトの導入のうち最も進んだ状態で判定します。
変更系ツールの結果に 0059 の付与の指示（`usage_notice`）も付くときは次の順です。

1. 操作の文
2. 同じ text content の中で付与の指示
3. 別の text content で導入の指示

操作ごとの指示が先で環境の指示が最後です。
CLI の `summary` の末尾にはトークン情報の未付与→ レポートの作成依頼→ 導入状態（current 以外のとき）の順に出します。

| 状態 | 付く文（抜粋） |
| -- | -- |
| missing | 【導入が未完了】…導入済み通知が届いていません。setup ツールを呼び、返った手順を利用者の承認を得て実行してください |
| no_hook | 【導入が未完了】…フックからの通知がまだ届いていません。利用者が Claude Code を再起動し…承認（Codex は /hooks で信頼・Copilot は新しいセッション。CLI はフォルダの信頼） |
| stale | 【配布スクリプトの更新】…更新: setup ツールを呼び、返った手順（looptrack の取得と init をまとめた 1 つのコマンド。--url 付き）を利用者の承認を得て実行する |

### prompts

| 名前 | 内容 |
| -- | -- |
| `loop` | ループの 1 周です。手順は表の下の「prompt loop の手順」です。loop が入っている作業環境では `/iterate` の手順に切り替わります（§8） |
| `review` | 人の判断待ちと外からの反応を利用者に持ちかけます（全文は §9-3-5）。手順は表の下の「prompt review の手順」です |
| `setup` | setup ツールを呼びます（workspace つき）。結果が loop の問いだけなら利用者に示して答えを得ます。それから `loop`（yes / no）と同じ workspace を付けて呼び直します（AI が答えを決めません）。[AI] の手順は利用者の承認を得て実行し、[利用者] の手順は依頼します。再起動後に setup で「導入済み」を確かめます |

prompt loop の手順:

1. 未読なら guide を呼びます。
2. 「人の判断待ち」「外からの反応」に項目があって利用者がいれば、先に `review` の手順を行います（§9-3-5 の 0'）。
3. next を呼びます。
4. 作業します。分かった時点で add_comment し、不具合は create_issue で起票します。聞いた反応は先頭「フィードバック: 」で add_comment します。
5. 受け入れ条件を 1 つずつ検証します。
6. set_status Done にします（comment に検証結果）。利用者の判断が要るものは Done にせず In Review にし、判断してほしい点を comment に書きます。
7. 続けるなら次の next を呼びます。そうでなければ報告して止まります。

prompt review の手順:

1. project_summary を呼びます。
2. In Review を滞留の長い順に示します（何を作ったか・検証結果・判断してほしい点）。
3. 返答を先頭「判断: 」「差し戻し: 」で add_comment し、Done / Todo へ動かします（決まらなければ In Review のまま）。
4. 未応答のフィードバックの対応を決め、先頭語の無いコメントで応答します。
5. 件数を報告して止まります（この prompt の中では next を呼びません）。

引数は `project` です（省略すると `X-Looptrack-Project`）。Claude Code では `/mcp__looptrack__loop`・`/mcp__looptrack__review` のようなスラッシュコマンドとして出ます。

### DNS rebinding の対策（Host の検査）

攻撃者のドメインを 127.0.0.1 に向けると、ブラウザは手元のサーバへ Host がそのドメインのままの要求を送ります。
go-sdk の既定の判定（ループバックのアドレスで受けた要求は、Host もループバックでなければ 403）のままだと、
127.0.0.1 で待ち受けてリバースプロキシ（nginx / Caddy）が公開の Host を渡す配置（`install.sh` の systemd 方式）では MCP の要求がすべて 403 になります。
このため SDK の判定は切り（`DisableLocalhostProtection`）、`/mcp` の入口（認証より前）で次のように判定します（`mcpHostAllowed`）。

| 受けたローカルアドレス | Host（ポートを除く） | 結果 |
| -- | -- | -- |
| ループバック | ループバック（127.0.0.0/8・`::1`・`localhost`。SDK の判定と同じ範囲） | 通す |
| ループバック | `LOOPTRACK_PUBLIC_URL` の host（大文字小文字は無視） | 通す |
| ループバック | それ以外（公開の URL が無いときは、ループバック以外のすべて） | **403**（`Forbidden: invalid Host header "…"`）。トークンの有無に関わらず 403 で、401 の案内も返しません |
| ループバック以外（コンテナの中で受ける配置など） | 問わない | 判定しません（SDK の既定と同じ） |

- `X-Forwarded-Host` は見ません（要求の送り手が自由に付けられるからです）。
- 公開の URL を持たないデスクトップ版（ローカルモード）では、SDK の既定と同じくループバックの Host だけが通ります。
  ローカルモードではこの判定より前に全経路の Host の検査（421。§3-3「ローカルモードのブラウザ経由の攻撃への備え」）も効きます。
- 検査は `TestMCPHostBehindProxy`・`TestMCPHostWithoutPublicURL` が固定しています。

### 限界

- 人の承認は最低 1 回要ります（コマンドの実行許可・フックの承認）。CLI のログインでは AI が `looptrack issue login --browser` を実行します。利用者はブラウザでログインと承認をします（§3-2。トークンは会話に出ません）。ブラウザの無い環境だけは発行したトークンを `login --url` に貼る手作業が残ります。
- 同じ利用者が複数の端末に導入した場合、状態は最後に通知した端末のものになります。setup の `workspace` も最後の通知とだけ比べます。
  この仕組みのため 2 つの作業ディレクトリで同時にセッションを開くと、導入済みの側でも「未導入」になることがあります。後から通知した他方の名前と違う場合です。
  手順の init を再実行しても「変更はありません」で終わるので、壊れはしません。名前だけを比べるので、別のホストの同名のディレクトリは区別できません。
- 手で配線した既存のプロジェクト（`--agent` の無い SessionStart）は通知を送りません。`looptrack issue init` を再実行すると `--agent` が付きます。

## 7. Web（閲覧画面）

旧ビューア（`scripts/issue_web.py`。削除済み・タグ `archive/file-mode`）のハブ・ボード・一覧・トレース・詳細を `/looptrack` 配下へ移しました。閲覧が中心です。書き込みは担当者の変更（下の「担当の変更」）と、起票・状態の変更・コメントの追記のフォーム（下の「起票・状態・コメントのフォーム」）だけです。

| 項目 | 内容 |
| -- | -- |
| 画面 | `/looptrack/`（プロジェクト選択）と `/looptrack/p/<slug>/`（ボード / 一覧 / トレース + 詳細ドロワー）です。どちらもログイン必須で、権限の無いプロジェクトは 404 です。全プロジェクトの受信箱 `/looptrack/decisions` は §9-12 にあります |
| 一覧に出るプロジェクト | **管理者も含め、参加している（`project_members` に行がある）プロジェクトだけ**です。役割は `project_members` の値をそのまま出します。管理者にはハブにプロジェクト管理（§3-1）への導線を出します（`data-admin`・参加 0 件のときの案内）。参加していないプロジェクトも `/looptrack/p/<slug>/` を直接開けば見られますが、**閲覧のみ**です。アーカイブ済みのプロジェクトは一覧にも出ず、直接開いても 404 です（戻すのはプロジェクト管理から。§3-1）。**管理者もプロジェクトの中では `project_members` の役割で動きます**。viewer で参加しているときや参加していないときは、担当の変更・レポート作成依頼のフォームを出しません（§3-1「一覧用と解決用」） |
| データ | 画面は骨組みだけを返します。詳細は表の下の「ボードのデータの取り方」です |
| 本文を載せない理由 | 全件の本文を載せると数百件のプロジェクトで応答が数 MB になりました（大半はクローズ済みの本文）。4 秒ごとの見直しで遅い回線が埋まりました。画面が本文を使うのは詳細と検索だけなので、どちらも必要なときだけ取ります |
| 詳細の本文 | 詳細を開いたときに既存の 1 件取得 `GET …/issues/{id}?project=<slug>` を呼び、`markdown` から frontmatter を除いて描きます（ボードの `body` と同じ範囲）。ボードの各イシューの `version`（コメントや状態の変更でも進みます）ごとに覚え、版が同じなら取り直しません |
| 本文の検索 | 検索欄に語があるときだけ `GET …/projects/<slug>/board/search?q=<語>` を呼びます（打鍵から 250ms 待ちます）。受け取るのは本文（コメントを含む）に語を含むイシューの ID の列だけです。照合はサーバで行い、大文字小文字を区別しない部分一致です（画面の照合と同じ）。題名・ID・ラベル・担当・refs・traces の照合は従来どおり画面で即座に行います。どちらかに当たれば出します。**サーバで照合する理由**: 画面で照合するには全件の本文を一度は送ることになります（数 MB）。検索のたびにその転送を待たせてしまいます。サーバなら返すのは当たった ID だけで済みます。ボードの内容が変わった周期には検索も取り直します |
| 圧縮 | API の JSON の応答は、要求が `Accept-Encoding: gzip` を持つときにサーバが gzip で返します（`internal/server/gzip.go`）。前段の nginx の設定に頼らず、ローカルモードやデスクトップ版でも効くようにするためです。対象は `Content-Type: application/json` の応答だけで、304・xlsx・配布物には触りません。`Vary: Accept-Encoding` を付け、CSP などのヘッダは変えません |
| CSP | インラインスクリプトを禁じているので、JS は `static/*.js`（ES モジュール）に置きます。データもインラインに埋め込みません |
| XSS の修正 | `esc` が `"` と `'` も落とすようにし、属性値は `attr` を通します。Markdown のリンク先は `safeURL` で `http(s)` / `mailto` / 同一ページ内 / 相対パスだけに限ります（`javascript:` `data:` `//…` は無効なリンクにします）。ID・状態・型も属性値でエスケープします |
| 詳細の「ファイル」行 | ボード JSON の項目 `imported`（真偽）が true のときだけ出します。true は旧ファイルモードから取り込んだものを表します（`issue_events` に `kind='import'` があり、`path` の元ファイルがタグ `archive/file-mode` に実在します）。サーバで起票したものは `file_name` を合成しているだけなので出しません。判定はプロジェクトごとに 1 回のクエリです（`store.ImportedIssueIDs`）。API の `file_name` と作成応答の `path` は変えません |
| 検査 | 表示の変換は `static/render.js` に分け、`node --test static/render_test.mjs` で検査します（Go のテストからも呼びます） |
| 表示名・ヘッダ | ヘッダは全画面共通です。詳細は表の下の「ヘッダの組み立て」です |
| レポート作成 | ボードのヘッダの「レポート作成」から `/looptrack/p/<slug>/report-requests` へ進みます。期間（前回以降 / 開始日〜終了日）・対象・メモを指定して、トークンレポートの作成を**依頼**します（editor 以上・CSRF・JS なしのフォーム。閲覧者は一覧だけ）。サーバはレポートを作りません（§9-5「レポートの作成依頼」） |
| 担当の変更（**閲覧のみの例外**） | 詳細ドロワーに「担当」の行と変更フォームを出します（担当にできる人の選択・未設定・自分・引き継ぎの理由）。出すのは editor 以上だけで、クローズ済みには出しません。送信は **JS を使わない通常の POST** `/looptrack/p/<slug>/issues/<ID>/assign` です（`web()` の CSRF 検査・`via=web`）。`internal/service` の `Assign` を CLI / MCP と同じように通ります。成功すると 303 でボードの同じイシュー（`#<ID>`）へ戻ります。失敗したら同じ文言を `assign.html` に出し、400 / 403 / 422 をそのまま返します（viewer が直接 POST しても 403 です）。本文の編集は画面に足しません（状態の変更・起票・コメントは下のフォームで行います） |
| 起票・状態・コメントのフォーム | ターミナルを使わない利用者の入口です。詳細は表の下の「起票・状態・コメントのフォームの動き」です |
| 担当の表示と絞り込み | ボード JSON の各イシューに `assignee`・`assignee_inactive` を持たせます。全体には `me`（自分の login）・`can_edit`・`members`（担当にできる人）を持たせます。カードと一覧には担当を出します（印付きは「権限なし」）。フィルタには「担当: すべて / 自分 / 未設定 / 各担当者」を出します。課題管理表には「担当」列を足します（印付きは `login（権限なし）`） |
| 外からの反応の印と絞り込み（§9-3-6） | ボード JSON の各イシューに `feedback_pending`（未応答のフィードバックの件数）を持たせます。判定は `store.PendingFeedbacks` の SQL をプロジェクトごとに 1 回流すだけで、画面では数え直しません。カードのタグには「反応 N」を出します。フィルタには「未応答の反応」を出します（未応答のあるものだけです。クローズ済みも含み `list --has-feedback` と同じ集合です）。4 秒ごとの見直しで `feedback_pending` の変化も描き直します（ETag の内容に含まれます）。詳細ドロワーのコメントは特別扱いしません（先頭語がそのまま見えます）。**フォームは足しません**。フィードバックの登録は CLI / MCP のコメントで editor 以上が行い、viewer は登録できません |
| 課題管理表 | ボードの「エクスポート」で、**今出ている一覧（絞り込みと並び順のまま）**を xlsx にします。画面は ID の並びと絞り込みの説明を `POST …/issues.xlsx` に送るだけです。組み立ては `internal/xlsxreport`（CLI と共通）が行います。見出しの固定・フィルタ・状態の色分けを付け、印刷は横向きで幅に合わせます |

ボードのデータの取り方:

- 中身は `/looptrack/api/v1/projects`（ハブ）と `/looptrack/api/v1/projects/<slug>/board`（全件の項目。**本文は含みません**）から取ります。
- 4 秒ごとに見直します（現行と同じ間隔）。見直しは前の取得が終わってから次を予約します（`static/board_data.js` の `makePoller`）。`setInterval` は前の完了を待たないので、遅い回線では要求が積み上がるためです。
- ボードの応答は `ETag`（弱い。`generated` を除いた内容のハッシュ）を持ちます。画面は `If-None-Match` を付けて見直します。
- 変化が無ければ本文の無い 304 が返り、転送も描き直しもしません（`generated` の分単位の変化は変化に数えません）。
- 304 でも「… 時点」を進められるよう、`generated` はヘッダ `X-Looptrack-Generated` でも返します。
- 表示形式と絞り込みの条件はブラウザの localStorage にプロジェクトごと（キー `im.filters.<slug>`）で残し、次に開いたときに戻します（`static/board_prefs.js`）。サーバにもアカウントにも持ちません。対象は表示形式・検索語・型・優先度・「着手可能」「クローズ済みを隠す」「未応答の反応」・ラベル・担当です。読み戻しは 1 項目ずつ検め、知らない値は捨てて既定のままにします。ボードの JSON が届いた最初の 1 回だけ、今のデータに無いラベルと担当を外します。並び順は別のキー `im.sort` のままです。localStorage が使えない環境では、保存も読み戻しも諦めて既定で開きます。デスクトップ版が別のポートに逃げた回は origin が変わるので、条件は引き継がれません
- 取得に失敗したら console と画面の帯（`#loadError`・文面は対訳表の `server.web.board.load_failed` など）に出します。次の周期で取り直して成功すると帯を消します。

ヘッダの組み立て:

- 部品は `templates/layout.html` の `nav` / `appbar_start` / `appbar_end` / `usermenu` と `static/appbar.css` です。
- ブランド「イシュー管理」と利用者メニューはここだけで組み立てます。
- 画面固有の要素は `appbar_start` と `appbar_end` の間（差し込み枠 `appbar-slot`）に差し込みます。ボードのプロジェクト名・検索・タブ・画面の操作と、レポート作成・担当の変更のパンくずがこれに当たります。
- ボードの帯に並べる操作は「起票」と「ダッシュボード」だけです。占有・在席・記憶・連絡・レポート作成は「その他」（`appbar-more`）のメニューに畳みます。開閉は利用者メニューと同じ `<details>` で、JS は使いません。並べると幅 1280 でも枠が 2 段に折り返し、プロジェクト名の下の件数と時刻が省略されました。
- ボードの絞り込みの段は `appbar_row_end` と `appbar_close` の間（`appbar-below`）です。
- 行はブランド・差し込み枠・利用者メニューの 3 列です。どの幅でも利用者メニューは 1 行目の右端に残ります。
  - 幅 1000px 以下では `appbar-wide` の要素（ボードの検索とタブ）を次の行へ全幅で回します。
  - ボードは 601〜760px で利用者メニューの表示名を畳み、アバターだけにします。表示名を出すと 1 行目に収まらず、利用者メニューが 2 行目へ折り返しました。
  - 画面の操作がある行では 601〜1000px で操作が利用者メニューのすぐ左に付きます（ダッシュボードの「ボード」など）。余白を取るのは先頭の操作の `margin-left:auto` だけで、セレクタは `.appbar-slot:has(.appbar-action) ~ .usermenu` です。
  - 600px 以下では画面の操作と「その他」も 2 行目へ回します。
  - パンくずと表示名は省略記号で縮みます。
- 部品のクラス（`appbar-sep` / `appbar-crumb` / `appbar-title` / `appbar-action` / `appbar-more` / `appbar-wide` / `appbar-below`）のスタイルも appbar.css だけに置きます。画面のスタイルシートが持つのはボードのヘッダを上に留める指定だけです（`TestAppBarSource` が検査します）。
- 幅ごとの崩れは `deploy/dev/appbar-check.sh` で確かめます。使い捨て DB とローカルのサーバ・Playwright で、11 画面 × 幅 360〜1280 × ライト / ダークを測ります（英語はボードだけ）。ボードは幅 1280 で帯の操作が 1 段に収まり、件数と時刻の行が省略されないことも測ります。
- 利用者の表示名をクリックするとアカウント設定・利用者管理・ログアウトのメニューが開きます（JS は使わず `<details>`）。
- 404・OAuth のエラー・接続の許可にも利用者メニューを出します。どれもログイン後にだけ出る画面です。どのアカウントで操作しているかの確認と切り替えの入口になります。
- ログイン前の画面（ログイン・確認コード・二段階認証の設定・セットアップ未完了）はヘッダを持ちません。

起票・状態・コメントのフォームの動き:

- ボードのヘッダに「起票」ボタンを出します（`board.html`。`canWrite(role)`＝editor 以上のときだけサーバが出します）。
- 押すと詳細ドロワーに起票フォームが開きます（題名・型・優先度・本文・受け入れ条件。既定は CLI の new と同じ task / P2 / Todo）。
- 詳細ドロワーには「状態の変更」（状態 + 任意のコメント）とコメントの追記のフォームも出します（ボード JSON の `can_edit` のときだけ）。
- 送信は JS の `fetch` で既存の REST API を呼びます（`POST …/projects/{slug}/issues`・`…/issues/{id}/status`・`…/issues/{id}/comments`）。認証は画面のセッション（Cookie）+ `X-CSRF-Token`（`body[data-csrf]`）です。
- サーバ側に書き込みの経路は足していません。権限・ルール・`via=web` は API と同じで、viewer が直接呼んでも 403 です。
- 本文は `render.js` の `buildIssueBody` が「本文 + 受け入れ条件の節」として組みます（1 行 1 項目に `- [ ] ` を補います）。
  - 見出しと「未記入」は雛形と同じ語を作成者の言語で書きます。英語なら `## Acceptance criteria` です。
  - `board.html` が `domain.template.acceptance_heading`・`domain.template.empty` を画面の文面として渡します。
  - それをサーバの `domain.NewDocument` が CLI の new と同じ雛形（背景 / 内容 / 受け入れ条件 / コメント）に差し込みます。本文が受け入れ条件を持てば雛形の受け入れ条件は外れます。
- 失敗（403・400・ルールの 422）したら、サーバの `error.message` をフォームの下にそのまま出します。
  コメントの秘密の検査（422 `comment_secret`・§9-1 `comment.reject_secret`）も同じです。成功した応答が注記（`secret_notice`）を載せたら、
  コメントの追記ならコメントのフォームの下に、状態の変更なら状態の変更フォームの下（`acceptance_notice` と同じ位置）に出し、ドロワーを閉じるか同じフォームから次に送ると消します。
- 上書きできる違反（`error.overridable`。`usage` / `verify` のクローズ時の必須など）なら「上書きの理由」の欄を出し、再送できるようにします。
- 4 秒ごとの見直しではドロワーのフォームに書きかけがあれば詳細を開き直しません。
- 画面の操作は人の操作なので、`usage.require_on_close` には掛かりません。この規則の対象は AI の操作だけです。

### ハブの横断の要約（`GET /api/v1/overview`）

ハブはプロジェクトのカードの上に 4 つの区画を描きます。あなたの作業・進行中の作業・未解決の bug・最近の動きです。
中身は `GET /api/v1/overview`（`internal/server/overview_api.go`）から取ります。描くのは `static/render.js` の `hubOverview` です。
数え方はほかの画面の関数をそのまま呼び、この経路ではプロジェクトをまたいで並べ直して上限で切るだけにします。

| 項目 | 内容 |
| -- | -- |
| 並べるプロジェクト | ハブのカードと同じく参加しているプロジェクトだけです。管理者も参加分だけで、アーカイブ済みは出ません |
| あなたの作業 | ハブのカードの `attention` と同じ `projectAttention`（`service.ProjectAttention`）で数えます。件数が 1 以上のプロジェクトを合計の多い順に並べ、区画の末尾に `/decisions` へのリンクを置きます |
| 進行中の作業 | In Progress のイシューを優先度の高い順、同じなら更新の新しい順に並べます。セッションは在席の画面と同じ `service.SessionStates` から作業中と返答待ちだけを取り、停止は出しません |
| 未解決の bug | クローズしていない `type: bug` を進行中の作業と同じ順に並べます |
| 最近の動き | クローズ済みを含む全イシューを更新の新しい順に並べます |
| 上限 | 区画ごとに 8 行（`overviewTop`）です。超えた分は `more` と `sessions_more` に件数だけを返します。最近の動きの画面は件数を出しません |
| 読み取りの失敗 | 1 つのプロジェクトのイシュー・人の対応が要る数・セッションのどれかが読めなくても応答は返します。そのプロジェクトを `failed` に挙げ、ログに残します。イシューが読めなかったプロジェクトはどの区画にも出ません。500 を返すのは参加しているプロジェクトの一覧を読めなかったときだけです |
| 見直し | ハブは 20 秒ごと（`hub.js` の `OVERVIEW_INTERVAL`）に取り直します。カードの 4 秒より長いのは、全プロジェクトのイシュー・判断の依頼・在席を読むからです。カードと同じ `makePoller` で、前の取得が終わってから次を予約します |

応答の欄:

| 欄 | 内容 |
| -- | -- |
| `generated` | 作った時刻（ハブの一覧と同じ形） |
| `projects` | 並べたプロジェクトの数 |
| `failed` | 読み切れなかったプロジェクト（`{slug, name}` の配列。無ければ空） |
| `yours` | あなたの作業。`decisions`・`in_review`・`feedback` とその合計の `total`、プロジェクトごとの `rows`、切り捨てた行数の `more` |
| `yours.rows[]` | `slug`・`name`・`decisions`・`in_review`・`feedback`・`total` |
| `in_progress` | 進行中の作業。`count`（切る前の件数）・`issues`・`more` と、セッションの `sessions`・`sessions_more` |
| `bugs` | 未解決の bug。`count`・`issues`・`more` |
| `recent` | 最近の動き。`count`・`issues`・`more` |
| `issues[]` | `slug`・`name`（どのプロジェクトか）・`id`・`title`・`type`・`status`・`priority`・`updated`・`assignee`（担当がいるときだけ） |
| `sessions[]` | `slug`・`name`・`user`・`machine`・`agent`・`branch`・`state`（`working` か `waiting`）・`state_text`（在席の画面と同じ文）・`issues`・`seen`（最後に送った時刻。在席の無いセッションは空） |

セッションは返答待ちを先に置き、その中では依頼の古い順です。作業中は最後に送った時刻の新しい順です。
画面では返答待ちの状態の文がそのプロジェクトの受信箱へ、作業中は在席の画面へのリンクになります。

## 8. kit（導入セット core / loop と選択導入）

init（§5-2）と setup（§6）が各プロジェクトへ入れるものを 2 層に分けます。内訳と判定理由の元の定義は [kit/README.ja.md](../../kit/README.ja.md) にあります。

| 層 | 内容 | 入れ方 |
| -- | -- | -- |
| **core** | CLI・鮮度ガード・トークン計測の hook・SessionStart の summary・skill `/issue`・案内節 | init / setup が無条件に入れます |
| **loop** | 出力規律・作業規律・確認モード・引き継ぎ鮮度・イテレーション規律（iterate）・文脈の大きさの警告・記憶注入・背景プロセス検知 | 利用者が AI を介して要 / 不要を選びます。後から追加も除去もできます |

### 配布

- 実体は `kit/core/`・`kit/loop/` にあります（rules・skill・`manifest.json`）。hook の実体は looptrack の中にあり、kit にファイルはありません。
- `kit/embed.go`（パッケージ `kit`）が `kit/` の下を埋め込みます。`GET /api/v1/dist` と `/looptrack/setup/<券>/` の一覧には `kit/core/skills/issue/SKILL.md` のような相対名で出します（SHA-256・size つき）。
- 配るのは `core/`・`loop/` の下だけです（`README.md`・`embed.go`・「.」「_」で始まるファイルは出しません）。`kit/loop` が無い版でもビルドは通ります。
- 本体は `GET /api/v1/dist/{name...}`・`/looptrack/setup/<券>/{name...}` で取れます。`/` を含む名前はそのままのパスでも、`%2F` で 1 セグメントにしても取れます。一覧に無い名前は 404 です。
- 導入状態の比較（§6 の stale）では、スクリプトをファイルごとに比べます（`distSums`）。kit は **core と loop を別々に一式のハッシュで**比べます（`latestDist`・下の「導入済み通知の core / loop」）。
- `kit/loop/manifest.json` が配線を持ちます。形は `{version: 1, layer: "loop", entries: [{name, kind: hook|rules|skill|script|verify, event, matcher, timeout, order, runner: "looptrack", codex: {event, matcher, block?} | {agents_md} | null, copilot: codex と同じ形}]}` です。
  - `name` は `kit/loop/` からの相対パスで、kit/loop のファイルと 1 対 1 です。event〜order は hook だけが持ちます。
  - init はこれを読んで settings.json / hooks.json / AGENTS.md を書きます。CLI 側に配線を書き込まないので、増減は manifest だけで済みます。
  - 形式の詳細と hook の環境変数（`LOOPTRACK_LOOP_*`）は kit/README.ja.md「loop の置き方」にあります。
  - init は配列だけの形（`[…]`）も読みます。hook の `args` はコマンドの後ろに付ける引数（注入元など）です。
  - manifest の name が kit/loop に無いときや event が未知のときは、何も書かずに止まります。
- 置き方は §5-2 と同じ 3 方式です。
  - `link` は `kit/…` への相対 symlink をディレクトリ単位で張ります（`.claude/rules/looptrack-loop/` → `kit/loop/rules`・`.claude/skills/<名前>` → `kit/loop/skills/<名前>`）。
  - `copy` / `server` は同じ場所に実体を置いて `.claude/.looptrack-kit.json` にハッシュを控えます。
  - `verify/` と `manifest.json` は置きません（配布の一覧には載ります）。
  - 同じ場所に kit への symlink でないものがあれば、変えずに知らせます。
- core に hook のファイルはありません（`looptrack hook <名前>` を配線します）。skill `/issue` は `kit/core/skills/issue/SKILL.md` をそのまま書きます。CLI に本文は埋め込まず、プロジェクト固有の決まりは guide に置きます。server は `/dist` に `kit/core/…` があるときだけ置きます（詳細は kit/README.ja.md「core の置き方」）。
- loop の hook も `looptrack hook <名前>`（manifest の `runner`）で配線します。init は manifest の名前で loop の配線を見分けます（再実行で manifest にそろえ、`--remove-loop` で外します）。
- Codex では `CLAUDE_PROJECT_DIR="$(git rev-parse --show-toplevel …)"` を前に付けます。`codex.block: false` なら `LOOPTRACK_LOOP_NO_BLOCK=1` も付けます。hook 側はこれがあると Stop でブロックせず、注入だけにします。
- rules の注入（`session-start-rules`）は Claude Code と Copilot には重ねません。どちらも `<ルート>/.claude/rules/` の下の md を起動時に読むので、そこから読んだファイルの session の節を入れると同じ文が 2 回入るからです。Copilot CLI 1.0.109 では `copilot instruction list --json` が AGENTS.md と `.claude/rules/looptrack-loop/` の 5 本を指示として挙げました（2026-12-06 の実測）。frontmatter に `paths:` のあるファイル・kit に埋め込んだ rules・外を指す `LOOPTRACK_LOOP_RULES_DIR`・`--agent` の無い配線では入れます。Copilot では frontmatter に `applyTo:` のあるファイルにも入れます。本文として読まれないことがあるからです。Codex には従来どおり入れます。Codex は AGENTS.md を既定の 32,766 バイトで切るので、注入でしか届かない節があります。毎ターンの要点（`user-prompt-rules`）はどの AI にも入れます。判定は `loop.ReadByAgentItself` の 1 か所で、init の verify も同じ関数で数えます。

### `.claude/.looptrack-kit.json`（選択の記録）

```json
{"version": 1, "url": "https://example.com/looptrack", "project": "<slug>", "agent": ["claude-code"], "source": "link|copy|server",
 "core": {"bundle_sha256": "…", "files": {"kit/core/skills/issue/SKILL.md": "…"}},
 "loop": {"installed": true, "installed_at": "2026-09-18T03:00:00Z", "version": "…", "bundle_sha256": "…", "files": {…}}
       | {"installed": false, "declined_at": "…", "removed_at": "…"} | {"installed": false}}
```

- `files` は kit の層の全ファイルの SHA-256 です（verify・manifest を含みます。配布の一覧と同じ名前）。
- `bundle_sha256` はサーバの `bundleSHA256` と同じ計算です。「名前 ハッシュ」の行を名前順に並べた SHA-256 です。
- `files` は copy / server で「init が置いたときの内容」の判定にも使います（違えば手で変えたものです）。link でも選択の記録のために書きます。
- `.claude/scripts/.im-dist.json`（§5-2）はこの中に統合します（1 ファイルにします。旧ファイルがあれば読み替えて消します）。`scripts` が旧 `sha256` に当たり、`source` はそのままです（`installed` の通知は `.looptrack-kit.json` → 旧ファイルの順に読みます）。
- `installed --agent <種類>` の通知（`agent_installs`）に `core` と `loop` を含めます。**ハッシュの比較は core と loop を別々に行います**（loop を入れていないプロジェクトに loop の更新指示を出さないためです）。詳細は下の「導入済み通知の core / loop」にあります。
- `looptrack issue config` は「導入セット: core <版> / loop あり <版>（2026-09-18）」または「loop なし（未選択 | 辞退 2026-09-18）」を出します。
- `declined_at` があれば setup ツールは loop を再度は勧めません（`init --loop` で入れられる旨だけを出します）。

### init の挙動

| 指定 | 動き |
| -- | -- |
| `--loop` | core + loop を入れます。取得元（手元の Looptrack のリポジトリか `/dist` の一覧）に `kit/loop/manifest.json` が無ければ何も書かずに止まります。`declined_at` があっても入ります |
| `--no-loop` | core だけを入れ、`.looptrack-kit.json` に `declined_at` を書きます。loop が入っているときは「`--remove-loop` で外す」と案内して止まります |
| 指定なし・対話（stdin が tty） | loop が未選択（`installed` も `declined_at` も無い）で、取得元に kit/loop があるときだけ問います（`--dry-run` では問いません）。n（既定）なら `declined_at` を書きます。core を入れた後に次の問いを出し、y / n を待ちます（既定 n）。**問いの文面**: 「ループエンジニアリング一式（loop）を入れますか？ 入るもの: 出力規律・作業規律・確認モード（「確認して」で編集を止める）・引き継ぎ鮮度ガード・イテレーション規律（/iterate）・文脈の大きさの警告・背景プロセス検知（hook <N> 本・rules <M> 本・skill 2 本）。効果: 起票 → 着手 → 実装 → 検証 → クローズ → 次へ を AI が自走し、途中の逸脱（言葉だけの完了・確認中の編集・引き継ぎ漏れ）を hook が差し戻す。後から `looptrack issue init --loop` / `--remove-loop` で変えられる。[y/N]」 |
| 指定なし・非対話 | core だけを入れます。`declined_at` は書きません（次回の対話で問います）。「loop は入れていません（`--loop` で入る）」と出します |
| `--remove-loop` | loop の配線（settings.json / hooks.json のエントリ・AGENTS.md の loop 節）と symlink を外します。**利用者が手で変えたファイル（ハッシュ不一致）は消さず、名前を挙げて残します**。core と手で置いた hook は触りません。`.looptrack-kit.json` の `loop` は `installed: false` にします（`removed_at`・`declined_at` つき。以後は問いません）。`--project` は要りません |
| 再実行 | 入っている loop は指定なしでも更新します。manifest とハッシュを突き合わせ、差分のあるファイルだけを書きます。**copy / server で手で変えたファイル（`files` のハッシュと違うもの）は上書きせず、名前を挙げます**。kit から無くなったファイルは、手で変えていなければ消します。変更が無ければ「変更はありません」と出します（既存と同じ） |

マージ規則は §5-2 のとおりです（同じスクリプト名のコマンドがあれば足さない・matcher が同じグループへ足す・書式だけの差で書き直さない）。loop の hook は `manifest.json` の `order` の順に**既存の hook の後ろ**へ足します。各プロジェクトが手で置いた hook の順序を変えないためです。

### 導入済み通知の core / loop（§6 への追加・マイグレーション 0009）

| 項目 | 決定 |
| -- | -- |
| 送る側 | `install_kit()` が `.claude/.looptrack-kit.json` から `core: {bundle_sha256}`・`loop: {installed, declined（installed でなく declined_at がある。--remove-loop の後も true）, bundle_sha256, version}` を作ります。ファイルはそのディレクトリ → `CLAUDE_PROJECT_DIR` の順に探します。loop が入っていなければハッシュと版は空です。`.looptrack-kit.json` が無ければ送りません |
| 保存 | `agent_installs` に `core_bundle_sha256`・`loop_state`（installed / declined / none。空は送らない古い CLI）・`loop_bundle_sha256`・`loop_version` を持ちます（0009。0008 は担当者の追加が使っています）。検査ではハッシュが 16 進 64 文字で version が 64 文字までかを見て、外れると 400 です |
| 比較 | サーバの `latestDist` が配布の一覧から `kit/core/` と `kit/loop/` の一式の `bundleSHA256` を作ります（`.looptrack-kit.json` の bundle_sha256 と同じ計算）。**core**: 通知に core があって配布物に kit/core があり、両者が違えば `stale_kit: ["core"]` です。**loop**: `loop_state` が installed で配布物に kit/loop があり、両者が違えば `stale_kit: ["loop"]` です。未選択・辞退・古い CLI・kit/loop の無い配布物では loop を比べません |
| 状態の JSON | `installStateJSON` に `loop`（installed / declined / none。通知が無いときと古い CLI は none）・`loop_version`・`loop_bundle_sha256`・`latest_loop_bundle_sha256`・`core_bundle_sha256`・`latest_core_bundle_sha256`・`stale_kit` を足します。`GET /install` には `latest_core_bundle_sha256`・`latest_loop_bundle_sha256` を足します |
| 更新の指示 | 【配布スクリプトの更新】の古いものの一覧に「kit/core 一式」「kit/loop 一式」を並べます。更新は置き方（link / copy / server）に関わらず、setup ツールが返す取得 + init（`--url`・`--source server` 付き）の 1 つです（`git pull` は案内しません。`.looptrack-kit.json` の控えと skill `/issue` は init が書くためです） |
| 導入済みの文 | current の文の末尾に loop の状態（あり（版）・なし（辞退）・未選択（setup で利用者に問う））を足します（`looptrack issue installed` の表示にも出ます） |

### setup ツール（§6 への追加）

- 2 段で問います（§6「loop の問いの 2 段」）。
  - 1 回目は `steps` に `{who: human, title: "ループエンジニアリング一式（loop）を入れるかを利用者に問う（…）", text: <上の問いの文面（本数は配布物の kit/loop から数える）>}` だけを返します（`ask: "loop"`・コマンドなし）。
  - AI は**利用者に示して答えを得てから** setup を `loop`（yes / no）付きで呼び直します。AI が勝手に決めてはいけません（MCP の instructions にも 1 行あります）。
  - 2 回目は答えに合うコマンド（`… init --loop` / `--no-loop` の一方）を 1 つだけ返します。
- 出す条件は次の 3 つがそろうときです。導入状態の `loop` が `none`（未選択・通知が無い・古い CLI）・配布物に `kit/loop/manifest.json` がある・AI が Claude Code / Codex / Copilot。
  - `declined` では問いを出さず、「辞退済みのため勧めない（`… --loop` で入る）」の 1 行だけを出します。
  - `installed` では何も出しません。
- 位置（答えを付けた 2 回目）:
  - missing・stale では最初に置き、取得 + init の手順をこの手順に置き換えます。取得 + init に答えの `--loop` / `--no-loop` を付けた 1 つで、旗の無い取得 + init は出しません。
    AI は先に問い、答えのコマンドを 1 回実行するだけで導入を終えられます（承認 1 回）。問いが取得と init の後にあると、答えを先に得ていても core の init と `init --loop` の 2 回になっていました。
  - no_hook では login の後（承認の前）に置きます。
  - current では最初に置きます。
- コマンド（取得の無い位置）は置き場の looptrack の絶対パス（`"$HOME/.local/bin/looptrack"`・Windows は `& (Join-Path $env:LOCALAPPDATA 'Programs\looptrack\looptrack.exe')`。OS が分からなければ両方）で `issue init --project <slug> --agent <種類> --url <URL> --source server --dist '<券 URL>'` です（トークン未登録でも券で取れます）。辞退済みの案内（`--loop` で入る）も同じ形です。サーバ版の利用者の端末に PATH の looptrack は無い前提なので、setup の結果（本文・構造化データ）と注記には、パスの付かない `looptrack <サブコマンド>` と `--url` の無い init を出しません（配布ディレクトリにその OS 向けが無く、利用者が別の方法で PATH に置く手順だけは例外です）。
- prompt `loop`（§6）の本文は loop の有無で変えます。
  - loop が入っているときは `/iterate` の手順です（next → 実装 → ゲート（`gates.sh`）→ 問題の起票 → close → next。`loopIteratePromptText`）。
  - 入っていないときは最小ループです（next → 作業 → comment → 検証 → close → next。`loopPromptText`）。
  - 判定には prompt を求めた AI（clientInfo）の `agent_installs.loop_state` を使います。AI を判定できなければ、どれかの AI の導入に loop があれば installed とみなします。
  - プロジェクトが決まらないときや見えないときは最小ループです。0・0'（guide と人の判断待ち）は両方に同じ文を置きます。
  - 正本として扱う導入（`self_repo` が立ち、loop が未選択か辞退。§6 の「自分自身」の `selfRepoLoop`）では、Claude Code に `/iterate` の手順（`loopIteratePromptText`）を返します。正本の `.claude/` は skill `/iterate` と loop の rules を kit/loop に手で配線してあるからです。Codex・Copilot は `AGENTS.md` が無いので最小ループのままです（判定は `guide.SelfRepoSkill` の 1 か所で、guide の回し方と共有します）。AI を判定できないときは正本として扱いません。

### 取り消せないコマンドの判定（`pre-tool-git-guard`）

git ガードはプロジェクト別ルール `irreversible`（§9-1）の型も見ます。新しい hook は足していません。

- 写し: `looptrack issue summary` が応答の `irreversible_commands` を `internal/client/hookstate` で手元に写します。置き場は looptrack の状態の置き場（資格情報と同じディレクトリ）の `project-rules/<鍵>.json` です。鍵は API の URL とプロジェクトの組から作るので、作業ツリーをまたいでも同じ写しを読みます。会話のセッションが分からない summary（人が手で打ったもの）では書きません。
- 読み方: hook は写しだけを読み、サーバに問い合わせません。ルールを変えても次に summary を取る（SessionStart など）までは古い写しで判定します。サーバに届かないときは前の写しで判定し、写しも無ければ通します。
- 知らせ: 写しが無いまま SessionStart の要約を取れなかったときは、要約の代わりに「何も止めない」の 1 行を出します（`irreversibleUnknown`）。出すのはこの作業場所に loop の kit が入っていて、API の URL・プロジェクト・トークンの設定があるときだけです（ローカルモードのサーバはトークンなしで数えます）。
- 当て方: git ガードと同じ読み方（`commandReadings`）で単純コマンドの語に分け、語を空白 1 つでつないだ文字列に錨なしで当てます。位置は登録者が `^` で決めます。先頭の変数の指定・複合コマンドの語・`exec`・`source` を落とした形と、先頭の `./` を落とした形も候補です（`irreversibleTargets`）。引用符の無い `bash -c <語>` の後ろと `bash <スクリプト>` の後ろも当てます。シェルの長い選択肢（`--norc` など）は飛ばし、後ろの語の先頭の `./` も落とします。`.`（ドット）での読み込みは候補にしません。
- 順序: 先に git の判定を確定させます。読み方と単純コマンドを前から見て、git の `deny` に当たればそこで止めます。先に `ask` に当たったときはそれを控えに持ち、残りの単純コマンドから git の `deny` を探します。見つかれば `deny` で止めて理由も `deny` の文面にするので、`git add -A && git reset --hard` は `deny` です。
  `deny` を探す間に持ち時間 2.5 秒を越えたら探すのをやめ、判定の開始から 3.2 秒たっても終わらなければ控えの `ask` を返します。`ask` の後ろを見ている間に打ち切りの 4 秒を越えて `ask` が消えることはありません。最初の `ask` を見つけるまでの読み方そのものが重い入力は、打ち切りで何も出さずに通ります。基点と同じです。どれにも当たらない 10 MB のコマンドは、基点も今回も約 4.1 秒で何も出さずに通りました（実測）。
  次に型を当てます。型の `deny` に当たれば git の `ask` より先に止めます。型の `deny` が無ければ git の `ask`・型の `ask` の順に返します。
  型は同じ単純コマンドに 1 回だけ当てます。型の判定は持ち時間 2.5 秒を越えると残りを見ずに、それまでの結果で返します。git の打ち切りと同じく届かなかった型では止めません。
- 例外: `LOOPTRACK_LOOP_IRREVERSIBLE_ALLOW` の語がコマンドに含まれれば型の判定を外します。`LOOPTRACK_LOOP_GIT_GUARD_ALLOW` が外すのは git の判定だけです。
- 効く AI: Codex は git ガードを配線していないので効きません。Copilot は配線していますが、型の判定は実物で確かめていません。

### 変更範囲の確認（`pre-tool-scope-guard`）

着手中のイシューの本文に「## 変更範囲」節があると、範囲の外のファイルの編集を `ask` で利用者に確認します。新しい hook は足していません。

- 書式: 節の中の「触る:」と「触らない:」の行に、作業ツリーの最上位からのパスを並べます。英語の別名は見出しの `## Change scope` と行の `touch:`・`do not touch:` です。区切りは「,」と「、」で、語を囲むバッククォートは外します。コロンは全角も読み、行頭の箇条の印は任意です。コードブロックの中の行は読みません。「なし」と `none` は空の指定として読みます。空白か全角の括弧を含む語は行の後ろの注記とみなし、型にせずに読めなかった語として next の `problems` に出します。型に続けて書いた「（相談）」もこれに当たります。空白の無い半角の括弧はパスとして読みます（`app/(admin)/**`）。`**` は段まるごとのときだけ使えます。ほかの文字と混ざる語（`**(相談)`・`a**`）は誤りとして `problems` に出し、型にしません。読める語が 1 つも無い節は、節が無いのと同じに扱います。読み手は `domain.ChangeScopeOf` の 1 か所です。
  ```
  ## 変更範囲
  - 触る: `internal/domain/**`, internal/service/date*.go
  - 触らない: internal/store/migrations/**
  ```
- 照合: 段が字面のまま同じなら当たります。型の段が最後まで字面のまま同じなら、ワイルドカードの無い語と同じく配下にも当たります。だから `app/[id]` は `app/[id]/page.tsx` にも当たります。`[…]` は文字の集合でもあるので、`app/[id]` は `app/i` にも当たります。その配下には当たりません。`**` は 0 段以上に当たります。`*`・`?`・`[…]` は 1 段の中だけに当たります。ワイルドカードの無い語と `/` で終わる語は、そのパスと配下に段の単位で当たります。語の先頭の `./` と `/` は外し、`..` を含む語は誤りとして使いません。基準はファイルが入っている作業ツリーの最上位で、ルートの下に置いた別の作業ツリーでもその作業ツリーから数えます。darwin と windows では英字の大小を区別しません（`domain.MatchScope`）。
- 届け方: next の応答と summary の `in_progress[]` に `change_scope` が載ります。summary が `change_scope` を付けるのは要求のセッションが着手中の項目（`own_session`）だけです。REST の summary と MCP の `project_summary` は同じ処理（`markInProgress`）を通ります。CLI の summary は会話のセッションが分かるときだけ、その範囲を `internal/client/hookstate` で手元に写します。置き場は `session-scope/<鍵>/<セッション>.json` です。CLI の next・status・close・push と、MCP の next・set_status・update_issue の後には「変わった」印（`session-scope/<鍵>/changed`）を打ちます。印はプロジェクト単位でセッションを問いません。
- 判定の流れ: 見るのは Edit・Write の種類のツール（NotebookEdit・MultiEdit を含む）だけです。
  1. 確認から外すファイルなら通します。外すのは引き継ぎのファイル（`handoffTargets`・`handoffFile`）・記憶の置き場（`memoriesDir` の下）・looptrack の状態の置き場です。状態の置き場は完了のマーカー・差し戻しの記録・タスクモードの記録・文脈の警告の状態・`.looptrack-freshness`・本文の作業コピー（`cli.WorkDir`）と、明示した `LOOPTRACK_LOOP_STATE_DIR` の下です。それ以外の `.claude/` と `.codex/` の下は確認します（`changeScopeExempt` の 1 か所）。
  2. 写しが無いか印より古いか、書いてから 10 分（`hookstate.ScopeMaxAge`）を過ぎていれば summary を取り直します（打ち切りは 2.5 秒）。失敗したら時刻を残し、60 秒は取り直さずに古い写しで判定します。写しも無くサーバにも届かなければ何も出さずに通します。
  3. 判定の対象を決めます。ファイルが入っている作業ツリーのブランチ名（`.git` の HEAD）に着手中のイシューの ID があれば、そのイシューだけを対象にします。ID は大小を問わず前が英数字でなく後ろが数字でない位置だけを読みます（`scopeCandidates`）。ブランチ名に着手中の ID が無ければ着手中の全件が対象です。
  4. 着手中が 0 件か、対象に節の無いイシューが 1 件でもあれば通します。
  5. 対象のどれか 1 件の「触らない」に当たれば `ask` にします。別のイシューの「触る」に当たっていても変わりません。
  6. 対象のどれかの「触る」に当たるか、「触る」が空のイシューがあれば通します。どれにも当たらなければ `ask` にして理由に対象の ID と範囲を書きます。
- 範囲を直した後: 本文を `looptrack issue push` か MCP の update_issue で反映すると印が打たれ、次の編集から新しい範囲で判定します。Web の画面や別の端末で本文や状態を変えたときは、写しの期限の 10 分が過ぎるまで古い範囲で判定します。
- 待ち時間: 印はこの端末の looptrack の置き場（資格情報と同じディレクトリ）に、プロジェクトごとに 1 つ置きます。この端末で next・status などを実行すると、節の無いプロジェクトでも次の編集の前に summary を 1 回呼びます。ほかの利用者やほかの端末の操作では印は打たれません。写しの期限があるので、節の無いプロジェクトでも 10 分に 1 回は次の編集の前に summary を呼びます。着手中のイシューが無いセッションでも同じです。呼ばないのは API の URL かプロジェクトの設定が無いとき・hook の入力にセッション ID が無いとき・プロジェクトの外か確認から外すファイルの編集です。サーバが落ちている間は 60 秒ごとに 1 回の編集が最大 2.5 秒待ちます。
- next の知らせ: 返すイシューに節が無く、自分のほかの着手中のイシューに節があれば、着手中の間はほかの範囲も確認されないことを `change_scope_notice` と `text` に出します。対象は同じ会話の着手だけです。判定は summary の `own_session` と同じ `service.StartRelation` を通ります。MCP で合鍵なしに next すると、接続 ID のセッションは CLI の着手と比べられません。そのため hook の側でほかの範囲が効かなくなっていても知らせは出ません。
- サブエージェント: hook の入力の session_id が親と同じなので、親の着手中のイシューが対象に並びます。根拠は fixture（`internal/hookio/testdata/claude-code/PostToolUse/subagent-write.json`）です。worktree の担当がブランチのイシューの作業中に親の別のイシューの承認待ちで止まったことが、利用先のプロジェクトで実際にありました。そのため手順 3 でブランチ名から対象を絞ります。
- 効く AI: Codex と Copilot は `pre-tool-scope-guard` を配線していないので効きません。

### Codex

hook は `kit/loop/manifest.json` の `codex` に従って `.codex/hooks.json` へ同じイベントで配線します。**Stop でブロックできるかは実物で確かめていません**。確認できるまで Stop 系（引き継ぎ鮮度・runaway）は `codex.block: false` で「注入のみ」にします。manifest で切り替える設定です。
rules は `AGENTS.md` に `<!-- looptrack:loop:begin -->` 〜 `<!-- looptrack:loop:end -->` の節として追記します。skills は AGENTS.md の同じ節に短い手順として入れます。Codex に skill はありません。
何を入れるかは manifest の rules / skill の `codex.agents_md` に従います。

- `sections`: Codex 向けの `looptrack:inject session` の節と全文の置き場への 1 行
- `description`: skill の description の 1 行と手順のパス
- null: 入れない

状態ファイル（`task-mode.d` 等）の置き場は `.codex/` 配下です。

### GitHub Copilot

hook は `kit/loop/manifest.json` の `copilot` に従って `.github/hooks/looptrack.json` へ配線します。`LOOPTRACK_LOOP_AGENT=copilot` を前置します。`block: false` は `LOOPTRACK_LOOP_NO_BLOCK=1` にします。

- rules / skill は Codex と同じく `AGENTS.md` の loop 節に入れます。Codex と両方のときは `codex` の列で作ります。印は `looptrack:inject session codex copilot` です。
- PreToolUse の 2 本・`stop-tool-markup-guard.sh`・`stop-runaway-background-process.sh` は null です（理由は kit/README.ja.md「Copilot での対応」）。
- hook の出力は `LOOPTRACK_LOOP_AGENT=copilot` のとき CLI（トップレベル）と VS Code（`hookSpecificOutput`）の両方の形に置きます。
- ツール名は matcher でなく hook の中で見ます。VS Code は matcher を無視し、CLI の MCP は `<サーバ>-<ツール>` の形だからです。
- 状態ファイルは `<ルート>/.claude/` に置きます（Copilot の判定に使える環境変数が無いためです）。
- 実物では未確認です。

### サーバ側

- `guide` の共通規則（`internal/guide/common.md`）の冒頭に「メリットの文面」（下）を入れます。
- 見出しの直後には「次に読むもの」を AI ごとの行の表（AI・loop の有無・回し方）で置きます。
  - 行は呼び出した利用者のそのプロジェクトへの導入済み通知（`agent_installs`）の AI ごとに 1 行です（`agent` の名前順）。
  - loop が installed なら Claude Code には skill `/iterate` の手順と `.claude/rules/looptrack-loop/` を案内します。
  - Codex には `AGENTS.md` の loop 節（`<!-- looptrack:loop:begin -->`）の iterate の手順を案内します。
  - それ以外（未選択・辞退・古い CLI）は最小ループ（下の「作業の進め方」）です。
  - loop の列は「あり（版）」「なし（辞退）」「なし（未選択）」「問わない（looptrack 自身・kit の正本。.claude/ に手で配線）」のどれかです。
  - 最後のものは正本として扱う導入（`self_repo` が立ち、loop が未選択か辞退。§6 の「自分自身」の `selfRepoLoop`）の行です。setup が loop を問わないのと同じ扱いで、「未選択」「辞退」とは書きません。回し方は Claude Code だけ skill `/iterate` の手順（正本の `.claude/` に手で配線してある）、Codex・Copilot は最小ループです（`AGENTS.md` が無いため）。
  - 導入の無い AI の行は出さず、表の下に「表に無い AI は未導入（setup ツールで導入する）。導入するまでは最小ループ」の 1 段落を置きます。
  - 導入済み通知が 1 件も無ければ「次に読むもの」自体を出しません。
- guide は CLI・REST・MCP で同じ Markdown を返すので、呼んだ AI では出し分けません。**読む AI が自分の行に従います**。「どれかの AI に loop があれば loop あり」にすると、loop の無い Codex にも `/iterate` を案内してしまうためです。prompt `loop` は prompt を求めた AI の導入状態で出し分けます（上の setup ツールの節）。

### メリットの文面（README・AI-GUIDE §1・guide の冒頭に置く）

> **Looptrack は、AI コーディングエージェントの外部記憶となり、ループエンジニアリングを実現するイシュー管理ツールです。** コンテキストに収まらない作業計画・判断・経緯はイシューに残し、次のセッションはそこから再開します。ここのイシューは、プロジェクト本来の課題一覧とは別に、AI が分解した作業単位です。**このシステムを導入すると、ループエンジニアリングの基盤が整います。** イシューを中心に「起票 → 着手（next）→ 作業 → 検証 → クローズ → 次へ」を AI が回します。規則（採番・append-only・クローズ済み不変・プロジェクト別ルール）はサーバが強制し、各段階のトークン消費は記録されて分析レポートにできます。
>
> - **core だけ（最小ループ）**: セッションの冒頭に 3 層の要約（いまの周・人の判断待ち・外からの反応）が注入されます。`next` で着手し、参照したイシューを更新せずに終えようとするとやり直しを求められます。消費は段階別に貯まります。
> - **loop を足すと**: 「確認して」と頼まれたときは編集が止まり、ツール呼び出しの書式ミスにはやり直しが求められます。作業が終わるたびに引き継ぎ記憶の更新が求められ、文脈の大きさと放置された背景プロセスも見張られます。別のリポジトリ・プロジェクトへの変更は利用者に確認されます。逸脱の検知は hook に任せ、人は判断に集中できます。loop を入れるかどうかは利用者が決めます（AI が勝手に入れてはいけません）。

## 9. 運用ルール

### 9-1. プロジェクト別ルール（`projects.rules`、サーバで検証）

| ルール | 対象 | 内容 |
| -- | -- | -- |
| `forbid_status` | 例（`deploy/rules/example.json`） | 指定の状態（例 `In Review`・`Backlog`）への遷移・起票を拒否 |
| `require_comment_before` | 例 | Done / In Progress へ進めるとき、既存コメント 0 件かつ同時コメント無しなら拒否 |
| `done_requires_keyword` | 例 | Done には既存または同時コメントに指定の語（例「動作確認」）を含むこと |
| `forbid_checkbox_pattern` | 例 | 受け入れ条件のチェックボックス行に反映・マージ依頼（ENV × ACTION × ASK − EXEMPT）を書かせない |
| `usage` | 任意 | `{"require_on_close": true}` で、AI からの操作で Done / Canceled（`statuses` で変更可）にするとき、その会話のトークン情報がイシューに 1 件以上あることを求める（§9-5。理由付きで上書き可）。無い・`false` なら警告だけ（既定）。`case_pattern`（正規表現）はトークンレポートの案件別の規則（§9-5「案件ラベル別」）で、判定には使わない。例は `CASE-\d+`。`send_prompts: true`で指示文の作業名を送れるようにする（§9-5「指示文」。既定 false。Web のプロジェクト管理画面でも切り替えられる）。`budget` はイシュー 1 件あたりのトークンの上限（入力換算）で、キーは型（`requirement`・`design`・`task`・`bug`・`test`・`epic`）か `default`。`weights` は換算の重み（`input`・`output`・`cache_create`・`cache_read`）。上限を超えたイシューの応答に知らせを載せるだけで、拒否はしない（§9-5「入力換算と上限」） |
| `verify` | 任意（§9-3-4） | `{"require_on_close": true}` で、「## 検証コマンド」節を持つイシューを Done（`statuses` で変更可。既定は Done だけ）にするとき、**現在の本文**に対する直近の `verify` の記録が全件成功であることを求める（記録なし・本文が変わった・失敗の 3 通りの文言で `looptrack issue verify <ID>` を案内。理由付きで上書き可）。節の無いイシューには効かない。AI の操作に限らず全ての経路に効く。`require_evidence`（既定は入。ルールを何も設定していないプロジェクトにも効く）は `require_on_close` と独立に、検証コマンドを 1 つ以上持つイシューを Done にするとき、現在の本文に対する直近の記録に添付（エビデンス）があることを求める（§9-3-4「エビデンスの網」。理由付きで上書き可）。`false` にすると拒否の代わりに注意だけを返す。`require_red_first`（既定 false）は、型が `red_first_types`（省略時は `["bug","test"]`。存在しない型は拒否）のイシューを `statuses` の状態にするとき、現在の節のコマンドのうち 1 行以上について、着手時の赤（`issue_events` kind `verify_red`）が成功した `verify` の記録より前にあることを求める（§9-3-4「着手時の赤」。理由付きで上書き可）。`repeat_fail_threshold`（既定 3・上限 200。ルールを何も設定していないプロジェクトにも効く。1 未満・200 を超える値・整数でない値は拒否）は、同じコマンドが通常の `verify` の記録で続けて失敗した回数がこの値以上になったとき、verify の応答に知らせ（`repeat_notice`）を付けるしきい値（§9-3-4「同じ失敗の繰り返し」。拒否はしない） |
| `acceptance` | 任意 | `{"require_on_close": true}` で、「## 受け入れ条件」節を持つイシューを Done（`statuses` で変更可。既定は Done だけ。Canceled は既定で対象外）にするとき、節に**中身のある行が 1 行以上**あることを求める（起票の雛形のまま・空のチェックボックス・「（未記入）」だけなら拒否。`looptrack issue edit <ID>` を案内。理由付きで上書き可）。節の無いイシューには効かない。AI の操作に限らず全ての経路に効く。有効なプロジェクトでは、**着手（In Progress 以外から In Progress への遷移。`next` を含む）の時点で節が雛形のままなら、止めずに注意を応答に載せる**（`service` の `setStatus` で判定。REST の `messages` と `acceptance_notice`・`next` の `text` と `acceptance_notice`・MCP の本文・Web の状態の変更フォームの下。close の直前に初めて気づいて実装の後追いで条件を書くのを防ぐ。拒否しないのは、調査・記録のように条件を先に書きにくいイシューで上書きの常用を招かないため） |
| `comment` | 任意（既定は入） | `reject_secret`（既定 `true`。ルールを何も設定していないプロジェクトにも効く）は、セッション要約でないコメント（`POST /issues/{id}/comments`・MCP `add_comment`・CLI `issue comment`・Web のコメントのフォーム・状態の変更と同時の `comment`（`next` を含む））の本文が秘密の検査（`domain.FindSecret`。verify の出力のマスク・添付の検査と同じ規則）に当たるときの扱い。`true` なら 422（`comment_secret`。行番号と規則の語だけを示し値は出さない。値を `***` に置き換えて送り直す案内）で、コメントも状態の変更も残さない（`next` は候補を見送らずにこの理由で返し、何も着手しない）。`false` なら保存して、応答に注記（行番号と規則の語。REST の `secret_notice`・状態の変更は `messages` の行も・`next` は `text` の行も・MCP の本文の行・CLI の出力・Web のフォームの下）を付ける。判定は `internal/service` の `prepareComment`（要約の検査と同じ関数）の 1 か所。**セッション要約はこのルールに関わらず拒む**（要約は AI が書くもので値を要しない・§9-7）。上書きはできない。既定を入にしたのは、コメントが追記専用で消せず（`comments` は SELECT・INSERT のみ）、入った値は失効させるしか無いため。散文にも当たる（`bearer[ \t]+\S+`・`token:` の形）ので、誤検知が多いプロジェクトは切にして注記だけにできる |
| `session` | 任意（§9-7） | `{"digest_required": true}` で、セッション要約を必須にする。**サーバは状態の変更を拒まない**。値は `summary` の応答の `session_digest_required`（既定 `false`）で kit/loop の Stop hook `stop-handoff-freshness` に届き、hook が引き継ぎの backend（`LOOPTRACK_LOOP_HANDOFF_BACKEND`）に関わらず、backend `issue` と同じ判定（このセッションが着手中のイシューに、作業の完了より新しい自分の要約があるか）も行う。backend の判定と両方が通ったときだけ通す（§9-7「引き継ぎの鮮度ガード」）。`false`・未設定なら backend の判定だけ。`guide` の「このプロジェクトのルール」には文で出す（`false` は設定の JSON のまま）。`{"transcripts": true}` で、利用者が会話記録をこのプロジェクトから送れるようにする（§9-8。既定 `false`。切なら登録を 422 `transcript_rule_off` で拒む。hook の自動送信には、利用者の `LOOPTRACK_SESSION_TRANSCRIPTS=1` も要る） |
| `irreversible` | 任意（既定は空） | 取り消せない操作のコマンドの型の並び。要素は `pattern`（必須。Go の正規表現）・`decision`（`deny` か `ask`。省略すると `deny`）・`message`（任意。止めた理由に添える文面）で、未知の欄は拒否する。上限は 50 件で、`pattern` と `message` は 1 件 500 文字まで。空の `pattern`・不正な正規表現・空の文字列に一致する `pattern`（すべてのコマンドを止めるため）・`deny` / `ask` 以外の `decision` は `rules set` が拒否する（`checkIrreversible`）。**サーバは何も拒まない**。値は `summary` の応答の `irreversible_commands` で kit/loop の PreToolUse hook `pre-tool-git-guard` に届き、hook が AI の Bash のコマンドを `deny` か `ask` にする（§8「取り消せないコマンドの判定」）。既定を `deny` にしたのは、bypass permissions では `ask` が確認されずに通るため。既定を決めるのは `domain.IrreversibleDecisionOf` の 1 か所 |
| `decision` | 任意（§9-12） | `{"requests": true}` で、AI のセッションが判断の依頼を出せるようにする（既定 `false`）。切のプロジェクトでは出す経路（REST の `POST /projects/{slug}/decisions`・MCP の `decision_ask`・CLI の `decision ask`）を 422 `decision_requests_off` で拒み、届け（REST の `decisions/deliver` と MCP の応答への添え書き）と読むだけの `decisions/pending` は空を返す。一覧・1 件・取り下げと、受信箱での回答は切でも使える |
| `stages` | 任意（§9-10） | `{"view": true}` で、工程の段階を読めるようにする（既定 `false`）。切のプロジェクトでは段階を読む経路（REST・MCP の `issue_stages`・CLI の `issue stages`）を 422 `stages_off` で拒み、ダッシュボードに「工程の進み」の区画を出さない。ほかの経路の応答とほかの区画は変わらない。段階は読む時点で記録から導くもので、このルールは何も書き込まない |
| `vcs` | 任意（§9-11） | `{"facts": true}` で、手元の gh と git で読んだ PR・CI・マージの事実を送れて読めるようにする（既定 `false`）。切のプロジェクトでは送る経路（REST の `POST /projects/{slug}/vcs/facts`）と読む経路（REST・MCP の `issue_vcs`・CLI の `vcs show`）を 422 `vcs_off` で拒み、hook は取り込みの子を起こさない。工程の段階の CI・PR・マージの段は、切なら `available: false` で出る（§9-10） |
| `gates` | 任意（§9-13） | `{"enforce": true}` で、Done に工程の型ごとの段の証跡を求める（既定 `false`）。`require` は工程の型ごとに求める段の並びで、書かなかった型は `domain.DefaultGateStages`。人の承認の段（`solution`・`design`・`plan`）は型ごとに 1 つまで、`bug` と `docs` には置けない。`ci`・`pr`・`merge` は `vcs.facts` が入のときだけ、`execute` は求められない。承認の段を求める型があれば `decision.requests` も入でなければ拒む（`checkGates`）。欠けていれば 422 `gate_stages_required`（理由付きで上書き可） |
| 共通 | 全体 | 採番アトミック、列挙値、コメント append-only、クローズ済みの本文・項目は編集不可 |

実装の取り決め:

| 項目 | 内容 |
| -- | -- |
| 置き場所 | 判定は `internal/domain/rules.go`（DB に依存しない純粋関数）、呼び出しは `internal/service`（REST・MCP・Web 共通）。**コードにプロジェクト固有の分岐を入れない**。各プロジェクトの設定は `deploy/rules/<slug>.json`（hook の文言をそのまま移した） |
| 設定 | `looptrack project rules set <slug> <file\|->` / `show` / `clear`。保存前に検査し、**未知のキー・存在しない状態や型・不正な正規表現は拒否**（綴り間違いでルールが黙って無効になるのを防ぐ）。取り込み（import）はルールを変えない。DB 上の設定が壊れていたら変更を 500 で失敗させる（黙って素通りさせない） |
| 新しいプロジェクトのルール | 2.0.0 から、作る時点で `{"decision":{"requests":true},"stages":{"view":true},"gates":{"enforce":true}}` を書き込みます（`service.NewProjectRules`）。作る経路（CLI の `project create`・MCP の `create_project`・管理画面・setup とデスクトップ版の最初のプロジェクト）はどれも `service.CreateProjectNoMember` を通るので、既定はそこ 1 か所に置きます。ゲートの承認の段は判断の依頼への回答で通るので、`gates.enforce` と `decision.requests` はそろえて入れます。`vcs.facts` と `session.transcripts` は手元から送るものがあり、送るかは導入先が決めるので入れません。既にあるプロジェクトのルールには何も足さず、マイグレーションもありません。取り込み（`transfer`）で作るプロジェクトは書き込みません。外すときは `rules set` で書き直すか `rules clear` です |
| 適用箇所 | 起票（状態・本文）、状態変更（状態・同時コメント）、コメント（本文）、全文更新（本文）。項目の部分更新は状態を変えないため対象外。`comment.reject_secret` はコメント（本文）と状態変更の同時コメントだけ（起票・全文更新の本文には当てない） |
| 判定順 | hook と同じ: `forbid_status` → `done_requires_keyword` → `require_comment_before`。最初の 1 件で拒否。その後に `acceptance` → `verify` → `verify.require_red_first` → `usage`（いずれも `internal/service` の `checkStatus` で判定し、状態変更のときだけ。`acceptance` は本文だけを見るので DB を引く 2 つより先。§9-3-4） |
| コメントの数え方 | 件数は `### 日時` のコメントだけ（前置きは数えない。hook と同じ）。空のコメントも 1 件。キーワードは前置き・既存コメント・同時コメントから探す |
| チェックボックス | 区間はチェックボックスの出現位置から次の改行または次のチェックボックスまで（hook と同じ。`--body` が 1 行で渡る場合に対応）。**変更前の本文に既にある区間は対象外**（過去の記述を理由に無関係な編集を止めない）。hook の実装と 15 例で判定が一致することをテストで確認 |
| メッセージ | ルールごとの `message`（起票時は `create_message`）で上書き。`{id}` `{status}` `{keyword}` `{hit}`（`usage` は `{command}`、`verify` は `{command}` `{state}` `{failed}`、`acceptance` は `{command}`）を置き換える。起票時の `{id}` は「新しいイシュー」 |
| 上書き | `usage`（`usage_required_on_close`）・`verify`（`verify_required_on_close`・`verify_red_first_required`）・`acceptance`（`acceptance_required_on_close`）が上書き可能。API は `override_reason`、CLI は `--override "理由"`（new / status / close）。通した場合は `issue_events` に `rule_override`（rule・reason・セッション）を上書きした規則ごとに残す。違反が無ければ理由は無視して記録しない |
| 応答 | 422・`code: rule_violation`・`rule`・`overridable`。CLI は `エラー: <メッセージ>`・exit 1 |

#### ゼロバグゲート（撤去済み・2026-09-20）

プロジェクト別ルール `zero_bug_gate` は未解決の bug が残っている間 bug / test 以外のイシューを In Progress にできなくするものでした。
このルールと切り替えの経路（Web の `/looptrack/admin/projects`・REST の `/projects/{slug}/zero-bug-gate`・MCP の `set_zero_bug_gate`・
CLI の `looptrack issue zero-bug-gate`）は、**2026-09-20 に製品から撤去しました**（利用者の決定）。

撤去の理由: 並行作業では「見つけたその場で起票する」規律のために bug が増え続けます。
そのため真面目に働くセッションが多いほどゲートが閉じたままになります。実際に bug ではない作業（翻訳・文書の整備）に着手できなくなりました。
残る道は `--override` を常用するか設定を切るかの二択でした。
ゲートが守ろうとしたのは「問題を抱えたまま次へ進まない」ことです。これはイテレーション規律（kit の loop）とレビューで守るほうが実態に合います。
イテレーション規律の「1 イテレーション = 1 実装イシュー」「発見 = 起票」は撤去後も残ります。サーバが強制しなくなっただけです。

`projects.rules` に残ったキーの扱い: `domain.ParseRules` は未知のキーを拒否します（`DisallowUnknownFields`）。
キーを解釈する側を消すだけでは、設定が残っているプロジェクトでイシューの読み書きが全経路で失敗します。撤去では次の 2 つを両方行いました。

| | 内容 |
| -- | -- |
| (A) 読み飛ばし | `Rules` に `zero_bug_gate` を**解釈しない無視用のフィールド**として残す。DB にキーが残っていても読み書きは失敗せず、判定にも使われない |
| (B) 配布物からの除去 | `deploy/rules/*.json` から `zero_bug_gate` のキーを消す。`looptrack project rules set` はルール全体を置き換えるので、ファイルを直さないと無効化した DB にキーが戻る |

マイグレーションは要りません。`projects.rules` は汎用の JSON 列で、専用の列やテーブルは無いからです。
`setting_changes` に残る `zero_bug_gate:<slug>` の行は追記専用なのでそのまま残ります。読めなくなることもありません。

### 9-2. 担当者（assignee）

1 つのプロジェクトを複数の利用者やセッションが使っても、同じイシューを別々に進めないようにします。
「誰が着手中か」を `issue_events` から推し量るのはやめました。イシューに**担当者を 1 人**持たせてサーバが規則を強制します。
REST・MCP・画面は同じ `internal/service` を通り、判定は `service.assignee.go` にあります。

#### 保存と表示

| 項目 | 決定 | 理由 |
| -- | -- | -- |
| 保存 | `issues.assignee_user_id`（NULL = 未設定・`users.id` への FK。マイグレーション **0008**）。front_keys・`issue_extra` には入れない | 利用者の改名・権限の判定を ID で引ける。**サーバだけの項目**にして、取り込み・往復一致（681 件のバイト一致）とファイルモードを変えない |
| 表示（frontmatter） | `show` / `edit` / `get_issue` / `next` の全文 / 409 の `current` / `looptrack export` では、担当があるときだけ `status` の次の行に `assignee: <login>` を差し込む。未設定なら行を出さない | 取り込んだままのイシューの出力（ゴールデンテスト）を変えない |
| 本文での編集 | `edit` → `push`（PATCH の markdown）の `assignee:` 行は保存しない。値が現在と違えば 422 `immutable_field`（「assignee は本文では変えられません。assign を使ってください」）。行を消しただけなら無視 | 担当の変更を規則（下の R3）の外で通さない。`id`・`created`・`status` と同じ扱い |
| 一覧の JSON | `list` / `ready` / `summary` / MCP の項目に `assignee`（login）と `assignee_inactive`（下の印）。**どちらも未設定なら出さない**（omitempty） | ファイルモードの `--json` と同じキーのまま（担当の無い旧データの比較テストが変わらない） |
| CLI の表 | 表に担当が 1 件でもあれば `TITLE` の前に `ASSIGNEE` 列を足す（`%-12s`）。印は `login(!)`、表の下に「(!) は…」の注記 | 担当の無い表（ファイルモード・旧データ）は今の出力のまま |
| 版 | 担当の変更も `version` を 1 進め、`updated` を更新する | 作業コピー（edit）と画面の再描画が変更に気づける |

#### 担当にできる利用者・権限を外された担当の印

| 項目 | 決定 |
| -- | -- |
| 指定の形 | `me`（操作した本人）・login・`-`（解除）。空文字・省略は「変えない」（MCP の既定値の空文字で消さないため） |
| 担当にできる人 | **そのプロジェクトで変更できる参加者**: 無効化されていない利用者で、`project_members` の行があり、その役割が editor / admin（利用者の役割が admin でも viewer の参加は除く。管理者も参加の役割で動くため）。違えば 400 `invalid_argument`「担当にできるのはプロジェクト <slug> の参加者（editor 以上）です: <login>（担当にできる人: a, b）」。viewer は作業できないので外す |
| `me` | 操作した本人は常に指定できる（変更の権限を通った時点で作業できる。変更の権限を通るのは editor 以上の参加者だけ） |
| 印（`assignee_inactive`） | 担当が今そのプロジェクトで変更できないとき true: 無効化・参加の解除・viewer への変更（利用者の役割が admin でも同じ）。一覧・ボード・課題管理表に印を出す。**自動では外さない**（要件 6）。参加の解除・viewer への変更は、管理者が変更と同時に代わりの担当者を決める（下の「参加を外すときの担当」）ので、印が付くのは主に無効化と、それより前からの担当 |
| 印の付いた担当 | 作業できない人なので**重複作業の相手にならない**: R2 の拒否・R3 の override を求めない（引き継いだ記録は `assign` の `from_inactive: true`）。ただし `next` の候補には入れない（明示の `status` / `assign` で引き継ぐ） |

#### 規則（サーバが強制・全経路共通）

「他人」は、担当として設定済み・操作した本人でない・印が付いていない（作業できる）利用者を指します。

| # | 場面 | 規則 |
| -- | -- | -- |
| R1 | In Progress にする（`status`・`next`・`new --status "In Progress"`）で担当が未設定、かつ担当の指定が無い | 操作した本人を担当にする（`assign` の `auto: true`） |
| R2 | 担当が他人のイシューを **In Progress にする**・**本文 / 項目を更新する（PATCH）** | 422 `code: assigned_to_other`・`rule: assignee`・`overridable: true`。メッセージは操作ごとに、override を付けたときに起きることを示す: In Progress にする（`status`・`next`・`new`）は「<ID> の担当は <login> です（他の利用者が担当のイシューは、In Progress にすることができません）。引き継ぐなら --override "理由"（MCP は override_reason）を付けてください（担当が自分に替わります）。依頼や確認はコメント（comment / add_comment）で伝えてください」、本文 / 項目の更新は「（…本文や項目を編集することができません）。担当者に代わって直すなら --override "理由"（MCP は override_reason）を付けてください（担当は替わりません）。…」。理由付きで通すと、**In Progress にする場合は担当が操作した本人に替わる**（引き継ぎ）。**本文 / 項目の更新は担当を替えずに通し**、`assignee_override` を残す（編集のたびに担当が移ると、本来の担当者が自分の担当を失うため。引き継ぎは In Progress の override か R3 の assign で行う） |
| R3 | 担当を明示で変える（`assign`・`new` / `status` / `close` / `next` の `--assignee`・MCP の `assignee` 引数と `assign_issue`・画面） | 担当が未設定か本人（または印付き）なら誰にでも設定・解除できる。**他人の担当を替える・外すには override**（R2 と同じ 422。文面は「（…担当を替える・外すことができません）。引き継ぐなら --override "理由"（MCP は override_reason）を付けてください。…」）。同じ値なら何もしない（イベントも残さない）。クローズ済みは 422 `closed`（`close --assignee` は閉じる前に判定するので可） |
| R4 | コメント追記・閲覧・In Progress 以外への状態変更（In Review・Done・Todo 等） | 担当に関係なく従来どおり（要件 3 の範囲。閉じる前の確認は受け入れ条件と規則で行う） |
| R5 | viewer | 担当を変えられない（403。従来の変更権限の検査） |

判定は 権限（403）→ 担当の指定の検査（400）→ クローズ済み（422）→ R2 / R3（422）→ プロジェクト別ルール（`checkStatus`）の順です。
担当の検査は行ロックの中（`mutate`）で行うので、同時に 2 人が引き継いでも片方だけが通ります。
`override_reason` はプロジェクト別ルールの上書き（§9-1）と共用です。1 つの理由で両方を通して記録は規則ごとに残します。

#### 記録（`issue_events`。kind に CHECK は無いのでマイグレーション不要・append-only のまま）

| kind | いつ | detail |
| -- | -- | -- |
| `assign` | 担当が変わったとき（R1・R2 の In Progress での引き継ぎ・R3・起票時の指定） | `from`（login か `""`）・`to`（同）・`auto`（R1 のとき true）・`reason`（override のとき）・`from_inactive`（印付きの担当から替えたとき true） |
| `assignee_takeover` | R2 の In Progress / R3 を override で通したとき（`rule_override` と同じ扱いの追加の記録） | `from`・`to`・`reason`・`op`（`status` / `assign`） |
| `assignee_override` | R2 の本文 / 項目の更新を override で通したとき（`update` の後に残す。担当は替わらない） | `assignee`（その時の担当の login）・`reason`・`op`（`update`）。直した人はイベントの主体（`actor_user_id`・セッション） |

状態変更と同時に担当が変わるときは `status` → `assign` →（`assignee_takeover`）の順に残します。鮮度ガード（`activity`）は最後のイベントを見るので、
担当の変更でも `last_at` が進みます（要件 4）。トークン情報の突き合わせ（§9-5）が数える kind（`usage.Ops` = create / update / comment / status / verify / assign）には `assign` も入ります。
MCP の `assign_issue` と `assignee` を伴う `update_issue` が書くからです。数えないとその取りこぼしは未付与の一覧にすら現れません。
単独の `assign` の応答には付与の指示（`usage_notice`）を載せませんが、MCP のフック（§9-5 の ②）は `assign_issue` を拾って付与し、
CLI の `assign` も担当が変わったとき（応答の `changed` が真のとき）に付与します。§9-5 の ① では op は `assign` です。

#### API・CLI・MCP

| 経路 | 形 |
| -- | -- |
| REST | `POST /issues/{id}/assign` `{assignee, override_reason}` → `{issue, from, to, changed, message}`（`message` は `担当: <ID>: <旧> → <新>`、変わらなければ `担当は変わりません: <ID>（<login>）`）。`POST /projects/{slug}/issues`・`POST /issues/{id}/status`・`POST /projects/{slug}/next` に `assignee`、`PATCH` に `override_reason`。一覧の `?assignee=me\|<login>\|-` |
| CLI | `new --assignee <login\|me>`・`status` / `close` / `next` の `--assignee`・`assign <ID> <login\|me\|-> [--override]`・`list` / `ready` / `export --xlsx` の `--assignee <me\|login\|->`・`push --override` |
| MCP | `create_issue` / `set_status` / `update_issue` / `next` の `assignee`（update_issue は担当だけの変更にも使える。本文と同時なら本文の後に担当を変える）・`update_issue` の `override_reason`・単独の `assign_issue {id, assignee, override_reason}`・`list_issues` / `ready_issues` の `assignee` |
| 画面 | §7「担当の変更」 |

エラーの文言は 3 経路とも `internal/service` の同じ文字列です。一致はテストで確かめています。

#### AI への案内（guide・MCP instructions）

サーバが拒否するだけだと、AI は 422 を受けてから考えるしかありません。そこで規則を先に案内します。guide（`internal/guide/common.md`）では
「起票・編集」の後に「担当者（重複作業の防止）」の節を置き、次の段落を載せます。一字一句の一致はテストで確かめています。

> **担当者**: 他の利用者が担当のイシューは In Progress にしない・本文や項目を直さない（サーバが 422 `assigned_to_other` で拒否する）。依頼や確認はコメントで伝える。引き継ぐとき・担当者に代わって直すときは、利用者に確認してから `--override "理由"`（MCP は `override_reason`）を付ける。In Progress にするときの override と `assign <ID> me --override "理由"`（MCP は `assign_issue`）は担当が自分に替わる（引き継ぎ）。本文の編集（`push` / `update_issue`）の override は担当を替えずに通り、誰が理由付きで直したかが記録に残る。`next` は自分が担当か未設定のイシューだけを取る。In Progress 以外への状態変更とコメントは担当に関係なくできる。

MCP の instructions では、本文の編集の行の次に下の 1 行を置きます。これも一致をテストで確かめます。

> 担当者: 他の利用者が担当のイシューは In Progress にしない・本文を直さない（サーバが 422 で拒否する。依頼や確認は add_comment）。引き継ぐとき・担当者に代わって本文を直すときは、利用者に確認してから override_reason を付ける（set_status の In Progress と assign_issue は担当が自分に替わる。update_issue は担当を替えずに通り、理由が記録に残る）。next は自分が担当か未設定のイシューだけを取る。

エビデンス（検証の証跡）の規則も同じ 2 か所に置きます。規則の本文は guide の 1 か所だけです。
guide では「作業の進め方（ループの 1 周）」の後に「エビデンス（検証の証跡を添付する）」の節を置き、次の本文を載せます。
ほかの場所はこの節を短く指すだけにします。

- MCP の instructions（下の 1 行）
- verify の計画の文面。`verifyText` の末尾の 1 行で、CLI の `issue verify --list`・MCP の `verify_issue`・`GET /issues/{id}/verify` が出す（`next` の文面は別に組むのでこの行は通らない）
- `next` の close の段の文面（`server.api.next.step_close`）。検証コマンドのあるイシューは `issue verify <ID> --attach-output` で記録に付けてから閉じる、と案内する（`issue attach` の添付は記録に付かない）
- kit の rules（`iteration-discipline.md`）と skill（`iterate`・`issue`）

> **検証したらエビデンスを取って Looptrack に添付します。** 「通った」と書いただけのコメントは後から誰も確かめられません。
> - **何を添付するか**: いちばん大事なのはテストの出力の全文です（末尾だけや要約では足りない）。画面を変えたならその画面のスクリーンショットも撮ります。レポート・ビルドした成果物・書き出したファイルのような生成物があればそれも添付します。
> - **CLI での送り方**: `looptrack issue attach <ID> <ファイル>...` で添付すると、添付の ID が出ます。verify の記録には `looptrack issue verify <ID> --attach <ファイル>` で付けられます。`--attach-output` を足すと切る前の出力の全文が付きます。
> - **MCP での送り方**: MCP のツールはファイルを受け取りません。CLI の `looptrack issue attach` で送り、返った ID を `report_verify` の `attachments` に渡します。
> - **添付が無いと Done にできない**: 本文に検証コマンドが 1 つ以上あるイシューでは、いまの本文に対する最新の verify の記録に添付が 1 つも無いと Done は拒否されます。記録そのものが無いときも拒否されます。既定で入っているプロジェクト別ルール `verify.require_evidence` の働きです。上書き（`--override "理由"`。MCP は `override_reason`）は利用者のはっきりした指示があるときだけ使います。このキーを切にしたプロジェクトでは拒否の代わりに注意だけが返ります。
> - **検証コマンドの無い bug にも証跡を残す**: bug の本文には、直ったことを確かめるコマンドを「## 検証コマンド」節に書きます。検証コマンドの無い bug を添付も verify の記録も無いまま In Review か Done にすると、拒否はされずに注意の行が返ります。注意が出たら `looptrack issue attach <ID> <ファイル>` でテストの出力を添付するか、節を書いて `looptrack issue verify <ID> --attach-output` で記録してください。
> - 秘密（トークン・パスワード・`.env` の値）が写ったファイルは添付しません。

MCP の instructions では、ループの 1 周の行の次に下の 1 行を置きます。

> エビデンス: 受け入れ条件を検証したら、テストの出力の全文・画面のスクリーンショット・生成物を CLI の looptrack issue attach <ID> <ファイル> で添付し、返った ID を report_verify の attachments に渡す（MCP のツールはファイルを受け取らない）。検証コマンドのあるイシューは、最新の verify の記録に添付が無いと Done を拒否される（プロジェクト別ルール verify.require_evidence。既定は入で、切ったプロジェクトでは注意だけ）。規則の全文は guide の共通規則の「エビデンス」にある。

どちらも一字一句の一致をテストで確かめます。英語版（`internal/guide/en/common.md`・`mcpInstructionsEN`）は同じ位置に対訳を置き、
コマンド・引数・キーの名前が入っていることを確かめます。

#### マイグレーション 0008

列・索引（`project_id, assignee_user_id`）・FK を足し、**現在 In Progress のイシューの担当を補います**。
補う値は最後に In Progress にした状態変更か起票のイベント（§5-2 の旧判定と同じ）の `actor_user_id` です。
補った分のイベントは残しません。マイグレーションは管理用の資格情報で動きます。
`issue_events` の append-only はアプリ用ユーザーの権限で守っているので、そこは変えません。
取り込んだだけで該当するイベントが無いものは未設定のままです。

#### 参加を外すときの担当

参加を外したり役割を viewer に下げたりすると、その人はそのプロジェクトで担当にできなくなります。
担当のまま残すと作業できない人の未クローズのイシューが残り、誰も引き継がないまま止まってしまいます。
これを防ぐため、変更の時点で代わりの担当者を決めてもらいます。

| 項目 | 決定 |
| -- | -- |
| 対象の操作 | プロジェクトの参加の**解除**と、役割の **viewer への変更**（どちらも担当にできなくなる。editor ⇔ admin・新規の付与は対象外）。経路は `/looptrack/admin/projects`（`POST …/projects/<slug>/member`）・`/looptrack/admin/users/<login>`（`POST …/users/<login>/member`）・サーバ上の `looptrack member remove|set`。REST・MCP には参加を変える操作が無い（増やすときも同じ関数を通す） |
| 条件 | 対象の利用者が**担当の未クローズ（Done / Canceled 以外）のイシュー**がそのプロジェクトに 1 件以上ある。無ければ従来どおりそのまま変わる |
| 代わりの担当者（`replacement`） | そのプロジェクトで担当にできる人（§9-2「担当にできる人」。対象の本人を除く・変更前の参加で判定）か、**`-`（未設定）**。未設定も選べる: 他に editor がいないプロジェクトで参加を外せなくなるのを避けるため。未設定は明示の選択で、黙って外すのではない（選ばないと拒否）。担当にできない人・存在しない login は 400（何も変えない） |
| 指定が無いとき | 何も変えずに拒否する。画面は **409** で同じ画面を描き直し、エラー文「<login> は <slug> で未クローズのイシュー N 件（ID, …）の担当です。…代わりの担当者…を指定してください」と、**件数・ID・選択欄**（候補 + 「未設定にする」・`required`）のフォームを出す（JS なし・CSRF・`login` / `project` と `role` を hidden で引き継ぐ）。管理コマンド（`looptrack member`）は同じ文と `--reassign <login\|->` の案内で終了コード 1 |
| 付け替え | 参加の変更と**同じトランザクション**で、対象のイシューを行ロック（`FOR UPDATE`）してから担当を替える。R2 / R3 の override は求めない（管理者の操作。元の担当はこの変更で作業できなくなる人）。版（`version`）を進め `updated` を更新する（§9-2「版」） |
| 記録 | イシューごとに `assign`: `from`（対象の login）・`to`（代わりの login か `""`）・`reason`（`参加の解除` / `役割の変更（viewer）`）・`from_inactive: true`・`op: "member"`。主体は操作した管理者（`via` は画面 `web`・管理コマンドは `admin` で `actor` なし） |
| 実装 | `service.SetMembership`（`internal/service/membership.go`）。画面の `setProjectMember` と `looptrack member` が通る。代わりが要るときは `*service.ReplacementError`（件数と候補）を返す |
| 無効化 | 対象外（利用者の無効化はプロジェクトをまたぐ操作で、戻せば作業を再開できる）。従来どおり印を付けて自動では外さない |

#### 採らなかった案

| 案 | 理由 |
| -- | -- |
| frontmatter（`issue_extra`）に `assignee` を持つ | `edit` / `push` で規則を通さずに変えられる。改名・権限の判定が文字列頼みになる |
| 担当を複数人にする | 重複作業の防止という目的に対し、「誰が止める側か」が曖昧になる |
| 権限を外された担当を自動で外す | 要件 6（自動で外さない）。経緯（誰が持っていたか）が一覧から消える。参加の解除・viewer への変更は、自動ではなく管理者が代わりの担当者を選ぶ |
| 参加の解除で代わりの担当者を必須にし、未設定を選べなくする | 他に editor がいないプロジェクトでは参加を外せなくなる。未設定も明示の選択にして、記録（`assign` の `to: ""`・理由）で追えるようにした |
| 閉じる（Done 等）も担当だけに限る | 要件 3 の範囲外。レビュー後に別の人が閉じる運用を止める |
| override 付きの本文 / 項目の編集でも担当を本人に替える | 編集のたびに担当が移り、本来の担当者が自分の担当を失う（422 の文面も操作ごとに分けてある） |

### 9-3. 3 層のループ（検証コマンド・人の判断待ち・外からの反応）

Andrew Ng の 3 層の入れ子ループ（① AI の作業ループ・② 人の判断のループ・③ 外からの反応のループ）をこのシステムで回します。
① で使うのは「## 検証コマンド」節と `verify`（機械が判定する検証器）です。
② は AI へのプロンプト指示（prompt `review`）と `summary` の滞留が受け持ちます。
③ はコメント先頭の `フィードバック:` の規約と `summary` の「外からの反応」で扱います。
**スキーマは変えません**。`verify` は `issue_events` の新しい kind で、フィードバックはコメントの先頭語なのでマイグレーションは要りません。

#### 1. 検証コマンド節の形式と抽出

| 項目 | 決定 |
| -- | -- |
| 見出し | コードブロック外の `^##[ \t]+検証コマンド[ \t]*$`。範囲は次の `## ` 見出しまで（`## 受け入れ条件` の抽出（`AcceptanceCriteria`）と同じ規則）。節が 2 つあれば最初のものだけ |
| コマンドの行 | ① 節の中の fenced code block（```` ``` ```` / `~~~`。言語名は問わない）の各行。空行と `#` で始まる行（コメント）は捨てる ② fenced の外では、**行全体が 1 つのインラインコード**の箇条書き（`- `…`` / `* `…`` / `1. `…``）だけをコマンドとして読む。それ以外の文（説明）は読まない |
| 1 行 1 コマンド | 行継続（末尾 `\`）・ヒアドキュメントは使えない（複数行が要るものはスクリプトにしてそれを呼ぶ）。行の前後の空白は除く |
| 上限 | 20 コマンド・1 コマンド 1,000 文字。超えたら verify を 400（`verify_commands_too_many` / `too_long`）で拒否し、本文を直すよう返す |
| テンプレート | 空の節は付けない（書いたイシューだけが持つ） |
| 置き場所 | Go は `internal/domain/verify.go` の `VerifyCommands(body) []string`（`next.go` の `AcceptanceCriteria` と同じ見出し検索を共有する）。例は `internal/domain/testdata/verify_commands.json` |

例（テストの最小集合）:

| # | 本文の節 | 抽出結果 |
| -- | -- | -- |
| 1. fenced のみ | ```` ## 検証コマンド ```` / ```` ```bash ```` / `go test ./internal/domain/...` / `# 遅いものは最後` / `go test ./internal/server/...` / ```` ``` ```` | `["go test ./internal/domain/...", "go test ./internal/server/..."]` |
| 2. 箇条書き | `## 検証コマンド` / `次の 2 つを通す。` / ``- `make lint` `` / ``- `make test`（全体）`` / ``- make build`` | `["make lint"]`（2 行目は行全体がインラインコードでない、3 行目はコードでない） |
| 3. 節なし | `## 受け入れ条件` / ``- [ ] `go test ./...` が通る`` | `[]`（受け入れ条件の中のコードは読まない）→ verify は「検証コマンドがありません」・exit 2 |
| 4. コードブロック内の見出し | ```` ```md ```` / `## 検証コマンド` / `echo x` / ```` ``` ````（節の外の fenced の中） | `[]`（コードブロック内の見出しは見出しでない） |
| 5. 次の節で終わる | `## 検証コマンド` / ```` ``` ```` / `true` / ```` ``` ```` / `## 関連` / ``- `false` `` | `["true"]` |

`next` の応答では `acceptance` の隣に `verify: {commands: [...], body_sha256, last: {at, ok, passed, failed, current}|null}` を返します（節が無ければ `verify: null`）。
`text` には受け入れ条件の後に「検証コマンド（`looptrack issue verify <ID>` で実行して記録する）」として一覧を出します。`show` の本文は変わりません。

#### 2. verify の実行（CLI・手元）

形は `looptrack issue verify <ID> [--timeout 秒] [--total-timeout 秒] [--list] [--last] [--expect-fail] [--json]` で、`--total-timeout` は全体の上限を決めます。`--expect-fail` は §9-3-4「着手時の赤」です。

| 項目 | 決定 | 採らなかった案と理由 |
| -- | -- | -- |
| 実行場所 | `CLAUDE_PROJECT_DIR`（プロジェクトのルート）。無ければ `git rev-parse --show-toplevel`、それも無ければカレント | 常にカレント: AI の Bash のカレントは作業中に変わり、同じイシューの結果が場所で変わる |
| シェル | `bash -c`（無ければ `sh -c`）。標準入力は `/dev/null`、新しいプロセスグループで起動し、時間切れはグループごと止める | 引数分割して直接実行: パイプ・`&&`・環境変数の前置が書けない |
| 環境変数 | 親の環境から **`IM_` で始まるものを除く**（`LOOPTRACK_API_URL` / `LOOPTRACK_PROJECT` / `LOOPTRACK_TOKEN` 等）。`LOOPTRACK_VERIFY_ID=<ID>` と **`GOFLAGS=-count=1`** を足す（利用者の `GOFLAGS` は残して後ろに足し、`-count` が既にあればそのまま。同じ名前を 2 つ渡さない） | そのまま渡す: 検証コマンドのテストが CLI を起動すると本番に書き込む（2026-09 に実際に発生）。`GOFLAGS` を足さない: `go test` の結果キャッシュが返ると、**テストが走っていないのに「検証コマンド 1/1 成功」の記録が残る**（実測: 同じパッケージを含む 2 件の verify が 105.9 秒 → 5.0 秒）。`go build` / `go vet` / `go list` / `go mod tidy` / `go run` は `GOFLAGS` の中の「そのコマンドが知らないフラグ」を無視し（go1.27.0 で実測。すべて exit 0）、go 以外のコマンド（`bash` / `node` / `shellcheck` 等）は `GOFLAGS` を読まない |
| 時間 | 1 コマンド既定 600 秒（`--timeout`）・全体 1,800 秒。全体の上限を超えたら残りは実行せず `skipped` として送る | 無制限: 待ち続けるプロセスで AI のセッションが止まる |
| 失敗時 | **止めずに全部実行**して全結果を送る | fail-fast: 後段の失敗が見えず、直して再実行する回数が増える |
| 出力 | 標準出力と標準エラーを合わせ、**末尾 4,000 バイト**（UTF-8 の文字境界で切る）を保つ。手元の表示は失敗したコマンドの末尾 20 行 | 全文を送る: DB と会話を圧迫する。先頭を送る: 失敗の理由は末尾に出る |
| 結果キャッシュの注記 | 出力に `go test` の結果キャッシュの行（`^ok\s+<パッケージ>\s+\(cached\)`）があれば、その結果に `cached: true` を付けて送る（切る前の末尾 64KiB で見る）。**失敗にはしない**（注記として記録とコメントに残す） | 失敗にする: `\| grep -v cached` で回避でき、出力に偶然その語が混ざると誤検知する。語がどこかにあるだけで印にする: 同じ理由で誤検知する（行の形で見る）。`make` / turbo など印を出さない実行系は捕まえられない（この注記は `go test` の書式だけを見る） |
| 秘密のマスク | 送る前に次を置換する（既存のマスク規則は無いので新設。Go 側も同じ規則で再度かける。例は両方のテストで共有）: `imp_[A-Za-z0-9_-]+`（本システムの PAT）→ `imp_***`・`(?i)bearer[ \t]+\S+` → `Bearer ***`・`(?i)(password\|passwd\|secret\|token\|api[_-]?key)([ \t]*[=:][ \t]*)\S+` → `\1\2***`・`sk-[A-Za-z0-9_-]{20,}`（OpenAI と Anthropic の API キーもこれに当たる）・`(AKIA\|ASIA)[0-9A-Z]{16}`・`-----BEGIN [A-Z ]*PRIVATE KEY-----` 以降（同じブロックの END まで）。足した規則: MySQL のクライアント（`mysql`・`mysqldump`・`mysqladmin` など）の `-p` に値をつなげた形・`-p'…'`・`--password=…` と `MYSQL_PWD=…`。`-p` の後に空白がある語は DB 名なので伏せず、値の無い `--password` と大文字の `-P`（ポート）も伏せない。ほかに `Authorization: Basic …`・大文字の変数名の `*_KEY=…`・DSN の `user:…@tcp(`・URL の `scheme://user:…@`（利用者名は残す）・GitHub の `ghp_` などと `github_pat_`・Slack の `xox?-`。鍵の語と値は同じ行の中だけで探す（間の空白は `[ \t]`。改行を含む `\s` にすると、行末の鍵の語と次の行の `=` や値がつながって誤検知する）。規則は `internal/domain/verify.go` の `secretMasks` の 1 か所にあり、会話記録（§9-8）・添付の検査・コメントの検査（`comment.reject_secret`）も同じ並びを使う | マスクしない: テストの失敗出力に接続文字列やトークンが出ることがある |
| 終了コード | 全成功 0・失敗あり 1・節なし 2（何も記録しない）・記録の送信に失敗 1（手元の結果は表示する）。`--expect-fail` では赤を記録して 0・失敗（fail か timeout）したコマンドが 1 行も無くて記録しなかったら 3 | `--expect-fail` の失敗 0 行を 1 にする: 送信の失敗と見分けられない。2 にする: 節なしと見分けられない |
| `--list` | 実行せずにコマンドを表示する。`--last` はサーバの直近の記録（出力の末尾つき）を表示する | |

**MCP の `verify_issue` は実行も記録もしません。** 入力は `{id}` です。返すのはコマンドの一覧・直近の記録（現在の本文に対するものか）・
「手元のシェルで `looptrack issue verify <ID>` を実行する」という指示です。MCP の本文の末尾には `report_verify` の使い方（下）を足します。
節が無いときは CLI と同じ文言（`<ID> に検証コマンドがありません（本文に「## 検証コマンド」節を書くと verify で実行できる）`）を `isError` で返します。
文言と一覧は `internal/service` の 1 つの関数（`VerifyPlan`）で組み立てます。CLI（`GET /issues/{id}/verify`）と MCP は同じものを出し、違いは MCP の末尾に `report_verify` の使い方が付くことだけです。一致はテストで確かめます。

MCP の `report_verify`: CLI を置けない・使えない環境のためのものです。AI が手元のシェルで実行した結果を MCP から送れます。

| 項目 | 決定 |
| -- | -- |
| 入力 | `{id, project?, body_sha256, results: [{command, status, exit_code?, duration_ms?, output_tail?}], host?, workspace?, expect_fail?}`（`POST /issues/{id}/verify` の要求と同じ形。`expect_fail: true` は着手時の赤として `service.RecordVerifyRed` で記録する。§9-3-4「着手時の赤」） |
| 検査 | `POST /issues/{id}/verify` と**同じ関数**（`service.RecordVerify`）を通す: 本文の版の不一致 `body_changed`（409 相当）・コマンドの順・件数の不一致 `verify_commands_mismatch`（400 相当）・節なし `no_verify_commands`・viewer は「閲覧のみ」（403 相当）・出力のマスクと切り詰め。拒否の文言は REST と同じ（テストで一致）。拒否したときは何も記録しない |
| 自己申告の印 | 経路（`issue_events.via`・コメントの `via`）が `mcp`。detail に `self_reported: true`。コメントの見出しは `検証コマンド（MCP の自己申告）: 2/2 成功（…）`（CLI の記録は従来どおり `検証コマンド: …`・印なし）。「直近の verify」の 1 行（`next` の text・`verify_issue`・`GET …/verify` の text）に `（現在の本文に対する記録・MCP の自己申告）`、JSON の `last.self_reported`。`summary` の ②（In Review）で直近の記録が自己申告のものは行末に `  （直近の verify は MCP の自己申告）`、JSON `in_review[].verify_self_reported`（CLI の `review_layer` と MCP の本文で同じ文言。古いサーバはキーを返さないので CLI は印を出さない）。`verify --last` も印を出す |
| 規則 | `verify.require_on_close` は自己申告も数える（直近の 1 件の経路を問わない。全件成功なら Done にできる）。人はレビュー（In Review・コメント）で印を見て判断する |
| 実行 | サーバはコマンドを実行しない（`TestServerNeverExecutes` のまま）。`report_verify` は結果を受け取るだけ |
| CLI | `looptrack issue verify` は従来どおり（印なし）。新しいサブコマンド・要求のキーは足さない（未デプロイのサーバでも CLI が動く） |

| MCP の方式 | 採否 | 理由 |
| -- | -- | -- |
| **CLI の実行を促す（採用。第一の経路）** | ○ | 実行と計測を CLI（コード）が行うので、結果が AI の書き写しにならない。core は全ての AI に CLI を置く（§5-2・§8。`other` も CLI は置く） |
| **2 段（`verify_issue` で一覧 → AI が手元で実行 → `report_verify` で結果を送る）（採用。自己申告の印つき）** | ○ | CLI の無い MCP だけの環境でも検証のループを回せる。「結果が AI の自己申告に戻る」という弱点は、記録に「MCP の自己申告」の印を付けて人がレビューで見分けることで受け止める。`verify.require_on_close` は自己申告も数える（どちらを信じるかは規則で分けず、人のレビューに任せる） |
| 自己申告を `verify.require_on_close` で数えない（CLI の記録だけを通す） | × | MCP だけの環境では閉じられなくなり、上書き（`--override`）が常態になる。印で見分けられれば足りる |
| サーバで実行する | × | サーバに各プロジェクトのチェックアウトが無い。任意コマンドの実行は RCE の入口になる |

#### 3. 記録（API・イベント・コメント）

| 項目 | 決定 |
| -- | -- |
| `GET /issues/{id}/verify` | `{id, commands[], body_sha256, last: 直近の記録（results の出力つき）\|null, current: last が現在の本文に対するものか}`。節が無ければ 404 ではなく `commands: []` と `message`（CLI は exit 2）。権限は閲覧（viewer 可） |
| `POST /issues/{id}/verify` | 要求 `{body_sha256, results: [{command, status: ok\|fail\|timeout\|skipped, exit_code: int\|null, duration_ms, output_tail, cached?}], host, workspace}`（`cached` は結果キャッシュの注記。付いたときだけ送る）（host・workspace は §6 の導入済み通知と同じくホスト名とディレクトリ名。パスは送らない）。editor 以上（viewer は 403） |
| 検査 | ① `body_sha256` が現在の本文と違えば 409 `body_changed`（「本文が変わりました。verify をやり直してください」）② `results[].command` が現在の節のコマンドと**同じ順で同じ**でなければ 400 ③ `output_tail` はサーバでも 4,096 バイトに切り、同じマスクをかける ④ クローズ済みにも記録できる（コメントの追記と同じ） |
| 保存 | 1 トランザクション（`mutate`）で、コメントの追記と `issue_events` kind **`verify`**（detail: `body_sha256`・`ok`（全件 ok のとき true）・`passed`・`failed`・`results[]`・`host`・`workspace`・`cached`（results のどれかに結果キャッシュの注記があれば true。無ければ省く））。kind に CHECK 制約は無いのでマイグレーション不要。コメント・イベントとも append-only のまま |
| 自己申告 | MCP の `report_verify` からの記録は経路 `mcp`・detail に `self_reported: true`・コメントの見出しが `検証コマンド（MCP の自己申告）: …`（§9-3-2） |
| 結果キャッシュの注記 | 出力に `go test` の結果キャッシュの行があった記録は detail に `cached: true`（該当の `results[]` にも `cached: true`）。コメントの見出しは `検証コマンド（結果キャッシュあり）: …`、該当の行は `- ok \`go test ./...\`（0.0 秒・結果キャッシュあり）`。自己申告と両方なら `検証コマンド（MCP の自己申告・結果キャッシュあり）: …`。「直近の verify」の 1 行と `verify --last` にも同じ注記が出る（JSON は `last.cached`）。**成否・件数・`verify.require_on_close` の判定は変えない**（注記だけ。環境変数の `GOFLAGS=-count=1` で塞いだ後の、上書きや go 以外の実行系に対する網） |
| 本文の版 | **`body_sha256` = 本文（frontmatter とコメント節を除いた `body_main`）の SHA-256**。`issues.version` を使わない理由: コメント・状態変更でも版が進むため、verify 自身のコメントや `close --comment` で記録が無効になる。検証コマンド節だけのハッシュにしない理由: 受け入れ条件を直したら検証もやり直すべき（要件 A-1-4「現在の本文の版に対する」） |
| コメントの文面 | 成功: `検証コマンド: 3/3 成功（12.4 秒・本文 1a2b3c4d）` + コマンドごとに `- ok \`go test ./...\`（8.1 秒）`（結果キャッシュの注記があれば `（8.1 秒・結果キャッシュあり）`）。失敗: `検証コマンド: 2/3 成功・1 失敗（…）` + `- fail \`make lint\`（exit 2・3.2 秒）` / `- timeout …` / `- skipped …`。**出力はコメントに入れない**（`verify --last` と `GET …/verify` で見る）。文面は**記録した利用者の言語**で書く（§9-6「対象」の DB に残る記録。英語なら `Verification commands: 2/3 passed, 1 failed (…)` + `- fail \`make lint\` (exit 2, 3.2s)`）。書いた後に言語を変えても、既存の記録は書き換えない |
| 他の規則との関係 | このコメントは通常のコメントとして数える（`require_comment_before`・`done_requires_keyword` の既存コメント、鮮度ガード（`activity`）の更新、③ の「応答」）。`CheckText`（チェックボックスの禁止）も通す |
| トークン | CLI は記録の後にスナップショットを送る（§9-5 の経路 ①。op は **`verify`**。`internal/usage` の `Ops` に足す。`usage_snapshots.op` は CHECK 無しの VARCHAR(16)）。応答には他の変更と同じく `usage_notice` が載る |

#### 4. 規則 `verify.require_on_close`

`deploy/rules/<slug>.json` に `"verify": {"require_on_close": true, "statuses": ["Done"], "message": "…"}` と書きます。`statuses` の既定は Done だけで、Canceled は検証しません。
枠組みは `usage.require_on_close` と同じです。判定は `internal/service` の `checkStatus` で行い、対象は節を持つイシューだけです。
上書きもできます（`--override "理由"`。`rule_override` に `rule: verify_required_on_close` で記録）。
AI の操作に限らず全ての経路に効きます。検証は誰が閉じても要るからです。起票で Done にする場合も同じ判定で、記録が無いので拒否します（上書きは可能）。

判定の順は `forbid_status` → `done_requires_keyword` → `require_comment_before` → `verify` → `usage` です。DB を引く 2 つを後ろに置いてそのうち検証を先にします。
エビデンスの網（下の「エビデンスの網」）はルールの有無に関わらず効くので、これらの後に別に見ます。

判定の SQL です。`k_issue_events_issue_at` を使って 1 行だけ引きます。

```sql
SELECT JSON_UNQUOTE(JSON_EXTRACT(detail, '$.body_sha256')) AS body_sha256,
       JSON_EXTRACT(detail, '$.ok') = TRUE                  AS ok,
       JSON_EXTRACT(detail, '$.failed')                     AS failed
  FROM issue_events
 WHERE issue_id = ? AND kind = 'verify'
 ORDER BY at DESC, id DESC
 LIMIT 1;
```

通るのは行がある・`body_sha256` が現在の本文の SHA-256 と一致する・`ok` のすべてがそろうときです。**見るのは直近の 1 件だけです**。
同じ本文で前に成功していてもその後に失敗していれば拒否します。今の状態を表すのは最後の実行だからです。
経路は問わずに MCP の `report_verify` の自己申告も数えます。

| 状態 | メッセージ（`{id}` `{command}` `{state}` を置換。`message` で上書き可） |
| -- | -- |
| 記録なし | `{id} は検証コマンドを持っていますが、verify の記録がありません。次を実行してから閉じてください: {command}` |
| 本文が変わった | `{id} の本文が最後の verify の後に変わりました。次を実行してから閉じてください: {command}` |
| 失敗 | `{id} の最後の verify で {failed} 件が失敗しています。直して次を実行してから閉じてください: {command}` |

`{command}` は `looptrack issue verify {id}` です。応答は他の規則と同じく 422・`code: rule_violation`・`rule: verify_required_on_close`・`overridable: true` を返します。
版の紐づけは次のように働きます。

1. verify が成功する
2. `edit` / `push` で受け入れ条件を 1 行直す
3. `close` は「本文が変わった」で拒否される
4. もう一度 verify する
5. `close` が通る

verify 自身のコメントと `close --comment` は本文を変えないので、記録は有効なままです。
設定は `looptrack project rules set <slug> deploy/rules/<slug>.json` で行います。§9-1 の運用で未知のキーや不正な `statuses` は受け付けません。

##### エビデンスの網（`verify.require_evidence`）

検証コマンドを 1 つ以上持つイシューを Done にするとき、現在の本文に対する直近の `verify` の記録に添付が 1 つも無ければ拒否します。
**既定は入です。** ルールを何も設定していないプロジェクトにも効きます。
記録そのものが無いときと、直近の記録の後に本文が変わったときも拒否します。見るのは `require_on_close` と同じ直近の 1 件で、添付の有無は `detail.attachments` が空でないかで読みます。
verify の記録の後に添付を消去しても、その記録は「添付あり」のまま数えます。記録の `detail.attachments` だけを読むからです。消去は秘密を消すための操作で、この網の判定には戻りません。

- 対象は Done だけです。Canceled は検証せずに終わらせる状態なので見ません。`statuses` はこの網には使いません。
- 成否は見ません。失敗した記録でも添付があれば通ります。成否を求めるのは `require_on_close` の役目で、2 つは独立に効きます（`require_on_close` が切のプロジェクトでも、この網は既定で効きます）。
- 本文に検証コマンドの無いイシューには効きません。「## 検証コマンド」節があってもコマンドが 0 件なら対象外です（判定は `domain.VerifyCheck.HasCommands` と同じ `domain.VerifyCommands`）。
- 上書きは `--override "理由"`（MCP は `override_reason`）で `rule_override` に `rule: verify_evidence_required` で残ります。`require_on_close` と両方に掛かる Done は 1 つの理由で両方を通し、記録は 2 行になります。
- 起票で Done にする場合も同じ判定です。エビデンスの付いた記録はありえないので拒否します（上書きは可能）。

判定は `internal/service` の `checkStatus` の最後（`checkEvidence`）と起票（`Create`）の 2 か所です。Done への遷移はすべて `setStatus` を通るので、REST・MCP・CLI・Web のどこから閉じても同じ判定になります。
応答は 422・`code: rule_violation`・`rule: verify_evidence_required`・`overridable: true` です。文面は記録なしと添付なしの 2 通りで、`looptrack issue verify {id} --attach-output` と MCP での送り方を案内します。`message` による上書きはありません。

`"verify": {"require_evidence": false}` にしたプロジェクトでは同じ条件で止めずに注意を返し、状態は Done になります。
注意は着手の注意（`acceptance_notice`）と同じ経路に載ります。REST の `messages` と `evidence_notice`・MCP の本文と `evidence_notice`・Web の状態の変更フォームの下です。起票で Done にした場合は起票の応答に載せる欄が無いので注意を出しません。

旧版のクライアント（rc.5 まで）は添付を送れないので、この網の掛かるイシューは上書きでしか Done にできません。
このキーを知らない旧版のサーバは、キーを含む rules を `project rules set` で拒否します。DB に残ったまま旧版へ戻すと、そのプロジェクトのルールが読めずに操作が失敗します。詳しくは DEPLOY.md の更新の節にあります。

##### 検証コマンドが無い bug の注意

本文に検証コマンドの無い bug を In Review か Done にするとき、そのイシューに添付が 1 件も無く、verify の記録も 1 件も無ければ注意を返します。
**拒否はしません。** 遷移も記録も Done の判定も変えません。上の網は検証コマンドのあるイシューしか見ないので、検証コマンドを書かない運用では関門が 1 回も働かないまま bug が閉じます。その穴にその場で気づけるようにするための注意です。

- 対象の型は bug だけです。ルールで変える口は設けていません。
- 添付は消去済みのものも数えます。verify の記録は本文の版も成否も問いません。どちらか 1 件でもあれば出しません。
- verify の記録には着手時の赤（`issue_events` kind `verify_red`）も含めます。赤だけを記録した bug にも注意は出しません。
- 判定は `domain.NoCommandsEvidenceNotice` で、呼ぶのは `internal/service` の `checkEvidence` の 1 か所です。検証コマンドのあるイシューは上の網が見るので、2 つが同時に出ることはありません。「## 検証コマンド」節があってもコマンドが 0 行ならこの注意の対象です。
- 注意は上の網の注意と同じ `EvidenceNotice` に載ります。REST の `messages` と `evidence_notice`・MCP の本文と `evidence_notice`・CLI の出力・Web の状態の変更フォームの下です。プロジェクト別ルールで切る口はありません。
- 起票で In Review か Done にした場合は、起票の応答に載せる欄が無いので出しません。

##### 着手時の赤（`--expect-fail`・`verify.require_red_first`）

`verify` が記録するのは「いま緑か」だけです。検証コマンドが変更の前から通るものでも、全件成功なら Done にできます。
「変更の前は赤で、変更の後に緑になった」ことを証拠に残すため、変更の前の失敗を別の記録として持ちます。

| 項目 | 決定 |
| -- | -- |
| CLI | `looptrack issue verify <ID> --expect-fail`。検証コマンドを実行し、失敗（fail か timeout）が 1 行以上あれば赤の記録を 1 件送って 0 で終わる。失敗（fail か timeout）したコマンドが 1 行も無ければ（ok と skipped だけでも）何も送らず、理由を出して 3 で終わる。節が無ければ通常の verify と同じ 2。`--list`・`--last`・`--attach`・`--attach-output` とは組めない |
| 経路 | `POST /issues/{id}/verify/red`（editor 以上）。要求は `POST /issues/{id}/verify` と同じ形で、添付は受け取らない。MCP は `report_verify` の `expect_fail: true`。どちらも `service.RecordVerifyRed` を通る |
| 検査 | `RecordVerify` と同じ（本文の版 409・コマンドの並び 400・節なし 400・viewer 403・マスクと切り詰め）。失敗が 1 行も無ければ 400 `verify_red_none_failed`、添付があれば 400 で、どちらも何も記録しない |
| 記録 | 1 トランザクションでコメントと `issue_events` kind **`verify_red`**。detail は `verify` と同じ形（本文のハッシュ・コマンドごとの結果・host・workspace・自己申告の印・結果キャッシュの注記）。kind に CHECK 制約は無いのでマイグレーションは要らない |
| コメント | 見出しの注記の先頭に「着手時の赤」を置く。例は `検証コマンド（着手時の赤）: 2 件中 1 件が失敗（3.2 秒・本文 1a2b3c4d）`、MCP からは `検証コマンド（着手時の赤・MCP の自己申告）: …`。行の形は通常の verify と同じ |
| 直近の verify との関係 | 赤の記録は「直近の verify」（`GET /issues/{id}/verify` の `last`・`next` の表示・`verify.require_on_close`・`verify.require_evidence`）に混ぜない。`store.LastVerify` は kind `verify` だけを読むので、これらの挙動は変わらない |
| 規則 | `verify.require_red_first: true` のプロジェクトで、型が `red_first_types`（省略時は bug と test）のイシューを `verify.statuses`（既定 Done）にするとき、現在の節のコマンドのうち 1 行以上について「そのコマンドの赤が、そのコマンドが成功した `verify` の記録より前にある」ことを求める。全行には求めない。赤が緑より後にしか無いコマンドは数えない。自己申告の赤と緑も数える |
| 鍵 | 赤と緑は**コマンドの文字列**で結ぶ。本文のハッシュでは結ばないので、受け入れ条件を直しても赤の記録は生きる。現在の節に無いコマンドの赤と緑は数えない |
| 判定の置き場所 | `domain.RedFirstCommands`（純粋関数）と `Rules.CheckRedFirst`。呼ぶのは `internal/service` の `checkRules`（状態の変更）と `Create`（起票で Done。記録はありえないので拒否）。記録は `store.VerifyRuns` が古い順に読む |
| 違反 | 422・`code: rule_violation`・`rule: verify_red_first_required`・`overridable: true`。上書き（`override_reason` / `--override`）は `rule_override` に残る。対象外の型・節の無いイシュー・キーを設定していないプロジェクトには効かない |

| 採らなかった案 | 理由 |
| -- | -- |
| 赤も kind `verify` に入れて detail の印で見分ける | `LastVerify` と `SelfReportedInReview` が kind で 1 件を引くので、赤が直近の記録になり `require_on_close` と `require_evidence` の判定が変わる。全部の読み手に印の除外を足すより kind を分けるほうが漏れない |
| `POST /issues/{id}/verify` に `expect_fail` の欄を足す | この欄を知らないサーバは未知の欄として 400 `invalid_json` で拒む（`decodeJSON` は最初の REST の実装から未知の欄を拒む）。いまは記録が残らないが、CLI は `invalid_json` のときに欄を外して送り直す退避路（結果キャッシュの注記）を持つ。退避路が広がると赤が通常の記録として残りうる。別の経路なら古いサーバは 404 `unknown_api` を返すだけで、CLI は「このサーバは対応していない」と出して何も記録しない |
| 本文のハッシュで赤と緑を結ぶ | 受け入れ条件を 1 行直すだけで赤が無効になり、変更の前の状態には戻れないので赤を取り直せない |
| 全部のコマンドに「先に赤」を求める | lint・build のように変更の前から通るコマンドが並ぶのが普通で、上書きが常態になる |
| 赤の記録に添付を付けられるようにする | エビデンスの網は通常の verify の記録だけを読むので働かない。書き出しの目録（`transfer`）の参照も kind `comment` と `verify` だけを読む |

##### 同じ失敗の繰り返し（`verify.repeat_fail_threshold`）

AI が同じ検証コマンドの同じ失敗に直しを重ね、トークンだけを使い続けることがあります。
verify の記録はコマンドごとの成否を持っているので、続けて失敗した回数を数えて知らせます。止めはしません。

| 項目 | 決定 |
| -- | -- |
| 数え方 | 同じイシューで、同じコマンドの**文字列**が、通常の `verify` の記録（kind `verify`）で続けて fail か timeout になった回数。出力と終了コードは比べない。skipped は連続を切らず、数えもしない。MCP の `report_verify` の自己申告も数える。1 つの記録に同じコマンドが 2 行以上あるときは、fail か timeout が 1 行でもあれば失敗として 1 回数え、失敗が無く ok が 1 行でもあれば成功として戻す（行の並び順に依らない） |
| 0 に戻す | そのコマンドが 1 回 ok になったとき。イシューが In Review になったとき（kind `status` の detail の `to` が `In Review` の記録より前は数えない）。本文を直しても（`body_sha256` が変わっても）戻さない |
| 数えないもの | 着手時の赤（kind `verify_red`）。赤を挟んでも連続は切れない |
| しきい値 | `verify.repeat_fail_threshold`（既定 3・上限 200）。ルールを何も設定していないプロジェクトにも既定で効く。1 未満・200 を超える値・整数でない値は `looptrack project rules set` が拒否する |
| 読む記録 | `store.RepeatEvents` は新しい順に 200 件（`domain.MaxRepeatFailThreshold`。しきい値の上限と同じ数）までを読んで古い順に並べ直す。記録はイシューごとに増え続けるので、verify のたびに全部を読まない。detail が読めない記録は飛ばして残りで数える（知らせは助言なので、壊れた記録 1 件でそのイシューの知らせを止めない）。飛ばした記録が実は ok や In Review への遷移だったときは戻しを見落とし、回数が多めに出ることがある（例: 失敗・読めない記録・失敗・失敗 は、しきい値 3 で知らせが出る）。出るのは知らせだけで拒否はしないので、これを許容する。しきい値を上限の 200 にしたときは、直近 200 件がすべて通常の verify の失敗のときだけ届く（間に状態の変更や着手時の赤の記録が入ると、その分だけ届かなくなる） |
| 読めなかったとき | 記録を読む段で DB のエラーになっても、確定済みの verify の記録はエラーにせずに返す。`RepeatNotice` には回数を読めなかったことを伝える文（対訳 `service.verify.repeat.unreadable`）を入れ、黙って空にしない |
| 知らせ | いま記録した verify で失敗したコマンドのうち、回数がしきい値**以上**のものを全部並べる。中身はコマンド・回数・`looptrack issue status <ID> "In Review" --comment "…"`。文面は要求の言語（対訳 `service.verify.repeat.*`） |
| 経路 | `service.VerifyRecord.RepeatNotice`（`RecordVerify` の記録の確定の後に `store.RepeatEvents` を古い順に読み、`domain.RepeatFailures` で判定）。REST の `POST /issues/{id}/verify` と MCP の `report_verify` は応答の `repeat_notice`、MCP は本文の末尾にも出す。CLI は記録の行の直後に出し、`--json` では応答の項目として出るだけ。赤の記録の経路（`/verify/red`・`expect_fail`）には付けない |
| **止めない** | verify の記録はこれまでどおり残し、`verify.require_on_close`・`verify.require_evidence` と Done の判定も変えない。しきい値に達していないときの応答は前と同じで、`repeat_notice` の項目ごと出さない。古い CLI は未知の項目を読まないので、そのまま動く。同じイシューに別の verify がほぼ同時に確定すると、「いま記録した verify」が相手の記録になることがある。誤るのは知らせだけで、次の verify で正しくなるので塞がない |

| 採らなかった案 | 理由 |
| -- | -- |
| 出力の末尾も比べる | 所要時間やアドレスの揺れで別物と判定され、黙って数え落とす |
| verify や Done を拒否する | 上書きが常態になる |
| セッションごとに数える | 引き継いだセッションが同じ失敗を繰り返しても止まらない |

##### 節ごとのハッシュと「検証コマンドが起票時のまま」の警告

`verify.require_on_close` が見るのは「記録があること」と「全件成功であること」だけです。**起票時に書いた検証コマンドがあとで更新された受け入れ条件を実証していなくても通ります**。
実際にこんなことがありました。受け入れ条件は「別の場所へ移す」に書き替わったのに、検証コマンドは起票時の `git ls-files <移す前の場所>` のままでした。
移設の前後で出力の形が同じだったので 1/1 成功が記録され、その記録で close が通りました。
この穴を塞ぐため、本文の節ごとのハッシュを記録に残して食い違いを警告します。成否は変えません。

| 項目 | 決定 |
| -- | -- |
| 記録 | `issue_events` kind **`create` / `update`** の detail に **`sections`**（`{"acceptance": <SHA-256>, "verify": <SHA-256>}`）を足す。値は節の中身（見出しの次の行から次の `## ` 見出しの前まで。CRLF をそろえ前後の空白を落とす）の SHA-256。その節が本文に無ければキーを省く。**detail は JSON の列なので `migrations/` の追加は要らない**（`kind` の CHECK 制約も無い。§9-3-3 の `verify` と同じ） |
| 基準 | 「`sections` を持つ**最初**の `create` / `update`」= 起票時（`store.BaselineSections`。`k_issue_events_issue_at` を使う 1 行） |
| 判定 | `domain.SectionDrift(base, now)`: **受け入れ条件のハッシュが変わった かつ 検証コマンドのハッシュが起票時と同じ** のときだけ true。規則はこの 1 か所に置く（REST・MCP・CLI で同じ `service.PlanVerify` を通る） |
| 判定しない場合 | `base` が空（**この仕組みより前に起票されたイシュー**。過去の分は判定も警告もしない。これから `create` / `update` されるものから効く）・どちらかの側に検証コマンドの節が無い（関門そのものが働かない）・どちらかの側に受け入れ条件の節が無い（更新されたかを比べられない）・`sections` の JSON が読めない（**古い記録で落とさない**。判定せずに通す） |
| 表示 | `service.PlanVerify` が `SectionDrift` を立て、注記（対訳 `domain.verify.section_drift`）を `text` に足す。JSON は `section_drift`（`GET /issues/{id}/verify`・`next` の `verify`。false なら省く）。CLI は `verify` を走らせる前に同じ注記を出す |
| **止めない** | 警告だけで、close も verify も拒否しない。ハッシュが言えるのは「更新されたか」までで、節の中身が受け入れ条件を実証しているかは人と AI が読むしかない。`verify.require_on_close` の判定は変えない |

#### 5. 人の判断待ちの周（B の文面）

`internal/guide/common.md` の「作業の進め方（ループの 1 周）」の 5. の前に、次の文を足します。

> **人の判断待ち**: 自分の作業で利用者の判断が要るもの（仕様の解釈・見た目・方針の選択・受け入れ条件を満たしたが確かめてほしいもの）は、Done にせず `looptrack issue status <ID> "In Review" --comment "判断してほしい点: …"` にする。
> In Review のイシューがあれば、**次の `next` の前に**利用者に示す: 何を作ったか・検証結果（verify の記録と受け入れ条件ごとの結果）・判断してほしい点。
> 利用者の返答はコメントの**先頭に `判断:`**（了承・指示）か **`差し戻し:`**（やり直し。方針も書く）を付けて残し、`判断:` なら Done（`close --comment "判断: …"`）、`差し戻し:` なら Todo に戻す（`status <ID> Todo --comment "差し戻し: …"`）。
> 利用者がいない・答えが無いときは In Review のまま次の `next` へ進む（催促しない。`summary` の「人の判断待ち」に滞留が出る）。
>
> **外からの反応**: 利用者との会話で、参加者・テスター・利用者の反応（使ってみた感想・不具合の報告・要望）を聞いたら、該当するイシューに**先頭 `フィードバック:`** を付けてコメントする（`フィードバック: 〈誰から・いつ・どの場面で〉 〈内容〉`）。該当が無ければ起票してからコメントする。
> `summary` の「外からの反応」に未応答のものがあれば、次の `next` の前に利用者に示して対応（方針のコメント・起票・状態変更）を決め、先頭語の無いコメントで応答を残す。

MCP の instructions（`internal/server/mcp.go`）では、ループの文の後に次の 1 行を足します。

> In Review（人の判断待ち）や未応答のフィードバック（コメント先頭が「フィードバック:」）があれば、次の next の前に利用者に示し、返答を先頭「判断:」「差し戻し:」のコメントに残して Done か Todo へ動かす（prompt「review」）。利用者から聞いた参加者・テスターの反応は先頭「フィードバック:」でコメントに残す。

prompt `loop` の本文（§6。loop の有無による切り替えは §8）では、1. の前に次の手順を足します。

> 0'. project_summary の「人の判断待ち」「外からの反応」に項目があり、利用者がこの会話にいるなら、先に prompt「review」の手順を行う（いなければ飛ばす）

同じく 4. を「set_status で Done にし …。利用者の判断が要るもの（仕様の解釈・見た目・方針）は Done にせず In Review にし、comment に判断してほしい点を書く」に改めます。

prompt **`review`** の全文です（`Title: 人の判断待ちと外からの反応を利用者に持ちかける`・引数は `project`）。

```
イシュー管理（looptrack）の「人の判断待ち」と「外からの反応」を利用者に持ちかけてください%s。

1. project_summary を呼び、「人の判断待ち（In Review）」と「外からの反応（未応答のフィードバック）」の一覧を得る。どちらも無ければ「判断待ちはありません」と伝えて止まる
2. In Review を滞留の長い順に 1 件ずつ、get_issue で本文・コメントを読み、利用者に次を示す:
   - 何を作ったか（変更の要点・場所）
   - 検証結果（verify の記録・受け入れ条件ごとの結果と確かめた方法）
   - 判断してほしい点（In Review にしたときのコメント）
3. 利用者の返答を add_comment で残す。了承・指示は先頭「判断: 」、やり直しは先頭「差し戻し: 」とし、利用者の言葉と次の方針を書く
4. 「判断:」なら set_status で Done（comment に検証結果）。「差し戻し:」なら set_status で Todo（comment に方針）。利用者が決めなかったものは In Review のまま次へ
5. 未応答のフィードバック（先頭「フィードバック:」のコメント）を 1 件ずつ利用者に示し、対応を決める: 既存イシューで直す（方針を add_comment）・新しく起票する（create_issue。元のイシューに起票した ID を add_comment）・対応しない（理由を add_comment）。どれも先頭語を付けないコメントで応答を残す（これで未応答から外れる）
6. 扱った件数（Done・Todo へ戻した・残した・フィードバックへの応答）を報告して止まる。この prompt の中では next を呼ばない
```

利用者がいないとき、`loop` は In Review とフィードバックを飛ばして `next` に進みます。In Review は `next` の候補にならないからです。§5-2 規則 2 のままです。
`review` が利用者のいないときに呼ばれたら、一覧だけ報告して止まります。状態は変えません。
CLI 側は `looptrack issue list --status "In Review"`・`summary`・`show` で足りるので、新しいサブコマンドは足しません。`skills/issue/SKILL.md`（kit/core）にも上の 2 段落を短く入れます。

#### 6. 外からの反応の先頭語の判定（C）

スキーマ・権限・画面には手を入れません。`comments` に列を足さず画面にもフォームを足しません。`deploy/grants.sql` の「comments / issue_events は SELECT・INSERT のみ」もそのまま保ちます。

**viewer はフィードバックを登録できません。** フィードバックは先頭に `フィードバック:` を付けた通常のコメントなので、書けるのは editor 以上だけです。`POST /issues/{id}/comments`・MCP `add_comment` の既存の権限で viewer は 403 のままです。
viewer 向けの入口（専用のコマンド・ツール・画面のフォーム・viewer に限ったコメント権限）は作りません。2026-09-18 の利用者の追加判断です。
参加者やテスターの反応は editor 以上の人（AI を使う開発者）が聞いてイシューに残します。

| 項目 | 決定 |
| -- | -- |
| 先頭語 | コメント本文の**先頭**が `フィードバック:` または `フィードバック：`（全角コロン）なら「フィードバック」。先頭の空白・改行は許さない（`LIKE` で引けるようにする。AI には先頭に書くよう指示する）。`判断:` / `差し戻し:`（B）も同じ規則だが、いまは判定に使わない（記録の形式だけ） |
| 置き場所 | Go は `internal/domain/leadword.go` の `LeadWord(content) string`（`"feedback"` / `"decision"` / `"sendback"` / `"digest"` / `""`。`"digest"` はセッション要約の印・§9-7）。例は `internal/domain/testdata/leadword.json` |
| 応答 | フィードバック F（`created_at` がある＝サーバで書かれたもの）より後に、**先頭語が「フィードバック」でも「セッション要約」でもないコメント**（seq が大きい。セッション要約は hook が自動で付けうる記録で、人の応答ではないので数えない。§9-7）か **状態変更**（`issue_events` kind `status`、`at` > F の `created_at`）があれば応答済み。コメントは editor 以上しか書けない（viewer はフィードバックも応答も書けない）ので、「editor 以上のコメント」の条件は役割を引かずに満たされる |
| 未応答のイシュー | 未応答の F を 1 件以上持つイシュー。**クローズ済みも含める**（反応は Done の後に来る）。期間では切らない（7 日で消えると放置が見えなくなる。応答 1 つで消えるので溜まらない） |
| 取り込み分 | `created_at` が NULL のコメント（取り込み）は対象外（先頭語の規約より前のもの） |

判定の SQL です。プロジェクト単位で 1 回引き、summary・list・board で共用します（`store.PendingFeedback(ctx, q, projectID)`）。

```sql
SELECT c.issue_id, c.seq, c.created_at, LEFT(c.content, 200) AS excerpt
  FROM comments c
  JOIN issues i ON i.id = c.issue_id
 WHERE i.project_id = ?
   AND c.created_at IS NOT NULL
   AND (c.content LIKE 'フィードバック:%' OR c.content LIKE 'フィードバック：%')
   AND NOT EXISTS (SELECT 1 FROM comments r
                    WHERE r.issue_id = c.issue_id AND r.seq > c.seq
                      AND r.content NOT LIKE 'フィードバック:%' AND r.content NOT LIKE 'フィードバック：%')
   AND NOT EXISTS (SELECT 1 FROM issue_events e
                    WHERE e.issue_id = c.issue_id AND e.kind = 'status' AND e.at > c.created_at)
 ORDER BY c.created_at;
```

`状態変更 + 同時コメント` はコメントの側でも応答になります。`LIKE` の照合順序は `utf8mb4_bin` です。
`REGEXP_LIKE` で先頭の空白を許す案は 8 倍遅かったので採りません（下の実測）。

判定の例（テストの最小集合）:

| # | コメント・イベントの並び | 未応答 |
| -- | -- | -- |
| 1. 未応答 | c1 `作業メモ` → c2 `フィードバック: テスター A（9/18）: 保存ボタンが見つからない` | c2（1 件） |
| 2. コメントで応答 | c1 `フィードバック: …` → c2 `EX-0090 で起票。ボタンを右上に移す` | なし |
| 3. 状態変更で応答 | c1 `フィードバック: …` → 状態変更 Done → Todo（コメントなし） | なし |
| 4. 重ねても外れない | c1 `フィードバック: A` → c2 `フィードバック：B`（全角） | c1・c2（2 件） |
| 5. 先頭でない | c1 ` フィードバック: …`（先頭が空白）・c2 `テスターのフィードバック: …` | なし（フィードバックと数えない） |
| 6. 応答の後の新しい反応 | c1 `フィードバック: A` → c2 `対応方針…` → c3 `フィードバック: B` | c3（1 件） |

`list --has-feedback` とボードの絞り込みは残します。先頭語で判定できるからです。

| 経路 | 形 |
| -- | -- |
| API | `GET /projects/{slug}/issues?has_feedback=1`。`has_feedback` を付けたら**既定でクローズ済みも含める**（`all` を付けたのと同じ。理由は上の「未応答のイシュー」）。項目に `feedback_pending`（未応答の件数）を付ける |
| CLI | `looptrack issue list --has-feedback`（他の絞り込みと併用可）。ファイルモードでは「API モードだけ」とエラー（ファイルモードの挙動は変えない） |
| ボード | `/projects/{slug}/board` の各項目に `feedback_pending` を足し、カードに「反応 N」の印、絞り込みに「未応答の反応」を足す（`static/render.js`。4 秒ごとの見直しで同じ SQL を 1 回引く）。詳細ドロワーのコメントは特別扱いしない（本文の先頭語がそのまま見える） |
| MCP | `list_issues` に `has_feedback` 引数 |

#### 7. summary の 3 層表示

CLI（API モード）の表示です。**ファイルモードの表示は変えません**。見出しは従来のままで、イベントもフィードバックもありません。

```
══ ① いまの周（AI の作業） ══
── 進行中（In Progress）──
…（従来の行）
── 着手可能（ready・上位 12 / 全 30 件）──
…

══ ② 人の判断待ち（In Review 6 件・48 時間超 2 件） ══
EX-0062   task  In Review  P2  3日4時間 [48h超]  共通のトークンレポート skill と…
EX-0077   task  In Review  P2  5時間             メリットの文面…

══ ③ 外からの反応（未応答のフィードバック 3 件・2 イシュー） ══
EX-0081   2026-09-18 14:02 から 2 件  テスター A（9/18）: 保存ボタンが見つからない…

未クローズ 40 件（bug 3 件）
（以下、トークン情報の未付与 → レポートの作成依頼 → 導入状態。§6 の順のまま）
```

| 項目 | 決定 |
| -- | -- |
| 見出し | `① いまの周（AI の作業）`・`② 人の判断待ち（In Review N 件・48 時間超 M 件）`・`③ 外からの反応（未応答のフィードバック N 件・K イシュー）`。該当が無い層も見出しと「該当なし」を出す（層があることを毎回見せる） |
| 既存項目の割り当て | 進行中・着手可能 → ①。レビュー待ち → ②。未クローズ・トークン関連・作成依頼・導入状態 → 層の外（末尾。現状の順） |
| 滞留 | In Review のイシューごとに、**最後に In Review になった時刻**: `issue_events` の `kind = 'status' AND detail.to = 'In Review'` または `kind = 'create' AND detail.status = 'In Review'` の最大の `at`（1 クエリ・GROUP BY）。イベントが無い（取り込み分）ときは frontmatter の `updated`。表示は `N日M時間` / `M時間` / `M分`。**48 時間超**に `[48h超]` の印（絵文字は使わない）。並びは滞留の長い順 |
| `--limit` | 従来どおり着手可能にだけ効く。② は全件（In Review は多くない）。③ は上位 `--limit` イシュー（古い未応答から）と総数 |
| JSON（REST・MCP 共通） | `in_review[]` の各項目に `review_since`（RFC 3339）・`review_hours`（小数 1 桁）・`review_stale`（48 時間超）・`review_age`（表示用の `N日M時間` 等。CLI と MCP の本文がサーバの同じ時刻で同じ文字列になるように）。直近の verify が MCP の自己申告なら `verify_self_reported: true`（無ければ省く。本文は行末に `  （直近の verify は MCP の自己申告）`）。新しいキー `feedback: {count（未応答の件数）, issue_count, issues: [{id, title, status, pending, first_at, excerpt（最初の未応答の 80 文字）}]}`。既存キーは変えない（古い CLI が読めるまま）。`counts` に `in_review_stale`・`feedback_pending` |
| MCP `project_summary` | 構造化結果は上の JSON。本文（text）は CLI と同じ 3 層の見出し（組み立ては Go 側で CLI と同じ文言。CLI の表示との一致をテストで確かめる） |
| SessionStart | 変更なし（`summary --limit 12 --agent …`、2 秒で打ち切り） |

2 秒の制限に収まる根拠です。いずれも読み取りだけで実測しました。

| 対象 | 方法 | 結果 |
| -- | -- | -- |
| summary 全体 | リモートのサーバに対して `summary --limit 12 --json` の所要時間を 3 回ずつ | 84 件のプロジェクトで 0.19〜0.23 秒・203 件で 0.18〜0.21 秒 |
| 参考: 本文つき全件（board。測った当時。いまの board は本文を含まない（§7）） | 同じ端末から `GET /projects/<slug>/board` | 84 件で 0.40 秒・203 件で 3.41 秒。**summary で本文・コメントを全件読んではいけない**（2 秒を超える）→ 上の SQL でコメントだけを引く |
| 3 層のための 2 クエリ | ローカルの MySQL 8.4（`deploy/dev/compose.yaml`）に使い捨ての DB を作り、1,000 イシュー・コメント 10,000 件（各約 3 KB・37 件に 1 件がフィードバック）・イベント 30,000 件を入れて計測 | 未応答フィードバック（`LIKE`）**17 ms**・同（`REGEXP_LIKE` で先頭の空白を許す案）140 ms・In Review の滞留 **7 ms** |

合わせて 0.2 秒 + 0.03 秒未満なので、2 秒の制限には十分な余裕があります。

#### 8. 横断の文書

kit README（§8 の元の定義）の core / loop の表に「効くループ」列を足します（① AI の作業・② 人の判断・③ 外からの反応）。

| 名前 | 効くループ |
| -- | -- |
| core: CLI・フック本体 | ①②③（`verify`・`list --status "In Review"`・`list --has-feedback`） |
| core: SessionStart `summary --agent` | ①②③（3 層の見出しを毎セッション注入する） |
| core: 鮮度ガード | ① |
| core: usage_hook | ①（計測。どの層の消費も記録する） |
| core: `skills/issue/SKILL.md` | ①②③（B・C の手順を含める） |
| core: 案内節 | — |
| loop: 出力規律・作業規律・引き継ぎ鮮度・iterate（イテレーション規律）・文脈の大きさの警告・記憶注入・背景プロセス検知 | ① |
| loop: 確認モード（task-mode） | ②（「確認して」で止めて人の判断を待つ） |
| サーバの prompt `review` / `loop`・guide（配布物ではない） | ②③ |

メリットの文面は README・AI-GUIDE §1・guide 冒頭に置きます。common.md 冒頭「このシステムで何が整うか」の 3 層の箇条書きは、この設計を実装した後に次の文へ差し替えました。
③ の入口が未実装という注記はそのとき外しています。common.md の箇条書きはこの引用と一字一句同じです（`TestMeritTextMatchesDesign`）。

> - **① AI の作業ループ（数分）**: AI が上の 1 周を自走する。イシューに「## 検証コマンド」を書くと、`verify` が手元で実行して結果をイシューに残し、閉じる前に機械が判定する（プロジェクトによっては成功していないと閉じられない）。
> - **② 人の判断のループ（数十分〜数時間）**: 人の判断が要るものは In Review に集まり、`summary` に滞留（48 時間超に印）が出る。AI は次の `next` の前に判断を持ちかけ（prompt `review`）、返答を `判断:` / `差し戻し:` で残して動かす。人は判断だけをする。
> - **③ 外からの反応のループ（数時間〜数週）**: 利用者・テスターから聞いた反応を AI が `フィードバック:` 付きのコメントでイシューに戻し、`summary` の「外からの反応」に未応答が並ぶ。応答（方針のコメント・起票・状態変更）で消える。

README・AI-GUIDE §1 には同じ 3 行を短くして置きます。AI-GUIDE の §1 は「30 秒」の節なので各 1 文です。
AI-GUIDE §2「ループ運用」には 5. の 2 段落（人の判断待ち・外からの反応）を足します。AI-GUIDE §3 の表と「閉じる」「探す」の例には `verify` と `list --has-feedback` を加えます。

#### 採らなかった案（まとめ）

| 案 | 理由 |
| -- | -- |
| `comments.kind`（`feedback` 種別）のマイグレーション・`feedback` コマンド・`add_feedback` | 反応を書くのは AI を使う開発者で、先頭語の規約で足りる。列を足すと append-only のテーブルに既定値の移行が要る |
| viewer にフィードバックだけ書かせる権限・画面のフィードバックフォーム・viewer 向けの入口 | 同上。「閲覧のみ」の原則（§1-1・§7）の例外を作らない。viewer はフィードバックを登録できない（2026-09-18 利用者の追加判断。入口は作らない） |
| サーバでの実行 | §1-3 の表 |
| 自己申告の verify を規則で数えない | §1-3 の表（`report_verify` は採用した。印を付けて規則では数える） |
| 版に `issues.version` を使う | §2-1（コメント・状態変更で進み、verify 自身で無効になる） |
| fail-fast・全文の出力・`IM_*` をそのまま渡す | §1-3 の表 |
| 先頭の空白を許す（`REGEXP_LIKE`） | 8 倍遅い。AI に先頭へ書かせれば足りる |
| フィードバックを 7 日で数えなくする | 放置が見えなくなる |
| `判断:` / `差し戻し:` を機械で判定して状態を自動で動かす | 状態は AI が `set_status` で明示的に動かす（誤判定で Done にしない）。「受け入れ条件のチェックと状態の連動」を採らなかったのと同じ理由 |

### 9-4. 下位がすべて完了した要件の検証と close

症状: ループの 1 周で閉じるのは着手したイシューだけなので、下位（設計・実装）が全部 Done になっても、traces 先の要件は誰にも
促されずに開いたまま残っていました。下位が全部 Done なのに要件が Todo のままという例が複数ありました。

判定は `domain.ClosableRequirements` / `ClosableFor` で行います。判定するのはサーバだけで、CLI と MCP は結果を表示するだけです。

| 項目 | 決定 |
| -- | -- |
| 下位 | traces でその要件を指すイシュー（型は問わない。大文字小文字を区別しない。`parent` は見ない） |
| 対象の要件 | `type: requirement` で状態が Backlog / Todo / In Progress。**In Review は除く**（人の判断待ちとして ② に出ている。二重に促さない）。閉じた要件も除く |
| 「完了」 | 下位が 1 件以上あり、**すべて閉じている（Done / Canceled）**うえで、**Done が 1 件以上** |
| Done と Canceled が混在 | 完了として扱う。Canceled は「作らないと決めた」下位で、残りの Done で受け入れ条件を満たしたかを要件側で検証すればよい（内訳 `Done 2 件・Canceled 1 件` を案内に出し、検証の手がかりにする） |
| 全部 Canceled | **対象外**。受け入れ条件を満たした根拠となる下位が 1 件も無く、「検証して close」を促すと誤って Done にされうる。要件を取り下げる（Canceled）か下位を起票し直すかは人の判断（guide に書く）。matrix の表には従来どおり `(Canceled)` で見える |

出す場所:

| 場所 | 内容 |
| -- | -- |
| close の応答（`POST /issues/{id}/status`・MCP `set_status`） | 開いていたイシューを閉じた（Done / Canceled）とき、そのイシューの traces 先で上の条件を満たした要件ごとに 1 行、`messages` の末尾に `要件 <ID> の下位がすべて完了しました（Done N 件…）。受け入れ条件を検証して close する: looptrack issue show <ID> で受け入れ条件を確かめ、looptrack issue close <ID> --comment "受け入れ条件の検証結果"（MCP は get_issue → set_status で Done と comment）`。構造化結果に `requirements_ready: [{requirement, children, done, canceled, command, message}]`（対象が無ければキーごと省く）。**`messages` に入れるので、この変更より前の CLI でも表示される**。閉じた状態どうしの変更（Done → Canceled）では出さない |
| matrix（API モードの `?format=md`・MCP `get_matrix`・`looptrack issue matrix`） | ファイルモードと同じ表・警告（`domain.BuildMatrixMarkdown`。比較テストの対象のまま）の**後に**節 `## ⚠️ 下位がすべて完了したのに開いている要件（N 件）` を足す（0 件なら「（なし）」。要件が 1 件も無いプロジェクトでは足さない）。行は `- <ID>(<状態>) <タイトル> — 下位 <内訳>: <下位の ID> → \`<close のコマンド>\``。JSON に `requirements_ready`。**ファイルモードの matrix.md は変えない**（CLI の比較テストはこの節を除いて突き合わせる） |
| summary の ①（REST・MCP `project_summary`・`looptrack hook summary`） | ① の末尾（着手可能の後）に `── 下位がすべて完了した要件（検証して close・N 件） ──` と上位 `limit` 件（要件の ID 順。行は `<ID> <タイトル>（<内訳>）→ <close のコマンド>`）、超えた分は `…ほか N 件（looptrack issue matrix）`。**対象が無ければ節ごと出さない**（SessionStart の注入を増やさない）。JSON に `requirements_ready`（上位 limit 件）と `requirements_ready_total`。CLI は `requirements_ready_total` が無い（古いサーバ）か 0 なら従来どおり |
| guide（`common.md`）・MCP instructions・prompt `loop` | ループの 1 周の「完了」に、応答の案内が出たら次の `next` の前に要件の受け入れ条件を検証して close する手順を足す |

採らなかった案:

- 下位の最後の close で要件を自動で Done にする。要件の受け入れ条件は下位の総和とは限りません。検証は AI が行って記録を残します。
- `next` が要件を優先して返す。着手の順序を変えると ready の意味が変わります。応答・summary・matrix で促せば足ります。
- CLI 側で判定する。CLI と MCP で結果が割れますし、古い CLI にも届きません。

### 9-5. トークン計測

イシュー操作をきっかけに、コーディング AI のトークン消費をサーバへ貯めます。
これまではプロジェクトごとの hook が手元のテキスト（CSV）に貯めていました。それを置き換えて全プロジェクトで使います。
**Claude Code 専用にはしません**。Codex などほかのコーディング AI でも使えるようにという利用者の要望（2026-09-18）があったからです。

#### 汎用性のための層分け

| 層 | 内容 | AI ごとの差 |
| -- | -- | -- |
| サーバ（テーブル・API・集計・ルール） | どの AI かを知らない。`client` の列で区別するだけ | なし |
| 送信の経路 ① **CLI 内蔵** | CLI の変更操作（`new` / `push` / `comment` / `status` / `close` / 着手した `next` / `verify` / 担当が変わった `assign`）が成功したら、その場でスナップショットを送る。**フックの無い AI でも、CLI を使うだけで付く** | なし（下のアダプタがセッションを見つけられれば） |
| 送信の経路 ② フック | MCP 経由の操作と、ターン終了・セッション終了を拾う。AI ごとの仕組みに合わせる | 下の「各 AI のフック」。無い AI・トークンの記録を読めない AI は ① と ③ だけ |
| 送信の経路 ③ **応答での指示** | トークン情報の無い操作に、サーバが応答で `looptrack issue usage attach <ID>` を実行するよう返す（CLI・MCP のどちらの応答にも）。ツールの出力を読める AI ならどれでも回収できる | なし |
| 収集（アダプタ） | AI の会話記録を読んで共通の形にする。`internal/client/usagesnap` に AI ごとのアダプタを置く | Claude Code: `~/.claude/projects/<slug>/<session>.jsonl` の `usage`。Codex: `~/.codex/sessions/年/月/日/rollout-*.jsonl` の `token_count`（置き場は環境変数で変わる。下の「会話記録の置き場」。`total_token_usage` は累計。`session_meta` に `id`・`cwd`）。どちらも 2026-09-18 にこの Mac の実物で形を確認。GitHub Copilot: 利用者が有効にした OpenTelemetry のファイル出力（JSON Lines）の `chat` / `invoke_agent` スパンの `gen_ai.usage.*`（Copilot CLI 1.0.86 の実物で 2026-09-19 に確認。出力先は `$COPILOT_HOME/otel/` の下に限る。下の「Copilot のトークン」） |

**会話記録の置き場**: Claude Code と Codex は設定の置き場を環境変数で変えられるので、クライアントは次のとおり解決します。
解決は `internal/client/agentdirs` の 1 か所で、会話記録の探索（`usagesnap` の `claudeFindTranscript`・`codexFindTranscript`）・
auto-memory の引き継ぎ（hook `stop-handoff-freshness` が見る `MEMORY.md`）・セッション要約のパスの手がかり（`pathhint` の `machine_local` の自動追加）が同じ関数を呼びます。
置き場の既定値（`~/.claude`・`~/.codex`）を呼ぶ側に直書きしません。

| AI | 環境変数 | 会話記録 | auto-memory |
| -- | -- | -- | -- |
| Claude Code | `CLAUDE_CONFIG_DIR`（無い・空白だけなら `~/.claude`） | `<設定のディレクトリ>/projects/<slug>/<session>.jsonl`。サブエージェントは同じディレクトリの `<session>/subagents/*.jsonl` | `<設定のディレクトリ>/projects/<slug>/memory/MEMORY.md` |
| Codex | `CODEX_HOME`（無い・空白だけなら `~/.codex`） | `<設定のディレクトリ>/sessions/年/月/日/rollout-*.jsonl` | なし |

- 環境変数は CLI や hook が受け取った環境から読みます。hook の入力に `transcript_path` が来る経路はそのパスを使い、環境変数からセッション ID だけが分かる経路（CLI の変更操作の後の自動送信）がこの解決で会話記録を探します。
- `pathhint` は、既定の置き場と環境変数で変えた置き場の**どちらも実在すれば両方**を `machine_local` に入れます（置き場を変える前の記録が残っていることがあるため）。探索（`usagesnap`・auto-memory）は、環境変数があればそちらだけを見ます。
- `HOME` も環境変数も無く置き場を決められないときは、会話記録の探索は探さずに「見つからない」を返し、auto-memory は実在しない相対のパスになって「ありません」と出ます。

各 AI のフックは 2026-09-18 に公式文書で確認しました。
フックで「きっかけ」を取れることと、会話記録から「トークン」を読めることは別の話です。両方がそろって初めて ② が使えます。

| AI | ツール実行後 | MCP の操作 | ターン終了 / セッション終了 | 入力にセッション ID・会話記録の場所 | トークンの記録 |
| -- | -- | -- | -- | -- | -- |
| Claude Code | PostToolUse | 拾える（`mcp__<server>__<tool>`） | Stop / SessionEnd | あり | 会話記録の `usage`（実物で確認） |
| Codex | PostToolUse（既定で有効。`.codex/hooks.json` か `config.toml` の `[hooks]`） | 拾える | Stop / SessionEnd | あり（`tool_use_id` も） | 会話記録の `token_count`（実物で確認。内訳は実装時に新しい記録で確かめる） |
| Gemini CLI | AfterTool（`.gemini/settings.json`） | 拾える（`mcp_<server>_<tool>`） | AfterAgent / SessionEnd | あり | 未確認（会話記録の形を実装時に確かめる） |
| Cursor | postToolUse・afterShellExecution・afterMCPExecution（`hooks.json`） | 拾える | stop / sessionEnd | `conversation_id`・`transcript_path`（有効時） | **文書に無い**（フックにも会話記録にも使用量の記載なし）→ きっかけは取れるがトークンは付けられない見込み |
| GitHub Copilot（VS Code のエージェントモード・Copilot CLI。2026-09-18 に文書で確認し、同日の再調査（ソース・changelog）で直した） | `.github/hooks/*.json`（両方が読む）。CLI は camelCase の `postToolUse`、PascalCase の `PostToolUse` なら VS Code 互換の形式。VS Code は PascalCase の 8 イベント。**出力の形が違う**: CLI はトップレベル（`additionalContext`・`permissionDecision`・`decision`）、VS Code は `hookSpecificOutput`（Stop の `decision` も）→ kit は両方に置く（kit/README.ja.md「Copilot での対応」） | 拾える見込み。**VS Code は matcher を無視する**（全ツールで呼ぶ）。CLI の MCP のツール名は `<サーバ>-<ツール>`（`mcp__.*` に合わない）→ hook の中でツール名を見る（`looptrack hook usage --agent copilot` も中で絞る） | CLI: `agentStop` / `sessionEnd`。VS Code: `Stop`（SessionEnd は無い） | CLI の camelCase は `sessionId`・`cwd`（`agentStop` に `transcriptPath`）、PascalCase と VS Code は `session_id`・`transcript_path`（任意）。CLI はシェルに `COPILOT_AGENT_SESSION_ID` を渡す。VS Code はシェルに ID を渡さない（下の「Copilot のセッション ID」） | **利用者が OpenTelemetry のファイル出力を有効にしたときだけ読める**（既定で無効）。CLI は `COPILOT_OTEL_FILE_EXPORTER_PATH`、VS Code は設定 `github.copilot.chat.otel.outfile`（`exporterType: "file"`）で JSON Lines に書く。**出力先は `$COPILOT_HOME/otel/`（無ければ `~/.copilot/otel/`）の下に限る**（CLI は出力先を hook にもシェルにも渡さない）。`gen_ai.usage.*` と `gen_ai.conversation.id`（＝ hook の入力のセッション ID。CLI 1.0.86 の実物で確認）。会話記録 `~/.copilot/session-state/<ID>/events.jsonl` は非公開の形式なので読まない。下の「Copilot のトークン」 |
| Cline・Windsurf（Cascade）・opencode | それぞれ PostToolUse 相当あり（opencode はプラグインの `tool.execute.after`） | — | — | — | 未確認 |

フックの入力の形は Claude Code・Codex・Gemini CLI でほぼ同じです（`session_id`・`transcript_path`・`tool_name`・`tool_input`・`tool_response`）。
トークン情報の hook は 1 本にして、項目名の違いだけを吸収します。

アダプタが返せない項目は 0 / NULL にします（サブエージェントの別・読み書き量・関与の指標）。
AI を足すときに要るのはアダプタ 1 つと、あればフックの配線だけです。

#### 前提（実測で確かめた事実）

| 事実 | 設計への影響 |
| -- | -- |
| トークンの実測値は Claude Code の会話記録（`~/.claude/projects/<slug>/<session>.jsonl` の assistant 行の `usage`）にしか無い。サーバも MCP のツールも知り得ない | 送るのはクライアント側（フック） |
| ツールの実行中、**そのツールを呼んだ応答は使用量つきで既に会話記録に書かれている**（Bash から自分の呼び出しを検索して確認） | CLI の操作中・PostToolUse のどちらの時点の累計にも、その操作自体の消費が入る |
| Claude Code のフックの入力（stdin の JSON）に `session_id`・`transcript_path`・`tool_name`・`tool_input`・`tool_response` がある。Bash には `CLAUDE_CODE_SESSION_ID` が渡る | フックは会話記録の場所をそのまま取れる。CLI は環境変数のセッション ID から場所を引ける。MCP の操作はフックで拾う |
| Codex はシェルのコマンドに `CODEX_THREAD_ID`（会話記録のファイル名・`session_meta.id` と同じスレッド ID）を渡す。新しい版は `CODEX_SESSION_ID`（サブエージェントも共有する親の会話の ID）も渡す（ソースで確認。下の「Codex のセッション ID」） | CLI は環境変数で Codex の会話を特定できる。会話記録を推測で探す必要はない |
| Codex は会話記録に累計の `token_count` を書く。フック（PostToolUse・Stop・SessionEnd。MCP の操作も対象・既定で有効）は Claude Code とほぼ同じ形（公式文書） | Codex も Claude Code と同じ 3 経路が使える |
| 1 回の応答は内容ブロックごとに複数行（同じ `message.id`・同じ `usage`）。サブエージェントは `<session>/subagents/agent-*.jsonl` の別ファイル | **`message.id` 単位で 1 回だけ数え**、subagents/ も読む |
| モデルは応答ごとに記録され、セッション途中で変わる。キャッシュ作成は 1 時間 / 5 分の別がある | モデル別の内訳を持つ（費用換算を後から足せる） |
| 再開したセッションは新しいセッション ID になるが、前の履歴（使用量つき）を複製して持つ | 累計は会話の中で単調に増える。会話 ID で束ねれば二重に数えない |
| Codex は `thread/revert`（巻き戻し）で、同じスレッドに `rollout-<時刻>-<スレッド ID>_<別の ID>.jsonl` の新しいファイルを作り、`total_token_usage` を 0 から数え直す（`session_meta.id` は同じ。openai/codex の rollout のソースで確認。以前はデスクトップが続けるときの名前と書いていたが、誤り） | Codex のアダプタは同じスレッドのファイルを全部古い順に読み、ファイルごとの最後の累計を足す（複製された同じ時刻・同じ合計の `token_count` は二度数えない）。応答数は合計が増えた `token_count` の数（新しい版は assistant の `message` を最終回答にしか書かない）。サブエージェント（guardian など）は別のスレッド ID で、本体に入れない |
| Codex は古い rollout を背景で `rollout-*.jsonl.zst` に圧縮する（openai/codex の `rollout/src/compression.rs`）。`session_meta` は圧縮の中にあり、zstd を伸ばさないと読めない | zstd の依存は足さない（利用者の判断・2026-10-25）。探索（`codexFindTranscript`・`codexThreadFiles`）は `.jsonl` だけを会話記録として扱い、圧縮済みは累計に入れない。**黙って見落とさない**: `usagesnap.CodexUnreadRollouts` が同じスレッドの `.jsonl.zst`（`_<別の ID>` 付きを含む。ファイル名のスレッド ID で選ぶ）を返し、CLI の `usage attach` は件数を標準エラーに 1 行出し（変更操作の後の自動の送信は `LOOPTRACK_USAGE_DEBUG` のときだけ）、付与の hook は debug に出す。スナップショット（payload）には載せない（サーバの形と golden を変えないため）。圧縮済みの分だけトークンが少なく数えられる。会話記録の搬送（§9-8）が運ばないファイルの件数も同じ関数で数える |
| Codex の人の指示は、旧形式では `event_msg` の `user_message`（`payload.message` が本文）。新しい版（デスクトップ 26.915・codex-cli 0.155 で確認）は `user_message` を書かず、`event_msg` の `item_completed`（`payload.item.type` が `UserMessage`・本文は `item.content` の `type: text` の `text`・`payload.turn_id` がターン）に書く。同じ指示は `response_item` の `message`（`role: user`・`internal_chat_message_metadata_passthrough.content_item_kinds` が `user.text`）にもあるが、`role: user` には AGENTS.md・`environment_context`・`turn_aborted` などの差し込みも混ざる。ターンは `task_started` 〜 `task_complete` / `turn_aborted` | Codex のアダプタは両方の形を人の指示として読み（同じ指示が両方にあれば 1 回）、`role: user` の `message` は使わない。区間・関与の指標・「レポート対象外」の判定・会話 ID（最初の指示の時刻 + MD5）を Claude Code と同じ規則で作る。実行中のターンに届いた 2 件目の指示は割込。区間の終わりは最後の応答（合計が増えた `token_count` か assistant の `message`）。区間ごとの消費はその区間に増えた累計（和は会話の累計と一致。一致しなければ最後の区間にまとめる）。新しい版の会話は、それまで会話 ID がスレッド ID の先頭 8 桁だった（UUIDv7 のため約 65 秒以内に始めたスレッドどうしで重なる） |

#### 記録の単位と保存の方針

| 項目 | 決定 | 理由 |
| -- | -- | -- |
| 単位 | **スナップショット**＝ある時点の「会話の累計」1 件。イシュー操作ごと・ターン終了（間引き）・セッション終了で送る | 差分を送ると、1 件の欠落・重複がそのまま誤差になる。累計なら欠けても次の 1 件で追いつく |
| 差分と帰属 | **保存しない。問い合わせのときに計算する** | 帰属の規則を後から直しても、データを作り直さずに済む |
| 追記のみ | `usage_snapshots` は SELECT・INSERT のみ（`deploy/grants.sql`。comments / issue_events と同じ。台帳 `usage_reports` も同じ） | 実績の改ざん・取り違えを DB 権限でも防ぐ |
| 指示文 | **既定では送らない**。区間ごとの数値（開始時刻・種別・待ち分・所要分・トークン）だけ送る。先頭 44 文字の作業名（区間の `label`）を送るのは、`projects.rules` の `usage.send_prompts: true` と利用者の環境変数 `LOOPTRACK_USAGE_SEND_PROMPTS`（`0` で止める。`1`・未設定はルールに従う）の**両方が許すときだけ**。CLI・フックはルールを `POST /usage` の応答の `send_prompts` で知って手元に覚え（looptrack の置き場の `usage-send-prompts/`・呼び出しは増やさない）、次の送信から従う。覚えていない（最初の 1 件・古いサーバ）ときは送らない。サーバも、許さないプロジェクトに届いた `label` は保存しない | 顧客情報・未修正の脆弱性が指示文に混ざる |

#### テーブル `usage_snapshots`（マイグレーション 0003）

| 列 | 内容 |
| -- | -- |
| `id` / `project_id` / `user_id` / `token_id` / `received_at` | 受け取った側の情報 |
| `attempted_at`（マイグレーション 0005） | 送り損ねて手元に退避し、後で再送したスナップショットだけが持つ「最初に送ろうとした時刻」（サーバの時計）。クライアントが付ける `resend_delay_sec`（退避してから再送するまでの経過秒。0〜8 日）を `received_at` から引いた値。再送でなければ NULL |
| `issue_status`（32） | 受け取った時点のイシューの状態（サーバが埋める）。stop / session_end の区間を「直前に操作した未クローズのイシュー」へ寄せる判定に使う |
| `client`（32）・`client_version` | `claude-code` / `codex` / `copilot` / `other`。集計は AI をまたいで合算でき、内訳も出せる |
| `session_id`（128）・`conversation_id`（64） | 会話 ID は「最初の人間の指示の時刻（現地・秒）+ 内容の MD5 先頭 6 桁」（導入前の hook と同じ。再開しても変わらない）。人間の指示が無ければセッション ID の先頭 8 桁。Claude Code のブロックの並びの発言（下の `segments`）は会話 ID に使わない。以前は区間にしておらず、使うと送信済みのスナップショットと会話 ID が変わって累計を数え直すため |
| `trigger_kind` | `issue_op` / `stop` / `session_end` / `manual` / `import` |
| `issue_id`・`op` | `issue_op` のときの対象と操作（`create` / `update` / `comment` / `status`。issue_events.kind と同じ語）。それ以外は NULL |
| `via` | その操作の経路（`cli` / `mcp`） |
| `at` | 会話記録の最後の時刻（クライアント側・UTC） |
| `main_input` `main_cache_create` `main_cache_read` `main_output` `sub_input` `sub_cache_create` `sub_cache_read` `sub_output` | 累計（BIGINT）。本体とサブエージェント。Codex は `input_tokens − cached_input_tokens` → input、`cached_input_tokens` → cache_read、`output_tokens` → output（推論分 `reasoning_output_tokens` は `by_model` に内訳で持つ）、cache_create とサブは 0 |
| `responses` `sub_responses` | 応答数（`message.id` の一意数） |
| `by_model`（JSON） | モデル → 4 種のトークン・応答数・キャッシュ作成の 1 時間 / 5 分の別 |
| `io`（JSON） | 読込回数・行数・KB、PDF / 画像の回数・KB、編集回数・追加行・削除行・書込 KB |
| `human`（JSON） | 純指示数・自動再開数・割込数・待ち中央値分・待ち 5 分以内率・長時間中断数・AI 作業分 |
| `segments`（JSON・NULL 可） | 区間（人間の指示ごと）の数値の一覧。Claude Code の人の発言は content が文字列の行と、ブロックの並びの行（画像つき・system-reminder つき）の両方を 1 区間にする。`tool_result` を含む並び（質問の画面の回答）と system-reminder だけの並びは区間にしない。**`stop` / `session_end` のときだけ**送る（毎回送ると重い。会話の最後の 1 件を使えば足りる） |
| `branch` `branches`（JSON）`cwd_name` | ブランチ（最終と観測した全部。記録に無い AI は送信時の `git rev-parse`）、作業ディレクトリ名 |
| `dedupe_key`（CHAR(64)・UNIQUE） | 下記 |

冪等: `dedupe_key` = SHA-256（`session_id` + 操作の識別）です。
操作の識別にはフックの入力の `tool_use_id` を使います。無ければ `trigger_kind`・`issue_id`・`op`・応答数・合計トークンです。
同じキーの再送は `INSERT IGNORE` で 200（`duplicate: true`）を返します。スプールからの再送や Stop の多重起動で件数は増えません。

#### 差分と帰属（問い合わせ時の計算）

1. 会話 ID ごとにスナップショットを累計の合計の昇順に並べます（同値なら `at`・`id` の順）。
2. 隣り合う 2 件の差を「区間の消費」とします（会話の最初の 1 件は 0 からの差）。差が負になる行は巻き戻った枝なので 0 として捨て、件数を「不整合」として返します。
3. **区間はその区間を閉じたスナップショットのイシューに帰属させます**。起票の前の調査は起票したイシューへ、コメント・状態変更の前の作業はそのイシューへ入ります。
4. `stop` / `session_end` で閉じた区間はその会話で直前に操作したイシューが未クローズならそこへ入れます。そうでなければ未帰属です。
5. 1 回の応答で複数のイシューを操作した場合（並列のツール呼び出し）は累計が同じなので、2 件目以降の差は 0 になって先に届いた 1 件に寄ります。

「作業中のイシューを In Progress で宣言させる」方式は採りません。宣言を忘れるとそのまま未帰属になります。しかも MCP の操作ではセッション ID が取れないので、宣言と区間を結べません。

#### イベントとの突き合わせ（付与漏れの検知）

`issue_events` は追記のみで後から印を付けられないので、**結合で判定します**。
同じイシュー・同じ利用者のスナップショットのうち、`COALESCE(attempted_at, received_at)` がイベントの `at` 以後 10 分以内のものがあれば「付与済み」です。
再送のスナップショットは届いた時刻を使わずに最初に送ろうとした時刻で見るので、送信に失敗して 10 分を過ぎてから再送が届いても元の操作に付きます。
`trigger` は `issue_op` のままで、`manual` のように上限を外すことはしません。外すと、元の操作より後の同じイシューの別の操作まで付与済みに見えるためです。
経過秒はクライアント自身の時計どうしの差なので、サーバとクライアントの時計のずれに左右されません。`resend_delay_sec` を付けない古いクライアントの再送は従来どおり届いた時刻で見ます。
イベントの後に届いた `manual`（`usage attach` による回収）も、10 分を過ぎていても付与済みとします。回収すれば一覧と summary から消えます。
対象は変更操作です。`kind` が `usage.Ops` = `create` / `update` / `comment` / `status` / `verify` / `assign` のもので、サーバが受け付ける `op` と同じ一覧です。`rule_override` は同時の変更に付随するので数えません。
突き合わせに使うので、`usage_snapshots.received_at` にはサーバの時計の値を入れます（`issue_events.at` と同じ。DB の既定値は使いません）。

| イベント | 扱い |
| -- | -- |
| `via = mcp` | 対象（AI からの操作） |
| `via = mcp` かつ `detail.agent` が計測を利用者が有効にしたときだけ測れる AI（`copilot`） | その利用者のその AI（`client = copilot`）のスナップショットが、同じプロジェクトに操作の 7 日前から操作の 10 分後までに届いていれば**対象**、無ければ**対象外**（付けようがない。下の「Copilot のトークン」） |
| `via = cli` かつ `session_id` あり | 対象（Claude Code の Bash から入る） |
| `via = cli` かつ `detail.agent` が計測の任意な AI（`copilot`） | 計測を有効にしていない利用者（直近 7 日に `client = copilot` のスナップショットが無い）なら**対象外**、有効なら対象（Copilot CLI は `session_id` あり、VS Code は無し。`humans` には数えない） |
| `detail.session_kind = host`（経路は問わない） | **対象外**（器のセッション ID。会話記録と結び付かないので付けようがない。`humans` にも数えない。下の「器のセッション ID」） |
| `via = cli` かつ `session_id` なし・`detail.agent` なし | **対象外**（人がターミナルから打った操作。`humans` に数える） |
| `via = web` / `import` / `admin`、`kind = import` | 対象外 |

claude.ai のコネクタのようにフックを置けないクライアントからの MCP 操作は、必ず未付与になります。回収もできません。件数が問題になったら OAuth クライアント単位で対象外にします。
Codex のシェルから打った CLI は `CODEX_THREAD_ID` を `X-Looptrack-Session` に載せるので、AI の操作として対象になります。以前はこれを読んでいなかったので「人の操作」として対象外でした。

既知の限界があります。同じ応答の中で同じイシューに同じ操作を 2 回すると（1 つの Bash で `comment` を 2 回など）、2 回目のスナップショットは累計が同じなので重複として捨てられます。
その結果、2 回目の操作は未付与に数えられます。これは `usage attach` で回収できます。

| 出し先 | 内容 |
| -- | -- |
| `GET /projects/{slug}/usage/coverage?days=&mine=` | 期間（既定 30 日・1〜366）の AI 操作の数（`target`）・付与済み（`attached`）・未付与（`missing_count`・`missing[]` に イシュー・操作・経路・時刻・利用者）・充足率（`rate`。対象 0 件は null）・対象外の人の操作の数（`humans`）・未付与のイシュー（`issues`）。`mine=1` で呼び出した利用者の操作だけ。閲覧権限で読める |
| CLI | `looptrack issue usage missing [--days N] [--all-users] [--json]`（既定は自分の操作だけ） |
| MCP | `usage_missing`（`days`・`all_users`） |
| SessionStart | `summary`（API と CLI）と MCP の `project_summary` の末尾に「トークン情報の未付与 N 件（直近 7 日・あなたの AI 操作・ID…）。回収: イシューごとに `looptrack issue usage attach <ID>`」。**呼び出した利用者の分だけ**（summary はセッション開始時に呼ぶので、前のセッションの分は会話では絞れない。利用者で絞る） |

#### 器のセッション ID

デスクトップ版の窓（器）によっては、Bash に `CLAUDE_CODE_SESSION_ID` が渡りません。渡るのは `CLAUDE_CODE_HOST_SESSION_ID`（その窓を通して一定の ID）だけです。
実測では上位のセッションのプロセスはすべて器の ID だけを持っていました。両方を持つのは子のエージェントの Bash だけです。
一方、2026-09-28 のデスクトップ版の器の窓（Claude Code 2.1.281）では、上位のセッションの Bash にも両方が渡っていました。確かめたのは名前と長さだけです。渡るかどうかは版や窓で変わります。
この ID は並行するセッションを見分けるには足ります。同じ利用者の別の窓は別の値になるからです。
それでも会話記録（`~/.claude/projects/*/<セッション ID>.jsonl`）のファイル名とは一致しません。実測では器の ID は 42 文字で対応するファイルが無く、`CLAUDE_CODE_SESSION_ID` は 36 文字でファイルがありました。

| 論点 | 決定 |
| -- | -- |
| `X-Looptrack-Session` に載せるか | **載せる**。セッションを見分けるのが目的で、そのためには足りる（§1-3「送るヘッダ」の読み取り順の 4 番目） |
| トークン情報を引くのに使うか | **使わない**（`usagesnap.Detect` は読まない。引けるファイルが無い） |
| 付与の対象（付与の指示・`usage.require_on_close`・未付与の検知）にするか | **しない**。クライアントが `X-Looptrack-Session-Kind: host` を添えて「この ID は会話記録と結び付かない」と伝え、サーバは `service.UsageTarget` で対象から外し、`issue_events.detail.session_kind` に残して `store.UsageCoverage`（未付与の一覧・充足率・`summary`）からも外す。`humans`（人の操作）にも数えない（計測を有効にしていない利用者の Copilot の操作と同じ扱い） |
| 判定を経路（CLI / MCP）で絞るか | **絞らない**。印は「送ってきた経路」ではなく「そのセッション ID の種類」を表すので、判定の根拠は `session_kind` だけにする（`internal/server/mcp.go` の `mcpCallOf` も REST の `actor` と同じ判定でこのヘッダを読み、`service.UsageTarget` と `store.usageHostSessionCond` は経路で絞らない）。規則を 1 か所に置くため。**ただし `Mcp-Session-Id` の接続 ID を代用したとき（`mcp-conn:`）には印を付けない**（サーバが発行した値で、器かどうかとは関係が無い） |
| MCP 経路で印を送るか | **送らない**。`setupwiz.MCPConfigs` が配る接続設定には `X-Looptrack-Project` だけを入れ、`X-Looptrack-Session` も `X-Looptrack-Session-Kind` も入れない（`internal/setupwiz/mcpconfig_test.go` の `TestMCPConfigsOmitSessionHeaders` が固定する）。**器の窓からの MCP の変更操作は付与の対象のままで、実際に付与される**ので、印は要らない。MCP の操作の付与は PostToolUse の hook（下の「送信の経路」の ②）が hook の入力（stdin）の `session_id` と `transcript_path` で会話記録を引いて行うので、Bash の環境変数（器の ID か会話の ID か）に依存しない。実測（2026-09-28・デスクトップ版の器の窓・Claude Code 2.1.281）: MCP の `add_comment` で 1 件コメントすると、`looptrack issue usage missing --days 1 --json` は前が対象 226・付与済み 226・未付与 0、後が対象 227・付与済み 227・未付与 0 で、そのコメントのイベントには `claude-code` の付与（区間の計 164,034 トークン）が付いた。**ここで器の印を付けると、付与できている操作まで対象から外してしまう**。合鍵（§6「セッションの見分け方」）も同じ理由で種類を送らない（hook は入力の `session_id` だけを送り、環境変数には倒さない） |
| セッション系のヘッダを MCP の接続設定に入れるか | **入れない**。接続設定の `headers` の値に書いた `${CLAUDE_CODE_SESSION_ID}` は Claude Code が展開して送るが、Claude Code の本体のプロセスは自分のセッション ID を環境に持たない。展開されるのは起動元から継承した値で、端末から普通に起動すれば空、入れ子で起動すれば親のセッションの ID になる（実測: 2026-09-21。起動側・子の hook・届いたヘッダの 3 つの値をハッシュの先頭で比べ、届いたヘッダは親の値と一致し、子自身の ID とは一致しなかった）。したがってヘッダでは会話ごとの値を送れず、入れると別のセッションの ID を名乗ることになる。MCP のセッションは、ヘッダが無ければ合鍵（PreToolUse の hook が呼び出しの直前に届ける会話のセッション ID。Claude Code だけ）で、それも無ければ接続 ID（`mcp-conn:`）で見分ける（§6「接続してきた AI の判定（clientInfo）」の「セッションの見分け方」） |
| 古い CLI・古いサーバ | **黙って悪くならない**。印を送らない古い CLI の操作は今までどおり対象になり、印を読まない古いサーバはヘッダを読み捨てるだけで 400 にはならない。サーバは知らない種類の値も読み捨てる（＝会話のセッション ID として扱う） |

`CLAUDE_CODE_REMOTE_SESSION_ID` の判断（「クラウド版の AI」）との関係: どちらも「会話記録と結び付かない ID」という同じ形の問題ですが、採った手当ては違います。
`CLAUDE_CODE_REMOTE_SESSION_ID` は読みません（`X-Looptrack-Session` に載せません）。クラウド版では `CLAUDE_CODE_SESSION_ID` が渡る見込みです。
載せてもセッションを見分ける利点は無く、付与の対象になるという害だけが残ります。
器の ID は載せたうえで付与の対象から外します。`CLAUDE_CODE_SESSION_ID` が渡らないことが実測で分かっている窓だからです。
これを載せないと並行するセッションをまったく見分けられなくなります。つまり載せる利点が実際にあります。
**判断の基準は同じ**で、トークン情報を付けられない ID を付与の対象にしません。違うのは「その ID を載せる利点があるか」だけです。

判断の依頼でも器の ID は会話の ID と一致しません。器の ID の依頼にはプロンプトで答えても記録できず、受信箱で答えても回答は hook に届きません。
届けは依頼者のセッションで照合し、hook は会話のセッション ID で引くからです。器の ID だけが渡る窓は 2026-09-28 より前の版でしか観測されていないので、届けるための結び直しは作りません（§9-12「プロンプトでの回答（経路 prompt）」）。

テストは次のとおりです。

- `internal/server/hostsession_test.go`: 環境変数 4 通り × 送るヘッダ・付与の対象・会話記録の表を、送る側 `session.Detect` と受け取る側 `actor` / `service.UsageTarget` と
  `usagesnap.Detect` でまとめて判定します。
- `internal/server/usage_coverage_test.go` の `TestUsageHostSessionNotTarget`: 指示・充足率・`summary`・`usage.require_on_close`・古い CLI。
- `internal/client/session/session_test.go`・golden `internal/clitest/testdata/golden/headers/claude-code-host.golden`。
- `internal/server/sessionkind_test.go`（DB 無しで走ります）: 印 `host` を表す 3 つの定数 `session.KindHost` / `service.SessionKindHost` / `store.SessionKindHost` が一致すること・
  `mcpCallOf` が REST の `actor` と同じにヘッダを読み、接続 ID の代用には印を付けないこと・`UsageTarget` が経路によらず印で外すこと。
- `internal/setupwiz/mcpconfig_test.go` の `TestMCPConfigsOmitSessionHeaders`（DB 無しで走ります）: `setupwiz.MCPConfigs` の全設定に `X-Looptrack-Session` / `X-Looptrack-Session-Kind` が無いこと。
  対照として `X-Looptrack-Project` があることも同じテストで確かめます。

3 つの定数は `store` が `service` を参照できない都合で別々に定義されています。この都合で以前は値のずれが DB の要るテストでしか見つからず、DB 無しの検査はすべて緑のままでした。

#### Codex のセッション ID

CLI の操作を「AI の操作」と判定する根拠は `X-Looptrack-Session` です（上の表）。Codex では次の環境変数から得ます。2026-09-18 に確かめました。

| 変数 | 中身 | 入った版 | 根拠 |
| -- | -- | -- | -- |
| `CODEX_THREAD_ID` | そのスレッド（会話）の ID。会話記録 `rollout-<時刻>-<ID>.jsonl` のファイル名と `session_meta.id` に一致 | 2026-02（openai/codex #10096） | `codex-rs/core/src/exec_env.rs`（shell ツール・unified exec・利用者の `!` コマンドに注入。`shell_environment_policy` の `include_only` でも消えない）。この Mac の Codex.app 同梱の codex-cli 0.135.0-alpha.1 のバイナリにも文字列がある。実物の rollout で `session_meta.id` がファイル名の ID と一致 |
| `CODEX_SESSION_ID` | 親の会話（root session）の ID。サブエージェントのスレッドも親と同じ値 | 2026-08（#37848） | 同上 `inject_session_env`。0.135 には無い |

判断: CLI は `LOOPTRACK_SESSION_ID` → `CLAUDE_CODE_SESSION_ID` → `CLAUDE_SESSION_ID` → `CODEX_THREAD_ID` → `CODEX_SESSION_ID` の順に読みます。
THREAD を先にするのは会話記録とイベントの ID を揃えるためです。`usage_snapshot.detect` が同じ順でファイル名を引きます。サブエージェントで SESSION を使うと親の記録を指してしまいます。
Claude Code の変数を先にするのは、以前からの挙動を変えないためです。
片方の中からもう片方を起動すると、両方の変数が子に残ります。内側がどちらかは環境変数からは分からないので、既存の順を保ちます。

**会話記録からの推測（cwd が一致する直近の rollout の `session_meta.id`）は `X-Looptrack-Session` には使いません**。
環境変数が 2026-02 から全経路で入るので要らないからです。
推測すると、同じディレクトリで Codex を開いたまま人が端末から打った操作まで AI の操作になり、未付与の検知とクローズ時の必須判定の対象になります。
同じディレクトリで並行する別の Codex の会話に誤って帰属することもあります。
トークン情報の送信（経路 ①）での cwd による推測は従来どおり残します。送るのは累計です。誤っても重複排除と差分で害は小さく済みます。

既知の限界として Codex の TUI で利用者が `!` で打ったコマンドにも ID が入るので、AI の操作に数えます。
これは Claude Code の `!` と同じ扱いです。同じ会話の中の操作なのでトークン情報も付きます。
Codex のアプリサーバの単発のコマンド実行（スレッドに属さない）には入りません（`create_env(…, None)`）。2026-02 より前の Codex は ID を渡さないので、従来どおり人の操作として対象外になります。

#### Copilot のトークン

経緯: 最初の調査（2026-09-18 22:03）では「測れない」と判断し、Copilot の MCP の操作を未付与の判定から外しました。
再調査（同日 22:23）で、CLI・VS Code とも OpenTelemetry（OTel）をファイルに書き出せると分かりました。そこには使用量とセッション ID が入ります。
これを受けて、利用者の判断（同日 22:27）で扱いを広げました。OTel のファイル出力を有効にした利用者の Copilot は計測し、無いときは今の扱い（未付与に数えない）を残します。

確かめたこと（Copilot CLI 1.0.86 の実物・2026-09-19。VS Code は公式文書だけで実物は未確認）:

公式文書で調べたうえで、Copilot CLI 1.0.86（macOS・`copilot -p` と対話モード）で確かめた範囲を書きます。見たのは実物の出力と、観察用の hook が受け取った環境です。
文書と実物が違った点は実物に合わせました（hook に出力先が渡らない・属性名が `cache_write`）。

| 項目 | 内容 | 確かめ方・出典 |
| -- | -- | -- |
| 有効にする方法（CLI） | 環境変数 `COPILOT_OTEL_FILE_EXPORTER_PATH=<ファイル>` を設定すると OTel が有効になり、全部のシグナル（span・metric）を JSON Lines で書く（`COPILOT_OTEL_EXPORTER_TYPE` は自動で `file`）。既定は無効。**出力先は `$COPILOT_HOME/otel/` の下（`COPILOT_HOME` が無ければ `~/.copilot/otel/`）にする**（次の行） | 実物（1.0.86）・[CLI の command reference「OpenTelemetry monitoring」](https://docs.github.com/en/copilot/reference/copilot-cli-reference/cli-command-reference) |
| hook・シェルに渡る環境 | **`COPILOT_OTEL_FILE_EXPORTER_PATH` は hook にもエージェントのシェルにも渡らない**。hook に渡る Copilot の変数は `COPILOT_CLI=1`・`COPILOT_CLI_BINARY_VERSION`・`COPILOT_HOME`・`COPILOT_PROJECT_DIR`・`COPILOT_TRACEPARENT` だけ（ほかに `COPILOT_CLI_RESOLVED_DIST_DIR` と、Claude Code 互換の `CLAUDE_PROJECT_DIR`）。シェルには `COPILOT_CLI=1` と `COPILOT_AGENT_SESSION_ID` が渡る。よって出力先を既定の外にすると、`usage attach` も Stop・SessionEnd の hook も記録を見つけられない（実物で「会話記録が見つかりません」・スナップショット 0 件を再現）。`$COPILOT_HOME/otel/` の下なら見つかる | 実物（観察用の hook が受け取った環境） |
| 有効にする方法（VS Code） | 設定 `github.copilot.chat.otel.enabled: true`・`github.copilot.chat.otel.exporterType: "file"`・`github.copilot.chat.otel.outfile: <ファイル>`（または同じ環境変数）。既定は無効。`outfile` も CLI と同じ置き場（`~/.copilot/otel/` の下）にする（VS Code の設定ファイルは読まない） | 文書だけ（実物は未確認）: [VS Code の Monitor agent usage with OpenTelemetry](https://code.visualstudio.com/docs/agents/guides/monitoring-agents) |
| 1 行の形（CLI） | OTLP の JSON を 1 行ずつ: `{"type": "span" \| "metric", "traceId", "spanId", "parentSpanId", "name", "kind", "startTime": [秒, ナノ秒], "endTime": [秒, ナノ秒], "attributes": {…}（辞書）, "status", "events", "resource": {"attributes": {"service.name": "github-copilot", "service.version": "1.0.86"}}, "instrumentationScope"}`。metric の行は `dataPoints` を持ち、読まない | 実物（1.0.86） |
| スパン | `invoke_agent`（根。子の `chat` の合計を持つ。実物では 1 つの根（同じ `traceId`）が 2 回の指示にまたがった例があり、指示 1 回とは限らない）・`chat`（LLM の呼び出し 1 回。名前は `chat <要求のモデル>`、例 `chat auto`）・`execute_tool`（名前は `execute_tool <ツール>`） | 実物（1.0.86） |
| 使用量の属性（`chat`） | `gen_ai.usage.input_tokens`（**キャッシュを含む**）・`gen_ai.usage.cache_read.input_tokens`・**`gen_ai.usage.cache_write.input_tokens`**（文書の `cache_creation` ではない）・`gen_ai.usage.output_tokens`・`gen_ai.usage.reasoning.output_tokens`。無い属性は出ない（最初の応答は `cache_read` が無く `cache_write` だけ、推論の無い応答は `reasoning` が無い）。実物の 10 回の `chat` で `input_tokens − cache_read − cache_write` はどれも 3（合計 30） | 実物（1.0.86）・[OTel GenAI の属性](https://opentelemetry.io/docs/specs/semconv/registry/attributes/gen-ai/) |
| 使用量の属性（`invoke_agent`） | `gen_ai.usage.input_tokens`（`chat` の `input_tokens` の和＝キャッシュを含む）と `gen_ai.usage.output_tokens` だけ。**cache の属性は無い**。ほかに `github.copilot.turn_count`（`chat` の回数） | 実物（1.0.86） |
| セッション | `gen_ai.conversation.id` は hook の入力の `session_id` / `sessionId`、シェルの `COPILOT_AGENT_SESSION_ID` と同じ値。モデルは `gen_ai.response.model`（`gen_ai.request.model` は `auto` のことがある）。版は資源属性 `service.version`。hook の入力の `traceparent` は OTel の `traceId` と同じ | 実物（1.0.86） |
| ツール名 | MCP のサーバ名・ツール名は OTel ではハッシュ（16 進）で出る（`github.copilot.context.mcp_server_names`・イベントの `github.copilot.mcp.server.name_hash` など）。hook の入力の `toolName` はハッシュされない（`im-guide` の形）。使用量の計算はツール名を使わない | 実物（1.0.86） |
| 書き出しの遅れ | 目立った遅れは無く、hook の 6 秒の待ち（`LOOPTRACK_USAGE_COPILOT_WAIT_SEC`）で MCP の操作ごとのスナップショットが付いた | 実物（1.0.86） |
| 既知の不具合 | 並列のサブエージェントで、成功した `chat` に使用量が入らないことがある（未解決） | [github/copilot-cli#4860](https://github.com/github/copilot-cli/issues/4860) |
| 記録しないもの | 指示文・応答の内容（`captureContent` / `OTEL_INSTRUMENTATION_GENAI_CAPTURE_MESSAGE_CONTENT` を有効にしたときだけ入る。IM は読まない・有効にすることを求めない） | 文書 |

アダプタ（`internal/client/usagesnap/copilot.go`）:

| 項目 | 決定 |
| -- | -- |
| 読むファイル | ① `LOOPTRACK_USAGE_COPILOT_OTEL`（ファイルかディレクトリ・`:` 区切りで複数）② `COPILOT_OTEL_FILE_EXPORTER_PATH`（その変数が見える環境だけ。**Copilot CLI は hook にもシェルにも渡さない**ので、実際には利用者が同じ値を自分のシェルで設定したときだけ効く）③ `${COPILOT_HOME:-~/.copilot}/otel/` の下（サブディレクトリも）の `*.jsonl`。③ は環境変数が無くても必ず見る。見つかったものを全部読む（同じファイルは 1 回）。**hook と `usage attach` が確実に見つけられるのは ③ だけ**なので、CLI の出力先も VS Code の `outfile` も ③ の下にしてもらう（AI-GUIDE §7-3-1。VS Code の設定ファイルは読まない）。① を hook に渡す配線はしない（置き場を 1 つに決める方が、利用者の設定と hook の配線の両方を合わせるより崩れにくい） |
| 1 行の読み方 | Copilot CLI 1.0.86 の形（トップレベルの ID・辞書の属性・`[秒, ナノ秒]`）を読む。VS Code の形は未確認なので、ほかの形も読む: ID は `spanContext`・`_spanContext`・`context`、属性は OTLP の `[{key, value}]`、時刻は数値（桁で秒〜ナノ秒）・ISO 8601。`gen_ai.operation.name`（無ければ名前の先頭語）が `chat` / `invoke_agent` の行だけ。読めない行・メトリクス・ログは捨てる |
| 会話 | `gen_ai.conversation.id` が hook の入力のセッション ID に一致するスパンだけ（ID の無い `chat` は同じトレースの他のスパンから引く）。**会話 ID（`conversation_id`）はセッション ID**（指示文が記録に無く「最初の指示の時刻 + 内容」を作れない。Copilot は再開しても同じ ID） |
| 重複 | 同じスパン（`traceId` + `spanId`、無ければ `gen_ai.response.id`、無ければ行の中身）は 1 回だけ数える |
| 合計 | トレース（`traceId`。ふつうは利用者の指示 1 回）ごとに「`chat` の和」と「`invoke_agent` の最大（根）」の**項目ごとの大きい方**。`chat` は呼び出しの完了ごと、根は指示の終わりに書かれる。#4860 で欠けた分は根が書かれた時点で埋まる。どちらも増える一方なので、累計は単調に増える。**cache の属性が無い根**（Copilot CLI 1.0.86 の実物: 根は `input_tokens`＝`chat` の和（キャッシュを含む）と `output_tokens` だけ）は、同じトレースの `chat` の入力から引いたキャッシュの和を根の `input_tokens` から引いてから比べる（引かないと入力にキャッシュが二重に入り、stop・session_end の累計が 2 倍近くになった）。`chat` が全部欠けた指示は引くものが無く、根の値（キャッシュを含む）のままになる（過大な推定） |
| 対応 | 入力 = `input_tokens − cache_read − cache_write`（キャッシュの作成は `cache_write`（CLI 1.0.86 の実物）、無ければ文書の名前 `cache_creation` を読む。`input_tokens` がその和より小さい出力元はキャッシュを含まないとみなして引かない）、`cache_read`・`cache_create`（＝`cache_write`）・`output` はそのまま。推論分は `by_model` の `reasoning`。サブエージェントの別は取らない（`sub` は 0）。応答数は使用量のある `chat` の数（根の `turn_count` が多ければそれ） |
| 区間 | トレースごと（種別 `human`・作業名は無い）。区間の時刻はスパンの開始・終了 |
| 送らないとき | そのセッションのスパンが 1 つも無い（OTel が無効・出力先が ③ の外）→ `None`。hook は何も送らない。Copilot CLI のシェルの `usage attach` は、探した結果（③ にファイルが無い／あるがそのセッションのスパンが無い）と「出力先を `$COPILOT_HOME/otel/` の下にする（CLI は出力先を hook にもシェルにも渡さない）」を示して止まる（`usagesnap.CopilotMissHint`。`LOOPTRACK_USAGE_DEBUG=1` なら変更操作の後の付与でも標準エラーに出す。hook のログへの表示は hook の担当範囲で未対応） |
| 版 | 資源属性 `service.version` を `client_version` に |

hook（`looptrack hook usage`）: 次の 2 つの形を Claude Code と同じ項目名にそろえます。
Copilot CLI の camelCase の入力（`sessionId`・`toolName`・`toolArgs`（JSON の文字列）・`toolResult.resultType`）と、VS Code 互換の形（`tool_result.result_type`）です。
camelCase には event 名が無いので、配線で `--event postToolUse` などを付けます。
VS Code は入力から Copilot と分からないので `--client copilot` を付けます。CLI の camelCase の入力と `~/.copilot/` の下の `transcript_path` は自動で Copilot と判定します。
Copilot の MCP のツール名は、CLI 1.0.86 の hook の入力では `im-guide` の形でした。
VS Code は未確認なので、Copilot のときだけ広く受けます。`mcp` の前置は任意で、サーバ名との区切りは `__` `_` `-` `/` `.` のどれでも構いません。
OTel のスパンはまとめて書き出されるので、切り離した後に `LOOPTRACK_USAGE_COPILOT_WAIT_SEC`（既定 6 秒）待ってから読みます。
配線（`.github/hooks/*.json` に usage_hook を入れること）は init の担当です。入るまでは利用者が手で配線したときだけ動きます。

サーバの判定: `store.UsageOptInAgents`（今は `copilot`）の AI の MCP の操作を付与の対象（`service.UsageTarget`）にするのは、
**その利用者のその AI のスナップショット（`client = copilot`）が同じプロジェクトに直近 7 日（`store.UsageOptInWindow`）以内に届いているときだけ**です。
対象なら次の 3 つが Claude Code と同じに効きます。

- 応答の付与の指示（経路 ③。フックの MCP の送信が 7 日以内にあれば従来どおり出ません）
- クローズ時の必須（`usage.require_on_close`）
- Done の警告

未付与の検知（`usage/coverage`・`usage missing`・MCP の `usage_missing`・summary）は操作ごとに判定します。
操作の 7 日前から 10 分後までに、その利用者のその AI のスナップショットがあれば数えます。操作自体のフックの送信も目印になります。
有効にする前の操作は後から有効にしても対象に戻りません。どちらも無ければ従来どおり対象外です。
判定の材料は既存の列（`usage_snapshots.client`・`issue_events.detail.agent`）だけなので、マイグレーションはありません。

- MCP の変更系のツール（`create_issue`・`add_comment`・`set_status`・`update_issue`・`assign_issue`・`next`・`report_verify`・`send_message`・`break_lease`・`timeline_post`）は、`send_message`・`break_lease`・`timeline_post` を除いて接続してきた AI（`clientInfo` から §6 の `agentOf`）を `Actor.Agent` に持ちます（`internal/server` の `mcpCallAgent`）。除いた 3 つは `mcpCallOf` だけを通るので持ちません。`break_lease` はイシューを添えずに連絡を送るだけで、トークン情報に関わりません。`send_message` と `timeline_post` はイシューを添えたときだけコメントを書き、トークン情報を付ける対象にしません。
  それを `issue_events.detail` の `agent` に残します。detail は JSON なので列は足さず、マイグレーションも要りません。
- `store.UsageOptInAgents`（今は `copilot` だけ）の AI の操作を `service.UsageTarget` が対象外にするのは、その利用者が計測を有効にしていないときだけです。つまり同じプロジェクトに直近 7 日の `client = copilot` のスナップショットが無いときです。このとき応答の付与の指示（経路 ③）・クローズ時の必須（`usage.require_on_close`）・Done の警告は出ません。有効にしている利用者の操作は Claude Code と同じに数えます。
- 未付与の検知（`usage/coverage`・`usage missing`・MCP の `usage_missing`・summary の未付与の行）も同じ条件です。`via` が mcp / cli かつ `detail.agent` がその AI の操作のうち、計測を有効にしていない利用者の分は数えません（`target` にも `humans` にも入りません）。
- Copilot のシェルから打った CLI の操作は、`X-Looptrack-Agent: copilot` によって `detail.agent = copilot` になります。CLI は `COPILOT_AGENT_SESSION_ID` を session_id に載せます。`humans` には数えません。
- init は Copilot に `looptrack hook usage --agent copilot` を配線します。OTel のファイル出力が無ければ何も送りません。
- Copilot CLI のシェルから打った CLI の操作: Go 版の `usagesnap.Detect` は `COPILOT_CLI=1` と `COPILOT_AGENT_SESSION_ID` から Copilot のセッションを特定します。
  判定は `internal/client/session` と同じです。順番は Claude Code・Codex の変数の後、作業ディレクトリで Codex を推測する前です。
  `usage attach` と変更操作の後の自動の付与（経路 ①）は、OTel のファイル出力からスナップショットを作って付けます。OTel が無ければ何も送りません（`usage attach` は「会話記録が見つかりません」を返します）。
  VS Code のエージェント用ターミナル（`AI_AGENT=github_copilot_vscode_agent` / `COPILOT_AGENT=1`。セッション ID が無い）では、作業ディレクトリで Codex を推測しません。同じディレクトリの Codex の記録を Copilot の操作に付けないためです。

既知の限界:
- 判定は利用者単位で、Copilot の製品（CLI・VS Code）を区別しません。`clientInfo` の名前で区別はできますが `agent` は同じ `copilot` です。
  CLI だけ OTel を有効にした利用者の VS Code の操作は、7 日以内に CLI のスナップショットがあると対象になって未付与に数えられます。VS Code も有効にするか `override_reason` でクローズしてください。
- 計測している利用者がクローズ時の必須で拒否・警告されると、案内には `usage attach` が出ます。Copilot CLI では実行できますが、VS Code ではセッション ID が無いので付けられません。起票・コメントの hook の送信で付いていれば出ません。
- 判定は `clientInfo` の名前で行います。VS Code から Copilot 以外の拡張が同じ名前で接続すると、Copilot として扱います。`agent` を持たない記録は `other` と同じく対象のままです。
- 1 行の形・ツール名の形・書き出しの遅れは Copilot CLI 1.0.86 の実物で確かめました（2026-09-19）。VS Code の OTel の出力は実物では未確認です。Copilot の版の更新で形が変わったら、上の表と `internal/client/usagesnap/copilot_otel_test.go`（1.0.86 の形のテスト）を直してください。
- 出力先を `$COPILOT_HOME/otel/` の外にした会話は計測できません（Copilot CLI が出力先を hook・シェルに渡さないため）。`usage attach` の案内で気づけますが hook（Stop・SessionEnd・MCP の操作）は何も言わずに送らないままになります。

#### Copilot のセッション ID

GitHub Copilot（VS Code のエージェントモード・Copilot CLI）について、2026-09-18 にソースと changelog で再調査しました。
最初の調査は公式文書だけで「渡らない」と結論しましたが、それを訂正しています。
Copilot CLI 1.0.86 の実物（2026-09-19）では、シェルと hook に `COPILOT_CLI=1` と `COPILOT_AGENT_SESSION_ID`（hook の session_id と同じ値）が渡ることを確かめました。VS Code は実物では未確認です。

| 事実 | 確度・出典 |
| -- | -- |
| **Copilot CLI** は、エージェントが実行するシェルコマンドと stdio の MCP サーバに `COPILOT_AGENT_SESSION_ID`（セッション ID）を渡す。`COPILOT_CLI=1`・`COPILOT_CLI_BINARY_VERSION` も付く。`--session-id <UUID>` で呼び出し側が ID を決めることもできる | [copilot-cli の changelog](https://github.com/github/copilot-cli/blob/main/changelog.md)（1.0.29）。公式の環境変数表（[command reference](https://docs.github.com/en/copilot/reference/copilot-cli-reference/cli-command-reference)）には無い |
| **VS Code** はセッション ID をターミナルに渡さない。ただし**エージェント用のターミナルにだけ** `AI_AGENT=github_copilot_vscode_agent` と `COPILOT_AGENT=1` が付く（人が開いた端末には付かない） | ソースで確認: [microsoft/vscode の toolTerminalCreator.ts](https://github.com/microsoft/vscode/blob/main/src/vs/workbench/contrib/terminalContrib/chatAgentTools/browser/toolTerminalCreator.ts)・aiAgentEnv.ts |
| VS Code の MCP の `tools/call` の `_meta` に `vscode.conversationId`（hook の `session_id` と同じ値）が付く | ソース: [mcpServer.ts](https://github.com/microsoft/vscode/blob/main/src/vs/workbench/contrib/mcp/common/mcpServer.ts)。サーバはまだ使っていない |
| hook の入力（stdin の JSON）: Copilot CLI の camelCase の形式は `sessionId`、PascalCase（VS Code 互換）の形式と VS Code は `session_id` | 文書: [Copilot の hooks configuration](https://docs.github.com/en/copilot/reference/hooks-configuration)・[VS Code の hooks reference](https://code.visualstudio.com/docs/agents/reference/hooks-reference) |

判断（利用者・2026-09-18。最初の判断「人の操作として記録する」を変えた）: CLI（`cli_agent_session`）は次のとおり送ります。

| 環境 | `X-Looptrack-Session` | `X-Looptrack-Agent` | 記録 |
| -- | -- | -- | -- |
| Copilot CLI（`COPILOT_CLI=1` かつ `COPILOT_AGENT_SESSION_ID`） | `COPILOT_AGENT_SESSION_ID` | `copilot` | AI の操作（セッション ID あり・`detail.agent = copilot`） |
| VS Code のエージェント用ターミナル（`AI_AGENT=github_copilot_vscode_agent` または `COPILOT_AGENT=1`） | なし | `copilot` | **セッション ID なしの AI の操作**（`detail.agent = copilot`） |
| 上のどちらかの下で `LOOPTRACK_SESSION_ID` を明示 | `LOOPTRACK_SESSION_ID` | `copilot` | AI の操作 |
| Claude Code・Codex の変数がある（Copilot の端末から Claude Code を起動した等） | その変数 | なし | 従来どおり（Claude Code・Codex の順を優先） |
| `TERM_PROGRAM=vscode` だけ（人が VS Code の端末で打った）・`COPILOT_CLI=1` だけ（ID を渡さない旧い版）・`COPILOT_AGENT_SESSION_ID` だけ | なし | なし | 人の操作 |

- `COPILOT_AGENT_SESSION_ID` は `COPILOT_CLI=1` と組み合わせたときだけ読みます。別のツールが同名の変数を使っても取り違えません。
- `X-Looptrack-Agent` は既定（Copilot でない）では送りません。反映前のサーバは知らないヘッダを読み捨てるので、VS Code の操作は人の操作として記録されるだけで壊れはしません。
- サーバは `X-Looptrack-Agent` を `Actor.Agent` に入れ、`issue_events.detail` の `agent` に残します（MCP の clientInfo の判定と同じ欄で、列は足しません）。Copilot は計測が任意の AI（`store.UsageOptInAgents`）です。計測を有効にしていない利用者の操作は、付与の指示・クローズ時の必須・未付与の検知の対象にしません。`humans`（人の操作）にも数えません（上の「イベントとの突き合わせ」）。
- テスト: `TestCLISessionIDCopilot`（internal/server/cli_session_test.go）。

Copilot でも**イシューの操作は MCP のツールが主です**。2026-09-18 の利用者の方針です。MCP の操作は `clientInfo` から `copilot` と判定します（§6「接続してきた AI の判定」）。

既知の限界: Copilot CLI のトークン情報（経路 ①）は `usage_snapshot` の Copilot のアダプタ（OpenTelemetry のファイル出力）が扱います。VS Code の CLI の操作はセッション ID が無いので、会話と結べません。

#### クラウド版の AI

Claude Code on the web・Codex cloud・GitHub Copilot cloud agent（旧称 coding agent）について、2026-09-19 に公式文書で確かめました（実物では未確認）。
利用者向けの設定手順は [docs/CLOUD-AGENTS.md](../CLOUD-AGENTS.md) にあります。
**どれもクラウドの VM・コンテナから出ていく通信なので、届くのはインターネットに公開したサーバだけです**。ローカル利用や `LOOPTRACK_LOCAL_MODE` の 127.0.0.1 のサーバには届きません。

| 項目 | Claude Code on the web | Codex cloud | Copilot cloud agent |
| -- | -- | -- | -- |
| 通信（CLI の HTTPS） | 環境の Network access を **Custom** にして Allowed domains にサーバのドメインを足す（None / Trusted / Custom / Full。既定は Trusted で、足さなければ届かない）。外向きはすべて HTTP/HTTPS のセキュリティプロキシを通る〔A2〕 | エージェントの段階は**既定で遮断**（セットアップスクリプトの段階は通る）。環境ごとに許可リスト（None＝空に足す / Common dependencies / All）と、**HTTP メソッドを GET・HEAD・OPTIONS に絞る設定**がある。絞ると POST / PATCH が止まり、イシューを変えられない（読むだけになる）〔B2〕 | ファイアウォールが既定で有効（推奨の許可リストつき）。リポジトリの Settings > Copilot > Internet access の Custom allowlist（組織は Organization custom allowlist）にドメインか URL を足す〔C1〕 |
| 通信（MCP） | リポジトリの `.mcp.json` のサーバは VM から接続する（許可リストが要る）。claude.ai で有効にした **MCP コネクタは Anthropic のサーバ経由で、許可リストに関係なく届く**〔A2〕 | クラウドの文書に MCP の記載なし（未確認） | ファイアウォールは**エージェントの Bash ツールが起動したプロセスにだけ掛かり、MCP サーバには直接掛からない**〔C1〕 |
| 認証（CLI） | 環境の Environment variables（`.env` 形式）に `LOOPTRACK_TOKEN`。**その環境を使う人は誰でも値を読める**（文書が「秘密を置かない」と注意）。Pro / Max は API credentials（Bearer。プロキシが指定したホストへの要求に後から付け、VM には入らない）があるが、CLI は自分の `Authorization` を付けるので、置き換わるかは未確認。Team / Enterprise には無い〔A2〕 | Environment variables はセットアップとエージェントの両方の段階で使える。**Secrets はセットアップスクリプトだけで、エージェントの段階の前に消える**。セットアップで書いたファイルは残る（`export` は残らない）〔B1〕→ `LOOPTRACK_TOKEN` を環境変数に置くか、セットアップスクリプトが Secret から `~/.config/looptrack/credentials.json` を書く | Settings > Security > Secrets and variables > **Agents** の secret / variable は、エージェントの環境に環境変数として渡る（値はログで伏せられる）。Actions・Codespaces・Dependabot の secret は渡らない〔C3〕→ `LOOPTRACK_TOKEN` を Agents の secret に |
| 認証（MCP） | コネクタは OAuth（claude.ai の画面で許可）。init が書く `.mcp.json` は OAuth（`Authorization` ヘッダなし）で、VM の中でブラウザの許可を通せるかは未確認。`headers` に `Bearer ${LOOPTRACK_TOKEN}`（環境変数の展開）を書けば PAT で繋がる見込みだが、共有の `.mcp.json` に書くと手元の利用者も `LOOPTRACK_TOKEN` が要るので勧めない（CLI かコネクタを使う） | 未確認 | リポジトリの Settings > Copilot > MCP servers に JSON（`type: "http"`・`url`・`headers`・**`tools` は必須**）。ヘッダの値は `COPILOT_MCP_` で始まる Agents の secret を `$名前` で参照する（`COPILOT_MCP_` の secret はエージェントのシェルには渡らない）。**OAuth のリモート MCP サーバは使えない**（PAT を使う）。ツールは承認なしで使われる〔C2・C3〕 |
| シェルに渡るセッション ID | 文書にあるのは `CLAUDE_CODE_REMOTE=true` と `CLAUDE_CODE_REMOTE_SESSION_ID`（`cse_…`。claude.ai の会話の URL 用）〔A1・A2〕。Bash に `CLAUDE_CODE_SESSION_ID` が渡るかはクラウドの文書に無い（本体が同じなので渡る見込み。未確認） | 文書に無い（`CODEX_THREAD_ID` は codex-rs の core が注入するので渡る見込み。未確認） | `COPILOT_CLI=1`・`COPILOT_AGENT_SESSION_ID`・`COPILOT_AGENT_ACTION=task`・`CI=true`・`GITHUB_ACTIONS=true` など（公式文書には無く、第三者の報告〔C5〕。未確認） |
| リポジトリの hook | `.claude/settings.json` の hook は**リポジトリ 1 つのセッションでだけ**動く（複数リポジトリ・projects のスレッドでは読まない）。利用者の `~/.claude/settings.json` は無い〔A2〕 | プロジェクトの `.codex/hooks.json` は `.codex/` を信頼したときだけ読み、hook の定義ごとに `/hooks` で信頼が要る〔B3〕。クラウドで信頼する手段は文書に無い → **動かない見込み**（未確認） | `.github/hooks/*.json` は cloud agent と Copilot CLI が読む〔C4〕 |
| 会話記録・`usage attach` | VM の中の Claude Code の会話記録を読めるはず（文書に無い。未確認）。VM は放置で回収されるので、後からの `usage attach` はできない〔A1〕 | 文書に無い（未確認） | 会話記録は非公開の形式で読まない。OpenTelemetry のファイル出力（`COPILOT_OTEL_FILE_EXPORTER_PATH`）を Agents の variable で有効にすれば読める見込み（未確認） |
| init の成果物をコミットすれば使えるか | 使える: `CLAUDE.md`・`.claude/settings.json`（hook と `env`）・`.claude/scripts/`・`.mcp.json`・`.claude/skills/` は clone に入る。`settings.local.json`・`~/.claude/` の分は入らない〔A2〕 | `AGENTS.md` は読む。`.codex/hooks.json` は上のとおり動かない見込み | `AGENTS.md`・`.github/hooks/looptrack.json` は使える見込み。`.github/mcp.json`・`.vscode/mcp.json` は cloud agent の文書に無く、MCP は Settings の JSON で設定する〔C2〕 |

出典（どれも 2026-09-19 に確認）:
〔A1〕[Use Claude Code in the cloud](https://code.claude.com/docs/en/claude-code-on-the-web)
〔A2〕[Configure cloud environments](https://code.claude.com/docs/en/cloud-environments)（Network access・Set environment variables・Add API credentials・What carries over from your setup・Link output back to the session・Setup scripts vs. SessionStart hooks）
〔B1〕[Codex: Cloud environments](https://learn.chatgpt.com/docs/environments/cloud-environment)
〔B2〕[Codex: Agent internet access](https://learn.chatgpt.com/docs/cloud/internet-access)
〔B3〕[Codex: Hooks](https://learn.chatgpt.com/docs/hooks)
〔C1〕[Customizing or disabling the firewall for Copilot cloud agent](https://docs.github.com/en/copilot/how-tos/use-copilot-agents/coding-agent/customize-the-agent-firewall)
〔C2〕[Extending Copilot cloud agent with MCP](https://docs.github.com/en/copilot/how-tos/use-copilot-agents/cloud-agent/extend-cloud-agent-with-mcp)
〔C3〕[Configure secrets and variables for Copilot cloud agent](https://docs.github.com/en/copilot/how-tos/copilot-on-github/customize-copilot/customize-cloud-agent/configure-secrets-and-variables)
〔C4〕[About hooks（Copilot）](https://docs.github.com/en/copilot/concepts/agents/coding-agent/about-hooks)
〔C5〕[watson/is-ci#28](https://github.com/watson/is-ci/issues/28)（2026-09-15。cloud agent の環境変数の一覧。第三者の報告）

判断（コードの変更は無し。テストだけ足した）:

| 論点 | 判断と理由 |
| -- | -- |
| セッション ID の環境変数名の追加 | 足さない。Copilot cloud agent は Copilot CLI と同じ `COPILOT_CLI=1` と `COPILOT_AGENT_SESSION_ID` を持つので、今の判定（§9-5「Copilot のセッション ID」）で `X-Looptrack-Session` と `X-Looptrack-Agent: copilot` が付く。Claude Code on the web は `CLAUDE_CODE_SESSION_ID`（本体が Bash に渡す）で今と同じ。**`CLAUDE_CODE_REMOTE_SESSION_ID` は読まない**: 会話記録のファイル名（`usage_snapshot.detect` が引くセッション ID）と一致しないので、これで AI の操作にすると、トークンを付けられないのに付与の対象になり、`usage.require_on_close` のプロジェクトで Done が拒否される。`CLAUDE_CODE_SESSION_ID` が渡らないと実測で分かったら、そのとき読み方を決める（**デスクトップ版の器の窓ではそれが実測で分かったので、`CLAUDE_CODE_HOST_SESSION_ID` は載せたうえで付与の対象から外す形にした**。上の「器のセッション ID」に両者の関係を書いた） |
| クラウドでトークンを読めない AI を未付与の判定から外す | 外さない。Copilot は計測が任意の AI（`store.UsageOptInAgents`）で、cloud agent の操作も `detail.agent = copilot` になるので、計測を有効にしていない利用者の分は既に対象外。Claude Code on the web は hook が動き、VM の中の会話記録を読めるはずなので、ローカルと同じく対象にする（サーバを許可リストに足せば hook が送る）。Codex cloud は、会話記録がクラウドの中に残るかが未確認で、残らないと分かってもシェルの環境変数でクラウドを見分けられるかも未確認。判定を足すのは実測の結果を見てから |
| CLI がクラウドのプロキシを通れるか | 通れる。looptrack は `http.ProxyFromEnvironment` で `HTTPS_PROXY` 等に従い、プロキシの CA は `SSL_CERT_FILE` / `SSL_CERT_DIR` で足せる |
| init の案内 | 変えない。クラウド版は「init の成果物をコミットしておく」だけで足り、クラウド固有の配線は要らない（上の表の最終行）。手順は docs/CLOUD-AGENTS.md に書く |

テスト: `internal/client/session/session_test.go`（Copilot cloud agent・Claude Code on the web・`CLAUDE_CODE_REMOTE_SESSION_ID` だけ）と、golden `internal/clitest/testdata/golden/headers/copilot-cloud-agent.golden`・`claude-code-web.golden` です。

既知の限界:
- PAT はプロジェクト単位に絞れません。`api_tokens.scopes` は未使用で、PAT はその利用者の全プロジェクトの権限で動きます。クラウドに置く PAT はそのプロジェクトだけに参加させた専用の利用者で、最短の有効日数（30 日）で発行してください（docs/CLOUD-AGENTS.md）。
- Copilot の計測を手元で有効にしている利用者（直近 7 日に `client = copilot` のスナップショットがある）の cloud agent の操作は、付与の対象になります。cloud agent で OpenTelemetry と hook を有効にしないと未付与に数えられます。`usage.require_on_close` のプロジェクトでは Done に `override_reason` が要ります（VS Code と CLI の片方だけ有効にしたときと同じ限界です）。
- Claude Code on the web で MCP コネクタだけを使ってサーバを許可リストに足さないと、hook も CLI も届きません。MCP の操作にはトークン情報が付かず（§9-5「イベントとの突き合わせ」の claude.ai のコネクタと同じ）、SessionStart の hook も失敗します。

#### API

| メソッド・パス | 用途 |
| -- | -- |
| `POST /projects/{slug}/usage` | スナップショットを 1 件受け取る（editor 以上・閲覧のみは 403）。応答は `201 {id, duplicate: false}`、再送は `200 {duplicate: true}`。検証に失敗した値は 400、無いイシューは 404 |
| `GET /issues/{id}/usage` | そのイシューに帰属する区間の一覧と合計。`{issue, stages: [{id, at, trigger, op, via, client, session_id, conversation_id, delta, delta_total, cumulative, inconsistent, excluded}], stage_count, total, total_tokens, excluded_total, inconsistent, weighted_total, weights, budget, budget_key}`（後ろの 4 つは下の「入力換算と上限」）。対象外の会話の区間は一覧に出るが `total` に入らない。`stages` は時刻順（同時刻は id 順）。差分は会話ごとに計算してから並べ替える（MCP の `issue_usage`・`usage show` も同じ順） |
| `GET /projects/{slug}/usage/coverage?days=&mine=` | 付与漏れの一覧と充足率（上の「イベントとの突き合わせ」）。`summary` にも件数を載せる |
| `GET /projects/{slug}/usage/report?from=&to=` / `?since_last=1` | レポート用の集計（閲覧者も可）。`?format=md` で表示用の表（CLI・MCP と同じ文）。`&group=label`（案件別）/ `type` / `stage` / `client` でその切り口を `groups` に入れ、md はその表だけにする。下の「レポートの集計と台帳」 |
| `GET /projects/{slug}/usage/report.xlsx`（同じ引数） | 同じ集計の数表（概要・イシュー別・案件別・ラベル別・種類別・段階別・AI 別・会話別の 8 シート。`internal/xlsxreport.BuildTables`） |
| `GET /projects/{slug}/usage/ledger` | 台帳の一覧（データ終端の新しい順）と `next_from`（次の「前回以降」の起点） |
| `POST /projects/{slug}/usage/ledger` | 台帳に 1 行足す（editor 以上）。同じ名前は 409。`request_id` は同じプロジェクトの未完了の依頼だけ（無い依頼は 400・完了済みは 409） |
| `GET /projects/{slug}/usage/requests[?all=1]` | レポートの作成依頼の一覧（新しい順。既定は未完了だけ。閲覧者も可）。各行に次に打つコマンド（`command`） |
| `POST /projects/{slug}/usage/requests` | 依頼を登録（editor 以上。画面のフォームと同じ検証）。`{since_last | from, to?, target?, note?}` |
| `GET /projects/{slug}/baseline?from=&to=` | v1 の記録から出す基準値（実験的。閲覧者も可）。from は含み to は含まない（日付だけならその日の 0:00）。既定は直近の完了した 4 週（`service.Service.Loc` の月曜始まり）。`?format=md` で表示用の文（CLI の `looptrack issue baseline` と同じ文）。集計は `internal/service` の `BaselineReport` の 1 か所で、JSON の列（`usage_snapshots.segments`・`issue_events.detail`）は MySQL と SQLite で同じ結果になるよう Go で解く。応答は `definition_version`・`experimental`・`weeks` と 5 つの値（`conversation`・`review`・`judgment`・`red_green`・`via`。それぞれに件数・`first_at`・`last_at`・`weeks`）、`metrics`・`limits`・`notes`。利用者ごとの内訳は出さない。MCP のツールは無い |

MCP: スナップショットを**書く**ツールはありません。MCP のツールはトークンを知り得ないからです。MCP にあるのは次のツールです。

- 読む側: `issue_usage`（`GET /issues/{id}/usage` と同じ内容）
- レポート: `usage_report`（集計。`request_id` で依頼の期間）・`list_usage_ledger`・`add_usage_ledger`（台帳の登録。レポートの記録でトークンそのものは書かないので MCP からも書けます）・
  `list_usage_requests`（作成依頼）
- 付与漏れ: `usage_missing`

`project_summary` にも未付与の件数と未完了の依頼を出します。

#### 入力換算と上限

プロジェクト別ルール `usage.budget` を設定すると、イシュー 1 件の消費が上限を超えたときに応答で知らせます。
4 種類のトークンは単価が違います。そのまま足すとキャッシュ読取の多い作業が大きく見えるので、種類ごとの重みを掛けて入力に換算した数で比べます。

```json
{"usage": {"budget": {"default": 3000000, "bug": 1000000, "epic": 0}, "weights": {"cache_read": 0.05}}}
```

| 項目 | 決定 |
| -- | -- |
| 入力換算 | 入力×`input` + 出力×`output` + キャッシュ作成×`cache_create` + キャッシュ読取×`cache_read`。本体とサブエージェントを合わせ、小数は四捨五入する。対象外の会話の区間は入れない（`total` と同じ） |
| 重みの既定 | `input` 1・`output` 5・`cache_create` 1.25・`cache_read` 0.1。書かなかった種類は既定値のまま。重みはモデルをまたいで 1 組だけ持つ |
| 既定の根拠 | Anthropic の公開の価格表（2026-11-29 に確認）の比。出力 5 倍とキャッシュ作成（5 分）1.25 倍は現行の Opus・Sonnet・Haiku で一致した。キャッシュ読取は Opus 5.5 と Sonnet 5.5 が 0.05 倍、Haiku 5.5 と多くの旧モデルが 0.1 倍で、既定は上限に早く届く 0.1 倍に置いた |
| キャッシュ作成の重み | 記録はキャッシュ作成の 5 分と 1 時間を分けずに足しているので、重みは 1 つだけ |
| 上限のキー | 型のキーがあればその値、無ければ `default`。`0` はその型に上限を付けない（`default` にも落ちない）。どちらも無い型には上限が無い |
| 値の検査 | `budget` は 0 以上の整数、`weights` は 0 以上 1000 以下の数（換算の側でも int64 の最大値で飽和させ、桁あふれで知らせが消えないようにする）。数でない値・負の値・未知のキーは `looptrack project rules set` が拒否する |
| 超えたとき | 上限ちょうどは超えていないものとする。超えたイシューでは、入力換算の消費・上限・超過と `looptrack issue status <ID> "In Review"` の 1 行を応答に載せる。拒否はしない |
| 知らせる応答 | `next` の着手（started）と続きの着手（resumed）・状態の変更・verify の記録。状態の変更のうち In Review と Done・Canceled への変更には出さない（勧める操作が済んでいるか、意味を失うため）。verify の記録はいまの状態で同じ判定をする |
| 載せる場所 | REST の状態の変更は `messages` と `budget_notice`、REST の verify の記録は `budget_notice` だけ（CLI は記録の行の後に出す）、`next` は `text` と `budget_notice`、MCP は本文と `budget_notice`、Web はボードの状態の変更フォームの下 |
| 判定の置き場 | `internal/service` の `budgetNotice` の 1 か所。集計は `GET /issues/{id}/usage`・MCP の `issue_usage` と同じ関数（`IssueUsage`）を使う |
| 親イシュー | 子の消費は足さない。上限はそのイシューに直接付いた消費だけで見る |
| 集計に失敗したとき | 状態の変更は失敗にせず、「上限を判定できませんでした」の 1 行を載せる。黙って空にすると、超えていても気づけないため |
| 表示 | `looptrack issue usage show <ID>` と MCP の `issue_usage` は、入力換算と重みの行と、上限があれば上限とそのキーの行を出す。JSON は `weighted_total`・`weights`・`budget`・`budget_key`（上限の無いイシューでは後ろの 2 つを出さない）。トークンレポートの様式は変えていない |

#### レポートの集計と台帳

期間の規則:

| 項目 | 決定 |
| -- | -- |
| 区間を期間に入れる基準 | その区間を**閉じたスナップショットの `at`**（会話記録の最後の時刻）が `[from, to)` に入ること。`received_at` は使わない（スプールからの再送でも実際の時刻で入る） |
| 区間の差分 | 上の「差分と帰属」をそのまま使う。期間の前のスナップショットとの差も取る（会話の途中から期間が始まっても、期間内の消費だけ数える）。そのため期間に 1 件でもスナップショットがある会話は、会話の全スナップショットを読む |
| 時刻の指定 | RFC 3339、または `YYYY-MM-DD[ HH:MM[:SS]]`（プロジェクトの現地時刻 `service.Service.Loc`。既定 Asia/Tokyo）。**日付だけの `to` はその日を含む**（翌日 0:00 まで）。`to` の既定は今 |
| 時間帯の名乗り | 時刻はプロジェクトの現地時刻で描き、注記（対象期間・データ終端・会話の時刻・台帳・時刻の指定の誤り）は**実際に描いた時間帯を名乗る**。Asia/Tokyo のときは「日本時間」/ project local time、ほかは IANA 名。集計 JSON と台帳の一覧は `timezone`（IANA 名）を返し、PDF（`internal/client/report`）と CLI の台帳はそれで描く（無い古い応答は Asia/Tokyo とみなす） |
| 前回以降（`since_last`） | `from` = 台帳で**データ終端が最も新しい行**の `data_end`（登録順ではない。過去分を後から取り込んでも起点が戻らない）。台帳が空なら下限なし。`from` との併用は 400。登録直後で空の期間なら 0 件を返す |
| データ終端 | `data_end` = `to` と今の早い方。レポートの応答に入れ、それを台帳に登録する。次の「前回以降」は `[data_end, …)` なので、境目の区間は二重にも欠けにもならない |
| 取りこぼし | `at` が前回のデータ終端より前で、レポートの後に届いたスナップショット（長く送れなかったスプール）は、どちらのレポートにも入らない。件数が問題になったら期間指定で出し直す |
| 対象外 | `excluded` の会話の区間は合計・内訳に入れず、`excluded_total` / `excluded_tokens` / `excluded_conversations`（会話 ID）に別に返す |
| 未帰属 | 帰属先の無い区間（クローズ後の stop など）。`unattributed` に合計、会話別の `unattributed_tokens` にも出す |

返す切り口（応答の JSON。`internal/usage.BuildReport`）: `total`（4 種 × 本体・サブ・応答数）・`total_tokens`・`stage_count`・`unattributed`・
`excluded_*`・`inconsistent`・`first_at` / `last_at`・`by_issue`（ID・タイトル・種類・状態・ラベル）・`by_label`（**複数ラベルのイシューはそれぞれに数えます**。
ラベルなしは `key: ""`。合計は total と一致しません）・`by_type`・`by_stage`（段階＝区間を閉じた操作: `create` / `update` / `comment` / `status` / `verify` / `assign` / `stop` / `session_end` / `manual` / `import`）・
`by_client`（AI 別）・`by_case`（案件別。下）・`case_pattern`・`conversations`（会話 ID・AI・セッション ID・最初 / 最後・未帰属・触れたイシュー）です。イシューの種類・ラベルはレポートを作った時点の値を使います。
金額換算はしません（範囲外）。

要素ごとの bug（`bugs_by_harness`）はサーバの応答に入りません。CLI の `looptrack issue usage report --json` がサーバの集計を受け取った後で手元で数えて足します。
スキーマも API も変えないので古いサーバでも動きます。

| 項目 | 決定 |
| -- | -- |
| 数え方 | `looptrack issue failures` と同じ関数（`internal/client/cli` の `countBugs`）。既存の一覧 `GET /projects/{slug}/issues?type=bug&all=1` を読み、ラベルの接頭辞 `harness:` で数える。1 件に 2 つあれば両方に 1。要素のラベルが無い bug は `unlabeled` |
| 期間 | 集計の `[from, data_end)`（`data_end` の無い古い集計は `[from, to)`）。`to` ではなく `data_end` で切るのは、次の前回以降が台帳の `data_end` から始まるため（`to` が未来の期間の指定・依頼では `to` で切ると境目の後の bug が 2 つのレポートに入る）。両端を集計の `timezone` の「YYYY-MM-DD HH:MM」に秒を切り捨てて直し、イシューの `created`（サーバの現地時刻の同じ形）を分の単位で比べる。`data_end` と同じ分に起票した bug は次のレポートに入るので、前回以降を続けて作れば境目の bug はちょうど片方にだけ入る |
| 形 | `{"from", "to", "count", "labels": [{"label", "count"}…], "unlabeled"}`。`labels` は固定の 7 語の並びの後にほかの `harness:` の語を名前の順で置く配列。数だけで、イシューの ID・タイトルは載せない |
| 取れないとき | 集計の出力は止めず、`{"error": "<理由の 1 行>"}` を入れる |
| PDF | `{"auto": "bugs_by_harness"}` の表（要素・件数・最後にラベルなしの行）。0 件でも 0 の行を出す。項目が無い・`error` のときは表の場所に文を書く。`auto` を 1 つも書かない本文では、項目のある集計にだけ入れる |

案件ラベル別（`by_case`・`group=label`）: イシューの `labels` に案件（ブランチ名 `CASE-nnn` の形）を入れて運用するプロジェクト向けです。
イシューに帰属していない消費でも、ほとんどの区間にはブランチ名が付いています。このブランチ名を案件ラベルとみなし、同じ軸で集計できるようにします。

| 項目 | 決定 |
| -- | -- |
| 正規表現 | プロジェクト別ルール `usage.case_pattern`（`deploy/rules/<slug>.json`・`looptrack project rules set`）。保存時に検査し、不正な式と空文字列に一致する式は拒否。捕捉グループがあれば 1 番目、無ければ一致した部分を案件名にする。**コード（サーバ・CLI）にプロジェクト固有の分岐は入れない** |
| 決め方 | 区間ごとに 1 つ: ① 帰属先イシューのラベルを並び順に調べ、最初に当たったもの → ② 区間を閉じたスナップショットの `branch`（フックが送る `gitBranch`、取り込みは CSV の「ブランチ」）→ ③ どちらも当たらなければ「案件なし」（`key: ""`）。イシューがあればそちらを優先（ブランチで作業していても、イシューのラベルが正） |
| 合計 | 1 区間は 1 案件にだけ数えるので、`by_case` の和は `total_tokens` と一致する（`by_label` は複数ラベルをそれぞれに数え、一致しない）。対象外の会話は入れない |
| 未設定 | `case_pattern` の無いプロジェクトは全部「案件なし」1 行（`case_pattern: ""`） |
| 表示 | md・xlsx（「案件別」シート）・skill `token-report` の PDF（`{"auto": "by_case"}`）に表を出し、正規表現を注記する。閲覧画面に集計の表示は無い（画面は作成依頼の登録だけ。§「レポートの作成依頼」） |
| 保存 | 案件は保存しない（問い合わせ時に計算）。正規表現を直せば過去分も直した規則で出る |

テーブル `usage_reports`（マイグレーション 0004・追記のみ）:

| 列 | 内容 |
| -- | -- |
| `name`（200・プロジェクト内で一意） | レポート名。同じ名前は 409（過去分の取り込みを流し直しても増えない） |
| `period_from`（NULL 可）・`period_to` | 対象期間 `[from, to)`（UTC）。NULL は最初のデータから |
| `data_end` | データ終端。`period_from` 〜 `period_to` の中。今より 24 時間以上先は 400 |
| `excluded_conversations`（JSON） | 除外した会話 ID |
| `total_tokens`（NULL 可） | レポートに載せた合計の控え |
| `note` | メモ（手元の保存先など。PDF・本文はサーバに置かない） |
| `request_id`（NULL 可・一意） | 画面からの作成依頼（`usage_report_requests.id`。外部キーと一意制約は 0006）。この行があることが依頼の完了（1 依頼に台帳 1 行まで） |
| `created_by`・`token_id`・`via` | 登録した利用者と経路（`cli` / `api` / `web` / `mcp`） |
| `created_at` | レポートを作った日時。**過去の日時を受け付ける**（過去の台帳の取り込み）。未来は 400 |
| `recorded_at` | 実際に登録した日時（サーバが入れる） |

アプリ用 DB ユーザーには SELECT・INSERT だけを与えます（`deploy/grants.sql`）。誤登録は取り消せません。同名が使えない点も含めて、CLI・MCP の説明に「取り消せない」と書きます。

CLI: `looptrack issue usage report (--from D [--to D] | --since-last) [--json | --xlsx PATH]`、
`looptrack issue usage ledger list [--json]`、`looptrack issue usage ledger add <名前> (--from-report <report --json の出力> | --to D [--from D] [--data-end D]) [--excluded c1,c2] [--total-tokens N] [--note …] [--created-at D] [--request-id N]`。

流れは次のとおりです。

1. `usage report --since-last --json > r.json` で集計します。
2. 本文・PDF を手元で作ります。
3. `usage ledger add "<名前>" --from-report r.json --note <PDF のファイル名>` で登録します。集計したときの期間とデータ終端がそのまま入ります。

この流れは全プロジェクト共通の skill `token-report`（下の「レポートの作成依頼」）にまとめてあります。

#### レポートの作成依頼

画面のボタンからレポートを「作る」ことはできません。本文を書くのは AI で、PDF は手元に保存するからです。ボタンは**依頼を登録するだけ**です。
次にコーディング AI のセッションを始めると、要約（SessionStart の `looptrack hook summary`・MCP の `project_summary`）に未完了の依頼が出ます。それを見た AI が skill で作ります。常駐ランナーは作りません。

| 項目 | 決定 |
| -- | -- |
| 登録 | 画面 `/looptrack/p/<slug>/report-requests`（ボードの「レポート作成」）・`POST …/usage/requests`。editor 以上。期間は「前回以降」か「開始日〜終了日（終了日を含む・空欄は作成するときまで）」。対象（1 行・500 文字）とメモ（2000 文字）は AI への指示として渡すだけで、サーバは対象で絞らない |
| 期間の解決 | **作成するときに決める**。前回以降は作成時点の台帳の最新のデータ終端から。終わりの指定が無ければ作成時点の今まで。`GET …/usage/report?request=N`（CLI `usage report --request N`・MCP `usage_report` の `request_id`）が依頼の期間で集計し、応答の `request` に依頼を入れる。他の期間指定との併用は 400 |
| 完了 | 依頼の行は**書き換えない**（追記のみ）。台帳に `request_id` つきの行があれば完了。`ledger add --from-report` は集計 JSON の `request.id` を自動で付ける。完了した依頼への 2 回目の登録は 409（同時の登録は `usage_reports.request_id` の一意制約で止まる） |
| 要約 | `GET …/summary` の `usage_requests`（未完了・新しい順）。CLI の `summary` は依頼があるときだけ末尾に「── トークンレポートの作成依頼（未完了 N 件） ──」と、各依頼の期間・対象・メモ、次のコマンド（最も古い依頼）を出す（無ければ従来と同じ出力） |
| 上限 | 未完了の依頼は 20 件まで（押し間違いの連打で要約が埋まらないように。21 件目は 409） |
| 取り消し | できない（追記のみ）。不要な依頼は、依頼の番号を付けて台帳に登録する以外に消す方法が無い。必要になったら取り下げの行を足す設計を別に起票する |

テーブル `usage_report_requests`（マイグレーション 0006・追記のみ）: `since_last`・`period_from`（前回以降のときは NULL）・`period_to`（NULL は作成するときまで）・
`target`・`note`・`requested_by`・`token_id`・`via`（`web` / `api`）・`created_at` を持ちます。アプリ用 DB ユーザーには SELECT・INSERT だけを与えます（`deploy/grants.sql`）。
同じマイグレーションで `usage_reports.request_id` に外部キーと一意制約を足します。

skill `token-report`（`kit/core/skills/token-report/`）: 全プロジェクト共通の skill です。中身は `SKILL.md`（手順・本文 JSON の形・執筆ルール・チェックリスト）です。
PDF は `looptrack report pdf` で作ります（集計 JSON + 本文 JSON → PDF）。数表は集計 JSON から機械的に作るので、AI は本文だけを書きます。
各プロジェクトへは、init が `.claude/skills/token-report/SKILL.md` を kit から実体で置きます。以前はリポジトリの `skills/token-report` への
ディレクトリの symlink で置いていましたが、init を再実行すると実体に置き換わります。
PDF の既定の保存先はリポジトリの外の `~/Documents/トークンレポート/<slug>/`（`TOKEN_REPORT_DIR`）です。導入前に使っていた稼働レポートの章立てと執筆ルールを引き継いでいます。プロジェクト固有の内容（CSV・チェックリスト・案件名）は持ちません。

#### 送信の経路

① CLI 内蔵（全 AI 共通・主経路）: CLI は変更操作が成功した直後にスナップショットを集め、取れたら `POST …/usage` します。
セッションはまず環境変数で特定します。Claude Code は `CLAUDE_CODE_SESSION_ID`、Codex は `CODEX_THREAD_ID` → `CODEX_SESSION_ID` でファイル名を引きます。
無ければ、作業ディレクトリが一致する直近 10 分以内の会話記録（Codex の `session_meta.cwd`）を使います。
どの AI の下でもない（人がターミナルから打った）ときは何も送りません。
送信は 2 秒で打ち切ります（`LOOPTRACK_USAGE_TIMEOUT`）。失敗しても操作の結果と終了コードは変えません。`LOOPTRACK_USAGE_DEBUG=1` なら理由を標準エラーに出します。
`LOOPTRACK_USAGE=0` で止められます。手動の付与は `looptrack issue usage attach <ID>`（trigger `manual` + issue）で、確認は `usage show <ID>` です。

② フック（`looptrack hook` が行う）:

| AI | 起動 | 動作 |
| -- | -- | -- |
| Claude Code | PostToolUse（matcher `mcp__.*`） | **MCP でイシューを変更したときだけ**送る（Bash の CLI は ① が送るので見ない）。ツール名の末尾が `create_issue` / `update_issue` / `add_comment` / `set_status` / `next` / `report_verify` / `assign_issue` で（`issue_events` を書く 7 つ）、サーバ名が `LOOPTRACK_MCP_SERVER`（既定 `looptrack`）に合うもの（値は Go の正規表現（RE2）。読めないときは合わないものとして扱い、変数名と誤りを 1 行で知らせる）。op は書く kind と同じ語（`next` は `status`・`report_verify` は `verify`・`assign_issue` は `assign`）。引数に ID を持たない起票と着手は、応答の文（`作成: <ID>` / `Created: <ID>`・`着手: <ID>:` / `Started: <ID>:`）か構造化の値から ID を取る。着手は In Progress にしたとき（`started`）だけ送る。`isError` の操作は送らない |
| Claude Code | Stop | 前回の送信から 10 分未満なら送らない（`LOOPTRACK_USAGE_THROTTLE_MIN`）。それ以外は `stop` で送る |
| Claude Code | SessionEnd | 常に `session_end` で送る（区間の一覧つき） |
| Codex | PostToolUse / Stop / SessionEnd | Claude Code と同じ（MCP のツール名の形だけ違う）。配線は `.codex/hooks.json` |
| Gemini CLI | AfterTool / AfterAgent / SessionEnd | 同上。トークンの記録を読めることを確かめてから足す |

拾うツールと op は `internal/usage` の `ToolOps` 1 か所から作ります。その値の集合（`usage.Ops`）が、サーバが受け付ける op（`issue_op`）と未付与の検知（`internal/store` の `UsageCoverage`）が数える `issue_events` の kind を兼ねます。
上の「MCP の変更系のツール」から `send_message`・`break_lease`・`timeline_post` を除いた 7 つとこの表の 7 つは同じ集合です。`break_lease` は外された者への連絡を `send_message` と同じ関数で送りますが、イシューを添えないのでコメントを書きません。`send_message` と `timeline_post` はイシューを添えたときだけコメントを書くので、トークン情報を付ける対象にしません。
同じ「イシューを変える MCP のツール」の一覧は、`internal/client/hook/loop/pretool.go` の `imWriteTools`（19 個。`verify_issue`・`add_usage_ledger`・`write_memory`・`send_message`・占有を書く 4 つ・タイムラインに書く `timeline_post`・`timeline_revise`・`timeline_withdraw`・判断の依頼を書く `decision_ask`・`decision_withdraw` を含む）にもあります。
4 か所（サーバの登録・この表・フックの正規表現・`imWriteTools`）のずれは `internal/docscheck/mcptoolsets_test.go` が突き合わせます。どれか 1 本だけを動かすとテストが失敗します。

共通: **送信は子プロセスに切り離し、フック自体はすぐ 0 で終わります**。送信が操作を遅らせることはなく、送信に失敗しても操作を妨げません。
送れなかった分（届かない・5xx・ログインしていない）は looptrack の置き場（資格情報と同じ場所）に置き、次の起動でまとめて送ります。置き場は `~/.config/looptrack/usage-spool/<プロジェクトの鍵>/`（Windows は `%APPDATA%\looptrack\usage-spool\<プロジェクトの鍵>\`）です。7 日で捨てます。
鍵は API の URL と slug から作り（作業名を送るかの記録と同じ鍵）、再送は同じプロジェクトのセッションだけが行います。payload はプロジェクトを持たないので、置き場を分けないと別のプロジェクトへ送ってしまうからです。鍵の無い `usage-spool/*.json`（以前の版の置き場）は送り先が分からないので再送せず、7 日で捨てます。認証は CLI と同じ資格情報を使います。
再送には退避してからの経過秒 `resend_delay_sec` を付けます。照合の仕方は上の「イベントとの突き合わせ」で述べたとおりです。この項目を知らない古いサーバが 400（`invalid_json`）で拒んだときは、項目を外して送り直します。4xx で拒まれた分は再送しても直らないので捨てます。
送信の失敗は同じ置き場の `usage-failure.json` に残します。残すのは理由のキー・HTTP の状態・時刻・続けて失敗した回数です。次に送れたら消します。
`looptrack issue summary`（SessionStart の要約）はこれと再送待ちの件数を読んで「この PC のフックがトークン情報を送れていません（…）」の 1 行を出します。フックは操作を妨げないよう失敗しても黙って終わるので、ここに出さないと誰も気づけません。
`LOOPTRACK_API_URL` か `LOOPTRACK_PROJECT` が無いときは送信も退避も失敗の記録もしません。looptrack を使っていないリポジトリのセッションでも、全体の設定の hook は起動するからです。送り先が決まらないので退避しても再送先が分かりません。
人間の発話に「本セッションは…レポート対象外」があれば `excluded: true` を付けて送ります。サーバは会話 ID 単位で集計から外します（行は残します）。

③ 応答での指示（全 AI 共通・回収）: AI からの変更操作（上の対象）の応答に `usage_notice`
`トークン情報が未付与です。次を実行してください: looptrack issue usage attach <ID>` を付けます。
応答の時点ではその操作自体のスナップショットはまだありません。CLI は応答の後に ① で送り、MCP はフックが後から送ります。そのためこの指示は「この後に付かなかったら」実行するものです。

| 経路 | 指示の扱い |
| -- | -- |
| CLI | 応答の JSON に載るが、**CLI は自分の付与（①）が送信に失敗したときだけ標準エラーに出す**。付いたときは出さない。会話記録が無い（送るものが無い）ときも出さない（`usage attach` でも付けられないため） |
| MCP | ツール結果の文の末尾に足す。ただし**その利用者のフック（`via = mcp` のスナップショット）が直近 7 日に届いていれば出さない**（数秒後に ② が付けるので、毎回 `usage attach` を実行させて二重に送らせない）。フックが止まっていれば summary の未付与で回収する |
| クローズ | Done / Canceled にしたとき、その会話のトークン情報がイシューにまだ 1 件も無ければ、既定（警告のみ）の警告として `警告: <ID> をクローズしましたが、この会話のトークン情報が <ID> にまだありません。次を実行してください: …` を返す（フックの有無に関わらず） |

`usage attach` は ① と同じ収集を手動で 1 回だけするコマンドです（trigger `manual` + issue）。

クローズ時の必須化はフックを使わずにサーバのプロジェクト別ルール（`usage.require_on_close`）で行います。§9-1 のとおりどの経路でも判定は同じです。
状態を Done / Canceled にする時点では、PostToolUse がまだ走っていないので、判定は「その会話のスナップショットがそのイシューに 1 件以上ある」とします。起票・着手・コメントのどれかで付いていれば通ります。
無ければ 422（`rule: usage_required_on_close`・上書き可）を返します。メッセージに出すのは `looptrack issue usage attach <ID>`（手動で 1 件送るコマンド）と `--override "理由"` です。

| 項目 | 決定 | 理由 |
| -- | -- | -- |
| 「その会話」 | CLI は `X-Looptrack-Session` のセッション ID。そのセッションのスナップショットと同じ `conversation_id` のものも数える（再開でセッション ID が変わっても前の分が効く）。MCP は**その利用者のスナップショット**（会話を問わない）で判定する（`Mcp-Session-Id` を `session_id` に記録するようになっても、接続 ID は会話と結び付かないので判定には使わない。`service.Actor.usageSession`） | MCP の要求にはセッションを結ぶ情報が無い |
| 対象 | AI からの操作（MCP・セッション ID 付きの CLI）だけ。人がターミナルから閉じる操作・web・API 直接は判定しない | 人の操作には付けるトークン情報が無く、止めても付けようがない |
| CLI の順序 | **拒否されたときだけ**、先に `usage attach`（manual）で付けてから同じ状態変更を 1 回だけやり直す。付けられなければ（会話記録が無い等）拒否のメッセージのまま exit 1 | サーバの判定は操作の前、① の付与は操作の後なので、この会話で最初の操作がクローズだと必ず拒否される。常にクローズの前にも送る方式は、クローズのたびに会話記録を 2 回読み、行も増える。拒否された操作は何も変えていないのでやり直しは安全 |
| 既定 | ルールが無い・`require_on_close: false` は警告だけ（上の ③ のクローズの警告） | 利用者の決定（Q2: 通常は警告のみ、クローズ時だけ必須をプロジェクト別に） |
| 上書き | `--override "理由"`（API は `override_reason`）。`rule_override` イベントに rule `usage_required_on_close` と理由を残す | `verify_required_on_close` と同じ扱い |

### 9-6. 決まった語の英語の別名と、メッセージの言語（日英 2 言語）

英語で使う利用者のために、本システムが意味を読み取る日本語の決まった語には英語の別名を認めます。
あわせて v1.0.0 から、**利用者が読むメッセージを日本語と英語の 2 言語で出します**。
2 言語化の仕組みの詳細は「メッセージの 2 言語化」の項にあります。

#### 決めていること

| 項目 | 内容 |
| -- | -- |
| 別名の効き方 | **設定なしで常に**日本語と同じ扱い（プロジェクト・利用者ごとの切り替えは作らない）。1 つのイシューで日本語と英語が混ざってもよい。既存のデータは変えない |
| メッセージの言語 | **日本語と英語の 2 つ**（3 言語目を増やす作りにはしない）。利用者が読むものは 2 言語で出す。**AI しか読まないものも、案内の本文（MCP の `instructions` 本体・`guide` の本文・`kit/` に配る rules と skill の本文）は 2 言語化する**（v1.0.0 の公開前。下の「kit の rules と skill」）。**MCP のツールと入力項目の説明（`Tool.Description` と `jsonschema` タグ）も、接続ごとに利用者の言語で出す**。詳細は下の「メッセージの 2 言語化」 |
| 対象外 | 状態名（Todo / In Progress / In Review / Done / Canceled）・型（task / bug …）・ルールのキーは元から英語なので変えない。本文のその他の節（背景・内容・コメント）の見出しは意味を読まないので対象外 |

#### 別名の一覧

| 日本語（今の形） | 英語の別名 | 判定の規則 |
| -- | -- | -- |
| `## 受け入れ条件` | `## Acceptance criteria` | 見出しの語は英字の大小を問わない（`Acceptance Criteria` も可。大小の比較は ASCII の英字だけで、`ſ`・ケルビン記号を英字と読まない）。語の間の空白は 1 つ以上でよい。前後の空白の規則・コードブロック内を見出しとしないこと・次の `## ` までを範囲とすることは日本語と同じ（§9-3-1）。両方の見出しがあれば最初のものだけ |
| `## 検証コマンド` | `## Verify commands` | 同上 |
| `判断:` | `Decision:` | コメントの**先頭**（§9-3-6 と同じ。先頭の空白・改行は許さない）。英語は半角コロンだけ。英字の大小を問わない |
| `差し戻し:` | `Changes requested:` | 同上（GitHub のレビューの語に合わせる） |
| `フィードバック:` | `Feedback:` | 同上。未応答のフィードバックの問い合わせ（`internal/store/feedback.go` の `LIKE`）も英語の先頭語を含める。応答の判定（先頭語の無いコメント）も同じ |
| `セッション要約:` | `Session digest:` | 同上（§9-7）。日本語は半角・全角のコロン、英語は半角のコロンだけで、英字の大小を問わない |
| 確認モードの語（`確認して`・`調査して` … / `実装して`・`修正して` …） | 確認: check・investigate・look into・review・audit・analyze・explain・propose・plan / 実行: implement・fix・apply・create・write・add・remove・update・commit・merge・deploy・release・go ahead | 英語は単語の境界で、大小を問わずに判定する（`fixture` を `fix` と読まない）。日本語の語で決まればそれを使い、英語の語は日本語で決まらないときだけ見る（「deploy.sh を確認して」を英単語 deploy で実行モードにしない）。英語だけの依頼の中では、今の規則どおり実行系が勝つ |

#### 置き場所と実装の注意

- 見出し: 見出しの正規表現は `internal/domain/heading.go` の 1 か所にまとめ、そこに別名を持たせます。
  受け入れ条件の取り出しも検証コマンドと同じくコードブロックを見ます。コードブロックの中の `## 受け入れ条件` を見出しと読まず、節の中のコードブロックの `## ` で節を終えません。
  `require_on_close`（§9-3-4）・`next`・`verify_issue` はこの関数を使うので、一緒に効きます。
- 先頭語: `internal/domain/leadword.go` の表に英語を足して `internal/domain/testdata/leadword.json` に例を足します。
  SQL は英語の `Feedback:` を「先頭 9 文字の小文字化」と「大文字化」の両方で比べます。MySQL の小文字化はケルビン記号を `k` にし、SQLite は ASCII だけを変えます。片方だけだと結果がずれるからです。MySQL と SQLite の両方のテストで確かめます。
- 確認モード: `internal/client/hook/loop/taskmode.go` の正規表現です。
- サーバ側の判定（`require_on_close`・next・フィードバック）は経路を問わず効きます。
- 雛形（`acceptanceTemplate`）はメッセージの扱いに合わせて、**起票した利用者の言語**で入れます（英語なら `## Acceptance criteria`）。
  英語の別名は常に認めます。日本語の雛形と英語の雛形が同じプロジェクトに混ざっても、受け入れ条件は同じように取り出せます。

#### メッセージの 2 言語化

利用者が読む文面は `internal/i18n` の対訳表から取り出し、言語は要求ごとに決まります。
`lang` はグローバル変数には持ちません。呼び出しの経路（CLI の環境・HTTP の要求）から引き回します。

言語の決め方（優先順）:

| 順 | CLI・hook・デスクトップ版 | サーバ（Web・REST・MCP。`langFor`） |
| -- | -- | -- |
| 1 | 環境変数 `LOOPTRACK_LANG`（`ja` / `en`） | 問い合わせの `?lang=`（その要求だけ。画面を両方の言語で見るため。HTTP だけ） |
| 2 | CLI は応答の `Content-Language`（要求を出したときだけ。下の「応答の `Content-Language`」）。hook は CLI が残したそのサーバの写し（`hookstate.Lang`。下の「hook が読む言語の写し」）。デスクトップ版の画面はこの段を飛ばす | `X-Looptrack-Lang`（利用者が明示した指定。CLI が送る） |
| 3 | `LC_ALL` → `LC_MESSAGES` → `LANG`（`i18n.FromEnv`） | **利用者の設定**（`users.lang`。`/account` で選ぶ。NULL は設定なし） |
| 4 | 上のどれも日本語を示さなければ **英語**（既定） | `Accept-Language`（`q` を比べ、同値なら先に現れたほう） |
| 5 | — | 上のどれも日本語を示さなければ **英語**（既定） |

優先順を決める処理はサーバに 1 つだけ置きます（`internal/server/lang.go` の `langFor`）。
`reqLang`（HTTP）・`mcpLang`（MCP のツール）・`setupMCPLang`（setup と prompt）は、材料を渡して呼ぶだけにします。
経路ごとに書き分けると、同じサーバなのに経路によって効いたり効かなかったりするからです。

MCP ではヘッダに頼らず、サーバ側の状態（利用者の設定）から決めます。 MCP の接続設定はヘッダを持てないことが多く、
実際に `Accept-Language` を送ってくるクライアントはほとんどありません。
要求にヘッダが 1 つも無くても、`users.lang` があればその言語で返します（設定が無ければ英語）。
利用者が `/account` で選び直せば、接続設定を貼り直さなくても次の呼び出しから変わります。

利用者ごとの設定（`users.lang`）:

- 置き場は `users` の列 `lang` です（`migrations/0003_users_lang.sql`）。認証のたびに引いている行に相乗りするので、
  要求あたりの追加の問い合わせはありません。NULL は「設定なし」として `Accept-Language` の段へ進みます。
  空文字は保存しません。「設定なし」の表し方を NULL の 1 つに絞るためで、`store.SetUserLang` が空文字を NULL に直します。
- 値の制限（`ja` / `en` / NULL）は `store.SetUserLang` が持ちます。 MySQL には `CHECK (lang IN ('ja','en'))` が
  ありますが SQLite は `ALTER TABLE ADD COLUMN` に `CHECK` を付けられません。共通のドメイン操作の側が
  最後の砦になります。書き込み経路が増えても効きます。画面の `/account/lang` にも `i18n.Parse` があります。
  ただしそちらは入力を正規形に直して 400 を返すためのもので、制限そのものではありません。
- 画面は `/account` の「表示の言語」です（選択肢は設定なし / 日本語 / English）。設定なしにも戻せます。
- `LOOPTRACK_LANG` はこの設定より強く効きます。CLI は `LOOPTRACK_LANG` が実際に設定されているときだけ
  `X-Looptrack-Lang` を送ります。`Accept-Language` は環境変数が 1 つも無くても `en` を送ります（`i18n.FromEnv` の既定）。
  そのためそちらでは「利用者が明示したのか、既定で英語になっただけか」を見分けられません。
- ログインを経ない要求（ログイン画面・認証の失敗）は利用者が分からないので、従来どおり `Accept-Language` で決まります。
- CLI が手元で組み立てる文面（枠・表・案内・エラーの接頭辞）も、この設定に従います（下の「応答の `Content-Language`」）。
- PDF のレポート・デスクトップ版の文面はクライアント側で作るので、サーバの設定は効きません（`i18n.FromEnv` のまま）。
  hook も要求を出さずに文面を作りますが、言語の環境変数が無いときは CLI が残した写しを読みます（下の「hook が読む言語の写し」）。
  CLI でも要求を 1 本も出さずに終わる出力は `i18n.FromEnv` のままです。コマンド木・`--help`・引数の誤り・`issue init`・サーバの設定が無い案内がこれに当たります。
  宣言を受け取る応答がそもそも無いからです。

応答の `Content-Language`:

サーバは `langFor` で決めた言語を応答のヘッダ `Content-Language` で宣言します。
クライアントはこれを自分の手元で組み立てる文面の言語に使います。サーバが返した本文の言語と、CLI が付ける枠・案内の言語が割れないようにするためです。

- この宣言はクライアントが送った値の反響ではありません。優先順の 3 段目（`users.lang`）はクライアントが知らない情報です。
  `LOOPTRACK_LANG` を持たない利用者が `Accept-Language: en` を送っても、設定が `ja` なら `ja` が返ります。
  この割れ（サーバの文面は日本語・手元の文面は英語）を直すのがこのヘッダの目的です。
- 付ける場所は `withPrincipal` を通した後の 4 か所です（`internal/server/authn.go` の `api` と `web`、
  `internal/server/localmode.go` の `localAPI` と `localWeb`）。規則は 1 か所（`setContentLanguage`）に置いて
  呼び出しだけを 4 か所に置きます。`ServeHTTP` のような認証より前の層で付けると、principal がまだありません。
  すると `users.lang` の段を飛ばし、送られてきた値を返すだけになります（直したい割れがそのまま残ります）。
- 画面にも REST と同じく付けます。画面は実際に `reqLang(r)` の言語で描かれるので正しい宣言になります。
  経路によって効いたり効かなかったりする状態も作りません。`/static/` はこの 4 か所を通らないので付きません。
  言語で変わるヘッダがキャッシュ可能な応答に付かないので、`Vary: Accept-Language` も要りません。
- `/mcp` には付けません。 MCP のハンドラはこの 4 か所を通らず、言語は `mcpLang` / `setupMCPLang` が決めます。
  MCP のクライアント（AI）は手元で文面を組み立てないので、宣言を受け取る相手がいません。
- 認証を通らない応答（401 / 403・ログイン画面）は利用者が分からないので、`X-Looptrack-Lang` / `Accept-Language` の段で決まります。
- クライアント側: `internal/client/api` の `Client.OnLang` が応答の `Content-Language` を `i18n.Parse` して
  呼び出し側へ渡します。渡すのは読めたときだけです。ヘッダを返さない古いサーバでも `i18n.Parse` は英語を返します。
  `ok` を捨てると、日本語の利用者の手元が知らないうちに英語になってしまいます。
  CLI は `useServerLang` で配線します（`api.Client` を作るすべての場所）。`LOOPTRACK_LANG` が明示されていれば環境が勝ちます。
  「明示したか」の判定は新しく作らず、`X-Looptrack-Lang` を送るかを決めている判定と同じ形を使います。
- 配る順序の縛りはありません。 古いサーバはヘッダを返さないので、新しい CLI は環境の言語を使います。古い CLI は新しいサーバの
  ヘッダを読まないだけです。

hook が読む言語の写し:

hook はサーバに要求を出さないので、宣言を受け取れません。デスクトップアプリから起動したセッションには `LANG` も無く、
環境だけで決めると日本語の利用者にも注入と block の文面が英語で出ます。そこで CLI が宣言を受け取ったとき
（`useServerLang` の `OnLang`）に言語の語（`ja` / `en`）だけを写しに残します。hook はその写しを読みます。

- 決め方は `internal/client/hookstate` の `Lang` の 1 か所です。順は CLI と同じ `LOOPTRACK_LANG` → 写し → `LC_ALL` → `LC_MESSAGES` → `LANG` → 英語です。
  hook の core（`internal/client/hook/core`）と loop（`internal/client/hook/loop`）の `lang()` がどちらもこれを呼びます。
  hook だけを英語にしたいときは、`LANG` ではなく `LOOPTRACK_LANG=en` を使います（写しは `LANG` より強いため）。
- 置き場は資格情報と同じ looptrack の置き場（`usagesnap.StateDir`）の `display-lang/<鍵>` です。鍵は `usagesnap.ServerKey`
  （API の URL の SHA-256 の先頭 32 桁）で、URL そのものはファイル名に入りません。前後の空白・末尾の `/` と `/api/v1` は `ProjectKey` と同じく除きます。
  そのうえで scheme とホストを小文字にし、既定のポート（http の 80・https の 443）を落とします。パスの大文字小文字は区別したままです。
  CLI は書くときの接続先（`api.Client` の `BaseURL`）で、hook は自分の環境の `LOOPTRACK_API_URL` で引きます。どちらも同じ `ServerKey` を通ります。
  CLI が書くのは `BaseURL` の下への要求で受けた宣言だけです（`Client.OwnServer`）。`login --url` のように別のサーバへ出した要求の宣言は、接続先の鍵に入れません。
  別の言語のサーバに CLI を実行しても、その言語はほかのサーバのプロジェクトの hook に効きません。サーバで分けるのはそのためです。
- 作業ツリーでは分けません。表示の言語は利用者ごとの設定なので、`git worktree add` で作った作業ツリーのセッションも本体と同じ言語になります。
- hook の環境に `LOOPTRACK_API_URL` が無いときは写しを引かず、`LC_ALL` → `LC_MESSAGES` → `LANG` で決めます。
  CLI も接続先が無ければ要求を出さず、端末の設定で決めます（写しも書きません）。`issue init` は導入先の設定に `LOOPTRACK_API_URL` を書くので、
  導入した hook には接続先があります。
- 書くのは値が変わったときだけです。書けなくても CLI の動作は変えません。`LOOPTRACK_LANG` を明示した実行は `OnLang` を配線しないので書きません。
- 読めない写し（通常のファイルでない・16 バイトを超える・`ja` と `en` のどちらでもない）は写しが無いのと同じに扱います。
  開く前に通常のファイルかを確かめます。FIFO を開くと書き手が来るまで戻らず、hook の持ち時間を越えるからです。

置き場と形:

- `internal/i18n/` に `ja.json` と `en.json` を置いて `go:embed` で実行ファイルに含めます。
- ID は `<パッケージ>.<場面>.<内容>` の形です（例 `setupwiz.ask.mode`・`cli.err.not_found`・`server.api.err.not_found`）。
- 置換は名前つきの `{count}` 形式です。語順が言語で変わるので `%s` の位置には頼りません。
- 取り出しは `i18n.T(lang, "id", args)` です。文面を作る場所が相手の言語を知らないときは、`i18n.Errorf` / `i18n.Wrapf` で
  ID を持つ error を返します。出す側が `i18n.Text(lang, err)` で文面にします（`Error()` は ID を返すので、ログには ID が出ます）。
  もとの error を包む必要があるときは `Wrapf` を使ってください。`Errorf` は包まないので `errors.Is` が壊れます。
- 英語は 1 件のときに単数になる文面（"1 issue"）を使います。件数を埋め込む文面は `<ID>_one` に単数の文面を足し、呼び出しは
  `i18n.TN(lang, "id", n, ...)` にします。`n` が 1 で `<ID>_one` があるときだけ単数を使い、日本語は両方に同じ文面を置きます。
  error には `ErrorfN` / `WrapfN` を使います。別の文面へ埋める件数つきの語句には `MN`、テンプレートには `{{TN .Lang "id" n …}}` を使います。
  1 つの文面に件数が 2 つ以上あるときは、件数ごとの語句を別の ID（それぞれに `_one`）にして `MN` で埋めます。
  Web のスクリプトは同じ規則を `render.js` の `countText` に持ちます。単数の文面の抜けは `internal/i18n/lint_test.go` が見つけます。

抜けの検出は `internal/i18n/lint_test.go` ほかで行います。

- `ja.json` と `en.json` のキー集合が完全に一致することを確かめます（片方だけ足すと失敗します）。
- コード中の `i18n.T` / `M` / `Errorf` / `Wrapf` の ID を `go/ast` で集め、対訳表に無い ID があれば失敗させます。
  **ID は必ず文字列リテラルで渡してください**。変数で渡すと検査が追えずに抜けを見逃します。
- 対訳表にあってコードから参照されない ID も報告します（消し忘れの検出）。
- Web のテンプレートに書く ID は Go のソースに現れません。`go/ast` の走査だけでは拾えません。
  これは `internal/i18n/lint_test.go` の `collectTemplateIDs` で実装済みです。リポジトリ全体の `.html` を歩きます
  （先頭が `.` のディレクトリ・`testdata`・`vendor`・`node_modules` の下は除きます）。`{{T .Lang "id"}}` の形から ID を集め
  （`{{template "head" (headData .Lang (T .Lang "id"))}}` のように括弧の中にあるものも含みます）、
  上の 2 つの検査（対訳表に無い ID・どこからも使われない ID）の対象に足します。
  テンプレートでも ID は必ず文字列リテラルで書いてください（組み立てると拾えません）。
  集めた ID が 0 件だと、上の 2 つの検査は何も見ないまま緑になります。テンプレートが `{{T` を 1 つも使っていなかった
  間は実際にその状態でした。下限は `TestTemplateScanIsNotEmpty` で押さえています。
  画面の JS が使う ID は Go 側には現れません。テンプレートが埋め込むデータブロック
  （`board.html`・`hub.html`・`first_run_done.html` の `<script type="application/json" id="i18n">`）の中に
  `{{T .Lang "id"}}` として書き、JS はそれを読むだけです。`go/ast` の走査では拾えず、拾うのは上の `.html` の走査
  （`collectTemplateIDs`）のほうです。`server.web.board.*` は Go に 1 件も無く `board.html` のこのブロックにだけあります。
  `.js` のファイルそのものは走査しません。`.html` にも Go 側にも現れない ID を JS にだけ書かないでください。

日本語のラチェットは 2 本立てです。どちらも増えても減っても失敗します。減少を通すと残高が実態より多いまま残り、
減ったぶんだけ新しい日本語を気づかれずに足せてしまうからです。

| 検査 | 走査の対象 | 数える単位 | 許可一覧 |
| -- | -- | -- | -- |
| `TestJapaneseLiteralsDoNotIncrease`（`internal/i18n/jalint_test.go`） | リポジトリ全体の `.go`（`_test.go` を除く）・`.html`・`.js` | `.go` は日本語を含む**文字列リテラルの件数**、`.html` と `.js` は**コメントを除いた日本語の行数**（`japaneseLines`） | `jalint_allow_test.go` |
| `TestJapaneseMarkdownDoesNotIncrease`（`internal/i18n/jamd_test.go`） | **`//go:embed` を実際にパースして展開した `.md`**（実行ファイルに入って配られるもの） | 日本語を含む**行数** | `jamd_allow_test.go` |

`.md` の側は対象を列挙しません。「どの `.md` が利用者に届くか」は `//go:embed` が決めます。
リポジトリの `//go:embed` を読んで展開した結果を対象にします。列挙にすると、埋め込みのディレクトリに
`.md` を足した人が一覧も直さない限り気づかれずに検査から漏れるからです。テストが失敗したときはどの
`//go:embed` から何が来たかを失敗の文面に添えます。単位（件数と行数）が違うので一覧も合計も分けてあります。

この 2 つが見ないもの（意図して対象外にしているもの）:

- 埋め込まれない `.md`（`docs/` の日英 2 本立ての文書・`private/`・リポジトリのルートの `README` 類）。
  構成の一致は `internal/docscheck/`（`TestGuideStructure`・`TestKitStructure`）が見るので、行数まで二重には管理しません。
- `testdata/` の下と、先頭が `.` のディレクトリ（合成データ・記録と、別の作業ツリーの複製）。
- `_test.go`。公開物として配られます。テストの中の日本語は利用者に見せる文面ではないので、どちらのラチェットでも数えません。
  フィクスチャや注釈に実在の利用者名・内部の固有名を書かないことは、`deploy/public-scan.sh` が別に見ます。
- `.html` と `.js` のコメントの中の日本語（`{{/* … */}}`・`<!-- … -->`・`//`・`/* … */`）。開発者向けの注釈で
  画面には出ないので `japaneseLines` がコメントを外してから数えます。
  画面に出る文面のほうは穴ではありません。`{{T …}}` の仕組みは入っています（`template.FuncMap` の `"T": i18n.TFunc`）。
  `collectTemplateIDs` は 20 個の `.html` から ID を集めます（実測 396 件。空振りは `TestTemplateScanIsNotEmpty` が止めます）。
  日本語そのものも `TestJapaneseLiteralsDoNotIncrease` が `.go` と一緒に数えるので、`.html` も `.js` も残りは 0 件です。
  起票フォームの本文の見出しと「未記入」は、`board.html` が雛形と同じ ID（`domain.template.acceptance_heading`・
  `domain.template.empty`）で画面の文面に入れて JS に渡します。

対象:

| 対象 | 扱い |
| -- | -- |
| CLI の出力・ヘルプ・エラー、`doctor` / `issue init` の出力、ウィザード、Web の画面、HTTP のエラー、hook の差し戻しと ask の文面、デスクトップ版のトレイと通知、MCP の `setup` が返す導入の手順 | **2 言語化する** |
| `kit/` に配る rules と skill の本文 | **2 言語化する**（下の「kit の rules と skill」。対訳表ではなくファイルで持つ） |
| 書き出す成果物（課題管理表の xlsx・トークンレポートの PDF と xlsx） | **2 言語化する**。言語は**出力を要求した利用者**で決まる（サーバが組み立てるものは `reqLang`、手元で組み立てる PDF は `i18n.FromEnv`）。サーバが返す集計 JSON の**描画済みの文字列**（`period` など）をそのまま埋めない。出す側が機械可読な値（`from` / `to`）から描く（描画済みの文字列を渡すと、出す側の言語に関係なくサーバ側の言語で出る） |
| MCP の `instructions` 本体・`guide` の本文 | **2 言語化する**（2026-09-21 の利用者の決定。当初は「AI しか読まない」として日本語のままにしていた。下の「採らなかった案」）。`instructions` は**言語ごとに `*mcp.Server` を作り、接続（要求）の言語で選ぶ**（`mcp.ServerOptions.Instructions` は `mcp.NewServer` のときに固まり、要求ごとには差し替えられない。SDK の `NewStreamableHTTPHandler` は要求ごとに `getServer` を呼ぶので、そこで選ぶ）。`guide` は `Compose(lang, …)` が組み立て、**長い共通規則は対訳表ではなくファイルで持つ**（`internal/guide/common.md` ↔ `internal/guide/en/common.md`。`kit/` と同じ `en/` の規約。構成の一致は `internal/docscheck` が確かめる） |
| MCP の `Tool.Description` と入力項目の `jsonschema` タグ（ツール 23・入力項目 88 の計 111 か所）と、サーバの表示名（`serverInfo.title`） | **接続ごとに利用者の言語で出す**（2026-09-21 の利用者の決定。当初は日本語のままにしていた。下の「採らなかった案」）。`instructions` と同じく**言語ごとの `*mcp.Server` にその言語で登録**し、要求の言語で選ぶ（サーバは起動時に言語ごとに 1 つだけ作る）。言語の決め方は `instructions` と同じ（利用者の設定 `users.lang` が `Accept-Language` より強い）。ツールの説明は登録のときに `i18n.T` で引く。入力項目の説明は、構造体の `jsonschema` タグに**文面ではなく対訳表の ID**（`server.mcp.arg.…`）を書き、登録の前にスキーマを作って ID を文面に置き換えてから `Tool.InputSchema` に渡す（SDK は `InputSchema` があれば反射で作り直さない。`internal/server/mcp_tooldef.go`）。タグの ID は i18n の検査（`internal/i18n/lint_test.go`）が集めるので、表に無い ID・日本語を直に書いたタグは組み立ての時点で落ちる |
| MCP の prompts（`loop`・`review`・`setup`）の本文・題・説明・引数の説明 | **2 言語化する**。本文は `instructions` と同じく日本語の正本と英語版を定数の組で持ち、`promptText` が選ぶ（`internal/server/setup.go`）。題・説明・引数の説明・認証のエラー・プロジェクトの指定の一文は対訳表から引く。`instructions` と同じく**言語ごとの `*mcp.Server` にその言語で登録**し、接続（要求）の言語（`mcpConnLang`。利用者の設定 `users.lang` が `Accept-Language` より強い）で選ぶ（`internal/server/mcp.go` が言語ごとのサーバに `addSetupMCP` で登録する） |
| DB に残る記録の文面（起票の雛形・verify の記録としてイシューに追記するコメント） | **書いた利用者の言語で入れる**。言語は表示と同じ決め方（REST は `reqLang`・MCP は `mcpLang`。どちらも `langFor`）で決め、`service` へは引数で渡す（`Create`・`RecordVerify` の `lang`）。**書いた後に表示の言語を変えても書き換えない**（既存の記録は書いたときの言語のまま。1 つのイシューに日英の記録が混ざってよい） |
| hook の判定に使う日本語の語（確認モードの語など） | **訳さない**（語そのものが判定に使われる）。表示用の文面と定数を共有している場合は、定数を分ける |

原則は「人の目に触れうるものは 2 言語化する。AI しか読まないものも、規則と手順を伝える案内の本文は 2 言語化する。迷ったら 2 言語化する側に倒す」です。
対象外に残るのは判定に使う語だけです。

AI 向けの案内は 2 言語化された文面を目印にしません。

案内文（`guide` の共通規則・MCP の `instructions` と prompts・`init` が置く案内節・`docs/AI-GUIDE.md`）では、
2 言語化された文面のリテラルを「『…』と出たら〜しなさい」の目印にしてはいけません。
案内文そのものが 2 言語になっても同じです。訳した先の語を目印にすると、その言語でしか効かない案内になります。
通知は利用者の言語で出るので、英語で動く AI にはその語が現れずに促しが届きません。
しかも壊れてもテストは緑のままです。英語環境の AI が何のエラーも出さずに従わなくなるだけです。「日本語で判定している」箇所が 2 言語化で気づかれずに壊れるのと同じ構図です。

| 目印の作り方 | 例 |
| -- | -- |
| **① 通知が示す looptrack のコマンドを指す**（最優先。ASCII で、どの言語の文面にも `{command}` として入る） | 「結果に `looptrack issue usage attach <ID>` が示されたら、そのコマンドを実行する」 |
| **② コマンドを示さない通知は、条件を言葉で説明する** | 「ツールの結果とは別の行で、`setup` ツールか更新のコマンドを示す注記が付いていたら」 |
| ③ AI が**書く**側の取り決めの語は目印にしてよい | コメント先頭の `フィードバック:` / `判断:` / `差し戻し:`（利用者の言語で変わらず、サーバも同じ語で判定する） |

検査は `internal/i18n/aiguide_marker_test.go` です。対訳表の「日本語にだけある文面」を案内文（リポジトリ全体の Go の文字列リテラルと
上の Markdown）が含んでいたら失敗します。あわせて、AI に行動を促す通知がどの言語でも `{command}` を持つこと（= ① の目印が必ずあること）も確かめます。

kit の rules と skill:

`kit/` に配る rules と skill の本文は、AI しか読みませんが 2 言語化します。v1.0.0 の公開前の決定で、公開版を英語圏の利用者が
自分で読んで直せることを優先しました。対訳表（`ja.json` / `en.json`）は使わずにファイルで持ちます。

経緯: 当初は「AI しか読まないので `kit/` の rules は日本語のまま（2 言語化の対象外）」としていました。
これを 2026-09-20 に利用者の判断で撤回しました。下の「採らなかった案」にも残しています。kit を読んで直すのは英語圏の利用者も同じです。
日本語のままでは OSS として公開しても手を入れられません。v1.0.0 の公開前に rules と skill を全部英語にします。

| 決めごと | 内容 |
| -- | -- |
| 範囲 | `kit/` に配る rules と skill の本文を**全部**。加えて、**`kit/README.md` も英訳する**（2026-09-20 の利用者の決定）。配り物ではないが、kit の構成を読んで直すのは英語圏の貢献者も同じなので範囲に含める |
| `kit/README.md` の置き場（例外） | **ルートと同じ 2 本立て**にする（`kit/README.md` が英語・`kit/README.ja.md` が日本語。互いへのリンクは H1 の直後に 1 行）。下の `en/` の規約を当てはめないのは、**`kit/README.md` が配布物ではない**ため（`kit/embed.go` が配るのは `core/` と `loop/` の下だけ）。`docscheck` の `kitMD` は、この 1 対だけを明示して登録する（下の「検査」）。実装は `kit/README.md` を英語に書き直し、日本語を `kit/README.ja.md` に移した |
| 置き場 | **日本語が正本で今の場所のまま**、英語は同じディレクトリの `en/` に同じファイル名（`kit/loop/rules/background-process.md` ↔ `kit/loop/rules/en/background-process.md`）。正本を動かさないのは、kit のパスを `manifest.json`・hook の配線・`internal/client/kitinit` が参照しているため（`README.md` / `docs/guide/` は英語が上位だが、あちらは配線に使われていない） |
| 配り方 | **rules も skill も導入時の言語の 1 本だけを置く**。rules は `.claude/rules/looptrack-loop/<名>.md`、skill は `.claude/skills/<名>/SKILL.md` で、どちらも `en/` は置かない。Claude Code は `.claude/rules/` の下の md を階層ごと読むので、rules の日英の両方を置くと両方が毎セッション文脈に入る（2026-11-30 の利用者の決定。導入先で英語の 5 本だけで 99,360 字が入った）。言語を変えたら init を打ち直す |
| 読む側 | init が**導入時の**言語（hook の文面と同じ決め方で、導入する接続先について決まる。下の `hookstate.Lang` の順を、導入する接続先の URL で引く）の本文を置く。rules の hook（`session-start-rules`・`user-prompt-rules`）は、**実行時に** `hookstate.Lang` の順（CLI と同じ `LOOPTRACK_LANG` → `LOOPTRACK_API_URL` のサーバの写し → `LC_ALL` → `LC_MESSAGES` → `LANG`）で決めた言語が EN なら `en/` を先に探し、無ければ正本の位置のものを読む。導入先では正本の位置に導入時の言語の本文があるので、求めた言語にかかわらず置かれている本文を注入する。導入先に置き場が無いときは kit に埋め込んだ日英から選ぶ。以前の init が置いた `en/`（rules と skill）は次の init と `--remove-loop` で片付ける（配布物と同じ内容のときだけ。手で変えたものは残して注意を出す） |
| 例外 | Codex・Copilot の `AGENTS.md` は生成物なので、写す本文は**導入時の**言語で決まる（言語を変えたら `looptrack issue init` を打ち直す）。skill も同じく導入時の言語で決まる（言語を変えたら `looptrack issue init` を打ち直す） |
| 検査 | `go test ./internal/docscheck/` の `TestKitStructure` が、見出しの階層の並び・コードブロックの数・表の数・注入の印（`<!-- looptrack:inject … -->`）・相対リンクの一致を確かめる（`docs/guide/` と同じ関数を使い回す）。訳の無いファイルは落とさない（訳した分だけ検査するラチェット）。**`kit/README.ja.md` と `kit/README.md` もこの検査の対象**（`kit_test.go` の `kitMD` が、`en/` の規約の外にあるこの 1 対だけを明示して登録する。正本が `kit/README.ja.md`・訳が `kit/README.md` で向きが逆なので、`en/` の振り分けには任せられない） |

Web の画面:

| 対象 | 方式 |
| -- | -- |
| HTML テンプレート | `template.FuncMap` に `T` を足し、`{{T .Lang "server.web.login.title"}}` と書く。**テンプレートは 1 本のまま**（日英 2 本にすると文面が離れ、片方だけ更新されたときに気づけない） |
| 画面の中の JS | 画面を返すときに、**その画面が使う文面だけ**を `<script type="application/json">` で埋め込み、JS がそれを引く。対訳表を API で丸ごと公開しない。埋め込むのはデータブロックなので、CSP のインラインスクリプト禁止（§10）には当たらない |

テストの注意: 既定の言語は英語です。そのため日本語の文面を検査するテストでは必ず言語を固定してください。
HTTP では `Accept-Language: ja` で固定します。CLI と hook では `LOOPTRACK_LANG=ja` です。
子プロセスで `looptrack` を起動するテストでは、子プロセスの環境にも `LOOPTRACK_LANG=ja` を渡します。
渡さないと実行する機械の `LANG` で結果が変わります。

#### 採らなかった案

| 案 | 採らなかった理由 |
| -- | -- |
| プロジェクトの言語設定（`lang`）で片方だけを認める | 設定と移行の手間が増える。語が衝突しないので、両方を常に認めても誤判定が起きない |
| ~~v1.0.0 でメッセージをプロジェクト単位・利用者単位で切り替える~~（**2026-09-20 に覆した**） | 当初は「対象が広く公開を遅らせる。AI は日本語の指示を読めるので、別名だけで英語の利用者の書く側は困らない」として見送った。**利用者の判断で v1.0.0 の範囲に入れ直した。**読む側が日本語のままでは、OSS として公開しても英語の利用者が使えないため |
| ~~`kit/` に配る rules と skill は日本語のまま（2 言語化の対象外）~~（**2026-09-20 に撤回**） | 当初は「AI しか読まないので対象外。正本が 2 つに割れると AI の従う規則が言語で変わる」として日本語のままにしていた。**利用者の判断で撤回し、v1.0.0 の公開前に rules と skill を全部英語にすることにした**（`kit/README.md` も範囲に含める）。公開版を英語圏の利用者が自分で読んで直せることを優先する。置き場と配り方は上の「kit の rules と skill」 |
| ~~MCP の `instructions` 本体と `guide` の本文は日本語のまま（2 言語化の対象外）~~（**2026-09-21 に撤回**） | 当初は「AI しか読まない。正本が 2 つに割れると、AI の従う規則が言語で変わる」として日本語のままにしていた。**利用者の判断で撤回し、kit の rules・skill と同じく 2 言語化することにした**。kit で同じ理由を撤回したのと同じ判断で、`guide` は `looptrack issue guide` として利用者の端末にも印字されるため（英語で動く AI に日本語の規則だけを読ませる形が残る）。**MCP の `Tool.Description` と `jsonschema` タグはこの決定に含まなかった**（同じ日の別の決定で 2 言語化した。次の行） |
| ~~MCP の `Tool.Description` と `jsonschema` タグは日本語のまま（2 言語化の対象外）~~（**2026-09-21 に撤回**） | 当初は「AI が読むための文面で、利用者の画面には出ない。正本が 2 つに割れると AI の従う規則が言語で変わる」として日本語のままにしていた。**利用者の判断で撤回し、接続ごとに利用者の言語で出すことにした**（同じサーバに日英の利用者が同時に繋いでも、それぞれ自分の言語になる）。ツールの使い方を決めるのは AI なので、`instructions` を 2 言語化しても、ツール定義が日本語のままでは英語で動く AI に日本語の規則が残る |
| 入力項目の説明を `jsonschema` タグに日本語の正本のまま残し、英語だけを対訳表から引く | タグと `ja.json` の 2 か所に正本ができ、片方だけ直すと黙って食い違う。タグには ID を書き、文面は対訳表だけに置いた |
| 原文をキーにして英訳だけを表に持つ（gettext 的な方式） | 既存コードを `T("…")` で包むだけで済むが、原文を直すたびにキーが変わり、訳が静かに外れる。ID を付ける正攻法を採った |
| 3 言語目を増やせる作りにする | v1.0.0 では日英の 2 つに絞る。対訳表の形は増やせるが、増やす前提の抽象を先に作らない |

### 9-7. セッション要約（別の端末のセッションに作業の文脈を渡す）

同じ利用者が別の端末で作業を引き継げるよう、AI が書く要約を**印付きのコメント**としてイシューに残します（v1 では新しいテーブルを足しません）。
会話の記録そのものは運びません。規則（印・見出し・パスの正規化・秘密の検査・本文の上限）は `internal/service/digest.go` の
`prepareComment` の **1 か所**に置き、コメントを作る経路（`AddComment`（REST・MCP・CLI の `comment`）と状態の変更と同時のコメント）はすべてそこを通ります。
ハンドラ（REST・MCP・CLI・Web）には書きません。経路によって効いたり効かなかったりするからです。

#### 形

```text
セッション要約: <端末のラベル>
branch: <ブランチ>
head: <HEAD の SHA>
ai: <claude-code | codex | copilot | other>

（本文: 利用者の指示の要旨・決定と理由・試して捨てたこと・現在地・次の一手）
```

| 項目 | 決定 |
| -- | -- |
| 印 | 本文の**先頭**が `セッション要約:`（全角コロン可）か `Session digest:`（英字の大小を問わない・半角コロンだけ）。判定は §9-3-6 の先頭語と同じ `domain.LeadWord`（種別 `"digest"`）。先頭の空白・改行は許さない |
| 端末のラベル | 1 行目の印の後ろ。前後の空白を除いて空でなく、64 文字まで・制御文字なし |
| 見出しの必須項目 | **8 行目まで**（1 行目を含む）に `branch:`・`head:`・`ai:` の行が 1 つずつ。順は問わない。キーは ASCII の大小を問わず、コロンは半角・全角のどちらでもよい。branch は空白を含まない 255 バイトまでの名前、head は 16 進 7〜40 桁、ai は `claude-code`・`codex`・`copilot`・`other`（小文字のまま）。同じキーが 8 行目までに 2 つあれば拒む（どちらを読むかで食い違わないため）。ほかの行（`machine:` などの見出しの続きや本文）は見ない |
| 本文の上限 | **16 KiB**（16,384 バイト。`service.MaxDigestBytes`）。パスを置き換えた**後**の、保存する形で数える |
| 要約でないコメント | 本文を変えない（`path_hints` も見ない。上限・見出しもかけない）。秘密の検査だけは当て、拒むか注記で通すかはプロジェクト別ルール `comment.reject_secret`（既定は拒む・§9-1）で決める。要約の秘密はルールに関わらず拒む |

#### パスの正規化（`path_hints`）

サーバは端末のパスを知らないので、置き換える値は**クライアントが要求に添えます**。添えなければ何も置き換えません。

| 欄 | 中身 | 置き換え先 |
| -- | -- | -- |
| `roots` | git の作業ツリーのルート。`git rev-parse --show-toplevel` の文字列（literal）と realpath、macOS の `/private/tmp`・`/private/var`・`/private/etc` の有無を入れ替えた形 | `.`（`/Users/me/proj/a.go` → `./a.go`） |
| `home` | 利用者のホームディレクトリ（`$HOME`。Windows は `USERPROFILE`） | `~` |
| `machine_local` | その端末にしか無い置き場（hook の `scratchpad_dir`・`transcript_path` のディレクトリ・AI の会話記録の置き場） | `<machine-local>` |

- 値は絶対パス（`/…`・`C:\…`・`C:/…`・`\\…`）で、ルートそのもの（`/`・`C:\`）でなく、制御文字を含まず 4,096 バイトまで。1 つの欄に 32 件まで。外れれば 400（`invalid_argument`）。末尾の区切りは除いて比べます。
- 置き換えは**長い値から順に**、本文を左から 1 回だけ読みます（置き換えた結果をもう一度置き換えない）。同じ値が 2 つの欄にあれば `roots`・`machine_local`・`home` の順に先のものを採ります。
- 当たるのは語の境界だけです。値の前が先頭か、パスに使う文字（英数字・`_` `-` `.` `~` `/` `\`）でない文字（日本語の文字を含む）で、
  値の後ろが区切り（`/`・`\`。区切りは残す）か、終わりか、英数字・`_` `-` `.` でない文字のときです（`.` は後ろが英数字・`_` `-` `.` でなければ文の句点として境界と読む）。
  `/Users/me/proj` は `/Users/me/proj2/…`・`/Users/me/proj.bak/…`・`/x/Users/me/proj/…` の中では当たりません。大小は区別します。
- **CLI**（`looptrack issue comment`）は本文が要約のときだけ `path_hints` を自分で集めて添えます（`internal/client/pathhint` の `Collect` の 1 か所。
  作業ディレクトリと `CLAUDE_PROJECT_DIR` の git のルート（git を起動せず `.git` を上へたどる。`hookio.GitRoot`）とその realpath・`/private` の形、`HOME`、
  `LOOPTRACK_MACHINE_LOCAL`（OS のパスの区切りで複数）と、実在する `~/.claude/projects`・`$CLAUDE_CONFIG_DIR/projects`・`~/.codex/sessions`・`$CODEX_HOME/sessions`）。
  要約でないコメントには添えません（古いサーバは知らないキーを 400 で拒むため）。
- **MCP** の `add_comment` は任意の引数 `path_hints`（同じ形）を受けます。REST は本文の `path_hints` です。
- **`looptrack session digest <ID> [-|<ファイル>]`** は要約を送る CLI の入口です（ファイルを省くか `-` なら標準入力）。本文に欠けた見出しの行だけを足し、
  あとは `issue comment` と同じ経路（`internal/client/cli` の `postComment`。`path_hints` も同じ `Collect`）で送ります。同じ本文なら送る要求はバイト一致します（`internal/clitest` の `TestSessionDigestSameAsComment`）。
  検査（見出しの形・秘密・上限）はサーバの 1 か所のままで、拒まれたらサーバの理由（行番号と規則の語）だけを `エラー: …` で出して終了コード 1 です。足すのは次の行だけです。
  - 先頭の空白・空行は除きます。本文が印（`セッション要約:`・`Session digest:`）で始まらなければ、`<印> <端末のラベル>`・`branch: …`・`head: …`・`ai: …` の 4 行と空行を本文の前に足します。印は利用者の言語のもの（日本語は `セッション要約:`、英語は `Session digest:`）です。
  - 印で始まるなら、1 行目の端末のラベルが空のときだけラベルを足し、**8 行目までに無い** `branch:`・`head:`・`ai:` の行をこの順で 1 行目の直後に足します。書いてある行は値の形が違っても書き換えません。改行は 1 行目に合わせます（CRLF なら CRLF）。
  - 値: 端末のラベルは `LOOPTRACK_MACHINE_LABEL`（無ければホスト名の最初の `.` より前）、branch は作業ディレクトリでの `git rev-parse --abbrev-ref HEAD`（ブランチから外れていれば `HEAD`）、head は `git rev-parse HEAD`、ai は `X-Looptrack-Session` / `X-Looptrack-Agent` と同じ環境変数から決めた種類（`claude-code`・`codex`・`copilot`、分からなければ `other`。`session.AIKind`）です。足す行が要るときだけ git を起動し、決められなければ要求を送らずに止めます。
  - 行を足すと元の 2 行目より後ろが下がるので、元が 6〜8 行目にあった見出しの行が 8 行目より後ろへ押し出されることがあります。そのときはサーバが「その行が無い」と拒みます（黙って通らず、その場で分かる）。
- **`looptrack session pull <ID> [--limit N]`** はイシューのコメントのうち要約（先頭語が `digest`）を新しい順に N 件（既定 3）取り出し、
  作業コピーと同じ置き場の `.claude/.looptrack-work/<ID>-digest.md`（派生物なので上書きする）に書いて、標準出力にも同じものを出します。足すのは見出しの行（イシューの ID・件数・各要約の時刻とコメントの番号）だけで、本文はサーバに保存された形のまま（端末のパスは置き換え済み）です。書いた場所はプロジェクトのディレクトリからの相対で標準エラーに出します。要約が無ければその旨を出して終了コード 0 で、ファイルは書きません。読むのは既存の `GET /issues/{id}` の `comments` で、サーバの API は足していません。
- 同じ本文を同じ手がかりで 3 経路から送ると、保存される本文はバイト一致します（`internal/service/digest_test.go`・`internal/server/digest_test.go`）。

#### 秘密の検査と拒否

| 拒否 | コード | 文面に出すもの |
| -- | -- | -- |
| `domain.FindSecret` に当たる（置き換えた後の本文） | 422 `comment_secret` | 行番号と規則の語（`SecretFinding.Label`。例 `Bearer …`・`token: …`）だけ。値は出さない。値を `***` に置き換えて送り直す案内を付ける |
| 上限を超える | 422 `comment_too_long` | 長さと上限 |
| 見出しが形に合わない | 422 `digest_header` | 欠けた・形の違う・重なったキーと、見出しの形 |
| 状態の変更と同時のコメントが要約 | 422 `digest_on_status` | `comment` の経路で送る案内（状態も変えない） |

拒んだときはコメントも記録（`issue_events`）も残しません。検査の順は「手がかりの検査と置き換え → 上限 → 見出し → 秘密」です。
`FindSecret` は散文にも当たります（実測: 実際の会話記録 925 行のうち 10 行。規律の文章の引用で、`bearer[ \t]+\S+` や `token:` の形）。
要約も AI の書く散文なので同じ誤検知が起きます。拒否の文面に、語を言い換えるか `***` に置き換える案内を入れているのはそのためです。

#### 記録（`issue_events`）

要約のコメントの記録（kind `comment`）の `detail` に `"kind": "digest"` を付けます（`{"seq": N, "kind": "digest"}`・添付があれば `attachments` も）。
要約でないコメントの記録には付けません。最新の要約は `kind = 'comment' AND JSON_UNQUOTE(JSON_EXTRACT(detail, '$.kind')) = 'digest'` の
最大の `id` で引けます（イシュー・プロジェクトごと。`session_id` に書いたセッションが残る）。`summary` と `next` に載せるときはこれを使います。
要約は状態の変更と同時には受けない（`digest_on_status`）ので、kind `status` の記録を見る必要はありません。

#### summary と next に載せる（`latest_digest`）

`GET /projects/{slug}/summary` の `in_progress[]` の各項目と、`POST /projects/{slug}/next` が返すイシューに、最新の要約を `latest_digest` として載せます。
引くのは `internal/store/digests.go` の `LatestDigests`（上の記録の印の最大の `id` と、その `detail.seq` のコメントの本文の先頭 1,200 文字。対象のイシューの一覧に絞った 1 クエリ）で、
形と判定は `internal/service/digest_latest.go` の 1 か所です（REST・MCP・CLI・SessionStart の hook はそれを読むだけ）。先頭語の LIKE で `comments` を探さないのは、規則（`domain.LeadWord`）を SQL に写さずに済むからです。

| キー | 中身 |
| -- | -- |
| `excerpt` | 1 行目（印と端末のラベル）と見出しの項目（先頭の 8 行（`domain.DigestHeaderLines`）の中で `domain.DigestHeaderField` が読める `branch`・`head`・`ai` の行）を除いた、空でない先頭の 8 行（`service.DigestExcerptLines`）。見出しの項目は数えもしない（数えると見出しだけで 3 行を使い、本文の末尾の「次の一手」などが切れる）。400 文字（`service.DigestExcerptChars`）を超えたら切って `…` を付ける |
| `machine_label` | 1 行目の端末のラベル |
| `created_at` | 要約の記録の時刻（RFC 3339・UTC） |
| `age` | 作成からの経過（`started_ago` と同じ形・要求の言語） |
| `session_id` | 要約を書いたセッション（記録の `session_id`。MCP の要約を会話に結んだものは、着手の判定と同じ `service.StarterSession` で結んだ値） |
| `other_session` | 要求の `X-Looptrack-Session` と比べられるとき（`service.ComparableSessions`）だけ出す。違えば `true`、同じなら `false`。比べられない（どちらかが空・CLI のセッション ID と MCP の接続 ID）ときはキーごと出さない |

- 要約が無いイシューには `latest_digest` を付けません。既存のキーは変えません。
- **文面に出すのは `other_session: true` のものだけ**です（CLI の `summary` と、それを呼ぶ SessionStart の注入文・`next` の `text`・MCP の `project_summary`）。
  自分のセッションが書いた要約と、比べられない要約は出しません（JSON には載ります）。出す形は「※ <ID> の最新のセッション要約は別のセッションが書いたものです（<ラベル>・<経過>前）:」の後に、抜粋を 2 文字字下げして並べます。
- 書いた利用者は問いません（同じイシューの要約なら、同じ利用者の別の端末のものも、ほかの利用者のものも載ります）。

#### 引き継ぎの鮮度ガード（`LOOPTRACK_LOOP_HANDOFF_BACKEND=issue`）

kit/loop の Stop hook `stop-handoff-freshness`（`internal/client/hook/loop/handoff.go`・判定は `handoffdigest.go`）の判定先の 1 つです。
ほかの backend（`file`・`auto-memory`・`command`）と同じく、PostToolUse `post-work-complete-handoff-mark` が積む作業完了のマーカー
（`<状態>/handoff-pending.d/<session_id>`）があるときだけ判定します。hook の名前と配線は増やしていません。

- **読むもの**: `looptrack issue summary --limit 0 --json` を、hook の入力の `session_id` を `LOOPTRACK_SESSION_ID` に明示して 1 回だけ呼びます（実行ファイルは `LOOPTRACK_LOOP_ISSUE_CLI` → 実行中の `looptrack`）。
  要求は `X-Looptrack-Session` 付きの `GET /projects/{slug}/summary` 1 本です。
- **対象のイシュー**: `in_progress[]` のうち `own_session: true`（要求のセッションが着手した）のものだけです。`other_session: true` は別のセッションの作業なので見ません。
  どちらも付かないもの（着手のセッション ID が分からない Web・手で打ったシェルの着手、CLI と MCP で比べられないもの、`own_session` を返さない古いサーバ）は**判定の対象にせず**、
  止めずに注意（イシューの ID を並べる）で知らせます。誤って差し戻すと、利用者が着手したイシューに AI が要約を書くよう迫られるからです。
- **新しいとみなす条件**: 対象のイシューの**すべて**に、`latest_digest` があり、それがこのセッションのもの（`other_session: false`、またはキーが無く `session_id` が要求のセッション ID と同じ）で、
  `created_at` が完了のマーカーの更新時刻（秒に丸める。`created_at` は秒までなので、完了と同じ秒の要約を古いと見ない）より前でないこと。
  対象が 1 つも無い（close した後の Stop など）ときも新しいとみなします。新しければマーカーを畳みます。
- **古いとき**: Stop を 1 回差し戻します（回数の扱いは `file` と同じ。Claude Code などは `stop_hook_active`、Copilot は差し戻しの写し）。理由の文には、
  これまでどおり完了のイベントの行とマーカーのパスを出し、足りないイシューごとの理由（無い・完了より古い・別のセッションのもの）と、送るコマンド `looptrack session digest <ID> -` をイシューの ID を埋めて並べます。
- **サーバに届かない・遅い・応答が読めない（fail-open）**: 止めません。注意を 1 つ（`systemMessage`）出して通し、**マーカーは畳みません**（つながった後の Stop でもう一度確かめます）。
  summary は 1 要求 2 秒で打ち切り（CLI の `summaryTimeout`）、子プロセス全体も 5 秒（`digestFetchTimeout`。hook の打ち切り 9 秒より短く）で打ち切ります。
  止めないのは、オフラインの端末でどのターンも終えられなくなるのを避けるためです。代わりにオフラインの間は、マーカーが残る限り Stop のたびに注意が出ます。
  hook の入力にセッション ID が無いときも、判定できないので注意を出して通します（このときはマーカーを畳みます）。
- **時計**: `created_at` はサーバの時刻、マーカーは端末の時刻です。端末の時計が進んでいると、送った直後の要約を「古い」と見て 1 回だけ差し戻すことがあります（差し戻しは 1 回なので、作業は止まりません）。
- 作業完了を検知したとき（PostToolUse）は、backend が `issue` なら送るコマンドの案内を 1 行足します。
- **プロジェクト別ルール `session.digest_required`（§9-1）**: 入なら、backend が `file`・`auto-memory`・`command` でも同じ判定を足します。値は同じ `summary` の応答の
  `session_digest_required` で知るので、ルールのためだけの要求は足しません。そのかわり backend が `issue` でなくても、**完了のマーカーが積まれている Stop では `summary` を 1 回読みます**
  （マーカーが無い Stop では読みません。届かなければ 2 秒で打ち切り、ルールが分からないので backend の判定だけで決めます。注意も出しません）。
  **読むのは backend の判定を済ませた後で、hook の持ち時間（入口で決めた 9 秒の締切）の残りの中でだけです**（`digestBudget`）。
  打ち切りは「残り − 1 秒」と 5 秒の短いほうで、残りが 1.5 秒（`digestMinBudget`）より短ければ読みません。
  backend の判定（`command` は 8 秒まで）の前に固定の 5 秒で読むと、合わせて持ち時間を越え、入口の打ち切りが何も出さずに通します。
  ルールが切のプロジェクトでも、backend が差し戻すはずの Stop が黙って通っていました。
  残りが足りずに読まなかった・打ち切ったときは、ルールの側だけを fail-open にします。backend の判定で決め（差し戻すなら backend の文面のまま差し戻し、
  通すならマーカーも backend の判定どおりに畳む）、通すときだけ、ルールを確かめていない旨の注意を 1 行出します。backend の判定は落としません。
  backend が差し戻すときも、残りがあれば `summary` を読みます。差し戻しは 1 回だけ（`stop_hook_active`）なので、要約の理由も同じ 1 回に並べるためです。
  backend と要約の**両方が通ったときだけ**通し、差し戻しの理由には両方の理由を並べます。backend が判定しない（`command` の判定コマンドが空・0 と 1 以外を返した・知らない backend）ときは、要約が足りなければ要約の理由だけで差し戻し、足りていれば従来どおりマーカーに触れずに通します。
  切・未設定なら、backend の判定だけです（backend `issue` はルールに関わらず要約で判定します）。
- テスト: `internal/client/hook/loop/handoffdigest_test.go`（差し戻し 4 形・通過・判定の対象・fail-open と、`file` が要約を見ない対照。ルールの入・切は `TestHandoffDigestRequiredRule`。
  持ち時間は `TestHandoffDigestRuleBudget`（7.5 秒後に「古い」と返す判定コマンドと 2 秒かかる `summary` で差し戻すこと・残りを越える `summary` を打ち切って注意で通すこと）と `TestRuleDigestsSkipsWhenBudgetShort`）。サーバ側の `own_session` と CLI の `--json` の素通しは `internal/server/digest_latest_test.go`、ルールの値と `guide` の文は `internal/server/session_digest_rule_test.go`。

#### 採らなかった案

| 案 | 採らなかった理由 |
| -- | -- |
| ハンドラ（REST・MCP・CLI）ごとに正規化・検査を書く | 経路によって効いたり効かなかったりし、「3 経路でバイト一致」が保てない |
| サーバが端末のパスを推測して置き換える | サーバは端末のパスを知らない。推測は外れたときに黙ってパスを残す |
| 秘密を拒まず `MaskSecrets` で伏せて保存する | 伏せた形は元に戻せず、利用者が気づかないまま要約の意味が変わる。拒んで書き直させる |
| 要約を状態の変更と同時にも受ける | 記録の印が kind `comment` と `status` の 2 種類に割れ、最新の要約を引く問い合わせが 2 通りになる |
| backend `issue` で、サーバに届かないときは差し戻す（fail-closed） | オフラインの端末でどのターンも終えられなくなる。差し戻しは 1 回で通るので守りにもならない |
| ルール `session.digest_required` の `summary` を、backend が差し戻すときは読まない | 差し戻しは 1 回だけ（次の Stop は `stop_hook_active` で通る）なので、backend の理由だけで差し戻すと、引き継ぎを直した後の Stop で要約の判定が抜け落ちる。持ち時間の残りの中で読めば、差し戻しは落ちない |
| backend `issue` の対象を「`other_session` が付かない In Progress のすべて」にする | 着手のセッション ID が分からないもの（Web の着手など）まで自分の作業と見て、要約を書くよう迫る。比べられて同じときだけ付く `own_session` を足した |

### 9-8. 会話記録の搬送（別の端末で fork して続きを読む）

同じ利用者が、別の端末で前の会話をそのまま読み返し、**fork して続きから**作業できるようにします。運ぶのは生の会話記録で、置き場とデータは §2-5 です。
要約（§9-7）で足りる場面では要約を使います。こちらは「前の会話を丸ごと読み返したい」「AI に前の文脈をそのまま持たせたい」ときのためのものです。

#### 決めたこと

1. **対象は Claude Code と Codex の両方**です（利用者の判断・2026-10-25）。Copilot とクラウド版の AI は対象にしません。
2. **置き場は利用者ごと**で、持ち主にしか見えません。**暗号化はしません**。サーバの運用者がディスクを読めることを文書に書きます（§2-5「見える人と見えない人」）。
3. **取り込みは常に fork** です。CLI は記録を置いて再開のコマンドを**表示するだけ**で、AI を自分では起動しません。
   実測（Claude Code 2.1.310・headless `-p`・使い捨ての `CLAUDE_CONFIG_DIR`）では、plain の `--resume <id>` は**元のファイルに追記**し、
   別のディレクトリから起こしても元の slug のファイルに書きました（cwd が混ざった 1 ファイルになる）。`--fork-session` は**現在の cwd の slug に新しい sessionId のファイル**を作り、
   元のファイルは変えませんでした。fork なら取り込んだ記録は読むだけの元として残ります。
4. **パスの書き換えは `cwd` の欄だけでは足りません**。tool_use の入力（`file_path`・`path`・`notebook_path`・Bash の `command` の中の絶対パス）も書き換えます。
   実測（同じ版・別の clone へ移して fork・n=1）では、`cwd` だけを書き換えた記録で「前に直したのと同じファイルに 5 行目を足して」と頼むと、
   新しい Edit が旧ルートを指し、**元の checkout が変更されました**（1/1）。中立の頼み方では 2/2 が新しいルートでした。
5. **書き換えは可逆**です。チャンクごとに nonce を付けたプレースホルダに置き換え、取り込む端末で、その端末のパスに戻します。元の絶対パスはサーバに送りません。
6. **秘密のマスクは JSON を読んで文字列の値ごと**にかけます。生の行に `domain.MaskSecrets` をかけると、`\S+` が `"`・`,`・`}` を越えて食い、
   JSON が壊れます（実測: 合成の行 4/4・実際の記録 925 行のうち 1 行）。値ごとにマスクして書き直すと JSON は保たれます（6/6・10/10）。
   検査（`domain.FindSecret`）も値ごとに行い、書き直した行には当てません（同じ理由で 2/10 が誤って当たる）。
7. **書き換えとマスクの後に全行を JSON として読み直し、1 行でも読めなければその記録は送りません**（fail-closed）。報告は件数だけで、行の中身は出しません。
8. **自動で送るには 2 つの鍵が要ります**: プロジェクト別ルール `session.transcripts`（既定 切）と、利用者の端末ごとのオプトイン `LOOPTRACK_SESSION_TRANSCRIPTS=1`（既定 切）。
   手で打つ `push` は、ルールが入っていれば送れます（打つこと自体が本人の同意なので）。

#### サブコマンドの名前

既存の `looptrack session digest` / `session pull <イシューの ID>`（§9-7。要約）と取り違えないよう、会話記録の操作は 1 段下の **`looptrack session transcript`** にまとめます。

| コマンド | 中身 |
| -- | -- |
| `session transcript push [--current \| <セッション ID>] [--agent claude-code\|codex] [--dry-run]` | 会話記録を送る（前回の続きだけ）。`--current` は今のセッション（`X-Looptrack-Session` と同じ決め方。セッション ID を省いたときの既定）。`--agent` を省くと環境の AI から決め、決まらなければ Claude Code → Codex の順に探す。`--dry-run` は送らずに件数（ファイル・行・チャンク・書き換え・マスク・書き換えなかった絶対パス・運ばないファイル）だけを出す（状態のファイルの長さからの続きを数え、要求は 1 本も送らない）。手で打つ `push` は `LOOPTRACK_SESSION_TRANSCRIPTS` を見ない |
| `session transcript pull <記録の ID> [--print-resume] [--out <ディレクトリ>]` | 記録を取り込む端末の置き場に新しいセッション ID で置き、再開のコマンドを表示する。`--print-resume` は標準出力にコマンドの 1 行だけを出す（置くのは同じ。ほかの表示は標準エラーへ）。`--out` は AI の置き場ではなく指定のディレクトリに同じ形で書き出す（中身を見るため。再開のコマンドは出さない）。AI は起動しない |
| `session transcript list [--all-projects] [--json]` | 自分の記録の一覧（ID・agent・セッション ID・端末のラベル・プロジェクト・チャンク数・ファイル数・大きさ・最後に送った時刻・消去済み）。既定は今のプロジェクトだけ。`--json` はサーバの応答のまま |
| `session transcript purge <記録の ID> [--reason <理由>]` | 自分の記録の本体を消す（理由は省ける。サーバは空の理由も受け付ける） |

`session pull` を `session fetch` に改名する案は採りません。`session pull` は要約の取り出しとして既に配られ、ガイド・golden・利用者の手順に載っています。
`session push` / `session list` を同じ段に足すと、`session pull` が要約を、`session push` が会話記録を扱うという対にならない並びになり、
`session list` が要約と会話記録のどちらの一覧かも読めません。1 段下げれば `push` と `pull` が対のまま残り、引数（イシューの ID と記録の ID）も混ざりません。

#### 何を運ぶか（発見）

探し方は `internal/client/usagesnap` のものを使います（`claudeFindTranscript`・`<記録のディレクトリ>/<sessionId>/subagents/*.jsonl` の列挙・`codexFindTranscript`・`codexThreadFiles`）。
小文字の関数なので、会話記録の側から呼べるよう公開の入口を足します。置き場の根（`CLAUDE_CONFIG_DIR` が無ければ `~/.claude`、`CODEX_HOME` が無ければ `~/.codex`）は、
§9-5 の探索・`internal/client/pathhint` の `Collect`・引き継ぎの auto-memory（`internal/client/hook/loop/handoff.go` の `handoffTargets`）と同じ 1 つの関数で決めます。
以前の探索は `~/.claude/projects`・`~/.codex/sessions` を固定で見ていたので、先にそれを直しました。決める関数は `internal/client/agentdirs` にあります。

| agent | 運ぶもの | 運ばないもの（`--dry-run` に件数と名前を出す） |
| -- | -- | -- |
| Claude Code | `<sessionId>.jsonl`（本体）・`<sessionId>/subagents/*.jsonl` と同じディレクトリの `*.json`（`*.meta.json`・`*.prefix.json`）・`<sessionId>/tool-results/*` | `<sessionId>/` の下のそのほか（`workflows/` など）と、知らないファイル |
| Codex | 同じスレッドの rollout（`codexThreadFiles`。`rollout-<時刻>-<スレッド ID>[_<rollout ID>].jsonl`）と、`session_meta` の `history_base` がたどる元の rollout | 圧縮済みの `.jsonl.zst`（v1 では読まない。件数は `usagesnap.CodexUnreadRollouts` で数える。§9-5）・ほかのスレッド（サブエージェントのスレッドを含む） |

Claude の付属のファイルの形はこの環境の記録で確かめました（2026-10-25・1 セッション: 本体 1・subagents の `.jsonl` 9・付属の `.json` 17・tool-results 21・`workflows/` 7）。
Codex の形は公式のソース（openai/codex 970111f6）を読んだもので、手元では確かめていません（下の「要実測」）。
ソースでは、`_<rollout ID>` は `thread/revert` が同じスレッドに新しい rollout を作るときの名前で、古い rollout は背景の処理が `.jsonl.zst` に圧縮します。

#### 送る前の変換（クライアントの 1 か所）

変換は新しいパッケージ `internal/client/transcript` の 1 か所に置き、`push`・`--dry-run`・hook はすべてそこを通ります。順は次のとおりで、各段の件数を数えます。

1. 行を読む（`jsonl` は 1 行ずつ、`json` はファイル全体、`text` はそのまま）。最後の改行より後ろ（書きかけの行）は送らず、次の回に回します。
2. JSON として読む（`jsonorder.Decode`。キーの順と数の表記を保つ）。読めない行が 1 つでもあれば、そのファイルは送りません。
3. パスを書き換える（下の表の欄だけ）。
4. 文字列の値ごとに `domain.MaskSecrets` をかけ、当たった数を規則の語ごとに数えます。キー（オブジェクトの名前）に `domain.FindSecret` が当たったら、送りません（キーはマスクしない）。
5. 書き換えもマスクも当たらなかった行は**元のバイトのまま**にします。変わった行も、変わった文字列の字面の、変わった部分だけを書き直し、区切り・数の字面・キー・ほかの文字列は元のバイトのまま残します
   （`jsonorder.Marshal` で行ごと書き直すと区切りの空白と数の字面が変わり、戻しても元のバイトに戻らないため。読めるかの確かめは 2・6 の `jsonorder.Decode`）。
6. **全行をもう一度 JSON として読み直します。** 読めない行があれば送らず、「<ファイル>: 読めない行 N 件」とだけ出して終了コード 1 にします（hook は失敗として記録する）。
7. チャンクに分けます（行の境目で、`transcript_max_chunk_bytes` 以内。1 行がそれを超えれば送らない。実測の最長の行は 445,805 バイト）。

`text`（tool-results）は 4 だけを文字列全体にかけます（JSON ではないので、`MaskSecrets` をそのままかけても壊れない）。パスは書き換えません（コマンドの出力で、散文と同じ扱い）。

#### パスの書き換え（可逆なプレースホルダ）

- 形は `{{LT:<nonce>:<種類>}}` です。nonce は**チャンクごと**に作る 12 桁の 16 進で、チャンクの元の中身に `{{LT:<nonce>:` が現れたら作り直します（8 回で決まらなければ送らない）。
  会話がプレースホルダそのものを話題にしても（この節を読んだ会話など）、nonce が違うので取り違えません。
- 種類と、取り込む端末で戻す先:

  | 種類 | 送る端末での値 | 取り込む端末で戻す先 |
  | -- | -- | -- |
  | `ROOT0`・`ROOT1`… | git の作業ツリーのルート（`pathhint.Collect` と同じ literal・realpath・macOS の `/private` の形。形ごとに番号を分ける） | 取り込む端末のルートの realpath（Claude の slug と各行の `cwd` は realpath から作られる。実測） |
  | `SDIR` | 記録のディレクトリ（`<設定の置き場>/projects/<slug>`。Codex は無し） | 取り込む端末の `<設定の置き場>/projects/<新しい slug>` |
  | `VDIR` | AI の設定の置き場（`CLAUDE_CONFIG_DIR` か `~/.claude`・`CODEX_HOME` か `~/.codex`） | 取り込む端末の同じもの |
  | `HOME` | ホームディレクトリ | 取り込む端末のホーム |

  置き換えは長い値から順に、左から 1 回だけです。当たるのは語の境界だけで、境界の規則は §9-7 の `path_hints`（`internal/service/digest.go` の `normalizeDigestPaths`）と**同じ関数**（`internal/domain` の `ReplacePathPrefixes`。置き換え先は呼ぶ側が渡す）を使います
  （サーバの要約とクライアントの会話記録で規則を 2 つに写さないよう、境界の判定を `internal/domain` に置いて両方から呼ぶ）。
  値に `\` か `"` がある手がかり（Windows のパス）は、JSON の文字列の中の JSON（Codex の `function_call.arguments`）に現れる逃がした形も足し、種類の後ろに `J` を付けます（`ROOT0J` など）。
  戻すときは `J` の種類を同じく逃がした形に戻します。
- チャンクの行には `nonce` と、使った種類の一覧（`placeholders`）だけを残します。**値（元の絶対パス）はサーバに送りません**。
  元の値は送った端末の状態のファイル（下の「hook」）にだけ残し、同じ値で戻せば元のバイトに戻る（マスクした値を除く）ことをテストで固定します。
- **書き換える欄**（キーの名前で選ぶ。深さは問わない。形式の版が上がって入れ子が変わっても当たるように）:

  | agent | 値の先頭がパスの欄（値の頭だけを置き換える） | 中のどこにでもパスが出る欄（境界の規則で中を置き換える） |
  | -- | -- | -- |
  | Claude Code | `cwd`・`live_cwd`・`root`（`serverClassifierContext` の中）・`workingDirectory`・`scratchpadDirectory`（`attachment` の下の全階層）・`attachment.files[].path`・`toolUseResult` の下の `outputFile`・`transcriptDir`・`path` と、名前が正規表現 `^[a-z][A-Za-z]*Path$` に当たる欄すべて（`scriptPath`・`persistedOutputPath` などは例）・`wireIngestContext.*.cwd` | tool_use の `input` の文字列の値すべて（`file_path`・`path`・`notebook_path`・Bash の `command`・MCP の引数など）と、同じ入力を写した `wireToolInputs.*` |
  | Codex | `cwd`（`session_meta.payload`・`turn_context.payload`・`thread_settings_applied`・`world_state.payload.state.environments.environments.local`）・`session_meta.payload.runtime_workspace_roots[]`・`turn_context.payload.workspace_roots[]`・書き込める根（古い形の `sandbox_policy.writable_roots[]` と、新しい形の `file_system_sandbox_policy.entries[].path.path`・`permission_profile.file_system.entries[].path.path`。`thread_settings.permission_profile` の下も同じ。`entries` はこの 2 つの下だけ）・`world_state.payload.state.agents_md.directory`・`item.parsed_cmd[].path`・`item.changes` の中の `move_path`・`working_directory`・`workdir` | `function_call.arguments`（JSON を文字列にしたもの。Windows のパスは `\\` に符号化された形も手がかりに足す）・`executed_tool_calls[].arguments` の下（`executed_tool_calls` の外の `arguments` の下は書き換えない）・`custom_tool_call.input`（`exec` の入力と `apply_patch` の差分の文字列。種類の値では選ばず、行の `payload` の直下の `input` に絞る）・`item.command[]`・`item.parsed_cmd[].cmd`・`local_shell_call.action` の文字列 |

  **コマンド行の欄**: Claude Code の `hookInfos[].command`・`attachment.command`（hook のコマンド行。`<実行ファイルの絶対パス> hook …` の形）は、値に空白があるので値の頭の欄としては扱いません。**先頭の語（最初の空白まで）が手がかりに当たる絶対パスのときだけ、その語の頭を同じプレースホルダに置き換えます**（戻すのも同じ）。
  引数の中のパスは書き換えず、散文と同じく「書き換えなかった絶対パス」に数えます（引数が散文かパスかは語の形からは分からないため）。tool_use の入力の `command` は上の表の「中のどこでも」のままです。
  **キーの欄**: Codex の `item.changes`（パッチで変えたファイルの一覧）は、変えたファイルの絶対パスをキーにした dict です。このキーだけは値の頭と同じ規則で頭をプレースホルダにします。
  戻すのは値と同じく字面の上の置き換えなので、キーも元のバイトに戻ります。ほかのキーは書き換えず、残った絶対パスを「書き換えなかった絶対パス」のキーの件数に数えます。
  書き換えるのはその dict のキーがすべて同じ 1 つの種類（`ROOT0` だけなど）に当たるときだけです。種類が混ざると取り込む端末で同じキーが 2 つでき、値が黙って失われます。
  たとえば `ROOT0` と `ROOT1` はどちらも取り込む端末のルートに戻り、ルートがホームの下なら `HOME` と `ROOT0` も重なりえます。
  書き換えないキーが混ざる dict も同じ理由で書き換えません。どちらの dict でもキーは元のまま残ります。残したキーの絶対パスは、上と同じくキーの件数に数えます。
  Codex の欄は利用者の端末の実測（2026-10-26・codex-cli 0.156.1・Codex 自身が書いた rollout の `.jsonl.zst` 84 件のキーと件数。値は見ていない）で足しました
  （`file_system_sandbox_policy.entries[].path.path` 1,188・`permission_profile.file_system.entries[].path.path` 1,188・`thread_settings` の下の同じ欄 1,124・`workspace_roots[]` 302・
  `item.command[]` 224・`custom_tool_call` の `input` 267・`writable_roots[]` 198 ほか）。`local_shell_call` は 0 行でしたが古い版の rollout のために残しています。
  Claude の欄は、この環境の実際の記録（Claude Code 2.1 系・2026-10-25・10 ファイル 4,456 行）で、値が絶対パスで始まる欄を数えて選びました
  （`cwd` 4,069・`serverClassifierContext.context.git_state.cwd` 369・`live_cwd` 369・`git_state.root` 367・`attachment.files[].path` 110・tool_use の `input.path` 12・`input.file_path` 10 ほか。値は見ていない）。
- **書き換えない欄**: 散文（`message.content[].text`・tool_result の `content`・`attachment` の本文（`CLAUDE.md` や system-reminder）・`toolUseResult` の `stdout` など）、
  base64、差分、暗号化された欄（Codex の `encrypted_content`・`encrypted_function_args`）。ここに残った絶対パスは、送る端末のルート・ホームに当たる数だけを
  「書き換えなかった絶対パス」として数え、`--dry-run` と `push` の結果に欄の種類ごとに出します。
  構造の欄として数えるのは、値がパスだけ（空白を含まない）で頭が手がかりに当たり、欄の名前が本文の欄（`text`・`content`・`stdout`・`stderr`・`output`・`thinking`）でないもので、
  件数の表には欄の経路（識別子の形でないキーは `*`）を出します。キーの中に残ったものは別に数えます。
- 送る端末と取り込む端末の OS が違うと（macOS → Windows など）、区切りが混ざります（`C:\Users\me\proj/sub/a.go`）。v1 は同じ OS の系統どうしを対象にし、
  `origin_os` の OS の系統（Windows とそれ以外）が違う記録の `pull` は、置かずに止めます（決めたこと「OS の系統をまたぐ取り込みは対象外」。
  同じ系統で OS だけが違う（Linux → macOS）ときは注意を出してから置く）。以前の版のこの節は「注意を出してから置く（止めない）」でしたが、
  区切りの混ざった記録を置いても fork の後の AI が正しく使えないので、実装で止める側にしました。

#### 送る（API・連番・圧縮）

1. 記録を登録する: `POST /projects/{slug}/transcripts`（`{agent, vendor_session_id, machine_label, origin_os, agent_version}`）。
   同じ `(利用者, agent, vendor_session_id)` が既にあればそれを返します（201 ではなく 200）。ルール `session.transcripts` が切なら 422 `transcript_rule_off`。
   応答には、記録の ID・今の連番（`seq`）・ファイルごとの送った長さ（`files[]`: `file_key`・`length`）・ルールの値（`transcripts_enabled`）を載せます。
2. チャンクを足す: `POST /transcripts/{id}/chunks`。本文はチャンクの中身そのもの（`Content-Encoding: gzip` なら gzip のまま置く）。
   `If-Match: "<今の seq>"` が必須で、無ければ 428 `transcript_seq_required`、違えば 409 `transcript_seq`（`error.current` に今の seq）。新しいチャンクは seq + 1 で、`(transcript_id, seq)` の一意性で取り合いを決めます
   （アプリ用の DB 利用者は追記専用の表に行ロックを取れないので、一意性に任せる）。足せるのは持ち主だけで、そのときもプロジェクトに参加していて、
   プロジェクトがアーカイブされておらず、ルール `session.transcripts` が入であることを確かめます（後から切にされたら 422 `transcript_rule_off` で、クライアントは切を覚える）。利用者の使用量の判定は、ロックのためだけの表 `transcript_locks`（1 利用者 1 行）の行を `FOR UPDATE` して、同じ利用者の追記と消去を 1 つずつにします。使用量は利用者の全部の会話記録の合計なので、会話記録ごとに並べると、別々の会話記録への同時の追記が互いの未確定の行を見ずに（REPEATABLE READ）、合わせて上限を超えます。**`users` の行はロックしません**（握ると、同じ利用者のログインの記録・言語の保存・トークンやセッションの発行が追記の間ずっと待つ）。本体の rename と fsync はトランザクションの前に済ませ、ロックの間は連番・送った長さ・使用量の読み直しと 1 行の記録だけにします（記録に失敗したら、どこからも指されない本体を消す。消せなければ `repair-transcripts` が拾う）。サーバのプロセスの中の排他は本体（sha256）ごとで、置いてから記録が確定するまでの間に、消去や整合の検査が同じ本体を「どこからも指されない」と数えて消さないためだけにあります（同じ内容の本体は利用者をまたいで 1 つにまとまるので、利用者ごとでは足りず、全利用者で 1 つにする理由も無い）。別のプロセス（2 つ目のサーバ・`purge-transcripts`・`repair-transcripts`）にはこの排他が届かないので、置き場の中の印で順を決めます（下の「消去と保持期間」の「本体を消す順」）。
   位置と印はヘッダで渡します: `X-Looptrack-Transcript-File`（`file_key` をパーセント符号化）・`X-Looptrack-Transcript-Offset`（`src_offset`）・`X-Looptrack-Transcript-Nonce`・
   `X-Looptrack-Transcript-Placeholders`・`X-Looptrack-Transcript-Stats`（件数の JSON）・`X-Looptrack-Transcript-Length`（`src_length`。変換する前の元のファイルの中の長さで、
   変換で中身の長さが変わるので本文からは決まらない）。`src_offset` がそのファイルの送った長さと違えば 409 `transcript_offset`（抜けも重なりも作らない）。
3. サーバの検査（`internal/service` の 1 か所。REST とほかの経路はそれを呼ぶだけ）: 伸ばした大きさが上限以内・`file_key` の形・
   `jsonl` は全行が JSON として読め、`json` は全体が読める・**文字列の値ごとと、キーごとに `domain.FindSecret` が当たらない**・`text` は全体に当たらない。
   外れたら 422（`transcript_unreadable`・`transcript_secret`。理由は件数とファイルと行番号と規則の語だけで、値は出さない）で、本体もメタデータも残しません。
   `jsonl` は最後の行も改行で終わること（書きかけの行は読めない行として数える）。`stats` も同じ規則で検査します（件数だけのはずなので）。
   ほかの拒否: 伸ばした大きさが上限を超えれば 413 `transcript_too_large`（gzip は伸ばしながら上限で止める。置く形の大きさも、上限に gzip の増分の余裕を足した値で縛る）・
   1 利用者の上限を超えれば 422 `transcript_quota`・持ち主が送ったプロジェクトから外れていれば 403。
   クライアントが正しくマスクしていれば、値ごとの `FindSecret` は当たりません（`FindSecret` は `MaskSecrets` が変える箇所だけを数えるので、マスクした値には当たらない）。
   サーバの検査は、変換を通らずに送ってくるクライアント（古い版・手で組んだ要求）を止めるためのものです。
4. 読む: `GET /transcripts`（自分のものの一覧。`?project=`）・`GET /transcripts/{id}`（チャンクの一覧）・`GET /transcripts/{id}/chunks/{seq}`（本体。置いた形のまま返し、
   `X-Looptrack-Transcript-Encoding` で `gzip` か `identity` を知らせる。HTTP の層で勝手に伸ばされないよう `Content-Encoding` は付けない）。
   応答には添付と同じく `Content-Security-Policy: sandbox; default-src 'none'`・`X-Content-Type-Options: nosniff`・`Content-Disposition: attachment` を付けます。
5. 消す: `POST /transcripts/{id}/purge`（`{"reason"}`・持ち主だけ）。
6. 応答の形: 登録・追記・`GET /transcripts/{id}` は `transcript`（`id`・`project`・`agent`・`vendor_session_id`・`machine_label`・`origin_os`・`agent_version`・`created_at`・`via`・`seq`・`files[]`・`transcripts_enabled`）を返し、
   今の `seq` を `ETag: "<seq>"` にも載せます（次の追記の `If-Match` にそのまま使える）。登録は `created`、追記は `chunk`、`GET /transcripts/{id}` は `chunks[]`（チャンクのメタデータと本体の `url`。消去済みは `purged`）を足します。
   一覧は `transcripts[]`（消去していないチャンクの数・ファイルの数・バイト数・最後の送信の時刻・消去の回数・`purged`）と `count`。消去は `changed`・`chunk_ids`・`removed`。
   `X-Looptrack-Transcript-Placeholders` は種類の名前の JSON の配列（`["ROOT0","HOME"]`）、`X-Looptrack-Transcript-Stats` は JSON のオブジェクトです。位置・長さ・`file_key` のヘッダが読めなければ 400 `invalid_argument`。
   本体の応答は `Content-Type: application/octet-stream` で、ファイル名は付けません（`Content-Disposition: attachment` だけ）。

この経路だけは本文の上限を `transcript_max_chunk_bytes` に合わせ、読み書きの締切を添付と同じく延ばします（`binWriteWindow` と同じやり方）。前段の nginx の `client_max_body_size` も合わせます。
前段が足りているかは `looptrack check-proxy` で確かめられます（§5-1「前段のプロキシの確かめ」）。
MCP には経路を足しません（MCP はファイルを運ばない。AI に頼むときは CLI を使う）。

**送った続きの判断**: クライアントは送った端末の状態のファイル（`usagesnap.StateDir` の下の `transcript-push/<usagesnap.ProjectKey の鍵>/<agent>-<セッション ID>.json`）に、
ファイルごとの送った長さと、その直前 4KiB の sha256 を持ちます。次に送るときは、元のファイルがその長さ以上あり、その 4KiB が同じときだけ続きを送ります。
短くなった・中身が変わったときは送らず、「記録が書き換えられた」と件数で知らせます（`purge` してから送り直せば、最初から送れる）。
状態のファイルが無い（別の端末から送った・消えた）ときは、サーバの長さの直前の 1 バイトが改行であることだけを確かめて続けます。
`json`（`*.meta.json` など）と `text`（tool-results）は行の境目が無いので、ファイル全体を 1 回だけ送ります。`text` は送った後に大きさが変われば、同じく「書き換えられた」として数えます。
`json` は送った後に変わっても送り直さず、「書き換えられた」とは別の件数（`cli.transcript.push.json_changed`）で知らせて終了コードは変えません。サーバは同じファイルを置き換えられず、変わるのは Claude Code が書き足すサブエージェントの `json` だからです。
Claude Code はサブエージェントの `agent-<id>.meta.json`・`agent-<id>.prefix.json` に走っている間も書き足し、終わったときに `"finished": true` を足します。
そこでまだ送っていないサブエージェントの `json` は、同じ `agent-<id>.meta.json` が `"finished": true` を持つか同じ `agent-<id>.jsonl` の更新時刻が 30 分以上前のときだけ送ります。走っている間は送りません。どちらでもなければ次の回に回します（空の `json` も書きかけとみなして次の回に回す）。
「書き換えられた」ファイルがあれば、ほかのファイルを送った後に終了コード 1 にします（`purge` するまで続きを送れない状態を、黙って成功にしない）。

`push` の順（`internal/client/cli/transcript_push.go`）: 運ぶファイルを全部読み、状態のファイルの長さから先に変換します。変換の止め（読めない行・キーの秘密・長すぎる行）が
1 つでもあれば、**要求を 1 本も送らずに**ファイルごとの理由（件数だけ）を出して終了コード 1 にします。止めが無ければ登録し、サーバの長さが状態の長さと違うファイル
（消去の後・別の端末から送った）はサーバの長さから変換し直してから、チャンクを順に追記します（`If-Match` は直前の応答の `seq`、本文は gzip）。409 の
`transcript_seq`・`transcript_offset` は `GET /transcripts/{id}` で今の連番と長さを取り直し、続きから送り直します（3 回まで。超えたら止めて終了コード 1）。
サーバの `transcript_max_chunk_bytes` は応答に載らないので、413 `transcript_too_large` を受けたらチャンクの上限を半分にし、同じく取り直して続きから分け直します（64KiB まで）。
JSON の `error` を持たない 413 は前段のリバースプロキシが返したものなので分け直さず、前段の上限で止まったと分かる文面（`cli.err.proxy_body_limit`。nginx の `client_max_body_size` を 33m 以上にする旨と、直せるのはサーバの管理者である旨）で失敗します。
状態のファイルはチャンクを 1 つ送るたびに書き直します（一時ファイル → rename・`0600`）。

#### 取り込み（常に fork）

`session transcript pull <記録の ID>` は、チャンクを順に読んで伸ばし、プレースホルダを**この端末の値**に戻して、AI が探す場所に置きます。

- **新しいセッション ID で置きます。** 写しは元の会話と同じ sessionId / スレッド ID を名乗りません。ID は記録ごとに決まる値
  （`forkedID`: agent・元の ID・サーバの記録の ID・作った時刻の sha256 から作る UUID の形）なので、同じ記録を 2 回 `pull` すると同じ場所を見ます。
  行の中の元の ID（`sessionId`・`session_meta.id`・tool-results を指すパス）は、`jsonl` と `json` のファイルの中ですべて新しい ID に書き換えます（`text` は散文なので変えない）。
  理由: 元の ID のままだと、取り込んだ端末の hook や `push` がその写しを送ったとき、サーバの同じ記録（`(利用者, agent, vendor_session_id)` で一意）に
  元の端末とは違う中身を足そうとして、送った長さが食い違う。2 つの端末に同じ ID の別の記録がある状態そのものも作らない。
- **Claude Code**: `<設定の置き場>/projects/<現在の git のルートの realpath から作った slug>/` の下に、`<新しい ID>.jsonl` と `<新しい ID>/subagents/…`・`<新しい ID>/tool-results/…` を置きます
  （slug の作り方は `handoffTargets` と同じ「realpath の英数字以外を `-` に」で、`agentdirs.ClaudeSlug` を共有する。実測で realpath から作られると確かめた）。
  表示するのは `claude --resume <置いた本体の絶対パス> --fork-session` です。
  Windows でパスが `'` を含むときだけは、パスの代わりに `claude --resume <新しい ID> --fork-session` を表示します。利用者名が `O'Brien` のホームがこれに当たります。
  PowerShell は `'` を 2 つ重ねて書き、Git Bash は `'"'"'` と書きます。だから 1 つの引用では両方に貼れません。UUID の形の ID なら引用が要りません。
  `--resume` に ID を渡すと設定の置き場の `projects/` の下から探し、どの cwd から実行しても見つかります（実測: Claude Code 2.1.310・使い捨ての `CLAUDE_CONFIG_DIR`）。
- **Codex（要実測）**: `<CODEX_HOME>/sessions/<年>/<月>/<日>/` に置きます（日付は名前から）。名前の中のスレッド ID だけを新しい ID にし（`history_base` がたどる別のスレッドの rollout は元の名前のまま）、
  表示するのは `codex fork <新しい ID>` と、作業ツリーのルートで実行する旨です。
  ソースでは、スレッド ID からの探索は SQLite の状態 DB を先に引き、無ければ `sessions/` の下をファイル名で歩いて見つけ、見つけた行を DB に入れ直します（read-repair）。
  `codex fork` は新しいスレッド ID を作り、`session_meta` の `forked_from_id` に元の ID を残します。cwd が記録と違うと TUI が問い（`tui.resume_cwd` で固定できる）、
  書き換えで記録の cwd を取り込む端末のルートにそろえるので、問いは出ない見込みです。
- **同じ ID の写しを 2 か所に置きません。** 置く前に、その端末の置き場で元の sessionId / スレッド ID のファイルを探し（`claudeFindTranscript` と同じ glob・Codex は名前で）、
  あれば置きません（送った端末自身で `pull` したとき・既に同じ会話があるとき）。新しい ID の写しが別の slug（別の作業ツリー）にあっても置きません。
  置く場所に新しい ID の写しが既にあり中身が同じなら、そのファイルの再開のコマンドを表示して終わります（2 回目の `pull` は何も変えない）。違えば止めて、場所だけを出します。
- 置いた記録を plain の `--resume` / `codex resume` で開くと、取り込んだ写しに追記されます。表示する文面には、必ず fork のコマンドを使う旨を添えます。
- 使うのは最後の消去より後のチャンクだけです（消去の後に送り直した記録は取り込める）。そうしたチャンクが 1 つも無い（消去済み）なら取り込みません（「消去済み」と出して終了コード 1）。
  チャンクの位置がファイルごとにつながらない・sha256 が一覧と違う・戻した行が JSON として読めないときも置きません。
  プレースホルダが戻せない（この端末で git のルートが見つからない）ときは置かずに止めます。書き込みは無いファイルだけを `O_EXCL`（`0600`）で作り、途中で失敗したらこの回に書いたものを消します。

#### hook（自動で送る）

kit core の hook `looptrack hook transcript` を Stop と SessionEnd に配線します（Claude Code と Codex。`internal/client/kitinit/wiring.go` の `usage` と並べる。配線が増えるので
`internal/client/kitinit` の golden を取り直す）。配線ごと外すのは `init --no-transcript` です（鍵が切なら hook は記録を読まずにすぐ終わるので、既定では入れる）。
作りは使用量の hook（`internal/client/hook/core/usage.go`）と同じで、本体は `internal/client/hook/core/transcript.go` です。

- 送るのは**2 つの鍵がどちらも入**のときだけ: 利用者の `LOOPTRACK_SESSION_TRANSCRIPTS` が `1`（前後の空白を除く）で、かつ覚えたプロジェクトのルールが入。
  ルールの値は登録とチャンクの応答の `transcripts_enabled` から覚えます（`usagesnap.RememberSendPrompts` と同じ置き場の考え方で、
  `<設定の置き場>/looptrack/session-transcripts/<usagesnap.ProjectKey の鍵>`。覚えるのは `usagesnap.RememberTranscriptsRule`、読むのは `usagesnap.TranscriptsRule`、
  オプトインの判定は `usagesnap.TranscriptsOptIn`。手で打つ `push` も覚え、422 `transcript_rule_off` を受けたら切を覚える）。覚えた値が無いか 1 日より古ければ、子プロセスが登録の要求で確かめます。
  使用量の `usage.send_prompts` は「ルールが入なら送る。利用者は `0` で断る」ですが、こちらは利用者の側も**既定で切**にします（送るものの重さが違う）。
- Stop は前回から 10 分（`LOOPTRACK_TRANSCRIPT_THROTTLE_MIN`）未満なら何もしません（`throttled` と同じ。起点は子プロセスを起こした時刻で、
  `<looptrack の置き場>/transcript-last/<セッション ID>` に残す。送れなかった分は退避が受け持つ）。SessionEnd は間引きません。
- 送るのは切り離した子プロセス（`Env.SpawnTranscript`・`looptrack hook transcript --transcript-job`。仕事は標準入力の JSON で、作業ディレクトリは入力の `cwd`）で、hook はすぐ返ります。
  子は手で打つ `push` と同じ本体（`cli.PushTranscriptForHook` → `cmdTranscriptPush`）を、`<セッション ID> --agent <AI>` で呼びます（変換・送り方・送った続きの判断を hook に写さない）。
  `LOOPTRACK_TRANSCRIPT_FOREGROUND=1` なら同じプロセスで送ります（調べるときだけ）。
- 送れなかったときの退避（spool）には**中身を入れません**。入れるのは「どの記録を送るか」（agent・セッション ID・記録のパス・作業ディレクトリ）だけで、
  次の hook がそれを読み、元のファイルから続きを送ります（使用量の spool は送る中身そのものを置くが、会話記録は大きく秘密も混ざるので、写しを増やさない）。7 日で捨てます。
  置き場は `<looptrack の置き場>/transcript-spool/<usagesnap.ProjectKey の鍵>/<agent>-<セッション ID>.json`（同じ記録は 1 つ。最初に退避した時刻から 7 日）。
  退避するのは届かない・5xx・ログインしていない・送る前の失敗のときです。4xx の拒否（`transcript_rule_off` を除く）は退避せず、失敗として残します。
  JSON の `error` を持たない 413 は前段のリバースプロキシが返したものです。サーバ自身の 413 は `transcript_too_large` を持ちます。
  クライアント（`internal/client/api`）はこれに「前段のリバースプロキシが本文の大きさの上限で止めた。サーバには届いていない」という文面（`cli.err.proxy_body_limit`）を付けます。
  hook はこれも退避せず理由を `proxy_limit` として失敗に残します。直す場所はサーバの外の前段の設定です。だから SessionStart の失敗の行も前段の上限と分かる文にしました。
- 失敗は使用量と同じ形で記録し（`<looptrack の置き場>/transcript-failure.json`・`usagesnap.RecordTranscriptFailure`。送れたら消す）、SessionStart（`summary`）が「会話記録を送れていない」を 1 行出します（退避だけがあるときは未送信の件数の 1 行）。
- SessionStart は鍵の状態も 1 行出します: 覚えたルールが入で端末のオプトインも入なら「自動送信: 入」、ルールは入でオプトインが切なら `LOOPTRACK_SESSION_TRANSCRIPTS=1` で入れられる旨。
  ルールは summary の応答の `session_transcripts`（§4）を先に使い、返さない古いサーバでは覚えた値に戻ります。
  覚えた値は送った応答からしか作られません。だからオプトインの無い端末は一度も覚えず、ルールが入でも鍵の行が出ませんでした。
  応答のルールは表示にだけ使い、覚えた値のファイルは書き換えません（hook が送るかどうかは覚えた値で決まる）。
  応答のルールが切なら「このプロジェクトでは会話記録の保存を切にしています」の 1 行を出し、端末のオプトインも無ければ同じ行で `LOOPTRACK_SESSION_TRANSCRIPTS=1` も要ることを添えます（`transcript_send` の `auto` は `rule_off`、オプトインの有無は `opt_in`）。
  `session_transcripts` を返さない古いサーバで覚えたルールが切か覚えていないうえ、失敗も退避も無いときは何も出しません（以前の版のこの節は「成功・未設定のときは何も出さない」でしたが、自動で送っていることと送れることを本人が知れるよう、
  鍵の行を足しました。`summary --json` の `transcript_send`）。
- 鍵が両方とも入でも、送る hook（Stop・SessionEnd の `looptrack hook transcript`）が配線に無ければ、「自動送信: 入」の代わりに init のやり直しを案内します（`transcript_send` の `unwired` と `rewire`）。
  この hook を配線しない版の init で入れたプロジェクトは、CLI だけを上げてもこの形になります。導入が古いかの判定は CLI の版と kit/core の控えで見るので、配線の欠けは拾えません。
  見るのは `.claude/settings.json`・`.claude/settings.local.json`（Claude Code）と `.codex/hooks.json`（Codex）で、looptrack の hook が 1 つも無い AI は数えません。SessionStart から呼ばれたときは、その AI の設定だけを見ます。
  鍵のどちらかが切なら配線は見ません。hook は配線があっても送らないためです。鍵が両方とも入の利用者が `init --no-transcript` で配線を外した場合は、外したことが控えに残らないので、この案内が出ます。
- 変換で送れなかった（読めない行・キーの秘密・長すぎる行）ときと、サーバの値ごとの検査が拒んだ（422 `transcript_secret`・`transcript_unreadable`）ときは、退避せずに失敗として残します（同じ記録は何度試しても同じ結果になるため）。記録するのは止めたファイルの数だけで、
  `<looptrack の置き場>/transcript-rejected/<鍵>/<agent>-<セッション ID>.json` に印を置き、そのセッションは自動では試し直しません（失敗も 1 回だけ記録する。印は 7 日で捨てる。手で打つ `push` は印を見ない）。

#### 消去と保持期間

- 持ち主は `session transcript purge` で本体を消せます。`transcript_purges` に 1 行を足し、その時点の最後のチャンクまでを消去済みにします。
  同じ会話をその後に送ると、最初から送り直せます（送った長さは最後の消去より後のチャンクから数える）。
- 保持期間（`transcript_retention_days`）が切れた会話は、サーバの定期の処理（`server.Housekeeping` の 1 時間ごとの回）が消します（cause `retention`）。
  `Housekeeping` は引数にサーバの service（`Server.Service()`。置き場の設定は `server.New` が済ませたもの）を取り、置き場が使えないサーバでは何もしません。
- サーバの運用者は管理用のサブコマンド `looptrack purge-transcripts --user <login> [--transcript <id>] [--reason <理由>] [--yes]`（`LOOPTRACK_DSN` の経路。`cmd/looptrack/purge_transcripts.go`）で、
  利用者の記録をまとめて（`--transcript` ならその 1 つだけ）消せます（cause `operator`。操作した利用者は記録せず、via は `admin`）。
  `--yes` が無いときは消す対象の会話記録の数・消去していないチャンクの数・バイト数を示すだけで何も変えません（`service.OperatorTranscripts`）。
  `--yes` では理由が必須で（`service.PurgeOperatorTranscripts`）、利用者が居ない・会話記録が 1 つも無いときは終了コード 1 です。
  秘密が混ざったと分かったとき・利用者を外すときのためです。Web にこの操作は置きません。
- **本体を消す順**（消去・保持期間の切れ・`purge-transcripts`・失敗した追記の片付け・`repair-transcripts --apply` と、添付の消去・失敗した添付の片付け・`repair-attachments --apply` のすべて。`internal/service/blobstore.go` の `removeBlobGuarded`）:
  本体を指す消去していないチャンクと添付を数え、0 なら本体を置き場の `.tmp` へ rename して本体のパスから外し、置いている追記の印を探し、
  指す行を数え直します。印か行があれば本体を戻し、どちらも無いときだけ消します（`repair-transcripts` と `repair-attachments` は、触れられて `service.OrphanGrace` が経っていない本体も戻す）。
  追記の側は、本体を置く前に印（`.tmp/inflight-<sha256>-…`）を作り、記録を確定してから（失敗したときは片付けの前に）消します。
  理由: 本体は sha256 の名前で利用者をまたいで共有され、追記はトランザクションの前に本体を置くので、置いてから確定するまでの間は、
  まだ確定していない参照を DB のどの行も示しません。持ち主の `transcript_locks` の行を握って数えても、同じ本体を指す別の利用者の追記は待たず、
  置く処理もその行の外にあるので、別のプロセスの消去が「指す行が無い」と数えて消してしまいます（2 つのサーバのプロセスでは、
  本体を置いた側の追記が拒まれ、その片付けが、同じ本体を置かずに使ったもう一方の追記の確定の前に消す形もある）。
  取り合うのは置き場のファイルなので、置き場の中で順を決めます。外してから印と行を見るので、外す前に置き終えた追記は、
  その印か（印を消すのは確定の後なので）確定した行のどちらかに必ず現れ、外した後に置く追記は本体が無いのを見て自分の一時ファイルを置きます
  （`placeBlob` は、あると確かめた後に外されたときも自分の一時ファイルを置く）。確かめてから消すまでの隙は rename 1 回で閉じます。
  猶予（`OrphanGrace`）だけに頼る形は採りません。追記してすぐの消去でも本体が残ってしまい、秘密が混ざったときの消去が効かないからです。
  印は `OrphanGrace`（1 時間）より古ければ数えずに消します（落ちたプロセスが残した印で、本体を消せなくならないため）。
  そのため追記は、置いてから確定するまでを 10 分（`blobPlaceWindow`。添付も同じ）に収め、越えたら記録せずに失敗します。
  まだ動いている追記の印が数えられなくなることはありません。
  外す前にも印を探し、見えれば外さずに残します（外した後の確かめは省きません）。古さを確かめられない印は、置いている追記として数えます。
  消す側が本体を外した後に止まると、本体は `.tmp/remove-<sha256>-<名前を取った時刻>-…` に残り、本体を歩く検査（`.tmp` を見ない）からは見えません。
  そこで `repair-transcripts --apply` は本体を検査する前に `.tmp` を見て、外したまま残った本体を、本体のパスが空いていて中身が sha256 と合えば戻し、
  そうでなければ捨て、`OrphanGrace` より古い印を消します（`service.RecoverTranscriptLeftovers`）。戻した本体は、続く検査がふつうの規則で扱います
  （指すチャンクがあれば本体の欠けが消え、どこからも指されず古ければ消す）。件数は出力の 1 行に出し、dry-run は数えるだけです。
  中身を確かめるのは、消す側が外す前に名前だけ取った空のファイルが同じ名前で残りうるためです。
  拾うのは、名前の時刻が `OrphanGrace`（1 時間）より古いものだけです。まだ動いている消す側は、名前を取ってから消すか戻すまで、その名前を使います。
  その間に拾うと、検査が開いた空のファイルの名前へ消す側が本体を入れ、検査がそれを捨ててしまいます。時刻を名前に入れるのは、rename が本体の更新時刻を保ち、
  ファイルの時刻では外した時刻が分からないためです。さらに、開いたファイルと捨てる・戻す直前のそのパスのファイルが同じでなければ何もしません。
  戻す rename が「外した本体が無い」で失敗したときは、本体のパスにあるときだけ成功とし、無ければ失敗を返します。
  消す側が外した本体を消そうとして、検査が先に戻していたと分かったら、消せなかったものとして失敗を返します
  （消去の出力は「消せなかった本体」の件数と、`repair-transcripts --apply` で消せることを出す。黙って「本体 0」にすると、消去したはずの中身が残る）。
  `purge-transcripts` は割り込み（Ctrl-C・SIGTERM）でプロセスをすぐには止めず、文脈を取り消します（`signal.NotifyContext`）。
  外してから消すか戻すまではファイルの操作なので途切れず、続く本体は DB の読み出しが取り消されて止まります。

#### ベンダーの形式が変わったときに壊れるもの

Claude Code も Codex も、会話記録の形式は**内部のもので版ごとに変わる**と明言しています。壊れ方と気づき方:

| 変わるもの | 壊れ方 | 気づけるか |
| -- | -- | -- |
| 置き場・ファイルの並び（`subagents/`・`tool-results/`・rollout の名前・圧縮） | 探索が何も見つけない・知らないファイルが残る | 気づける（「見つからない」で止まる。`--dry-run` が運ばないファイルを名前つきで出す） |
| 行が JSON でなくなる | 変換の 2・6 で送らない | 気づける（fail-closed・件数） |
| パスを持つ欄の名前・場所 | 新しい欄の絶対パスが書き換わらず、fork の後に旧ルートを指す（実測で Edit が別の checkout を変えた形） | **気づけない**。そこで「書き換えなかった絶対パス」を構造の欄（散文でない欄）と散文に分けて数え、構造の欄に 1 つでもあれば `push` の結果と `--dry-run` に注意を出す。実際の記録から作った合成の記録（値を置き換えたもの）を固定のテスト材料にし、版が上がったら取り直す（道具は `internal/tools/transcriptfixture`、材料は `internal/client/transcript/testdata/`、取り直す手順は道具の注釈） |
| resume / fork の引数 | 表示したコマンドが通らない | 気づける（利用者が実行した時点でエラーになる） |
| Codex の状態 DB・探索の規則 | `codex fork <ID>` が見つけない | 気づける（「見つからない」） |

記録の版（Claude の行の `version`・Codex の `session_meta.payload.cli_version`）を `agent_version` に残し、`pull` は取り込む端末の版と違えば表示に添えます（止めない）。

#### 大きさの見積もり

1 セッションの実測（値は見ていない）:

| 測った回 | 本体 | subagents | 付属の `.json` | tool-results | gzip（`-6`）の後 |
| -- | -- | -- | -- | -- | -- |
| 2026-10-24（調査） | 1.2MB | 9.0MB・25 ファイル | 未計測 | 452KB | 未計測 |
| 2026-10-25（この設計のセッション） | 4.5MB | 10.2MB・9 ファイル | 94KB・17 ファイル | 1.05MB・21 ファイル | 本体 23%・subagents 26%・tool-results 29%（合計 15.9MB → 約 4.0MB） |

長い作業の 1 セッションで、gzip の後に数 MB です。既定の上限（1 利用者 2GiB）なら数百セッション分で、保持期間（90 日）で古いものから消えます。
gzip の比は Claude の 1 セッションだけの実測なので、Codex と別の作業の形では測り直します。

#### パスの書き換えの限界

- 散文（AI の返答・ツールの出力・読んだファイルの中身・system-reminder）・base64・差分の中の絶対パスは書き換えません。調査の記録では、絶対パスの出現の大半はこちら側でした
  （1.2MB の記録に 242 回。うち `cwd` の欄は一部）。fork の後の AI は、散文の中の旧ルートを読みます。
- 中立の頼み方なら新しいルートを使う（実測 2/2）一方で、「前のファイル」のように履歴を指す頼み方では、書き換えていない散文のパスを使うおそれが残ります。
  **「最初の発言にパスの対応表（旧ルート → 新ルート）を入れる」案は未検証**です。v1 では入れず、`pull` の表示に「旧ルートのパスが会話に残っている」旨と件数だけを添えます。
- 暗号化された欄（Codex）は書き換えもマスクもできません。
- OS の系統をまたぐと区切りが混ざります（上）。

#### 要実測（利用者の端末で確かめること）

この環境には `codex` が無く、Codex の項目は書き換える欄を除いてソース（openai/codex 970111f6）を読んだだけです。次を受け入れ条件として、利用者の端末で確かめます。

- Codex: `sessions/<年>/<月>/<日>/` に置いた rollout を、状態 DB に行が無いまま `codex fork <スレッド ID>` が見つけ、新しいスレッドの `session_meta` に `forked_from_id` が入り、元のファイルが変わらないこと。
- Codex: 書き換えた `session_meta.payload.cwd` と `turn_context.payload.cwd` が作業ツリーのルートと同じとき、cwd の問いが出ないこと（違うときは出ること）。
- Codex: `history_base` を持つ rollout の頻度と形（2026-10-26 の実測では 84 件中 0 件で、形は測れなかった）。書き換える欄の名前は実測で確かめて上の表に足しました。
- Claude: fork の後に、tool-results を指す `persistedOutputPath` のファイルを AI が読めること（fork が付属のファイルを新しいセッションへ写すかどうか）。
- Claude: `/compact` などで元のファイルが短くなる・書き換わることがあるか（「送った続きの判断」が止まる頻度）。
- 両方: 別の端末（別の利用者名・別のルート）で `pull` → fork → 「前に直したファイル」を頼んだとき、Edit が新しいルートを指すこと（実験の形を書き換えた記録で繰り返す）。

#### 採らなかった案

| 案 | 採らなかった理由 |
| -- | -- |
| イシューの添付（§2-4）で運ぶ | 添付はイシューを閲覧できる全員に見える。会話は個人のもので、要約（§9-7）と違い本人の試行錯誤や読んだファイルの中身がそのまま入る。添付の上限（1 プロジェクト）を個人の記録で食う。追記ができず、伸び続ける記録を毎回丸ごと送ることになる |
| 暗号化して置く（端末の鍵で暗号化し、サーバは中身を読めない） | 利用者の判断（2026-10-25）。端末をまたいで鍵を配る仕組みが要り、鍵を失えば読めない。サーバが値ごとの検査（読めない行・残った秘密の拒否）をできなくなる。運用者が読めることは隠さず書く |
| 両方の端末で作業ツリーを同じ絶対パスに置く（書き換えをしない） | 同じ OS・同じ利用者名の組み合わせでしか成り立たない。利用者ガイド（`docs/guide/ja/ai-agents.md` の「近道: 同じ絶対パスに置く」）では近道として案内するが、搬送の前提にはしない |
| 生の行に `MaskSecrets` をかける | JSON が壊れ、後ろの `cwd`・`uuid` が消える（実測 4/4） |
| マスクした後の行に `FindSecret` をかけて検査する | `FindSecret` は `MaskSecrets` で変わる箇所だけを数えるので、作りの上で必ず 0 件になる。書き直した行に当てると逆に誤って当たる（2/10）。値ごとに当てる |
| plain の `--resume` で取り込む | 元のファイルに追記し、別のディレクトリからでも元の slug に書く（実測）。2 つの端末の記録が混ざる |
| `pull` が AI を起動する | 起動の仕方（引数・権限の設定・端末）は利用者ごとに違い、Looptrack が代わりに決めない。コマンドを表示するだけにする |
| 送る端末のパスをサーバに送り、サーバが書き換える（§9-7 の `path_hints` と同じ形） | 可逆にするには元のパスをサーバに残すことになり、利用者名やディレクトリの構成が持ち主以外の目（運用者）にも触れる。書き換えは端末で行い、サーバにはプレースホルダの印だけを置く |
| 全文を毎回送る（追記をしない） | 長い作業では 1 回が数 MB〜十数 MB になり、Stop のたびに送れない。連番の追記なら前回の続きだけで済む |
| 同じ会話の複数の版（世代）を別の行で持つ | 消去してから送り直せば足りる。世代を持つと一覧と取り込みの選び方が増える |
| 追記のロックに `users` の行を使う | 同じ利用者の `users` の更新（ログインの記録・TOTP・言語）と、`users` を参照する表への挿入（コメント・トークン・セッション・使用量）が、本体の rename と fsync の間ずっと待つ |
| 会話記録の行（`transcripts`）をロックし、記録の後の合計で使用量を判定する | アプリ用の DB 利用者は `transcripts` に UPDATE の権限が無く `FOR UPDATE` できない。権限を足しても会話記録ごとの並びにしかならず、REPEATABLE READ では別の会話記録の未確定の行が合計に見えないので、同時の追記が合わせて上限を超える |
| `GET_LOCK` で利用者ごとに並べる | 接続に付くロックで、トランザクションが終わっても外れない（接続を固定して確定の後に外す手順が要る）。名前が MySQL のインスタンス全体で共有される。SQLite に無い |
| 本体の置き換えをプロセスの中で全利用者 1 つずつにする | 守りたいのは同じ本体の「置いてから記録が確定するまで」と「数えてから消すまで」が交わらないことだけで、本体ごとの排他で足りる。全体で 1 つにすると、1 人の追記の fsync とロック待ちが全員の追記を止める |

### 9-9. 協調の基盤（複数の利用者・端末・セッションの並行作業）

複数の利用者が複数の端末で AI のセッションを並行して動かすとき、互いの作業を見て譲り合えるようにします。
いまサーバに載っているのは着手の状態（§9-2・summary の `own_session`）・イシューごとのセッション要約（§9-7）・本人だけの会話記録（§9-8）です。
この節はそれにプロジェクト記憶・連絡・占有・在席の 4 つを足します。4 つとも新しいテーブルに持たせ、判定の規則は `internal/service` の 1 か所に置きます。
いまの書き込みの可否は `internal/server` の `canWrite`（editor か admin）で決めていますが、4 つの判定はサービスの関数に書いて REST・MCP・CLI・Web から同じものを呼びます。

#### 言葉

| 言葉 | 意味 | サーバが受け取る場所 |
| -- | -- | -- |
| 利用者 | `users` の 1 行 | 認証（Bearer トークンかセッション） |
| 端末 | 利用者が AI を動かす機械 | `machine_label`（64 文字まで。既定はホスト名の最初の「.」より前で、`LOOPTRACK_MACHINE_LABEL` で変えられる。§9-8 と同じ） |
| セッション | AI の会話 1 本 | ヘッダ `X-Looptrack-Session`（128 文字まで）。MCP は無ければ `Mcp-Session-Id` |

#### 範囲と権限

範囲は「個人」と「プロジェクト」の 2 つです。プロジェクトの役割は既存の viewer・editor・admin（`project_members.role`）をそのまま使います。

| もの | 範囲 | 読める | 書ける | 他人のものを変える |
| -- | -- | -- | -- | -- |
| プロジェクト記憶（project） | プロジェクト | 参加者全員 | editor 以上 | editor 以上（版で守り、履歴に書き手が残る） |
| プロジェクト記憶（personal） | 個人 | 本人だけ（管理者にも 404。§9-8 と同じ） | 本人 | できない |
| 連絡 | 宛先で決まる（下の「連絡」） | 宛先と送り手 | editor 以上 | できない（追記のみ） |
| 占有 | プロジェクト | 参加者全員 | editor 以上 | editor 以上が理由つきで外せる |
| 在席 | プロジェクト | 参加者全員 | 本人のセッション | できない |
| タイムライン | 宛先で決まる（下の「投稿の規則と実装」） | 宛先と送り手 | editor 以上 | 取り下げだけ（editor 以上が理由つきで） |

参加していないプロジェクトを利用者の admin が開いたときは、既存の扱い（`NonMemberAdminRole`）と同じく viewer として読めます。ほかの利用者の個人の範囲のものは読めません。自分の個人の範囲のものは参加していなくても読み書きできます。

#### プロジェクト記憶

kit の file の置き場（`.claude/memories/` の `handoff.md`・`decision-*.md`・`caveat-*.md`）と linksee の entity が持っていたものをサーバに置きます。

| 項目 | 決定 |
| -- | -- |
| 種類 | `handoff`（引き継ぎ）・`decision`（決定）・`caveat`（注意） |
| 名前 | 種類と範囲の中で一意の短い名前（英小文字・数字・`-`。64 文字まで）。`handoff` の既定の名前は `main` |
| 要約 | 先頭の 1 行（200 文字まで）。SessionStart はこの一覧を注入する（file の置き場の `> 要約:` と同じ使い方） |
| 本文の上限 | 1 件 64 KiB、追記 1 回 16 KiB（セッション要約の `MaxDigestBytes` と同じ） |
| 書き方 | 追記（`append`。版を問わず節を末尾に足す）と置き換え（`replace`。読んだ版を `If-Match` で渡す） |
| 同時の書き込み | 追記は記憶の行をロックして並べるので、同時に書いても両方が残る。置き換えは版が食い違えば 409 `memory_version` で何も書かない（`looptrack handoff compact --sha` と同じ考え方） |
| 履歴 | 書くたびに版を 1 つ足す。版の表は SELECT・INSERT だけを与え（`deploy/grants.sql`）、書き手の利用者・端末・セッションを残す |
| 消す | 消した印の版を足す（`deleted`）。本体を消すのは下の「版の本体の消去」の 4 経路だけ |
| 資格情報 | 本文（足す節と、足した後の全体）・名前・端末のラベルに `domain.FindSecret` を掛け、当たれば拒む。プロジェクト別ルールでは緩めない（セッション要約と同じ） |
| セッション要約との住み分け | 要約はイシューに付く（着手中の作業の文脈）。記憶はプロジェクトに付く（イシューをまたぐ申し送り・決定・注意） |

実装は次のとおりです。規則は `internal/service/memory.go` の 1 か所にあり、REST・MCP・CLI・Web はそこを呼びます。

| 項目 | 実装 |
| -- | -- |
| 表 | `memories`（今の版の 1 行。project_id・scope・owner_user_id・kind・name が一意）と `memory_versions`（版ごとの操作・書き手の利用者・`machine_label`・`session_id`・経路）、`memory_bodies`（版ごとの本文の全体と要約）、`memory_purges`（本体を消した記録）。マイグレーション 0011・0015 |
| 権限の付与 | `memories` は SELECT・INSERT・UPDATE、`memory_bodies` は SELECT・INSERT・DELETE、`memory_versions` と `memory_purges` は SELECT・INSERT だけです。SQLite は `memory_versions` と `memory_purges` の書き換えと削除をトリガで拒みます |
| personal の持ち主 | `owner_user_id` はキーの一部です。project の範囲は 0 にします。ほかの利用者の要求からは引けないので、管理者にも 404 になります |
| 追記の並べ方 | 書く前に行が無ければ下書きの行（`version` 0・`deleted`）を `INSERT IGNORE` で作り、トランザクションではその行を `FOR UPDATE` で読みます。今の本文と版はこの読みで取ります。無い行への `FOR UPDATE` はギャップロックになり、別の名前の記憶を同時に作るとデッドロックになるので、行を先に作ります。下書きの行はどの読みにも出しません |
| 版の印 | 置き換えと作成の 409 と、消した記憶の 404 は `error.current` に今の版を載せます。消した記憶は今の版を `If-Match` に渡した置き換えで作り直せます |
| 要約 | 本文の最初の空でない行です。200 文字を超えると 422 `memory_summary_too_long` で拒みます |
| 範囲の渡し方 | パスに種類と名前がある経路はクエリの `?scope=`、作る経路は本文の `scope` です。逆の側に書いた要求は 400 で拒みます。種類と名前を本文に書いた追記・置き換え・消す要求も同じです |
| CLI | `looptrack memory list [--deleted] [--json]`・`show <種類> [名前] [--version N] [--history] [--json]`・`append`・`replace --version N`・`delete [--version N]`・`purge --version N|--all-versions --reason <理由> --yes`・`import [ディレクトリ]`。`--personal` で personal を扱い、本文は `--file`（既定は標準入力）から読みます。端末のラベルは `LOOPTRACK_MACHINE_LABEL` かホスト名です |
| 取り込み | `looptrack memory import` は `handoff.md`・`decision-*.md`・`caveat-*.md` を作成の経路で送ります。`> 要約:` の行は本文の先頭に移して要約にします。既にある名前は飛ばして報告する動きです。資格情報の形は手元で確かめてファイルの行と規則の語だけを出し、ほかの拒否はサーバの理由を添えます。拒まれても残りを続け、最後に終了コード 1 を返します |
| 冪等の鍵と書いた時刻 | 追記の要求の `Idempotency-Key`（英数字・`-`・`_` の 64 文字まで）を `memory_versions.idempotency_key` に残します（マイグレーション 0012）。追記と置き換えは本文の `written_at`（クライアントが本文を作った時刻）も受け取り、同じ表の列に残します。未来の時刻はサーバの今に丸めます。記憶の行のロックの中で同じ鍵を探します。同じ利用者の同じ節の再送なら新しい版を作らずその鍵の版を返し、別の本文や別の利用者なら 409 `memory_idempotency_conflict` で拒みます。鍵の無い版は NULL で、`deploy/grants.sql` の権限は SELECT・INSERT のままです |
| kit の置き場 | `LOOPTRACK_LOOP_HANDOFF_BACKEND=server`。SessionStart は `handoff/main` の本文と、ほかの記憶の要約の一覧を `LOOPTRACK_LOOP_MEMORIES_MAX_CHARS` の上限で入れます（切り出しは file の置き場と同じ規則）。注入を先に読み、退避の送信は持ち時間の残りで足りるときだけ行います。`looptrack handoff append` は追記の経路へ、`compact --version N` は置き換えの経路へ書きます。鮮度ガードは本文の印を使いません。書けたら手元の `.looptrack-freshness/handoff-written` に手元の時計で残し、先にそれを完了のマーカーと比べます。シェルの中の ID が hook の ID と結べない器でも、PostToolUse が同じ記録を hook の ID で残します。手元の記録で新しいと言えなければ、版の履歴のセッションと書いた時刻（`written_at`。無ければ版の時刻）でも見ます。通す条件はどちらかで新しいことです。書き手を比べられない版は、書き手の利用者が自分のときだけ注意を出して通し、マーカーは畳みません。一覧の応答（`GET /memory`）の `can_write` と 404 で書けない者を見分け、`user`（要求した利用者の login）で版の書き手と比べます。差し戻さずに注意だけを出します。サーバに届かないときも注意を 1 つ出して通し、マーカーを残します |
| 退避 | サーバに届かない（接続の失敗・時間切れ・5xx）ときの `handoff append / compact` は、本文を looptrack の置き場の `handoff-spool/<プロジェクトの鍵>/` に 0600 で退避して成功で終わります。作業ツリーの外なので版管理に入りません。資格情報の形の本文は退避せず拒みます。退避は冪等の鍵を持ち、送り直しても同じ鍵を使います。次の SessionStart・Stop か次の書き込みが古い順に送ります。書き手は書いたセッションのままです。送る前に `.sending` へ rename して取った時刻を残すので、別のプロセスが同時に送ることはありません。10 分を過ぎた `.sending` は落ちたものとして戻しますが、鍵があるので節は増えません。圧縮の退避は今の本文と同じなら片付け、読んだ版が今の版と同じときだけ送ります。古ければ追記にせず残して注意を出します（全文が 2 重になり、追記の上限にも当たるため）。拒まれたものも残して注意を出し、値は出しません。5xx や届かないときの送信は順序を守ってそこで止まります。残したものは `looptrack handoff spool` で確かめ、`--drop` で消します。消すと本文は残りません。書いた記録は送れた後にだけ残し、時刻は退避した時刻を使います。版にも退避した時刻を `written_at` で渡すので、どの作業ツリーが送っても鮮度の判定は同じです。完了より前の退避は完了の後に送れても Stop を通さず、残った退避で Stop を通すのも持ち主のセッションだけです。退避や `--drop` だけではマーカーは畳まれません |

#### 版の本体の消去

版は `delete` の後も全文を持ちます。だから検査をすり抜けた秘密を消す経路と、増え方を止める上限が要ります。
規則は `internal/service/memory_purge.go` の 1 か所にあります。

本体は版の行とは別の表に置きます。`memory_versions` はアプリ用の DB 利用者に UPDATE も DELETE も与えません。
追記専用の表にメタデータだけを残して本体を消せる場所へ分ける形は、会話記録と同じです。
会話記録の本体はファイルで、記憶の本体は `memory_bodies` です。要約も本文の先頭の行なので `memory_bodies` に移しています。
運用者の管理用の資格情報だけで消す形も考えましたが、保持期間と上限はサーバが動かすので使えません。

| 項目 | 決定 |
| -- | -- |
| 消えるもの | 版の本文と要約。今の版を消すと `memories` の本文と要約も外し、消した印を立てます |
| 版 | 今の版を消すと本体の無い `delete` の版を 1 つ足して版を進めます。進めないと、消す前に読んだ版の置き換えが照合を通って本文が戻るからです。古い版の置き換えと `handoff compact --version` は 409 で、退避の圧縮も古い版として残ります。古い版だけを消すときは版を進めません |
| 残るもの | 版の行（操作・書き手・端末・セッション・時刻）と、記憶の名前。名前と端末のラベルは書くときに資格情報の検査を通しています。バックアップに入った本体は、バックアップの側で消すまで残ります。デスクトップ版やローカル利用の更新前の控え（`backups/`）も同じです |
| ファイルの中 | SQLite は `secure_delete` を接続ごとに入れています。消した行を 0 で塗るので、チェックポイントの後はファイルに本文が残りません（実測）。チェックポイントの前は DB のファイルに残ります。MySQL の 0015 は `ALGORITHM=INPLACE` で表を作り直すので、落とした列の本文は `memory_versions` のファイルに残りません。既定の INSTANT では残るので指定しています（8.4.5 で実測）。`memory_bodies` の DELETE の後は 8 秒でファイルから消えました（1 回の実測）。バイナリログを有効にしたサーバのログと redo・undo のログに本文が残るかは未確認です |
| 読むと | 消した版は 404 `memory_version_purged` です。履歴には `purged` の印を付けて出し、Web には版のリンクを出しません |
| 記録 | 消すたびに `memory_purges` へ 1 行足します（`from_version`・`through_version`・`bodies`・`cause`・`actor_user_id`・`via`・`reason`）。本体の削除と同じトランザクションなので、本体の無い版には必ず記録があります |
| ロック | どの経路も記憶の行を `FOR UPDATE` してから消します。書き込みと順番が同じなので、消している間に足された版を巻き込みません |

本体を消す経路は 4 つです。

| 経路 | 消せる人 | `cause` | 対象 |
| -- | -- | -- | -- |
| `POST …/purge`・`looptrack memory purge` | project の範囲はプロジェクトの admin とサーバの管理者、personal は本人。理由が必須です | `user` | `version` か `all_versions` で指した版 |
| `looptrack purge-memory`（`LOOPTRACK_DSN` の経路。`cmd/looptrack/purge_memory.go`） | サーバの運用者。他人の personal に届くのはこの経路だけです。`--yes` が無ければ数と大きさだけを示し、`--yes` には理由が要ります | `operator`（via `admin`） | `--version` か `--all-versions` で指した版 |
| 定期の処理（`server.Housekeeping`） | サーバ（`memory_retention_days`） | `retention`（via `system`） | 下の条件の版 |
| 書き込みの中（`thinMemoryBodies`） | サーバ（`service.MaxMemoryVersions`） | `thinning`（via `system`） | 上限を超えた古い版 |

editor には消させません。書き換えと違って消去は戻せないからです。
画面にも MCP にも消す操作は置きません。AI が判断で履歴を消せる形にしないためです。
追記の節は後の版に引き継がれます。秘密を含む節を足した後に書き続けた記憶は、その版だけを消しても後の版に残ります。そのときは全部の版を消します。
`--version` で指した版の本文が後の版に含まれるときは、何も消さずに 409 `memory_purge_text_remains` で拒みます。消えたと思わせないためです。
この判定は本文の全体が含まれるかを見ます。圧縮で節の一部だけが残った版は見つけられません。
全部の版を明示の指定に分けているのは、値の抜けた要求（`version` 0）で全部が消えないようにするためです。

保持期間の既定は無期限（`memory_retention_days` 0）です。記憶は決定や注意のように長く読み返すものなので、期限で勝手に消すと困る人が出ます。
短くしたいサーバは `looptrack settings memory-retention <日数>` で変えられます（36500 日まで）。
連絡と会話記録の保持日数も同じ上限で、範囲の外の値は読むときに既定へ戻します。変更は `setting_changes` に残ります。
消すのは今の版より古い版と消した印の記憶の今の版です。生きている記憶の今の版は書いた日がどれだけ古くても残します。

版の数の上限は 1 件 100 版です（`service.MaxMemoryVersions`）。本体が 100 版を超えたら書き込みのトランザクションの中で古い版から本体を消します。
1 件の本体の合計は 64 KiB × 100 の 6.4 MiB で止まります。設定で変えられる値にはしていません。
100 は版を戻す用途に足りて最悪の大きさも許せる値です。`handoff` は 1 日に数回から十数回書かれる想定で、100 版あれば数日から数週間さかのぼれます。
間引くのは本体だけなので版の行（1 行数百バイト）は増え続けます。上限より多い版を持つ記憶は次の書き込みでまとめて間引きます。

冪等の鍵の版の本体を消した後の再送は節を足さずにその版を返します。ここで足すと消した秘密を再送が戻してしまうからです。
本文を照らせないので書き手の利用者だけを比べ、別の利用者なら 409 `memory_idempotency_conflict` です。

#### 連絡

別の端末・別の利用者のセッションへ短い知らせを送り、相手の次のターンの hook に未読を注入します。

| 項目 | 決定 |
| -- | -- |
| 宛先 | `project`（参加者全員）・`user`（利用者 1 人）・`session`（セッション 1 本。その持ち主の利用者に見える） |
| 本文 | 4 KiB まで。資格情報は拒む |
| 届け方 | hook（UserPromptSubmit と SessionStart）が自分宛ての未読を取り、注入した後に既読の印を付ける。既読はセッションごとに持つ（`project` 宛ては、同じ利用者の別のセッションにも届く） |
| イシューとのつながり | 任意でイシュー ID を添える。添えると、そのイシューに `連絡:` で始まるコメントも残す（会話が流れても経緯が残る） |
| 追記のみ | 連絡と既読の表は SELECT・INSERT だけ。取り消しはできない |
| 保持期間 | `message_retention_days`（既定 30 日。0 は無期限） |

実装は次のとおりです。規則は `internal/service/messages.go` の 1 か所にあり、REST・MCP・CLI・Web はそこを呼びます。

| 項目 | 実装 |
| -- | -- |
| 表 | `messages`（連絡の 1 行）と `message_reads`（利用者とセッションごとの既読の 1 行）。マイグレーション 0013。権限はどちらも SELECT・INSERT だけで、SQLite は書き換えと削除をトリガで拒みます |
| 宛先の持ち主 | `session` 宛ては持ち主の利用者も `user` で指定し、`me` は自分を指します。セッション ID はクライアントが名乗る値なので、読めるかは利用者で決めます。他人のセッション ID を名乗っても読めません |
| 宛先の検査 | 宛先の利用者は `project_members` の参加者だけで、参加していない管理者も宛先にできません。無い利用者・無効の利用者・参加していない利用者は同じ 422 `message_recipient` で拒み、利用者の有無を探らせません |
| 本文の検査 | 使える制御文字は改行（`\n`・`\r\n`）とタブだけで、ほかは 400 です。行を分ける文字と書式の文字も同じに拒みます。書式の文字には表示の向きを変える文字と人に見えないタグ文字が入り、ZWJ・ZWNJ だけは通します。本文は相手の AI の文脈に入るので、引用の印を抜ける文字を通しません。端末のラベルと送り手・宛先のセッションも同じ検査を掛けます。`domain.FindSecret` に当たれば 422 `message_secret` で、理由には行番号と規則の語だけを載せます |
| 未読 | このセッションに届ける連絡です。自分のセッションが送ったものと、同じ利用者の別のセッションに宛てたものを外します。手で打つ CLI のようにセッションの無い読み手は、持ち主として別のセッション宛ても見ます |
| 既読の印 | hook が未読を読み、注入の文を作ってから `inbox/read` に送ります。送れなければ次のターンにもう一度届きます。取りこぼすより 2 度届くほうを選びました |
| 注入の上限 | 1 回に 10 件、1 件 500 文字です。利用者宛てとセッション宛てを先に並べます。超えた分も既読にして件数と `looptrack message inbox --all` を知らせます。新しいセッションには保持期間の中のプロジェクト宛てがすべて未読に見えるので、残すと次のターンから同じ量が入り続けるためです |
| 注入の形 | 本文は行ごとに `> ` を付けた引用で入れ、見出しで利用者の指示とは別のものだと示します。CLI の `message inbox`・`show` と MCP の `read_inbox` も同じ引用で出します。本文に見出しと同じ形の行があっても地の文になりません。端末のラベルは引用の外に出るので、空白を含むものは見出しに載せません |
| 届かないとき | hook はサーバに届かなくても、設定が無くても、古いサーバでも何も出さずに通します。毎ターン走るので注意は出しません。`LOOPTRACK_LOOP_MESSAGES=0` で切れます |
| hook の本数 | loop に `session-start-messages` と `user-prompt-messages` を足しました。core だけの導入先には注入が入らず、summary の件数で知ります |
| イシューのコメント | 添えたときは先にコメントを書きます。記録の detail に `kind: message` を付け、トークン情報の未付与に数えません。プロジェクト別ルールで拒まれたら連絡も送りません。連絡を先に送ると、送り直しで 2 度届くからです。コメントはプロジェクトの全員が読めるので、利用者宛ての本文も見えます |
| 保持期間の効かせ方 | 読みの条件で期限を過ぎたものを外します。アプリ用の DB 利用者は DELETE を持たないので行は残ります。行を消すのは運用者が管理用の資格情報で行います。値は `looptrack settings message-retention [日数]` で変え、`setting_changes` に残します |
| summary | `unread_messages` にこのセッションの未読の件数を載せます。数えられなくても summary は止めません |

#### 占有

本番への反映・公開の PR・リリースのタグのような、プロジェクトで同時に 1 本しか動かせない作業を期限つきで取ります。
端末ごとの docker で回す DB つきの検査は端末の中で閉じるので対象にしません。

| 項目 | 決定 |
| -- | -- |
| 名前 | プロジェクトの中で一意（英小文字・数字・`-`・`.`。64 文字まで）。例: `deploy.dev`・`publish` |
| 取る | 期限（既定 1 時間・上限 24 時間）と目的（200 文字まで）を付けて取る。取っている者がいれば 409 `lease_held` と、取っている者・目的・期限を返す |
| 延ばす・返す | 取っている者（取ったときの鍵か、同じ利用者の空でない同じセッション）だけ。端末をまたいで渡すときは返してから取り直す |
| 期限切れ | 期限を過ぎたものは誰でも取れる。サーバは期限切れを自動で返したことにせず、次に取った者の記録に「期限切れから取った」と残す |
| 外す | editor 以上の誰でも、理由（必須）を付けて外せる。外された者には連絡（`user` 宛て）で知らせる |
| 記録 | 占有の表は SELECT・INSERT・UPDATE（今の持ち主の 1 行）。取る・延ばす・返す・外すの記録は別の表に追記のみで残す |

実装は次のとおりです。規則は `internal/service/lease.go` の 1 か所にあり、REST・MCP・CLI・Web はそこを呼びます。

| 項目 | 実装 |
| -- | -- |
| 表 | `leases`（資源ごとの今の持ち主の 1 行。空きは `holder_user_id` が NULL で、行は消しません）と `lease_events`（記録）。マイグレーション 0014 |
| 権限の付与 | `leases` は SELECT・INSERT・UPDATE、`lease_events` は SELECT・INSERT だけです。SQLite は `lease_events` の書き換えと削除をトリガで拒みます |
| 同時に取る | 取る前に空の行を `INSERT IGNORE` で作り、トランザクションではその行を `FOR UPDATE` で読みます。無い行への `FOR UPDATE` はギャップロックになり、同時に取ると 1213 のデッドロックになるからです。延ばす・返す・外すは行の有無をロックなしで確かめ、無ければトランザクションを始めずに 404 を返します。持ち主を比べる今の時刻はロックの後で取ります |
| 取っている者 | 取るたびに世代の鍵（`lease_token`）を作り、取った者の応答にだけ返します。DB には SHA-256 を置き、summary・一覧・記録・Web には出しません。延ばす・返すは鍵が一致すれば通し、鍵が古ければ 409 `lease_not_holder` です。セッションが変わった MCP の接続でも鍵で返せます。鍵が無い要求は、同じ利用者の空でない同じセッションのときだけ通します。セッションの無い要求を同じ者と見ないのは、同じ利用者の別の端末や期限切れの後の遅い要求が、次の持ち主の占有を消すからです。同じセッションがもう一度取っても 409 `lease_held` で、長くするなら延ばします |
| 延ばす | 新しい期限は今から `ttl_seconds` 後です（上限 24 時間）。省くと今の期限と「今 + 1 時間」の遅いほうなので、省いて残りが縮むことはありません。期限が切れた後は 409 `lease_expired` で取り直しを求めます。切れた占有は誰かがもう取っているかもしれないからです |
| 返す | 取っている者は期限が切れた後でも、次に取られるまでは返せます。ほかの者は 409 `lease_not_holder` で、持ち主を `error.current` に載せます。空いている資源は 404 です |
| 目的と理由 | どちらも必須の 1 行で 200 文字までです。全員に見えるので、資格情報の形は 422 `lease_secret` で拒みます。名前・端末のラベル・セッション ID も同じです。目的は summary で AI の文脈に入るので、これらの使える文字は連絡の 1 行の欄と同じです |
| 記録に残すもの | 操作・操作した利用者と端末とセッション・経路・目的・理由・期限・操作の前の持ち主です。`was_expired` は操作の時点で前の占有の期限が切れていた印で、取る操作なら「期限切れから取った」を表します |
| summary | `GET /summary` と MCP の `project_summary` は `leases` に今有効な占有だけを載せます。CLI の `issue summary` は 1 件以上あるときだけ節を出すので、SessionStart の要約にも入ります。期限切れは一覧（`GET /leases`）にだけ `expired: true` で出ます |
| CLI | `looptrack lease list [--json]`・`show <名前> [--json]`・`acquire <名前> --purpose 文 [--ttl 30m]`（`lease_token=<鍵>` の行を出します）・`extend <名前> [--ttl 30m] [--token 鍵]`・`release <名前> [--token 鍵]`・`break <名前> --reason 文`。取れないときは終了コード 1 で、手順やスクリプトはこれで止められます |
| Web | `/p/{slug}/leases`（一覧）と `/p/{slug}/leases/{name}`（記録）。閲覧だけです |
| kit の hook | 足しません。本番への反映のコマンドはプロジェクトごとに違い、kit に書くとプロジェクト固有の分岐になるからです。使うプロジェクトは反映の手順やスクリプトで `looptrack lease acquire` を呼び、終了コードで止めます |
| 外された者への連絡 | 外したトランザクションの確定の後に `SendMessage` で `user` 宛てに送ります。本文は外された者の言語で、資源・外した者・理由・目的を書きます。取っていた同じセッションが自分で外したときは送りません。送れなくても外した結果は戻しません。持ち主が既に参加者でないと送れないのに、そのときこそ外したいからです。送れなかったら応答の `notice_failed` が true になり、CLI と MCP が 1 行で知らせます |

#### 在席

どの利用者のどの端末のセッションが、どのブランチ・イシューで動いているかを summary と Web に出します。

| 項目 | 決定 |
| -- | -- |
| 送るもの | セッション ID・AI の種類・端末のラベル・ブランチ・HEAD の SHA・作業ツリーのディレクトリの名前（最後の要素だけ。git の外と、作業ツリーがホームやルートのときは送らない） |
| 着手中のイシュー | 送らず、読むときにサーバが着手の記録から引く |
| 送らないもの | 作業ツリーの絶対パス（ホームディレクトリに利用者名が入る） |
| 送る時 | 既にある配線の SessionStart と Stop（hook の summary と同じ経路）。長いターンの間は既にある PostToolUse・UserPromptSubmit の配線で 5 分に 1 回まで。届かないときは止めない |
| 動いている | 最後に送ってから 15 分以内。SessionEnd を受けたら外す |
| 保持 | 最後に送ってから 7 日で消す（定期の処理） |

実装は次のとおりです。規則は `internal/service/presence.go` の 1 か所にあり、REST・Web・summary はそこを呼びます。

| 項目 | 実装 |
| -- | -- |
| 表 | `session_presence`（プロジェクト・利用者・セッションごとの 1 行）。マイグレーション 0016 |
| 権限の付与 | SELECT・INSERT・UPDATE・DELETE です。動いている間の状態なので、記録の表と違って書き換えて消します |
| 本人のセッション | キーに利用者が入ります。他人のセッション ID を名乗っても別の行になり、他人の行は変わりません。役割は問いません。viewer の AI も動いているセッションだからです |
| 文字の検査 | セッション ID に連絡の 1 行の欄と同じ検査を掛けます。端末のラベル・ブランチ・ディレクトリの名前は文字・数字・`.`・`_`・`-`・`/` だけで 64 文字までに絞り、資格情報も拒みます（`domain.PresenceText`）。viewer も名乗れて summary で他人の AI の文脈に入るので、文として読める値を通さないためです。ディレクトリの名前に `/` があれば 400 で拒み、パスを受け取りません。hook は通らない値を空にして送り、セッションは一覧に残します |
| 文脈に入る形 | summary と `project_summary` は値をバッククォートで囲み、見出しで参加者が名乗った値だと示します |
| 行数の上限 | 利用者ごとに 1 プロジェクト 20 行までで、超えたら自分の古い行から消します。一覧の 50 本は利用者ごとの新しい順の順位が小さい行から選ぶので、1 人の行で埋まりません |
| 自分のセッション | 同じ利用者の同じセッションです。閲覧側が MCP の接続 ID のときは会話の ID と比べられないので、同じ利用者の行を自分のものと見て summary から外します |
| 着手中のイシュー | In Progress のイシューの着手の記録（`store.InProgressStarters`）から、利用者とセッションが同じものを引きます。全員に見える値を名乗らせずに済み、終えたイシューが次の送信まで残ることもありません |
| 送る経路 | SessionStart は `summary`、Stop と SessionEnd は `usage` の hook が送ります。ターンの途中は `issue-freshness-mark`（Claude Code の UserPromptSubmit と Bash・Read・Edit・Write・NotebookEdit の PostToolUse）と `usage`（PostToolUse）が 5 分に 1 回まで送ります。新しい配線を足さないので `init` をやり直さなくても動きます。`init --no-usage` の配線では Stop と SessionEnd に送りません。`LOOPTRACK_USAGE=0` では止まりません |
| 限界 | Codex の PostToolUse は MCP のツールだけに配線があるので、Codex で MCP を呼ばない 15 分を超えるターンの間は停止と出て summary の一覧からは外れ、次の Stop で作業中に戻ります。SessionEnd の後に遅れて届いた送信は行を戻します。その行は 15 分で summary から外れ、状態つきの一覧には停止として 24 時間残ります |
| 届かないとき | 送るのは `usage` の切り離した子プロセスで、hook は待ちません。届かない・古いサーバ・拒まれたときも何も残さず、次の Stop で送り直します。退避はしません |
| summary | `GET /summary` と MCP の `project_summary` は `active_sessions` に自分以外のセッションを新しい順に載せます（50 本まで）。CLI の `issue summary` は 1 本以上あるときだけ節を出すので、SessionStart の要約にも入ります |
| Web | `/p/{slug}/presence`（一覧）。閲覧だけで、自分のセッションも出ます。行に載せる項目ですべて見えるので詳細の画面は置きません。この画面とダッシュボードのセッションの区画は、下の「状態つきの一覧」と同じ `service.SessionStates` を呼びます。先頭の列に状態を文字で出し、返答待ちには未回答の依頼の件数を、停止には最後の送信からの経過時間を添えます。受信箱の画面はまだ無いので、件数にリンクは付けません。依頼から作った行の時刻は「-」です |
| 状態 | `state` は返答待ち（`waiting`）・作業中（`working`）・停止（`stopped`）のどれかです。返答待ちに数える判断の依頼が 1 件以上あれば、在席の時刻に関わらず返答待ちです。数えるのは出来事の無い依頼のうち、期限が無いか期限前か、期限を過ぎても `on_timeout` が wait のものです。依頼と在席は利用者と `blocking_session` で結びます。依頼が無ければ最後の送信から 15 分以内で作業中、超えれば停止です |
| 状態の欄 | 行に `state`・`pending_decisions`（数える依頼の件数）・`waiting_since`（最も古い依頼の時刻。無ければ空）・`idle_seconds`（最後の送信からの秒数）を足しました。summary の `active_sessions` は行の範囲（15 分以内のほかのセッション）と文面を変えず、欄だけが増えます |
| 状態つきの一覧 | `GET /projects/{slug}/presence` は最後の送信から 24 時間以内の行と、返答待ちのセッションを返します。在席の行が無いセッションの依頼は、依頼の利用者・端末のラベル・セッションから行を作ります。その行の `idle_seconds` は null で `last_seen_at` は空です。SessionEnd で在席の行が消えたセッションも、未回答の依頼があればこの形で返答待ちに出ます。人の番が残っていることを見せるためです。並びは返答待ち（依頼の古い順）・作業中・停止（どちらも新しい順）で、50 本の上限は返答待ちと作業中から先に埋めます |

#### タイムライン

同じプロジェクトで動いている各セッションがいま何をしているかを時系列で読める置き場です。各セッションは決まった場面でタイムラインを読み、ほかのセッションの動きを知ったうえで自分の作業を進めます。書くのも読むのも AI のセッションで、人が使う画面は作りません。
下の「投稿の規則と実装」の仕組みを土台にします。投稿は誰かが書いた指示を届ける仕組みでした（もとの名前は「AI 間連絡板」）。タイムラインはそこへ、サーバが自動で載せる出来事とセッションが書く近況を足します。

この節は設計です。実装済みなのは書く側です。投稿（`info`・`request`・`hold`）は「投稿の規則と実装」の節に書きました。自動の出来事・近況（`update`）の投稿・在席の開始の印・コミットを受ける経路も実装しました（下の「書く側の実装」）。未読と「いま」の表示・読んだ位置を進める経路・読む窓もサーバに実装しました（下の「読む側の実装」）。hook での確認も実装しました（下の「hook の実装」）。実機で文が AI に届くかの確認は済んでいません。

| 項目 | 決定 |
| -- | -- |
| 名前 | CLI と英語は `timeline`。日本語は「タイムライン」。セッションが書くものを「投稿」、サーバが自動で載せるものを「出来事」と呼ぶ |
| 範囲 | プロジェクト単位だけ |
| 投稿の種類 | `update`（近況）・`info`（知らせ）・`request`（動作の依頼）・`hold`（待機）。後ろの 3 つは投稿の種類として実装済み |
| 出来事 | イシューの起票・状態の変更・担当の変更・コメント、占有の取得・返却・強制解除、セッションの開始と終了、コミット |
| 確認と投稿の場面 | セッション開始・作業開始・作業区切り・セッション終了の 4 つ。依頼と待機は書き込みの前にも確かめる |
| 読む窓 | 出来事と近況は 7 日。依頼と待機は窓に関わらず、取り下げか期限まで出し続ける |
| 行の扱い | 消さずに残し、読みの条件で外す。保持期間は連絡と同じ `message_retention_days` |
| 近況の投稿 | 任意。作業区切りで書くよう促すが、書かなくても止めない |
| 未読の確認 | 作業区切りの後は必須。読み残しがあればターンの終わりにやり直しを求める |
| 指示として扱う範囲 | 実装済みの投稿と同じ。待機は誰が出しても従い、依頼は同じ利用者のセッションからのものだけを指示として扱う。近況と出来事は知らせとして読む |

#### タイムラインに載るもの

投稿のうち `info`・`request`・`hold` の規則は実装済みのものを変えません。宛先・本文の上限・改訂・取り下げ・了解・到達の状況は「投稿の規則と実装」の表のとおりです。

近況（`update`）は「いま何をしていて次に何をするか」を 1〜3 行で書く投稿です。

| 項目 | 決定 |
| -- | -- |
| 宛先 | プロジェクトの全員だけ |
| 本文 | 500 文字まで。連絡と同じ文字の検査を掛け、資格情報は拒む |
| 添えるもの | 着手中のイシュー ID を添えられる。イシューにコメントは残さない |
| 改訂と取り下げ | 持たない。書き直すときは次の近況を投稿する |
| 了解 | 求めない |
| 「いま」の表示 | 動いているセッションごとに最新の 1 件だけを出す。古い近況は時系列に残り、窓の中なら CLI で読める |
| 書ける者 | editor 以上（連絡と同じ） |

出来事はサーバが元の記録と同じ取引の中で書きます。AI が書き忘れても載ります。

| 出来事 | 元の記録 | 1 行に載せるもの |
| -- | -- | -- |
| イシューの起票 | `issue_events` の `create` | イシュー ID・種類・タイトル |
| イシューの状態の変更 | `issue_events` の `status`（detail の `from`・`to`） | イシュー ID・前後の状態・タイトル。コメントを添えた変更（detail の `comment_seq`）はその旨も |
| イシューの担当の変更 | `issue_events` の `assign` | イシュー ID・新しい担当。引き取りならその旨も |
| イシューへのコメント | `issue_events` の `comment` | イシュー ID とコメントが付いたこと。本文は載せない |
| 占有の取得・返却・強制解除 | `lease_events` の `acquire`・`release`・`break` | 占有の名前・目的。強制解除は理由も |
| セッションの開始 | SessionStart で送る在席（開始の印を足す） | AI の種類・端末のラベル・ブランチ |
| セッションの終了 | 在席の終了（SessionEnd で送る DELETE） | 端末のラベル |
| コミット | hook が送る新しい経路 | ブランチ・SHA の先頭・件名（1 行目） |

- どの出来事にも行った利用者・セッション・端末のラベル・時刻を持たせます。端末のラベルは在席から引くので、在席を送らないセッションでは空になります。
- 占有の延長（`extend`）は載せません。持ち主が変わらないからです。期限切れも載りません。占有は期限切れを自動で返したことにしないので、次に取った者の取得で分かります。
- イシューの出来事のうち `update`・`verify`・`attach`・`rule_override` などは載せません。載せるのは上の表の 4 つだけです。
- 担当の変更で載せるのは `assign` だけです。引き取りでは `assign` と `assignee_takeover` の両方が書かれるので、後者は「引き取り」の印にだけ使います。`assignee_override` は担当を替えずに本文を直した記録なので載せません。担当の無いイシューを In Progress にしたときに操作した本人へ自動で付く担当（上の担当の規則の R1。`next`・`status` の In Progress・In Progress での起票。detail の `auto`）も載せず、状態の変更か起票の 1 行にまとめます。
- コメントは連絡や投稿が残したもの（detail の `kind` が `message`）も載せます。イシューを添えた投稿では投稿とコメントの 2 行になります。外すと連絡に添えたコメントがどこにも出なくなるからです。
- セッションの開始は hook が SessionStart の在席に開始の印を付けて送ったときに書きます。終了の印（SessionEnd）と対にします。在席の行が新しくできたかでは決めません。終了の後に遅れて届いた送信や、行数の上限と保持期間で行が消えた後の送信が偽の開始になるからです。再開（resume）の SessionStart でも開始が載ります。異常終了では終了の出来事が書かれません。「いま」の表示は在席が 15 分以内かで決めるので、終了の出来事が無くても動いていないセッションは外れます。
- コミットは件名に連絡と同じ資格情報の検査を掛け、当たったら件名を載せずにブランチと SHA だけを書きます。件名は 200 文字で切ります。送るのは loop を入れたプロジェクトのセッションだけです。
- いまの完了の検知は 1 回のツールの呼び出しのコミットを 1 件に畳み、引き継ぎのファイルだけのコミットを外します。タイムラインには全部を載せるので、hook はそのセッションがその作業ツリーで最後に観測した HEAD から今の HEAD までのコミットを 1 件ずつ送ります（下の「hook の実装」の「コミットの範囲」）。1 回に送るのは 20 件までで、超えた分は件数を 1 行で載せます。
- MCP の経路で会話の ID が取れない操作は、セッションが接続の ID か空になります。その出来事は利用者までしか分かりません。

#### タイムラインの表と通し番号

実装済みの 4 つの表（0018 のマイグレーションで名前を改めたもの）を引き継ぎ、出来事の表と読んだ位置の表を足します。追記専用の方針は変えません。

| 表（いまの名前） | 持つもの | 権限 |
| -- | -- | -- |
| `timeline_posts` | 投稿の変わらない部分。種類に `update` を足す | SELECT・INSERT |
| `timeline_post_events` | 投稿の出来事（投稿・改訂・取り下げ）と通し番号 | SELECT・INSERT |
| `timeline_post_receipts` | 依頼と待機の受け取りと了解 | SELECT・INSERT |
| `timeline_heads` | プロジェクトごとの通し番号の最新の値 | SELECT・INSERT・UPDATE |
| 出来事の表（新しく足す） | 自動の出来事 1 件 1 行。通し番号・種類・行った者・セッション・イシュー・1 行の文面の材料 | SELECT・INSERT |
| 読んだ位置の表（新しく足す） | セッションごとに「どの通し番号まで受け取ったか」。進むたびに行を足し、最大の値を読む | SELECT・INSERT |

- 通し番号は投稿と出来事で 1 本です。書く取引の中で `timeline_heads` の行をロックして進めます。ロックは取引の確定まで持つので、番号の順と確定の順が食い違いません。
- `timeline_heads` のロックは取引の最後に 1 度だけ取ります。その取引が書く出来事はそこでまとめて番号を振って書きます。head を握ったままほかの行のロックを待つとデッドロックになるからです。メンバーの削除に伴う担当の付け替えは 1 つの取引で複数のイシューを順にロックするので、途中で head を取る作りにはできません。読んだ位置より小さい番号が後から現れることは無く、位置だけで未読を決められます。
- 出来事は元の記録と同じ取引で書きます。元の記録だけが残って出来事が抜けることを防ぐためです。`issue_events` と `lease_events` の書き込みは既に取引の中にあります。在席の送信と終了はいま取引の外で実行しているので、開始か終了の印が付いた送信だけを取引に包みます。
- イシューの書き込みのたびにプロジェクトの 1 行をロックすることになります。同じプロジェクトで書き込みが重なったときの待ちは `internal/service` の `TestTimelineHeadLockWaitMySQL`（MySQL だけで走る）で測ります。2026-11-11 に開発用の MySQL（Docker Desktop・並走なし）でコメント 1 件の所要時間を各 80 件測った値は、1 本で p50 8.5 ms・p95 14.6 ms、8 本が同時に書くと p50 30.8 ms・p95 50.9 ms でした。8 本の重なりでも 1 件あたり 50 ms ほどで、待ちが作業を止める大きさではありません。
- 何を載せるかの規則は `internal/service` の 1 つの関数に置きます。イシューの記録を書く service の各所（`store.InsertEvent` を呼ぶところ）がその関数を呼びます。取り込み（`import`）は `issue_events` へ直接書く別の経路なので載せません。
- 表を足すマイグレーションは新しい番号で、MySQL と SQLite の両方に置きます。

#### 書く側の実装

出来事の表と読んだ位置の表は 0019 のマイグレーションで足しました。名前は `timeline_events` と `timeline_reads` で、どちらも追記専用です（`deploy/grants.sql` は SELECT・INSERT、SQLite はトリガ）。読んだ位置の表を書くのは下の「読む側の実装」の `SeeTimeline` です。

| 項目 | 実装 |
| -- | -- |
| 出来事の種類 | `issue_create`・`issue_status`・`issue_assign`・`issue_comment`・`lease_acquire`・`lease_release`・`lease_break`・`session_start`・`session_end`・`commit`（表の CHECK と同じ値） |
| 1 行に持つもの | 通し番号・種類・行った利用者・セッション・端末のラベル（在席から引く。無ければ空）・イシュー・時刻・経路と、文面の材料の `detail`（JSON）。文面は読む側で組み立てる |
| `detail` | 状態の変更は `from`・`to`・`comment`（コメントを添えた変更）、担当の変更は `to`・`takeover`（引き取り）、コメントは `message`（連絡や投稿が残したもの）。イシューの出来事には書く時点の `issue`（表示の ID）と `title` も、起票には `type` も入れる。占有は `name`・`purpose`、強制解除は `reason` も。開始は `agent`・`branch`。コミットは `branch`・`sha`・`subject` で、件名を載せなかったときは `subject_withheld`、件数だけの行は `omitted` |
| 何を載せるかの規則 | `internal/service/timeline_events.go` の `timelineEventsOf` の 1 か所。`store.InsertEvent` と `store.InsertLeaseEvent` は service の `recordIssueEvent` と `recordLeaseEvent` を通して呼び、取引ごとの収集器に源を溜める。行った利用者の分からない記録（`actor_user_id` が無いもの）は載せない |
| 通し番号を振る時点 | `inTx` が `fn` の後・確定の前に `flushTimeline` を 1 度だけ呼ぶ。そこで端末のラベルとイシューの見出しを読み、`projects` の行を共有ロックで読んでから `timeline_heads` の行を 1 度だけロックし、その取引の出来事と投稿の出来事に書いた順にまとめて番号を振る |
| ロックの順 | イシュー・占有 → `projects`（共有）→ `timeline_heads`。起票は採番で `projects` の行を先に排他で握るので、出来事の外部キーの共有ロックを head の後に取ると逆の順になる。先に共有ロックを取ってそろえる |
| 投稿の出来事 | 版の計算と取り下げ済みの確かめは head を握った後に行う（収集器に関数として入れる）。投稿の行（`timeline_posts`）は取引の途中で書く |
| head の行 | プロジェクトを作るとき（`CreateProjectNoMember`）と 0019 で作る。無ければ取引の中で作ってから握る |
| 近況（`update`） | 宛先は全員だけ（省けば全員）・本文は 500 文字まで・期限と解除の条件は拒む・イシューを添えてもコメントは残さない・改訂と取り下げと了解は拒む。受け取りの記録で届ける一覧・未達・軽い確認・summary の件数には入れない。0019 で `timeline_posts` の CHECK を付け直した（SQLite は 3 つの表を作り直した） |
| セッションの開始 | 在席の送信（`POST …/presence`）に `start: true` を足した。印の付いた送信だけを取引に包んで開始の出来事を書く。印の無い送信は取引の外のまま |
| セッションの終了 | 在席の終了（`DELETE …/presence`）を取引に包み、消す前の在席の端末のラベルで終了の出来事を書く。行が無くても書く |
| コミット | `POST /api/v1/projects/{slug}/timeline/commits`（`{branch, commits: [{sha, subject}], omitted}`）と CLI の `looptrack timeline commit [--since <SHA>] [--branch <名前>] [--dir <作業ツリー>] [--until <SHA>] [--pending <パス>]`（`--dir` は hook の切り離した子が渡す）。editor 以上。21 件目からは件数だけの 1 行にする。SHA は 16 進数の 7〜64 文字。件名は 1 行目を 200 文字で切り、資格情報の形か 1 行として読めない文字なら載せない（要求は拒まない）。MCP のツールは持たない。同じプロジェクトの同じ SHA のコミットは、読む窓（7 日）の中に既にあれば重ねて載せない（通し番号の行を握った後に、ロックつきの読み（MySQL は `FOR SHARE`）で確かめるので、握るのを待つ間に先の取引が確定させた行も見え、並んで送られても二重にならない。応答の `recorded` は受け取った数） |

#### タイムラインの読み飛ばしを無くす仕組み

何が未読かはサーバが決めます。手元のファイルが消えても同じものがもう一度届くだけで、抜けません。

| 項目 | 決定 |
| -- | -- |
| 出来事と近況の未読 | 通し番号がこのセッションの読んだ位置より大きく、読む窓（7 日）の中にあるもの。保持期間（`message_retention_days`）が 7 日より短ければ保持期間で切る。自分のセッションが起こしたものは外す。同じ利用者の別のセッションのものは外さない |
| 依頼と待機の未達と未了解 | 実装済みの投稿と同じく受け取りの記録から決める。読む窓は掛けない |
| 読んだ位置を進めるとき | hook か CLI が 1 行を文脈に入れた出来事までだけ進める。件数だけを出した分は進めない。位置を送るのは注入の文を作り終えた後で、時間切れで出力できなかったときは進めない |
| 文が AI に届かない場面 | 位置を進めるのは、足した文が AI に届くと実機で確かめた場面と AI の組み合わせだけ。届かない組み合わせでは進めず、届く場面で出す |
| 注入の上限 | 出来事と近況は 1 回に 20 行で、古いものから出す。超えた分は件数を知らせて未読のまま残し、次の場面で続きを出す |
| 新しいセッション | 「いま」の表示と直近 20 行を出し、読んだ位置をその時点の最新に置く。窓の中でそれより古いものは件数だけを知らせる |
| 続きのセッション | 同じセッション ID で再開したときは、前の位置からの未読を出す。7 日より長く止まっていたら窓の外の分は件数も出さない |
| 「いま」の表示 | 動いているセッション（在席が 15 分以内）ごとに、端末のラベル・ブランチ・着手中のイシュー・最新の近況を 1〜2 行で出す。取られている占有と有効な待機と依頼も並べる |
| 並べる順 | 未了解の `hold`・未了解の `request`・「いま」の表示・未読の出来事と近況（古い順）・未達の `info` |
| 軽い確認 | 手元に持つのは読んだ位置と、自分に効く有効な待機の ID の並び。サーバの最新の通し番号が読んだ位置と同じで並びも同じなら何も取りに行かない。上限で残した未読があれば位置が最新より小さいので取りに行く。投稿の軽い確認（`GET …/check`）を広げて使う |
| 期限で解けた待機 | 通し番号は進まない。待機の ID の並びが変わるので気づき、解けたことを 1 行で知らせる（実装済みの投稿と同じ） |
| 確かめられなかったとき | サーバに届かなければ作業は止めず、最後に確かめた時刻を 1 行で知らせる。知らせは 10 分に 1 回まで。機能の無い古いサーバには何も出さない |

20 行と 7 日は既定の値です。7 日は利用者が決めました。20 行は実測の前に置いた値です。hook の実装のときに文脈の消費を測り、直すかどうかは利用者が決めます。書き込みの前の確認で出来事と近況も出すかどうかも、同じ実測の後に利用者が決め直します。

#### 読む側の実装

規則は `internal/service/timeline_read.go` の 1 か所にあり、REST・MCP・CLI と `next`・`set_status` の結果はそこを呼びます。

| 項目 | 実装 |
| -- | -- |
| 未読を読む | `ReadTimeline`。位置は動かしません。最新の通し番号を先に読み、その番号までの行だけを読みます。通し番号は確定の順に並ぶので、位置より小さい番号が後から現れません |
| 読む窓 | 7 日（`TimelineReadWindow`）と `message_retention_days` の短いほうです。出来事は `timeline_events.created_at`、近況は投稿の出来事の時刻で切ります |
| 自分のセッション | 利用者とセッションの両方が同じ出来事と近況を外します。同じ利用者の別のセッションのものは出します。セッションの無い読み手はセッションの無い自分の操作を外します |
| 1 回の上限 | 出来事と近況を合わせて 20 行（`MaxTimelineReadRows`）です。続きのセッションは古いほうから 20 行で、残りは `remaining` に件数を返します |
| 進める値 | `advance_to` です。残りがあれば返した行のうち最大の番号、無ければ先に読んだ最新の通し番号です。自分の出来事と投稿の出来事も番号を持つので、残りが無いのに最新まで進めないと軽い確認が毎回取りに行くからです |
| 新しいセッション | 位置の行が無いセッションです。「いま」と窓の中の直近 20 行を返し、それより古い行は `older` に件数だけを返します。`advance_to` は最新の通し番号です |
| 読んだ位置 | `SeeTimeline` が `timeline_reads` に行を足します。今の位置以下と 0 以下なら足さず、最新の通し番号より先には置きません。0 の行を作ると、位置の無いセッションの次の読みが新しいセッションから続きのセッションに変わるからです。セッションの無い要求は拒みます。セッションの無い読み手どうしで 1 つの位置を共有してしまうので、その読み手は位置を持ちません。役割は問わず、セッションには連絡の 1 行の欄と同じ検査を掛けます |
| 「いま」 | ほかの動いているセッション（在席が 15 分以内。自分のセッションは外す）ごとの端末のラベル・ブランチ・着手中のイシュー・窓の中の最新の近況です。期限の切れていない取られている占有と、このセッションに効く有効な待機と依頼も並べます |
| 1 行の文面 | 出来事の材料から読む側の言語で組みます（`service.timeline.row.*`）。タイトル・件名・近況の本文・占有の目的と理由は文面に入れず、`quote` と個別の欄に入れます。呼び出し側が引用の印を付けて出すためです。端末のラベル・ブランチ・エージェントはバッククォートで囲み、バッククォートを含めば `?` を出します |
| 軽い確認 | `GET …/timeline/check` に `read_seq`・`has_position`・`behind` を足しました。`behind` は位置が無いか最新より小さいときに真で、上限で残した未読があれば真です |
| REST | `GET …/timeline/unread?limit=N&now=1&hook=1`（`now=1` は続きのセッションにも「いま」を付ける。`hook=1` は残りの知らせを「次の場面で届く」の文面にする）・`GET …/timeline/now`・`POST …/timeline/seen`（`{seq}`）。読んだ結果は構造化の値と、並べる順に組んだ `text` を返します。最新の通し番号は `head_seq` という名前で返し、`seen` に渡す値（`advance_to`）と取り違えにくくしています |
| MCP | 読むだけの `timeline_unread`・`timeline_now` と、位置を進める `timeline_seen` です。`timeline_unread` の本文の末尾に `timeline_seen` に渡す番号を案内します。`timeline_seen` は変更系ですが自分のセッションの位置だけを書くので、`imWriteTools` には入れていません（`timeline_ack` と同じ扱い） |
| CLI | `looptrack timeline unread [--limit N] [--now] [--no-seen] [--json]` は文面を出し終えてから位置を進めます。`--no-seen` と `--json` と、セッション ID の無い読み手は進めません。`now [--json]` と `seen <番号>` も足しました。`check` の行には `read=<位置か -> behind=<0 か 1>` が続きます |
| `next` と `set_status` | `next`（着手したか着手するイシューがあるとき）と In Progress・Done・Canceled への変更の結果に、未読と未了解を `timeline` として載せます。REST は構造化の値だけで、本文（`text`・`messages`）に足さず位置も進めません。位置を送らない古いクライアントの見る本文を変えないためです。MCP は本文に足して位置を進め、出した投稿の受け取りも記録します。セッションの無い要求では位置を進めません。ツールの結果に足した文が AI に届くという前提は推定で、実機ではまだ確かめていません。hook の実装のときに Claude Code と Codex の実機で確かめます |

#### 確認と投稿の場面

読むのも書くのも次の 4 つの場面を軸にします。待機と依頼だけは長い作業の途中にも届くよう、書き込みの前（PreToolUse）にも確かめます。投稿の設計にあった MCP のツールの結果すべてに付ける注記は持ちません。これは設計の判断です。

| 場面 | 読む | 書く | 載せる先 |
| -- | -- | -- | -- |
| セッション開始 | 新しいセッションは「いま」の表示と直近の出来事。続きのセッションは未読 | セッションの開始の出来事（サーバが在席の送信から書く） | 既にある `session-start-messages` の処理に足す |
| 作業開始 | 未読と未了解。自分に効く有効な待機 | イシューの状態の変更の出来事（サーバが書く） | `next` と In Progress への変更の結果。利用者の発言の時点でも `user-prompt-messages` の処理で出す |
| 作業区切り | 未読と未了解。読み残しがあればターンの終わりにやり直しを求める | コミットの出来事（hook が送る）・完了の出来事（サーバが書く）・近況（AI が書く。任意） | 既にある `post-work-complete-handoff-mark` と `stop-handoff-freshness` の処理に足す |
| セッション終了 | 読まない | セッションの終了の出来事（サーバが在席の終了から書く） | 既にある `usage` の hook が SessionEnd で送る在席の終了 |
| 書き込みの前（PreToolUse） | 軽い確認を 1 分に 1 回まで行い、新しく届いた依頼と待機があれば出す。前の確認で持っていた待機が並びから外れていれば 1 件 1 行で出す（取り下げは理由つきで「解けた」、それ以外は「このセッションには効かなくなった」）。出来事と近況は出さない。止めない | 書かない | 既にある `pre-tool-scope-guard` の処理に足す |

- 作業区切りは引き継ぎの鮮度ガードと同じ合図です。成功した `git commit`・CLI の `close` と `status <ID> Done|Canceled`・MCP の `set_status` の Done と Canceled を完了として拾います。
- 完了を拾った PostToolUse はコミットならその出来事を送ります。続けて未読を文脈に入れて近況を書くよう 1 行で促します。同時に「区切りの後の確認が済んでいない」印をセッションごとに積みます。
- 印には区切りの時点の最新の通し番号を持たせます。ターンの終わりの Stop は印を見て、その番号までの未読か未了解の自分宛ての依頼や待機が残っていればやり直しを求めて未読を出します。読み終えていれば印を畳みます。区切りの後に載った分は次の場面に回します。ほかのセッションが書き続けていても Stop が止まり続けないようにするためです。近況を書いたかは見ません。
- MCP だけで動くセッションには `next` と `set_status` の結果に未読と未了解を足します。作業開始と作業区切りがこの 2 つに当たるからです。
- どの場面も既にある hook と経路に足します。設定に入っているのは `looptrack hook <名前>` で処理は実行ファイルの側にあるので、導入先は `looptrack issue init` をやり直さなくても動きます。一時ディレクトリに基点の版で init した配線のまま、新しい実行ファイルで 4 つの場面が動くことを確かめました（Claude Code と Codex の配線）。AI の実機で文が届くかは別に確かめます。
- セッション終了は core の層の配線（`internal/client/kitinit/wiring.go` の SessionEnd の `usage`）に載ります。kit/loop の manifest に SessionEnd の hook はありません。
- コミットの送信は hook の時間切れ（4 秒）に掛からないよう、在席と同じく切り離した子プロセスで行います。未読の取得は連絡の hook と同じく hook の中で待ちます。
- 本文と件名は連絡と同じく行ごとに引用の印を付けて入れ、見出しでほかのセッションが書いたものだと示します。
- 切る手段は連絡と同じ `LOOPTRACK_LOOP_MESSAGES=0` です。

#### hook の実装

規則は `internal/client/hook/loop/timeline.go` の 1 か所にあり、既にある hook がそこを呼びます。サーバへの要求は `internal/client/cli/timeline_access.go`（`MemoryAccess` の口）です。

| 項目 | 実装 |
| -- | -- |
| セッション開始・作業開始 | `MessagesHook`（`session-start-messages`・`user-prompt-messages`）が連絡の後に `GET …/timeline/unread?hook=1&limit=20` を読み、サーバの `text` をそのまま足す。新しいセッションか続きのセッションかはサーバが位置で決める |
| 作業区切り | `PostWorkCompleteHandoffMark` が完了を拾った後に、コミットなら `looptrack timeline commit --dir <作業ツリー> [--since <SHA>]` を切り離した子で起動し、未読と近況の促しの 1 行を足す。読めたときは区切りの時点の `head_seq` を `<状態>/.looptrack-freshness/timeline/<セッション>.mark` に残す（`handoff-pending` の行は変えない） |
| コミットの範囲 | 始点は、このセッションがその作業ツリーで最後に観測した HEAD（`<状態>/.looptrack-freshness/timeline/<セッション>.head-<作業ツリーのハッシュ>`）。観測は `post-work-complete-handoff-mark` がシェルの呼び出しのたびに完了かどうかに関わらず `git rev-parse` で進め、セッション開始でも記録する。pull・rebase・checkout で取り込んだほかの人のコミットは範囲に入らない。コミットを拾った区切りでは「最後に観測した HEAD..今の HEAD」を `--first-parent` で送り、その呼び出しのコミットの成功の行の数が取れれば範囲の件数をその数で上限する（`git pull && git commit` の混在）。観測の記録が無い作業ツリーでは成功の行の数だけ遡る（`-q` で数が取れなければ HEAD の 1 件）。範囲は始点と終点（`looptrack timeline commit --since <SHA> --until <SHA>`）で渡し、送り終えるまで範囲ごとに `<セッション>.pending-<ハッシュ>-<終点>` に残す。記録は観測を進める前に書く。子は送り終えたときと恒久の拒否（4xx）のときに自分の範囲の記録だけを消し（`--pending <パス>`）、届かない・5xx なら残す。残った範囲は次の区切りで同じ始点と終点のまま送り直すので、その後に取り込んだ分は入らない。終点が今の線に無ければ（rebase で書き換わった）何も送らない。20 件まで・件名の検査は CLI と同じ |
| ターンの終わり | `StopHandoffFreshness` が引き継ぎの判定の後に印を読み、印の番号以下の未読の行か、印の番号以下の未了解の待機と依頼があれば差し戻す。無ければ印を畳む。`stop_hook_active` の停止では重ねて求めない（印は残す） |
| 書き込みの前 | `PreToolScopeGuard` が範囲の判定の後に、1 分に 1 回まで `GET …/timeline/check` を読む。最新の通し番号が前に確かめた値と読んだ位置のどちらより大きいか、待機の ID の並びが変わったか、了解待ちの待機を前に出していれば `unread` を取りに行く。出すのは未了解の待機と、まだ受け取っていない依頼と、並びから外れた待機だけ。外れた待機は、前の確認で手元に持っていた並びにあって今の並びに無い ID で決める。取り下げは未達の一覧に載るので「解けた」と理由を出し、受け取りを記録して作業開始で重ねて出さない。期限・解除の条件・宛先の変化（イシューの着手・ブランチや端末の名乗り・窓）はサーバから区別できず、宛先の変化では待機がほかのセッションに効いたままなので「このセッションには効かなくなった」と出す。了解しただけでは待機は効き続けて並びから外れないので、了解では出ない。並びは確かめた値に置き換えるので同じ待機の知らせは 1 度だけ出る。締切に間に合わず文を出せなかったときは並びを戻し、次の確認で出す。ほかの場面（セッション開始・作業開始・作業区切り・ターンの終わり）が取り下げを文に入れたら、その ID を手元の並びから外す（書き込みの前で別の文面で重ねて出さない）。手元の記録は 1 つの部品（`updateTimelineState`）で読み書きする。位置は進めない |
| 手元の記録 | `<状態>/.looptrack-freshness/timeline/<セッション>.json` に、書き込みの前に確かめた時刻と通し番号と待機の ID の並び、出した了解待ちの待機、最後に確かめた時刻、届かない知らせの時刻を持つ。一時ファイルから置き換えて書き、間引きの判定の直後に確かめた時刻を書く（同時に動いた確認がそろって問う間を小さくする。完全な排他はしない）。7 日より古い記録はセッション開始で消す。設計の「手元に持つのは読んだ位置」は、読んだ位置を `check` の `read_seq` で受け取り、前に確かめた通し番号を手元に持つ形にした。上限で残した未読の行は書き込みの前には出さないので、そのためには取りに行かない |
| 位置を進める表 | `timelineAdvances`（場面と AI の組み合わせ）。既定はセッション開始と作業開始がすべての AI、作業区切りが Claude Code と Codex、ターンの終わりが Claude Code と Copilot（差し戻しの理由が AI に渡る AI）、書き込みの前は Claude Code の受け取りの記録だけ。配線の無い組み合わせを真にしないことは manifest と突き合わせる試験が確かめる。配線の `--no-block` か `LOOPTRACK_LOOP_NO_BLOCK=1` の Stop は進めない。Claude Code の 5 場面と Codex の作業区切りは実機で文が届くと確かめた（Codex は 2026-11-12 に 0.165.0 で）。実機で確かめたらこの表だけを直す |
| 位置を送る時点 | 文を作り終えた後に `seen` と受け取りの記録（`receipts`）を送る。締切（hook の持ち時間から 300 ms 手前）まで 200 ms を切っていれば文も出さず位置も送らない。送り始めた後は締切で打ち切り、結果に関わらず文を出す（サーバが受け取ったかは分からないので、位置だけ進んで文が消えることを避ける） |
| 届かないとき | 接続できない・時間切れなら、最後に確かめた時刻を 10 分に 1 回まで 1 行で知らせる。サーバが応答した誤りと経路の無い古いサーバ（404 `unknown_api`）には何も出さない |
| 開始の印 | core の `reportPresence` が SessionStart の在席だけに `start: true` を付ける。知らない欄を拒む古いサーバ（400 `invalid_json`）には印を外して送り直す |
| 切る手段 | `LOOPTRACK_LOOP_MESSAGES=0`。どの場面も読まず、コミットも送らず、Stop の印は畳む |

#### 名前の改め方

実装済みだった名前（`bulletin`）を `timeline` に改めました。0017 のマイグレーションはどのタグにも入っていませんが、origin/main にあったので書き換えず、0018 で表の名前を変えています。

| 対象 | もとの名前 | 改めた名前 |
| -- | -- | -- |
| 表 | `bulletins`・`bulletin_events`・`bulletin_receipts`・`bulletin_heads` | `timeline_posts`・`timeline_post_events`・`timeline_post_receipts`・`timeline_heads`。子の表の `bulletin_id` は `post_id`。`deploy/grants.sql` も合わせた |
| REST | `/api/v1/projects/{slug}/bulletins` とその下 | `…/timeline` の下。古い経路は残していない |
| MCP | `post_bulletin`・`list_bulletins`・`revise_bulletin`・`withdraw_bulletin`・`ack_bulletin`・`bulletin_status` | `timeline_post`・`timeline_list`・`timeline_revise`・`timeline_withdraw`・`timeline_ack`・`timeline_status`。`imWriteTools`・`mcptoolsets_test.go` の宣言の表・§9-5 の一覧も合わせた |
| CLI | `looptrack bulletin …` | `looptrack timeline …` |
| 応答のキー | summary の `bulletins`・着手の結果の `bulletin_holds`・投稿の応答の `bulletin` と `bulletins` | `timeline`・`timeline_holds`・`post`・`posts` |
| i18n のキー | 名前に `bulletin` を含むキー | `timeline` に改めた。日英の文面の「連絡板」は「タイムライン」にした |
| 文書 | DESIGN.md・CHANGELOG 2 本 | 「AI 間連絡板」の節を「投稿の規則と実装」としてこの節の土台に畳み、CHANGELOG の未リリースの項を書き直した |

- 表の名前は、あとで自動の出来事の表を `timeline_events` として足せるように選びました。投稿の改訂と取り下げの記録は `timeline_post_events` です。
- 0018 は表と子の表の列と索引の名前を変えます。外部キーと CHECK の制約の名前（`fk_bulletin_*`・`chk_bulletin_*`）は付け替えず、そのまま残っています。
- 古い経路と名前を残さないのは設計の判断です。`bulletin` の名前がどのリリースにも出ていないからです。リリース済みのクライアントは `bulletin` の経路を呼びません。
- 改名と機能の追加は別のコミットに分けました。改名だけのコミットは振る舞いを変えないので、既にあるテストが名前を直すだけで通ることを根拠にしています。

#### タイムラインの限界

- 読めるのは場面の hook が動いた時点だけです。利用者の発言もコミットも完了も挟まない長い作業の途中に届くのは依頼と待機だけで、出来事と近況は次の場面まで届きません。Codex と Copilot には PreToolUse の配線が無いので（`kit/loop/manifest.json` で `pre-tool-scope-guard` の `codex` と `copilot` が null）、依頼と待機も次の場面まで届きません。
- Codex は Stop のやり直しを求められません（`kit/loop/manifest.json` で `stop-handoff-freshness` の `block` が false）。読み残しは知らせるところまでです。PostToolUse で足した文が AI に届くかも AI の種類で違います。実機で確かめるまでは、Codex と Copilot の作業区切りでは読んだ位置を進めません（下の「hook の実装」の表）。同じものが次の作業開始でもう一度出ます。
- セッション ID の無い hook の呼び出しはタイムラインを読みません。位置を持てず、毎回「いま」と直近が入るからです。
- 作業区切りのコミットは切り離した子プロセスで送ります。観測の記録が無い作業ツリーで `git commit -q` をしたときは HEAD の 1 件だけを送ります。hook の外（手で打つターミナル）で取り込んだコミットは観測されず、次の区切りの成功の行の数が取れないと範囲に入ります。範囲を送り直すと件数だけの行（21 件目からの `omitted`）は重ねて載ります（コミットの出来事は SHA で重ねません）。送りかけの範囲の終点が今の線に無いと何も送らずに記録を消すので、送れないまま別のブランチへ checkout したときと、複数のコミットを rebase で書き換えたときは、その範囲のコミットはタイムラインに載りません。送り直すのは 1 回の区切りで古い順に 3 本までで、残りは次の区切りに回します。
- loop を入れていないプロジェクトにはコミットの出来事が載らず、hook での確認もありません。`next` と `set_status` の結果と summary の件数で知ります。
- サブエージェントには hook の注入が届きません。親が待機を受けたら走行中の子へ自分で伝えます。この運用は kit の rules に書きます。
- 異常終了したセッションには終了の出来事がありません。在席が 15 分途切れるまで「いま」の表示に残ります。
- 開始と終了の出来事は core の層の hook（`usage`）が送る在席に載ります。`looptrack issue init --no-usage` で入れたプロジェクトには SessionEnd の配線が無く、終了の出来事が出ません。開始の印を送らない古いクライアントのセッションには開始の出来事もありません。
- MCP の経路の操作は会話の ID が取れないと接続の ID で記録されます。そのセッションの hook は別の ID を名乗るので、自分の起こした出来事がほかのセッションの未読として出ます。
- 端末のラベル・ブランチ・コミットの件名はセッションが名乗った値です。サーバは確かめません。
- 依頼と待機をブランチか端末に宛てると、名乗った値で宛先を解決します。名乗り替えたセッションは宛先から外れます。イシューに宛てたものはそのイシューを最後に In Progress にしたセッションにだけ届きます（下の「投稿の規則の限界」）。
- 近況は任意なので、書かないセッションの「いま」は着手中のイシューとブランチまでしか分かりません。
- 読んだ位置はクライアントが送った値を最新の通し番号までしか確かめません。`advance_to` より先の値を送るとその間の未読は読んだことになります。
- セッション ID の無い読み手（手で打つ CLI など）は読んだ位置を持たず、読むたびに新しいセッションとして「いま」と直近を受け取ります。
- 7 日より長く止まっていたセッションは、窓の外の出来事を読みません。効き続けている依頼と待機は窓に関わらず届きます。
- MCP の経路で会話の ID が取れないと、接続し直すたびに別のセッションに見えます。読んだ位置が引き継がれないので、新しいセッションとして「いま」と直近を受け取ります。
- 待機は hook では止めません。AI が従わなければ書き込みは通ります。

#### 投稿の規則と実装

AI のセッションがほかのセッションへ動作や待機を指示し、受け取る側が自分の作業の前に読み飛ばしなく確かめるための規則です。書くのも読むのも AI のセッションなので人が使う画面は作りません。
連絡は 1 度届けば終わる知らせです。投稿は取り下げるか期限が来るまで効き続けます。改訂でき、相手が了解したかを出した側から確かめられます。連絡の動きは変えません。

表・ドメイン操作・REST・MCP・CLI・summary の件数・着手の知らせは実装済みで、名前は `timeline` です。もとの名前は `bulletin`（日本語は「AI 間連絡板」）で、0018 のマイグレーションで表の名前を改めました。hook での注入と確認は上の「hook の実装」にあります。
上の「タイムライン」の土台にあたる節です。hook で確かめる場所は上の「確認と投稿の場面」で置き換えたので、下の「確かめる場所」の表のうち SessionStart・UserPromptSubmit・PreToolUse・Stop・MCP のツールの結果の 5 行は採りません。

| 項目 | 決定 |
| -- | -- |
| 名前 | CLI と英語は `timeline`。日本語は「タイムライン」で、1 件を「投稿」と呼ぶ |
| 範囲 | プロジェクト単位だけ。サーバ全体に効く書き込みは持たない |
| 種類 | `info`（知らせ）・`request`（動作の依頼）・`hold`（待機） |
| 宛先 | 連絡と同じ `project`・`user`・`session`。検査も連絡と同じ。`request` と `hold` はこのほかに `issue`（そのイシューに着手中のセッション）・`branch`（そのブランチを名乗るセッション）・`machine`（その端末のラベルを名乗るセッション）・`others`（出したセッションのほかの全員）にも宛てられる。この 4 つは読む時点で解決する（下の「読む時点で解決する宛先」） |
| 本文 | 4 KiB まで。連絡と同じ文字の検査を掛け、資格情報は拒む |
| 状態 | 有効・取り下げ済み・期限切れ。期限切れは読む時点で判定し、行は書き換えない |
| 改訂 | 上書きせず版を足す。前の版の本文と書き手は残る。改訂できるのは書いた本人だけ |
| 取り下げ | 書いた本人か editor 以上。本人以外は理由が必須（占有を外す規則と同じ） |
| 待機の期限 | `hold` は期限を必ず持つ。省くと 2 時間で、上限は 7 日。延ばすときは改訂する |
| 待機の解除 | 期限のほかに「イシューが Done か Canceled になる」「占有が返るか切れる」を添えられる。どれかを満たした時点で効力を失う |
| 依頼の期限 | `request` も期限を必ず持つ。省くと 7 日で、上限も 7 日。了解はセッションごとなので、期限の無い依頼は新しいセッションのたびに未了解に戻り続けるため |
| 依頼の解除 | 添えたイシュー（`issue`）が Done か Canceled になった時点で効力を失う。待機と知らせに添えたイシューはコメントを残す先にすぎず、解除の条件にはしない |
| 了解 | `request` と `hold` は受け取ったセッションが了解を明示する。届いたことと了解したことは別に記録する |
| 保持期間 | 連絡と同じ `message_retention_days` を使う。設定は増やさない |
| イシューとのつながり | イシュー ID を添えると、そのイシューに `タイムライン:` で始まるコメントも残す。コメントはプロジェクトの全員が読めるので、利用者やセッションに宛てた本文も全員に見える |

実装は次のとおりです。規則は `internal/service/timeline.go` と `timeline_notice.go` にあり、REST・MCP・CLI はそこを呼びます。

| 項目 | 実装 |
| -- | -- |
| 表 | `timeline_posts`・`timeline_post_events`・`timeline_post_receipts`・`timeline_heads`。マイグレーション 0017。読む時点で解決する宛先の列（`to_issue_id`・`to_label`）と宛先の種類の CHECK は 0020 で足しました |
| 出来事の番号 | 書き込みの中で 1 から振る版の番号です。改訂だけでなく取り下げでも 1 つ進みます。受け取りの記録はこの番号で持つので、最新の版を受け取ったかと取り下げを知らせたかを同じ形で決められます |
| 期限 | `hold` は省くと 2 時間、`request` は省くと 7 日です（`DefaultTimelinePostRequestTTL`）。既定は service の `PostTimelinePost` で決めるので、REST・MCP・CLI のどれで出しても同じです。`info` は期限が任意で、省くと期限を持ちません。どの種類も上限は 7 日です。期限を持たずに保存された旧い `request` は、読む時点で最新の版（最後の投稿か改訂）の時刻から 7 日を期限として扱います。行は書き換えません。期限を指定せずに改訂すると、今から 7 日の期限が付きます |
| 解除の条件 | 添えられるのは `hold` だけです。`request` は添えたイシュー（`issue`）が Done か Canceled になると解除済み（`released`）になり、未達・未了解・summary の件数・一覧から外れます。判定は `timelinePostReleased` の 1 か所で、添えたイシューの状態は store の読み込みで取ります。イシューは出した時点でクローズ済みなら 422 `timeline_issue_closed` で拒みます。占有は出した時点で取られていて期限の切れていないものに限り、そうでなければ 422 `timeline_lease_not_held` です。占有は返る・切れるに加えて、別の取得で取り直されたときも返ったと見ます |
| 添えるイシュー | コメントを残すイシュー（`issue`）と解除の条件のイシュー（`release_issue`）は別の欄です。コメントは書き込みより先に書き、記録の detail に `kind: message` を付けてトークン情報の未付与に数えません。拒まれたら書き込みも残しません。コメントの本文は書き込みの本文と同じなので、利用者やセッションに宛てた本文もプロジェクトの全員に見えます |
| コメントだけが残る場合 | コメントを書いた後で書き込みの取引が失敗すると、コメントだけが残ります。連絡と同じ作りで、直していません |
| 改訂 | 書いた本人で、そのうえ editor 以上のときだけ通ります。本人以外は 403 `timeline_not_author` です。本文と期限の少なくとも 1 つを指定し、指定しないものは前の版のままです。期限は今から数え直します |
| 取り下げ | 書いた本人は役割も理由も問いません。本人以外は editor 以上で、理由（1 行・200 文字まで）が要ります。取り下げ済みの改訂と取り下げは 409 `timeline_withdrawn` です |
| 了解 | 宛先に当たるセッションが `request` か `hold` の最新の版だけを了解できます。古い版は 409 `timeline_version` です。了解すると受け取りも同じ版で付きます |
| 自分に効く | 宛先に当たるもののうち、自分のセッションが出したものだけを外します。同じ利用者の別のセッションには効きます（連絡の未読と同じ）。宛先に当たるかの判定は `timelinePostHits` の 1 か所で、読み手と到達の状況の行の両方がこれを呼びます |
| 保持期間 | 最後の出来事の時刻が `message_retention_days` の中にあるものを読みます。最後の出来事が期限を持ち、その期限がまだ来ていないものも読みます。保持期間を 7 日より短くしても有効な待機が期限の前に消えないようにするためです。期限を持たない `info` と取り下げ済みは保持期間で切ります。期限を持たずに保存された旧い `request` の期限は読む時点で決まるので、ここでは期限を持たないものとして保持期間で切ります。保持期間が 7 日より短いとその期限より先に読めなくなりますが、効き目が無くなる点は同じです。行は消しません |
| 通し番号より後の出来事 | 通し番号より後の出来事を返す操作（`TimelinePostEventsAfter`）は service にだけあり、経路には出していません。未達は受け取りの記録から決めます。保持期間はほかの読みと同じく書き込みごとに切ります |
| 到達の状況 | 受け取りか了解を持つセッションと、宛先に当たる動いているセッションを並べます。動いているセッションからは出したセッション自身を除きます。端末のラベルと在席の時刻は在席から引くので、在席を送らないセッションでは空です。宛先に当たった行には出どころ（`resolved_by`）を付けます。`record` は着手の記録で、`presence` は在席の名乗った値です。`issue` の宛先は在席を送っていない着手のセッションも着手の記録から並べます |
| summary | `GET /summary` と MCP の `project_summary` は `timeline` に `active`（自分に効く有効な書き込み）・`unacked`（そのうち未了解）・`holds`（そのうち待機）を載せます。数えられなくても summary は止めず 0 にします。CLI の `issue summary` と `project_summary` の本文は、どれかが 1 件以上あるときだけ 1 行を出します |
| 着手の知らせ | `next`（着手したか着手するイシューがあるとき）と In Progress への状態の変更の結果に、自分に効く有効な待機の ID と出した利用者を 1 行で足し、`timeline_holds` に ID を載せます。拒みません。判定は `StartTimelinePostHolds` です。行は next の `text` と状態の変更の `messages` に入るので、古い CLI でも表示されます |
| 本文の見せ方 | MCP の `timeline_list` と CLI の `list`・`show`・`ack` は本文と取り下げの理由を行ごとの引用で出し、見出しに種類と出した利用者が同じ利用者かを載せます。端末のラベルとセッションはバッククォートで囲みます。値にバッククォートが入っていると囲みを抜けるので、その値は載せずに `?` を出します（値は構造化の結果と `--json` にあります） |
| 受け取りの記録 | `POST …/timeline/receipts` は hook が使う経路です。MCP の `timeline_list` は `mark_received` を付けたときだけ返した書き込みの受け取りを記録します。CLI の `list` は記録しません |
| 古いサーバ | CLI は経路の無いサーバ（404 `unknown_api`）に当たると、対応していないと言って終了コード 1 で止まります |

#### 読む時点で解決する宛先

依頼と待機は作業の中身で宛先を選べます。宛先のセッションは書く時点では決めずに読むたびに解決するので、置いた後でその作業に入ったセッションにも届きます。

| 宛先 | 値 | 当たるセッション | 判定の出どころ |
| -- | -- | -- | -- |
| `issue` | イシュー ID（`to_issue`） | そのイシューを最後に In Progress にしたセッション。イシューが In Progress の間だけ当たる | サーバの着手の記録（`store.InProgressStarters`）。在席の一覧の「着手中のイシュー」と同じ判定で、MCP の着手は会話に結んだ値でも当たる |
| `branch` | ブランチの名前（`to_branch`） | 在席でそのブランチを名乗っているセッション | 在席の名乗った値 |
| `machine` | 端末のラベル（`to_machine`） | 在席でその端末のラベルを名乗っているセッション | 在席の名乗った値 |
| `others` | なし | 出したセッションのほかの全員（同じ利用者の別のセッションを含む）。在席を送っていない・動いていないセッションでも、読めば当たる | なし。`request` と `hold` の `project` 宛てと効く範囲は同じで、違うのは宛先の名前と使える種類（`request` と `hold` だけ）です |

- 出せるのは `request` と `hold` だけです。`info` と `update` の宛先は変えません。
- ブランチと端末のラベルの値には在席と同じ文字の検査を掛けます（`domain.PresenceText`）。イシューはそのプロジェクトにあるものだけで、クローズ済みは 422 `timeline_issue_closed` で拒みます。
- 値はその種類の欄だけに入れます。ほかの欄（`user`・`session` を含む）を重ねると 400 で拒みます。
- 読み手の判定にはそのセッションの在席の最後の値を使います。動いているかは問いません。到達の状況は動いているセッションの在席しか並べないので、両者は食い違うことがあります（下の「投稿の規則の限界」）。セッションの無い読み手は持ち主として、自分の動いているセッション全部の値で判定します。
- 誰に当たるかは読む時点まで決まらないので、読める範囲は `project` 宛てと同じ参加者全員です。
- 古いクライアントは新しい欄を送らないので、既にある宛先の振る舞いと誤りの文面は変わりません。

#### 投稿を指示として扱う範囲

本文はほかの人の AI の文脈に入ります。参加者なら誰でも他人の AI を動かせる形にはしません。

| 種類 | 出したのが同じ利用者のセッション | 出したのがほかの利用者のセッション |
| -- | -- | -- |
| `hold` | 従う | 従う |
| `request` | 指示として扱う | 自分の利用者に確かめてから動く |
| `info` | 知らせとして読む | 知らせとして読む |

待機は誰が出しても従います。止まる方向は安全側にあり、誤った待機も取り下げと期限で解けるからです。
待機の間に始めないのはコミット・push・マージ・イシューの状態の変更・共有の資源を使う検査です。読み取りと調査は続けられます。本文が範囲を絞っていればその範囲に限ります。
同じ利用者かどうかはサーバが認証した利用者で決め、注入の見出しに載せます。セッションが名乗った値では決めません。

#### 表と通し番号

追記専用の方針を保ちます。書き換えるのは通し番号を持つ 1 行だけです。

| 表 | 持つもの | 権限 |
| -- | -- | -- |
| `timeline_posts` | 書き込みの変わらない部分（種類・宛先・宛先のイシューかラベル・送り手・添えたイシュー・解除の条件） | SELECT・INSERT |
| `timeline_post_events` | 出来事（投稿・改訂・取り下げ）と通し番号・版・本文・理由・行った者 | SELECT・INSERT |
| `timeline_post_receipts` | セッションごとの受け取りと了解（書き込み・利用者・セッション・版） | SELECT・INSERT |
| `timeline_heads` | プロジェクトごとの通し番号の最新の値 | SELECT・INSERT・UPDATE |

- 通し番号はプロジェクトごとに 1 から振ります。出来事を書く取引の中で `timeline_heads` の行をロックして 1 つ進め、同じ取引で出来事の行を書きます。AUTO_INCREMENT の値は確定の順と食い違うことがあり、後から確定した小さい番号を読み手が飛ばすからです。
- 通し番号が進むのは投稿・改訂・取り下げだけです。受け取りと了解では進めません。
- いまの状態は出来事から引きます。最新の版は最後の改訂で、取り下げの出来事があれば取り下げ済みです。
- マイグレーションは 0017 以降の新しい番号で足し、MySQL と SQLite の両方に置きます。

#### 読み飛ばしを無くす仕組み

何が未達かはサーバが受け取りの記録から決めます。手元のファイルが消えても同じものがもう一度届くだけで、抜けません。

| 項目 | 決定 |
| -- | -- |
| 未達 | 自分に効く有効な書き込みのうち、最新の版の受け取りがこのセッションに無いもの。取り下げもこのセッションが前の版を受け取っていれば 1 度知らせる |
| 未了解 | 自分に効く有効な `request` と `hold` のうち、最新の版の了解がこのセッションに無いもの。確認のたびに出す |
| 受け取りの記録 | hook が本文を文脈に入れた書き込みだけに付ける。件名だけを出したものには付けない |
| 注入の上限 | 本文は 1 回に 10 件・1 件 500 文字まで。超えた分は件名と `looptrack timeline show <ID>` を出し、未達のまま残す。連絡と違って既読にしない |
| 並べる順 | 未了解の `hold`・未了解の `request`・未達の `info` の順 |
| 改訂 | 了解の済んだ書き込みも、版が上がれば未達と未了解に戻る。了解は版を指定して記録する |
| 軽い確認 | 手元に最後に見た通し番号と、自分に効く有効な待機の ID の並びを持つ。サーバは同じ 2 つを小さい応答で返し、どちらかが違うときだけ未達を取りに行く |
| 期限で解けた待機 | 通し番号は進まない。待機の ID の並びが変わるので気づき、解けたことを 1 行で知らせる |
| 確かめられなかったとき | サーバに届かなければ作業は止めず、最後に確かめた時刻を 1 行で知らせる。知らせは 10 分に 1 回まで。機能の無い古いサーバには何も出さない |

#### 確かめる場所

| 場所 | 動き | 載せる先 |
| -- | -- | -- |
| SessionStart | 自分に効く有効な書き込みを、受け取りの有無に関わらず全部出す | 既にある `session-start-messages` の処理に足す |
| UserPromptSubmit | 未達と未了解を出す | 既にある `user-prompt-messages` の処理に足す |
| 書き込みの前（PreToolUse） | 軽い確認を 1 分に 1 回まで行い、違いがあれば未達と未了解を出す。止めない | 既にある `pre-tool-scope-guard` の処理に足す |
| ターンの終わり（Stop） | 未了解の自分宛てがあればやり直しを求める | 新しい hook を 1 本足す |
| MCP のツールの結果 | 未達か未了解があれば注記の行を付ける | `setupNoticeMiddleware` と同じ仕組み |
| `next` と In Progress への変更 | 自分に効く有効な待機があれば結果に知らせを付ける。拒まない | `internal/service` の `StartTimelinePostHolds` |
| summary | 有効な件数・未了解の件数・待機の件数を載せる | `GET /summary` と MCP の `project_summary` |

- 既にある hook の処理に足す 3 つは、導入先が `looptrack issue init` をやり直さなくても動きます。設定に入っているのは `looptrack hook <名前>` で、処理は実行ファイルの側にあるからです。
- Stop の hook は名前が増えるので `init` のやり直しが要ります。やり直すまでは注入だけで動きます。
- PreToolUse で文脈に足した文が AI に届くかは AI の種類で違います。実装のときに実機で確かめ、届かない AI は「限界」に書きます。
- 在席の送信の応答には載せません。送るのは切り離した子プロセスで、応答を hook の出力へ戻す経路が無いからです。
- 切る手段は連絡と同じ `LOOPTRACK_LOOP_MESSAGES=0` です。

#### 到達の状況

待機を出した側が、相手が止まったと確かめてから作業に入るためのものです。CLI と MCP で返します。

| 項目 | 決定 |
| -- | -- |
| 行 | その書き込みの受け取りか了解を持つセッションと、宛先に当たる動いているセッション（在席から引く）。`issue` 宛ては着手の記録のセッションも並べる |
| 列 | 利用者・端末のラベル・セッション・受け取った版・了解した版・最後に在席を送った時刻・宛先の出どころ（`record` か `presence`） |
| 読める者 | その書き込みを読める者（宛先と送り手。`project` 宛ては参加者全員） |

#### 権限と経路

| 操作 | できる者 |
| -- | -- |
| 投稿 | editor 以上（連絡と同じ） |
| 改訂 | 書いた本人 |
| 取り下げ | 書いた本人、または editor 以上が理由つきで |
| 了解と受け取りの記録 | 宛先に当たる利用者のセッション（役割は問わない） |
| 読む・到達の状況を見る | 宛先と送り手 |

| 経路 | 形 |
| -- | -- |
| REST | `GET/POST /api/v1/projects/{slug}/timeline`（一覧と投稿。`?sent=1` は自分が出した有効なもの）・`GET …/timeline/pending`（未達と未了解）・`GET …/timeline/check`（軽い確認）・`POST …/timeline/receipts`（受け取りの記録）・`POST …/timeline/commits`（コミットの出来事）・`GET …/timeline/unread`・`GET …/timeline/now`・`POST …/timeline/seen`（読む側。上の「読む側の実装」）・`GET …/timeline/{id}`（1 件と出来事）・`POST …/timeline/{id}/revise`・`POST …/timeline/{id}/withdraw`・`POST …/timeline/{id}/ack`・`GET …/timeline/{id}/status`（到達の状況） |
| MCP | `timeline_post`・`timeline_list`（未達と未了解の印と取り下げの知らせを含む）・`timeline_revise`・`timeline_withdraw`・`timeline_ack`・`timeline_status`・`timeline_unread`・`timeline_now`・`timeline_seen` |
| CLI | `looptrack timeline post / list / show / revise / withdraw / ack / status / check / unread / now / seen / commit` |
| Web | 作らない |

規則は `internal/service` の 1 か所に置き、REST・MCP・CLI はそこを呼びます。古いクライアントと新しいサーバ、新しいクライアントと古いサーバのどちらでも既存の操作は変わりません。

#### 投稿の規則の限界

- Codex には PreToolUse の配線が無く、Stop のやり直しも求められません（`kit/loop/manifest.json` で PreToolUse は `codex` が null、Stop は `block` が false）。Codex のセッションは SessionStart・UserPromptSubmit・MCP のツールの結果で知ります。利用者の発言を挟まない長いターンの途中では、MCP のツールを呼ぶまで届きません。
- loop を入れていないプロジェクトには注入の hook がありません。summary の件数と MCP の注記で知ります。
- MCP の経路で会話の ID が取れないと、セッションは接続の ID になります（`internal/service` の `MCPSessionPrefix`）。接続し直すたびに別のセッションに見えるので、同じ書き込みがもう一度届きます。抜ける側には倒れません。
- サブエージェントには hook の注入が届きません。親が待機を受けたら走行中の子へ自分で伝えます。この運用は kit の rules に書きます。
- 到達の状況に並ぶ「動いているセッション」は在席が名乗った値です。在席を送らないセッションは受け取りを記録するまで並びません。
- `branch` と `machine` の宛先は在席でセッションが名乗った値で解決します。サーバは値を確かめません。ブランチを切り替えたか端末のラベルを名乗り替えたセッションは、次の在席の送信から宛先を外れます。在席を送らないセッション（loop を入れていないプロジェクトや、会話の ID が取れない MCP の接続）には当たりません。待機のように外れると困るものは、出した側が到達の状況で当たったセッションを確かめます。
- `branch` と `machine` の宛先で、読み手は在席の最後の値で当たるかを決めます。一方、到達の状況には動いているセッション（在席が 15 分以内）しか並びません。在席の送信が途切れたまま読み続けるセッションは、届いていても受け取りを記録するまで到達の状況に出ません。
- `issue` の宛先はイシューを最後に In Progress にしたセッションにだけ当たります。担当者とは別で、同じイシューで作業していても着手の操作をしていないセッションには当たりません。イシューが In Progress から外れると誰にも当たらなくなり、効力は残っていても届きません。
- 待機は hook では止めません。AI が従わなければ書き込みは通ります。止めるかどうかは運用の実測の後で決め直します。

#### 経路

| 経路 | 形（名前は実装で確かめて決める） |
| -- | -- |
| REST | `GET/POST /api/v1/projects/{slug}/memory`・`GET/PUT /api/v1/projects/{slug}/memory/{kind}/{name}`・`POST …/append`・`POST …/purge`・`POST /api/v1/projects/{slug}/messages`・`GET /api/v1/projects/{slug}/inbox`・`GET /api/v1/projects/{slug}/leases`・`GET/POST/DELETE /api/v1/projects/{slug}/leases/{name}`・`POST …/extend`・`POST …/break`・`POST /api/v1/projects/{slug}/presence`・`DELETE /api/v1/projects/{slug}/presence` |
| MCP | 記憶を読む・書く、連絡を送る、占有を見る・取る・返すツール。在席は hook だけが送る |
| CLI | `looptrack memory …`・`looptrack message …`・`looptrack lease …`。`looptrack handoff append / compact` は kit の置き場が `server` のとき記憶の API を使う |
| Web | 記憶と占有の一覧と詳細、在席の一覧だけ。連絡は自分宛てのものだけ |
| summary | 未読の連絡の件数・取られている占有・動いているほかのセッションを足す |

マイグレーションは新しい番号（0011 以降）で足し、MySQL と SQLite の両方に置きます。

#### 利用者が決めたこと（2026-10-30）

- プロジェクトの範囲の記憶は editor の全員が書き換えられます。版と書き手が残るので戻せます。
- 他人の占有は editor 以上の誰でも外せます。理由は必須です。止まった占有を待たずに外せるほうを採りました。
- viewer は連絡を送れません。送れるのは editor 以上です。
- Claude Code の auto-memory は kit の置き場として残し、server の置き場と並べて選べるようにします。
- linksee の記憶を取り込む手段は Looptrack に持たせません。linksee の DB を読むのはプロジェクト固有の分岐になるからです。各プロジェクトが Markdown に書き出してから `looptrack memory import` を使います。

#### 利用者が決めたこと（2026-11-10）

AI 間連絡板について決めたことです。

- 書くのも読むのも AI のセッションです。人が参照したり書き込んだりする画面は作りません。
- 待機は誰の AI が出しても従います。動作の依頼は同じ利用者のセッションからのものだけを指示として扱い、ほかの利用者からの依頼は自分の利用者に確かめてから動きます。
- 待機は文脈への注入と、`next` と In Progress への変更の結果の知らせで伝えます。hook では止めません。止めるかどうかは実測の後で決め直します。
- 範囲はプロジェクト単位だけです。
- 名前は CLI と英語の `bulletin` と日本語の「AI 間連絡板」です。`board` はイシューのボードの API（`GET /api/v1/projects/{slug}/board`）と重なり、英語でも AI の間の連絡だと伝わらないので採りません。

#### 利用者が決めたこと（2026-11-11）

AI 間連絡板をタイムラインに改めると決めました。2026-11-10 の決定のうち名前は改め、ほかは引き継ぎます。

- 欲しいのは掲示板よりもタイムラインに近いものです。同じプロジェクトの各セッションがいま何をしているかを時系列で持ち、各セッションはそれを読んでほかのセッションの動きを知ります。
- 名前は CLI と英語の `timeline` と日本語の「タイムライン」です。0017 のマイグレーションは書き換えず、新しい番号で表の名前を変えます。
- 確認と投稿の場面はセッション開始・作業開始・作業区切り・セッション終了の 4 つです。作業区切りは既にある完了の検知の hook に載せます。
- 自動で載せる出来事はイシューの起票・状態の変更・担当の変更・コメント、占有の取得・返却・強制解除、セッションの開始と終了、コミットです。コミットはブランチ・SHA・件名を送ります。
- 作業区切りで必須にするのは未読の確認だけです。近況の投稿は促すところまでにします。
- 「いま」の表示にはセッションごとに最新の近況だけを出します。
- 待機と動作の依頼は投稿の種類として残します。知らせ（`info`）も残します。
- 依頼と待機は書き込みの前（PreToolUse）にも確かめます。コミットも完了も利用者の発言も挟まない長い作業の途中に待機が届かないことを避けるためです。
- 出来事と近況を読む窓は 7 日です。行は消さずに残します。

#### 採らなかった案

| 案 | 採らなかった理由 |
| -- | -- |
| 記憶をイシュー（専用のイシューのコメント）に載せる | 追記のみのコメントでは最新の 1 本に畳み直せず、引き継ぎが際限なく伸びる。SessionStart の注入にも毎回全件を読む |
| 記憶を git に置いて共有する（linksee の方式） | 同時に書くと SQLite やファイルが衝突し、「同時に複数端末で書込みしない」を運用で守ることになる。git の外の利用者には届かない |
| 連絡を Claude Code の SendMessage に任せる | 同じ機械のセッションにしか届かず、ほかの AI にも無い |
| 占有を git のブランチやタグで表す | 期限が無く、取った者が落ちると誰も外せない。push の権限と占有の権限が分けられない |
| 在席に作業ツリーの絶対パスを送る | ホームディレクトリの利用者名がほかの参加者に見える。必要なのは同じ作業ツリーかどうかで、ディレクトリの名前で足りる |
| 連絡板の書き込みを連絡の表に状態の列を足して持つ | 連絡と既読の表は追記専用で、取り消しも改訂もできない。状態を足すと既にある連絡の権限と保持の扱いまで変わる |
| 名前を `board` にする | イシューのボードの API と重なり、英語でも AI の間の連絡だと伝わらない |
| 待機の間の書き込みを hook で止める | 誤った待機で作業が止まる。Codex には PreToolUse の配線が無く、止まる AI と止まらない AI に分かれる。実測の後で決め直す |
| 通し番号を在席の送信の応答に載せる | 在席を送るのは切り離した子プロセスで、応答を hook の出力へ戻せない |
| 連絡板に人が書く Web の画面を足す | 書くのも読むのも AI のセッションと決めた |
| タイムラインを読む時点で `issue_events` と `lease_events` から組み立てる | 表ごとに番号が別なので 1 本の順に並べられず、読んだ位置で未読を決められない。出来事は書く時点で 1 本の通し番号に載せる |
| 出来事にも 1 件ごとの受け取りの記録を付ける | コメントやコミットは件数が多く、セッションの数だけ行が増える。出来事と近況は読んだ位置 1 つで決め、受け取りの記録は依頼と待機にだけ使う |
| 書き込みの前（PreToolUse）に出来事と近況も出す | 編集やコマンドのたびに文脈が増える。書き込みの前に出すのは従う必要のある依頼と待機だけにし、出来事と近況は 4 つの場面で読む |
| 作業区切りで近況の投稿を必須にする | 区切りのたびに投稿が 1 回増える。コミットと完了はサーバが自動で載せるので、必須にするのは未読の確認だけにした |
| 期限を過ぎた行を定期の処理で消す | アプリ用の DB 利用者に DELETE を足すことになり、追記専用を DB の権限で担保する方針をゆるめる。量は 30 日で数 MB の見積もりなので残す |
| 0017 のマイグレーションを `timeline` の名前に書き換える | origin/main にあり、手元の DB に適用済みの開発者がいると作り直しになる |
| 未達を手元の通し番号だけで決める | 手元のファイルが消えるか巻き戻ると読み飛ばす。未達はサーバの受け取りの記録から決め、通し番号は軽い確認にだけ使う |

### 9-10. 工程の段階（証跡から読む時点で導く）

イシューごとの工程の段階は既にある記録（証跡）からサーバが読む時点で導きます。
段階を書き込む欄は持ちません。だから AI が段を「通った」にする経路はありません。
読めるのはプロジェクト別ルール `stages.view`（既定は切。§9-1）が入のプロジェクトだけです。
判定の規則は `internal/domain/stages.go` の 1 か所に置きます。材料は `internal/service/stages.go` が集めて渡します。REST・MCP・CLI・ダッシュボードはどれもこの 2 つを呼ぶだけです。

#### 工程の型と段の並び

| 工程の型 | 段の並び（左から順に通る） | 既定で当てるイシューの型 |
| -- | -- | -- |
| `bug` | 赤 `red` → 修正 `fix` → 緑 `green` → CI `ci` → マージ `merge` | bug・test |
| `feature` | 解決案 `solution` → 設計 `design` → 赤 `red` → 実装 `implement` → 緑 `green` → CI `ci` → PR `pr` → マージ `merge` | requirement・task |
| `docs` | 実装 `implement` → 検査 `check` → マージ `merge` | design |
| `irreversible` | 計画 `plan` → 実行 `execute` → 確認 `confirm` | なし（ラベルで選ぶ） |

- 工程の型はイシューの型から決め、ラベル `flow:bug`・`flow:feature`・`flow:docs`・`flow:irreversible` で上書きできます。
  ラベルが 2 つ以上あるときはラベルの並びで先のものを使います。応答の `flow_source` は型から決めたときに `type` で、ラベルから決めたときに `label` です。
- epic はラベルに関わらず段を持ちません。束ねのイシューに段を付けると子の段と二重に数えるからです。
  epic に付けた `flow:*` のラベルは黙って無視され、応答は `flow` が空・`flow_source` が `type`・`stages` が空の配列になります。ラベルの無いイシューの型が表に無いときも `flow` は空です。
- test を bug の型に置いたのは、赤先の既定の対象（`verify.red_first_types` を省いたとき）が bug と test だからです。

#### 段ごとの証跡

段ごとに下の表の条件に当たる証跡の行を探し、見つかれば通ったとします。根拠は表の名前と行の ID の組で返します。ID の空間が表ごとに別だからです。

| 段 | 通ったとみなす証跡 | 根拠の表 |
| -- | -- | -- |
| 解決案 | そのイシュー自身の kind decision の依頼に Web で回答がある（どの選択肢でもよい）。または、段が `solution` の kind approval の依頼に承認の選択肢が回答されている | `decision_request_events` |
| 設計・計画 | 段が `design`（計画は `plan`）の kind approval の依頼に、`approve_choice` と同じ番号の選択肢が Web で回答されている。数えるのはそのイシューと、そのイシューを `traces` で指す design のイシューの依頼 | `decision_request_events` |
| 赤 | `verify_red`（着手時の赤）の記録に fail か timeout の結果がある。過去に 1 件あれば通ったままにする | `issue_events` |
| 実装・修正 | そのイシューに結んだコミットがある（下の「コミットの結び方とその限界」） | `timeline_events` |
| 緑・検査・確認 | 直近の `verify`（`verify_red` は除く）が全件成功で、添付が 1 件以上ある。直近の 1 件だけを見るので、後の失敗で外れる | `issue_events` |
| CI | ルール `vcs.facts` が入のプロジェクトで、イシューに結んだ CI の事実のうち最も新しい 1 行が success である（新しい head_sha の CI が失敗すれば外れる）。`vcs.facts` が切なら `available: false` で出て、判定しない。事実の取り込みは §9-11 | `issue_vcs_events` |
| PR | ルール `vcs.facts` が入のプロジェクトで、kind `pr_open` か `pr_merged` の事実がある。切なら `available: false` | `issue_vcs_events` |
| マージ | ルール `vcs.facts` が入のプロジェクトで、kind `pr_merged` か `merge` の事実がある。切なら `available: false` | `issue_vcs_events` |
| 実行 | 証跡の源が無い。`available: false` で出る | なし |

- 判断の依頼が承認する段は migration 0022 で `decision_requests` に足した列 `stage`（空・`solution`・`design`・`plan`）に持ちます。承認に当たる選択肢の番号は同じ回に足した `approve_choice` です。
  依頼を出すときに `looptrack decision ask` の `--stage` と `--approve-choice` で付けます。kind approval では `--approve-choice` が必須で、kind decision には付けられません。
  列を足す前の行は `stage` が空・`approve_choice` が NULL になり、段の証跡には数えません。表は追記専用のままで、`deploy/grants.sql` の権限は変わりません。
- 回答は `web` と `prompt` の経路でしか受け付けないので、ほかの経路の行は数えません。期限が切れて推奨に進んだ依頼は回答の行を作らないので数えません。取り下げた依頼も数えません。
- traces で指す design のイシューから数えるのは設計・計画の承認だけです。解決案はそのイシュー自身の依頼だけを数えます。
- PR・CI・マージの事実を根拠にしたときは、根拠に事実の出どころ `source`（`gh`・`git`・`manual`）を付けます。出どころが何でも数えます。根拠の `at` は事実を読んだ時刻（`observed_at`）です。
- 根拠が MCP の自己申告の verify（経路が `mcp` か、記録の detail に `self_reported` がある）のときは、根拠に `self_reported: true` を付けます。数えるかどうかは変わりません。
- いまの段 `current` は段を順に見て最初に通っていない段で、到達した段 `reached` は通った段のうち最も後ろの段です。どちらも無ければ空です。
  `available: false` の段も通っていない段に数えるので、`current` になることがあります。

#### コミットの結び方とその限界

コミットの出来事（`timeline_events` の kind `commit`）はイシューの ID を持ちません。
そこで実装・修正の段は読む時点でコミットをイシューに結びます。結ぶのはコミットを送ったセッションがその時刻にそのイシューを In Progress にしていたものです。

- 着手の区間は `issue_events` の状態の出来事から組み立てます（`domain.InProgressSpans`）。区間は In Progress にした時刻を含み、In Progress を出た時刻を含みません。
  In Progress のまま別の出来事で In Progress にし直したとき（別のセッションが引き取ったなど）は、そこで前の区間を閉じます。
- セッションは記録したままの `session_id` か、MCP の操作を後から会話に結んだ `issue_event_sessions` の値で当てます。
- セッションに加えて利用者の一致も求めます。セッション ID はクライアントが名乗る値なので、他人の着手に自分のコミットを結ばせないためです。

この結び方には限界があります。

- 結び過ぎ: 1 本のセッションが 2 件以上を In Progress にしていると、その間のコミットは全部のイシューに結ばれます。
- セッションの無い送信: 人が手で打ったコミットは `RecordTimelineCommits` が拒むので記録されず、どのイシューにも結べません。
- MCP だけの着手: `issue_event_sessions` に結ばれるまでの間はコミットを結べません。

#### 読む経路

どの経路も読み取りだけです。読めるのはプロジェクトの参加者で、役割は問いません。参加していない利用者には 404 を返します。

| 経路 | 内容 |
| -- | -- |
| `GET /api/v1/issues/{id}/stages` | イシュー 1 件の段階です。`?project=` はほかの `/issues/{id}` の経路と同じです |
| `GET /api/v1/projects/{slug}/stages` | In Progress のイシューの段階を ID の順に並べ、`{status: "In Progress", items, count}` で返します。`?status=` に In Progress 以外を書くと 400 `invalid_argument` です |
| MCP `issue_stages` | 1 件です。構造化の結果は REST の 1 件と同じ欄で、本文には段ごとに通過・未通過・証跡の源なしと根拠を 1 行ずつ出します |
| CLI `looptrack issue stages <ID>` | MCP と同じ内容を出します。`--json` は応答をそのまま出します。経路を持たない古いサーバ（404 `unknown_api`）にはサーバの更新を案内します |
| Web | ダッシュボードの「工程の進み」の区画（下） |

1 件の応答の例です。`vcs.facts` が切のプロジェクトの例なので、CI・PR・マージの段は `available: false` です。`at` は UTC の RFC 3339 で、`self_reported` と `source` は値があるときだけ載ります。

```json
{
  "id": "ABC-0123",
  "flow": "feature",
  "flow_source": "type",
  "current": "design",
  "reached": "red",
  "stages": [
    {"key": "solution", "passed": true, "available": true,
     "evidence": [{"table": "decision_request_events", "id": 41, "at": "2026-12-02T01:00:00Z", "via": "web"}]},
    {"key": "design", "passed": false, "available": true, "evidence": []},
    {"key": "red", "passed": true, "available": true,
     "evidence": [{"table": "issue_events", "id": 9001, "at": "2026-12-02T02:30:00Z", "via": "mcp", "self_reported": true}]},
    {"key": "implement", "passed": false, "available": true, "evidence": []},
    {"key": "green", "passed": false, "available": true, "evidence": []},
    {"key": "ci", "passed": false, "available": false, "evidence": []},
    {"key": "pr", "passed": false, "available": false, "evidence": []},
    {"key": "merge", "passed": false, "available": false, "evidence": []}
  ]
}
```

#### ダッシュボードの「工程の進み」

`stages.view` が入のプロジェクトでだけ、ダッシュボードの「いまの周」の次に区画（id `stages`）を出します。
行は「いまの周」の進行中の上位と同じイシューで、優先度の高い順に 5 件（`dashboardTop`）までです。
列は ID・題名・工程の型・段で、段は工程の型ごとに自分の段だけを左から並べます。
段の状態は「通った」「いまの段」「まだ」「証跡の源なし」「いまの段（証跡の源なし）」の文で出し、色だけで分けません（`data-state` は `passed`・`current`・`pending`・`unavailable`・`current-unavailable`）。
工程の型が決まらないイシューの行には「工程の段階がないイシューです」と出します。ルールを読めないプロジェクトは切と同じに扱い、区画を出しません。
区画は REST の一覧と同じ `service.ListInProgressStages` を呼び、画面から段は変えられません。
段階の読み取りに失敗したときは区画に「工程の段階を読み取れませんでした。」の文を出し、ほかの区画はそのまま返します。

### 9-11. PR・CI・マージの事実の取り込み（手元の gh と git から）

PR・CI・マージの事実は手元の `looptrack` が gh と git で読んでサーバへ送ります。
サーバは GitHub に問い合わせず、GitHub のトークンも持ちません。受けた事実は手元の申告として出どころ（`source`）つきで記録します。
事実を送れて読めるのはプロジェクト別ルール `vcs.facts`（既定は切。§9-1）が入のプロジェクトだけです。
検査・イシューへの結び付け・ルールの判定は `internal/service/vcs_facts.go` の 1 か所に置き、REST と MCP のハンドラは結果をそのまま返します。
記録は工程の段階の CI・PR・マージの段の証跡になります（§9-10）。

#### 読む元

`looptrack vcs sync [<ID>]` が作業ツリーのブランチ・remote・既定のブランチを git で読み、次の事実を組み立てます。

| 事実 | 読む元 | 出どころ |
| -- | -- | -- |
| PR（kind `pr_open`・`pr_merged`・`pr_closed`） | `gh pr view <ブランチ> --repo <owner/name> --json number,url,state,title,headRefOid,mergeCommit,statusCheckRollup` | `gh` |
| CI（kind `ci`） | 同じ応答の `statusCheckRollup`。1 つでも失敗なら `failure`、終わっていないものがあれば `pending`、全部が通るか飛ばされたら `success` にまとめます。チェックが 1 つも無ければ送りません | `gh` |
| マージ（kind `merge`） | git の祖先の判定。ブランチの先端が既定のブランチに取り込まれていて、先端を第 2 親以降に持つマージコミットがあればその SHA です | `git` |

- remote はブランチの上流の remote で、無いか手元（`.`）なら `origin` です。既定のブランチは `refs/remotes/<remote>/HEAD` が指すもので、無ければ `main`・`master` の順に探します。
- gh で読むのは remote のホストが `github.com` か、環境変数 `GH_HOST` に書いたホスト（GitHub Enterprise）のときだけです。`GH_HOST` のホストでは `--repo` に `<ホスト>/<owner>/<name>` を渡します。既定のブランチの上では PR が無いので gh を呼びません。
- gh が PATH に無い・失敗した（未認証・PR が無い・応答を読めない）ときは、標準エラーに 1 行を出して git で分かるマージの SHA だけを送ります。gh が読めなかったことでは終了コードを 0 以外にしません。サーバへの送信が失敗したときは 0 以外で終わります。gh の出力は画面にも誤りの文面にも出しません。
- PR が開いているか閉じているときは、git の祖先の判定でマージを補いません。gh の読みと食い違うからです。
- git の判定は早送り・squash・rebase のマージを拾いません。早送りで取り込まれた先端は既定のブランチから切ったばかりのブランチと git では見分けられないからです。これらは gh か `vcs record --merge` で記録します。
- 結び付けの材料として、ブランチ名・PR の題・既定のブランチに無いコミットの件名（新しい順に 50 件まで）も送ります。材料は結び付けにだけ使い表には残しません。

GitHub 以外のホスト（GitLab など）では gh を呼ばず、git のマージの SHA だけを送ります。
PR を足す手段は `looptrack vcs record <ID> --pr <URL>` です。URL は `…/owner/name/pull/12` か GitLab の `…/group/name/-/merge_requests/12` の形を読みます。
マージの SHA は `looptrack vcs record <ID> --merge <SHA>` で足せます。`--pr` と `--merge` は片方だけを付ける決まりです。
手で足した事実の出どころは `manual` です。CI の結果を手で入れる引数はありません。

#### 取り込みの契機（hook）

hook の名前・本数・配線は増やしていません。既にある 2 つの hook が切り離した子プロセスで `looptrack vcs sync` を起こします。

| hook | 契機 |
| -- | -- |
| PostToolUse `post-work-complete-handoff-mark` | `git push`・`gh pr create`・`gh pr merge`・`gh pr checks` が成功したとき。`--dry-run`・`git push -n`・`--help`・`-h` は契機にしません |
| SessionStart `session-start-remote-sync` | 今回の fetch が成功したとき。人が GitHub の画面でマージした事実と後から終わった CI の結果を拾います。間隔の内側で fetch しなかったときと失敗・時間切れでは起こしません |

子を起こすのは次の 3 つがそろうときだけです。どれかが欠ければ子も知らせも出しません。

1. プロジェクト別ルール `vcs.facts` が入である。hook はサーバに問い合わせず、手元の写し（`hookstate` の `project-vcs/<鍵>`）を読みます。写しは CLI の `summary` が応答の `vcs_facts` から書きます。書くのは会話のセッションが分かるときだけです。サーバはルールが入のときだけ `vcs_facts: true` を返し、欄の無い応答は切と同じに扱います
2. ブランチの上にいる（detached HEAD では sync が何も読めません）
3. remote が gh で読むホストを指す。sync と同じ読み方の `cli.VCSRemoteIsGitHub` で判定します。切り離した子の誤りの文面は誰にも届かないので、送っても拒まれる形は起こしません

子の出力は捨てます。待ちの上限は子の中にあります。gh は 30 秒で、API は `LOOPTRACK_TIMEOUT`（既定 30 秒）です。子は繰り返しを持たず、hook は子の終わりを待ちません。
子の出力は AI に届かないので、gh が PATH に無いことだけは hook が 1 行で知らせます。同じ知らせは 1 セッションに 10 分に 1 回までです。gh が無くても子は起こします。git で分かるマージの SHA は送れるからです。

#### 結び付けの順

送る側がイシューを明示したとき（`vcs sync <ID>`・`vcs record <ID>`）は、その 1 件にだけ結び `link_by` を `explicit` にします。
明示が無ければ次の順に当て、最初に 1 件以上当たった規則で結びます。

| 順 | 規則 | `link_by` |
| -- | -- | -- |
| 1 | ブランチ名の中のイシューの ID | `branch` |
| 2 | そのブランチにコミットを送ったセッションが、送った時点で In Progress にしていたイシュー。判定は工程の段階の実装の段と同じ `domain.InProgressSpan.Covers` を使います（§9-10「コミットの結び方とその限界」） | `commit_session` |
| 3 | PR の題とコミットの件名の中のイシューの ID | `text` |

- ID は大小を問わず、prefix と番号の間の `-` も有っても無くても拾います。番号の桁がプロジェクトの書式と違うもの（width 4 で `ABC-00123`・`ABC-012`）と、番号のすぐ後ろに英字が続くものは拾いません。実在しない ID は数えません。
- どの規則にも当たらない事実は記録しません（応答の `unlinked` に数えます）。
- 1 件の事実が 2 件のイシューに当たれば 2 行になります。規則 2 の結び過ぎは工程の段階と同じ限界を持ちます。

#### 手元の申告としての信じ方とその限界

サーバが確かめるのは事実の形・イシューの存在・権限だけです。CI の結果は出どころが `gh` のものだけを受け、`git` と `manual` の CI は拒みます。
それでも事実は手元の申告にすぎません。

- 偽の `gh` を PATH に置けば偽の事実を送れます。サーバは gh の出力が本物かを確かめません。
- editor 以上の利用者は出どころを `gh` と書いた事実を API に直接送れます。`source` は送る側の申告です。
- 工程の段階は出どころを問わず事実を数えます。根拠には `source` を付けるので、読む人が出どころを見て判断します（§9-10）。

だから記録は「誰が・どの経路で・いつ申告したか」を残します（`actor_user_id`・`token_id`・`session_id`・`via`）。

#### 記録（`issue_vcs_events`・マイグレーション 0023）

1 行は「1 件の事実を 1 件のイシューに結んだもの」です。追記専用で、`deploy/grants.sql` はアプリ用の DB ユーザーに SELECT・INSERT だけを与えます。
SQLite でも同じ表を作ります（`migrations/sqlite/0023_issue_vcs_events.sql`）。

| 列 | 内容 |
| -- | -- |
| `kind` | `pr_open`・`pr_merged`・`pr_closed`・`ci`・`merge` |
| `host`・`repo` | remote のホスト名と `owner/name`（GitLab の入れ子のグループのような 3 段以上も通します） |
| `pr_number`・`url` | PR の番号と URL（無ければ NULL） |
| `head_sha`・`merge_sha` | CI を回した SHA とマージの SHA（無ければ空文字） |
| `ci_state`・`ci_detail` | `pending`・`success`・`failure` と、チェックの名前と結論の JSON |
| `source` | 出どころ: `gh`・`git`・`manual` |
| `link_by` | 結び付けの根拠: `branch`・`commit_session`・`text`・`explicit` |
| `observed_at` | 手元で読んだ時刻。送られなければサーバが受けた時刻で、いまの CLI は送らないので受けた時刻になります |
| `fact_key` | 正規化した事実の sha256。同じイシューに同じ事実を重ねません（`uk_issue_vcs_events_fact`） |
| `actor_user_id`・`token_id`・`session_id`・`via` | 送った利用者・トークン・AI のセッション・経路 |

- 本文の版は上げずコメントも足しません。CI の結果のたびに版が上がると、本文を直す人とぶつかるからです。
- PR（host・repo・番号）と CI（host・repo・head_sha）は状態が移り変わる系列として扱います。系列の最新の行と同じ状態なら行を足しません。`success` → `failure` → `success` の 3 回目のように直前と違えば足します。
- 1 回の送信で受ける事実は 100 件までです。1 件でも形が誤っていれば何も記録せずに拒みます。同じ事実が既にあっても誤りにはせず応答の `duplicates` に数えます。
- `ci_detail` は 16 KiB までです。CLI はチェックを 100 件・名前を 200 文字までに切り、15 KiB を超える分を後ろから落とします。detail に資格情報の形（`domain.FindSecret`）があれば、要求は拒まずに detail だけを載せません。
- URL は `http`・`https` だけを受けます。利用者名やパスワードを含む URL と、ホストが `host` と食い違う URL は拒みます。ブランチ名・題・件名は 500 文字で切り、制御文字は拒みます。

#### 経路

| 経路 | 内容 |
| -- | -- |
| `POST /api/v1/projects/{slug}/vcs/facts` | 事実を送る（`{facts: [...]}`・editor 以上）。応答は `recorded`・`duplicates`・`unlinked` と、事実ごとの結んだイシュー・`link_by`・足したか |
| `GET /api/v1/issues/{id}/vcs` | イシュー 1 件に結んだ記録の一覧（`events`）と要約（`summary` の `prs`・`ci`・`merge`）。プロジェクトの参加者なら役割は問いません。`?project=` はほかの `/issues/{id}` の経路と同じです |
| MCP `issue_vcs` | 読み取りだけです。送るツールは持ちません。本文には PR・CI・マージの要約を 1 行ずつ出します |
| CLI `looptrack vcs sync`・`record`・`show` | `show <ID>` は REST の要約を出します。`--json` は応答をそのまま出します。経路を持たない古いサーバ（404 `unknown_api`）には対応していないことを知らせます |

`vcs.facts` が切のプロジェクトでは送る経路も読む経路も 422 `vcs_off` で拒みます。
要約の CI は最後に CI を記録した head_sha の最新の行で、マージはマージの SHA を持つ `pr_merged` か `merge` の最新の行です。

### 9-12. 判断の依頼（AI が問い、人がプロンプトか Web で答え、回答が AI に届く）

AI のセッションは人の判断が要るところで依頼を出し、回答が届くまで止まれます。
人は作業中のプロンプトで AI の質問に答えるのが基本です。答えは hook が経路 `prompt` で記録します（下の「プロンプトでの回答」）。
Web の受信箱は質問の仕組みが無いときや選択肢に無い答えを返すときの代わりとして残します。
回答は hook の注入と MCP の応答で依頼を出したセッションに届きます。
依頼を出せるのはプロジェクト別ルール `decision.requests`（既定は切。§9-1）が入のプロジェクトだけです。
項目の検査は `internal/domain/decision.go` に置きます。権限・回答の経路・状態・届け先は `internal/service/decisions.go` の 1 か所です。
REST・MCP・CLI・Web のハンドラはここの関数を呼ぶだけです。

#### 項目と上限

| 項目 | 内容 |
| -- | -- |
| `issue` | 止めているイシュー（必須）。Done と Canceled のイシューには出せません（422 `decision_issue_closed`） |
| `kind` | `decision`（判断）か `approval`（承認）。省くと `decision` です |
| `question` | 問い（必須・500 バイトまで） |
| `options` | 選択肢の配列（2〜5 個・1 個 200 バイトまで・改行を含めない）。番号は 1 から数えます |
| `recommended` | 推奨の選択肢の番号（必須） |
| `rationale` | 推奨の理由（必須・4 KiB まで） |
| `on_timeout` | 答えが無いまま期限を過ぎたときの扱い（必須）。`wait` は待ち続け、`recommended` は推奨の案で進みます |
| `expires_at` | 期限（RFC 3339）。`on_timeout` が `recommended` なら必須で、いまより後でなければ拒みます。CLI は `--ttl`（いまからの長さ）でも書けます |
| `answerer` | 回答者の login。editor 以上の参加者に限り、省くと依頼者本人です。無い利用者・無効の利用者・参加者でない利用者は同じ理由（400 `decision_answerer`）で拒みます |
| `stage`・`approve_choice` | 承認する工程の段と、承認に当たる選択肢の番号（§9-10）。`approve_choice` は `approval` で必須で、`decision` には付けられません |

問い・選択肢・根拠と、回答や取り下げに添える文（4 KiB まで）に秘密らしい文字列があれば 422 `decision_secret` で拒みます。
示すのは行番号と規則の語だけで、値は出しません。添える文は出来事の行にも残るので、`comment.reject_secret` を切にしたプロジェクトでも拒みます。

#### 権限と状態

- 出せる人: editor 以上。止めているセッションと届け先は出したときの `X-Looptrack-Session` で決まります。
- 取り下げ: 依頼者本人だけ
- 回答は回答者本人だけが行えます。受け付ける経路は `prompt` と `web` の 2 つです。CLI・MCP・API の通常の経路からの回答は 403 `decision_answer_web_only` で拒みます。AI が自分の依頼に自分で答えて進むのを防ぐためです。MCP と CLI には回答の操作を持たせません。
- 役割は操作した時点で見ます。依頼の後に viewer に下げられた回答者は答えられません。
- 回答は同じ取引で、止めているイシューに先頭「判断:」（英語は `Decision:`）のコメントを足します。文面は回答者の言語です。コメントが拒まれたら出来事も残りません。
- 状態は `pending`（待ち）・`answered`（回答済み）・`withdrawn`（取り下げ）・`expired`（期限切れ）の 4 つで、出来事と読む時点の時刻から引きます。行は書き換えません。
- 出来事は依頼ごとに 1 行までです。回答と取り下げが競えば先に入った 1 行だけが残り、2 行目は 409 `decision_closed` になります。
- 期限を過ぎた依頼にも答えられます。

#### プロンプトでの回答（経路 prompt）

依頼を出した AI はまず質問のツールで利用者に尋ねます。Claude Code では `AskUserQuestion` を使います。
手順の文面は i18n のキー `server.decision.prompt_howto` です。依頼を出したときの応答に付きます（REST の `prompt_howto`・MCP の `decision_ask` の結果・CLI の `decision ask` の出力）。
kit の skill `issue` と rules の `output-discipline.md` にも同じ手順を書きます。
依頼者のセッションが器の ID（`X-Looptrack-Session-Kind: host`。§9-5「器のセッション ID」）のときは、この手順の代わりに `server.decision.prompt_howto_inbox` を返します。
hook が送るのは会話のセッション ID なので、器の ID の依頼にはプロンプトの答えを記録できません。案内はその理由と Web の受信箱から答えてもらう経路を伝えます。
判定は `service.DecisionPromptAnswerable` の 1 か所です。答えの側で器の ID を受けると同じ窓の別の会話の答えまで記録できてしまうので、通す側は広げません。
器の ID の依頼は受信箱で答えても hook に届きません。届け（`service.DeliverDecisions`）は依頼者のセッション（`requester_session`）で照合し、hook は会話のセッション ID で引くからです。
MCP の `next`・`set_status` の添え書きも会話のセッション ID で引くので届きません。案内は「次のターンには届かない」と伝え、答えは `looptrack decision show <ID>` で確かめてもらいます。
届けるように結び直す案（PostToolUse の hook が依頼の ID と会話の ID を結ぶ）は採りませんでした。器の ID だけが渡る窓は 2026-09-28 より前の版でしか観測されておらず、いまの版では `CLAUDE_CODE_SESSION_ID` も渡るからです。
通しのテストは `internal/server/decision_hostdelivery_test.go` の `TestDecisionInboxAnswerDeliveryHostSession` です。

- 問いの文は依頼の印 `判断 #<ID>`（英語は `Decision #<ID>`）とコロン（全角も可）と依頼の問いの 1 行目で始めます。書き出しは `domain.DecisionPromptHead` が作り、案内の文面にそのまま入ります。hook が印から ID を読むのは `domain.DecisionPromptMarkID` の 1 か所で、日英のどちらの語でも当たります。読むのは問いの文の先頭の印とコロンだけで、文の途中に出てくる印（「判断 #23 も記録済みです」のように別の依頼を話題にしただけのもの）では何も送らず、何も出しません。
- 先頭の印の後ろで書き出しを崩した問いは別に扱います。形は 2 つで、括弧の注記を挟んでからコロンを置いたもの（`判断 #45（ABC-0123 p.1）: …`）と ID を並べてからコロンを置いたもの（`判断 #48・#49・#50（…）: …`）です。コロンまでを求めるのは、「判断 #48 と #49 の違いは何ですか」のように先頭の印に文が続く問いを拾わないためです。読むのは `domain.DecisionPromptNearMissIDs` です。hook は印の ID ごとに送り、サーバは 400 `decision_prompt_question` で拒んで正しい書き出しを理由に入れます。hook はその理由を i18n のキー `loop.decision_prompt.misformed` で 1 行ずつ文脈に入れ、その書き出しで尋ね直すよう AI に伝えます。黙って見送ると AI は記録されたかを推し量り、利用者は同じ承認に何度も答えることになるからです。この形は古いサーバへの送り直し（下の `{option}` だけの要求）をしません。問いの形を見ない古いサーバでは崩れた問いの答えまで記録されてしまうからです。先頭の印に続けて文が始まる問い（`判断 #23 を取り下げますか`）はどちらの形にも当たらず、何も送りません。
- 回答として扱うのは、問いの文がこの形のときだけです（`domain.DecisionPromptQuestionOK`）。印を含むだけの問い（「判断 #12 を取り下げますか」）の答えは、選択肢と同じ文字列でも記録しません。判定はサーバが行い、hook は問いの文を材料として送るだけです。
- 問いには承認してほしい設計の要約か文書のパスを書きます。依頼の文面は問いと選択肢だけなので、承認する中身を利用者がその場で読めるようにするためです。
- 選択肢の label は依頼の選択肢と同じ文字列です。照合はそのままの一致を先に見ます。外れたときだけ、末尾がちょうど ` (Recommended)` なら 1 つ外して同じく完全一致で見直します（`service` の `promptChoice`）。`AskUserQuestion` の作法では推奨の選択肢の label の末尾にこの印を付けるので、AI が付けがちです。印の付いた label は利用者が選んだ選択肢そのもので、外して一致した選択肢を記録しても取り違えは起きません。案内に「付けない」と書く案は採りませんでした。質問のツールの作法と食い違う指示は守られにくく、守られなかったときに答えが黙って落ちるからです。大小・空白・全角の括弧が違う印は外しません。外すのは末尾の 1 つだけなので、印を 2 つ重ねた答えは選択肢に印が 1 つ付いたものとしか一致しません。
- core の hook `post-ask-decision-answer`（PostToolUse・matcher `AskUserQuestion`・Claude Code だけ。loop の kit の有無に関わらず `looptrack issue init` が配線する）が、印の付いた問いへの答えを `POST …/decisions/{id}/prompt-answer`（`{option, question, multi_select}`。`multi_select` は複数選択の問いのときだけ付ける）で送ります。問いの文を受けない古いサーバ（2.0.0-rc.3）が知らない欄を 400 `invalid_json` で拒んだときだけ、`{option}` で送り直します。古いサーバは問いの形も複数選択も見ないので、送り直しで判定が緩むことはありません。印の無い質問では何も送りません。
- hook が読むのは `tool_response.answers`（問いの文から選んだ label への対応）です。形は Claude Code の公開文書（hooks の PostToolUse と AskUserQuestion）と会話記録の実物で確かめてあります。複数選択の答えは label をカンマでつなぎます。選択肢の文字列に `A, B` があると一致しうるので、判断の依頼は単一の選択とし、複数選択の問いの答えは記録しません。
- サーバが記録するのは次の 6 つがそろったときだけです。トークンの要求であること・`X-Looptrack-Session` が依頼の `requester_session` と同じであること・回答者本人であること・問いの文が上の形であること・複数選択でないこと・選んだ文字列が選択肢のどれかとそのまま一致すること（末尾の ` (Recommended)` は上のとおり 1 つ外して見直す）です。問いの形より先に、答えの済んだ依頼と取り下げた依頼を 409 `decision_closed` で拒みます。形の拒否は書き出しを直して尋ね直すよう案内するので、閉じた依頼に返すと AI に答えの済んだ承認を尋ね直させてしまうからです。拒む理由は 403 `decision_prompt_token_only`・403 `decision_prompt_session`・403 `forbidden`・400 `decision_prompt_question`・400 `decision_prompt_multi`・400 `decision_prompt_option` です。
- 記録の `decision_request_events.via` は `prompt` です。止めているイシューの「判断:」のコメントには、経路を示す 1 行（`service.decision.comment.via_prompt`）が付きます。コメントとイシューの出来事の経路は要求どおり `api` で、出来事の `detail` に `decision_via: "prompt"` を残します。
- 工程の段（§9-10）は `web` と `prompt` の回答を同じに数えます。`gates.enforce` のプロジェクトでもプロンプトの承認で承認の段が通ります。
- hook は結果を 1 行で文脈に入れます。拒まれたときは利用者に Web の受信箱から答えてもらうよう AI に伝えます。問いの形で拒まれたとき（`decision_prompt_question`）だけは受信箱へ回さず、サーバが返した書き出しで尋ね直すよう伝えます。
- 答えた後の照合だけではずれた問いに利用者が答えてから拒みます。利用者は直した問いにもう一度答えることになります。そこで core の hook `pre-ask-decision-check`（PreToolUse・matcher `AskUserQuestion`・Claude Code だけ）が、利用者に見せる前に同じ問いを照合します。選ぶ問いは `post-ask-decision-answer` と同じく先頭の印と書き出しの崩れです。送り先は `POST …/decisions/{id}/prompt-check`（`{question, options, multi_select}`）です。サーバは `prompt-answer` と同じ `service.AnswerDecision` を `CheckOnly` で通し記録の手前で返します。並べる選択肢の label は 1 つずつ `promptChoice` で照合し、依頼に無い label は 400 `decision_prompt_option` で拒みます。規則を hook に写さないのは答えた後の拒否と見せる前の拒否を食い違わせないためです。
- `pre-ask-decision-check` が止める（`deny`）のは答えても記録できないとサーバが返したときだけです。対象は `decision_prompt_question`・`decision_prompt_option`・`decision_prompt_multi`・`decision_closed` で、理由には正しい書き出しが入ります。閉じた依頼を止めるのは尋ねても答えは記録されず利用者に答えの済んだ承認を尋ね直させるだけだからです。判定できないとき（サーバの設定が無い・届かない・経路の無い古いサーバの 404・別のセッションの依頼・依頼が無い・時間切れ）は止めません。答えた後の hook がこれまでどおり結果を知らせます。照合の経路は `option` の欄を受けません。経路の無い古いサーバへ回答の経路で送り直すこともしません。照合の要求が回答として記録される道を作らないためです。
- Codex と Copilot にはどちらの hook も配線しません。`AskUserQuestion` に当たる質問のツールとその答えを受け取る PostToolUse を確かめていないからです。これらの AI では利用者が Web の受信箱から答えます。
- CLI の `looptrack decision ask` は作業場所の `.claude/settings.json` と `.claude/settings.local.json` を調べます。見る場所は 2 つです。導入した作業ディレクトリと、それを含む git のルートを見ます。数えるのは PostToolUse の matcher が `AskUserQuestion` に当たるグループにある `looptrack hook post-ask-decision-answer` だけです。案内は依頼を出した 1 行目の直後に置きます。AI が出力を `grep` や `head` で絞っても書き出しが切れないようにするためです。どこにもこの hook の配線が無ければ、サーバの `prompt_howto` の代わりに i18n のキー `cli.decision.no_prompt_hook` の案内を出します。質問のツールでは尋ねず、Web の受信箱から答えてもらう案内です。サーバが受信箱の案内 `server.decision.prompt_howto_inbox` を返したときは、その文面をそのまま出します。MCP の `decision_ask` とサーバの文面は変えません。

限界: hook は AI と同じアクセストークンで送ります。だから AI がトークンで `prompt-answer` を直接叩けば、利用者が答えていない回答を経路 `prompt` で作れます。
Claude Code の PreToolUse の hook が `updatedInput` に `answers` を入れた質問も、人が答えたものと区別できません。
守れるのは別のセッションからの答え・回答者でない人の答え・選択肢に無い答えの記録までです。hook のガードと同じくうっかりを止める水準にとどまります。
AI が答えを作れないことを保証したいプロジェクトでは、回答を Web の受信箱だけで受けるかを運用で決めます。

#### 受信箱（Web）

受信箱の画面は `/p/{slug}/decisions` です。回答の `POST /p/{slug}/decisions/{id}/answer` は `AnswerDecision` を呼ぶだけで、成功すると 303 で受信箱へ戻ります。
どの依頼をどちらの表に出すかと並び順は `service.DecisionInbox` の 1 か所にあります。

- 表は 2 つです。「あなたが答える依頼」には回答のフォームが付き、「ほかの人が答える依頼」は読むだけです。
- 並べるのは出来事の無い依頼（待ちと期限切れ）です。期限切れには印が付きます。自分宛てならフォームも出ます。
- 並び順は止めているイシューの数の多い順で、同じなら待っている時間の長い順です。数えるのは止めているイシューと、それを `blocked_by` でたどって待っているクローズしていないイシューです。
- 依頼を出したセッションの状態（§9-9 の在席）は表示にだけ使い、並び順には使いません。
- 読む未回答の依頼は 500 件までです。超えた分は新しい依頼から落ちるので、画面にその旨の 1 行を出します。
- 選択肢を選ばずに添える文だけを送った回答: 選択肢に無い答えとして記録
- `decision.requests` が切のプロジェクトでも画面は出ます。切であることを示す 1 行が付き、残っている依頼には答えられます。
- 開ける人: viewer を含むプロジェクトの参加者

ダッシュボード（`/p/{slug}/dashboard`）の先頭の「あなたの作業」の区画には、受信箱の自分の表の上位 5 件が並びます。
超えた分は件数にして受信箱へ導くだけです。0 件・読み切れない・読み取りの失敗は区画の中の文で示し、ほかの区画はそのまま出します。
在席の画面とダッシュボードのセッションの区画では、返答待ちの行の状態の文が受信箱へのリンクです。

#### 全プロジェクトの受信箱（`/decisions`）

`GET {base}/decisions` は参加しているプロジェクトの受信箱を 1 つの画面にまとめます（`internal/server/decisions_web.go`・`templates/cross_decisions.html`）。
中身は `service.CrossDecisionInbox` が集めます。プロジェクトごとに `service.DecisionInbox` をそのまま呼ぶので、どの依頼を誰の表に出すかの規則はここに写しません。

| 項目 | 内容 |
| -- | -- |
| 並べるプロジェクト | ハブと同じく参加しているプロジェクトだけです。管理者も参加分だけです。読む間に閲覧できなくなったプロジェクト（404・403）は飛ばします |
| 表 | 「あなたが答える依頼」と「ほかの人が答える依頼」の 2 つで、分け方はプロジェクトの受信箱と同じです。ほかの人の表は `<details>` で畳み、件数だけを見出しに出します |
| 並び順 | プロジェクトの受信箱と同じ `decisionInboxLess` で、プロジェクトをまたいで並べ直します。同じ順位ならプロジェクトの slug の順です |
| 1 件の描き方 | プロジェクトの受信箱と同じ部分テンプレート `decision_item` です。行に「プロジェクト」を足し、その名前はプロジェクトの受信箱へのリンクにします |
| 種類の絞り込み | `?kind=approval` か `?kind=decision` です。値は `service.DecisionKindFilter` で読み、知らない値と空は絞り込みません |
| 回答 | フォームの送り先はプロジェクトの受信箱と同じ `POST /p/{slug}/decisions/{id}/answer` です。hidden の `return` が固定の値 `cross` のときだけ、303 で `/decisions` に戻ります。絞り込みの種類は hidden の `kind` で保ちます。送られた文字列を URL としては使いません |
| 拒まれた回答 | 理由を全プロジェクトの受信箱の上に出し、service の種類に合った状態で返します |
| 読み切れない依頼 | 未回答の依頼が 500 件を超えたプロジェクトは、名前を挙げた 1 行で示します |
| 参加 0 件 | 参加しているプロジェクトが無いことを示す 1 行を出します |

ハブの「あなたの作業」の区画（§7「ハブの横断の要約」）の末尾のリンクがこの画面への入口です。

#### 届け（hook と MCP）

届け先は依頼を出したセッションです。セッションの無い依頼はセッションの無い読み手に届きます。
届けるのは未届の回答と、答えが無いまま期限を過ぎた依頼です。期限切れの文は `on_timeout` が `recommended` なら推奨の案で進むこと、`wait` なら待ち続けることを添えます。
文はサーバが要求の言語で作ります（i18n のキー `server.decision.delivery.*`）。

| 経路 | 内容 |
| -- | -- |
| hook（kit/loop） | SessionStart の `session-start-messages` と UserPromptSubmit の `user-prompt-messages` が `POST …/decisions/deliver` を送り、返った `text` を連絡とタイムラインの後に注入します。記録はサーバが返す前に付けています。1 回に受け取るのは回答と期限切れのそれぞれ 20 件までで、残りは次のターンに届きます |
| MCP の添え書き | `next`・`set_status` の応答の文に、呼んだセッション宛ての未届の回答と期限切れの文を足し、`data` の `decisions` に `answers` と `expired` を載せます。hook と同じ `service.DeliverDecisions` を通るので、記録は添える前に付いています。未届が無ければ応答はこれまでと同じです |
| MCP `project_summary` | 読み取り専用のツールなので届けません。未届の回答と期限切れの件数だけを本文の 1 行（`server.mcp.summary.decisions`）と `data` の `decision_counts`（`answers`・`expired`）に出し、記録は残しません（`service.CountPendingDecisions`）。件数はそれぞれ 200 件で丸めます。どちらも 0 件なら行も欄も出ません |
| MCP `decision_status` | 依頼者のセッションが回答済みか期限切れの依頼を読むと、hook と同じ記録を残します |

- 記録は（依頼・利用者・セッション・種類）ごとに 1 行です。`service.DeliverDecisions` は未届のものを読んだ後に 1 件ずつ記録を `INSERT IGNORE` で付け、行を足せたものだけを返します。主キーの重複で取り合うので、取引の分離の水準に頼らずに、同じセッションの hook と MCP が重なっても同じものを届けるのは片方だけです（`TestDecisionDeliveryHookMCPInterleave`・`TestDeliverDecisionsInterleaved`）。
- 記録が先なので、記録の後で注入の前に hook が落ちると回答は届かないまま記録が残ります。MCP の応答が AI に渡らなかったときも同じです。hook の要求が締切で切れた後にサーバが記録を付けたときと記録の途中で誤りが起きたときも、付けた記録は残ります。どれも `decision_status` か `looptrack decision show <ID>` で読み直せます。注入の文と添え書きにはその読み直し方を 1 文で添えます（`server.decision.delivery.once`）。
- 種類は分けて持つ決まりです。期限切れを届けた後に来た回答は `deliver` の記録が無いので、もう一度届けます。
- hook は deliver を受け取れない（古いサーバ・届かない・拒まれた）ときは飛ばし、連絡とタイムラインはそのまま出します。要求がサーバに届かなかったときは記録も付かないので、次のターンに届きます。
- `decision.requests` が切のプロジェクトでは pending と deliver が空を返し、hook にも MCP の添え書きにも出ません。この間は記録も残らないので、入に戻すとまだ記録の無い回答が出ます。`decision_status` はルールを見ないので、切でも依頼者のセッションが読めば記録が残ります。
- 人のターミナルから読むだけの経路（`GET …/decisions/{id}` と CLI の `decision show`）は記録を残しません。

届いた記録は `GET …/decisions/{id}` と `decision_status` の結果の `decision.receipts` で読めます。要素は `session_id`・`kind`・`created_at` です。届いていなければ空の配列になります。
一覧と pending と deliver の要素には載りません。

#### 記録（マイグレーション 0021・0022・0026）

| 表 | 内容 |
| -- | -- |
| `decision_requests` | 依頼の変わらない部分（項目・回答者・依頼者・出した端末とセッション・経路）。0022 で `stage` と `approve_choice` を足しました |
| `decision_request_events` | 回答（`answer`）と取り下げ（`withdraw`）。依頼ごとに 1 行まで（`uk_decision_request_events_request`）。0026 で経路の CHECK に `prompt` を足しました |
| `decision_request_receipts` | 届いた記録。主キーは（`request_id`・`user_id`・`session_id`・`kind`） |

3 つとも追記専用です。`deploy/grants.sql` はアプリ用の DB ユーザーに SELECT・INSERT だけを与えます。
SQLite でも同じ表を作ります（`migrations/sqlite/0021_decision_requests.sql`・`0022_decision_request_stages.sql`）。
SQLite は CHECK を後から変えられないので、0026 は `decision_request_events` を作り直して追記専用のトリガーも張り直します（`migrations/sqlite/0026_decision_prompt_answers.sql`）。

#### 人への知らせ（Webhook・マイグレーション 0025）

回答者が送り先を設定していれば、依頼が出たときにその URL へ JSON を 1 回送ります。規則は `internal/service/notify_webhook.go` の 1 か所です。

- 送り先は利用者ごとに 1 つで、既定は無しです（`user_notify_webhooks` に行が無ければ何も送りません）。設定はアカウント設定画面だけで行い、REST・MCP・CLI には経路を持ちません。送り先は人が決めるもので、AI が変える場面が無いためです。
- 送るのは `AskDecision` が依頼を記録した後です。送信は依頼の取引の外の goroutine で行うので、送り先が遅くても落ちていても依頼は記録され、依頼を出した AI の応答も待たせません。
- 同時に送るのはプロセス全体で 8 件までです。超えた分は空きを待ってから送ります。サーバの停止（`serve` とデスクトップ版）は要求の受け付けを止めた後、送信中の知らせを同じ締切まで待ってから DB を閉じます。
- 本文の項目は `event`（`decision.requested`）・`text` と `content`（同じ文）・`project`・`issue`・`decision_id`・`kind`・`question`・`url`・`created_at` です。`question` は問いの 1 行目を 120 文字までに縮めたものです。`url` は受信箱（`/p/{slug}/decisions`）で、`LOOPTRACK_PUBLIC_URL` が設定されているときだけ付けます。要求の Host や `X-Forwarded-Host` からは作りません。作ると、依頼を出す側が回答者のチャットに任意のドメインのリンクを送れてしまうためです。設定の無いサーバ（デスクトップ版を含む）の知らせはリンクを持ちません。イシューの本文・選択肢・根拠は載せません。問いは出すときに秘密の検査を通っています。
- 文は回答者の言語です（`users.lang`。未設定なら日本語）。
- 結果は `decision_notifications` に依頼と利用者の組ごとに 1 行だけ残します（`sent` か `failed`・送り先の host・失敗の理由）。失敗の理由は HTTP の状態か誤りの種類で、URL の道筋・問い合わせと応答の本文は残しません。失敗はサーバのログにも出します。やり直しはしません。
- アカウント設定画面に最後の送信の時刻と結果を出します。

| 表 | 内容 |
| -- | -- |
| `user_notify_webhooks` | 送り先。主キーは `user_id`。アプリ用の DB ユーザーに SELECT・INSERT・UPDATE・DELETE を与えます |
| `decision_notifications` | 送った結果。追記専用（SELECT・INSERT のみ。SQLite はトリガ）で、（`request_id`・`user_id`）は一意です |

送り先への要求はサーバから外へ出るので、SSRF を次のように防ぎます（§10）。

- URL は `https://` だけを受け付け、2,048 バイトまでです。保存の時点で次のものを拒みます（400）。
  - 利用者情報（`user:pass@`）を含む URL
  - `localhost` と `*.localhost`（末尾の点の付いた `localhost.` を含む）
  - IP を直に書いた URL のうち、下の接続の判定で通らないもの
  - 最後のラベルが数の名前（`2130706433`・`127.1`・`0x7f.1`）。名前を引く側が IPv4 の古い書き方として読むことがあり、どこを指すかを保存の時点で確かめられないためです
- 名前で内側に解決されるもの（`127.0.0.1.nip.io` のような名前や、社内の DNS の名前）は保存の時点では通ります。送る時点の判定で止まり、`blocked_address` の失敗として記録に残ります。
- 送る時点では、名前を引いた後に実際に接続する IP を確かめます（`net.Dialer` の `Control`・`service.webhookAddrAllowed`）。拒む範囲を並べるのではなく、通すものだけを決めています。
  - IPv4（IPv4 を写した IPv6 を含む）は、グローバルなユニキャストで特別用途の範囲（ループバック・私設・リンクローカル・共有アドレス・文書用・ベンチマーク・6to4 の中継・マルチキャスト・予約）に入らないものだけを通します。
  - IPv6 は、グローバルなユニキャストの割り当て（`2000::/3`）のうち `2001::/23`（Teredo を含む）・`2001:db8::/32`・`2002::/16`（6to4）・`3fff::/20` に入らないものだけを通します。IPv4 互換（`::7f00:1`）・NAT64（`64:ff9b::/96`・`64:ff9b:1::/48`）・site-local（`fec0::/10`）・ULA・リンクローカルは `2000::/3` の外なので通りません。
  - 保存の後に名前の指す先が変わっても、内向きには接続しません。
- リダイレクトは追わず、環境のプロキシも使いません。プロキシを経ると実際の宛先を確かめられないためです。時間切れは接続から応答までの全体で 5 秒です。応答の本文は 64 KiB まで読んで捨てます。

#### 経路

| 経路 | 内容 |
| -- | -- |
| REST | §4 の表の `/projects/{slug}/decisions` の 7 つです。回答の経路は画面のセッション（Cookie と `X-CSRF-Token`）からしか通りません |
| MCP | `decision_ask`・`decision_list`・`decision_status`・`decision_withdraw` の 4 つです。回答のツールは持ちません |
| CLI | `looptrack decision ask`・`list`・`show`・`withdraw` です。回答のコマンドは持ちません。`show --json` は応答をそのまま出すので `receipts` も見えます |
| Web | プロジェクトの受信箱・全プロジェクトの受信箱（`/decisions`）・ダッシュボードとハブの「あなたの作業」です |

#### 限界

- 人への知らせは画面と Webhook だけです。メールとデスクトップ版の通知はありません。Webhook はやり直さないので、受け側が落ちていた間の依頼は画面で確かめます。
- プロキシを経ないと外に出られない配置では Webhook は届きません。失敗は記録に残ります。
- デスクトップ版の画面はログインが要りません。同じ PC で動く AI も Web のセッションを作れるので、回答者本人の区別は弱くなります。この限界は塞がずに利用者ガイドへ書いています。
- 届け先はセッション ID で決まります。hook と MCP で同じセッション ID が付かない AI では、MCP で出した依頼の回答が hook に届かないことがあります。

### 9-13. 工程の型ごとのゲート（`gates.enforce`）

Done への遷移で、工程の型（§9-10 の `FlowOf`）ごとに決めた段の証跡がそろっているかをサーバが確かめます。
規則は `internal/domain/gates.go` の 1 か所に置き、service の `checkRules`（状態の遷移）と `Create`（Done の起票）が呼びます。
段の判定は §9-10 の `DeriveStages` をそのまま使うので、ゲートのための新しい記録と表はありません。マイグレーションも要りません。

- 対象は Done だけです。Canceled と段を持たない型（epic）は見ません
- 欠けた段があれば 422 `gate_stages_required` で拒み、文面に段ごとの次の行動を並べます（`domain.GateNextStep`）
- 理由付きの上書き（`override_reason`）で通ります。`rule_override` の `detail.rule` には `gate_stages_required` が残ります。基準値（`looptrack issue baseline`）の上書きの回数に規則ごとに出ます
- 人の承認は判断の依頼（§9-12）の kind `approval` と段の列で記録します。承認のための新しい経路は作りません

#### 承認の前の編集を止める hook

承認の段を求める型では summary の `in_progress[]` の `own_session` の項目に `gate_pending` が付きます（`service.GatePendings`）。
kit/loop の `pre-tool-scope-guard` はこの印を変更範囲と同じ写し（hookstate）で読み、Edit・Write を `deny` で止めます。
印のある写しが 30 秒より古ければ summary を取り直してから判定し、承認の後に止め続けないようにします。
hook は早く気づくための補助で、最後の判定はサーバのゲートです。

判定の対象は変更範囲の手順 3 と同じで、作業ツリーのブランチ名に ID がある着手中のイシューです（`scopeCandidates`）。
ブランチ名で絞れず対象が 2 件以上のときは全件が承認待ちなら `deny` にし、一部だけなら `ask` にします。
どのイシューの編集かを hook は決められないので、承認を待たない別のイシューの編集を止めないためです。
bypass permissions では `ask` が問われずに通るので、この場合は止めません。ブランチ名に ID を入れれば `deny` に戻ります。
ブランチ名で絞った後は対象のどれかが承認待ちなら `deny` です。ID を 2 つ持つブランチもこれに当たります。
ブランチ名は判定を変えるので、承認待ちでない ID を名乗れば承認待ちのイシューの作業でも通ります。hook はうっかりを捕まえる補助で、名乗りは確かめません。

止めない形は Bash での書き込み・引き継ぎと状態の置き場（`changeScopeExempt`）・hook を配線しない AI（Codex・Copilot）・セッション ID の無い操作です。
利用者向けの一覧はガイドの「日々の使い方」の「工程の型ごとのゲート」にあります。

## 10. セキュリティ

- インターネットに公開され、未修正の脆弱性の情報も載りうる前提で作ります。HTTPS のみ・Cookie は `Secure; HttpOnly; SameSite=Strict; Path=/looptrack`・CSRF トークン・CSP（インラインスクリプト禁止・nonce）を使います。
- 画面は属性値・リンク・ID をすべてエスケープし、`javascript:` の URL を出しません。
- ログイン試行はアカウント・IP 単位で制限します。PAT は SHA-256 ハッシュで保存し、期限・失効・最終利用時刻を持ちます。OAuth の更新トークンもハッシュで保存し、入れ替えと再利用の検知をします（§3-2）。
- 二段階認証の必須 / 任意は管理者が切り替えます（§2-1「二段階認証の設定」）。既定（未設定・既存 DB）は必須です。任意にしても登録済みの利用者には TOTP を求めます。
  必須を外す操作には管理者の再認証（パスワード + 登録済みなら TOTP）が要り、変更は追記専用の `setting_changes` に残ります。任意 → 必須にすると、TOTP を経ていないセッションは使えなくなります。
  最初の管理者を作る Web 画面は通常モードでは持ちません（公開サーバに「最初の管理者になれる窓」を開けないためです）。
  管理者が 0 人のサーバは画面・API・MCP とも「セットアップ未完了」（503）を返し、ログインも受け付けません（§3-3）。
  例外はローカルモードの初回設定の画面です（§3-3）。127.0.0.1 固定で待ち受け、接続元が loopback の要求だけを受けます。
  Cookie に結びつけた CSRF トークンと Host・Origin の検査で守り、管理者ができたら二度と出しません。
- ローカルモード（`LOOPTRACK_LOCAL_MODE=1`・§3-3）は認証を省く代わりに、127.0.0.1 / ::1 / localhost でだけ待ち受けます。Host ヘッダ（DNS rebinding）と
  変更系の Origin / Sec-Fetch-Site（別サイトからの変更）も検査します。同じ機械のほかの利用者は防ぎません。
- アプリ用の DB 利用者に与えるのは、その DB の表だけです（`deploy/grants.sql`）。`comments` / `issue_events` には UPDATE / DELETE を与えません
  （append-only を DB の権限でも担保するため）。
- 監査: すべての変更を `issue_events` に記録します（誰が・どの経路で・どのセッションから）。
- サーバから外へ出る要求は判断の依頼の Webhook だけです（§9-12「人への知らせ」）。`https://` に限り、接続する直前の IP で内向きの宛先を拒み、リダイレクトとプロキシは使いません。送り先の URL は鍵を兼ねうるので、画面・ログ・記録には host だけを出します。
- 会話記録（§2-5・§9-8）は持ち主にしか API で見せませんが、暗号化はしません。サーバの運用者はディスク・DB・バックアップから読めます。送る前に端末がパスを書き換え、文字列の値ごとに秘密をマスクし、サーバも値ごとに読み直して検査します。

