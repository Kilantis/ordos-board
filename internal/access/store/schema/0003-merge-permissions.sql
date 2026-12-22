-- Operations on the same data share one permission: custom roles holding a
-- merged or renamed permission hold the permission that now covers its routes.
UPDATE auth_custom_roles
SET permissions = (
    SELECT json_group_array(permission) FROM (
        SELECT CASE value
            WHEN 'iam.bindings.principals.delete' THEN 'iam.bindings.update'
            WHEN 'iam.bindings.principals.get' THEN 'iam.bindings.get'
            WHEN 'iam.bindings.principals.update' THEN 'iam.bindings.update'
            WHEN 'iam.bindings.replaceAll' THEN 'iam.bindings.update'
            WHEN 'iam.bindings.roles.delete' THEN 'iam.bindings.update'
            WHEN 'iam.bindings.roles.get' THEN 'iam.bindings.get'
            WHEN 'iam.bindings.roles.update' THEN 'iam.bindings.update'
            WHEN 'iam.serviceAccounts.keys.get' THEN 'iam.serviceAccounts.get'
            WHEN 'iam.serviceAccounts.keys.list' THEN 'iam.serviceAccounts.get'
            WHEN 'intents.comments.get' THEN 'intents.comments.list'
            WHEN 'objects.metadata.get' THEN 'objects.get'
            WHEN 'topics.comments.get' THEN 'topics.comments.list'
            ELSE value
        END AS permission, MIN(key) AS position
        FROM json_each(auth_custom_roles.permissions)
        GROUP BY permission
        ORDER BY position
    )
)
WHERE EXISTS (
    SELECT 1 FROM json_each(auth_custom_roles.permissions)
    WHERE value IN (
        'iam.bindings.principals.delete', 'iam.bindings.principals.get',
        'iam.bindings.principals.update', 'iam.bindings.replaceAll',
        'iam.bindings.roles.delete', 'iam.bindings.roles.get',
        'iam.bindings.roles.update', 'iam.serviceAccounts.keys.get',
        'iam.serviceAccounts.keys.list', 'intents.comments.get',
        'objects.metadata.get', 'topics.comments.get'
    )
);
