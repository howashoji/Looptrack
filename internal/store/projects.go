package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/i18n"
)

// UpsertProject は slug でプロジェクトを作成または更新する（prefix / width は作成後に変えられない）。
func UpsertProject(ctx context.Context, q execQuerier, p Project) (int64, error) {
	var id int64
	var prefix string
	var width int
	err := q.QueryRowContext(ctx, "SELECT id, prefix, width FROM projects WHERE slug = ?", p.Slug).Scan(&id, &prefix, &width)
	switch {
	case err == sql.ErrNoRows:
		res, err := q.ExecContext(ctx, `INSERT INTO projects (slug, prefix, width, name, description, sort_order, counter)
VALUES (?, ?, ?, ?, ?, ?, ?)`, p.Slug, p.Prefix, p.Width, p.Name, p.Description, p.SortOrder, p.Counter)
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	case err != nil:
		return 0, err
	}
	if prefix != p.Prefix || width != p.Width {
		return 0, i18n.Errorf("store.err.project.immutable", "slug", p.Slug, "db_prefix", prefix, "db_width", width, "prefix", p.Prefix, "width", p.Width)
	}
	_, err = q.ExecContext(ctx, "UPDATE projects SET name = ?, description = ?, sort_order = ?, counter = ? WHERE id = ?",
		p.Name, p.Description, p.SortOrder, p.Counter, id)
	return id, err
}

var (
	projectSlugRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	projectPrefixRe = regexp.MustCompile(`^[A-Z][A-Z0-9]*(-[A-Z0-9]+)*$`)
)

// ValidateNewProject は新しく作るプロジェクトの slug・prefix・width・表示名を検査する。
// 返すエラーは i18n.Error（表示する側が i18n.Text で利用者の言語に訳す）。
func ValidateNewProject(p Project) error {
	switch {
	case !projectSlugRe.MatchString(p.Slug):
		return i18n.Errorf("store.err.project.slug", "slug", fmt.Sprintf("%q", p.Slug))
	case len(p.Prefix) > 24 || !projectPrefixRe.MatchString(p.Prefix):
		return i18n.Errorf("store.err.project.prefix", "prefix", fmt.Sprintf("%q", p.Prefix))
	case p.Width < 1 || p.Width > 9:
		return i18n.Errorf("store.err.project.width", "width", p.Width)
	case ValidateProjectName(p.Name) != nil:
		return ValidateProjectName(p.Name)
	case len([]rune(p.Description)) > 1024:
		return i18n.Errorf("store.err.project.description")
	}
	return nil
}

// ValidateProjectName はプロジェクトの表示名を検査する（空・空白だけ・255 文字を超えるものは拒否）。
// 作成と表示名の変更で同じ規則を使う。
func ValidateProjectName(name string) error {
	if strings.TrimSpace(name) == "" || len([]rune(name)) > 255 {
		return i18n.Errorf("store.err.project.name")
	}
	return nil
}

// SetProjectName はプロジェクトの表示名だけを書き換える（slug・prefix・width には触れない）。
// 規則の検査は呼ぶ側（service.RenameProject）が行う。
func SetProjectName(ctx context.Context, q execQuerier, projectID int64, name string) error {
	res, err := q.ExecContext(ctx, "UPDATE projects SET name = ? WHERE id = ?", name, projectID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		var one int
		if err := q.QueryRowContext(ctx, "SELECT 1 FROM projects WHERE id = ?", projectID).Scan(&one); errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
	}
	return nil
}

// DefaultProjectWidth はプロジェクトの番号の桁数の既定（looptrack project create・setup の最初のプロジェクト・
// 管理画面と MCP の作成で同じ）。作成後は変えられない。
const DefaultProjectWidth = 4

// DefaultProjectSortOrder は並び順の既定（省略されたときの値。looptrack project create・setup の最初のプロジェクト・
// 管理画面と MCP の作成、旧形式の取り込み（config.json に order が無いとき）で同じ）。
const DefaultProjectSortOrder = 100

