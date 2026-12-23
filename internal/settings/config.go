package settings

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"code.kilantis.com/ordos-board/internal/db"
	"code.kilantis.com/ordos-board/internal/oidcclient"
	"code.kilantis.com/ordos-board/internal/storage"
)

// readConfig reads startup configuration and selects the storage backends.
// Each backend validates its connection settings when opened.
func readConfig(text []byte) (Settings, []FieldError) {
	reader := &yamlReader{file: configFile}
	var settings Settings

	document, ok := reader.document(text, "a mapping of server settings")
	if !ok {
		return Settings{}, reader.faults
	}
	fields := reader.fields(document, "", "a mapping of server settings",
		"listen", "api-url", "https", "interface", "database", "store", "data-directory", "secrets-file", "initial-admin", "oidc")

	settings.DataDirectory = reader.text(fields["data-directory"], "data-directory", "a directory path")
	if settings.DataDirectory == "" {
		settings.DataDirectory = "data"
	}
	settings.SecretsFile = reader.text(fields["secrets-file"], "secrets-file", "a secrets file path")
	if settings.SecretsFile == "" {
		settings.SecretsFile = "secrets.yaml"
	}
	settings.InitialAdmin = reader.text(fields["initial-admin"], "initial-admin", "an administrator ID")
	if settings.InitialAdmin == "" {
		settings.InitialAdmin = "admin"
	}

	settings.Listen = reader.readListen(fields["listen"])
	settings.APIURL = reader.apiURL(fields["api-url"])
	settings.OIDC = reader.readOIDC(fields["oidc"], settings.APIURL)
	settings.TLS = reader.tls(fields["https"])
	if settings.TLS.Enabled && settings.APIURL != "" && strings.HasPrefix(settings.APIURL, "http://") {
		reader.addError("api-url", "an https:// origin, because https is enabled", "an http:// origin")
	}
	settings.Interface = reader.text(fields["interface"], "interface", "the path of the built interface")

	if blank(fields["database"]) {
		fields["database"] = &yaml.Node{}
		fields["database"].Encode(map[string]any{"sqlite": map[string]string{"path": filepath.Join(settings.DataDirectory, "ordos-board.db")}})
	}
	if blank(fields["store"]) {
		fields["store"] = &yaml.Node{}
		fields["store"].Encode(map[string]any{"disk": map[string]string{"path": filepath.Join(settings.DataDirectory, "store")}})
	}

	if _, section := reader.backend(fields["database"], "database", SQLite); section != nil {
		where := "database." + SQLite
		database := reader.fields(section, where, "a mapping of SQLite settings", "path", "readers", "wait")
		settings.Database = db.Settings{
			Path:    reader.required(database["path"], where+".path", "the path of the SQLite file"),
			Readers: reader.number(database["readers"], where+".readers"),
			Wait:    reader.text(database["wait"], where+".wait", "a duration such as 5s"),
		}
	}

	if name, section := reader.backend(fields["store"], "store", Disk, S3); section != nil {
		where := "store." + name
		switch name {
		case Disk:
			disk := reader.fields(section, where, "a mapping of disk settings", "path", "wait")
			settings.Store.Disk = &storage.Disk{
				Path: reader.required(disk["path"], where+".path", "the path of the storage directory"),
				Wait: reader.wait(disk["wait"], where+".wait"),
			}
		case S3:
			bucket := reader.fields(section, where, "a mapping of S3 settings", "endpoint", "bucket", "region")
			settings.Store.S3 = &storage.S3{
				Endpoint: reader.required(bucket["endpoint"], where+".endpoint", "the S3 endpoint, including its scheme"),
				Bucket:   reader.required(bucket["bucket"], where+".bucket", "the name of an existing bucket"),
				Region:   reader.text(bucket["region"], where+".region", "the bucket's region"),
			}
		}
	}
	return settings, reader.faults
}

