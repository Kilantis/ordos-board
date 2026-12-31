package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"code.kilantis.com/ordos-board/internal/access"
)

// identityCommands implements the shared list/show/create/update/delete
// verbs for both `ordos-board user` and `ordos-board service-account`, which reach the
// same account-management routes under two path prefixes. Roles are not
// assigned here: they are granted through `ordos-board iam-binding`.
type identityCommands struct {
	noun string // "user" or "service-account"
	path string // "/iam/users" or "/iam/serviceAccounts"
}

func (r identityCommands) list(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	flags := flag.NewFlagSet("ordos-board "+r.noun+" list", flag.ContinueOnError)
	name := flags.String("name", "", "case-insensitive substring match on the id or display name")
	after := flags.String("after", "", "the last id from the previous page")
	limit := flags.Int("limit", 50, "maximum results per page")
	if err := parseRemoteFlags(flags, out, args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("usage: ordos-board %s list [--name TEXT] [--after ID] [--limit N]", r.noun)
	}
	var result any
	query := url.Values{"name": {*name}, "after": {*after}, "limit": {strconv.Itoa(*limit)}}
	if err := c.call(ctx, http.MethodGet, r.path, query, nil, &result); err != nil {
		return err
	}
	return printJSON(out, result)
}

func (r identityCommands) show(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	args, err := remoteArguments("ordos-board "+r.noun+" show", out, args)
	if err != nil {
		return err
	}
	if len(args) != 1 {
		return fmt.Errorf("usage: ordos-board %s show <id>", r.noun)
	}
	var result any
	if err := c.call(ctx, http.MethodGet, r.path+"/"+url.PathEscape(args[0]), nil, nil, &result); err != nil {
		return err
	}
	return printJSON(out, result)
}

// create writes an account without role assignments: roles are granted
// separately, through `ordos-board iam-binding`.
func (r identityCommands) create(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	flags := flag.NewFlagSet("ordos-board "+r.noun+" create", flag.ContinueOnError)
	name := flags.String("name", "", "display name")
	var password string
	if r.noun == "user" {
		flags.StringVar(&password, "password", "", "account password")
	}
	enabled := flags.Bool("enabled", true, "whether the account may authenticate")
	if err := parseRemoteFlags(flags, out, args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return fmt.Errorf("usage: ordos-board %s create <id> [flags]", r.noun)
	}
	id := flags.Arg(0)
	body := map[string]any{"name": *name, "enabled": *enabled}
	if password != "" {
		body["password"] = password
	}
	var result any
	if err := c.call(ctx, http.MethodPost, r.path+"/"+url.PathEscape(id), nil, body, &result); err != nil {
		return err
	}
	return printJSON(out, result)
}

func (r identityCommands) update(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	flags := flag.NewFlagSet("ordos-board "+r.noun+" update", flag.ContinueOnError)
	name := flags.String("name", "", "display name")
	enabled := flags.String("enabled", "", "true or false; omit to leave it alone")
	var password string
	if r.noun == "user" {
		flags.StringVar(&password, "password", "", "reset the password; revokes every session")
	}
	if err := parseRemoteFlags(flags, out, args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return fmt.Errorf("usage: ordos-board %s update <id> [--name TEXT] [--enabled true|false]", r.noun)
	}
	id := flags.Arg(0)
	given := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { given[f.Name] = true })

	body := map[string]any{}
	if given["name"] {
		body["name"] = *name
	}
	if given["enabled"] {
		parsedEnabled, err := strconv.ParseBool(*enabled)
		if err != nil {
			return fmt.Errorf("--enabled must be true or false")
		}
		body["enabled"] = parsedEnabled
	}
	var result any
	if len(body) > 0 || password == "" {
		if err := c.call(ctx, http.MethodPatch, r.path+"/"+url.PathEscape(id), nil, body, &result); err != nil {
			return err
		}
	}
	// Reset last: resetting the caller's password revokes this session.
	if password != "" {
		if err := c.call(ctx, http.MethodPost, r.path+"/"+url.PathEscape(id)+":resetPassword", nil,
			map[string]string{"password": password}, nil); err != nil {
			return err
		}
	}
	if result == nil {
		return nil
	}
	return printJSON(out, result)
}

