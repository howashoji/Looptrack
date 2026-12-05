package service

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/mdformat"
)

func applyPatch(doc *mdformat.Document, patch Patch) ([]string, error) {
	var changed []string
	scalar := func(key string, v *string) error {
		if v == nil {
			return nil
		}
		if strings.ContainsAny(*v, "\r\n") {
			return errm(Invalid, "invalid_argument", i18n.M("service.err.invalid.newline_in_field", "field", key))
		}
		domain.SetField(doc, key, strings.TrimSpace(*v))
		changed = append(changed, key)
		return nil
	}
	list := func(key string, v *[]string) error {
		if v == nil {
			return nil
		}
		cleaned, err := cleanList(key, *v)
		if err != nil {
			return err
		}
		domain.SetList(doc, key, cleaned)
		changed = append(changed, key)
		return nil
	}
	for _, err := range []error{
		scalar("title", patch.Title), scalar("type", patch.Type), scalar("priority", patch.Priority), scalar("parent", patch.Parent),
		list("labels", patch.Labels), list("blocked_by", patch.BlockedBy), list("traces", patch.Traces), list("refs", patch.Refs),
	} {
		if err != nil {
			return nil, err
		}
	}
	return changed, nil
}

// cleanList はリスト項目の値を、ファイルに書いて読み戻したときと同じ形にする（前後の空白を除き、空の値を捨てる）。
// カンマと改行は frontmatter の 1 行リストを壊すため拒否する。
// ID の項目（blocked_by / traces / refs）は途中に空白を含む値も拒否する（"A B" を 1 要素で保存すると
// 逆引き・ready の判定に出ない。分割せずに拒否するのはカンマと同じ扱いにするため。理由は DESIGN.md §2-3）。
func cleanList(name string, values []string) ([]string, error) {
	out := []string{}
	for _, v := range values {
		if strings.ContainsAny(v, ",\r\n") {
			return nil, errm(Invalid, "invalid_argument", i18n.M("service.err.invalid.value_comma", "name", name, "value", strconv.Quote(v)))
		}
		if v = strings.TrimSpace(v); v == "" {
			continue
		}
		if domain.IsIDListField(name) && domain.HasSpace(v) {
			return nil, errm(Invalid, "invalid_argument", i18n.M("service.err.invalid.value_space_array", "name", name, "value", strconv.Quote(v), "example", quotedFields(v)))
		}
		out = append(out, v)
	}
	return out, nil
}

// quotedFields は "A B" を ["A", "B"] の表記にする（エラー文の例示用）。
func quotedFields(v string) string {
	var q []string
	for _, p := range strings.Fields(v) {
		q = append(q, fmt.Sprintf("%q", p))
	}
	return "[" + strings.Join(q, ", ") + "]"
}

// checkSpacedIDs は全文の更新で ID の項目に新しく入った「空白を含む値」を拒否する。
// 既に入っている値（補正前の旧データ）は、本文だけを直す更新を妨げないよう通す（補正は looptrack repair-lists）。
func checkSpacedIDs(cur, next *mdformat.Document) error {
	for _, key := range domain.IDListFields {
		f := next.Field(key)
		if f == nil || !f.IsList {
			continue
		}
		var old []string
		if g := cur.Field(key); g != nil {
			old = g.List
		}
		for _, v := range f.List {
			if domain.HasSpace(v) && !slices.Contains(old, v) {
				return errm(Invalid, "invalid_argument", i18n.M("service.err.invalid.value_space_csv", "key", key, "value", strconv.Quote(v), "example", key+": ["+strings.Join(strings.Fields(v), ", ")+"]"))
			}
		}
	}
	return nil
}

// checkMarkdown は全文での更新を検査し、新しい Document を返す。
func checkMarkdown(cur *mdformat.Document, text string) (*mdformat.Document, error) {
	next, err := mdformat.Parse(text)
	if err != nil {
		return nil, errm(Invalid, "invalid_markdown", i18n.M("service.err.invalid.markdown_parse", "reason", err))
	}
	a, b := domain.FromDocument(cur), domain.FromDocument(next)
	for _, k := range []struct{ key, old, new string }{{"id", a.ID, b.ID}, {"created", a.Created, b.Created}, {"status", a.Status, b.Status}} {
		if k.old != k.new {
			// status のときだけ案内の 1 文が付く。文面を組み立てる場所は相手の言語を知らないので、
			// 文字列をつなぐのではなく ID を分ける（ID は必ずリテラルで渡す）。
			if k.key == "status" {
				return nil, errm(Rejected, "immutable_field", i18n.M("service.err.immutable.field_status", "field", k.key, "old", k.old, "new", k.new))
			}
			return nil, errm(Rejected, "immutable_field", i18n.M("service.err.immutable.field", "field", k.key, "old", k.old, "new", k.new))
		}
	}
	if err := checkSpacedIDs(cur, next); err != nil {
		return nil, err
	}
	if cur.HasCommentSection != next.HasCommentSection || !samePreamble(cur.Preamble, next.Preamble) || !commentsPrefix(cur.Comments, next.Comments) {
		return nil, errm(Rejected, "comments_changed", i18n.M("service.err.comments_changed"))
	}
	// 作業コピーを取った後に追記されたコメントは、サーバのものを残す（push --rebase でコメントの取り込みを不要にする）
	if len(next.Comments) < len(cur.Comments) {
		next.Comments = append([]mdformat.Comment(nil), cur.Comments...)
		next.TrailNL = cur.TrailNL
	}
	return next, nil
}

func samePreamble(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// commentsPrefix は next が cur の先頭部分（既存コメントを書き換えず、減らしてもいない古い写し）か。
func commentsPrefix(cur, next []mdformat.Comment) bool {
	if len(next) > len(cur) {
		return false
	}
	for i := range next {
		if cur[i] != next[i] {
			return false
		}
	}
	return true
}

// diffFields は変更された frontmatter のキーと本文の変更を列挙する（イベントの記録用）。
func diffFields(a, b *mdformat.Document) []string {
	var out []string
	seen := map[string]bool{}
	for _, f := range b.Front {
		seen[f.Key] = true
		if g := a.Field(f.Key); g == nil || mdformat.Render(&mdformat.Document{Front: []mdformat.Field{*g}}) != mdformat.Render(&mdformat.Document{Front: []mdformat.Field{f}}) {
			out = append(out, f.Key)
		}
	}
	for _, f := range a.Front {
		if !seen[f.Key] {
			out = append(out, f.Key)
		}
	}
	if a.BodyMain != b.BodyMain || a.GapNL != b.GapNL || a.TrailNL != b.TrailNL {
		out = append(out, "body")
	}
	return out
}
