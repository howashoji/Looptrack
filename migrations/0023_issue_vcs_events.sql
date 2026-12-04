-- PR・CI・マージの事実をイシューに結んだ記録。1 行は「1 件の事実を 1 件のイシューに結んだもの」で、PR が 2 件のイシューを指すときは 2 行になる。
-- 追記専用（SELECT・INSERT のみ。deploy/grants.sql）。CI は結果が変わるたびに 1 行足し、いまの値は読む時点で最新の行から引く。
-- fact_key は正規化した事実の sha256 で、同じイシューに同じ事実を重ねない（uk_issue_vcs_events_fact）。
-- 事実は手元の申告で、出どころ（source）と結び付けの根拠（link_by）を残す。本文の版は上げない。
CREATE TABLE issue_vcs_events (
  id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  project_id    BIGINT UNSIGNED NOT NULL,
  issue_id      BIGINT UNSIGNED NOT NULL COMMENT '事実を結んだイシュー',
  kind          VARCHAR(16)     NOT NULL COMMENT 'pr_open / pr_merged / pr_closed / ci / merge',
  host          VARCHAR(255)    NOT NULL DEFAULT '' COMMENT 'remote のホスト名',
  repo          VARCHAR(255)    NOT NULL DEFAULT '' COMMENT 'owner/name',
  pr_number     BIGINT UNSIGNED NULL COMMENT 'PR の番号（無ければ NULL）',
  url           VARCHAR(2048)   NULL COMMENT 'PR の URL（無ければ NULL）',
  head_sha      VARCHAR(64)     NOT NULL DEFAULT '' COMMENT 'CI を回した SHA（無ければ空文字）',
  merge_sha     VARCHAR(64)     NOT NULL DEFAULT '' COMMENT 'マージの SHA（無ければ空文字）',
  ci_state      VARCHAR(16)     NULL COMMENT 'pending / success / failure（CI でなければ NULL）',
  ci_detail     JSON            NULL COMMENT 'チェックの名前と結論（上限つき）',
  source        VARCHAR(16)     NOT NULL COMMENT '出どころ: gh / git / manual',
  link_by       VARCHAR(16)     NOT NULL COMMENT '結び付けの根拠: branch / commit_session / text / explicit',
  observed_at   DATETIME(6)     NOT NULL COMMENT '手元で読んだ時刻',
  fact_key      VARCHAR(64)     NOT NULL COMMENT '正規化した事実の sha256',
  actor_user_id BIGINT UNSIGNED NOT NULL,
  token_id      BIGINT UNSIGNED NULL,
  session_id    VARCHAR(128)    NOT NULL DEFAULT '' COMMENT '送った AI のセッション（無ければ空文字）',
  via           VARCHAR(16)     NOT NULL,
  created_at    DATETIME(6)     NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  UNIQUE KEY uk_issue_vcs_events_fact (issue_id, fact_key),
  KEY k_issue_vcs_events_issue (project_id, issue_id, id),
  CONSTRAINT fk_issue_vcs_events_project FOREIGN KEY (project_id) REFERENCES projects (id),
  CONSTRAINT fk_issue_vcs_events_issue FOREIGN KEY (issue_id) REFERENCES issues (id),
  CONSTRAINT fk_issue_vcs_events_actor FOREIGN KEY (actor_user_id) REFERENCES users (id),
  CONSTRAINT chk_issue_vcs_events_kind CHECK (kind IN ('pr_open', 'pr_merged', 'pr_closed', 'ci', 'merge')),
  CONSTRAINT chk_issue_vcs_events_ci_state CHECK (ci_state IN ('pending', 'success', 'failure')),
  CONSTRAINT chk_issue_vcs_events_source CHECK (source IN ('gh', 'git', 'manual')),
  CONSTRAINT chk_issue_vcs_events_link_by CHECK (link_by IN ('branch', 'commit_session', 'text', 'explicit')),
  CONSTRAINT chk_issue_vcs_events_via CHECK (via IN ('cli', 'web', 'mcp', 'api', 'admin'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
