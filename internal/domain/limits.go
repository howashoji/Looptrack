package domain

// DefaultTimezone は、時間帯を名乗る前のサーバが時刻を描いていた時間帯（IANA 名）。
// サーバ・CLI・集計が同じ名前を使う。
const DefaultTimezone = "Asia/Tokyo"

// MaxTimelineCommits は、コミットの出来事 1 回で受け取る（送る）コミットの数の上限。
// 超えた分は件数だけを 1 行で載せる。
const MaxTimelineCommits = 20
