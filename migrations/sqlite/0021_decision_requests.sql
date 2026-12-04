-- 0021_decision_requests.sql（MySQL）の SQLite 版。表・列・NULL 可否・索引・制約は MySQL 版と 1 対 1 で書き写す（列の説明は MySQL 版の COMMENT）。
-- 3 つの表の追記専用はトリガで守る（MySQL はアプリ用ユーザーの権限で守る）。
CREATE TABLE decision_requests (
  id                INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
  project_id        INTEGER NOT NULL,
  issue_id          INTEGER NOT NULL,
  kind              TEXT    NOT NULL,
  question          TEXT    NOT NULL,
  options           TEXT    NOT NULL,
  recommended       INTEGER NOT NULL,
  rationale         TEXT    NOT NULL,
  blocking_session  TEXT    NOT NULL DEFAULT '',
  on_timeout        TEXT    NOT NULL,
  expires_at        DATETIME NULL,
  answerer_user_id  INTEGER NOT NULL,
  requester_user_id INTEGER NOT NULL,
  requester_machine TEXT    NOT NULL DEFAULT '',
  requester_session TEXT    NOT NULL DEFAULT '',
  token_id          INTEGER NULL,
  via               TEXT    NOT NULL,
  created_at        DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000'),
  CONSTRAINT fk_decision_requests_project FOREIGN KEY (project_id) REFERENCES projects (id),
  CONSTRAINT fk_decision_requests_issue FOREIGN KEY (issue_id) REFERENCES issues (id),
  CONSTRAINT fk_decision_requests_answerer FOREIGN KEY (answerer_user_id) REFERENCES users (id),
  CONSTRAINT fk_decision_requests_requester FOREIGN KEY (requester_user_id) REFERENCES users (id),
  CONSTRAINT chk_decision_requests_kind CHECK (kind IN ('decision', 'approval')),
  CONSTRAINT chk_decision_requests_on_timeout CHECK (on_timeout IN ('wait', 'recommended')),
  CONSTRAINT chk_decision_requests_via CHECK (via IN ('cli', 'web', 'mcp', 'api', 'admin'))
);
CREATE INDEX k_decision_requests_project ON decision_requests (project_id, id);
CREATE INDEX k_decision_requests_issue ON decision_requests (project_id, issue_id, id);
CREATE INDEX k_decision_requests_answerer ON decision_requests (project_id, answerer_user_id, id);
CREATE INDEX k_decision_requests_requester ON decision_requests (project_id, requester_user_id, requester_session, id);

CREATE TABLE decision_request_events (
  id            INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
  request_id    INTEGER NOT NULL,
  project_id    INTEGER NOT NULL,
  action        TEXT    NOT NULL,
  choice        INTEGER NULL,
  note          TEXT    NOT NULL,
  actor_user_id INTEGER NOT NULL,
  actor_machine TEXT    NOT NULL DEFAULT '',
  actor_session TEXT    NOT NULL DEFAULT '',
  token_id      INTEGER NULL,
  via           TEXT    NOT NULL,
  created_at    DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000'),
  CONSTRAINT uk_decision_request_events_request UNIQUE (request_id),
  CONSTRAINT fk_decision_request_events_request FOREIGN KEY (request_id) REFERENCES decision_requests (id),
  CONSTRAINT fk_decision_request_events_project FOREIGN KEY (project_id) REFERENCES projects (id),
  CONSTRAINT fk_decision_request_events_actor FOREIGN KEY (actor_user_id) REFERENCES users (id),
  CONSTRAINT chk_decision_request_events_action CHECK (action IN ('answer', 'withdraw')),
  CONSTRAINT chk_decision_request_events_choice CHECK (action <> 'withdraw' OR choice IS NULL),
  CONSTRAINT chk_decision_request_events_via CHECK (via IN ('cli', 'web', 'mcp', 'api', 'admin'))
);

CREATE TABLE decision_request_receipts (
  request_id INTEGER NOT NULL,
  user_id    INTEGER NOT NULL,
  session_id TEXT    NOT NULL DEFAULT '',
  kind       TEXT    NOT NULL,
  created_at DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000'),
  PRIMARY KEY (request_id, user_id, session_id, kind),
  CONSTRAINT fk_decision_request_receipts_request FOREIGN KEY (request_id) REFERENCES decision_requests (id),
  CONSTRAINT fk_decision_request_receipts_user FOREIGN KEY (user_id) REFERENCES users (id),
  CONSTRAINT chk_decision_request_receipts_kind CHECK (kind IN ('deliver', 'expire'))
);
CREATE INDEX k_decision_request_receipts_user ON decision_request_receipts (user_id, session_id);

CREATE TRIGGER trg_decision_requests_no_update BEFORE UPDATE ON decision_requests WHEN NOT EXISTS (SELECT 1 FROM append_only_unlock) BEGIN SELECT RAISE(ABORT, 'append-only: decision_requests は書き換えられません'); END;
CREATE TRIGGER trg_decision_requests_no_delete BEFORE DELETE ON decision_requests WHEN NOT EXISTS (SELECT 1 FROM append_only_unlock) BEGIN SELECT RAISE(ABORT, 'append-only: decision_requests は削除できません'); END;
CREATE TRIGGER trg_decision_request_events_no_update BEFORE UPDATE ON decision_request_events WHEN NOT EXISTS (SELECT 1 FROM append_only_unlock) BEGIN SELECT RAISE(ABORT, 'append-only: decision_request_events は書き換えられません'); END;
CREATE TRIGGER trg_decision_request_events_no_delete BEFORE DELETE ON decision_request_events WHEN NOT EXISTS (SELECT 1 FROM append_only_unlock) BEGIN SELECT RAISE(ABORT, 'append-only: decision_request_events は削除できません'); END;
CREATE TRIGGER trg_decision_request_receipts_no_update BEFORE UPDATE ON decision_request_receipts WHEN NOT EXISTS (SELECT 1 FROM append_only_unlock) BEGIN SELECT RAISE(ABORT, 'append-only: decision_request_receipts は書き換えられません'); END;
CREATE TRIGGER trg_decision_request_receipts_no_delete BEFORE DELETE ON decision_request_receipts WHEN NOT EXISTS (SELECT 1 FROM append_only_unlock) BEGIN SELECT RAISE(ABORT, 'append-only: decision_request_receipts は削除できません'); END;
