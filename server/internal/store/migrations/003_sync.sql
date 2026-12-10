ALTER TABLE records ADD COLUMN client_updated_at BIGINT NOT NULL DEFAULT 0;
UPDATE records SET client_updated_at=updated_at WHERE client_updated_at=0;
CREATE TABLE IF NOT EXISTS record_clocks (
 family_id VARCHAR(36) PRIMARY KEY,
 version BIGINT NOT NULL DEFAULT 0
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
