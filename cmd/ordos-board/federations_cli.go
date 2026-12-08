package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
)

// federationWire mirrors the server's FederationBody shape closely enough
// for the CLI to read one back, adjust one field, and PUT the whole thing:
// PUT is a full replace, so `federation attribute add` and `federation
// subject set` are read-modify-write conveniences, not partial-update calls.
// Templates are sent exactly as typed: their rendered values are matched
// literally, so no whitespace is trimmed.
type federationWire struct {
	ID           string          `json:"id"`
	Name         string          `json:"name,omitempty"`
	Issuer       string          `json:"issuer"`
	DiscoveryURL *string         `json:"discoveryURL,omitempty"`
	Audiences    []string        `json:"audiences"`
	CABundle     *string         `json:"caBundle,omitempty"`
	Attributes   []attributeWire `json:"attributes"`
	Subject      subjectWire     `json:"subject"`
	Enabled      bool            `json:"enabled"`
}

type attributeWire struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type subjectWire struct {
	Value string `json:"value"`
}

func federationList(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	flags := flag.NewFlagSet("ordos-board federation list", flag.ContinueOnError)
	after := flags.String("after", "", "the last id from the previous page")
	limit := flags.Int("limit", 50, "maximum results per page")
	if err := parseRemoteFlags(flags, out, args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("usage: ordos-board federation list [--after ID] [--limit N]")
	}
	var result any
	if err := c.call(ctx, http.MethodGet, "/federations", url.Values{"after": {*after}, "limit": {strconv.Itoa(*limit)}}, nil, &result); err != nil {
		return err
	}
	return printJSON(out, result)
}

func federationShow(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	args, err := remoteArguments("ordos-board federation show", out, args)
	if err != nil {
		return err
	}
	if len(args) != 1 {
		return fmt.Errorf("usage: ordos-board federation show <id>")
	}
	var result any
	if err := c.call(ctx, http.MethodGet, "/federations/"+url.PathEscape(args[0]), nil, nil, &result); err != nil {
		return err
	}
	return printJSON(out, result)
}

func federationCreate(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	flags := flag.NewFlagSet("ordos-board federation create", flag.ContinueOnError)
	issuer := flags.String("issuer", "", "the token issuer's exact iss value (a URL)")
	name := flags.String("name", "", "optional display name")
	discoveryURL := flags.String("discovery-url", "", "override the default issuer + /.well-known/openid-configuration")
	caBundleFile := flags.String("ca-bundle", "", "a file of extra trusted PEM CA certificate(s) for a privately-hosted issuer; TLS verification is never disabled")
	subject := flags.String("subject", "{{sub}}", "the identity template, such as {{repository}}:{{ref}}")
	audiences := &repeatedFlag{}
	flags.Var(audiences, "audience", "one accepted audience, repeatable; at least one is required")
	if err := parseRemoteFlags(flags, out, args); err != nil {
		return err
	}
	if flags.NArg() != 1 || *issuer == "" || len(audiences.values) == 0 {
		return fmt.Errorf("usage: ordos-board federation create <id> --issuer URL --audience AUD (repeatable) [--subject TEMPLATE] [--discovery-url URL] [--ca-bundle FILE] [--name NAME]")
	}
	body := federationWire{
		ID: flags.Arg(0), Name: *name, Issuer: *issuer, Audiences: audiences.values,
		Attributes: []attributeWire{}, Subject: subjectWire{Value: *subject}, Enabled: true,
	}
	if *discoveryURL != "" {
		body.DiscoveryURL = discoveryURL
	}
	if *caBundleFile != "" {
		bundle, err := readFile(*caBundleFile)
		if err != nil {
			return err
		}
		body.CABundle = &bundle
	}
	var result any
	if err := c.call(ctx, http.MethodPost, "/federations", nil, body, &result); err != nil {
		return err
	}
	return printJSON(out, result)
}

func federationDelete(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	args, err := remoteArguments("ordos-board federation delete", out, args)
	if err != nil {
		return err
	}
	if len(args) != 1 {
		return fmt.Errorf("usage: ordos-board federation delete <id>")
	}
	return c.call(ctx, http.MethodDelete, "/federations/"+url.PathEscape(args[0]), nil, nil, nil)
}

func federationSetEnabled(enabled bool) func(context.Context, *remoteClient, io.Writer, []string) error {
	command := "enable"
	if !enabled {
		command = "disable"
	}
	return func(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
		args, err := remoteArguments("ordos-board federation "+command, out, args)
		if err != nil {
			return err
		}
		if len(args) != 1 {
			return fmt.Errorf("usage: ordos-board federation %s <id>", command)
		}
		current, etag, err := getFederation(ctx, c, args[0])
		if err != nil {
			return err
		}
		current.Enabled = enabled
		var result any
		if err := putFederation(ctx, c, current, etag, &result); err != nil {
			return err
		}
		return printJSON(out, result)
	}
}

