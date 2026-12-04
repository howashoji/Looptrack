package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
	"github.com/howashoji/looptrack/internal/testutil"
)

// 既定で切の機能は、アーカイブされていないプロジェクトのどれでも切のときだけ返る。出る側（全部切・入がアーカイブ済みだけ・
// 読めないルール）と出ない側（1 つでも入・プロジェクト 0 件）を同じテストに並べる。
func TestFeaturesOffEverywhere(t *testing.T) {
	on := json.RawMessage(`{"session":{"transcripts":true},"decision":{"requests":true},"stages":{"view":true},"vcs":{"facts":true},"gates":{"enforce":true}}`)
	off := json.RawMessage(`{"session":{"transcripts":false},"decision":{"requests":false},"stages":{"view":false},"vcs":{"facts":false},"gates":{"enforce":false}}`)
	transOnly := json.RawMessage(`{"session":{"transcripts":true}}`)
	broken := json.RawMessage(`{"session":{"transcripts":true},"decision":{"requests":true},"stages":{"view":true},"vcs":{"facts":true},"no_such_key":1}`)
	keys := func(fs []DefaultOffFeature) string {
		var out []string
		for _, f := range fs {
			out = append(out, f.Key)
		}
		return strings.Join(out, ",")
	}
	for _, c := range []struct {
		name     string
		projects []store.Project
		want     string
	}{
		{"全部切（未設定と false）", []store.Project{{Slug: "a"}, {Slug: "b", Rules: off}}, "session.transcripts,decision.requests,stages.view,vcs.facts,gates.enforce"},
		{"1 つでも入", []store.Project{{Slug: "a"}, {Slug: "b", Rules: on}}, ""},
		{"片方の機能だけ入", []store.Project{{Slug: "a"}, {Slug: "b", Rules: transOnly}}, "decision.requests,stages.view,vcs.facts,gates.enforce"},
		{"入がアーカイブ済みだけ", []store.Project{{Slug: "a"}, {Slug: "b", Rules: on, Archived: true}}, "session.transcripts,decision.requests,stages.view,vcs.facts,gates.enforce"},
		{"読めないルールは切", []store.Project{{Slug: "a", Rules: broken}}, "session.transcripts,decision.requests,stages.view,vcs.facts,gates.enforce"},
		{"プロジェクト 0 件", nil, ""},
		{"アーカイブ済みしかない", []store.Project{{Slug: "a", Archived: true}}, ""},
	} {
		if got := keys(FeaturesOffEverywhere(c.projects)); got != c.want {
			t.Errorf("%s: %q（期待 %q）", c.name, got, c.want)
		}
	}
	cs := CountDefaultOffFeatures([]store.Project{{Slug: "a", Rules: on}, {Slug: "b"}, {Slug: "c", Rules: on, Archived: true}})
	if len(cs) != 5 || cs[0].Enabled != 1 || cs[0].Total != 2 || cs[1].Enabled != 1 || cs[1].Total != 2 || cs[2].Enabled != 1 || cs[2].Total != 2 ||
		cs[3].Enabled != 1 || cs[3].Total != 2 || cs[4].Enabled != 1 || cs[4].Total != 2 {
		t.Errorf("数: %+v", cs)
	}
}

