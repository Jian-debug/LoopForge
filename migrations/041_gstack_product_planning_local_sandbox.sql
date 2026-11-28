-- The gstack product planning SOP only produces documents, and its first
-- deployment target is a runner that has no docker socket. A docker sandbox
-- profile therefore fails before the first node runs, so the SOP uses the
-- local profile like every other generic template.
-- This is a manual catalog-data migration; production startup does not apply it.
SET NAMES utf8mb4;

UPDATE generic_templates
SET payload = JSON_SET(payload, '$.Workflow.sandboxProfileId', 'local'),
    updated_at = NOW()
WHERE id = 'generic-gstack-product-planning'
  AND JSON_UNQUOTE(JSON_EXTRACT(payload, '$.Workflow.sandboxProfileId')) = 'generic-docker';