func federationAttribute(add bool) func(context.Context, *remoteClient, io.Writer, []string) error {
	command := "remove"
	if add {
		command = "add"
	}
	return func(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
		flags := flag.NewFlagSet("ordos-board federation attribute "+command, flag.ContinueOnError)
		name := flags.String("name", "", "the attribute name")
		value := flags.String("value", "", "the value template over the verified claims, such as {{repository}}:{{ref}} (add only)")
		if err := parseRemoteFlags(flags, out, args); err != nil {
			return err
		}
		if flags.NArg() != 1 || *name == "" {
			return fmt.Errorf("usage: ordos-board federation attribute %s <id> --name N [--value TEMPLATE]", command)
		}
		current, etag, err := getFederation(ctx, c, flags.Arg(0))
		if err != nil {
			return err
		}
		if add {
			if *value == "" {
				return fmt.Errorf("--value is required to add an attribute")
			}
			replaced := false
			for i, attribute := range current.Attributes {
				if attribute.Name == *name {
					current.Attributes[i].Value = *value
					replaced = true
				}
			}
			if !replaced {
				current.Attributes = append(current.Attributes, attributeWire{Name: *name, Value: *value})
			}
		} else {
			kept := current.Attributes[:0]
			for _, attribute := range current.Attributes {
				if attribute.Name != *name {
					kept = append(kept, attribute)
				}
			}
			current.Attributes = kept
		}
		var result any
		if err := putFederation(ctx, c, current, etag, &result); err != nil {
			return err
		}
		return printJSON(out, result)
	}
}

func federationSubjectSet(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	flags := flag.NewFlagSet("ordos-board federation subject set", flag.ContinueOnError)
	value := flags.String("value", "", "the identity template, such as {{repository}}:{{ref}}")
	if err := parseRemoteFlags(flags, out, args); err != nil {
		return err
	}
	if flags.NArg() != 1 || *value == "" {
		return fmt.Errorf("usage: ordos-board federation subject set <id> --value TEMPLATE")
	}
	current, etag, err := getFederation(ctx, c, flags.Arg(0))
	if err != nil {
		return err
	}
	current.Subject = subjectWire{Value: *value}
	var result any
	if err := putFederation(ctx, c, current, etag, &result); err != nil {
		return err
	}
	return printJSON(out, result)
}

// getFederation reads a federation and the ETag that replacing it requires.
func getFederation(ctx context.Context, c *remoteClient, id string) (federationWire, string, error) {
	var current federationWire
	var headers http.Header
	if err := c.callHeaders(ctx, http.MethodGet, "/federations/"+url.PathEscape(id), nil, nil, &current, nil, &headers); err != nil {
		return federationWire{}, "", err
	}
	return current, headers.Get("ETag"), nil
}

// putFederation replaces the federation read with the given ETag; the server
// refuses it if the federation changed since.
func putFederation(ctx context.Context, c *remoteClient, current federationWire, etag string, result any) error {
	headers := http.Header{}
	headers.Set("If-Match", etag)
	return c.callHeaders(ctx, http.MethodPut, "/federations/"+url.PathEscape(current.ID), nil, current, result, headers, nil)
}

func federationUpdate(ctx context.Context, c *remoteClient, out io.Writer, args []string) error {
	flags := flag.NewFlagSet("ordos-board federation update", flag.ContinueOnError)
	issuer := flags.String("issuer", "", "token issuer `URL`")
	name := flags.String("name", "", "display name")
	discovery := flags.String("discovery-url", "", "discovery document `URL`; empty uses the issuer default")
	ca := flags.String("ca-bundle", "", "extra trusted certificates from `FILE`; empty restores system trust")
	audiences := &repeatedFlag{}
	flags.Var(audiences, "audience", "accepted audience, repeat to replace the list")
	if err := parseRemoteFlags(flags, out, args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return fmt.Errorf("usage: ordos-board federation update ID [flags]")
	}
	current, etag, err := getFederation(ctx, c, flags.Arg(0))
	if err != nil {
		return err
	}
	provided := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { provided[f.Name] = true })
	if provided["issuer"] {
		current.Issuer = *issuer
	}
	if provided["name"] {
		current.Name = *name
	}
	if provided["discovery-url"] {
		current.DiscoveryURL = discovery
	}
	if provided["audience"] {
		current.Audiences = audiences.orEmpty()
	}
	if provided["ca-bundle"] {
		bundle := ""
		if *ca != "" {
			bundle, err = readFile(*ca)
			if err != nil {
				return err
			}
		}
		current.CABundle = &bundle
	}
	var result any
	if err := putFederation(ctx, c, current, etag, &result); err != nil {
		return err
	}
	return printJSON(out, result)
}