// DB から数える入口も、アーカイブ済みを数えない。文面は日英とも機能の名前・キー・入れ方のコマンドを含む。
func TestDefaultOffFeatureCountsFromDB(t *testing.T) {
	db := testutil.MigratedDB(t)
	ctx := context.Background()
	if cs, err := DefaultOffFeatureCounts(ctx, db); err != nil || len(cs) != 5 || cs[0].Total != 0 || cs[0].OffEverywhere() {
		t.Fatalf("0 件: %+v %v", cs, err)
	}
	for _, slug := range []string{"aa", "bb"} {
		if _, err := store.CreateProject(ctx, db, store.Project{Slug: slug, Prefix: strings.ToUpper(slug), Width: 4, Name: slug}); err != nil {
			t.Fatal(err)
		}
	}
	cs, err := DefaultOffFeatureCounts(ctx, db)
	if err != nil || cs[0].Total != 2 || !cs[0].OffEverywhere() {
		t.Fatalf("全部切: %+v %v", cs, err)
	}
	bb, _ := store.ProjectBySlug(ctx, db, "bb")
	if err := store.SetRules(ctx, db, bb.ID, []byte(`{"session":{"transcripts":true}}`)); err != nil {
		t.Fatal(err)
	}
	if cs, _ = DefaultOffFeatureCounts(ctx, db); cs[0].Enabled != 1 || cs[0].OffEverywhere() {
		t.Errorf("bb が入: %+v", cs)
	}
	if _, err := store.SetProjectArchived(ctx, db, bb.ID, true); err != nil {
		t.Fatal(err)
	}
	if cs, _ = DefaultOffFeatureCounts(ctx, db); cs[0].Enabled != 0 || cs[0].Total != 1 || !cs[0].OffEverywhere() {
		t.Errorf("入の bb をアーカイブ: %+v", cs)
	}

	f := DefaultOffFeatures[0]
	for _, lang := range []i18n.Lang{i18n.JA, i18n.EN} {
		text := FeatureOffNotice(lang, f) + "\n" + FeatureEnableHint(lang, f)
		for _, want := range []string{"session.transcripts", "1.1.0", "looptrack project rules show <slug>",
			`"session": {"transcripts": true}`, "looptrack project rules set <slug> -", "LOOPTRACK_SESSION_TRANSCRIPTS=1"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: %q が無い:\n%s", lang, want, text)
			}
		}
	}
}

// 2 件目は判断の依頼（decision.requests）。名前と注記の文言が日英の両方にあり、入れ方の断片はルールとして読める。
func TestDefaultOffFeatureDecisionRequests(t *testing.T) {
	if len(DefaultOffFeatures) != 5 {
		t.Fatalf("既定で切の機能が %d 件（5 件のはず）", len(DefaultOffFeatures))
	}
	f := DefaultOffFeatures[1]
	if f.Key != "decision.requests" || f.Since != "2.0.0" {
		t.Errorf("2 件目: %s %s", f.Key, f.Since)
	}
	for _, lang := range []i18n.Lang{i18n.JA, i18n.EN} {
		if !i18n.Has(lang, "service.feature.decision_requests.name") || !i18n.Has(lang, "service.feature.decision_requests.note") {
			t.Errorf("%s: 名前か注記の文言が無い", lang)
		}
		text := FeatureOffNotice(lang, f) + "\n" + FeatureEnableHint(lang, f)
		for _, want := range []string{f.Name(lang), f.Note(lang), "decision.requests", `"decision": {"requests": true}`} {
			if want == "" || !strings.Contains(text, want) {
				t.Errorf("%s: %q が無い:\n%s", lang, want, text)
			}
		}
	}
	r, err := domain.ParseRules([]byte("{" + f.Snippet + "}"))
	if err != nil || !f.Enabled(r) || f.Enabled(nil) {
		t.Errorf("断片 %s: %v", f.Snippet, err)
	}
}

// 受け入れ条件 9 の一覧: 3 件目は工程の段階（stages.view）。名前と注記の文言が日英の両方にあり、入れ方の断片はルールとして読める。
func TestDefaultOffFeatureStagesView(t *testing.T) {
	if len(DefaultOffFeatures) != 5 {
		t.Fatalf("既定で切の機能が %d 件（5 件のはず）", len(DefaultOffFeatures))
	}
	f := DefaultOffFeatures[2]
	if f.Key != "stages.view" || f.Since != "2.0.0" {
		t.Errorf("3 件目: %s %s", f.Key, f.Since)
	}
	for _, lang := range []i18n.Lang{i18n.JA, i18n.EN} {
		if !i18n.Has(lang, "service.feature.stages_view.name") || !i18n.Has(lang, "service.feature.stages_view.note") || !i18n.Has(lang, "service.err.stages.off") {
			t.Errorf("%s: 名前・注記・拒否の文言のどれかが無い", lang)
		}
		text := FeatureOffNotice(lang, f) + "\n" + FeatureEnableHint(lang, f)
		for _, want := range []string{f.Name(lang), f.Note(lang), "stages.view", `"stages": {"view": true}`} {
			if want == "" || !strings.Contains(text, want) {
				t.Errorf("%s: %q が無い:\n%s", lang, want, text)
			}
		}
	}
	r, err := domain.ParseRules([]byte("{" + f.Snippet + "}"))
	if err != nil || !f.Enabled(r) || f.Enabled(nil) {
		t.Errorf("断片 %s: %v", f.Snippet, err)
	}
	// 判断の依頼だけを入れたルールでは切（対照）
	if r, _ := domain.ParseRules([]byte(`{"decision":{"requests":true}}`)); f.Enabled(r) {
		t.Error("stages を書かないルールで入になった")
	}
}

