package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

func bindingList(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	flags := flag.NewFlagSet("ordos-board iam-binding list", flag.ContinueOnError)
	principalPrefix := flags.String("principal-prefix", "", "prefix match on the principal string")
	role := flags.String("role", "", "filter by assigned role")
	after := flags.String("after", "", "the last principal from the previous page")
	limit := flags.Int("limit", 50, "maximum results per page")
	if err := parseRemoteFlags(flags, out, args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("usage: ordos-board iam-binding list [--principal-prefix P] [--role R] [--after PRINCIPAL] [--limit N]")
	}
	query := url.Values{}
	if *principalPrefix != "" {
		query.Set("principal", *principalPrefix)
	}
	if *role != "" {
		query.Set("role", *role)
	}
	if *after != "" {
		query.Set("after", *after)
	}
	query.Set("limit", fmt.Sprint(*limit))
	var result any
	if err := c.call(ctx, http.MethodGet, "/iam/bindings", query, nil, &result); err != nil {
		return err
	}
	return printJSON(out, result)
}

// bindingCreate requires a new binding; bindingUpdate requires an existing one.
func bindingCreate(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	return bindingSet(true)(ctx, c, out, args)
}

func bindingUpdate(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	return bindingSet(false)(ctx, c, out, args)
}

func bindingSet(allowMissing bool) verbFunc {
	return func(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
		flags := flag.NewFlagSet("ordos-board iam-binding create/update", flag.ContinueOnError)
		roles := &repeatedFlag{}
		flags.Var(roles, "role", "one role, repeatable; full replacement of the principal's roles")
		if err := parseRemoteFlags(flags, out, args); err != nil {
			return err
		}
		if flags.NArg() != 1 || len(roles.values) == 0 {
			return fmt.Errorf("usage: ordos-board iam-binding create|update <principal> --role R (repeatable)")
		}
		body := map[string]any{"roles": roles.orEmpty()}
		var query url.Values
		if allowMissing {
			query = url.Values{"allowMissing": {"true"}}
		}
		path := "/iam/bindings/principals/" + url.PathEscape(flags.Arg(0))
		headers := http.Header{}
		if allowMissing {
			headers.Set("If-None-Match", "*")
		} else {
			var responseHeaders http.Header
			if err := c.callHeaders(ctx, http.MethodGet, path, nil, nil, nil, nil, &responseHeaders); err != nil {
				return err
			}
			headers.Set("If-Match", versionOf(responseHeaders))
		}
		var result any
		if err := c.callHeaders(ctx, http.MethodPut, path, query, body, &result, headers, nil); err != nil {
			return err
		}
		return printJSON(out, result)
	}
}

func bindingShow(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	args, err := remoteArguments("ordos-board iam-binding show", out, args)
	if err != nil {
		return err
	}
	if len(args) != 1 {
		return fmt.Errorf("usage: ordos-board iam-binding show <principal>")
	}
	var result any
	if err := c.call(ctx, http.MethodGet, "/iam/bindings/principals/"+url.PathEscape(args[0]), nil, nil, &result); err != nil {
		return err
	}
	return printJSON(out, result)
}

func bindingDelete(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	args, err := remoteArguments("ordos-board iam-binding delete", out, args)
	if err != nil {
		return err
	}
	if len(args) != 1 {
		return fmt.Errorf("usage: ordos-board iam-binding delete <principal>")
	}
	return c.call(ctx, http.MethodDelete, "/iam/bindings/principals/"+url.PathEscape(args[0]), nil, nil, nil)
}
