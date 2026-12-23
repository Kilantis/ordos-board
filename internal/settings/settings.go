// Package settings reads startup configuration and credentials from YAML.
// Workflow and webhook settings are stored separately in SQLite.
package settings

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"code.kilantis.com/ordos-board/internal/db"
	"code.kilantis.com/ordos-board/internal/oidcclient"
	"code.kilantis.com/ordos-board/internal/storage"
)

// The two files an installation is read from. The second holds what must not be
// readable: it is expected to be protected, mode 0600.
const (
	configFile  = "config.yaml"
	secretsFile = "secrets.yaml"
)

// The backends a section can select.
const (
	SQLite = "sqlite"
	Disk   = "disk"
	S3     = "s3"
)

// Settings is a complete installation.
type Settings struct {
	OIDC            *oidcclient.Config
	DataDirectory   string
	SecretsFile     string
	InitialAdmin    string
	InitialPassword string

	// Listen contains the addresses the server accepts connections on.
	Listen []string
	// APIURL is the public origin the interface is served from. It is what a
	// browser's Origin must match, and the audience a service account's
	// assertion must address, so it is not something to guess at runtime.
	APIURL string
	// Database is the SQLite file and its pool.
	Database db.Settings
	// Store selects exactly one object-storage backend.
	Store Store
	// Interface overrides the embedded production UI with a directory.
	// Without either source, the server serves only the API.
	Interface string
	// TLS controls whether ordos-board terminates HTTPS on Listen.
	TLS TLS
}

// TLS enables HTTPS with a generated certificate by default. Setting both
// file paths selects an operator-supplied certificate instead.
type TLS struct {
	Enabled         bool
	AdditionalHosts []string
	CertificateFile string
	KeyFile         string
}

// Store is where file content goes: a directory or a bucket, never both.
type Store struct {
	Disk *storage.Disk
	S3   *storage.S3
}

// Read loads config.yaml and secrets.yaml from the board directory.
// Both files are required; an empty secrets file can contain {}.
func Read(directory string) (Settings, error) {
	config, err := os.ReadFile(filepath.Join(directory, configFile))
	if err != nil {
		return Settings{}, fmt.Errorf("reading the configuration: %w", err)
	}
	secrets, err := os.ReadFile(filepath.Join(directory, secretsFile))
	if err != nil {
		return Settings{}, fmt.Errorf("reading the secrets: %w", err)
	}
	return read(config, secrets)
}

// ReadFile loads an explicit configuration path. Relative paths use the process cwd.
func ReadFile(filename string) (Settings, error) {
	config, err := os.ReadFile(filename)
	if err != nil {
		return Settings{}, fmt.Errorf("reading configuration: %w", err)
	}
	parsed, faults := readConfig(config)
	if parsed.SecretsFile == "" {
		parsed.SecretsFile = secretsFile
	}
	secrets, err := os.ReadFile(parsed.SecretsFile)
	if err != nil {
		if len(faults) != 0 {
			return Settings{}, &ValidationError{Fields: faults}
		}
		return Settings{}, fmt.Errorf("reading secrets: %w", err)
	}
	result, err := read(config, secrets)
	if err != nil {
		return Settings{}, err
	}
	if result.InitialPassword != "" && (len(result.InitialPassword) < 12 || len(result.InitialPassword) > 72) {
		return Settings{}, fmt.Errorf("initial-password must contain 12 to 72 bytes")
	}
	return result, nil
}

// read parses both documents and reports every fault in them together.
func read(config, secrets []byte) (Settings, error) {
	settings, faults := readConfig(config)
	credentials, more := readSecrets(secrets)
	faults = append(faults, more...)
	if settings.OIDC != nil {
		if credentials.oidcSecret == "" {
			faults = append(faults, FieldError{File: secretsFile, Field: "oidc-client-secret", Want: "a client secret when OIDC is enabled", Got: "nothing"})
		}
		settings.OIDC.Secret = credentials.oidcSecret
	}
	if len(faults) > 0 {
		return Settings{}, &ValidationError{Fields: faults}
	}
	if settings.Store.S3 != nil {
		settings.Store.S3.AccessKey = credentials.accessKey
		settings.Store.S3.SecretKey = credentials.secretKey
	}
	settings.InitialPassword = credentials.initialPassword
	return settings, nil
}

// Directory is where a board keeps its own files, relative to the working
// directory it was started in.
func Directory(directory, path string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(directory, path)
}

// defaultWait is how long an opening store waits for a lock a stopping server
// still holds. It is a startup policy, not a guarantee about the lock.
const defaultWait = 5 * time.Second

// A FieldError is one thing wrong with a file, named by its field so it can be
// found and fixed.
type FieldError struct {
	File  string
	Field string
	Want  string
	Got   string
}

// Error describes one fault.
func (f FieldError) Error() string {
	where := f.File
	if f.Field != "" {
		where += " field " + f.Field
	}
	return fmt.Sprintf("%s: want %s, got %s", where, f.Want, f.Got)
}

// A ValidationError reports everything wrong with an installation's files.
type ValidationError struct {
	Fields []FieldError
}

// Error joins the faults in the order they were found.
func (r *ValidationError) Error() string {
	messages := make([]string, 0, len(r.Fields))
	for _, fault := range r.Fields {
		messages = append(messages, fault.Error())
	}
	return strings.Join(messages, "\n")
}
