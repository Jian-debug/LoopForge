-- Widen existing CLI credentials for automatically discovered model catalogs. Safe to replay.
SET @loopforge_credentials_ddl = (
  SELECT CONCAT(
    'ALTER TABLE `user_configs` MODIFY COLUMN `agent_cli_credentials` LONGTEXT',
    ' CHARACTER SET ', CHARACTER_SET_NAME, ' COLLATE ', COLLATION_NAME,
    IF(IS_NULLABLE = 'YES', ' NULL', ' NOT NULL')
  )
  FROM information_schema.COLUMNS
  WHERE TABLE_SCHEMA = DATABASE()
    AND TABLE_NAME = 'user_configs'
    AND COLUMN_NAME = 'agent_cli_credentials'
    AND DATA_TYPE IN ('tinytext', 'text', 'mediumtext')
);
SET @loopforge_credentials_ddl = COALESCE(@loopforge_credentials_ddl, 'DO 0');
PREPARE loopforge_credentials_stmt FROM @loopforge_credentials_ddl;
EXECUTE loopforge_credentials_stmt;
DEALLOCATE PREPARE loopforge_credentials_stmt;
