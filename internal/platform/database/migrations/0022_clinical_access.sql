-- BL-01: Per-member clinical access role independent of commercial owner/operator/finance roles.

ALTER TABLE memberships
    ADD COLUMN IF NOT EXISTS role_clinical boolean NOT NULL DEFAULT false;

-- Avoid scanning pg_constraint across schemas; drop known names directly for concurrency safety.
ALTER TABLE memberships
    DROP CONSTRAINT IF EXISTS memberships_check;

ALTER TABLE memberships
    DROP CONSTRAINT IF EXISTS memberships_roles_check;

ALTER TABLE memberships
    ADD CONSTRAINT memberships_roles_check
    CHECK (role_owner OR role_operator OR role_finance OR role_clinical);
