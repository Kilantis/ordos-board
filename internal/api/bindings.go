package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"code.kilantis.com/ordos-board/internal/access"
	accessStore "code.kilantis.com/ordos-board/internal/access/store"
)

// A BindingBody is one principal's role set.
type BindingBody struct {
	Principal string               `json:"principal"`
	Kind      access.PrincipalKind `json:"kind"`
	Roles     []access.Role        `json:"roles"`
}

func bindingOf(principal access.Principal, roles []access.Role) BindingBody {
	if roles == nil {
		roles = []access.Role{}
	}
	return BindingBody{Principal: principal.String(), Kind: principal.Kind, Roles: roles}
}

type listBindingsInput struct {
	Principal string `query:"principal" doc:"Prefix match on the principal string."`
	Role      string `query:"role" doc:"Exact match on an assigned role."`
	After     string `query:"after"`
	Limit     int    `query:"limit" default:"50" minimum:"1" maximum:"200"`
}

type bindingsOutput struct {
	ETag string `header:"ETag"`
	Body struct {
		Items []BindingBody `json:"items"`
		Next  string        `json:"next,omitempty"`
	}
}

type replaceAllBindingsInput struct {
	IfMatch string `header:"If-Match"`
	Body    struct {
		Bindings []struct {
			Principal string        `json:"principal"`
			Roles     []access.Role `json:"roles"`
		} `json:"bindings" doc:"The complete set of assignments. Omitted principals lose all assigned roles."`
	}
}

type roleNameParam struct {
	Role string `path:"role"`
}

type rolePrincipalsInput struct {
	Role  string `path:"role"`
	After string `query:"after"`
	Limit int    `query:"limit" default:"50" minimum:"1" maximum:"200"`
}

type setRolePrincipalsInput struct {
	IfMatch string `header:"If-Match"`
	Role    string `path:"role"`
	Body    struct {
		Principals []string `json:"principals"`
	}
}

type patchRolePrincipalsInput struct {
	Role string `path:"role"`
	Body struct {
		Add    []string `json:"add,omitempty"`
		Remove []string `json:"remove,omitempty"`
	}
}

type principalParam struct {
	Principal string `path:"principal"`
}

type setPrincipalRolesInput struct {
	IfMatch      string `header:"If-Match"`
	IfNoneMatch  string `header:"If-None-Match"`
	Principal    string `path:"principal"`
	AllowMissing bool   `query:"allowMissing" doc:"Create a binding for this principal when it has none yet."`
	Body         struct {
		Roles []access.Role `json:"roles"`
	}
}

type patchPrincipalRolesInput struct {
	Principal string `path:"principal"`
	Body      struct {
		Add    []access.Role `json:"add,omitempty"`
		Remove []access.Role `json:"remove,omitempty"`
	}
}

type bindingOutput struct {
	ETag string `header:"ETag"`
	Body BindingBody
}