// 4 件目は PR・CI・マージの事実（vcs.facts）。名前・注記・拒否の文言が日英の両方にあり、入れ方の断片はルールとして読める。
func TestDefaultOffFeatureVCSFacts(t *testing.T) {
	if len(DefaultOffFeatures) != 5 {
		t.Fatalf("既定で切の機能が %d 件（5 件のはず）", len(DefaultOffFeatures))
	}
	f := DefaultOffFeatures[3]
	if f.Key != "vcs.facts" || f.Since != "2.0.0" {
		t.Errorf("4 件目: %s %s", f.Key, f.Since)
	}
	for _, lang := range []i18n.Lang{i18n.JA, i18n.EN} {
		if !i18n.Has(lang, "service.feature.vcs_facts.name") || !i18n.Has(lang, "service.feature.vcs_facts.note") || !i18n.Has(lang, "service.err.vcs.off") {
			t.Errorf("%s: 名前・注記・拒否の文言のどれかが無い", lang)
		}
		text := FeatureOffNotice(lang, f) + "\n" + FeatureEnableHint(lang, f)
		for _, want := range []string{f.Name(lang), f.Note(lang), "vcs.facts", `"vcs": {"facts": true}`} {
			if want == "" || !strings.Contains(text, want) {
				t.Errorf("%s: %q が無い:\n%s", lang, want, text)
			}
		}
	}
	r, err := domain.ParseRules([]byte("{" + f.Snippet + "}"))
	if err != nil || !f.Enabled(r) || f.Enabled(nil) {
		t.Errorf("断片 %s: %v", f.Snippet, err)
	}
	// 工程の段階だけを入れたルールでは切（対照）
	if r, _ := domain.ParseRules([]byte(`{"stages":{"view":true}}`)); f.Enabled(r) {
		t.Error("vcs を書かないルールで入になった")
	}
}

// 5 件目は工程の型ごとのゲート（gates.enforce）。名前と注記の文言が日英の両方にあり、入れ方の断片はルールとして読める。
func TestDefaultOffFeatureGatesEnforce(t *testing.T) {
	if len(DefaultOffFeatures) != 5 {
		t.Fatalf("既定で切の機能が %d 件（5 件のはず）", len(DefaultOffFeatures))
	}
	f := DefaultOffFeatures[4]
	if f.Key != "gates.enforce" || f.Since != "2.0.0" {
		t.Errorf("5 件目: %s %s", f.Key, f.Since)
	}
	for _, lang := range []i18n.Lang{i18n.JA, i18n.EN} {
		if !i18n.Has(lang, "service.feature.gates_enforce.name") || !i18n.Has(lang, "service.feature.gates_enforce.note") {
			t.Errorf("%s: 名前か注記の文言が無い", lang)
		}
		text := FeatureOffNotice(lang, f) + "\n" + FeatureEnableHint(lang, f)
		for _, want := range []string{f.Name(lang), f.Note(lang), "gates.enforce", `"gates": {"enforce": true}`} {
			if want == "" || !strings.Contains(text, want) {
				t.Errorf("%s: %q が無い:\n%s", lang, want, text)
			}
		}
	}
	r, err := domain.ParseRules([]byte("{" + f.Snippet + "}"))
	if err != nil || !f.Enabled(r) || f.Enabled(nil) {
		t.Errorf("断片 %s: %v", f.Snippet, err)
	}
	// enforce を切にしたルールでは切（対照）
	if r, _ := domain.ParseRules([]byte(`{"gates":{"enforce":false}}`)); f.Enabled(r) {
		t.Error("enforce が false のルールで入になった")
	}
}
