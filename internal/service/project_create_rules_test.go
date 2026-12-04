package service

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/store"
	"github.com/howashoji/looptrack/internal/testutil"
)

// TestNewProjectRulesParse は、新しいプロジェクトに書き込む既定のルールが ParseRules を通り、判断の依頼・
// 段階の表示・ゲートが入で、手元から送る機能（vcs.facts・session.transcripts）が切であることを確かめる。
// ゲートの承認の段は判断の依頼への回答で通るので、gates.enforce と decision.requests はそろって入でなければならない。
func TestNewProjectRulesParse(t *testing.T) {
	r, err := domain.ParseRules([]byte(NewProjectRules))
	if err != nil {
		t.Fatalf("既定のルールが ParseRules に拒まれた: %v", err)
	}
	if !r.DecisionRequestsEnabled() || !r.StagesViewEnabled() || !r.GatesEnforced() {
		t.Errorf("既定で入れるルールが入になっていない: %s", NewProjectRules)
	}
	if r.GatesEnforced() && !r.DecisionRequestsEnabled() {
		t.Errorf("gates.enforce だけが入で decision.requests が切: %s", NewProjectRules)
	}
	if r.VCSFactsEnabled() || r.TranscriptsEnabled() {
		t.Errorf("手元から送る機能まで入になっている: %s", NewProjectRules)
	}
}

// TestCreateProjectWritesDefaultRules は、作るすべての経路が通る CreateProjectNoMember と、その上の
// CreateProject（MCP・管理画面）で作ったプロジェクトに既定のルールが DB まで書き込まれることを確かめる。
// 既にあるプロジェクト（ルールの無いものと、ルールを設定したもの）は、新しいプロジェクトを作った後も
// ルールが 1 バイトも変わらないことを同じテストで確かめる。
func TestCreateProjectWritesDefaultRules(t *testing.T) {
	db := testutil.MigratedDB(t)
	ctx := context.Background()
	s := New(db, nil)

	// 既にあるプロジェクト（2.0 より前に作られたものの代わり。作成の処理を通さずに作る）
	bareID, err := store.CreateProject(ctx, db, store.Project{Slug: "old-bare", Prefix: "OLDB", Width: 4, Name: "old-bare"})
	if err != nil {
		t.Fatal(err)
	}
	setID, err := store.CreateProject(ctx, db, store.Project{Slug: "old-set", Prefix: "OLDS", Width: 4, Name: "old-set"})
	if err != nil {
		t.Fatal(err)
	}
	oldRules := []byte(`{"verify":{"require_on_close":true}}`)
	if err := store.SetRules(ctx, db, setID, oldRules); err != nil {
		t.Fatal(err)
	}

	adminID, err := store.CreateUser(ctx, db, "root", "Root", "x", "admin")
	if err != nil {
		t.Fatal(err)
	}
	admin, err := store.UserByID(ctx, db, adminID)
	if err != nil {
		t.Fatal(err)
	}

	// 新しいプロジェクト: CLI・setup の経路と、MCP・管理画面の経路
	if _, err := CreateProjectNoMember(ctx, db, store.Project{Slug: "new-cli"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateProject(ctx, admin, store.Project{Slug: "new-web"}); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"new-cli", "new-web"} {
		p, err := store.ProjectBySlug(ctx, db, slug)
		if err != nil {
			t.Fatal(err)
		}
		if !sameJSON(t, p.Rules, []byte(NewProjectRules)) {
			t.Errorf("%s のルール = %q、want %q", slug, p.Rules, NewProjectRules)
		}
		r, err := domain.ParseRules(p.Rules)
		if err != nil || !r.DecisionRequestsEnabled() || !r.StagesViewEnabled() || !r.GatesEnforced() {
			t.Errorf("%s で既定のルールが効いていない（err=%v）", slug, err)
		}
	}

	// 既にあるプロジェクトのルールは変わらない
	bare, err := store.ProjectByID(ctx, db, bareID)
	if err != nil {
		t.Fatal(err)
	}
	if bare.Rules != nil {
		t.Errorf("ルールの無かった既存のプロジェクトにルールが足された: %q", bare.Rules)
	}
	set, err := store.ProjectByID(ctx, db, setID)
	if err != nil {
		t.Fatal(err)
	}
	if !sameJSON(t, set.Rules, oldRules) {
		t.Errorf("既存のプロジェクトのルールが変わった: %q、want %q", set.Rules, oldRules)
	}
	if r, _ := domain.ParseRules(bare.Rules); r.DecisionRequestsEnabled() || r.GatesEnforced() {
		t.Error("既存のプロジェクトで判断の依頼かゲートが入になった")
	}
}

// sameJSON は JSON として同じ値かを比べます。MySQL の JSON 列はキーの順と空白を正規化して返すので、バイト列では比べられません。
func sameJSON(t *testing.T, a, b []byte) bool {
	t.Helper()
	var x, y any
	if err := json.Unmarshal(a, &x); err != nil {
		t.Fatalf("JSON を読めません: %q: %v", a, err)
	}
	if err := json.Unmarshal(b, &y); err != nil {
		t.Fatalf("JSON を読めません: %q: %v", b, err)
	}
	return reflect.DeepEqual(x, y)
}
