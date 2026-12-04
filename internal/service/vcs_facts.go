package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

// PR・CI・マージの事実（手元の CLI と hook が gh と git で読んだもの）の取り込み。検査・イシューへの結び付け・ルール（vcs.facts）は
// このファイルの 1 か所に置き、REST と MCP のハンドラは結果をそのまま返すだけにする。記録は追記専用の表 issue_vcs_events
// （store の vcs_events.go）で、本文の版は上げずコメントも足さない（CI の結果のたびに版が上がると、本文を直す人とぶつかるため）。
//
// サーバは GitHub に問い合わせない。手元の申告として出どころ（source）つきで記録し、検査するのは形・イシューの存在・権限だけ。
// CI の結果は gh で読んだもの（source が gh）だけを受け、手入力（manual）と git の CI は拒む。
//
// 結び付けの順（最初に 1 件以上当たった規則で結ぶ。どれにも当たらない事実は記録しない）:
//  1. ブランチ名の中の ID（大小を問わず、区切りの - の有無も問わない）。link_by は branch
//  2. そのブランチにコミットを送ったセッションが、送った時点で着手中だったイシュー。着手中の判定は工程の段階の実装の段と
//     同じ domain.InProgressSpan.Covers を使う（同じ規則を 2 か所に書かない）。link_by は commit_session
//  3. PR の題とコミットの件名の中の ID。link_by は text
//
// 送る側がイシューを明示したとき（issue）は、その 1 件にだけ結び link_by は explicit にする。

// 1 回の送信で受ける事実の数と、項目の長さの上限。
const (
	MaxVCSFacts        = 100
	maxVCSSubjects     = 200
	maxVCSTextRunes    = 500
	maxVCSCIDetailSize = 16 * 1024
)

