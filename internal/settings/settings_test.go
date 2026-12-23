package settings

import (
	"errors"
	"strings"
	"testing"
)

const config = `
listen: 127.0.0.1:8081
api-url: https://ordos-board.example.net
database:
  sqlite:
    path: data/ordos-board.db
store:
  disk:
    path: data/store
`

const protected = `{}`

func TestCompleteInstallationIsRead(t *testing.T) {
	settings, err := read([]byte(config), []byte(protected))
	if err != nil {
		t.Fatalf("reading the installation: %v", err)
	}
	if (len(settings.Listen) != 1 || settings.Listen[0] != "127.0.0.1:8081") || settings.APIURL != "https://ordos-board.example.net" {
		t.Errorf("read %+v", settings)
	}
	if settings.Database.Path != "data/ordos-board.db" {
		t.Errorf("the database is at %q", settings.Database.Path)
	}
	if settings.Store.Disk == nil || settings.Store.Disk.Path != "data/store" {
		t.Errorf("the store is %+v", settings.Store)
	}
	if settings.Store.Disk.Wait == 0 {
		t.Error("a store with no wait configured got no default")
	}
}

// An installation is fixed in one pass, not one line per restart.
func TestEveryFaultIsReportedTogether(t *testing.T) {
	_, err := read([]byte("api-url: not-an-origin\ndatabase:\n  postgres:\n    path: x\n"), []byte("store:\n  s3:\n    access-key: k\n"))
	var refusal *ValidationError
	if !errors.As(err, &refusal) {
		t.Fatalf("got %v, want a refusal", err)
	}
	fields := map[string]bool{}
	for _, fault := range refusal.Fields {
		fields[fault.Field] = true
	}
	for _, want := range []string{"listen", "api-url", "database.postgres"} {
		if !fields[want] {
			t.Errorf("nothing was reported about %s; got %v", want, refusal.Fields)
		}
	}
}

// A setting nobody declared is a setting somebody believes is applied.
func TestUnknownSettingIsRefused(t *testing.T) {
	_, err := read([]byte(config+"workers: 4\n"), []byte(protected))
	if err == nil {
		t.Fatal("a setting this board does not have was accepted")
	}
	if !strings.Contains(err.Error(), "workers") {
		t.Errorf("the refusal does not name the setting: %v", err)
	}
}

// The public origin is what a browser's Origin is compared against and what an
// assertion must address. Anything but an origin would make those stop matching.
func TestAPIURLIsAnOrigin(t *testing.T) {
	for _, address := range []string{
		"ordos-board.example.net", "https://ordos-board.example.net/board", "https://user:x@ordos-board.example.net",
		"ftp://ordos-board.example.net", "https://ordos-board.example.net?x=1", "",
	} {
		text := strings.Replace(config, "api-url: https://ordos-board.example.net", "api-url: "+address, 1)
		if _, err := read([]byte(text), []byte(protected)); err == nil {
			t.Errorf("the address %q was accepted", address)
		}
	}
	// A default port is not part of an origin a browser sends.
	settings, err := read([]byte(strings.Replace(config,
		"api-url: https://ordos-board.example.net", "api-url: https://ordos-board.Example.net:443", 1)), []byte(protected))
	if err != nil {
		t.Fatalf("reading the installation: %v", err)
	}
	if settings.APIURL != "https://ordos-board.example.net" {
		t.Errorf("the origin is %q, want it without its default port", settings.APIURL)
	}
}

func TestExactlyOneStoreIsSelected(t *testing.T) {
	both := strings.Replace(config, "store:\n  disk:\n    path: data/store\n",
		"store:\n  disk:\n    path: data/store\n  s3:\n    endpoint: https://s3.example.net\n    bucket: ordos-board\n", 1)
	if _, err := read([]byte(both), []byte(protected)); err == nil {
		t.Error("two object stores were accepted")
	}
	none := strings.Replace(config, "store:\n  disk:\n    path: data/store\n", "", 1)
	if got, err := read([]byte(none), []byte(protected)); err != nil || got.Store.Disk == nil || got.Store.Disk.Path != "data/store" {
		t.Errorf("default disk store: %+v, %v", got.Store, err)
	}
}

func TestS3CredentialsComeFromTheProtectedFile(t *testing.T) {
	bucket := strings.Replace(config, "store:\n  disk:\n    path: data/store\n",
		"store:\n  s3:\n    endpoint: https://s3.example.net\n    bucket: ordos-board\n    region: eu-west-3\n", 1)
	settings, err := read([]byte(bucket), []byte("store:\n  s3:\n    access-key: a\n    secret-key: b\n"))
	if err != nil {
		t.Fatalf("reading the installation: %v", err)
	}
	if settings.Store.S3 == nil || settings.Store.S3.AccessKey != "a" || settings.Store.S3.SecretKey != "b" {
		t.Errorf("the bucket is configured as %+v", settings.Store.S3)
	}
}

func TestReaderCountRejectsTrailingText(t *testing.T) {
	for _, value := range []string{"2workers", "2.5", "2 3"} {
		text := strings.Replace(config, "path: data/ordos-board.db", "path: data/ordos-board.db\n    readers: "+value, 1)
		if _, err := read([]byte(text), []byte("{}")); err == nil {
			t.Errorf("accepted reader count %q", value)
		}
	}
}

func TestRepeatedSettingsAreRejected(t *testing.T) {
	for _, files := range [][2]string{
		{config + "listen: 127.0.0.1:9999\n", "{}"},
		{config, "store:\n  s3:\n    access-key: first\n    access-key: second\n"},
	} {
		if _, err := read([]byte(files[0]), []byte(files[1])); err == nil {
			t.Error("accepted a repeated setting")
		}
	}
}

