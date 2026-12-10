CREATE TABLE IF NOT EXISTS member_notifications (
 id VARCHAR(36) PRIMARY KEY,
 family_id VARCHAR(36) NOT NULL,
 member_id VARCHAR(36) NOT NULL,
 recipient VARCHAR(128) NOT NULL,
 kind VARCHAR(32) NOT NULL,
 member_status VARCHAR(16) NOT NULL,
 created_at BIGINT NOT NULL,
 dispatched_at BIGINT NULL,
 INDEX idx_member_notify_pending (dispatched_at,created_at),
 INDEX idx_member_notify_family (family_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
