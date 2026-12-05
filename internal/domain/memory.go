package domain

// 記憶の種類（表の CHECK と同じ値）。
const (
	MemoryKindHandoff  = "handoff"
	MemoryKindDecision = "decision"
	MemoryKindCaveat   = "caveat"
)

// DefaultHandoffName は handoff の名前を省いたときの名前。
const DefaultHandoffName = "main"

// MemoryKinds は記憶の種類（並びは CLI の選択肢の順）。
var MemoryKinds = []string{MemoryKindHandoff, MemoryKindDecision, MemoryKindCaveat}