func TestInvalidSecretsAreNeverPrinted(t *testing.T) {
	const secret = "private-credential-must-not-appear"
	for _, text := range []string{
		secret,
		"store: " + secret,
		"store:\n  s3: " + secret,
		"store:\n  " + secret + ": {}",
		"store:\n  s3:\n    " + secret + ": value",
		"store:\n  s3:\n    secret-key: [" + secret + "]",
	} {
		_, err := read([]byte(config), []byte(text))
		if err == nil {
			t.Fatal("accepted malformed secret configuration")
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatal("secret leaked in validation error")
		}
		if !strings.Contains(err.Error(), "secrets.yaml") {
			t.Fatalf("missing source file: %v", err)
		}
	}
}

func TestHTTPSDefaultsToEnabled(t *testing.T) {
	settings, err := read([]byte(config), []byte(protected))
	if err != nil {
		t.Fatalf("reading the installation: %v", err)
	}
	if !settings.TLS.Enabled || settings.TLS.CertificateFile != "" {
		t.Errorf("https = %+v, want enabled with no configured certificate", settings.TLS)
	}
}

func TestHTTPSCanBeDisabled(t *testing.T) {
	text := strings.Replace(config, "api-url: https://ordos-board.example.net",
		"api-url: http://ordos-board.example.net\nhttps: false", 1)
	settings, err := read([]byte(text), []byte(protected))
	if err != nil {
		t.Fatalf("reading the installation: %v", err)
	}
	if settings.TLS.Enabled {
		t.Error("https: false left it enabled")
	}
}

func TestHTTPSRequiresAnHTTPSOrigin(t *testing.T) {
	text := strings.Replace(config, "api-url: https://ordos-board.example.net", "api-url: http://ordos-board.example.net", 1)
	if _, err := read([]byte(text), []byte(protected)); err == nil {
		t.Fatal("https enabled with an http:// api-url was accepted")
	}
}

func TestHTTPSAcceptsAConfiguredCertificate(t *testing.T) {
	text := config + "https:\n  certificate-file: /etc/ordos-board/tls/fullchain.pem\n  key-file: /etc/ordos-board/tls/privkey.pem\n"
	settings, err := read([]byte(text), []byte(protected))
	if err != nil {
		t.Fatalf("reading the installation: %v", err)
	}
	if settings.TLS.CertificateFile != "/etc/ordos-board/tls/fullchain.pem" || settings.TLS.KeyFile != "/etc/ordos-board/tls/privkey.pem" {
		t.Errorf("configured certificate = %+v", settings.TLS)
	}
}

func TestHTTPSRequiresBothCertificateFiles(t *testing.T) {
	for _, section := range []string{
		"https:\n  certificate-file: /etc/ordos-board/tls/fullchain.pem\n",
		"https:\n  key-file: /etc/ordos-board/tls/privkey.pem\n",
	} {
		if _, err := read([]byte(config+section), []byte(protected)); err == nil {
			t.Errorf("accepted %q with only one certificate file", section)
		}
	}
}

func TestRejectsTrailingYAMLDocuments(t *testing.T) {
	for _, documents := range [][2]string{
		{config + "\n---\nhttps: false\n", protected},
		{config, "{}\n---\ninitial-password: private-secret\n"},
	} {
		if _, err := read([]byte(documents[0]), []byte(documents[1])); err == nil {
			t.Fatal("silently ignored a second YAML document")
		}
	}
}

func TestAcceptsAnEmptyTrailingYAMLDocument(t *testing.T) {
	if _, err := read([]byte(config+"\n---\n"), []byte(protected)); err != nil {
		t.Fatalf("a trailing document separator was refused: %v", err)
	}
}

func TestReportsAnEmptyConfiguration(t *testing.T) {
	for _, text := range []string{"", "# nothing configured yet\n"} {
		_, err := read([]byte(text), []byte(protected))
		if err == nil || !strings.Contains(err.Error(), "an empty file") {
			t.Fatalf("configuration %q: %v", text, err)
		}
	}
}

func TestAPIURLDiagnosticsHideCredentials(t *testing.T) {
	for _, address := range []string{"https://user:private-secret@example.net", "https://example.net?token=private-secret", "https://user:private-secret@example.net:invalid"} {
		text := strings.Replace(config, "https://ordos-board.example.net", address, 1)
		_, err := read([]byte(text), []byte(protected))
		if err == nil || strings.Contains(err.Error(), "private-secret") {
			t.Fatalf("unsafe origin diagnostic: %v", err)
		}
	}
}

func TestOIDCRequiresExplicitLocalAccountsAndSecret(t *testing.T) {
	const provider = config + `
oidc:
  issuer: https://identity.example.net
  client-id: ordos-board
`
	const mapping = "  users: {subject-1: ana}\n"
	secret := []byte("oidc-client-secret: example-secret")
	got, err := read([]byte(provider+mapping), secret)
	if err != nil || got.OIDC == nil || got.OIDC.Users["subject-1"] != "ana" || got.OIDC.Secret != "example-secret" {
		t.Fatalf("reading OIDC settings: %v", err)
	}
	for _, bad := range []string{provider, provider + "  users: {}\n", provider + "  users: {one: ana, one: ben}\n", strings.Replace(provider+mapping, "https://identity", "http://identity", 1)} {
		if _, err := read([]byte(bad), secret); err == nil {
			t.Error("invalid OIDC configuration accepted")
		}
	}
	if _, err := read([]byte(provider+mapping), []byte(protected)); err == nil {
		t.Error("missing secret accepted")
	}
}
