-- 判断の依頼を人に知らせる Webhook。送り先は利用者ごとに 1 つで、既定は無し（行が無ければ何も送らない）。
-- user_notify_webhooks は送り先の設定で、利用者が画面から足し・替え・消す（SELECT・INSERT・UPDATE・DELETE）。
-- url は資格情報を含みうる（チャットの受け口の URL は鍵を兼ねる）ので、画面と記録には host だけを出す。
-- decision_notifications は送った結果の記録で追記専用（SELECT・INSERT のみ。deploy/grants.sql）。
-- 依頼と利用者の組ごとに 1 行までで（uk_decision_notifications_request_user）、同じ依頼を 2 度送らない。
-- detail は失敗の理由（HTTP の状態か誤りの種類）で、URL と応答の本文は残さない。
CREATE TABLE user_notify_webhooks (
  user_id    BIGINT UNSIGNED NOT NULL,
  url        VARCHAR(2048)   NOT NULL COMMENT '送り先（https のみ）',
  updated_at DATETIME(6)     NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (user_id),
  CONSTRAINT fk_user_notify_webhooks_user FOREIGN KEY (user_id) REFERENCES users (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE decision_notifications (
  id         BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  request_id BIGINT UNSIGNED NOT NULL,
  user_id    BIGINT UNSIGNED NOT NULL COMMENT '知らせた利用者（回答者）',
  host       VARCHAR(255)    NOT NULL DEFAULT '' COMMENT '送り先の host（URL の残りは残さない）',
  status     VARCHAR(16)     NOT NULL COMMENT 'sent / failed',
  detail     VARCHAR(255)    NOT NULL DEFAULT '' COMMENT '失敗の理由',
  created_at DATETIME(6)     NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  UNIQUE KEY uk_decision_notifications_request_user (request_id, user_id),
  KEY k_decision_notifications_user (user_id, id),
  CONSTRAINT fk_decision_notifications_request FOREIGN KEY (request_id) REFERENCES decision_requests (id),
  CONSTRAINT fk_decision_notifications_user FOREIGN KEY (user_id) REFERENCES users (id),
  CONSTRAINT chk_decision_notifications_status CHECK (status IN ('sent', 'failed'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
