package cli

import (
	"strings"

	"github.com/howashoji/looptrack/internal/client/jsonorder"
)

// cmdBaseline は baseline（v1 の記録から出す基準値。実験的）。集計も表示用の文もサーバが作る
// （GET /projects/{slug}/baseline。--from は含み --to は含まない。省略すると直近の完了した 4 週）。
func cmdBaseline(c *Ctx, v *Values) error {
	cl, err := c.usageAPI()
	if err != nil {
		return err
	}
	q := query{}
	if !v.Bool("json") {
		q.add("format", "md")
	}
	q.addIf("from", v.Str("date_from"))
	q.addIf("to", v.Str("date_to"))
	path := "/baseline"
	if s := q.encode(); s != "" {
		path += "?" + s
	}
	path, err = c.ProjectPath(path)
	if err != nil {
		return err
	}
	res, err := cl.Get(path)
	if err != nil {
		return err
	}
	if v.Bool("json") {
		c.PrintJSON(res)
		return nil
	}
	c.Println(strings.TrimRight(jsonorder.Str(res), "\n"))
	return nil
}
