package access_test

import (
	"slices"
	"testing"

	"code.kilantis.com/ordos-board/internal/access"
)

// Every role's grants are written in docs/security.md, which is what people read
// before granting one. These tests state the claims that document makes.

func TestReaderOnlyReads(t *testing.T) {
	for _, permission := range access.Permissions() {
		if !access.RoleReader.Holds(permission) {
			continue
		}
		if permission.Changes() {
			t.Errorf("reader holds %s, which changes something", permission)
		}
	}
	for _, want := range []access.Permission{
		access.IntentsList, access.IntentsGet, access.IntentsDependenciesList,
		access.RunsList, access.RunsGet, access.IntentsProofGet,
		access.ProcessGet,
		access.IntentsCommentsGet, access.TopicsList, access.ObjectsGet, access.ObjectsMetadataGet,
	} {
		if !access.RoleReader.Holds(want) {
			t.Errorf("reader is missing %s", want)
		}
	}
}

func TestEditorMovesWorkWithoutChangingTheProcess(t *testing.T) {
	for _, want := range []access.Permission{
		access.IntentsUpdate,
		access.IntentsOpen, access.IntentsClose, access.IntentsTransition, access.IntentsReorder,
		access.IntentsCommentsCreate,
		access.TopicsCreate, access.TopicsUpdate, access.ObjectsCreate,
		access.WebhooksList, access.WebhooksGet, access.SettingsGet,
	} {
		if !access.RoleEditor.Holds(want) {
			t.Errorf("editor is missing %s", want)
		}
	}
	for _, refused := range []access.Permission{
		access.ProcessUpdate,
		access.SettingsUpdate, access.WebhooksTest, access.WebhooksUpdate,
		access.IAMUsersCreate, access.IAMServiceAccountsCreate, access.IAMServiceAccountsKeysCreate,
		access.TopicsDelete, access.IntentsCommentsUpdate, access.IntentsCommentsDelete,
	} {
		if access.RoleEditor.Holds(refused) {
			t.Errorf("editor holds %s, which belongs to an administrator", refused)
		}
	}
	// An editor reads everything a reader reads.
	for _, permission := range access.RoleReader.Permissions() {
		if !access.RoleEditor.Holds(permission) {
			t.Errorf("editor is missing the reader permission %s", permission)
		}
	}
}

func TestAdminHoldsEverything(t *testing.T) {
	agentOnly := map[access.Permission]bool{
		access.IntentsCommentsUpdate: true, access.IntentsCommentsDelete: true,
		access.TopicsCommentsUpdate: true, access.TopicsCommentsDelete: true,
	}
	for _, permission := range access.Permissions() {
		if agentOnly[permission] {
			if access.RoleAdmin.Holds(permission) {
				t.Errorf("admin must not hold %s", permission)
			}
			continue
		}
		if !access.RoleAdmin.Holds(permission) {
			t.Errorf("admin is missing %s", permission)
		}
	}
}

// The integration role is what a push credential holds. A stolen one must not
// be able to add an account, delete recorded work or reconfigure the board.
func TestIntegrationHoldsExactlyWhatOrdosReports(t *testing.T) {
	want := []access.Permission{
		access.IntentsList, access.IntentsGet, access.IntentsCreate, access.IntentsUpdate,
		access.IntentsClose, access.IntentsTransition, access.IntentsReorder,
		access.IntentsDependenciesList,
		access.IntentsNotificationsList, access.NotificationsList,
		access.RunsCreate, access.RunsUpdate,
		access.IntentsProofGet, access.IntentsProofUpdate,
		access.ProcessGet,
		access.IntentsCommentsGet, access.IntentsCommentsCreate, access.IntentsCommentsUpdate, access.IntentsCommentsDelete,
		access.TopicsList, access.TopicsGet, access.TopicsUpdate,
		access.TopicsCommentsGet, access.TopicsCommentsCreate,
		access.ObjectsGet, access.ObjectsMetadataGet,
	}
	got := access.RoleIntegration.Permissions()
	slices.Sort(want)
	sorted := slices.Clone(got)
	slices.Sort(sorted)
	if !slices.Equal(want, sorted) {
		t.Errorf("integration holds %v, want %v", got, want)
	}
}

func TestUnknownRoleGrantsNothing(t *testing.T) {
	unknown := access.Role("owner")
	if unknown.Valid() {
		t.Fatal("an unknown role reports itself valid")
	}
	if len(unknown.Permissions()) != 0 || unknown.Holds(access.IntentsGet) {
		t.Error("an unknown role grants permissions")
	}
	if unknown.CanManageIdentities() {
		t.Error("an unknown role reports it can administer identities")
	}
}

func TestOnlyAdminManagesIdentities(t *testing.T) {
	for role, want := range map[access.Role]bool{
		access.RoleAdmin:       true,
		access.RoleEditor:      false,
		access.RoleReader:      false,
		access.RoleIntegration: false,
	} {
		if got := role.CanManageIdentities(); got != want {
			t.Errorf("%s can administer identities: got %t, want %t", role, got, want)
		}
	}
}

func TestListingAndReadingDoNotChangeAnything(t *testing.T) {
	for _, permission := range access.Permissions() {
		want := true
		switch permission {
		case access.IntentsList, access.IntentsGet, access.IntentsDependenciesList,
			access.IntentsNotificationsList, access.NotificationsList,
			access.RunsList, access.RunsGet, access.IntentsProofGet,
			access.ProcessGet,
			access.IntentsCommentsGet, access.TopicsCommentsGet,
			access.TopicsList, access.TopicsGet, access.ObjectsList,
			access.ObjectsGet, access.ObjectsMetadataGet, access.WebhooksList, access.WebhooksGet, access.SettingsGet,
			access.SigningKeyGet,
			access.IAMUsersList, access.IAMUsersGet, access.IAMServiceAccountsList, access.IAMServiceAccountsGet,
			access.IAMServiceAccountsKeysList, access.IAMServiceAccountsKeysGet, access.IAMUsersSessionsList,
			access.WebhooksDeliveriesList,
			access.FederationsList, access.FederationsGet,
			access.IAMRolesList, access.IAMBindingsList, access.IAMBindingsRolesGet, access.IAMBindingsPrincipalsGet:
			want = false
		}
		if got := permission.Changes(); got != want {
			t.Errorf("%s changes something: got %t, want %t", permission, got, want)
		}
	}
}

// A permission read back from storage or configuration is not a constant, so
// Valid is what stands between a typo and a route that grants nothing.
func TestUnknownPermissionIsInvalidAndCountsAsAChange(t *testing.T) {
	unknown := access.Permission("intents.publish")
	if unknown.Valid() {
		t.Error("an unknown permission reports itself valid")
	}
	if !unknown.Changes() {
		t.Error("an unknown permission must fail closed and count as a change")
	}
}

func TestGrantCeiling(t *testing.T) {
	if err := access.CheckCeiling([]access.Permission{access.IAMUsersUpdate, access.IAMUsersDelete}, []access.Permission{access.IAMRolesUpdate}); err == nil {
		t.Fatal("account management permissions allowed granting role management")
	}
	if err := access.CheckCeiling(access.RoleAdmin.Permissions(), access.RoleIntegration.Permissions()); err != nil {
		t.Fatalf("administrator cannot grant the integration role: %v", err)
	}
}
