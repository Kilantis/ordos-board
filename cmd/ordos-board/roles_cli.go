package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func roleList(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	args, err := remoteArguments("ordos-board role list", out, args)
	if err != nil {
		return err
	}
	if len(args) != 0 {
		return fmt.Errorf("usage: ordos-board role list")
	}
	var result any
	if err := c.call(ctx, http.MethodGet, "/iam/roles", nil, nil, &result); err != nil {
		return err
	}
	return printJSON(out, result)
}

func roleShow(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	args, err := remoteArguments("ordos-board role show", out, args)
	if err != nil {
		return err
	}
	if len(args) != 1 {
		return fmt.Errorf("usage: ordos-board role show <name>")
	}
	var result any
	if err := c.call(ctx, http.MethodGet, "/iam/roles/"+url.PathEscape(args[0]), nil, nil, &result); err != nil {
		return err
	}
	return printJSON(out, result)
}

// roleSave creates a role when allowMissing is true; otherwise the role must exist.
func roleSave(allowMissing bool) verbFunc {
	return func(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
		flags := flag.NewFlagSet("ordos-board role create/update", flag.ContinueOnError)
		etag := flags.String("etag", "", "refuse to replace any other version than this one, from role show")
		permissions := &repeatedFlag{}
		flags.Var(permissions, "permission", "one permission, repeatable; full replacement of the role's permissions")
		if err := parseRemoteFlags(flags, out, args); err != nil {
			return err
		}
		if flags.NArg() != 1 || len(permissions.values) == 0 {
			return fmt.Errorf("usage: ordos-board role create|update <name> --permission P (repeatable) [--etag ETAG]")
		}
		body := map[string]any{"permissions": permissions.orEmpty()}
		var query url.Values
		headers := matching(*etag)
		if allowMissing {
			query = url.Values{"allowMissing": {"true"}}
			headers.Set("If-None-Match", "*")
		}
		var result any
		if err := c.callHeaders(ctx, http.MethodPut, "/iam/roles/"+url.PathEscape(flags.Arg(0)), query, body, &result, headers, nil); err != nil {
			return err
		}
		return printJSON(out, result)
	}
}

func roleDelete(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	flags := flag.NewFlagSet("ordos-board role delete", flag.ContinueOnError)
	etag := flags.String("etag", "", "refuse to delete any other version than this one, from role show")
	if err := parseRemoteFlags(flags, out, args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return fmt.Errorf("usage: ordos-board role delete <name> [--etag ETAG]")
	}
	return c.callHeaders(ctx, http.MethodDelete, "/iam/roles/"+url.PathEscape(flags.Arg(0)), nil, nil, nil, matching(*etag), nil)
}

// matching asks for the version named by etag, or for any without one. Its
// quotes may not have survived the shell.
func matching(etag string) http.Header {
	if etag == "" {
		return http.Header{}
	}
	return http.Header{"If-Match": {strconv.Quote(strings.Trim(etag, `"`))}}
}

func permissionList(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	args, err := remoteArguments("ordos-board permission list", out, args)
	if err != nil {
		return err
	}
	if len(args) != 0 {
		return fmt.Errorf("usage: ordos-board permission list")
	}
	var result any
	if err := c.call(ctx, http.MethodGet, "/iam/permissions", nil, nil, &result); err != nil {
		return err
	}
	return printJSON(out, result)
}