// SetProjectArchived はプロジェクトをアーカイブする（archived が true）か、使用中に戻す。
// 変わったら true を返す（すでにその状態なら false）。行も、イシュー・コメント・イベントも消さない。
// 規則と権限は呼ぶ側（service.SetProjectArchived と、その呼び出し側）が持つ。
func SetProjectArchived(ctx context.Context, q execQuerier, projectID int64, archived bool) (bool, error) {
	query := "UPDATE projects SET archived_at = CURRENT_TIMESTAMP(6) WHERE id = ? AND archived_at IS NULL"
	if !archived {
		query = "UPDATE projects SET archived_at = NULL WHERE id = ? AND archived_at IS NOT NULL"
	}
	res, err := q.ExecContext(ctx, query, projectID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if n > 0 {
		return true, nil
	}
	var one int
	if err := q.QueryRowContext(ctx, "SELECT 1 FROM projects WHERE id = ?", projectID).Scan(&one); errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	} else if err != nil {
		return false, err
	}
	return false, nil
}

// ProjectArchived はプロジェクトがアーカイブ済みかを DB から読む（書き込みの直前の判定用。無ければ ErrNotFound）。
func ProjectArchived(ctx context.Context, q execQuerier, projectID int64) (bool, error) {
	var archived bool
	err := q.QueryRowContext(ctx, "SELECT archived_at IS NOT NULL FROM projects WHERE id = ?", projectID).Scan(&archived)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	return archived, err
}

// ErrProjectExists は slug か prefix がすでに使われていることを表す。
var ErrProjectExists = i18n.Errorf("store.err.project.exists")

