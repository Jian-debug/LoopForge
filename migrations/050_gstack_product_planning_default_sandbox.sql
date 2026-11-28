-- Run manually on installations that applied the former gstack local-sandbox override.
-- Keep an explicitly configured local profile. New installations use the default from 039.
UPDATE generic_templates
SET payload = JSON_SET(payload, '$.Workflow.sandboxProfileId', 'generic-docker'),
    updated_at = CURRENT_TIMESTAMP
WHERE id = 'generic-gstack-product-planning'
  AND payload->>'$.Workflow.sandboxProfileId' = 'local'
  AND NOT EXISTS (SELECT 1 FROM sandboxes WHERE id = 'local');
