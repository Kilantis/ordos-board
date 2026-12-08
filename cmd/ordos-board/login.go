package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"code.kilantis.com/ordos-board/internal/access"
)

// loginCommand signs in to a remote ordos-board server and stores the resulting
// credential locally, the same way every other remote command reads it. A
// person authenticates with their account and password; a service account
// authenticates by signing an assertion with a downloaded ServiceCredentials
// file, mirroring the shape `ordos-board service-account key add` and ordos's own key
// download already produce.
func loginCommand(ctx context.Context, out io.Writer, args []string) error {
	flags := flag.NewFlagSet("ordos-board login", flag.ContinueOnError)
	account := flags.String("account", "", "the account to sign in as (a person's login)")
	password := flags.String("password", "", "the account's password; prompted for if omitted")
	credentialsPath := flags.String("credentials", "", "a service account credentials file (from `ordos-board service-account key add`), instead of a person's password")
	flags.Usage = func() {
		fmt.Fprint(flags.Output(), "Usage: ordos-board login <url> [--account ID] [--password PASS] [--credentials FILE]\n\n"+
			"Signs in to an ordos-board server and stores the credential for later remote commands.\n\n")
		flags.PrintDefaults()
	}
	if err := parseRemoteFlags(flags, out, args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		flags.Usage()
		return fmt.Errorf("exactly one server url is required")
	}
	server := strings.TrimSuffix(flags.Arg(0), "/")
	if _, err := url.ParseRequestURI(server); err != nil {
		return fmt.Errorf("invalid server url %q: %w", server, err)
	}

	client := &remoteClient{server: server, http: &http.Client{Timeout: 30 * time.Second}}

	if *credentialsPath != "" {
		raw, err := os.ReadFile(*credentialsPath)
		if err != nil {
			return err
		}
		var stored access.ServiceCredentials
		if err := json.Unmarshal(raw, &stored); err != nil {
			return fmt.Errorf("reading %s: %w", *credentialsPath, err)
		}
		assertion, err := stored.Assertion(server, time.Now())
		if err != nil {
			return err
		}
		var exchanged struct {
			AccessToken string    `json:"accessToken"`
			Expires     time.Time `json:"expires"`
		}
		if err := client.call(ctx, http.MethodPost, "/auth/token", nil,
			map[string]string{"assertion": assertion}, &exchanged); err != nil {
			return fmt.Errorf("exchanging the assertion: %w", err)
		}
		if err := saveCredential(storedCredential{
			Server: server, Kind: credentialToken, Account: stored.Account,
			Token: exchanged.AccessToken, Expires: exchanged.Expires,
		}); err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "Logged in as %s on %s.\n", stored.Account, server)
		return err
	}

	if *account == "" {
		fmt.Fprint(out, "Account: ")
		line, err := readLine()
		if err != nil {
			return err
		}
		*account = strings.TrimSpace(line)
	}
	if *password == "" {
		fmt.Fprint(out, "Password: ")
		read, err := readPassword()
		if err != nil {
			return err
		}
		fmt.Fprintln(out)
		*password = read
	}
	token, expires, session, err := signIn(ctx, client, *account, *password)
	if err != nil {
		return err
	}
	if err := saveCredential(storedCredential{
		Server: server, Kind: credentialSession, Account: session.Account.ID,
		Token: token, CSRF: session.CSRF, Expires: expires,
	}); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Logged in as %s on %s.\n", session.Account.ID, server)
	return err
}

type sessionBody struct {
	Account struct {
		ID string `json:"id"`
	} `json:"account"`
	CSRF string `json:"csrf"`
}

// signIn issues the sign-in request directly, rather than through
// remoteClient.call, because it needs the session token from Set-Cookie
// alongside the JSON body — one request, not two, so a rate-limited or
// otherwise fragile sign-in path is not exercised twice for one login.
func signIn(ctx context.Context, client *remoteClient, account, password string) (token string, expires time.Time, body sessionBody, err error) {
	encoded, err := json.Marshal(map[string]string{"account": account, "password": password})
	if err != nil {
		return "", time.Time{}, sessionBody{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, client.server+"/api/v1/auth/login", bytes.NewReader(encoded))
	if err != nil {
		return "", time.Time{}, sessionBody{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", client.server)
	response, err := client.do(request)
	if err != nil {
		return "", time.Time{}, sessionBody{}, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<16))
	if err != nil {
		return "", time.Time{}, sessionBody{}, err
	}
	if response.StatusCode != http.StatusOK {
		var failure apiFailure
		if json.Unmarshal(raw, &failure) == nil && failure.Message != "" {
			return "", time.Time{}, sessionBody{}, fmt.Errorf("%s", failure.Message)
		}
		return "", time.Time{}, sessionBody{}, fmt.Errorf("HTTP %d signing in", response.StatusCode)
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return "", time.Time{}, sessionBody{}, err
	}
	for _, cookie := range response.Cookies() {
		if cookie.Name == sessionCookieName {
			return cookie.Value, cookie.Expires, body, nil
		}
	}
	return "", time.Time{}, sessionBody{}, fmt.Errorf("server did not return a session cookie")
}

// logoutCommand attempts to revoke a stored browser session and forgets the
// credential locally. Service tokens expire normally; there is no logout API for them.
func logoutCommand(ctx context.Context, out io.Writer, args []string) error {
	flags := flag.NewFlagSet("ordos-board logout", flag.ContinueOnError)
	local := flags.Bool("local", false, "forget the local credential without contacting the server")
	if err := parseRemoteFlags(flags, out, args); err != nil {
		return err
	}
	credential, err := loadCredential()
	if err != nil {
		return clearCredential()
	}
	if !*local && credential.Kind == credentialSession {
		client := &remoteClient{server: credential.Server, credential: credential, http: &http.Client{Timeout: 30 * time.Second}}
		_ = client.call(ctx, http.MethodPost, "/auth/logout", nil, nil, nil)
	}
	if err := clearCredential(); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "Logged out.")
	return err
}

// readLine and readPassword isolate terminal interaction so login stays
// testable without a real terminal.
var readLine = func() (string, error) {
	var line string
	_, err := fmt.Scanln(&line)
	return line, err
}

var readPassword = func() (string, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err == io.EOF && len(line) > 0 {
			err = nil
		}
		// Strip the line ending, preserving spaces that belong to the password.
		line = strings.TrimSuffix(line, "\n")
		return strings.TrimSuffix(line, "\r"), err
	}
	read, err := term.ReadPassword(int(os.Stdin.Fd()))
	return string(read), err
}
