-- 0022_decision_request_stages.sql（MySQL）の SQLite 版。列・NULL 可否・制約は MySQL 版と 1 対 1 で書き写す（列の説明は MySQL 版の COMMENT）。
-- SQLite の ADD COLUMN は表に名前つきの制約を足せないが、列の制約としての CHECK は付けられる（既存の行にも当てて確かめる）。
-- そこで chk_decision_requests_stage は stage の列の制約として付け、表を作り直さない（0019・0020 のように子の表を写し直さずに済む）。
-- 列を足すだけなので追記専用のトリガはそのまま効く。
ALTER TABLE decision_requests ADD COLUMN stage TEXT NOT NULL DEFAULT '' CONSTRAINT chk_decision_requests_stage CHECK (stage IN ('', 'solution', 'design', 'plan'));
ALTER TABLE decision_requests ADD COLUMN approve_choice INTEGER NULL;
