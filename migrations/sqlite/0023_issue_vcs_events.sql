-- 0023_issue_vcs_events.sql（MySQL）の SQLite 版。表・列・NULL 可否・索引・制約は MySQL 版と 1 対 1 で書き写す（列の説明は MySQL 版の COMMENT）。
-- 追記専用はトリガで守る（MySQL はアプリ用ユーザーの権限で守る）。
CREATE TABLE issue_vcs_events (
  id            INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
  project_id    INTEGER NOT NULL,
  issue_id      INTEGER NOT NULL,
  kind          TEXT    NOT NULL,
  host          TEXT    NOT NULL DEFAULT '',
  repo          TEXT    NOT NULL DEFAULT '',
  pr_number     INTEGER NULL,
  url           TEXT    NULL,
  head_sha      TEXT    NOT NULL DEFAULT '',
  merge_sha     TEXT    NOT NULL DEFAULT '',
  ci_state      TEXT    NULL,
  ci_detail     TEXT    NULL,
  source        TEXT    NOT NULL,
  link_by       TEXT    NOT NULL,
  observed_at   DATETIME NOT NULL,
  fact_key      TEXT    NOT NULL,
  actor_user_id INTEGER NOT NULL,
  token_id      INTEGER NULL,
  session_id    TEXT    NOT NULL DEFAULT '',
  via           TEXT    NOT NULL,
  created_at    DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000'),
  CONSTRAINT uk_issue_vcs_events_fact UNIQUE (issue_id, fact_key),
  CONSTRAINT fk_issue_vcs_events_project FOREIGN KEY (project_id) REFERENCES projects (id),
  CONSTRAINT fk_issue_vcs_events_issue FOREIGN KEY (issue_id) REFERENCES issues (id),
  CONSTRAINT fk_issue_vcs_events_actor FOREIGN KEY (actor_user_id) REFERENCES users (id),
  CONSTRAINT chk_issue_vcs_events_kind CHECK (kind IN ('pr_open', 'pr_merged', 'pr_closed', 'ci', 'merge')),
  CONSTRAINT chk_issue_vcs_events_ci_state CHECK (ci_state IN ('pending', 'success', 'failure')),
  CONSTRAINT chk_issue_vcs_events_source CHECK (source IN ('gh', 'git', 'manual')),
  CONSTRAINT chk_issue_vcs_events_link_by CHECK (link_by IN ('branch', 'commit_session', 'text', 'explicit')),
  CONSTRAINT chk_issue_vcs_events_via CHECK (via IN ('cli', 'web', 'mcp', 'api', 'admin'))
);
CREATE INDEX k_issue_vcs_events_issue ON issue_vcs_events (project_id, issue_id, id);

CREATE TRIGGER trg_issue_vcs_events_no_update BEFORE UPDATE ON issue_vcs_events WHEN NOT EXISTS (SELECT 1 FROM append_only_unlock) BEGIN SELECT RAISE(ABORT, 'append-only: issue_vcs_events は書き換えられません'); END;
CREATE TRIGGER trg_issue_vcs_events_no_delete BEFORE DELETE ON issue_vcs_events WHEN NOT EXISTS (SELECT 1 FROM append_only_unlock) BEGIN SELECT RAISE(ABORT, 'append-only: issue_vcs_events は削除できません'); END;
