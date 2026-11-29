package domain

import (
	"strings"

	"github.com/howashoji/looptrack/internal/i18n"
)

// 「先に赤・後に緑」の判定（DESIGN.md §9-3-4「着手時の赤」）。
// 赤の記録は issue_events kind verify_red で、通常の verify（kind verify）とは別に持つ。
// 直近の verify（require_on_close・require_evidence・next の表示）には混ぜない。
// 赤と緑はコマンドの文字列で結ぶ（本文のハッシュでは結ばない。受け入れ条件を直しても赤の記録は生きる）。

// DefaultRedFirstTypes は verify.red_first_types を省略したときの対象の型。
var DefaultRedFirstTypes = []string{"bug", "test"}

// VerifyRun は verify / verify_red の記録 1 件（判定に要る部分だけ）。古い順に並べて渡す。
type VerifyRun struct {
	Red     bool // kind verify_red（着手時の赤）
	Results []VerifyRunResult
}

// VerifyRunResult はコマンド 1 行の結果。
type VerifyRunResult struct {
	Command string
	Status  string // ok / fail / timeout / skipped
}

// RedStatus は赤として数える結果か（fail と timeout。skipped は実行していないので数えない）。
func RedStatus(status string) bool { return status == "fail" || status == "timeout" }

// RedFirstCommands は cmds（現在の節のコマンド）のうち、赤の記録で失敗した後に、通常の verify で成功したコマンドを
// cmds の順で返す。赤が緑より後にしか無いコマンドは数えない。runs は古い順。
func RedFirstCommands(cmds []string, runs []VerifyRun) []string {
	var out []string
	for _, c := range cmds {
		if redThenGreen(c, runs) {
			out = append(out, c)
		}
	}
	return out
}

func redThenGreen(command string, runs []VerifyRun) bool {
	red := false
	for _, r := range runs {
		for _, res := range r.Results {
			if res.Command != command {
				continue
			}
			if r.Red && RedStatus(res.Status) {
				red = true
			} else if !r.Red && red && res.Status == "ok" {
				return true
			}
		}
	}
	return false
}

// RedFirstTypes は対象の型（verify.red_first_types。省略時は DefaultRedFirstTypes）。
func (r *Rules) RedFirstTypes() []string {
	if r == nil || r.Verify == nil || len(r.Verify.RedFirstTypes) == 0 {
		return DefaultRedFirstTypes
	}
	return r.Verify.RedFirstTypes
}

// RequiresRedFirst は、型 typ のイシューを to にするとき「先に赤・後に緑」を求めるか（verify.require_red_first）。
// 対象の状態は verify.statuses（既定 Done だけ）と同じ。
func (r *Rules) RequiresRedFirst(to, typ string) bool {
	return r != nil && r.Verify != nil && r.Verify.RequireRedFirst && contains(r.Verify.Statuses, to) && contains(r.RedFirstTypes(), typ)
}

// RedFirstCheck は「先に赤・後に緑」の判定材料。
type RedFirstCheck struct {
	ID             string
	To             string
	Type           string
	HasCommands    bool // 本文に検証コマンドが 1 件以上ある
	Satisfied      bool // 現在の節のコマンドのうち 1 行以上が「先に赤・後に緑」
	Creating       bool // 起票（ID はまだ無い）
	OverrideReason string
}

// VerifyRedCommand は赤を記録するコマンド（looptrack issue verify <ID> --expect-fail）。
func VerifyRedCommand(id string) string { return VerifyCommand(id) + " --expect-fail" }

// CheckRedFirst は verify.require_red_first を判定する。対象外の型・状態・節の無いイシューは何も返さない。
// 違反は理由付きで上書きでき、上書きしたら Override（rule: verify_red_first_required）を返す。
func (r *Rules) CheckRedFirst(lang i18n.Lang, c RedFirstCheck) (*Override, *Violation) {
	if !r.RequiresRedFirst(c.To, c.Type) || !c.HasCommands || c.Satisfied {
		return nil, nil
	}
	if reason := strings.TrimSpace(c.OverrideReason); reason != "" {
		return &Override{Rule: "verify_red_first_required", Reason: reason}, nil
	}
	m := i18n.M("domain.rules.verify_red_first_required", "id", c.ID, "type", c.Type, "red", VerifyRedCommand(c.ID), "command", VerifyCommand(c.ID))
	if c.Creating {
		m = i18n.M("domain.rules.verify_red_first_required.create", "type", c.Type, "status", c.To)
	}
	v := violation(lang, "verify_red_first_required", "", nil, m)
	v.Overridable = true
	return nil, v
}
