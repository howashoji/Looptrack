package report

import (
	"slices"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/i18n"
)

// bugsReport は合成の集計 JSON に、usage report --json が足す bugs_by_harness を載せたもの。
func bugsReport(t *testing.T, bugs string) obj {
	t.Helper()
	rep := clone(load(t, "report")).(obj)
	if bugs != "" {
		v, err := Decode([]byte(bugs))
		if err != nil {
			t.Fatal(err)
		}
		rep[BugsTable] = v
	}
	return rep
}

const bugsSample = `{"from":"2026-09-01 00:00","to":"2026-09-18 10:00","count":3,"labels":[` +
	`{"label":"harness:contract","count":0},{"label":"harness:map","count":0},{"label":"harness:tool","count":0},` +
	`{"label":"harness:state","count":1},{"label":"harness:sensor","count":2},{"label":"harness:exit","count":0},` +
	`{"label":"harness:wall","count":0},{"label":"harness:typo","count":1}],"unlabeled":1}`

const bugsZero = `{"from":null,"to":"2026-09-18 10:00","count":0,"labels":[` +
	`{"label":"harness:contract","count":0},{"label":"harness:map","count":0},{"label":"harness:tool","count":0},` +
	`{"label":"harness:state","count":0},{"label":"harness:sensor","count":0},{"label":"harness:exit","count":0},` +
	`{"label":"harness:wall","count":0}],"unlabeled":0}`

func bugsContent(t *testing.T) obj {
	t.Helper()
	return obj{"title": "T", "sections": []any{
		obj{"heading": "1. 全体サマリー"}, obj{"auto": BugsTable}, obj{"heading": "2. データの限界"}}}
}

// blockAfter は見出し heading の次のブロック。
func blockAfter(t *testing.T, blocks []Block, heading string) Block {
	t.Helper()
	for i, b := range blocks {
		if b.Kind == Heading && b.Text == heading && i+1 < len(blocks) {
			return blocks[i+1]
		}
	}
	t.Fatalf("見出し %q が無い: %v", heading, headings(blocks))
	return Block{}
}

// TestBugsTableRows は、要素ごとの bug の表が集計 JSON の並びのまま行を出し、ラベルの無い bug を最後の 1 行にすること。
func TestBugsTableRows(t *testing.T) {
	_, tb, err := AutoTable(i18n.JA, bugsReport(t, bugsSample), BugsTable, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tb.Rows) != 9 {
		t.Fatalf("行の数 = %d（8 つの要素とラベルなし）", len(tb.Rows))
	}
	if tb.Columns[0].Head != "欠けていた要素" || !tb.Columns[1].Number {
		t.Errorf("列 = %v", tb.Columns)
	}
	for i, want := range [][]string{{"harness:contract", "0"}, {"harness:sensor", "2"}, {"harness:typo", "1"}, {"（要素のラベルなし）", "1"}} {
		idx := []int{0, 4, 7, 8}[i]
		if got := cells(tb, idx); !slices.Equal(got, want) {
			t.Errorf("%d 行目 = %v, want %v", idx, got, want)
		}
	}
	if !slices.ContainsFunc(tb.Notes, func(n string) bool {
		return strings.Contains(n, "2026-09-01 00:00 〜 2026-09-18 10:00") && strings.Contains(n, "3 件")
	}) {
		t.Errorf("注記 = %v", tb.Notes)
	}
}

// TestBugsTableZero は、bug が 0 件のときも表を空にせず、要素ごとに 0 の行と「0 件」の注記を出すこと。
func TestBugsTableZero(t *testing.T) {
	blocks, err := Build(i18n.JA, bugsReport(t, bugsZero), bugsContent(t))
	if err != nil {
		t.Fatal(err)
	}
	b := blockAfter(t, blocks, "欠けていた要素ごとの bug")
	if b.Kind != TableKind || len(b.Table.Rows) != 8 || b.Table.Cell(4, 1) != "0" || b.Table.Cell(7, 1) != "0" {
		t.Fatalf("0 件の表 = %+v", b)
	}
	if !slices.ContainsFunc(b.Table.Notes, func(n string) bool {
		return strings.Contains(n, "最初のデータ 〜") && strings.Contains(n, "0 件")
	}) {
		t.Errorf("注記 = %v", b.Table.Notes)
	}
}

// TestBugsTableUnavailable は、件数が無い・取れなかった集計 JSON でもレポートを止めず、表の場所にその旨を書くこと。
// 対照として、件数のある集計 JSON では同じ場所に表が出ることを同じテストで確かめる。
func TestBugsTableUnavailable(t *testing.T) {
	blocks, err := Build(i18n.JA, bugsReport(t, bugsSample), bugsContent(t))
	if err != nil {
		t.Fatal(err)
	}
	if b := blockAfter(t, blocks, "欠けていた要素ごとの bug"); b.Kind != TableKind {
		t.Fatalf("前提が崩れています: 件数のある集計 JSON で表が出ない: %+v", b)
	}
	for _, c := range []struct{ bugs, want string }{
		{"", "looptrack issue usage report --json で集計を取り直す"},
		{`{"error":"サーバに届きません"}`, "取れませんでした: サーバに届きません"},
		{`"x"`, "取れませんでした: -"},
	} {
		blocks, err := Build(i18n.JA, bugsReport(t, c.bugs), bugsContent(t))
		if err != nil {
			t.Fatalf("%q: 止まった: %v", c.bugs, err)
		}
		b := blockAfter(t, blocks, "欠けていた要素ごとの bug")
		if b.Kind != Paragraph || !strings.Contains(b.Text, c.want) {
			t.Errorf("%q: 表の場所 = %+v", c.bugs, b)
		}
	}
}

// TestBugsTableDefaultPlacement は、本文に auto が 1 つも無いとき、件数のある集計 JSON にだけ表を入れること
// （サーバの集計をそのまま使う集計 JSON では、以前と同じ数表だけが入る）。
func TestBugsTableDefaultPlacement(t *testing.T) {
	content := obj{"title": "T", "sections": []any{obj{"heading": "1. 全体サマリー"}, obj{"heading": "2. データの限界"}}}
	blocks, err := Build(i18n.JA, bugsReport(t, bugsSample), content)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(headings(blocks), "欠けていた要素ごとの bug") {
		t.Errorf("件数のある集計 JSON で表が入らない: %v", headings(blocks))
	}
	blocks, err = Build(i18n.JA, bugsReport(t, ""), content)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(headings(blocks), "欠けていた要素ごとの bug") {
		t.Errorf("件数の無い集計 JSON に表が入った: %v", headings(blocks))
	}
}

// TestBugsTableEnglish は、英語のレポートでも同じ表を作ること（訳の抜けを見る）。
func TestBugsTableEnglish(t *testing.T) {
	heading, tb, err := AutoTable(i18n.EN, bugsReport(t, bugsSample), BugsTable, nil)
	if err != nil || heading != "Bugs by missing element" || tb.Cell(8, 0) != "(no element label)" {
		t.Errorf("英語: %q %v %v", heading, cells(tb, 8), err)
	}
}
