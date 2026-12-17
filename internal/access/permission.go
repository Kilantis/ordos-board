package access

import (
	"slices"
	"strings"
)

// Permission names one operation as "resource.action". Routes declare a named
// constant so a misspelling fails to compile; values parsed from stored text
// must also pass Valid. The name appears in API refusals.
type Permission string

// The permissions of the tracker's operations. Signing in, reading your own
// session, changing your own password, reading and writing your own reading
// markers and the health check declare none: see
// docs/security.md for why each of those is outside this list.
const (
	IntentsList   Permission = "intents.list"
	IntentsGet    Permission = "intents.get"
	IntentsCreate Permission = "intents.create"
	IntentsUpdate Permission = "intents.update"

	// Lifecycle actions are authorized separately from document edits.
	IntentsClose      Permission = "intents.close"
	IntentsOpen       Permission = "intents.open"
	IntentsTransition Permission = "intents.transition"

	IntentsReorder Permission = "intents.reorder"

	IntentsDependenciesList Permission = "intents.dependencies.list"

	IntentsNotificationsList Permission = "intents.notifications.list"
	NotificationsList        Permission = "notifications.list"

	// Runs are what ordos reports about a run of its own. The board stores and
	// draws them; it starts nothing, so there is no run.delete or run.stop.
	RunsList   Permission = "runs.list"
	RunsGet    Permission = "runs.get"
	RunsCreate Permission = "runs.create"
	RunsUpdate Permission = "runs.update"

	// Proof access is separate because reports may contain sensitive output
	// not included in the intent document.
	IntentsProofGet    Permission = "intents.proof.get"
	IntentsProofUpdate Permission = "intents.proof.update"

	// Readers need the process definition to display intent states.
	ProcessGet    Permission = "process.get"
	ProcessUpdate Permission = "process.update"

	// Comment permissions are scoped to the parent resource.
	IntentsCommentsGet    Permission = "intents.comments.get"
	IntentsCommentsCreate Permission = "intents.comments.create"
	IntentsCommentsUpdate Permission = "intents.comments.update"
	IntentsCommentsDelete Permission = "intents.comments.delete"

	TopicsCommentsGet    Permission = "topics.comments.get"
	TopicsCommentsCreate Permission = "topics.comments.create"
	TopicsCommentsUpdate Permission = "topics.comments.update"
	TopicsCommentsDelete Permission = "topics.comments.delete"

	TopicsList   Permission = "topics.list"
	TopicsGet    Permission = "topics.get"
	TopicsCreate Permission = "topics.create"
	TopicsUpdate Permission = "topics.update"
	TopicsDelete Permission = "topics.delete"

	// Attachment access is granted independently from comment access.
	ObjectsMetadataGet Permission = "objects.metadata.get"
	ObjectsList        Permission = "objects.list"
	ObjectsGet         Permission = "objects.get"
	ObjectsCreate      Permission = "objects.create"
	ObjectsDelete      Permission = "objects.delete"

	// Webhooks configure outgoing calls.
	WebhooksList   Permission = "webhooks.list"
	WebhooksGet    Permission = "webhooks.get"
	WebhooksCreate Permission = "webhooks.create"
	WebhooksUpdate Permission = "webhooks.update"
	WebhooksDelete Permission = "webhooks.delete"

	// WebhooksTest is its own permission because it immediately sends an
	// outbound request to the configured audience and may start work there.
	WebhooksTest Permission = "webhooks.test"

	WebhooksDeliveriesList  Permission = "webhooks.deliveries.list"
	WebhooksDeliveriesRetry Permission = "webhooks.deliveries.retry"

	SettingsGet    Permission = "settings.get"
	SettingsUpdate Permission = "settings.update"

	SigningKeyGet    Permission = "signingKey.get"
	SigningKeyRotate Permission = "signingKey.rotate"

	IAMUsersList          Permission = "iam.users.list"
	IAMUsersGet           Permission = "iam.users.get"
	IAMUsersCreate        Permission = "iam.users.create"
	IAMUsersUpdate        Permission = "iam.users.update"
	IAMUsersResetPassword Permission = "iam.users.resetPassword"
	IAMUsersDelete        Permission = "iam.users.delete"

	IAMUsersSessionsList   Permission = "iam.users.sessions.list"
	IAMUsersSessionsRevoke Permission = "iam.users.sessions.revoke"

	// Service accounts have separate permissions from human accounts.
	IAMServiceAccountsList   Permission = "iam.serviceAccounts.list"
	IAMServiceAccountsGet    Permission = "iam.serviceAccounts.get"
	IAMServiceAccountsCreate Permission = "iam.serviceAccounts.create"
	IAMServiceAccountsUpdate Permission = "iam.serviceAccounts.update"
	IAMServiceAccountsDelete Permission = "iam.serviceAccounts.delete"

	// A key is created and revoked, never updated: replacing a key's material
	// would silently change a credential. Issue a new one, then delete the old.
	IAMServiceAccountsKeysList   Permission = "iam.serviceAccounts.keys.list"
	IAMServiceAccountsKeysGet    Permission = "iam.serviceAccounts.keys.get"
	IAMServiceAccountsKeysCreate Permission = "iam.serviceAccounts.keys.create"
	IAMServiceAccountsKeysDelete Permission = "iam.serviceAccounts.keys.delete"

	// IAMRolesList covers both the role catalog and individual role definitions.
	IAMRolesList   Permission = "iam.roles.list"
	IAMRolesUpdate Permission = "iam.roles.update"
	IAMRolesDelete Permission = "iam.roles.delete"

	// Federations manage incoming external token verification.
	FederationsList   Permission = "federations.list"
	FederationsGet    Permission = "federations.get"
	FederationsCreate Permission = "federations.create"
	FederationsUpdate Permission = "federations.update"
	FederationsDelete Permission = "federations.delete"

	// IAMBindingsReplaceAll is separate from scoped mutations because it can
	// change every principal's role assignments at once.
	IAMBindingsList        Permission = "iam.bindings.list"
	IAMBindingsReplaceAll  Permission = "iam.bindings.replaceAll"
	IAMBindingsRolesGet    Permission = "iam.bindings.roles.get"
	IAMBindingsRolesUpdate Permission = "iam.bindings.roles.update"
	IAMBindingsRolesDelete Permission = "iam.bindings.roles.delete"

	IAMBindingsPrincipalsGet    Permission = "iam.bindings.principals.get"
	IAMBindingsPrincipalsUpdate Permission = "iam.bindings.principals.update"
	IAMBindingsPrincipalsDelete Permission = "iam.bindings.principals.delete"
)