// readSecrets reads secrets.yaml. Its errors name fields and never their values.
func readSecrets(text []byte) (secrets, []FieldError) {
	reader := &yamlReader{file: secretsFile}
	var credentials secrets

	document, ok := reader.document(text, "a mapping of installation credentials")
	if !ok {
		return secrets{}, reader.faults
	}
	fields := reader.fields(document, "", "a mapping of installation credentials", "store", "initial-password", "oidc-client-secret")
	credentials.oidcSecret = reader.text(fields["oidc-client-secret"], "oidc-client-secret", "a client secret")

	credentials.initialPassword = reader.text(fields["initial-password"], "initial-password", "an initial password")
	if store := fields["store"]; !blank(store) {
		if _, section := reader.backend(store, "store", S3); section != nil {
			bucket := reader.fields(section, "store.s3", "a mapping of S3 credentials", "access-key", "secret-key")
			credentials.accessKey = reader.text(bucket["access-key"], "store.s3.access-key", "a credential")
			credentials.secretKey = reader.text(bucket["secret-key"], "store.s3.secret-key", "a credential")
		}
	}
	return credentials, reader.faults
}

// secrets is what the protected file holds.
type secrets struct {
	oidcSecret      string
	initialPassword string
	accessKey       string
	secretKey       string
}

// yamlReader collects field errors while reading one file.
type yamlReader struct {
	file   string
	faults []FieldError
}

// addError records a field error.
func (r *yamlReader) addError(field, want, got string) {
	if r.file == secretsFile {
		got = "invalid secret configuration"
	}
	r.faults = append(r.faults, FieldError{File: r.file, Field: field, Want: want, Got: got})
}

// document parses the file and requires a mapping at its top level.
func (r *yamlReader) document(text []byte, want string) (*yaml.Node, bool) {
	var parsed yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(text))
	err := decoder.Decode(&parsed)
	if err == io.EOF || err == nil && emptyDocument(&parsed) {
		r.addError("", want, "an empty file")
		return nil, false
	}
	if err != nil {
		r.addError("", want, "a file that is not YAML")
		return nil, false
	}
	// A trailing "---" starts an empty document, which adds nothing.
	for {
		var extra yaml.Node
		err := decoder.Decode(&extra)
		if err == io.EOF {
			break
		}
		if err != nil || !emptyDocument(&extra) {
			r.addError("", want, "more than one YAML document or trailing invalid YAML")
			return nil, false
		}
	}
	node := parsed.Content[0]
	if node.Kind != yaml.MappingNode {
		r.addError("", want, describe(node))
		return nil, false
	}
	return node, true
}

// emptyDocument reports a document with no content, such as one opened by a
// trailing "---", which YAML reads as null.
func emptyDocument(document *yaml.Node) bool {
	content := document.Content
	return len(content) == 0 || len(content) == 1 && content[0].Kind == yaml.ScalarNode && content[0].Tag == "!!null"
}

// fields reads a mapping's known fields and refuses the ones nobody declared:
// a setting that is quietly ignored is a setting somebody thinks is applied.
func (r *yamlReader) fields(node *yaml.Node, where, want string, known ...string) map[string]*yaml.Node {
	found := map[string]*yaml.Node{}
	if blank(node) {
		return found
	}
	if node.Kind != yaml.MappingNode {
		r.addError(where, want, describe(node))
		return found
	}
	for at := 0; at+1 < len(node.Content); at += 2 {
		name := node.Content[at].Value
		if !slices.Contains(known, name) {
			r.addError(r.unknownField(where, name), "one of "+strings.Join(known, ", "), "a setting this board does not have")
			continue
		}
		if _, exists := found[name]; exists {
			r.addError(field(where, name), "one value per setting", "a repeated field")
			continue
		}
		found[name] = node.Content[at+1]
	}
	return found
}

// backend reads a section that selects exactly one named backend.
func (r *yamlReader) backend(node *yaml.Node, where string, names ...string) (string, *yaml.Node) {
	if blank(node) {
		r.addError(where, "one of "+strings.Join(names, ", "), "nothing")
		return "", nil
	}
	if node.Kind != yaml.MappingNode {
		r.addError(where, "one of "+strings.Join(names, ", "), describe(node))
		return "", nil
	}
	var selected string
	var section *yaml.Node
	for at := 0; at+1 < len(node.Content); at += 2 {
		name := node.Content[at].Value
		if !slices.Contains(names, name) {
			r.addError(r.unknownField(where, name), "one of "+strings.Join(names, ", "), "a backend this board does not have")
			continue
		}
		if selected != "" {
			r.addError(where, "exactly one of "+strings.Join(names, ", "), selected+" and "+name)
			continue
		}
		selected, section = name, node.Content[at+1]
	}
	if selected == "" {
		r.addError(where, "one of "+strings.Join(names, ", "), "nothing")
	}
	return selected, section
}

