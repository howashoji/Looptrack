package cli

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/howashoji/looptrack/internal/client/api"
	"github.com/howashoji/looptrack/internal/client/jsonorder"
	"github.com/howashoji/looptrack/internal/i18n"
)

// cmdStages は issue stages <ID>（イシューの工程の段階）。段の判定はサーバの 1 か所で、ここでは応答を描くだけ。
// 段ごとに通ったか・いまの段・到達した段・根拠（表の名前と行の ID）を出す。--json は応答をそのまま出す。
func cmdStages(c *Ctx, v *Values) error {
	cl, err := c.RequireAPI("")
	if err != nil {
		return err
	}
	path, err := c.issuePath(v.Str("id"), "/stages")
	if err != nil {
		return err
	}
	raw, err := cl.Get(path)
	if err != nil {
		var ae *api.Error
		if errors.As(err, &ae) && ae.Status == http.StatusNotFound && ae.Code == "unknown_api" {
			return i18n.Errorf("cli.err.stages.unsupported")
		}
		return err
	}
	if v.Bool("json") {
		c.PrintJSON(raw)
		return nil
	}
	res := asObject(raw)
	for _, k := range []string{"id", "flow", "stages"} {
		if _, err := must(res, k); err != nil {
			return err
		}
	}
	id := getStr(res, "id", "")
	flow := getStr(res, "flow", "")
	if flow == "" {
		c.Println(i18n.T(c.Lang, "cli.stages.no_flow", "id", id))
		return nil
	}
	source := getStr(res, "flow_source", "")
	switch source {
	case "type":
		source = i18n.T(c.Lang, "cli.stages.source.type")
	case "label":
		source = i18n.T(c.Lang, "cli.stages.source.label")
	}
	c.Println(i18n.T(c.Lang, "cli.stages.heading", "id", id, "flow", flow, "source", orDash(source),
		"current", orDash(getStr(res, "current", "")), "reached", orDash(getStr(res, "reached", ""))))
	loc := timelinePostLoc(c.Lang, "")
	for _, st := range objects(get(res, "stages", nil)) {
		key := getStr(st, "key", "")
		switch {
		case !jsonorder.Truthy(get(st, "available", nil)):
			c.Println(i18n.T(c.Lang, "cli.stages.unavailable", "key", key))
		case jsonorder.Truthy(get(st, "passed", nil)):
			c.Println(i18n.T(c.Lang, "cli.stages.passed", "key", key))
		default:
			c.Println(i18n.T(c.Lang, "cli.stages.not_passed", "key", key))
		}
		for _, ev := range objects(get(st, "evidence", nil)) {
			eid, _ := jsonorder.Float(get(ev, "id", nil))
			args := []any{"table", getStr(ev, "table", ""), "eid", strconv.FormatInt(int64(eid), 10),
				"via", orDash(getStr(ev, "via", "")), "at", leaseTime(getStr(ev, "at", ""), loc)}
			if jsonorder.Truthy(get(ev, "self_reported", nil)) {
				c.Println(i18n.T(c.Lang, "cli.stages.evidence.self_reported", args...))
			} else {
				c.Println(i18n.T(c.Lang, "cli.stages.evidence", args...))
			}
		}
	}
	return nil
}
