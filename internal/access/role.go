package access

import (
	"slices"
)

// CheckRoleName validates a role name's shape. It does not check whether the
// role exists: that needs storage, for a custom role.
func CheckRoleName(name string) error {
	return CheckIdentityID(name)
}

// Role is a named set of permissions granted to an account.
type Role string

const (
	// RoleReader reads the work, the process and the discussion.
	RoleReader Role = "reader"

	// RoleEditor moves work through the process, reorders the roadmap and takes
	// part in discussions. Changing the process itself belongs to RoleAdmin.
	RoleEditor Role = "editor"

	// RoleAdmin administers the project; editing and deleting comments require separate grants.
	RoleAdmin Role = "admin"

	// RoleIntegration publishes intents, runs and proofs without managing accounts.
	RoleIntegration Role = "integration"
)

// roles lists the built-in roles.
var roles = []Role{RoleReader, RoleEditor, RoleAdmin, RoleIntegration}

// Roles returns a copy of the built-in roles.
func Roles() []Role {
	return slices.Clone(roles)
}

// String returns the role as it is written.
func (r Role) String() string { return string(r) }

// reading is what every reader holds: the work, the process, the discussion
// and the roles.
var reading = []Permission{
	IntentsList, IntentsGet,
	IntentsDependenciesList,
	IntentsNotificationsList, NotificationsList,
	RunsList, RunsGet,
	IntentsProofGet,
	ProcessGet,
	IntentsCommentsList,
	TopicsList, TopicsGet,
	TopicsCommentsList,
	ObjectsList, ObjectsGet,
	IAMRolesList, IAMRolesGet,
}

// editing is what an editor adds to reading: moving work and discussing it.
// Editors need IntentsUpdate for document and dependency edits.
var editing = []Permission{
	IntentsUpdate,
	IntentsOpen, IntentsClose, IntentsTransition, IntentsReorder,
	IntentsCommentsCreate,
	TopicsCreate, TopicsUpdate,
	TopicsCommentsCreate,
	ObjectsCreate,
	WebhooksList, WebhooksGet,
	SettingsGet,
}

// integrating grants automated callers access to documents, reports and discussions.
// Reopening remains a separate editor permission.
var integrating = []Permission{
	IntentsList, IntentsGet, IntentsCreate, IntentsUpdate,
	IntentsClose, IntentsTransition, IntentsReorder,
	IntentsDependenciesList,
	IntentsNotificationsList, NotificationsList,
	RunsCreate, RunsUpdate,
	IntentsProofGet, IntentsProofUpdate,
	IntentsCommentsList, IntentsCommentsCreate, IntentsCommentsUpdate, IntentsCommentsDelete,
	TopicsList, TopicsGet, TopicsUpdate,
	TopicsCommentsList, TopicsCommentsCreate,
	ProcessGet,
	ObjectsGet, ObjectsCreate,
}

// rolePermissions keeps each grant in one place. Reader and editor nest;
// integration is a separate set, not a rank between them.
var rolePermissions = map[Role][]Permission{
	RoleReader:      reading,
	RoleEditor:      slices.Concat(reading, editing),
	RoleAdmin:       administratorPermissions(),
	RoleIntegration: integrating,
}

// Valid reports whether the role is supported. An unknown role grants nothing.
func (r Role) Valid() bool {
	_, known := rolePermissions[r]
	return known
}

// Holds reports whether the role grants the permission.
func (r Role) Holds(permission Permission) bool {
	return slices.Contains(rolePermissions[r], permission)
}

// Permissions returns the role's grants in declaration order, or an empty slice
// for an unknown role.
func (r Role) Permissions() []Permission {
	result := make([]Permission, 0, len(rolePermissions[r]))
	for _, permission := range permissions {
		if r.Holds(permission) {
			result = append(result, permission)
		}
	}
	return result
}

// CanManageIdentities identifies roles that satisfy the last-administrator rule.
func (r Role) CanManageIdentities() bool {
	return r.Holds(IAMUsersUpdate) && r.Holds(IAMUsersDelete)
}

// Grants returns the union of permissions any of the given builtin roles
// holds, in catalog order. A role this function does not recognize (a custom
// role, read from storage) contributes nothing here: resolving a custom
// role's permissions needs the store that holds it, so callers union this
// result with that separately. See store.ResolvePermissions.
func Grants(roles []Role) []Permission {
	result := make([]Permission, 0, len(permissions))
	for _, permission := range permissions {
		for _, role := range roles {
			if role.Holds(permission) {
				result = append(result, permission)
				break
			}
		}
	}
	return result
}

// CheckCeiling limits grants to held permissions. Full administrators may also
// grant comment update and delete permissions without using them themselves.
func CheckCeiling(granted []Permission, wanted []Permission) error {
	administrator := true
	for _, permission := range administratorPermissions() {
		if !slices.Contains(granted, permission) {
			administrator = false
			break
		}
	}
	for _, want := range wanted {
		if slices.Contains(granted, want) {
			continue
		}
		if administrator && editsOrDeletesComment(want) {
			continue
		}
		return &PermissionError{Want: want}
	}
	return nil
}

// These permissions require an explicit grant even for administrators.
func editsOrDeletesComment(permission Permission) bool {
	switch permission {
	case IntentsCommentsUpdate, IntentsCommentsDelete, TopicsCommentsUpdate, TopicsCommentsDelete:
		return true
	default:
		return false
	}
}

func administratorPermissions() []Permission {
	result := make([]Permission, 0, len(permissions))
	for _, permission := range permissions {
		if !editsOrDeletesComment(permission) {
			result = append(result, permission)
		}
	}
	return result
}
