-- Listing roles and reading one role's permissions each require their
-- permission. Custom roles that assign roles can list them; custom roles that
-- change or delete roles can also read them.
UPDATE auth_custom_roles
SET permissions = json_insert(permissions, '$[#]', 'iam.roles.list')
WHERE EXISTS (
    SELECT 1 FROM json_each(auth_custom_roles.permissions)
    WHERE value IN ('iam.bindings.update', 'iam.roles.update', 'iam.roles.delete')
)
AND NOT EXISTS (
    SELECT 1 FROM json_each(auth_custom_roles.permissions)
    WHERE value = 'iam.roles.list'
);

UPDATE auth_custom_roles
SET permissions = json_insert(permissions, '$[#]', 'iam.roles.get')
WHERE EXISTS (
    SELECT 1 FROM json_each(auth_custom_roles.permissions)
    WHERE value IN ('iam.roles.update', 'iam.roles.delete')
)
AND NOT EXISTS (
    SELECT 1 FROM json_each(auth_custom_roles.permissions)
    WHERE value = 'iam.roles.get'
);
