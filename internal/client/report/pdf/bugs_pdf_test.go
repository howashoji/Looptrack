package pdf

import (
	"bytes"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/client/report"
	"github.com/howashoji/looptrack/internal/i18n"
)

// TestBugsTableInPDF は、欠けていた要素ごとの bug の表を PDF の段まで描くこと（以前の実装の記録とは比べない）。
// 件数のある集計では表を描き、error の集計と項目の無い集計では PDF を作ったうえで表の場所に代わりの文を描く。
// 文字は既存のテストと同じく Doc.Text（描いた文字列）で読み、外部のコマンドには依らない。
func TestBugsTableInPDF(t *testing.T) {
	font, _ := testFont(t)
	content := map[string]any{"title": "テスト", "sections": []any{
		map[string]any{"heading": "1. 全体サマリー", "paragraphs": []any{"x"}},
		map[string]any{"auto": report.BugsTable},
		map[string]any{"heading": "2. データの限界", "paragraphs": []any{"y"}},
	}}
	cases := []struct {
		name   string
		bugs   string // 集計 JSON の bugs_by_harness（"" は項目なし）
		tables int    // 描いた表の数
		want   []string
		absent []string
	}{
		{"件数あり", `{"from":"2026-09-01 00:00","to":"2026-09-18 10:00","count":3,"labels":[` +
			`{"label":"harness:contract","count":0},{"label":"harness:state","count":1},{"label":"harness:sensor","count":2}],"unlabeled":1}`,
			1, []string{"欠けていた要素ごとの bug", "欠けていた要素", "bug の件数", "harness:sensor", "harness:contract", "（要素のラベルなし）", "起票した bug は 3 件"},
			[]string{"取れませんでした"}},
		{"error", `{"error":"サーバに届きません"}`,
			0, []string{"欠けていた要素ごとの bug", "取れませんでした: サーバに届きません"}, []string{"harness:sensor", "（要素のラベルなし）"}},
		{"項目なし", "",
			0, []string{"欠けていた要素ごとの bug", "looptrack issue usage report --json"}, []string{"harness:sensor", "（要素のラベルなし）"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rep := loadJSON(t, "report").(map[string]any)
			if c.bugs != "" {
				v, err := report.Decode([]byte(c.bugs))
				if err != nil {
					t.Fatal(err)
				}
				rep[report.BugsTable] = v
			}
			blocks, err := report.Build(i18n.JA, rep, content)
			if err != nil {
				t.Fatal(err)
			}
			data, doc, err := Render(i18n.JA, blocks, "テスト", font)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.HasPrefix(data, []byte("%PDF")) {
				t.Fatalf("PDF でない: %d バイト", len(data))
			}
			if len(doc.Widths) != c.tables {
				t.Errorf("描いた表の数 %d, want %d", len(doc.Widths), c.tables)
			}
			text := doc.Text()
			for _, s := range c.want {
				if !strings.Contains(text, s) {
					t.Errorf("描いた文字列に %q が無い:\n%s", s, text)
				}
			}
			for _, s := range c.absent {
				if strings.Contains(text, s) {
					t.Errorf("描いた文字列に %q がある:\n%s", s, text)
				}
			}
		})
	}
}
