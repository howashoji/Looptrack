package domain

import "regexp"

// transcriptVendorIDRe は会話記録のセッション ID（Claude の sessionId・Codex のスレッド ID）として受ける形。
// クライアントはこの形の ID をファイル名・glob・送る名前に使い、サーバは file_key の一部にする。
// 区切りと glob の文字（* ? [）を通さないので、パスに埋めても外へ出ない。
var transcriptVendorIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// ValidTranscriptVendorID は s が会話記録のセッション ID として使える形かを返す。
// クライアントが送るものをサーバが拒まないよう、両方がこれを使う。
func ValidTranscriptVendorID(s string) bool { return transcriptVendorIDRe.MatchString(s) }
