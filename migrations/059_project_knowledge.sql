-- One independently sealed, read-only WeKnora connection per project.
CREATE TABLE IF NOT EXISTS project_knowledge (
  project_id VARCHAR(191) NOT NULL PRIMARY KEY,
  id VARCHAR(64) NOT NULL,
  name VARCHAR(255) NOT NULL,
  source_id VARCHAR(191) NOT NULL,
  endpoint TEXT NOT NULL,
  secret_enc TEXT NOT NULL,
  enabled BOOLEAN NOT NULL,
  updated_by BIGINT NOT NULL,
  updated_at DATETIME(3) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
