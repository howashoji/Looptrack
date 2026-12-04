-- 0025_decision_notifications.sql（MySQL）の SQLite 版。列・NULL 可否・制約は MySQL 版と 1 対 1 で書き写す（列の説明は MySQL 版の COMMENT）。
-- decision_notifications は追記専用なので、ほかの追記専用の表と同じトリガで書き換えと削除を止める。
CREATE TABLE user_notify_webhooks (
  user_id    INTEGER NOT NULL PRIMARY KEY,
  url        TEXT    NOT NULL,
  updated_at DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000'),
  CONSTRAINT fk_user_notify_webhooks_user FOREIGN KEY (user_id) REFERENCES users (id)
);

CREATE TABLE decision_notifications (
  id         INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
  request_id INTEGER NOT NULL,
  user_id    INTEGER NOT NULL,
  host       TEXT    NOT NULL DEFAULT '',
  status     TEXT    NOT NULL,
  detail     TEXT    NOT NULL DEFAULT '',
  created_at DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000'),
  CONSTRAINT uk_decision_notifications_request_user UNIQUE (request_id, user_id),
  CONSTRAINT fk_decision_notifications_request FOREIGN KEY (request_id) REFERENCES decision_requests (id),
  CONSTRAINT fk_decision_notifications_user FOREIGN KEY (user_id) REFERENCES users (id),
  CONSTRAINT chk_decision_notifications_status CHECK (status IN ('sent', 'failed'))
);
CREATE INDEX k_decision_notifications_user ON decision_notifications (user_id, id);

CREATE TRIGGER trg_decision_notifications_no_update BEFORE UPDATE ON decision_notifications WHEN NOT EXISTS (SELECT 1 FROM append_only_unlock) BEGIN SELECT RAISE(ABORT, 'append-only: decision_notifications は書き換えられません'); END;
CREATE TRIGGER trg_decision_notifications_no_delete BEFORE DELETE ON decision_notifications WHEN NOT EXISTS (SELECT 1 FROM append_only_unlock) BEGIN SELECT RAISE(ABORT, 'append-only: decision_notifications は削除できません'); END;
