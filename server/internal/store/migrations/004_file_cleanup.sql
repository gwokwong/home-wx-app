CREATE TABLE IF NOT EXISTS family_file_cleanup (
 family_id VARCHAR(36) PRIMARY KEY,
 created_at BIGINT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