func (r identityCommands) delete(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	args, err := remoteArguments("ordos-board "+r.noun+" delete", out, args)
	if err != nil {
		return err
	}
	if len(args) != 1 {
		return fmt.Errorf("usage: ordos-board %s delete <id>", r.noun)
	}
	return c.call(ctx, http.MethodDelete, r.path+"/"+url.PathEscape(args[0]), nil, nil, nil)
}

// key implements `ordos-board service-account key ...`.
func (r identityCommands) keyList(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	args, err := remoteArguments("ordos-board service-account key list", out, args)
	if err != nil {
		return err
	}
	if len(args) != 1 {
		return fmt.Errorf("usage: ordos-board service-account key list <account>")
	}
	var result any
	if err := c.call(ctx, http.MethodGet, r.path+"/"+url.PathEscape(args[0])+"/keys", nil, nil, &result); err != nil {
		return err
	}
	return printJSON(out, result)
}

func (r identityCommands) keyAdd(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	flags := flag.NewFlagSet("ordos-board service-account key add", flag.ContinueOnError)
	publicKey := flags.String("public-key", "", "an Ed25519 public key in PEM; omit to have the server generate a pair")
	if err := parseRemoteFlags(flags, out, args); err != nil {
		return err
	}
	if flags.NArg() != 2 {
		return fmt.Errorf("usage: ordos-board service-account key add <account> <key-id> [--public-key PEM]")
	}
	body := map[string]any{"id": flags.Arg(1)}
	if *publicKey != "" {
		body["mode"] = "register"
		body["publicKey"] = *publicKey
	} else {
		body["mode"] = "generate"
	}
	var result any
	if err := c.call(ctx, http.MethodPost, r.path+"/"+url.PathEscape(flags.Arg(0))+"/keys", nil, body, &result); err != nil {
		return err
	}
	return printJSON(out, result)
}

func (r identityCommands) keyDelete(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	args, err := remoteArguments("ordos-board service-account key delete", out, args)
	if err != nil {
		return err
	}
	if len(args) != 2 {
		return fmt.Errorf("usage: ordos-board service-account key delete <account> <key-id>")
	}
	return c.call(ctx, http.MethodDelete, r.path+"/"+url.PathEscape(args[0])+"/keys/"+url.PathEscape(args[1]), nil, nil, nil)
}

// repeatedFlag collects a flag.Var'd string flag passed more than once.
type repeatedFlag struct {
	values []string
}

func (r *repeatedFlag) String() string {
	if r == nil {
		return ""
	}
	return strings.Join(r.values, ",")
}

// orEmpty ensures empty collections encode as [] rather than null.
func (r *repeatedFlag) orEmpty() []string {
	if r.values == nil {
		return []string{}
	}
	return r.values
}

func (r *repeatedFlag) Set(value string) error {
	r.values = append(r.values, value)
	return nil
}

func (r identityCommands) keyGenerate(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	flags := flag.NewFlagSet("ordos-board service-account key generate", flag.ContinueOnError)
	output := flags.String("output", "", "write credentials to `FILE` (required)")
	if err := parseRemoteFlags(flags, out, args); err != nil {
		return err
	}
	if flags.NArg() != 2 || *output == "" {
		return fmt.Errorf("usage: ordos-board service-account key generate ACCOUNT KEY --output FILE")
	}
	account, keyID := flags.Arg(0), flags.Arg(1)
	credentials, public, err := access.GenerateServiceCredentials(account, keyID)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(*output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	err = json.NewEncoder(file).Encode(credentials)
	if err = errors.Join(err, file.Close()); err == nil {
		err = c.call(ctx, http.MethodPost, r.path+"/"+url.PathEscape(account)+"/keys", nil,
			map[string]string{"mode": "register", "id": keyID, "publicKey": public}, nil)
	}
	if err != nil {
		os.Remove(*output)
		return err
	}
	_, err = fmt.Fprintln(out, "Credentials written to", *output)
	return err
}
