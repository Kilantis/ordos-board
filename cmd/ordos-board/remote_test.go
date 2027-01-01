package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"strings"
	"testing"
)

func TestRemoteHelpWithoutLogin(t *testing.T) {
	for _, command := range []string{"user create", "user show", "role update", "federation update", "federation attribute", "federation subject set", "service-account key", "service-account key generate", "iam-binding update"} {
		t.Run(command, func(t *testing.T) {
			args := strings.Fields(command)
			var output bytes.Buffer
			handled, err := runRemote(context.Background(), &output, args[0], append(args[1:], "--help"))
			if !handled || (err != nil && !errors.Is(err, flag.ErrHelp)) {
				t.Fatalf("help: %v", err)
			}
			if output.Len() == 0 {
				t.Fatal("empty help")
			}
		})
	}
}

func TestRemoteFlagsAfterArguments(t *testing.T) {
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	roles := &repeatedFlag{}
	flags.Var(roles, "role", "role")
	enabled := flags.Bool("enabled", true, "enabled")
	var output bytes.Buffer
	if err := parseRemoteFlags(flags, &output, []string{"release", "--role", "reader", "--enabled=false", "--role=editor"}); err != nil {
		t.Fatal(err)
	}
	if flags.NArg() != 1 || flags.Arg(0) != "release" || *enabled || strings.Join(roles.values, ",") != "reader,editor" {
		t.Fatalf("args=%v roles=%v enabled=%v", flags.Args(), roles.values, *enabled)
	}
}

func TestMissingFlagValueNeverConsumesAccount(t *testing.T) {
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	flags.String("name", "", "display name")
	var out bytes.Buffer
	if err := parseRemoteFlags(flags, &out, []string{"ana", "--name"}); err == nil {
		t.Error("accepted missing flag value")
	}
}

func TestRemoteFlagsKeepEndOfOptions(t *testing.T) {
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	local := flags.Bool("local", false, "local only")
	var out bytes.Buffer
	if err := parseRemoteFlags(flags, &out, []string{"--", "--local"}); err != nil || *local || flags.Arg(0) != "--local" {
		t.Errorf("positional treated as flag: %v", err)
	}
}

func TestServerMustBeAnOrigin(t *testing.T) {
	for _, server := range []string{"ftp://example.test", "https://name:secret@example.test", "https://example.test?", "https://example.test/path", "//example.test"} {
		if err := checkServerOrigin(server); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("invalid origin result: %v", err)
		}
	}
	for _, server := range []string{"http://example.test", "http://[::1]:8081", "https://board.example.test"} {
		if err := checkServerOrigin(server); err != nil {
			t.Error(err)
		}
	}
}
