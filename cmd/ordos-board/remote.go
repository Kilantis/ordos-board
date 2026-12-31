package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func credentialsFile() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "ordos-board", "credentials.json"), nil
}

type storedCredential struct {
	Server  string    `json:"server"`
	Kind    string    `json:"kind"` // "session" or "token"
	Account string    `json:"account,omitempty"`
	Token   string    `json:"token"`
	CSRF    string    `json:"csrf,omitempty"`
	Expires time.Time `json:"expires"`
}

const (
	credentialSession = "session"
	credentialToken   = "token"
)

// checkServerOrigin requires an HTTP or HTTPS origin and nothing after it.
func checkServerOrigin(server string) error {
	u, err := url.Parse(server)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Path != "" || u.ForceQuery || u.RawQuery != "" || strings.Contains(server, "#") {
		return fmt.Errorf("expected an http or https server origin without credentials, path, query or fragment")
	}
	return nil
}

func loadCredential() (storedCredential, error) {
	path, err := credentialsFile()
	if err != nil {
		return storedCredential{}, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return storedCredential{}, fmt.Errorf("not logged in; run `ordos-board login <url>` first")
		}
		return storedCredential{}, err
	}
	var credential storedCredential
	if err := json.Unmarshal(raw, &credential); err != nil {
		return storedCredential{}, fmt.Errorf("reading stored credentials: %w", err)
	}
	return credential, nil
}

func saveCredential(credential storedCredential) error {
	path, err := credentialsFile()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(credential, "", "  ")
	if err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".credentials-*")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	defer temporary.Close()
	if _, err := temporary.Write(encoded); err != nil {
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporary.Name(), path)
}

func clearCredential() error {
	path, err := credentialsFile()
	if err != nil {
		return err
	}
	err = os.Remove(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

type remoteClient struct {
	server     string
	credential storedCredential
	http       *http.Client
}

func newRemoteClient() (*remoteClient, error) {
	credential, err := loadCredential()
	if err != nil {
		return nil, err
	}
	if !credential.Expires.IsZero() && time.Now().After(credential.Expires) {
		return nil, fmt.Errorf("the stored credential expired at %s; run `ordos-board login %s` again", credential.Expires.Format(time.RFC3339), credential.Server)
	}
	return &remoteClient{server: credential.Server, credential: credential, http: &http.Client{Timeout: 30 * time.Second}}, nil
}

type apiFailure struct {
	Message string `json:"message"`
	Code    string `json:"code"`
}

// versionOf returns the ETag of an answer. A compressing proxy marks it as
// weak; it still names the version read.
func versionOf(headers http.Header) string { return strings.TrimPrefix(headers.Get("ETag"), "W/") }

func (c *remoteClient) call(ctx context.Context, method string, path string, query url.Values, body any, into any) error {
	return c.callHeaders(ctx, method, path, query, body, into, nil, nil)
}

func (c *remoteClient) callHeaders(ctx context.Context, method string, path string, query url.Values, body any, into any, headers http.Header, responseHeaders *http.Header) error {
	if c == nil {
		loaded, err := newRemoteClient()
		if err != nil {
			return err
		}
		return loaded.callHeaders(ctx, method, path, query, body, into, headers, responseHeaders)
	}
	address := strings.TrimSuffix(c.server, "/") + "/api/v1" + path
	if len(query) > 0 {
		address += "?" + query.Encode()
	}
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, address, reader)
	if err != nil {
		return err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	for name, values := range headers {
		request.Header[name] = values
	}
	switch c.credential.Kind {
	case credentialToken:
		request.Header.Set("Authorization", "Bearer "+c.credential.Token)
	case credentialSession:
		request.Header.Set("Cookie", sessionCookieName+"="+c.credential.Token)
		if c.credential.CSRF != "" {
			request.Header.Set("X-CSRF-Token", c.credential.CSRF)
		}
		request.Header.Set("Origin", c.server)
	}
	response, err := c.do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if responseHeaders != nil {
		*responseHeaders = response.Header.Clone()
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil {
		return err
	}
	if response.StatusCode >= 300 {
		var failure apiFailure
		if json.Unmarshal(raw, &failure) == nil && failure.Message != "" {
			return fmt.Errorf("%s", failure.Message)
		}
		return fmt.Errorf("HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(raw)))
	}
	if into == nil || len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, into)
}

// do keeps credentials and request bodies at the configured server: a
// redirect is reported, never followed.
func (c *remoteClient) do(request *http.Request) (*http.Response, error) {
	client := *c.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode >= 300 && response.StatusCode < 400 {
		if target, err := response.Location(); err == nil {
			response.Body.Close()
			target = &url.URL{Scheme: target.Scheme, Host: target.Host}
			return nil, fmt.Errorf("the server redirected to %s, which is not followed; if it moved, log in with its new address", target)
		}
	}
	return response, nil
}

const sessionCookieName = "__Host-ordos-board-session"

func printJSON(out io.Writer, v any) error {
	encoded, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, string(encoded))
	return err
}

func readFile(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func parseRemoteFlags(flags *flag.FlagSet, out io.Writer, args []string) error {
	flags.SetOutput(out)
	var options, positional []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			positional = append(positional, arg)
			continue
		}
		options = append(options, arg)
		name, _, hasValue := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		option := flags.Lookup(name)
		if option == nil || hasValue {
			continue
		}
		if boolean, ok := option.Value.(interface{ IsBoolFlag() bool }); ok && boolean.IsBoolFlag() {
			continue
		}
		if i+1 == len(args) {
			return fmt.Errorf("--%s requires a value", name)
		}
		i++
		options = append(options, args[i])
	}
	return flags.Parse(append(append(options, "--"), positional...))
}

func remoteArguments(name string, out io.Writer, args []string) ([]string, error) {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	if err := parseRemoteFlags(flags, out, args); err != nil {
		return nil, err
	}
	return flags.Args(), nil
}
