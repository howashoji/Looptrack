package service

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

// transcriptScan はチャンクの中身の検査の結果（件数と行番号と規則の語だけ。値は持たない）。
type transcriptScan struct {
	lines         int64
	unreadable    int
	unreadableAt  []int
	secrets       int // 当たった値（text は行）の数
	secretLines   int // 当たった行の数
	secretAt      []int
	secretLabels  map[string]bool
	wholeNotValid bool // json: ファイル全体が 1 つの JSON として読めない
}

func (sc *transcriptScan) badLine(n int) {
	sc.unreadable++
	if len(sc.unreadableAt) < maxTranscriptReportLines {
		sc.unreadableAt = append(sc.unreadableAt, n)
	}
}

func (sc *transcriptScan) secretLine(n, hits int, labels []string) {
	sc.secrets += hits
	sc.secretLines++
	if len(sc.secretAt) < maxTranscriptReportLines {
		sc.secretAt = append(sc.secretAt, n)
	}
	if sc.secretLabels == nil {
		sc.secretLabels = map[string]bool{}
	}
	for _, l := range labels {
		sc.secretLabels[l] = true
	}
}

// jsonSecretHits は JSON の値 1 つ（読めることは確かめてあること）の、文字列の値ごととキーごとに domain.FindSecret を当て、
// 当たった数と規則の語を返す。重複したキーも 1 つずつ見る（オブジェクトに読み込むと後の値で前の値が消えるので、字句で歩く）。
func jsonSecretHits(doc []byte) (int, []string) {
	dec := json.NewDecoder(bytes.NewReader(doc))
	dec.UseNumber()
	hits := 0
	seen := map[string]bool{}
	var labels []string
	for {
		tok, err := dec.Token()
		if err != nil {
			break // io.EOF（読めることは呼ぶ側が json.Valid で確かめている）
		}
		str, ok := tok.(string)
		if !ok {
			continue
		}
		if f, hit := domain.FindSecret(str); hit {
			hits++
			if !seen[f.Label] {
				seen[f.Label] = true
				labels = append(labels, f.Label)
			}
		}
	}
	return hits, labels
}

// scanTranscriptContent はチャンクの中身（伸ばした後）を種類ごとに検査する。
func scanTranscriptContent(kind string, data []byte) transcriptScan {
	var sc transcriptScan
	switch kind {
	case store.TranscriptFileJSONL:
		rest := data
		for n := 1; len(rest) > 0; n++ {
			sc.lines++
			line := rest
			if i := bytes.IndexByte(rest, '\n'); i >= 0 {
				line, rest = rest[:i], rest[i+1:]
			} else {
				rest = nil
				sc.badLine(n) // 改行で終わらない最後の行（書きかけ）は送らない約束（§9-8 の変換の 1）
				continue
			}
			if !json.Valid(line) {
				sc.badLine(n)
				continue
			}
			if hits, labels := jsonSecretHits(line); hits > 0 {
				sc.secretLine(n, hits, labels)
			}
		}
	case store.TranscriptFileJSON:
		sc.lines = 1
		if !json.Valid(data) {
			sc.wholeNotValid = true
			sc.badLine(1)
			break
		}
		if hits, labels := jsonSecretHits(data); hits > 0 {
			sc.secretLine(1, hits, labels)
		}
	case store.TranscriptFileText:
		sc.lines = int64(bytes.Count(data, []byte("\n")))
		if len(data) > 0 && data[len(data)-1] != '\n' {
			sc.lines++
		}
		if f, hit := domain.FindSecret(string(data)); hit {
			// 件数は秘密の当たった行の数（規則が行をまたぐもの（鍵の塊）は 1 件として数える）
			hits, at := 0, []int{}
			for i, l := range strings.Split(string(data), "\n") {
				if _, h := domain.FindSecret(l); h {
					hits++
					if len(at) < maxTranscriptReportLines {
						at = append(at, i+1)
					}
				}
			}
			if hits == 0 {
				hits, at = 1, []int{f.Line}
			}
			sc.secrets, sc.secretLines, sc.secretAt, sc.secretLabels = hits, hits, at, map[string]bool{f.Label: true}
		}
	}
	return sc
}

func joinLines(at []int, total int) string {
	parts := make([]string, len(at))
	for i, n := range at {
		parts[i] = strconv.Itoa(n)
	}
	s := strings.Join(parts, ", ")
	if total > len(at) {
		s += ", …"
	}
	return s
}

// rejectScan は検査の結果を拒否にする（外れていなければ nil）。読めない行を先に見る。
func rejectScan(fileKey string, sc transcriptScan) error {
	if sc.wholeNotValid {
		return errm(Rejected, "transcript_unreadable", i18n.M("service.err.transcript.unreadable_json", "file", fileKey))
	}
	if sc.unreadable > 0 {
		return errm(Rejected, "transcript_unreadable", i18n.M("service.err.transcript.unreadable", "file", fileKey, "count", sc.unreadable,
			"lines", joinLines(sc.unreadableAt, sc.unreadable)))
	}
	if sc.secrets > 0 {
		labels := make([]string, 0, len(sc.secretLabels))
		for l := range sc.secretLabels {
			labels = append(labels, l)
		}
		sort.Strings(labels)
		return errm(Rejected, "transcript_secret", i18n.M("service.err.transcript.secret", "file", fileKey, "count", sc.secrets,
			"lines", joinLines(sc.secretAt, sc.secretLines), "labels", strings.Join(labels, ", ")))
	}
	return nil
}

// maxStoredChunk は置く本体（gzip ならその形）の大きさの上限。伸ばした後の上限 maxChunk に、
// 圧縮できない中身を gzip にしたときの増分（deflate の格納ブロックの見出しと gzip の頭と尾）の余裕を足す。
func maxStoredChunk(encoding string, maxChunk int64) int64 {
	if encoding == store.TranscriptEncodingGzip {
		return maxChunk + maxChunk/1024 + 1024
	}
	return maxChunk
}

// readChunkContent は一時ファイルの本体を伸ばして読む（伸ばした大きさが maxChunk を超えたら 413、gzip として読めなければ 422）。
func readChunkContent(tmp, encoding string, maxChunk int64) ([]byte, error) {
	f, err := os.Open(tmp)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var r io.Reader = f
	if encoding == store.TranscriptEncodingGzip {
		zr, err := gzip.NewReader(f)
		if err != nil {
			return nil, errm(Rejected, "transcript_unreadable", i18n.M("service.err.transcript.gzip"))
		}
		defer zr.Close()
		r = zr
	}
	data, err := io.ReadAll(io.LimitReader(r, maxChunk+1))
	if err != nil {
		if encoding == store.TranscriptEncodingGzip {
			return nil, errm(Rejected, "transcript_unreadable", i18n.M("service.err.transcript.gzip"))
		}
		return nil, err
	}
	if int64(len(data)) > maxChunk {
		return nil, errTranscriptTooLarge(maxChunk)
	}
	return data, nil
}

func errTranscriptTooLarge(max int64) *Error {
	return errm(TooLarge, "transcript_too_large", i18n.M("service.err.transcript.too_large", "limit", max))
}

func seqConflict(id, current, given int64) *Error {
	e := errm(Conflict, "transcript_seq", i18n.M("service.err.transcript.seq", "id", id, "current", current, "given", given))
	e.CurrentSeq = &current
	return e
}

// errSeqTaken は追記のトランザクションの中で、同じ連番が先に入っていたこと（一意性の違反）を外に知らせる印。
var errSeqTaken = errors.New("transcript seq taken")
