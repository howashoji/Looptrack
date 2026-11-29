package main

import (
	"bytes"
	"context"
	"testing"

	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
	"github.com/howashoji/looptrack/internal/testutil"
)

// project rules set は irreversible の誤り（不正な正規表現・空・空に当たる形・知らない decision）を拒み、DB を変えない。
// 対照として、正しい JSON は通って DB に入ることを同じテストで見る。
func TestProjectRulesSetIrreversible(t *testing.T) {
	admin, app := testutil.AppDB(t)
	ctx := context.Background()
	if _, err := store.CreateProject(ctx, admin, store.Project{Slug: "demo", Prefix: "DEMO", Width: 4, Name: "demo"}); err != nil {
		t.Fatal(err)
	}
	rulesOf := func() string {
		p, err := store.ProjectBySlug(ctx, admin, "demo")
		if err != nil {
			t.Fatal(err)
		}
		return string(p.Rules)
	}
	set := func(raw string) error {
		p, err := store.ProjectBySlug(ctx, app, "demo")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		return projectRulesSet(ctx, app, i18n.JA, &out, p, []byte(raw))
	}
	good := `{"irreversible":[{"pattern":"^deploy/deploy\\.sh\\b","decision":"deny"},{"pattern":"^gh release create\\b"}]}`
	if err := set(good); err != nil {
		t.Fatalf("正しい JSON が通らない: %v", i18n.Text(i18n.JA, err))
	}
	before := rulesOf()
	if before == "" {
		t.Fatal("前提が崩れています（正しい JSON が DB に入っていない）")
	}
	for _, bad := range []string{
		`{"irreversible":[{"pattern":"("}]}`,
		`{"irreversible":[{"pattern":""}]}`,
		`{"irreversible":[{"pattern":"a*"}]}`,
		`{"irreversible":[{"pattern":"^x","decision":"block"}]}`,
	} {
		if err := set(bad); err == nil {
			t.Errorf("%s: 拒まれるはず", bad)
		}
		if got := rulesOf(); got != before {
			t.Errorf("%s: 拒んだのに DB が変わりました: %s", bad, got)
		}
	}
}