// text reads an optional scalar.
func (r *yamlReader) text(node *yaml.Node, where, want string) string {
	if blank(node) {
		return ""
	}
	if node.Kind != yaml.ScalarNode {
		r.addError(where, want, describe(node))
		return ""
	}
	return node.Value
}

// required reads a scalar that must be there and must not be empty.
func (r *yamlReader) required(node *yaml.Node, where, want string) string {
	before := len(r.faults)
	value := r.text(node, where, want)
	if value == "" && len(r.faults) == before {
		r.addError(where, want, "nothing")
	}
	return value
}

// number reads an optional whole number.
func (r *yamlReader) number(node *yaml.Node, where string) int {
	value := r.text(node, where, "a whole number")
	if value == "" {
		return 0
	}
	number, err := strconv.Atoi(value)
	if err != nil {
		r.addError(where, "a whole number", quote(value))
		return 0
	}
	return number
}

// wait reads a lock timeout, defaulting when it is absent. Zero is not passed
// through: the key database reads it as waiting forever, which is not what an
// empty setting means.
func (r *yamlReader) wait(node *yaml.Node, where string) time.Duration {
	value := r.text(node, where, "a duration such as 5s")
	if value == "" {
		return defaultWait
	}
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed < 0 {
		r.addError(where, "a duration such as 5s", quote(value))
		return defaultWait
	}
	if parsed == 0 {
		return defaultWait
	}
	return parsed
}

// tls reads the https field: absent or true enables a generated certificate;
// false disables HTTPS; a mapping adds certificate names or selects certificate files.
func (r *yamlReader) tls(node *yaml.Node) TLS {
	if blank(node) {
		return TLS{Enabled: true}
	}
	if node.Kind == yaml.ScalarNode {
		return TLS{Enabled: r.flag(node, "https")}
	}
	fields := r.fields(node, "https", "true, false, or a mapping of HTTPS settings",
		"certificate-file", "key-file", "additional-hosts")
	cert := r.text(fields["certificate-file"], "https.certificate-file", "a certificate file path")
	key := r.text(fields["key-file"], "https.key-file", "a private key file path")
	if (cert == "") != (key == "") {
		r.addError("https", "certificate-file and key-file provided together", "only one of them")
	}
	hosts := r.certificateHosts(fields["additional-hosts"])
	if len(hosts) > 0 && (cert != "" || key != "") {
		r.addError("https.additional-hosts", "names for a generated certificate", "certificate files also configured")
	}
	return TLS{Enabled: true, CertificateFile: cert, KeyFile: key, AdditionalHosts: hosts}
}

// flag parses a boolean, defaulting absent or null fields to false.
func (r *yamlReader) flag(node *yaml.Node, where string) bool {
	if blank(node) {
		return false
	}
	if node.Kind != yaml.ScalarNode {
		r.addError(where, "true or false", describe(node))
		return false
	}
	value, err := strconv.ParseBool(node.Value)
	if err != nil {
		r.addError(where, "true or false", quote(node.Value))
		return false
	}
	return value
}

// apiURL reads the one public origin. It is an origin and nothing else: a path,
// a query or a credential in it would make two things that must match — the
// browser's Origin and an assertion's audience — stop matching.
func (r *yamlReader) apiURL(node *yaml.Node) string {
	before := len(r.faults)
	address := r.required(node, "api-url", "an http or https origin, such as https://ordos-board.example.net")
	if len(r.faults) != before {
		return ""
	}
	parsed, err := url.Parse(address)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.Hostname() == "" || parsed.User != nil ||
		(parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
		r.addError("api-url", "an http or https origin without a path, query or credentials", "an invalid origin")
		return ""
	}
	host := strings.ToLower(parsed.Host)
	if (parsed.Scheme == "http" && parsed.Port() == "80") || (parsed.Scheme == "https" && parsed.Port() == "443") {
		host = strings.ToLower(parsed.Hostname())
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
	}
	return parsed.Scheme + "://" + host
}

// blank reports whether a node is absent or explicitly null.
func blank(node *yaml.Node) bool {
	return node == nil || node.Tag == "!!null"
}