// mountIAMBindings exposes the global, role and principal assignment views.
func (s *Server) mountIAMBindings(group huma.API) {
	mount(group, access.IAMBindingsList, huma.Operation{
		OperationID: "list-iam-bindings", Method: http.MethodGet, Path: "/iam/bindings", Summary: "List role assignments",
	}, func(ctx context.Context, in *listBindingsInput) (*bindingsOutput, error) {
		return s.bindingPage(ctx, accessStore.BindingScope{FilterRole: access.Role(in.Role)}, in.Principal, in.After, in.Limit)
	})
	mount(group, access.IAMBindingsReplaceAll, huma.Operation{
		OperationID: "replace-all-iam-bindings", Method: http.MethodPut, Path: "/iam/bindings",
		Summary: "Replace all role assignments", MaxBodyBytes: 1024 * 1024,
	}, func(ctx context.Context, in *replaceAllBindingsInput) (*bindingsOutput, error) {
		entries := make([]access.BindingEntry, 0, len(in.Body.Bindings))
		seen := map[string]bool{}
		for _, one := range in.Body.Bindings {
			principal, err := access.ParsePrincipal(one.Principal)
			if err != nil {
				return nil, s.apiError(ctx, "replace the bindings", err)
			}
			if seen[one.Principal] {
				return nil, NewError(InvalidArgument, "a principal is repeated")
			}
			seen[one.Principal] = true
			entries = append(entries, access.BindingEntry{Principal: principal, Roles: one.Roles})
		}
		if err := s.changeBindings(ctx, accessStore.BindingChange{Replace: true, Entries: entries, IfMatch: in.IfMatch}); err != nil {
			return nil, err
		}
		return s.bindingPage(ctx, accessStore.BindingScope{}, "", "", 50)
	})
	mount(group, access.IAMBindingsRolesGet, huma.Operation{
		OperationID: "get-role-bindings", Method: http.MethodGet, Path: "/iam/bindings/roles/{role}", Summary: "List a role's principals",
	}, func(ctx context.Context, in *rolePrincipalsInput) (*bindingsOutput, error) {
		return s.bindingPage(ctx, accessStore.BindingScope{Role: access.Role(in.Role)}, "", in.After, in.Limit)
	})
	mount(group, access.IAMBindingsRolesUpdate, huma.Operation{
		OperationID: "set-role-principals", Method: http.MethodPut, Path: "/iam/bindings/roles/{role}", Summary: "Replace a role's principals", MaxBodyBytes: 128 * 1024,
	}, func(ctx context.Context, in *setRolePrincipalsInput) (*bindingsOutput, error) {
		scope := accessStore.BindingScope{Role: access.Role(in.Role)}
		entries, err := roleEntries(in.Body.Principals, scope.Role)
		if err != nil {
			return nil, s.apiError(ctx, "set the role's principals", err)
		}
		if err := s.changeBindings(ctx, accessStore.BindingChange{Scope: scope, Replace: true, Entries: entries, IfMatch: in.IfMatch}); err != nil {
			return nil, err
		}
		return s.bindingPage(ctx, scope, "", "", 50)
	})
	mount(group, access.IAMBindingsRolesUpdate, huma.Operation{
		OperationID: "patch-role-principals", Method: http.MethodPatch, Path: "/iam/bindings/roles/{role}", Summary: "Grant or revoke a role for selected principals", MaxBodyBytes: 128 * 1024,
	}, func(ctx context.Context, in *patchRolePrincipalsInput) (*bindingsOutput, error) {
		if err := checkNoOverlap(in.Body.Add, in.Body.Remove); err != nil {
			return nil, err
		}
		scope := accessStore.BindingScope{Role: access.Role(in.Role)}
		add, err := roleEntries(in.Body.Add, scope.Role)
		if err != nil {
			return nil, s.apiError(ctx, "change the role's principals", err)
		}
		remove, err := roleEntries(in.Body.Remove, scope.Role)
		if err != nil {
			return nil, s.apiError(ctx, "change the role's principals", err)
		}
		if err := s.changeBindings(ctx, accessStore.BindingChange{Scope: scope, Add: add, Remove: remove}); err != nil {
			return nil, err
		}
		return s.bindingPage(ctx, scope, "", "", 50)
	})
	mount(group, access.IAMBindingsRolesDelete, huma.Operation{
		OperationID: "delete-role-bindings", Method: http.MethodDelete, Path: "/iam/bindings/roles/{role}", Summary: "Revoke a role from everyone", DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *roleNameParam) (*struct{}, error) {
		return nil, s.apiError(ctx, "revoke the role", s.options.Accounts.DeleteBindings(ctx, accessStore.BindingScope{Role: access.Role(in.Role)}, s.options.Now()))
	})
	mount(group, access.IAMBindingsPrincipalsGet, huma.Operation{
		OperationID: "get-principal-bindings", Method: http.MethodGet, Path: "/iam/bindings/principals/{principal}", Summary: "Get a principal's roles",
	}, func(ctx context.Context, in *principalParam) (*bindingOutput, error) {
		return s.principalBinding(ctx, in.Principal, false)
	})
	mount(group, access.IAMBindingsPrincipalsUpdate, huma.Operation{
		OperationID: "set-principal-roles", Method: http.MethodPut, Path: "/iam/bindings/principals/{principal}", Summary: "Replace a principal's roles", MaxBodyBytes: 8192,
	}, func(ctx context.Context, in *setPrincipalRolesInput) (*bindingOutput, error) {
		principal, err := access.ParsePrincipal(in.Principal)
		if err != nil {
			return nil, s.apiError(ctx, "set the binding", err)
		}
		if err := s.changeBindings(ctx, accessStore.BindingChange{
			Scope: accessStore.BindingScope{Principal: in.Principal}, Replace: true,
			Entries: []access.BindingEntry{{Principal: principal, Roles: in.Body.Roles}},
			IfMatch: in.IfMatch, IfNoneMatch: in.IfNoneMatch, AllowMissing: in.AllowMissing,
		}); err != nil {
			return nil, err
		}
		return s.principalBinding(ctx, in.Principal, true)
	})
	mount(group, access.IAMBindingsPrincipalsUpdate, huma.Operation{
		OperationID: "patch-principal-roles", Method: http.MethodPatch, Path: "/iam/bindings/principals/{principal}", Summary: "Grant or revoke a principal's roles", MaxBodyBytes: 8192,
	}, func(ctx context.Context, in *patchPrincipalRolesInput) (*bindingOutput, error) {
		principal, err := access.ParsePrincipal(in.Principal)
		if err != nil {
			return nil, s.apiError(ctx, "change the binding", err)
		}
		if err := checkRoleOverlap(in.Body.Add, in.Body.Remove); err != nil {
			return nil, err
		}
		if err := s.changeBindings(ctx, accessStore.BindingChange{
			Scope:  accessStore.BindingScope{Principal: in.Principal},
			Add:    []access.BindingEntry{{Principal: principal, Roles: in.Body.Add}},
			Remove: []access.BindingEntry{{Principal: principal, Roles: in.Body.Remove}},
		}); err != nil {
			return nil, err
		}
		return s.principalBinding(ctx, in.Principal, true)
	})
	mount(group, access.IAMBindingsPrincipalsDelete, huma.Operation{
		OperationID: "delete-principal-bindings", Method: http.MethodDelete, Path: "/iam/bindings/principals/{principal}", Summary: "Revoke a principal's roles", DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *principalParam) (*struct{}, error) {
		return nil, s.apiError(ctx, "delete the binding", s.options.Accounts.DeleteBindings(ctx, accessStore.BindingScope{Principal: in.Principal}, s.options.Now()))
	})
}

