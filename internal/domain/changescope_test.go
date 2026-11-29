package domain

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/i18n"
)

// 変更範囲の節の読み取りと照合。例は testdata/changescope.json。

type changeScopeExamples struct {
	Extract []struct {
		Name     string       `json:"name"`
		Body     string       `json:"body"`
		Scope    *ChangeScope `json:"scope"`
		Problems int          `json:"problems"`
	} `json:"extract"`
	Match []struct {
		Pattern string `json:"pattern"`
		Path    string `json:"path"`
		Fold    bool   `json:"fold"`
		Want    bool   `json:"want"`
	} `json:"match"`
}

func loadChangeScopeExamples(t *testing.T) changeScopeExamples {
	t.Helper()
	b, err := os.ReadFile("testdata/changescope.json")
	if err != nil {
		t.Fatal(err)
	}
	var ex changeScopeExamples
	if err := json.Unmarshal(b, &ex); err != nil {
		t.Fatal(err)
	}
	if len(ex.Extract) < 5 || len(ex.Match) < 10 {
		t.Fatalf("例が足りません（前提が崩れています）: extract %d / match %d", len(ex.Extract), len(ex.Match))
	}
	return ex
}

func TestChangeScopeExamples(t *testing.T) {
	for _, c := range loadChangeScopeExamples(t).Extract {
		got, problems := ChangeScopeOf(c.Body)
		if len(problems) != c.Problems {
			t.Errorf("%s: 誤りの数 %d（%v）、期待 %d", c.Name, len(problems), problems, c.Problems)
		}
		switch {
		case c.Scope == nil && got != nil:
			t.Errorf("%s: 節が無い扱いのはずが %+v", c.Name, *got)
		case c.Scope != nil && got == nil:
			t.Errorf("%s: 節が読めない（期待 %+v）", c.Name, *c.Scope)
		case c.Scope != nil:
			if strings.Join(got.Touch, "\x00") != strings.Join(c.Scope.Touch, "\x00") || len(got.Touch) != len(c.Scope.Touch) {
				t.Errorf("%s: 触る %q、期待 %q", c.Name, got.Touch, c.Scope.Touch)
			}
			if strings.Join(got.Avoid, "\x00") != strings.Join(c.Scope.Avoid, "\x00") || len(got.Avoid) != len(c.Scope.Avoid) {
				t.Errorf("%s: 触らない %q、期待 %q", c.Name, got.Avoid, c.Scope.Avoid)
			}
		}
	}
}

func TestMatchScopeExamples(t *testing.T) {
	for _, c := range loadChangeScopeExamples(t).Match {
		if got := MatchScope(c.Pattern, c.Path, c.Fold); got != c.Want {
			t.Errorf("MatchScope(%q, %q, fold=%v) = %v、期待 %v", c.Pattern, c.Path, c.Fold, got, c.Want)
		}
	}
}

func TestValidScopePattern(t *testing.T) {
	for _, p := range []string{"internal/**", "./a.go", "docs/", "a/*/b?.go"} {
		if err := ValidScopePattern(p); err != nil {
			t.Errorf("%q は通るはず: %v", p, err)
		}
	}
	for p, id := range map[string]string{
		"../x":    "domain.changescope.err.dotdot",
		"a/../b":  "domain.changescope.err.dotdot",
		"a/[b":    "domain.changescope.err.bad_pattern",
		"a//b":    "domain.changescope.err.bad_pattern",
		"/":       "domain.changescope.err.empty",
		"./":      "domain.changescope.err.empty",
		"a/**(x)": "domain.changescope.err.double_star",
		"a**":     "domain.changescope.err.double_star",
		"**b/c":   "domain.changescope.err.double_star",
	} {
		err := ValidScopePattern(p)
		var ie *i18n.Error
		if err == nil {
			t.Errorf("%q は誤りのはず", p)
			continue
		}
		if e, ok := err.(*i18n.Error); ok {
			ie = e
		}
		if ie == nil || ie.Msg.ID != id {
			t.Errorf("%q の誤りは %s のはず: %v", p, id, err)
		}
		if strings.Contains(i18n.Text(i18n.JA, err), "domain.changescope") {
			t.Errorf("%q の文面が対訳表に無い: %s", p, i18n.Text(i18n.JA, err))
		}
	}
}
