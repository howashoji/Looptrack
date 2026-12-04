-- 判断の依頼の回答に経路 prompt を足す（AI の質問のツールで利用者が選んだ答えを hook が送る経路。docs/server/DESIGN.md の判断の依頼の節）。
-- 0021 の CHECK（chk_decision_request_events_via）を外し、prompt を足して同じ名前で付け直す。表は追記専用のまま（deploy/grants.sql は変えない）。
-- 依頼の表（decision_requests）の経路は変えない。prompt は回答だけの経路で、依頼は出さない。
ALTER TABLE decision_request_events DROP CHECK chk_decision_request_events_via;
ALTER TABLE decision_request_events ADD CONSTRAINT chk_decision_request_events_via CHECK (via IN ('cli', 'web', 'mcp', 'api', 'admin', 'prompt'));