// CreateProject は空のプロジェクト（採番 0）を作る。既存の slug・prefix とは重複させない。
func CreateProject(ctx context.Context, q execQuerier, p Project) (int64, error) {
	if err := ValidateNewProject(p); err != nil {
		return 0, err
	}
	var n int
	if err := q.QueryRowContext(ctx, "SELECT COUNT(*) FROM projects WHERE slug = ? OR prefix = ?", p.Slug, p.Prefix).Scan(&n); err != nil {
		return 0, err
	}
	if n > 0 {
		return 0, ErrProjectExists
	}
	res, err := q.ExecContext(ctx, "INSERT INTO projects (slug, prefix, width, name, description, sort_order, counter) VALUES (?, ?, ?, ?, ?, ?, 0)",
		p.Slug, p.Prefix, p.Width, p.Name, p.Description, p.SortOrder)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

const projectColumns = "id, slug, prefix, width, name, description, sort_order, counter, rules, archived_at IS NOT NULL"

func scanProject(row interface{ Scan(...any) error }) (Project, error) {
	var p Project
	var rules []byte
	err := row.Scan(&p.ID, &p.Slug, &p.Prefix, &p.Width, &p.Name, &p.Description, &p.SortOrder, &p.Counter, &rules, &p.Archived)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	if rules != nil {
		p.Rules = json.RawMessage(rules)
	}
	return p, err
}

// ListProjects は全プロジェクトを並び順（sort_order, slug）で返す。アーカイブ済みも含む
// （管理画面・書き出し・補正用。利用者に見せる一覧と操作の解決は AccessibleProjects / MemberProjects を使う）。
func ListProjects(ctx context.Context, q execQuerier) ([]Project, error) {
	rows, err := q.QueryContext(ctx, "SELECT "+projectColumns+" FROM projects ORDER BY sort_order, slug")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SetRules はプロジェクトのルール（検査済みの JSON。nil で解除）を保存する。
func SetRules(ctx context.Context, q execQuerier, projectID int64, rules []byte) error {
	var v any
	if rules != nil {
		v = string(rules)
	}
	_, err := q.ExecContext(ctx, "UPDATE projects SET rules = ? WHERE id = ?", v, projectID)
	return err
}

// ProjectGuide はプロジェクトの運用文書（guide が返す）。
type ProjectGuide struct {
	Content   string
	Source    string
	UpdatedAt time.Time
}

// GetProjectGuide は運用文書を返す。未登録なら ErrNotFound。
func GetProjectGuide(ctx context.Context, q execQuerier, projectID int64) (ProjectGuide, error) {
	var g ProjectGuide
	err := q.QueryRowContext(ctx, "SELECT content, source, updated_at FROM project_guides WHERE project_id = ?", projectID).
		Scan(&g.Content, &g.Source, &g.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return g, ErrNotFound
	}
	return g, err
}

// SetProjectGuide は運用文書を登録・置き換える。content が空なら登録を消す。
func SetProjectGuide(ctx context.Context, q execQuerier, projectID int64, content, source string) error {
	if content == "" {
		_, err := q.ExecContext(ctx, "DELETE FROM project_guides WHERE project_id = ?", projectID)
		return err
	}
	_, err := q.ExecContext(ctx, `INSERT INTO project_guides (project_id, content, source) VALUES (?, ?, ?)
ON DUPLICATE KEY UPDATE content = VALUES(content), source = VALUES(source), updated_at = CURRENT_TIMESTAMP(6)`, projectID, content, source)
	return err
}

// ProjectBySlug は slug でプロジェクトを引く。
func ProjectBySlug(ctx context.Context, q execQuerier, slug string) (Project, error) {
	return scanProject(q.QueryRowContext(ctx, "SELECT "+projectColumns+" FROM projects WHERE slug = ?", slug))
}

// ProjectByID は ID でプロジェクトを引く。
func ProjectByID(ctx context.Context, q execQuerier, id int64) (Project, error) {
	return scanProject(q.QueryRowContext(ctx, "SELECT "+projectColumns+" FROM projects WHERE id = ?", id))
}

// SetMember はプロジェクトの権限を付ける（既にあれば役割を更新）。
func SetMember(ctx context.Context, q execQuerier, projectID, userID int64, role string) error {
	_, err := q.ExecContext(ctx, "INSERT INTO project_members (project_id, user_id, role) VALUES (?, ?, ?) ON DUPLICATE KEY UPDATE role = VALUES(role)", projectID, userID, role)
	return err
}

// RemoveMember はプロジェクトの権限を外す。
func RemoveMember(ctx context.Context, q execQuerier, projectID, userID int64) error {
	return affected(q.ExecContext(ctx, "DELETE FROM project_members WHERE project_id = ? AND user_id = ?", projectID, userID))
}

// Member はプロジェクトの権限。
type Member struct {
	Login string
	Role  string
}

// ListMembers はプロジェクトの権限一覧。
func ListMembers(ctx context.Context, q execQuerier, projectID int64) ([]Member, error) {
	rows, err := q.QueryContext(ctx, "SELECT u.login, m.role FROM project_members m JOIN users u ON u.id = m.user_id WHERE m.project_id = ? ORDER BY u.login", projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Member
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.Login, &m.Role); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// Membership は利用者から見たプロジェクトの権限。
type Membership struct {
	Project Project
	Role    string
}

// UserMemberships は利用者の project_members の行をプロジェクトの並び順で返す。
func UserMemberships(ctx context.Context, q execQuerier, userID int64) ([]Membership, error) {
	all, err := ListProjects(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, "SELECT project_id, role FROM project_members WHERE user_id = ?", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	roles := map[int64]string{}
	for rows.Next() {
		var id int64
		var role string
		if err := rows.Scan(&id, &role); err != nil {
			return nil, err
		}
		roles[id] = role
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []Membership
	for _, p := range all {
		if p.Archived { // アーカイブ済みは一覧にも操作の解決にも出さない（管理画面は ListProjects で全件を見る）
			continue
		}
		if role, ok := roles[p.ID]; ok {
			out = append(out, Membership{Project: p, Role: role})
		}
	}
	return out, nil
}

// NonMemberAdminRole は、管理者が参加していない（project_members に行が無い）プロジェクトでの役割。
const NonMemberAdminRole = "viewer"

// AccessibleProjects は slug・ID を指定した操作の解決用。利用者が扱えるプロジェクトと役割を返す。
// 画面・REST・MCP・CLI（LOOPTRACK_PROJECT）の権限の判定はすべてここの役割による（resolveProject・resolveIssue 経由）。
// admin の利用者は参加の有無にかかわらず全件を返すが（読める）、役割は project_members に行があればその値
// （viewer / editor / admin）、行が無いプロジェクトは viewer（閲覧のみ）とする。
// 以前は常に admin、その次は行が無いプロジェクトだけ admin だったが、それでは viewer で参加している
// 管理者が自分の参加を外すだけで書けてしまうため、書くには必ず参加させる（/im/admin/projects で自分の役割を変える）。
// /im/admin/* の管理操作はこの役割を見ない（利用者の役割 admin だけで判定）。一覧の表示には MemberProjects を使う。
// アーカイブ済みのプロジェクトは返さない（利用者の役割にかかわらず。UserMemberships も同じ）。そのため
// slug を指定した閲覧・書き込みも「存在しない」になる。書き込みは service の入口でも拒む（ProjectArchived）。
func AccessibleProjects(ctx context.Context, q execQuerier, u User) ([]Project, map[int64]string, error) {
	if u.Role == "admin" {
		all, err := ListProjects(ctx, q)
		if err != nil {
			return nil, nil, err
		}
		_, memberRoles, err := MemberProjects(ctx, q, u.ID)
		if err != nil {
			return nil, nil, err
		}
		roles := map[int64]string{}
		active := make([]Project, 0, len(all))
		for _, p := range all {
			if p.Archived { // 管理者にもアーカイブ済みは解決させない（戻すのは /admin/projects から）
				continue
			}
			active = append(active, p)
			roles[p.ID] = NonMemberAdminRole
			if r, ok := memberRoles[p.ID]; ok {
				roles[p.ID] = r
			}
		}
		return active, roles, nil
	}
	return MemberProjects(ctx, q, u.ID)
}

// MemberProjects は一覧用。利用者が参加している（project_members に行がある）プロジェクトを並び順で返し、
// 役割は project_members の値をそのまま返す（admin の利用者も同じ）。
func MemberProjects(ctx context.Context, q execQuerier, userID int64) ([]Project, map[int64]string, error) {
	ms, err := UserMemberships(ctx, q, userID)
	if err != nil {
		return nil, nil, err
	}
	out := make([]Project, 0, len(ms))
	roles := map[int64]string{}
	for _, m := range ms {
		out = append(out, m.Project)
		roles[m.Project.ID] = m.Role
	}
	return out, roles, nil
}

// MemberRole は利用者のプロジェクトでの project_members の役割を返す（参加していなければ ""）。
func MemberRole(ctx context.Context, q execQuerier, projectID, userID int64) (string, error) {
	var role string
	err := q.QueryRowContext(ctx, "SELECT role FROM project_members WHERE project_id = ? AND user_id = ?", projectID, userID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return role, err
}

// ProjectMember はプロジェクトの参加者 1 人分（利用者の状態つき）。
type ProjectMember struct {
	ProjectID int64
	Login     string
	Name      string
	Role      string
	Disabled  bool
}

// AllMembers は全プロジェクトの参加者をプロジェクト ID ごとに返す（管理画面用。ログイン名順）。
func AllMembers(ctx context.Context, q execQuerier) (map[int64][]ProjectMember, error) {
	rows, err := q.QueryContext(ctx, "SELECT m.project_id, u.login, u.display_name, m.role, u.disabled_at IS NOT NULL FROM project_members m JOIN users u ON u.id = m.user_id ORDER BY m.project_id, u.login")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]ProjectMember{}
	for rows.Next() {
		var m ProjectMember
		if err := rows.Scan(&m.ProjectID, &m.Login, &m.Name, &m.Role, &m.Disabled); err != nil {
			return nil, err
		}
		out[m.ProjectID] = append(out[m.ProjectID], m)
	}
	return out, rows.Err()
}
