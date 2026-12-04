-- 判断の依頼（AI のセッションが利用者に判断か承認を求め、回答が届くまでの記録）。
-- decision_requests は依頼の変わらない部分、decision_request_events は回答と取り下げ、decision_request_receipts は回答を届けた記録。
-- この 3 つは追記専用（SELECT・INSERT のみ。deploy/grants.sql）。いまの状態（待ち・回答済み・取り下げ）は出来事から引く。
-- 出来事は依頼ごとに 1 行まで（uk_decision_request_events_request）。回答と取り下げが競っても先に入った 1 行だけが残る。
-- 回答は choice が NULL でもよい（選択肢に無い答えを note だけで返す）。取り下げは choice を持たない。
-- 届いた記録の kind は、回答を届けた deliver と、答えが無いまま期限が切れたことを届けた expire を同じ主キーの中で分ける。
-- 期限切れは読む時点で判定し、行は書き換えない。
CREATE TABLE decision_requests (
  id                BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  project_id        BIGINT UNSIGNED NOT NULL,
  issue_id          BIGINT UNSIGNED NOT NULL COMMENT '止めているイシュー',
  kind              VARCHAR(16)     NOT NULL COMMENT 'decision / approval',
  question          TEXT            NOT NULL,
  options           JSON            NOT NULL COMMENT '選択肢の配列',
  recommended       INT UNSIGNED    NOT NULL COMMENT '推奨の選択肢の番号',
  rationale         TEXT            NOT NULL COMMENT '推奨の理由',
  blocking_session  VARCHAR(128)    NOT NULL DEFAULT '' COMMENT '回答を待って止まっている AI のセッション',
  on_timeout        VARCHAR(16)     NOT NULL COMMENT '期限を過ぎたとき: wait（待ち続ける）/ recommended（推奨で進む）',
  expires_at        DATETIME(6)     NULL COMMENT '期限（無ければ NULL）',
  answerer_user_id  BIGINT UNSIGNED NOT NULL COMMENT '答える利用者',
  requester_user_id BIGINT UNSIGNED NOT NULL,
  requester_machine VARCHAR(64)     NOT NULL DEFAULT '' COMMENT '出した端末のラベル',
  requester_session VARCHAR(128)    NOT NULL DEFAULT '' COMMENT '出した AI のセッション（X-Looptrack-Session。回答の届け先）',
  token_id          BIGINT UNSIGNED NULL,
  via               VARCHAR(16)     NOT NULL,
  created_at        DATETIME(6)     NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  KEY k_decision_requests_project (project_id, id),
  KEY k_decision_requests_issue (project_id, issue_id, id),
  KEY k_decision_requests_answerer (project_id, answerer_user_id, id),
  KEY k_decision_requests_requester (project_id, requester_user_id, requester_session, id),
  CONSTRAINT fk_decision_requests_project FOREIGN KEY (project_id) REFERENCES projects (id),
  CONSTRAINT fk_decision_requests_issue FOREIGN KEY (issue_id) REFERENCES issues (id),
  CONSTRAINT fk_decision_requests_answerer FOREIGN KEY (answerer_user_id) REFERENCES users (id),
  CONSTRAINT fk_decision_requests_requester FOREIGN KEY (requester_user_id) REFERENCES users (id),
  CONSTRAINT chk_decision_requests_kind CHECK (kind IN ('decision', 'approval')),
  CONSTRAINT chk_decision_requests_on_timeout CHECK (on_timeout IN ('wait', 'recommended')),
  CONSTRAINT chk_decision_requests_via CHECK (via IN ('cli', 'web', 'mcp', 'api', 'admin'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE decision_request_events (
  id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  request_id    BIGINT UNSIGNED NOT NULL,
  project_id    BIGINT UNSIGNED NOT NULL,
  action        VARCHAR(16)     NOT NULL COMMENT 'answer / withdraw',
  choice        INT UNSIGNED    NULL COMMENT '選んだ選択肢の番号（取り下げと、選択肢に無い答えは NULL）',
  note          TEXT            NOT NULL COMMENT '回答に添えた文か取り下げの理由',
  actor_user_id BIGINT UNSIGNED NOT NULL,
  actor_machine VARCHAR(64)     NOT NULL DEFAULT '' COMMENT '行った端末のラベル',
  actor_session VARCHAR(128)    NOT NULL DEFAULT '' COMMENT '行った AI のセッション（無ければ空文字）',
  token_id      BIGINT UNSIGNED NULL,
  via           VARCHAR(16)     NOT NULL,
  created_at    DATETIME(6)     NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  UNIQUE KEY uk_decision_request_events_request (request_id),
  CONSTRAINT fk_decision_request_events_request FOREIGN KEY (request_id) REFERENCES decision_requests (id),
  CONSTRAINT fk_decision_request_events_project FOREIGN KEY (project_id) REFERENCES projects (id),
  CONSTRAINT fk_decision_request_events_actor FOREIGN KEY (actor_user_id) REFERENCES users (id),
  CONSTRAINT chk_decision_request_events_action CHECK (action IN ('answer', 'withdraw')),
  CONSTRAINT chk_decision_request_events_choice CHECK (action <> 'withdraw' OR choice IS NULL),
  CONSTRAINT chk_decision_request_events_via CHECK (via IN ('cli', 'web', 'mcp', 'api', 'admin'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE decision_request_receipts (
  request_id BIGINT UNSIGNED NOT NULL,
  user_id    BIGINT UNSIGNED NOT NULL,
  session_id VARCHAR(128)    NOT NULL DEFAULT '' COMMENT '届いたセッション（無ければ空文字）',
  kind       VARCHAR(16)     NOT NULL COMMENT 'deliver / expire',
  created_at DATETIME(6)     NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (request_id, user_id, session_id, kind),
  KEY k_decision_request_receipts_user (user_id, session_id),
  CONSTRAINT fk_decision_request_receipts_request FOREIGN KEY (request_id) REFERENCES decision_requests (id),
  CONSTRAINT fk_decision_request_receipts_user FOREIGN KEY (user_id) REFERENCES users (id),
  CONSTRAINT chk_decision_request_receipts_kind CHECK (kind IN ('deliver', 'expire'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
