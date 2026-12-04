package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 会話記録の検査は、添付が生きて指す本体を「どこからも指されない」と数えない（collectOrphans の相手側の規則。
// 添付の側からの向きは TestRepairAttachmentsKeepsTranscriptBodiesInSharedRoot）。
// 対照: 同じ置き場のどこからも指されない本体は数える。
func TestCheckTranscriptsSkipsBodiesOfLiveAttachments(t *testing.T) {
	e := newAttachEnv(t)
	e.s.TranscriptDir = filepath.Join(t.TempDir(), "transcripts")
	at := e.mustAttach(e.editor, e.issue, "keep.txt", "attachment body")
	// 添付の本体を会話記録の置き場にも写す（以前の設定で書かれた本体が残っている形）
	b, err := os.ReadFile(AttachmentBodyPath(e.s.AttachDir, at.SHA256))
	if err != nil {
		t.Fatal(err)
	}
	copied := TranscriptBodyPath(e.s.TranscriptDir, at.SHA256)
	if err := os.MkdirAll(filepath.Dir(copied), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(copied, b, 0o600); err != nil {
		t.Fatal(err)
	}
	ageBody(t, copied)
	orphan := putOldOrphan(t, e.s.TranscriptDir, strings.Repeat("4d", 32))

	tc, err := e.s.CheckTranscripts(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(tc.Orphans) != 1 || tc.Orphans[0].Path != orphan {
		t.Errorf("会話記録の検査が添付の本体を「どこからも指されない」と数えた（対照の本体 %s）: %+v", orphan, tc.Orphans)
	}
}