// describe says what arrived, for a fault.
func describe(node *yaml.Node) string {
	switch node.Kind {
	case yaml.MappingNode:
		return "a mapping"
	case yaml.SequenceNode:
		return "a list"
	case yaml.ScalarNode:
		return quote(node.Value)
	}
	return "something else"
}

// field builds a field path.
func field(where, name string) string {
	if where == "" {
		return name
	}
	return where + "." + name
}

// quote presents a value in a fault, bounded so a long one cannot fill a log.
func quote(value string) string {
	const most = 60
	if len(value) > most {
		return fmt.Sprintf("%q…", value[:most])
	}
	return fmt.Sprintf("%q", value)
}

// An unknown key can itself be misplaced secret material.
func (r *yamlReader) unknownField(where, name string) string {
	if r.file == secretsFile {
		return field(where, "unknown")
	}
	return field(where, name)
}

// readListen accepts a single address or a nonempty list.
func (r *yamlReader) readListen(node *yaml.Node) []string {
	if node == nil || node.Kind != yaml.SequenceNode {
		address := r.required(node, "listen", "an address to listen on, such as 127.0.0.1:8081")
		if address == "" {
			return nil
		}
		return []string{address}
	}
	if len(node.Content) == 0 {
		r.addError("listen", "at least one server listen address", "an empty list")
		return nil
	}
	var addresses []string
	seen := make(map[string]bool)
	for i, item := range node.Content {
		where := fmt.Sprintf("listen[%d]", i)
		address := r.required(item, where, "a server listen address")
		if address == "" {
			continue
		}
		if seen[address] {
			r.addError(where, "a distinct server listen address", address)
			continue
		}
		seen[address] = true
		addresses = append(addresses, address)
	}
	return addresses
}

// certificateHosts reads DNS names and bare IP addresses, without URL schemes or ports.
func (r *yamlReader) certificateHosts(node *yaml.Node) []string {
	if blank(node) {
		return nil
	}
	if node.Kind != yaml.SequenceNode {
		r.addError("https.additional-hosts", "a list of DNS names or IP addresses", describe(node))
		return nil
	}
	var hosts []string
	for i, item := range node.Content {
		field := fmt.Sprintf("https.additional-hosts[%d]", i)
		host := r.required(item, field, "a DNS name or IP address")
		if host == "" {
			continue
		}
		if !validCertificateHost(host) {
			r.addError(field, "a DNS name or IP address without a scheme or port", quote(host))
			continue
		}
		if !slices.Contains(hosts, host) {
			hosts = append(hosts, host)
		}
	}
	return hosts
}

func validCertificateHost(host string) bool {
	if net.ParseIP(host) != nil {
		return true
	}
	if len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

func (r *yamlReader) readOIDC(node *yaml.Node, origin string) *oidcclient.Config {
	if blank(node) {
		return nil
	}
	fields := r.fields(node, "oidc", "OIDC settings", "issuer", "client-id", "ca-file", "users")
	c := &oidcclient.Config{
		Issuer:   r.required(fields["issuer"], "oidc.issuer", "an HTTPS issuer"),
		ClientID: r.required(fields["client-id"], "oidc.client-id", "a client identifier"),
		CAFile:   r.text(fields["ca-file"], "oidc.ca-file", "a PEM file path"),
		Users:    map[string]string{},
	}
	if !oidcclient.HTTPS(c.Issuer) {
		r.addError("oidc.issuer", "an HTTPS issuer without query or fragment", "invalid issuer")
	}
	if !strings.HasPrefix(origin, "https://") {
		r.addError("api-url", "an HTTPS origin for OIDC", "invalid origin")
	}
	users := fields["users"]
	if blank(users) || users.Kind != yaml.MappingNode || len(users.Content) == 0 {
		r.addError("oidc.users", "a nonempty subject to account mapping", "missing or invalid mapping")
		return c
	}
	for i := 0; i < len(users.Content); i += 2 {
		subject := users.Content[i].Value
		if _, exists := c.Users[subject]; exists || subject == "" {
			r.addError("oidc.users", "unique nonempty subjects", "invalid subject")
			continue
		}
		c.Users[subject] = r.required(users.Content[i+1], field("oidc.users", subject), "a local user ID")
	}
	return c
}