// permissions lists every supported permission, grouped as docs/security.md
// presents them so an omission is easy to see.
var permissions = []Permission{
	IntentsList, IntentsGet, IntentsCreate, IntentsUpdate,
	IntentsClose, IntentsOpen, IntentsTransition, IntentsReorder,
	IntentsDependenciesList,
	IntentsNotificationsList, NotificationsList,
	RunsList, RunsGet, RunsCreate, RunsUpdate,
	IntentsProofGet, IntentsProofUpdate,
	ProcessGet, ProcessUpdate,
	IntentsCommentsGet, IntentsCommentsCreate, IntentsCommentsUpdate, IntentsCommentsDelete,
	TopicsCommentsGet, TopicsCommentsCreate, TopicsCommentsUpdate, TopicsCommentsDelete,
	TopicsList, TopicsGet, TopicsCreate, TopicsUpdate, TopicsDelete,
	ObjectsMetadataGet,
	ObjectsList, ObjectsGet, ObjectsCreate, ObjectsDelete,
	WebhooksList, WebhooksGet, WebhooksCreate, WebhooksUpdate, WebhooksDelete, WebhooksTest,
	WebhooksDeliveriesList, WebhooksDeliveriesRetry,
	SettingsGet, SettingsUpdate,
	SigningKeyGet, SigningKeyRotate,
	IAMUsersList, IAMUsersGet, IAMUsersCreate, IAMUsersUpdate, IAMUsersResetPassword, IAMUsersDelete,
	IAMUsersSessionsList, IAMUsersSessionsRevoke,
	IAMServiceAccountsList, IAMServiceAccountsGet, IAMServiceAccountsCreate, IAMServiceAccountsUpdate, IAMServiceAccountsDelete,
	IAMServiceAccountsKeysList, IAMServiceAccountsKeysGet, IAMServiceAccountsKeysCreate, IAMServiceAccountsKeysDelete,
	IAMRolesList, IAMRolesUpdate, IAMRolesDelete,
	FederationsList, FederationsGet, FederationsCreate, FederationsUpdate, FederationsDelete,
	IAMBindingsList, IAMBindingsReplaceAll,
	IAMBindingsRolesGet, IAMBindingsRolesUpdate, IAMBindingsRolesDelete,
	IAMBindingsPrincipalsGet, IAMBindingsPrincipalsUpdate, IAMBindingsPrincipalsDelete,
}

// Description explains the action granted by a permission.
func (p Permission) Description() string {
	if described, ok := descriptions[p]; ok {
		return described
	}
	at := strings.LastIndex(string(p), ".")
	if at < 0 {
		return string(p)
	}
	resource, verb := string(p)[:at], string(p)[at+1:]
	resource = strings.ReplaceAll(resource, "-", " ")
	resource = strings.ReplaceAll(resource, ".", " ")
	switch verb {
	case "list":
		return "List " + resource + "."
	case "read", "get":
		return "Read " + resource + "."
	case "create":
		return "Create " + resource + "."
	case "update":
		return "Update " + resource + "."
	case "delete":
		return "Delete " + resource + "."
	default:
		return strings.ToUpper(verb[:1]) + verb[1:] + " " + resource + "."
	}
}

var descriptions = map[Permission]string{
	WebhooksTest:            "Send a configured webhook immediately, to the configured endpoint.",
	WebhooksDeliveriesRetry: "Retry a failed webhook delivery.",
	IAMRolesList:            "List roles and read their permissions.",
	IAMRolesUpdate:          "Replace a custom role's permissions, or create one with allowMissing=true.",
	IAMRolesDelete:          "Delete a custom role not referenced by an account or a binding.",
	IAMUsersResetPassword:   "Reset a user's password without their current one, revoking every credential they hold.",
	IAMBindingsReplaceAll:   "Replace every principal's roles at once.",
	SigningKeyRotate:        "Generate a new outgoing signing key and activate it immediately.",
}

// Permissions returns a copy of the supported permissions in declaration order.
func Permissions() []Permission {
	return slices.Clone(permissions)
}

// String returns the permission as it appears in API responses.
func (p Permission) String() string { return string(p) }

// Valid reports whether the permission is supported, including a value read
// back from storage or configuration rather than written as a constant.
func (p Permission) Valid() bool {
	return slices.Contains(permissions, p)
}

// Changes reports whether the permission requires the session origin check.
// Unknown actions count as changes.
func (p Permission) Changes() bool {
	return !strings.HasSuffix(string(p), ".read") && !strings.HasSuffix(string(p), ".get") &&
		!strings.HasSuffix(string(p), ".list")
}
