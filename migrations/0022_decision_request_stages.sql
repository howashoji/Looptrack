-- 判断の依頼に、どの段の承認か（stage）と、どの選択肢が承認に当たるか（approve_choice）を足す。
-- 工程の段階をサーバが記録から導くとき、問いの文を解析せずに承認の段と承認の回答を見分けるために持つ。
-- 列を足す前の行は stage が空文字、approve_choice が NULL になり、段の証跡には数えない。
-- approve_choice は 1 から数える選択肢の番号で、kind approval のとき必須・decision のとき NULL（検査は domain の DecisionInput）。
-- 表は追記専用のまま（deploy/grants.sql は変えない。列を足しても SELECT・INSERT の権限で足りる）。
ALTER TABLE decision_requests
  ADD COLUMN stage VARCHAR(16) NOT NULL DEFAULT '' COMMENT '承認する段: 空 / solution / design / plan' AFTER kind,
  ADD COLUMN approve_choice INT UNSIGNED NULL COMMENT '承認に当たる選択肢の番号（approval のとき必須）' AFTER recommended,
  ADD CONSTRAINT chk_decision_requests_stage CHECK (stage IN ('', 'solution', 'design', 'plan'));