var (
	vcsKinds   = []string{store.VCSKindPROpen, store.VCSKindPRMerged, store.VCSKindPRClosed, store.VCSKindCI, store.VCSKindMerge}
	vcsSources = []string{store.VCSSourceGH, store.VCSSourceGit, store.VCSSourceManual}
	vcsCI      = []string{store.VCSCIPending, store.VCSCISuccess, store.VCSCIFailure}
	// vcsHostRe はホスト名（ポートは付けない）。大文字は小さくしてから当てる。
	vcsHostRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)
	// vcsRepoRe は owner/name（GitLab の入れ子のグループのような 3 段以上も通す）。
	vcsRepoRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+(/[A-Za-z0-9_.-]+)+$`)
)

// VCSFact は手元から送られた 1 件の事実。Branch・Title・Subjects は結び付けの材料で、表には残さない。
type VCSFact struct {
	Kind       string
	Host       string
	Repo       string
	PRNumber   int64
	URL        string
	HeadSHA    string
	MergeSHA   string
	CIState    string
	CIDetail   json.RawMessage
	Source     string
	ObservedAt time.Time
	// Branch は PR の元のブランチか、マージ・CI を読んだブランチ（結び付けの 1 と 2）
	Branch string
	// Title は PR の題（結び付けの 3）
	Title string
	// Subjects はコミットの件名（結び付けの 3）
	Subjects []string
	// Issue は送る側が明示したイシューの ID（空なら規則で結ぶ）
	Issue string
}

// VCSFactsInput は送信 1 回分。
type VCSFactsInput struct {
	Project string
	Facts   []VCSFact
}

// VCSFactOutcome は事実 1 件の結果。Issues が空なら結ぶ先が無く記録しなかった。
type VCSFactOutcome struct {
	// Issues は結んだイシューの ID（足した行と既にあった行の両方）
	Issues []string
	LinkBy string
	// EventIDs は Issues と同じ並びの行の id
	EventIDs []int64
	// Added は Issues と同じ並びで、新しく足した行か（false は同じ事実が既にあった）
	Added []bool
}

// VCSFactsResult は送信 1 回分の結果。
type VCSFactsResult struct {
	// Recorded は新しく足した行の数
	Recorded int
	// Duplicates は同じ事実が既にあって足さなかった行の数
	Duplicates int
	// Unlinked はどの規則にも当たらず記録しなかった事実の数
	Unlinked int
	Facts    []VCSFactOutcome
}

// VCSFactsEnabled はプロジェクトのルールが PR・CI・マージの事実の取り込みを許しているか（vcs.facts）。
// 読めないルールは false（SessionTranscriptsEnabled と同じ側。summary の応答が hook に入切を伝えるのに使う）。
func VCSFactsEnabled(p store.Project) bool {
	r, err := domain.ParseRules(p.Rules)
	return err == nil && r.VCSFactsEnabled()
}

// vcsProject は利用者が参加しているプロジェクトを引き、vcs.facts が入かを確かめる（送る経路と読む経路で共通）。
func (s *Service) vcsProject(ctx context.Context, a Actor, slug string) (store.User, store.Project, string, error) {
	u, p, role, err := s.memoryAccess(ctx, a, strings.TrimSpace(slug))
	if err != nil {
		return u, p, role, err
	}
	rules, err := rulesOf(p)
	if err != nil {
		return u, p, role, err
	}
	if !rules.VCSFactsEnabled() {
		return u, p, role, errm(Rejected, "vcs_off", i18n.M("service.err.vcs.off", "slug", p.Slug, "key", "vcs.facts"))
	}
	return u, p, role, nil
}

func vcsInvalid(i int, field string) *Error {
	return errm(Invalid, "invalid_argument", i18n.M("service.err.vcs.field", "n", i+1, "field", field))
}

// vcsText は結び付けの材料の文字列を確かめる（制御文字は拒み、長すぎるものは切る）。
func vcsText(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if !utf8.ValidString(v) || strings.ContainsFunc(v, messageBadRune) {
		return "", false
	}
	if utf8.RuneCountInString(v) > maxVCSTextRunes {
		v = string([]rune(v)[:maxVCSTextRunes])
		// 切った境い目の語は捨てる（DEMO-00123 を DEMO-0012 で切ると、別の ID として拾ってしまうため）
		v = strings.TrimRightFunc(v, func(r rune) bool { return r < utf8.RuneSelf && (vcsAlnum(byte(r)) || r == '-') })
	}
	return v, true
}

func vcsSHA(v string) (string, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	return v, v == "" || timelineCommitSHARe.MatchString(v)
}

// cleanVCSFact は事実 1 件の形を確かめ、正規化した値を返す（i は誤りの文面に出す 0 始まりの番号）。
func cleanVCSFact(i int, f VCSFact, now time.Time) (VCSFact, error) {
	// JSON の null は「detail 無し」と同じに扱う（Go の nil の RawMessage は omitempty が無いと null で送られる）
	if t := bytes.TrimSpace(f.CIDetail); len(t) == 0 || string(t) == "null" {
		f.CIDetail = nil
	}
	f.Kind = strings.TrimSpace(f.Kind)
	if !slices.Contains(vcsKinds, f.Kind) {
		return f, vcsInvalid(i, "kind")
	}
	f.Source = strings.TrimSpace(f.Source)
	if !slices.Contains(vcsSources, f.Source) {
		return f, vcsInvalid(i, "source")
	}
	f.Host = strings.ToLower(strings.TrimSpace(f.Host))
	if len(f.Host) > 253 || !vcsHostRe.MatchString(f.Host) {
		return f, vcsInvalid(i, "host")
	}
	f.Repo = strings.TrimSpace(f.Repo)
	if len(f.Repo) > 255 || !vcsRepoRe.MatchString(f.Repo) {
		return f, vcsInvalid(i, "repo")
	}
	if f.PRNumber < 0 {
		return f, vcsInvalid(i, "pr_number")
	}
	var ok bool
	if f.HeadSHA, ok = vcsSHA(f.HeadSHA); !ok {
		return f, vcsInvalid(i, "head_sha")
	}
	if f.MergeSHA, ok = vcsSHA(f.MergeSHA); !ok {
		return f, vcsInvalid(i, "merge_sha")
	}
	f.URL = strings.TrimSpace(f.URL)
	if f.URL != "" {
		u, err := url.Parse(f.URL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || len(f.URL) > 2048 {
			return f, vcsInvalid(i, "url")
		}
		// URL のホストと host が食い違う事実は拒む（どのホストの PR かを 1 つに決めるため）
		if !strings.EqualFold(u.Hostname(), f.Host) {
			return f, errm(Invalid, "invalid_argument", i18n.M("service.err.vcs.url_host", "n", i+1, "url_host", u.Hostname(), "host", f.Host))
		}
	}
	switch f.Kind {
	case store.VCSKindCI:
		// CI の結果は gh で読んだものだけを受ける（手入力と git の CI は拒む）
		if f.Source != store.VCSSourceGH {
			return f, errm(Invalid, "invalid_argument", i18n.M("service.err.vcs.ci_source", "n", i+1, "source", f.Source))
		}
		if !slices.Contains(vcsCI, f.CIState) {
			return f, vcsInvalid(i, "ci_state")
		}
		if f.HeadSHA == "" {
			return f, vcsInvalid(i, "head_sha")
		}
	case store.VCSKindMerge:
		if f.CIState != "" || f.CIDetail != nil {
			return f, vcsInvalid(i, "ci_state")
		}
		if f.MergeSHA == "" {
			return f, vcsInvalid(i, "merge_sha")
		}
	default: // PR の事実
		if f.CIState != "" || f.CIDetail != nil {
			return f, vcsInvalid(i, "ci_state")
		}
		if f.PRNumber == 0 {
			return f, vcsInvalid(i, "pr_number")
		}
	}
	if f.CIDetail != nil {
		if len(f.CIDetail) > maxVCSCIDetailSize || !json.Valid(f.CIDetail) {
			return f, vcsInvalid(i, "ci_detail")
		}
		var buf bytes.Buffer
		if json.Compact(&buf, f.CIDetail) != nil {
			return f, vcsInvalid(i, "ci_detail")
		}
		f.CIDetail = buf.Bytes()
		// チェックの名前と結論に資格情報が混ざっていたら detail を載せない（要求そのものは拒まない。コミットの件名と同じ扱い）
		if _, found := domain.FindSecret(string(f.CIDetail)); found {
			f.CIDetail = nil
		}
	}
	if f.ObservedAt.IsZero() {
		f.ObservedAt = now
	}
	f.ObservedAt = f.ObservedAt.UTC()
	if f.Branch, ok = vcsText(f.Branch); !ok {
		return f, vcsInvalid(i, "branch")
	}
	if f.Title, ok = vcsText(f.Title); !ok {
		return f, vcsInvalid(i, "title")
	}
	if len(f.Subjects) > maxVCSSubjects {
		f.Subjects = f.Subjects[:maxVCSSubjects]
	}
	for j, sub := range f.Subjects {
		if f.Subjects[j], ok = vcsText(sub); !ok {
			return f, vcsInvalid(i, "subjects")
		}
	}
	f.Issue = strings.TrimSpace(f.Issue)
	return f, nil
}

// vcsSeries は状態が移り変わる事実の系列の鍵（PR は host・repo・番号、CI は host・repo・head_sha）。マージは系列を持たず空。
func vcsSeries(kind, host, repo string, pr int64, headSHA string) string {
	switch kind {
	case store.VCSKindPROpen, store.VCSKindPRMerged, store.VCSKindPRClosed:
		return "pr\x1f" + host + "\x1f" + strings.ToLower(repo) + "\x1f" + strconv.FormatInt(pr, 10)
	case store.VCSKindCI:
		return "ci\x1f" + host + "\x1f" + strings.ToLower(repo) + "\x1f" + headSHA
	}
	return ""
}

// vcsState は系列の中の状態（PR は種類とマージの SHA、CI は結果）。PR にマージの SHA を含めるのは、SHA の無い pr_merged の後に
// SHA つきの pr_merged が届いたとき、それを同じ状態として捨てるとマージの SHA が記録に残らないため。
func vcsState(kind, ciState, mergeSHA string) string {
	if kind == store.VCSKindCI {
		return ciState
	}
	return kind + "\x1f" + mergeSHA
}

// vcsFactKey は同じ事実を重ねないための鍵。出どころ・結び付けの根拠・読んだ時刻・CI の detail は含めない。
// 系列のある事実（PR と CI）は、同じイシューの同じ系列の直前の行の id（無ければ 0）も含める。直前と同じ状態なら行を足さない
// （呼ぶ側が判定する）ので、success → failure → success や開く → 閉じる → 開くの 3 回目も、直前と違う状態として 1 行になる。
func vcsFactKey(f VCSFact, prevID int64) string {
	parts := []string{f.Kind, f.Host, strings.ToLower(f.Repo), strconv.FormatInt(f.PRNumber, 10), f.HeadSHA, f.MergeSHA, f.CIState}
	if vcsSeries(f.Kind, f.Host, f.Repo, f.PRNumber, f.HeadSHA) != "" {
		parts = append(parts, strconv.FormatInt(prevID, 10))
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x1f")))
	return hex.EncodeToString(sum[:])
}

// vcsLatestInSeries はイシューに結んだ行のうち、系列 series の最新の行（読んだ時刻が新しいもの。同じなら足した順で後のもの）。
func vcsLatestInSeries(events []store.VCSEvent, series string) *store.VCSEvent {
	var out *store.VCSEvent
	for i := range events {
		e := &events[i]
		if vcsSeries(e.Kind, e.Host, e.Repo, e.PRNumber, e.HeadSHA) == series && (out == nil || vcsLater(*e, *out)) {
			out = e
		}
	}
	return out
}

// vcsIDPattern はプロジェクトの ID の候補を文字列の中から拾う正規表現（大小を問わず、prefix と番号の間の - は有っても無くてもよい）。
// 前に英数字がつながっているもの（XDEMO-0001）はここで外し、後ろのつながりと番号の書式は vcsIDsIn が確かめる
// （Go の正規表現は先読みを持たないので、後ろの 1 文字を式で消費すると続けて書いた次の ID の前の区切りを食ってしまう）。
func vcsIDPattern(p store.Project) *regexp.Regexp {
	return regexp.MustCompile(fmt.Sprintf(`(?i)(?:^|[^A-Za-z0-9])%s-?([0-9]+)`, regexp.QuoteMeta(p.Prefix)))
}

func vcsAlnum(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// vcsIDsIn は文字列の中の ID を、プロジェクトの書式にそろえて出てきた順に返す（重ねない）。番号のすぐ後ろに英字が続くもの
// （DEMO-0001abc）と、番号の書き方がプロジェクトの書式と違うもの（width 4 で DEMO-00012・DEMO-001）は拾わない。
func vcsIDsIn(re *regexp.Regexp, p store.Project, texts ...string) []string {
	var out []string
	for _, t := range texts {
		for _, m := range re.FindAllStringSubmatchIndex(t, -1) {
			digits := t[m[2]:m[3]]
			if m[3] < len(t) && vcsAlnum(t[m[3]]) {
				continue
			}
			n, err := strconv.Atoi(digits)
			if err != nil {
				continue
			}
			id := domain.FormatID(p.Prefix, p.Width, n)
			if !strings.HasSuffix(id, "-"+digits) {
				continue
			}
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}

// vcsLinker は 1 回の送信の中で結び付けの材料を使い回す（ブランチごとのコミットと、プロジェクトの着手の区間）。
type vcsLinker struct {
	s        *Service
	p        store.Project
	re       *regexp.Regexp
	spans    []domain.InProgressSpan
	spansOK  bool
	branches map[string][]int64
	rows     map[string]int64 // ID → 行の id（無いイシューは 0）
}

// existing は ID のうちプロジェクトに実在するものを、行の id と組にして返す。
func (l *vcsLinker) existing(ctx context.Context, ids []string) ([]string, []int64, error) {
	var outIDs []string
	var outRows []int64
	for _, id := range ids {
		key := strings.ToUpper(id)
		row, seen := l.rows[key]
		if !seen {
			r, err := l.s.Locate(ctx, id, l.p.ID)
			switch {
			case err == nil:
				row = r.ID
				key = strings.ToUpper(r.DisplayID)
			case errKindOf(err) == NotFound:
				row = 0
			default:
				return nil, nil, err
			}
			l.rows[strings.ToUpper(id)] = row
		}
		if row != 0 && !slices.Contains(outRows, row) {
			outIDs, outRows = append(outIDs, key), append(outRows, row)
		}
	}
	return outIDs, outRows, nil
}

// branchIssues は、ブランチにコミットを送ったセッションが送った時点で着手中だったイシューの行の id を返す。
func (l *vcsLinker) branchIssues(ctx context.Context, branch string) ([]int64, error) {
	if got, ok := l.branches[branch]; ok {
		return got, nil
	}
	commits, err := store.BranchCommits(ctx, l.s.DB, l.p.ID, branch)
	if err != nil {
		return nil, err
	}
	var out []int64
	if len(commits) > 0 {
		if !l.spansOK {
			if l.spans, err = store.InProgressSpans(ctx, l.s.DB, l.p.ID, nil); err != nil {
				return nil, err
			}
			l.spansOK = true
		}
		for _, c := range commits {
			for _, sp := range l.spans {
				if sp.Covers(c.UserID, c.Session, c.At) && !slices.Contains(out, sp.IssueID) {
					out = append(out, sp.IssueID)
				}
			}
		}
	}
	l.branches[branch] = out
	return out, nil
}

// link は事実 1 件を結ぶイシュー（ID と行の id）と根拠を返す。どれにも当たらなければ空。
func (l *vcsLinker) link(ctx context.Context, f VCSFact) ([]string, []int64, string, error) {
	if f.Issue != "" {
		row, err := l.s.Locate(ctx, f.Issue, l.p.ID)
		if err != nil {
			return nil, nil, "", err
		}
		return []string{row.DisplayID}, []int64{row.ID}, store.VCSLinkExplicit, nil
	}
	if f.Branch != "" {
		ids, rows, err := l.existing(ctx, vcsIDsIn(l.re, l.p, f.Branch))
		if err != nil || len(rows) > 0 {
			return ids, rows, store.VCSLinkBranch, err
		}
		issueRows, err := l.branchIssues(ctx, f.Branch)
		if err != nil {
			return nil, nil, "", err
		}
		if len(issueRows) > 0 {
			ids := make([]string, 0, len(issueRows))
			for _, r := range issueRows {
				var display string
				if err := l.s.DB.QueryRowContext(ctx, "SELECT display_id FROM issues WHERE id = ?", r).Scan(&display); err != nil {
					return nil, nil, "", err
				}
				ids = append(ids, display)
			}
			return ids, issueRows, store.VCSLinkCommitSession, nil
		}
	}
	ids, rows, err := l.existing(ctx, vcsIDsIn(l.re, l.p, append([]string{f.Title}, f.Subjects...)...))
	if err != nil || len(rows) == 0 {
		return nil, nil, "", err
	}
	return ids, rows, store.VCSLinkText, nil
}

// errKindOf は service の誤りの種類（service の誤りでなければ 0）。
func errKindOf(err error) Kind {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return 0
}

// RecordVCSFacts は手元から送られた事実を検査してイシューに結び、記録する（editor 以上。コミットの送信と同じ）。
// 1 件でも形が誤っていれば何も記録せずに拒む。同じ事実が既にあれば行を足さず、誤りにもしない。
func (s *Service) RecordVCSFacts(ctx context.Context, a Actor, in VCSFactsInput) (*VCSFactsResult, error) {
	if len(in.Facts) == 0 {
		return nil, errm(Invalid, "invalid_argument", i18n.M("service.err.vcs.empty"))
	}
	if len(in.Facts) > MaxVCSFacts {
		return nil, errm(Invalid, "invalid_argument", i18n.M("service.err.vcs.too_many", "max", MaxVCSFacts))
	}
	if a.SessionID != "" {
		if err := checkMessageText("session", a.SessionID); err != nil {
			return nil, err
		}
	}
	u, p, role, err := s.vcsProject(ctx, a, in.Project)
	if err != nil {
		return nil, err
	}
	if !canSendMessage(role) {
		return nil, errm(Forbidden, "forbidden", i18n.M("service.err.vcs.forbidden", "slug", p.Slug))
	}
	now := s.Now()
	facts := make([]VCSFact, len(in.Facts))
	for i, f := range in.Facts {
		if facts[i], err = cleanVCSFact(i, f, now); err != nil {
			return nil, err
		}
	}
	l := &vcsLinker{s: s, p: p, re: vcsIDPattern(p), branches: map[string][]int64{}, rows: map[string]int64{}}
	type linked struct {
		ids    []string
		rows   []int64
		linkBy string
	}
	links := make([]linked, len(facts))
	for i, f := range facts {
		ids, rows, by, err := l.link(ctx, f)
		if err != nil {
			return nil, err
		}
		links[i] = linked{ids: ids, rows: rows, linkBy: by}
	}
	res := &VCSFactsResult{Facts: make([]VCSFactOutcome, len(facts))}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if err := checkProjectActive(ctx, tx, p); err != nil {
			return err
		}
		res.Recorded, res.Duplicates, res.Unlinked = 0, 0, 0
		for i, f := range facts {
			out := VCSFactOutcome{LinkBy: links[i].linkBy}
			if len(links[i].rows) == 0 {
				res.Unlinked++
				out.LinkBy = ""
				res.Facts[i] = out
				continue
			}
			series := vcsSeries(f.Kind, f.Host, f.Repo, f.PRNumber, f.HeadSHA)
			for j, row := range links[i].rows {
				var prevID int64
				if series != "" {
					existing, err := store.ListIssueVCSEvents(ctx, tx, p.ID, row)
					if err != nil {
						return err
					}
					// 直前（系列の最新）と同じ状態なら行を足さない（同じ事実の繰り返し）
					if prev := vcsLatestInSeries(existing, series); prev != nil {
						if vcsState(prev.Kind, prev.CIState, prev.MergeSHA) == vcsState(f.Kind, f.CIState, f.MergeSHA) {
							out.Issues = append(out.Issues, links[i].ids[j])
							out.EventIDs = append(out.EventIDs, prev.ID)
							out.Added = append(out.Added, false)
							res.Duplicates++
							continue
						}
						prevID = prev.ID
					}
				}
				key := vcsFactKey(f, prevID)
				id, added, err := store.InsertVCSEvent(ctx, tx, store.VCSEvent{ProjectID: p.ID, IssueID: row, Kind: f.Kind, Host: f.Host, Repo: f.Repo,
					PRNumber: f.PRNumber, URL: f.URL, HeadSHA: f.HeadSHA, MergeSHA: f.MergeSHA, CIState: f.CIState, CIDetail: f.CIDetail,
					Source: f.Source, LinkBy: links[i].linkBy, ObservedAt: f.ObservedAt, FactKey: key, ActorUserID: u.ID, TokenID: a.TokenID,
					SessionID: a.SessionID, Via: a.Via, CreatedAt: now})
				if err != nil {
					return err
				}
				out.Issues = append(out.Issues, links[i].ids[j])
				out.EventIDs = append(out.EventIDs, id)
				out.Added = append(out.Added, added)
				if added {
					res.Recorded++
				} else {
					res.Duplicates++
				}
			}
			res.Facts[i] = out
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// VCSPRSummary は PR 1 件のいまの状態（そのイシューに結んだ PR の事実のうち、読んだ時刻が最も新しい行）。
type VCSPRSummary struct {
	Host     string
	Repo     string
	Number   int64
	URL      string
	State    string // open / merged / closed
	MergeSHA string
	EventID  int64
	At       time.Time
	Source   string
}

// VCSCISummary は最後に CI を記録した head_sha の、最新の CI の行。
type VCSCISummary struct {
	HeadSHA string
	State   string
	EventID int64
	At      time.Time
	Source  string
}

// VCSMergeSummary は最新のマージの SHA（pr_merged か merge の行のうち、マージの SHA を持つ最新のもの）。
type VCSMergeSummary struct {
	SHA     string
	EventID int64
	At      time.Time
	Source  string
}

// IssueVCS はイシュー 1 件に結んだ事実の一覧と要約。
type IssueVCS struct {
	Issue   string
	Project string
	Events  []store.VCSEvent
	PRs     []VCSPRSummary
	CI      *VCSCISummary
	Merge   *VCSMergeSummary
}

// later は読んだ時刻で新しいほうか（同じ時刻なら足した順で後のもの）。
func vcsLater(a, b store.VCSEvent) bool {
	if !a.ObservedAt.Equal(b.ObservedAt) {
		return a.ObservedAt.After(b.ObservedAt)
	}
	return a.ID > b.ID
}

// summarizeVCS は行から要約を引く。
func summarizeVCS(events []store.VCSEvent) ([]VCSPRSummary, *VCSCISummary, *VCSMergeSummary) {
	prs := []VCSPRSummary{}
	latestPR := map[string]store.VCSEvent{}
	var order []string
	var lastCI, ci, merge *store.VCSEvent
	for i := range events {
		e := events[i]
		switch e.Kind {
		case store.VCSKindPROpen, store.VCSKindPRMerged, store.VCSKindPRClosed:
			k := e.Host + "\x1f" + strings.ToLower(e.Repo) + "\x1f" + strconv.FormatInt(e.PRNumber, 10)
			if cur, ok := latestPR[k]; !ok {
				order = append(order, k)
				latestPR[k] = e
			} else if vcsLater(e, cur) {
				latestPR[k] = e
			}
		case store.VCSKindCI:
			if lastCI == nil || vcsLater(e, *lastCI) {
				lastCI = &events[i]
			}
		}
		if (e.Kind == store.VCSKindPRMerged || e.Kind == store.VCSKindMerge) && e.MergeSHA != "" && (merge == nil || vcsLater(e, *merge)) {
			merge = &events[i]
		}
	}
	for _, k := range order {
		e := latestPR[k]
		state := strings.TrimPrefix(e.Kind, "pr_")
		prs = append(prs, VCSPRSummary{Host: e.Host, Repo: e.Repo, Number: e.PRNumber, URL: e.URL, State: state, MergeSHA: e.MergeSHA,
			EventID: e.ID, At: e.ObservedAt, Source: e.Source})
	}
	var ciOut *VCSCISummary
	if lastCI != nil {
		for i := range events {
			e := events[i]
			if e.Kind == store.VCSKindCI && e.HeadSHA == lastCI.HeadSHA && (ci == nil || vcsLater(e, *ci)) {
				ci = &events[i]
			}
		}
		ciOut = &VCSCISummary{HeadSHA: ci.HeadSHA, State: ci.CIState, EventID: ci.ID, At: ci.ObservedAt, Source: ci.Source}
	}
	var mergeOut *VCSMergeSummary
	if merge != nil {
		mergeOut = &VCSMergeSummary{SHA: merge.MergeSHA, EventID: merge.ID, At: merge.ObservedAt, Source: merge.Source}
	}
	return prs, ciOut, mergeOut
}

// GetIssueVCS はイシュー 1 件に結んだ事実の一覧と要約を返す（プロジェクトの参加者なら役割は問わない）。
func (s *Service) GetIssueVCS(ctx context.Context, a Actor, slug, id string) (*IssueVCS, error) {
	_, p, _, err := s.vcsProject(ctx, a, slug)
	if err != nil {
		return nil, err
	}
	row, err := s.Locate(ctx, strings.TrimSpace(id), p.ID)
	if err != nil {
		return nil, err
	}
	events, err := store.ListIssueVCSEvents(ctx, s.DB, p.ID, row.ID)
	if err != nil {
		return nil, err
	}
	out := &IssueVCS{Issue: row.DisplayID, Project: p.Slug, Events: events}
	out.PRs, out.CI, out.Merge = summarizeVCS(events)
	return out, nil
}
