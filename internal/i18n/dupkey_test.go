package i18n

import (
	"encoding/json"
	"strings"
	"testing"
)

// duplicateKeys は JSON のオブジェクトの最上位で 2 回以上出るキーを返す。
// 通常の Unmarshal は後の値で黙って上書きするので、トークンで数える。
func duplicateKeys(b []byte) ([]string, error) {
	dec := json.NewDecoder(strings.NewReader(string(b)))
	if _, err := dec.Token(); err != nil { // '{'
		return nil, err
	}
	seen := map[string]int{}
	var dups []string
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		k := kt.(string)
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return nil, err
		}
		seen[k]++
		if seen[k] == 2 {
			dups = append(dups, k)
		}
	}
	return dups, nil
}

// 対訳表に同じキーが 2 つあると、片方の文面が黙って消えて別の画面に誤った説明が出る。
func TestCatalogHasNoDuplicateKeys(t *testing.T) {
	// 対照: 重複を含む入力で検出が起きること。ここが通らなければ下の確認は何も保証しない。
	got, err := duplicateKeys([]byte(`{"a":"1","b":"2","a":"3"}`))
	if err != nil || len(got) != 1 || got[0] != "a" {
		t.Fatalf("前提が崩れています: 重複の検出が働いていません: got=%v err=%v", got, err)
	}
	if got, _ := duplicateKeys([]byte(`{"a":"1","b":"2"}`)); len(got) != 0 {
		t.Fatalf("前提が崩れています: 重複の無い入力で検出されました: %v", got)
	}

	for name, b := range map[string][]byte{"ja.json": jaJSON, "en.json": enJSON} {
		dups, err := duplicateKeys(b)
		if err != nil {
			t.Fatalf("%s を読めません: %v", name, err)
		}
		if len(dups) > 0 {
			t.Errorf("%s に重複するキーがあります（別の引数の説明は別のキーにする）: %v", name, dups)
		}
	}
}
