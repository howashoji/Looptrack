<p align="center"><img src="internal/client/desktop/icon/app_256.png" alt="Looptrack" width="128" height="128"></p>

# Looptrack

*English: [README.md](README.md)*

**Looptrack は AI コーディングエージェントの外部記憶となり、ループエンジニアリングを実現するイシュー管理ツールです。**
記録するのは AI が分解した作業単位の課題です。プロジェクト本来のイシューとは別に置きます。
AI の作業計画と意思決定が見えるようになり、各作業で使ったトークンも記録して分析レポートにできます。

[![YouTube で 2 分の紹介動画を見る: 同じ AI に同じ依頼を 2 回し、Looptrack の有無で比べます](https://img.youtube.com/vi/X0oLk-fsP9Q/maxresdefault.jpg)](https://youtu.be/X0oLk-fsP9Q)

なぜこれが要るのか。理由は 4 つです。

- AI コーディングエージェントの外部記憶: バイブコーディングで AI が覚えていられるのは、コンテキストウィンドウに収まる範囲の作業内容だけ。
  それより多くは覚えておけません。
  だからセッションをまたぐと同じ作業を繰り返したり、やるべき作業を飛ばしたりすることがあります。
  記憶は AI の外に置くしかありません。Looptrack はそのための AI 専用のタスクの記憶装置として生まれました。
  どのセッションもどの AI も同じイシューを読むので、前のセッションで決めたことはちゃんと次のセッションに残ります。
- ループエンジニアリングの実現: ここでいうループエンジニアリングは、イシューを起点に「着手 → 作業 → 検証 → クローズ」を AI と人が同じ記録の上で回していくやり方のこと。
  いちばんの利点は？ 個人のバイブコーディングから一歩進んで、チーム開発も見据えた形でこれを回せることです。
  人も同じイシューをブラウザで見て判断するので、チームで 1 つのループを共有できるんですね。
- プロジェクト本来のイシューとは別に、AI が分解した作業単位を記録: 人が話し合う要望や不具合の報告は、プロジェクトがふだん使っている置き場に残します。
  Looptrack が持つのは別のもの。AI がその仕事を分解した作業単位（要件・設計・タスク・作業中に見つけた不具合・テスト）です。
  親子と traces でつなぎ、1 件ずつ着手して根拠を添えて閉じられる大きさにそろえます。
- 作業計画・意思決定・トークンの可視化: 作業計画はイシューそのもの。本文・受け入れ条件・下位のタスクがそれに当たります。
  見つけた原因・下した判断・検証の結果。どれもあとから直したり消したりできないコメントとして積み上がっていきます。
  人の判断が要るものは In Review に集まり、人はそのすべてをブラウザで読めます。
  各作業で消費したトークンも記録していて、分析レポート（PDF）として出力できます。

中身をひと言でいえば AI と人のループを回すためのイシュー管理ツールです。
複数のプロジェクトのイシューを 1 つのサーバで管理し、Claude Code・Codex・GitHub Copilot といったコーディング AI には CLI・リモート MCP・hook を通してイシューを渡します。

サーバは Go の単一バイナリです。データは MySQL か SQLite に入ります。
イシューを管理対象のリポジトリにはコミットしないので、成果物に管理番号は残りません。

## なぜ別のトラッカーなのか

プロジェクト本来のトラッカーに入っているのは人が求めることです。
Looptrack は AI にとってのもう 1 つの置き場で、本来のトラッカーとは別に持ちます。仕事を 1 件ずつ取れる単位に分けて置き、ルールを守らせる仕組みも備えています。
なぜ仕組みまで持つのか。ルールを守らせる仕組みさえあれば AI はループを自分で回せるからです。

Looptrack では AI が「起票 → 着手（`next`）→ 作業 → 検証 → クローズ → 次へ」を自分で進めます。
外れてはいけないところはサーバが受け持ちます。採番・コメントとイベントの append-only・クローズしたイシューの不変・プロジェクトごとのルールがそれです。
各段階のトークン消費も記録しておきます。

ループは 1 つではありません。速さの違う 3 つが入れ子になっています。
この整理は Andrew Ng によるものです。設計は [DESIGN.md](docs/server/DESIGN.md) にまとめました。

- ① AI の作業ループ（数分）: 1 周を回すのは AI 自身。`verify` がイシューの検証コマンドを実行して結果を残すので、閉じてよいかどうかは機械が決めます。
- ② 人の判断のループ（数十分〜数時間）: 判断が要るものは In Review に集まり、`summary` に出続けます。AI は次に進む前にそれを人に尋ねます。返答はイシューに残ります。
- ③ 外からの反応のループ（数時間〜数週）: 利用者やテスターの声は、印付きのコメントにしてイシューへ戻します。応答するまでは summary から消えません。

導入すると次の 5 つが使えます。

- core: 最小のループ
- loop: 作業の規律（入れるかどうかは選べます）
- Claude Code との連携
- トークン計測
- 複数の端末での作業の引き継ぎ

core だけでもセッションの冒頭に要約が入ります。中身はいまの周回・人の判断待ち・外からの反応の 3 つです。
イシューへの着手に使うのは `next` です。見ていたイシューを更新しないまま終えようとすると差し戻されます。トークン消費は段階ごとに貯まっていきます。

loop を入れると規律が加わります。「確認して」と頼んだときに編集を止めるのも、ツール呼び出しの書式の誤りを差し戻すのもその規律です。
作業が終わるたびに引き継ぎメモの更新を求めますし、コンテキストの大きさや放置された背景プロセスも見張ります。別のリポジトリを変えるときは先に確認を求めます。
一覧は [kit/README.ja.md](kit/README.ja.md) を見てください。

とはいえ、ガードが捕まえるのはうっかりミスだけです。
入れ子のシェルや `eval`・`sudo` などの前置は 1 段だけほどいて判定します。ところが、コマンド置換や一覧にないラッパで包んだコマンドは素通りすることがあります。
既知の限界は一覧の表と [secrets-discipline.md](kit/loop/rules/secrets-discipline.md) にまとめました。

Claude Code ならプロジェクトの `.claude/settings.json` に 2 行足すだけです。それでサーバにつながります。Codex と Copilot の設定も同じ manifest から作ります。
トークンの消費はセッション・AI・段階・イシューごとに集計し、PDF のレポートにできます（[トークンレポート](#トークンレポート)）。

端末を替えても AI の作業の文脈は途切れません。AI は持っているイシューにセッション要約を残し（`looptrack session digest`）、別の端末のセッションはそこから始めます。
プロジェクトで有効にすれば、会話記録そのものも自分の別の端末へ運べます。運んだ記録はそこで fork として開き、元の記録には書き足しません（`looptrack session transcript`）。
詳しくは利用者ガイドの[複数の利用者・端末で並行して作業する](docs/guide/ja/ai-agents.md#複数の利用者端末で並行して作業する)を見てください。

## 始め方

入口は 3 つです。使い方に合うものを 1 つ選んでください。
どれを選んでもサーバ・ブラウザ・AI 用の CLI がそろいます。

### 1. 手元の PC で使う — デスクトップ版

1 台の PC で 1 人で使うならデスクトップ版がいちばん手軽です。ターミナルも要りません。
[リリースのページ](https://github.com/howashoji/looptrack/releases) から OS に合うファイルを落とし、`SHA256SUMS` と照らし合わせてからダブルクリックします。

| OS | ファイル |
| -- | -- |
| macOS 13 以降（Apple シリコン・Intel） | `Looptrack_<版>_macos_universal.dmg` |
| Windows 10 / 11 | `Looptrack_<版>_windows_amd64_setup.exe`（インストーラ）か、入れずに使う `.zip` |
| Linux（x86_64 / aarch64） | `Looptrack_<版>_linux_x86_64.AppImage` |

起動すると既定のブラウザに初回設定の画面が開きます。ここで決めるのは管理者・二段階認証・最初のプロジェクトです。
サーバは 127.0.0.1 だけで待ち受け、データは SQLite のファイル 1 つに収まります。管理者権限はどの OS でも要りません。

タスクトレイのアイコン（macOS ではメニューバーのアイコン）からは画面を開く・MCP の接続設定をコピーする・CLI を使えるようにする・ログイン時に起動する、といった操作ができます。

初回起動の OS ごとの違いは[デスクトップ版](docs/guide/ja/desktop/README.md) にまとめました。

### 2. Linux サーバに入れる — `install.sh`

Ubuntu LTS や Debian なら 1 行で済みます。
インストーラ（POSIX sh のスクリプト）が走れば、取得 → 照合 → 展開 → `looptrack setup` →（MySQL の権限）→ 起動 → 動作確認まで一気に進みます。
systemd の unit か compose.yaml も作り、リバースプロキシの設定例も表示します。

```sh
curl -fsSL https://raw.githubusercontent.com/howashoji/looptrack/main/deploy/install.sh | sudo sh
```

インストーラが取る `looptrack_<版>_linux_<arch>_server.tar.gz` は GitHub Releases の最新のリリースのものです。`SHA256SUMS` で照合してから展開して中の `looptrack` を置きます。
サーバに `minisign` があれば、`SHA256SUMS` の署名も確かめます（`--require-signature` で必須にできます）。
ただ、スクリプト自身は HTTPS で取るだけです。自分を照合することはできません。照合の鍵と手順を持っているのがそのスクリプトだからです。
実行する前に中身を読むならこうします。

```sh
curl -fsSL -o install.sh https://raw.githubusercontent.com/howashoji/looptrack/main/deploy/install.sh
less install.sh
sudo sh install.sh                      # 版を固定するなら sudo sh install.sh --version v1.0.0
```

1 行の形でオプションを付けるなら、`sh -s --` の後ろに置きます（例: `… | sudo sh -s -- --version v1.0.0`）。
手元で `deploy/release/dist.sh build` を使って作った配布物から入れるときは、`--from` にその出力先のディレクトリを渡します。

```sh
sudo sh deploy/install.sh --from /path/to/dist
```

スクリプトが最初に聞くのは systemd と Docker compose のどちらで動かすかです。そのあとは `looptrack setup` と同じ質問が続きます。
終わると nginx と Caddy の設定例・ブラウザの URL・CLI のログイン方法・MCP の接続設定が表示されます（設定例は `/etc/looptrack/proxy-examples.txt` にも保存）。
あとはプロキシを立てて公開 URL からログインしましょう。

MySQL を使ってアプリ用の DB 利用者を [deploy/grants.sql](deploy/grants.sql) で最小権限にしたい場合も、同じ 1 回の実行で済みます。
表ごとの `GRANT` は表ができてからでないと流せません。だから setup が表を作った後で、インストーラが MySQL の管理用の資格情報を端末で尋ねます（表示も保存もしません）。
アプリ用の利用者が無ければ作り、`looptrack` に埋め込んだ権限を与えます（中身は `looptrack grants print` で見られます）。アプリ用の利用者で読めることを確かめてから起動します。
資格情報が合わなければ？ 何も起動せずに止まります。もう一度実行すれば尋ねるところから続きです。

DB がまだ無いときは setup が同じ管理用の資格情報を先に尋ね、作ってよいかを確かめてから DB も作ります（尋ねるのは 1 回だけ）。
ただし、表を作る利用者（`LOOPTRACK_SETUP_MIGRATE_DSN`）とその DB への `GRANT` は、先に用意しておいてください。無ければ従来どおり接続のところで止まります。
作らないと答えた場合は何も作らずに止まり、自分で流すための `CREATE DATABASE` の文を示します。

インストーラは Linux 専用です。macOS や Windows でサーバを動かすなら上のデスクトップ版を使ってください。

更新は `curl -fsSL https://raw.githubusercontent.com/howashoji/looptrack/main/deploy/install.sh | sudo sh -s -- --upgrade` で行います。
1.0.0-rc.1・rc.2 の `install.sh` で入れたサーバも同じ 1 行で上げられます。
アンインストールのオプションは `--uninstall` です。`--purge` を付ければ設定とデータも消えます。
オプション・取得元の決まり・確かめ方は [DEPLOY.md](docs/server/DEPLOY.md) にあります。

### 3. Docker があるところで — compose

`looptrack setup` で「チームのサーバ」を選ぶと `compose.yaml` とそれが使う `Dockerfile`・`NOTICE` が書き出されます。
ウィザードは変わりません。行き先がコンテナになるだけです。

```sh
looptrack setup            # 「チームのサーバ」を選び、MySQL か SQLite を選ぶ
docker compose up -d       # 隣に書かれた Dockerfile からイメージを作って起動する
```

イメージは `scratch` に静的リンクの実行ファイルを 1 本置いただけのものです。約 28MB でシェルも curl も入っていません。
127.0.0.1 にだけ公開します。read_only・非 root で動かして権限を落とし、メモリにも上限を付けます。

レジストリからは何も取ってきません。
イメージの元は `compose.yaml` の隣に置いた実行ファイルです。Linux ならウィザードがそこへ自分を複製します。macOS と Windows では `linux/amd64` の `looptrack` を先にそこへ置いておいてください（ウィザードも最後にそう案内します）。
詳しくは [DEPLOY.md](docs/server/DEPLOY.md) にあります。

### ウィザードそのもの

どの入口から入ってもサーバの設定は `looptrack setup` で行います。

```bash
looptrack setup
```

聞かれるのは次の 6 つです。

1. 使い方: ローカルで 1 人で使うかチームのサーバか
2. 保存先: SQLite か MySQL
3. 待ち受け
4. 最初の管理者
5. 二段階認証を必須にするか任意にするか
6. 最初のプロジェクト: slug・ID の接頭辞・表示名。`-` と答えれば作らずに進みます。あとから画面で作れます

答え終わると `.env` と最初の管理者ができあがります。チームのサーバなら `compose.yaml`・`Dockerfile`・`NOTICE` も一緒に書き出されます。
最後にブラウザの URL・CLI のログイン方法・MCP の接続設定が表示されます。

ローカルで 1 人で使うなら起動のコマンドは `looptrack serve --env-file ./.env` です。127.0.0.1 だけで待ち受けてログインは省かれます。
`--yes` での非対話の実行、中断したときや 2 回目の実行の扱いは [DEPLOY.md](docs/server/DEPLOY.md) にあります。

### 次に読むもの

利用者ガイドには[日本語](docs/guide/ja/README.md)と[英語](docs/guide/README.md)があります。
最初は [概念](docs/guide/ja/concepts.md) → [サーバ版の始め方](docs/guide/ja/server/getting-started.md)か[デスクトップ版の始め方](docs/guide/ja/desktop/getting-started.md) → [日々の使い方](docs/guide/ja/daily-use.md) の順で読むのがおすすめです。

同じガイドはリリースの版ごとに Web サイトでも読めます。
<https://howashoji.github.io/Looptrack/latest/ja/> が開くのは最新の正式版で、リリース候補でない版のうち semver で最大のものです。
正式版がまだ無いときだけ、リリース候補を含めて最大の版を開きます。
動いている版に合わせて読むときは `https://howashoji.github.io/Looptrack/<版>/ja/` を開いてください。1.0.1 なら `v1.0.1/ja/` です。`ja/` を外せば英語です。
サイトの直下と `latest/` はブラウザの言語を見て、日本語を英語より優先する設定なら日本語のページへ移ります。
言語のメニューで選んだ言語はブラウザが覚え、次からはブラウザの設定より先に使われます。版を指定したリンクの言語は変わりません。
Web 画面の利用者メニューにある「ガイド」は、サーバが動いている版のページを開きます。

### 表示の言語

CLI・ウィザード・画面・エラー・hook の文面・デスクトップ版のトレイは、どれも日本語か英語で表示されます。
言語は次の順で決まります。どれにも当たらなければ英語です。

| 順 | コマンドライン | 画面・MCP |
| -- | -- | -- |
| 1 | `LOOPTRACK_LANG`（`ja` / `en`） | URL の `?lang=ja` / `?lang=en`（その要求だけ） |
| 2 | サーバが宣言した表示の言語（hook は CLI がそのサーバから最後に受け取った言語） | `LOOPTRACK_LANG`（CLI が明示の指定として送る） |
| 3 | `LC_ALL` → `LC_MESSAGES` → `LANG` | `/account` で選ぶ「表示の言語」（設定なしにもできる） |
| 4 | 英語 | `Accept-Language` |
| 5 | — | 英語 |

`/account` で言語を選んでおけば、ヘッダを送れない MCP の接続でもその言語で返ります。
端末で `LOOPTRACK_LANG` を指定したときはそちらが優先です。

AI だけが読む文も接続ごとに同じ順で言語が決まります。MCP の `instructions`・`guide` の本文・ツールと入力項目の説明がそうです。
プロジェクトに配る rules と skill は、`looptrack issue init` が導入時の言語（hook の文面と同じ決め方で、導入する接続先について決まる）の 1 本だけを置きます。
言語を変えたら `looptrack issue init` をもう一度実行してください。

## サーバが提供するもの

| URL | 内容 |
| -- | -- |
| `https://example.com/looptrack/` | プロジェクト選択（ログイン必須） |
| `https://example.com/looptrack/p/<slug>/` | ボード / 一覧 / トレース + 詳細（起票・状態の変更・コメント・担当の変更の最小限のフォーム） |
| `https://example.com/looptrack/account` | アカウント設定（アクセストークンの発行・失効、パスワード変更） |
| `https://example.com/looptrack/admin/users` | 利用者管理（管理者） |
| `https://example.com/looptrack/admin/attachments` | 添付の上限・使用量・消去（管理者） |
| `https://example.com/looptrack/admin/transcripts` | 会話記録の上限と利用者ごとの使用量。中身は出さない（管理者） |
| `https://example.com/looptrack/api/v1/` | REST API（Bearer トークン） |
| `https://example.com/looptrack/mcp` | リモート MCP（OAuth 2.1 またはトークン） |

公開 URL も接頭辞の `/looptrack` も設定で変えられます。

サーバは Go の単一バイナリで、127.0.0.1 で待ち受けます。外からの要求は前段のリバースプロキシが接頭辞の下へ転送する形です。
動かし方はコンテナか systemd で、DB は MySQL 8.4 か SQLite です。

Web のログインには ID・パスワードと TOTP を使います。TOTP を全員に必須にするかどうかは管理者が決めます。
CLI と MCP が使うのは利用者ごとのアクセストークンです。トークンには期限と失効があり、最後に使った時刻も記録されます。

データの正本は DB です。
Markdown への定期的な書き出しはしないので、バックアップは DB のダンプで取ってください。とはいえ `looptrack export` を使えばいつでも Markdown に書き出せます。データが閉じ込められる心配はありません。
添付したファイル（テストの出力やスクリーンショット）だけは DB ではなくディスクに置くので、添付の置き場も DB の後に控えます。`looptrack export` は添付も書き出すものの `looptrack import` は添付を運びません。手順は [DEPLOY.md](docs/server/DEPLOY.md) の「添付の置き場とバックアップ」を見てください。
端末間で運ぶ会話記録もディスクの専用のディレクトリに置きます。これも DB の後に控えてください。`looptrack export` は会話記録を書き出しません。置き場は同じ DEPLOY.md の「会話記録の置き場」にあります。

### 画面の説明

プロジェクト選択の画面には権限のあるプロジェクトが 1 行の説明つきで並びます。その上には全プロジェクトの要約が出ます。あなたの作業・進行中の作業・未解決の bug・最近の動きの 4 つです。

プロジェクトを開くと、1 本のバーで同じイシューの見方を切り替えられます。見方は状態ごとの列に並べるボード・絞り込みと並べ替えができる一覧・イシュー同士のつながりをたどるトレースの 3 つです。
イシューを選べば横に詳細が開きます。本文・時系列のコメント・イベント・検証コマンドとその最後の結果まで見られます。

![ボードの画面です。状態ごとの列にイシューのカードが並びます](docs/guide/images/ja/board.png)

ブラウザの画面はあくまで閲覧が中心です。
書き込めるのは担当者の変更と、起票・状態の変更・コメントの追記の最小限のフォームだけです。このフォームはターミナルを使わない人のための入口で、CLI・MCP・API と同じサーバの操作を通るので、どこから変えても同じルールが効きます。
本文の編集は画面にはありません。それを含むほかの変更は CLI・MCP・API から行います。

## CLI

各プロジェクトでは `looptrack issue <サブコマンド>` の形で使います。
導入は `looptrack issue init` を 1 回実行するだけです（詳しくは [ADD-PROJECT.md](docs/ADD-PROJECT.md)）。
つなぐサーバとプロジェクトを決めるのは `LOOPTRACK_API_URL` と `LOOPTRACK_PROJECT` です。ふつうはプロジェクトの `.claude/settings.json` の `env` に書いておきます。

`looptrack issue login --browser` でブラウザからログインしておけば、あとはトークンが自動で更新されます。
保存先は `~/.config/looptrack/credentials.json`（権限 600）です。Windows なら `%APPDATA%\looptrack\credentials.json` です。

CLI も hook も同じ 1 つの実行ファイルに入っています。導入先にはそれ以外に何も置きません。
別の処理系も bash も要らないのはどの OS でも同じです。AI からの使い方は [AI-GUIDE.md](docs/AI-GUIDE.md) で説明しています。

Windows では 1 つだけ注意が要ります。
`looptrack issue verify` は検証コマンドを `bash -c` で実行し、`cmd.exe` や PowerShell では代わりに実行しません。Git Bash が要るのはこのためです（`winget install --id Git.Git -e` で入ります）。見つかるかどうかは `looptrack doctor` で確かめられます。

## イシュー鮮度ガード

イシューを見ながら作業したのに、一度も更新しないままセッションを終えてしまうことがあります。鮮度ガードが止めるのはこれです。
放っておくと次のセッションは古いままのイシューを信じて読み始めてしまいます。

| フック | 呼び方 | 役割 |
|---|---|---|
| `UserPromptSubmit` | `looptrack hook issue-freshness-mark` | ユーザー発話に出たイシュー ID を記録 |
| `PostToolUse`（`Bash\|Read\|Edit\|Write\|NotebookEdit`） | `looptrack hook issue-freshness-mark` | 参照したイシュー ID と、実作業（ファイル変更・`git commit`）を記録 |
| `Stop` | `looptrack hook issue-freshness-check` | 実作業があるのに未更新のイシューが残っていれば **停止を差し戻す** |

基準はシンプルで、このセッション中に一度でも更新したかどうかです。サーバの更新イベントを見て判定します。サーバにつながらないときは止めません。
抜け道（`looptrack issue-freshness ack` と `reset`）は [AI-GUIDE.md](docs/AI-GUIDE.md) で説明しています。

注意が 1 つあります。フックが受け取るのはコマンドの文字列で、書かれた語がそのまま実行されるとは限りません。
ヒアドキュメントの本文や引用符の中はデータとして扱います。実際に実行される語を取り出す共通部品は `internal/client/hook/hookcmd` にあります。

## トークンレポート

AI がイシューごとに使ったトークンは人が手で記録しなくても測れます。
仕組みはこうです。イシューへの変更操作（CLI・MCP）の直後とターン・セッションの終わりに、`looptrack` が手元にある AI の会話記録を読んでトークンの累計をサーバへ送ります。
人が打った指示文は既定では送りません。送信そのものも `LOOPTRACK_USAGE=0` で止められます。

サーバは会話の区間ごとに、その区間を閉じた操作のイシューへ帰属させます。集計の期間は自由で、単位はイシュー・ラベル・段階・AI・会話です。
レポートはプロジェクトのボードから AI に依頼できます。すると skill `token-report` が本文を書き、手元で `looptrack report pdf` を使って PDF を作って追記のみの台帳に登録します。次の「前回以降」はこの台帳が起点です。
PDF をサーバに置くことはありません。

記録の中身・帰属のさせ方・レポートの作り方と登録の仕方は、[トークンレポート](docs/guide/ja/token-report.md) に詳しく書いてあります。

## リポジトリの構成

```
looptrack/
  cmd/looptrack/       単一の実行ファイル（クライアント: issue・hook・report・desktop …
                       サーバ: serve・setup・migrate・user/member/token/project …）
  internal/
    domain/            イシュー・状態・ready・matrix・並び順・プロジェクト別ルール
    mdformat/          Markdown ⇔ モデル（往復一致）
    store/             DB の層
    service/           REST・MCP・Web が共通で通るドメイン操作（next の着手規則を含む）
    guide/             AI 向けの使い方（共通規則 + プロジェクト別ルール + 運用文書）の組み立て
    server/            HTTP（REST・MCP・OAuth・ログイン・閲覧画面・アカウント設定・利用者管理）
    auth/              パスワード（argon2id）・TOTP・トークン・暗号化
    transfer/          取り込み・書き出し・照合
    client/            CLI・hook・usage の収集・report pdf・self-update・desktop
  migrations/          SQL（配布済みのファイルは変更しない）
  deploy/              イメージ（Dockerfile・build.sh）・install.sh・grants.sql・
                       rules/（プロジェクト別ルールの例）・release/・dev/（ローカル MySQL）
  kit/                 各プロジェクトへ配る rules・skill と hook の配線
  docs/                guide・AI-GUIDE・ADD-PROJECT・projects/・templates/・server/
  NOTICE               配布物に添える第三者のライセンス文（生成物。go run ./internal/tools/notice が作る）
```

## ドキュメント

| 目的 | ファイル |
| -- | -- |
| 日々の使い方 | [利用者ガイド](docs/guide/ja/README.md)（[English](docs/guide/README.md)） |
| AI のトークン消費を測り、レポートを作る | [トークンレポート](docs/guide/ja/token-report.md) |
| **別プロジェクトからイシューを操作する**（AI はまずこれ） | [docs/AI-GUIDE.md](docs/AI-GUIDE.md) |
| **新しいプロジェクトを載せる** | [docs/ADD-PROJECT.md](docs/ADD-PROJECT.md) |
| プロジェクトの運用ルールを書く | [docs/projects/](docs/projects/) と [docs/templates/](docs/templates/) のひな形 |
| サーバの仕組みを知る | [docs/server/DESIGN.md](docs/server/DESIGN.md) |
| サーバを配置・更新・運用する | [docs/server/DEPLOY.md](docs/server/DEPLOY.md) |
| 各プロジェクトへ何を配るか・なぜ汎用か | [kit/README.ja.md](kit/README.ja.md) |
| リリース物を作る | [docs/server/RELEASE.md](docs/server/RELEASE.md) |
| コードで貢献する | [CONTRIBUTING.md](CONTRIBUTING.md) |
| 脆弱性を報告する | [SECURITY.md](SECURITY.md) |
| 変更履歴を見る | [CHANGELOG.md](CHANGELOG.md)（サーバ版と CLI）・[CHANGELOG-desktop.md](CHANGELOG-desktop.md)（デスクトップ版） |

## 配布物と署名

- 公式の macOS 版は Developer ID で署名し、Apple の公証も通してあるので、Gatekeeper の「開発元を確認できない」は出ません。
  `codesign -dvv <ファイル>` で見れば Authority は `Developer ID Application: HOWA SHOJI K.K.`。
- **Windows 版はまだ署名していません。** 初回の起動では SmartScreen の「Windows によって PC が保護されました」が出ることがあります。
  SHA-256 が `SHA256SUMS` と一致するのを確かめてから、「詳細情報」→「実行」で進めてください。
  Windows 11 のスマート アプリ コントロールが「オン」の PC では署名の無いアプリは止められ、「実行」の道もありません。会社の管理下の PC なら管理者の方針で止まることもあります。
  どちらの場合も打てる手は[サーバ版の始め方](docs/guide/ja/server/getting-started.md#署名と-os-の警告)の「署名と OS の警告」にまとめました。
  デスクトップ版を入れた人向けには、[デスクトップ版のトラブルシュート](docs/guide/ja/desktop/troubleshooting.md)にもほかの症状と並べて同じ案内があります。
- `SHA256SUMS` には minisign の署名 `SHA256SUMS.minisig` が付いています。公開鍵は
  [deploy/release/minisign.pub](deploy/release/minisign.pub)、鍵 ID は 29D707D7EBFF246B。
  `looptrack self-update` はこの署名を確かめてから置き換えます。サーバの URL が無ければ GitHub のリリースから書庫を取り、
  書庫と中の `looptrack` の両方をこの署名で確かめます。手で確かめたいなら
  `minisign -Vm SHA256SUMS -P RWRrJP/r1wfXKalGsxLnzFmmsExUd2azSJh4ccrYDJEBu8yE3N0ZlLJy` を実行してください。
- 配布物には `NOTICE` を添えています。依存モジュール・Go・同梱フォントのライセンス文をまとめたもので、
  実行ファイル・.app・dmg・AppImage・Windows の zip・コンテナイメージの `/NOTICE` がそれ。`looptrack licenses` でも表示できます。
- 自分でビルドしたものには、署名が付きません。署名の鍵を持っているのは配布元だけです。ビルドの手順は [RELEASE.md](docs/server/RELEASE.md) へ。

## 貢献

不具合の報告や要望は GitHub Issues で受け付けています。
ただ、脆弱性だけは別です。Issues には書かず、[SECURITY.md](SECURITY.md) の手順で知らせてください。
開発環境・テストの回し方・コミットと PR の作法は [CONTRIBUTING.md](CONTRIBUTING.md) にまとめてあります。

## ライセンス

ライセンスは MIT です。本文は [LICENSE](LICENSE) にあります。
Copyright (c) 2026 HOWA SHOJI K.K. で、公式の配布物を配布しているのもこの会社です。
第三者の部品はそれぞれのライセンスに従います（文面は [NOTICE](NOTICE) にまとめています）。