func (s *Server) changeBindings(ctx context.Context, change accessStore.BindingChange) error {
	change.Actor, _ = CallerOf(ctx)
	return s.apiError(ctx, "change the bindings", s.options.Accounts.ChangeBindings(ctx, change, s.options.Now()))
}

func (s *Server) bindingPage(ctx context.Context, scope accessStore.BindingScope, prefix, after string, limit int) (*bindingsOutput, error) {
	page, err := s.options.Accounts.ReadBindings(ctx, scope, prefix, after, limit)
	if err != nil {
		return nil, s.apiError(ctx, "read the bindings", err)
	}
	answer := &bindingsOutput{ETag: page.ETag}
	answer.Body.Items = make([]BindingBody, 0, len(page.Entries))
	for _, entry := range page.Entries {
		answer.Body.Items = append(answer.Body.Items, bindingOf(entry.Principal, entry.Roles))
	}
	answer.Body.Next = page.Next
	return answer, nil
}

func (s *Server) principalBinding(ctx context.Context, raw string, allowEmpty bool) (*bindingOutput, error) {
	page, err := s.options.Accounts.ReadBindings(ctx, accessStore.BindingScope{Principal: raw}, "", "", 1)
	if err != nil {
		return nil, s.apiError(ctx, "read the binding", err)
	}
	if len(page.Entries) == 0 && !allowEmpty {
		return nil, s.apiError(ctx, "read the binding", access.ErrNoBinding)
	}
	principal, err := access.ParsePrincipal(raw)
	if err != nil {
		return nil, s.apiError(ctx, "read the binding", err)
	}
	var roles []access.Role
	if len(page.Entries) > 0 {
		roles = page.Entries[0].Roles
	}
	return &bindingOutput{ETag: page.ETag, Body: bindingOf(principal, roles)}, nil
}

func roleEntries(raw []string, role access.Role) ([]access.BindingEntry, error) {
	principals, err := parsePrincipals(raw)
	if err != nil {
		return nil, err
	}
	entries := make([]access.BindingEntry, 0, len(principals))
	for _, principal := range principals {
		entries = append(entries, access.BindingEntry{Principal: principal, Roles: []access.Role{role}})
	}
	return entries, nil
}

// parsePrincipals parses every principal string, in order, refusing a
// repeated one.
func parsePrincipals(raw []string) ([]access.Principal, error) {
	seen := map[string]bool{}
	result := make([]access.Principal, 0, len(raw))
	for _, one := range raw {
		principal, err := access.ParsePrincipal(one)
		if err != nil {
			return nil, err
		}
		if seen[principal.String()] {
			return nil, NewErrorf(InvalidArgument, "principal %s is repeated", truncateDiagnostic(principal.String()))
		}
		seen[principal.String()] = true
		result = append(result, principal)
	}
	return result, nil
}

// checkNoOverlap refuses a principal string present in both an add and a
// remove list.
func checkNoOverlap(add, remove []string) error {
	removed := map[string]bool{}
	for _, one := range remove {
		removed[one] = true
	}
	for _, one := range add {
		if removed[one] {
			return NewErrorf(InvalidArgument, "%s cannot be both added and removed", truncateDiagnostic(one))
		}
	}
	return nil
}

// checkRoleOverlap refuses a role present in both an add and a remove list.
func checkRoleOverlap(add, remove []access.Role) error {
	removed := map[access.Role]bool{}
	for _, one := range remove {
		removed[one] = true
	}
	for _, one := range add {
		if removed[one] {
			return NewErrorf(InvalidArgument, "%s cannot be both added and removed", truncateDiagnostic(string(one)))
		}
	}
	return nil
}
