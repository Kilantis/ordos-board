package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/access/store"
)

// A RoleBody is one role, built-in or custom, as the catalog presents it.
type RoleBody struct {
	ETag        string              `json:"etag"`
	Name        access.Role         `json:"name"`
	Builtin     bool                `json:"builtin"`
	Permissions []access.Permission `json:"permissions"`
}

func roleBody(info store.RoleInfo) RoleBody {
	permissions := info.Permissions
	if permissions == nil {
		permissions = []access.Permission{}
	}
	return RoleBody{ETag: info.ETag(), Name: info.Name, Builtin: info.Builtin, Permissions: permissions}
}

// A RoleSummary names one role, built-in or custom, without its permissions.
type RoleSummary struct {
	Name    access.Role `json:"name"`
	Builtin bool        `json:"builtin"`
}

// A PermissionBody is one entry of the static permission catalog.
type PermissionBody struct {
	Name        access.Permission `json:"name"`
	Description string            `json:"description"`
}

type deleteRoleInput struct {
	Name    string `path:"name"`
	IfMatch string `header:"If-Match" doc:"Delete only this role version."`
}
type roleNameInput struct {
	Name string `path:"name"`
}

type saveRoleInput struct {
	IfMatch      string `header:"If-Match" doc:"Replace only this role version."`
	IfNoneMatch  string `header:"If-None-Match" doc:"Use * with allowMissing to create without replacing."`
	Name         string `path:"name"`
	AllowMissing bool   `query:"allowMissing" doc:"Create the role if it does not exist."`
	Body         struct {
		Permissions []access.Permission `json:"permissions"`
	}
}

type roleOutput struct {
	ETag string `header:"ETag"`
	Body RoleBody
}
type rolesOutput struct{ Body []RoleSummary }
type permissionsOutput struct{ Body []PermissionBody }

// Listing roles and reading a role's permissions require separate permissions.
// Any authenticated caller can read the permission catalog.
func (s *Server) mountRoles(group huma.API) {
	mount(group, access.IAMRolesList, huma.Operation{
		OperationID: "list-roles", Method: http.MethodGet, Path: "/iam/roles",
		Summary: "List built-in and custom roles", Description: "Returns each role’s name and built-in status. Read a role individually to see its permissions.",
	}, func(ctx context.Context, _ *struct{}) (*rolesOutput, error) {
		found, err := s.options.Accounts.ListRoles(ctx)
		if err != nil {
			return nil, s.apiError(ctx, "list the roles", err)
		}
		answer := &rolesOutput{Body: make([]RoleSummary, 0, len(found))}
		for _, info := range found {
			answer.Body = append(answer.Body, RoleSummary{Name: info.Name, Builtin: info.Builtin})
		}
		return answer, nil
	})

	mount(group, access.IAMRolesGet, huma.Operation{
		OperationID: "get-role", Method: http.MethodGet, Path: "/iam/roles/{name}",
		Summary: "Read one role's permissions",
	}, func(ctx context.Context, in *roleNameInput) (*roleOutput, error) {
		found, err := s.options.Accounts.GetRole(ctx, access.Role(in.Name))
		if err != nil {
			return nil, s.apiError(ctx, "read the role", err)
		}
		return &roleOutput{ETag: found.ETag(), Body: roleBody(found)}, nil
	})

	mount(group, access.IAMRolesUpdate, huma.Operation{
		OperationID: "save-role", Method: http.MethodPut, Path: "/iam/roles/{name}",
		Summary: "Replace a custom role", MaxBodyBytes: 8192,
		Description: "Returns 404 for a missing role unless allowMissing=true, and 403 for a built-in role. Callers can grant only permissions they hold. Full administrators can also grant permission to edit and delete comments.",
	}, func(ctx context.Context, in *saveRoleInput) (*roleOutput, error) {
		caller, _ := CallerOf(ctx)
		name := access.Role(in.Name)
		if err := access.CheckCeiling(caller.Permissions, in.Body.Permissions); err != nil {
			return nil, s.apiError(ctx, "save the role", err)
		}
		condition := store.RoleCondition{AllowMissing: in.AllowMissing, IfMatch: in.IfMatch, IfNoneMatch: in.IfNoneMatch}
		if err := s.options.Accounts.SaveRole(ctx, name, in.Body.Permissions, s.options.Now(), condition); err != nil {
			return nil, s.apiError(ctx, "save the role", err)
		}
		found, err := s.options.Accounts.GetRole(ctx, name)
		if err != nil {
			return nil, s.apiError(ctx, "save the role", err)
		}
		return &roleOutput{ETag: found.ETag(), Body: roleBody(found)}, nil
	})

	mount(group, access.IAMRolesDelete, huma.Operation{
		OperationID: "delete-role", Method: http.MethodDelete, Path: "/iam/roles/{name}",
		Summary: "Delete a custom role", DefaultStatus: http.StatusNoContent,
		Description: "Returns 403 for a built-in role and 409 for a role that is still assigned.",
	}, func(ctx context.Context, in *deleteRoleInput) (*struct{}, error) {
		return nil, s.apiError(ctx, "delete the role", s.options.Accounts.DeleteRole(ctx, access.Role(in.Name), in.IfMatch))
	})

	mountAuthenticated(group, huma.Operation{
		OperationID: "list-permissions", Method: http.MethodGet, Path: "/iam/permissions",
		Summary: "List the static permission catalog",
	}, func(ctx context.Context, _ *struct{}) (*permissionsOutput, error) {
		catalog := access.Permissions()
		answer := &permissionsOutput{Body: make([]PermissionBody, 0, len(catalog))}
		for _, permission := range catalog {
			answer.Body = append(answer.Body, PermissionBody{Name: permission, Description: permission.Description()})
		}
		return answer, nil
	})
}
