package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"sort"
)

type verbFunc func(ctx context.Context, c *remoteClient, out io.Writer, args []string) error

type verb struct {
	summary string
	run     verbFunc
}

type nounTable struct {
	summary string
	order   []string
	verbs   map[string]verb
}

func newNoun(summary string, entries ...struct {
	name string
	v    verb
}) nounTable {
	table := nounTable{summary: summary, verbs: map[string]verb{}}
	for _, entry := range entries {
		table.order = append(table.order, entry.name)
		table.verbs[entry.name] = entry.v
	}
	return table
}

func entry(name, summary string, run verbFunc) struct {
	name string
	v    verb
} {
	return struct {
		name string
		v    verb
	}{name, verb{summary: summary, run: run}}
}

func identityVerbs(r identityCommands) nounTable {
	return newNoun(r.noun+" accounts",
		entry("list", "List "+r.noun+" accounts", r.list),
		entry("show", "Read one "+r.noun+" account", r.show),
		entry("create", "Create a "+r.noun+" account", r.create),
		entry("update", "Update a "+r.noun+" account", r.update),
		entry("delete", "Delete a "+r.noun+" account", r.delete),
	)
}

func serviceAccountKeyVerbs() nounTable {
	r := identityCommands{noun: "service-account", path: "/iam/serviceAccounts"}
	return newNoun("a service account's public keys",
		entry("list", "List public keys", r.keyList),
		entry("generate", "Download new credentials", r.keyGenerate),
		entry("add", "Register or generate a key", r.keyAdd),
		entry("delete", "Revoke a key", r.keyDelete),
	)
}

func federationAttributeVerbs() nounTable {
	return newNoun("render named attributes from token claims",
		entry("add", "Add or replace an attribute template", federationAttribute(true)),
		entry("remove", "Remove an attribute", federationAttribute(false)),
	)
}

func federationSubjectVerbs() nounTable {
	return newNoun("configure the template that identifies an external caller",
		entry("set", "Set the identity template", federationSubjectSet),
	)
}

func remoteNouns() map[string]nounTable {
	nouns := map[string]nounTable{
		"user": identityVerbs(identityCommands{noun: "user", path: "/iam/users"}),
		"role": newNoun("custom roles",
			entry("list", "List every role, builtin and custom", roleList),
			entry("show", "Read one role's permissions", roleShow),
			entry("create", "Create a custom role", roleSave(true)),
			entry("update", "Replace a custom role's permissions", roleSave(false)),
			entry("delete", "Delete a custom role", roleDelete),
		),
		"permission": newNoun("the permission catalog",
			entry("list", "List every permission this server knows", permissionList),
		),
		"federation": newNoun("trusted external token issuers",
			entry("list", "List federations", federationList),
			entry("show", "Read one federation", federationShow),
			entry("create", "Trust a new external token issuer", federationCreate),
			entry("update", "Update issuer, audiences and discovery settings", federationUpdate),
			entry("delete", "Delete a federation and its grants", federationDelete),
			entry("enable", "Re-enable a federation", federationSetEnabled(true)),
			entry("disable", "Disable a federation immediately", federationSetEnabled(false)),
		),
		"iam-binding": newNoun("central principal-to-roles bindings",
			entry("list", "List every principal's roles", bindingList),
			entry("create", "Create a binding for a principal that has none yet", bindingCreate),
			entry("show", "Read one binding", bindingShow),
			entry("update", "Replace a principal's roles", bindingUpdate),
			entry("delete", "Delete a binding", bindingDelete),
		),
		"service-account": identityVerbs(identityCommands{noun: "service-account", path: "/iam/serviceAccounts"}),
	}
	// attribute, subject and key take a nested command of their own; they are
	// listed here so top-level help shows them, and dispatched in runRemote by
	// looking up the same table a second time.
	federation := nouns["federation"]
	federation.order = append(federation.order, "attribute", "subject")
	federation.verbs["attribute"] = verb{summary: "Render attributes from claims (see `ordos-board federation attribute --help`)"}
	federation.verbs["subject"] = verb{summary: "Set the identity template (see `ordos-board federation subject --help`)"}
	nouns["federation"] = federation

	serviceAccount := nouns["service-account"]
	serviceAccount.order = append(serviceAccount.order, "key")
	serviceAccount.verbs["key"] = verb{summary: "Manage public keys (see `ordos-board service-account key --help`)"}
	nouns["service-account"] = serviceAccount
	return nouns
}

func dispatchVerb(ctx context.Context, c *remoteClient, out io.Writer, noun string, table nounTable, args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		printNounHelp(out, noun, table)
		return nil
	}
	chosen, known := table.verbs[args[0]]
	if !known {
		printNounHelp(out, noun, table)
		return fmt.Errorf("ordos-board %s: unknown command %q", noun, args[0])
	}
	if slices.Contains(args[1:], "--help") || slices.Contains(args[1:], "-h") {
		fmt.Fprintf(out, "%s\n\n", chosen.summary)
	}
	err := chosen.run(ctx, c, out, args[1:])
	if errors.Is(err, flag.ErrHelp) {
		err = nil
	}
	return err
}

func runRemote(ctx context.Context, out io.Writer, command string, args []string) (bool, error) {
	switch command {
	case "login":
		return true, loginCommand(ctx, out, args)
	case "logout":
		return true, logoutCommand(ctx, out, args)
	}
	nouns := remoteNouns()
	table, known := nouns[command]
	if !known {
		return false, nil
	}
	var client *remoteClient
	if len(args) > 0 {
		switch {
		case command == "federation" && args[0] == "attribute":
			return true, dispatchVerb(ctx, client, out, "federation attribute", federationAttributeVerbs(), args[1:])
		case command == "federation" && args[0] == "subject":
			return true, dispatchVerb(ctx, client, out, "federation subject", federationSubjectVerbs(), args[1:])
		case command == "service-account" && args[0] == "key":
			return true, dispatchVerb(ctx, client, out, "service-account key", serviceAccountKeyVerbs(), args[1:])
		}
	}
	return true, dispatchVerb(ctx, client, out, command, table, args)
}

func printRemoteHelp(out io.Writer) {
	fmt.Fprintln(out, "Remote commands (act on a server named by `ordos-board login <url>`):")
	fmt.Fprintln(out, "  ordos-board login <url> [--account ID] [--password PASS] [--credentials FILE]")
	fmt.Fprintln(out, "  ordos-board logout [--local]")
	names := make([]string, 0)
	for name := range remoteNouns() {
		names = append(names, name)
	}
	sort.Strings(names)
	nouns := remoteNouns()
	for _, name := range names {
		fmt.Fprintf(out, "  ordos-board %s <command> ...   %s\n", name, nouns[name].summary)
	}
	fmt.Fprintln(out, "Run `ordos-board <resource> --help` for its commands.")
}

func printNounHelp(out io.Writer, noun string, table nounTable) {
	fmt.Fprintf(out, "ordos-board %s: %s\n", noun, table.summary)
	for _, name := range table.order {
		fmt.Fprintf(out, "  ordos-board %s %s   %s\n", noun, name, table.verbs[name].summary)
	}
}
