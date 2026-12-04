-- 0026_decision_prompt_answers.sql（MySQL）の SQLite 版。列・NULL 可否・制約は MySQL 版と 1 対 1 で書き写す（列の説明は 0021 の MySQL 版の COMMENT）。
-- SQLite は CHECK を付け替えられないので、経路に prompt を足すために decision_request_events を作り直す（0020 と同じ手順）。
-- この表を外部キーで指す表は無い。新しい表へ写してから古い表を消し、名前を戻す。表を消すとトリガも消えるので、名前を戻した後に作り直す。行と id はそのまま残る。
CREATE TABLE decision_request_events_new (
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
  CONSTRAINT chk_decision_request_events_via CHECK (via IN ('cli', 'web', 'mcp', 'api', 'admin', 'prompt'))
);
INSERT INTO decision_request_events_new (id, request_id, project_id, action, choice, note, actor_user_id, actor_machine, actor_session, token_id, via, created_at)
SELECT id, request_id, project_id, action, choice, note, actor_user_id, actor_machine, actor_session, token_id, via, created_at FROM decision_request_events;

DROP TABLE decision_request_events;
ALTER TABLE decision_request_events_new RENAME TO decision_request_events;

CREATE TRIGGER trg_decision_request_events_no_update BEFORE UPDATE ON decision_request_events WHEN NOT EXISTS (SELECT 1 FROM append_only_unlock) BEGIN SELECT RAISE(ABORT, 'append-only: decision_request_events は書き換えられません'); END;
CREATE TRIGGER trg_decision_request_events_no_delete BEFORE DELETE ON decision_request_events WHEN NOT EXISTS (SELECT 1 FROM append_only_unlock) BEGIN SELECT RAISE(ABORT, 'append-only: decision_request_events は削除できません'); END;
