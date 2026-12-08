//go:build integration

package tlscerts

import (
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/settings"
)

func leafOf(t *testing.T, m Materials) *x509.Certificate {
	t.Helper()
	if len(m.Config.Certificates) != 1 {
		t.Fatalf("certificates = %d, want 1", len(m.Config.Certificates))
	}
	cert, err := x509.ParseCertificate(m.Config.Certificates[0].Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

func TestLoad_GeneratesRootAndLeaf(t *testing.T) {
	dir := t.TempDir()
	m, err := Load(settings.TLS{Enabled: true}, dir, "ordos-board.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.CA) == 0 {
		t.Fatal("no root CA returned for a generated certificate")
	}
	leaf := leafOf(t, m)
	if want := []string{"ordos-board.example.com"}; len(leaf.DNSNames) != 1 || leaf.DNSNames[0] != want[0] {
		t.Fatalf("leaf SAN = %v, want %v", leaf.DNSNames, want)
	}
	ca, err := parseCertificate(m.CA)
	if err != nil {
		t.Fatal(err)
	}
	if err := leaf.CheckSignatureFrom(ca); err != nil {
		t.Fatalf("leaf is not signed by the returned root: %v", err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dir, "tls", "server.key"))
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0600 {
			t.Errorf("server.key permissions = %v, want 0600", perm)
		}
	}
}

func TestLoad_ReusesAnUnchangedCertificate(t *testing.T) {
	dir := t.TempDir()
	first, err := Load(settings.TLS{Enabled: true}, dir, "ordos-board.example.com")
	if err != nil {
		t.Fatal(err)
	}
	second, err := Load(settings.TLS{Enabled: true}, dir, "ordos-board.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if leafOf(t, first).SerialNumber.Cmp(leafOf(t, second).SerialNumber) != 0 {
		t.Error("an unchanged host issued a new leaf certificate")
	}
	if string(first.CA) != string(second.CA) {
		t.Error("an unchanged host issued a new root CA")
	}
}

func TestLoad_ReissuesTheLeafWhenTheHostChanges(t *testing.T) {
	dir := t.TempDir()
	first, err := Load(settings.TLS{Enabled: true}, dir, "ordos-board.example.com")
	if err != nil {
		t.Fatal(err)
	}
	second, err := Load(settings.TLS{Enabled: true}, dir, "other.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if string(first.CA) != string(second.CA) {
		t.Error("changing the host rotated the root CA")
	}
	leaf := leafOf(t, second)
	if len(leaf.DNSNames) != 1 || leaf.DNSNames[0] != "other.example.com" {
		t.Fatalf("reissued leaf SAN = %v, want other.example.com", leaf.DNSNames)
	}
}

func TestLoad_AcceptsAnIPHost(t *testing.T) {
	dir := t.TempDir()
	m, err := Load(settings.TLS{Enabled: true}, dir, "203.0.113.9")
	if err != nil {
		t.Fatal(err)
	}
	leaf := leafOf(t, m)
	if len(leaf.IPAddresses) != 1 || leaf.IPAddresses[0].String() != "203.0.113.9" {
		t.Fatalf("leaf IP SAN = %v, want 203.0.113.9", leaf.IPAddresses)
	}
	if len(leaf.DNSNames) != 0 {
		t.Errorf("leaf also carries DNS names %v for an IP host", leaf.DNSNames)
	}
}

func TestLoad_RenewsALeafNearingExpiry(t *testing.T) {
	dir := t.TempDir()
	first, err := Load(settings.TLS{Enabled: true}, dir, "ordos-board.example.com")
	if err != nil {
		t.Fatal(err)
	}
	ca, caKey, _, err := loadOrCreateCA(filepath.Join(dir, "tls"))
	if err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM, err := createLeaf([]string{"ordos-board.example.com"}, time.Now().Add(renewBefore/2), ca, caKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tls", "server.pem"), certPEM, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tls", "server.key"), keyPEM, 0600); err != nil {
		t.Fatal(err)
	}

	renewed, err := Load(settings.TLS{Enabled: true}, dir, "ordos-board.example.com")
	if err != nil {
		t.Fatal(err)
	}
	leaf := leafOf(t, renewed)
	if !leaf.NotAfter.After(time.Now().Add(renewBefore)) {
		t.Fatalf("renewed leaf NotAfter = %v, want well beyond the renewal window", leaf.NotAfter)
	}
	if string(first.CA) != string(renewed.CA) {
		t.Error("renewing a nearly expired leaf rotated the root CA")
	}
}

func TestLoad_ReissuesTheLeafWhenTheRootIsRotated(t *testing.T) {
	dir := t.TempDir()
	first, err := Load(settings.TLS{Enabled: true}, dir, "ordos-board.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "tls", "ca.pem")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "tls", "ca.key")); err != nil {
		t.Fatal(err)
	}

	rotated, err := Load(settings.TLS{Enabled: true}, dir, "ordos-board.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if string(first.CA) == string(rotated.CA) {
		t.Fatal("removing the root files did not rotate the CA")
	}
	leaf := leafOf(t, rotated)
	ca, err := parseCertificate(rotated.CA)
	if err != nil {
		t.Fatal(err)
	}
	if err := leaf.CheckSignatureFrom(ca); err != nil {
		t.Errorf("leaf after root rotation is not signed by the new root: %v", err)
	}
}

func TestLoad_RefusesACorruptedRoot(t *testing.T) {
	dir := t.TempDir()
	if _, err := Load(settings.TLS{Enabled: true}, dir, "ordos-board.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tls", "ca.pem"), []byte("not a certificate"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(settings.TLS{Enabled: true}, dir, "ordos-board.example.com"); err == nil {
		t.Fatal("a corrupted root was silently replaced")
	}
}

func TestLoad_UsesAConfiguredCertificate(t *testing.T) {
	dir := t.TempDir()
	source := t.TempDir()
	ca, caKey, _, _, err := createCA()
	if err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM, err := createLeaf([]string{"configured.example.com"}, time.Now().Add(leafValidity), ca, caKey)
	if err != nil {
		t.Fatal(err)
	}
	certFile := filepath.Join(source, "server.pem")
	keyFile := filepath.Join(source, "server.key")
	if err := os.WriteFile(certFile, certPEM, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, keyPEM, 0600); err != nil {
		t.Fatal(err)
	}

	m, err := Load(settings.TLS{Enabled: true, CertificateFile: certFile, KeyFile: keyFile}, dir, "ignored.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if m.CA != nil {
		t.Error("a configured certificate returned a root to distribute")
	}
	leaf := leafOf(t, m)
	if len(leaf.DNSNames) != 1 || leaf.DNSNames[0] != "configured.example.com" {
		t.Fatalf("loaded certificate SAN = %v, want configured.example.com", leaf.DNSNames)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Errorf("a configured certificate wrote into the data directory: %v %v", entries, err)
	}
}

func TestLoad_RecoversAnInterruptedLeafWrite(t *testing.T) {
	for _, state := range []string{"mismatched key", "truncated certificate", "missing key"} {
		t.Run(state, func(t *testing.T) {
			dir := t.TempDir()
			first, err := Load(settings.TLS{Enabled: true}, dir, "ordos-board.example.com")
			if err != nil {
				t.Fatal(err)
			}
			certPath := filepath.Join(dir, "tls", "server.pem")
			keyPath := filepath.Join(dir, "tls", "server.key")
			switch state {
			case "mismatched key":
				ca, key, _, err := loadOrCreateCA(filepath.Join(dir, "tls"))
				if err != nil {
					t.Fatal(err)
				}
				certPEM, _, err := createLeaf([]string{"ordos-board.example.com"}, time.Now().Add(leafValidity), ca, key)
				if err != nil {
					t.Fatal(err)
				}
				// The process stopped after replacing the certificate, before its key.
				err = os.WriteFile(certPath, certPEM, 0644)
				if err != nil {
					t.Fatal(err)
				}
			case "truncated certificate":
				err = os.WriteFile(certPath, []byte("-----BEGIN CERTIFICATE-----"), 0644)
			case "missing key":
				err = os.Remove(keyPath)
			}
			if err != nil {
				t.Fatal(err)
			}
			recovered, err := Load(settings.TLS{Enabled: true}, dir, "ordos-board.example.com")
			if err != nil {
				t.Fatal(err)
			}
			if string(first.CA) != string(recovered.CA) {
				t.Fatal("recovering the server certificate replaced the trusted root")
			}
			roots := x509.NewCertPool()
			roots.AppendCertsFromPEM(first.CA)
			if _, err := leafOf(t, recovered).Verify(x509.VerifyOptions{Roots: roots, DNSName: "ordos-board.example.com"}); err != nil {
				t.Fatalf("recovered certificate is not trusted: %v", err)
			}
			if _, err := tls.LoadX509KeyPair(certPath, keyPath); err != nil {
				t.Fatalf("recovered pair on disk is unusable: %v", err)
			}
		})
	}
}

func TestLoadAdditionalHostsRenewsLeafAndPreservesCA(t *testing.T) {
	dir := t.TempDir()
	first, err := Load(settings.TLS{Enabled: true}, dir, "ordos-board.example.net")
	if err != nil {
		t.Fatal(err)
	}
	config := settings.TLS{Enabled: true, AdditionalHosts: []string{"ordos-board", "192.0.2.10", "::1", "ordos-board"}}
	second, err := Load(config, dir, "ordos-board.example.net")
	if err != nil {
		t.Fatal(err)
	}
	if string(first.CA) != string(second.CA) {
		t.Fatal("adding hosts changed the CA")
	}
	leaf := leafOf(t, second)
	for _, host := range []string{"ordos-board.example.net", "ordos-board", "192.0.2.10", "::1"} {
		if err := leaf.VerifyHostname(host); err != nil {
			t.Errorf("%s: %v", host, err)
		}
	}
	if len(leaf.DNSNames) != 2 || len(leaf.IPAddresses) != 2 {
		t.Fatalf("unexpected SANs: %v %v", leaf.DNSNames, leaf.IPAddresses)
	}
	third, err := Load(config, dir, "ordos-board.example.net")
	if err != nil {
		t.Fatal(err)
	}
	if string(second.Config.Certificates[0].Certificate[0]) != string(third.Config.Certificates[0].Certificate[0]) {
		t.Fatal("unchanged hosts unnecessarily renewed the certificate")
	}
}

func TestLoadRejectsUnusableRootWithoutReplacingIt(t *testing.T) {
	for _, state := range []string{"mismatched key", "expired", "not yet valid", "not a CA"} {
		t.Run(state, func(t *testing.T) {
			dir := t.TempDir()
			if _, err := Load(settings.TLS{Enabled: true}, dir, "board.example"); err != nil {
				t.Fatal(err)
			}
			rootDir := filepath.Join(dir, "tls")
			cert, key, _, err := loadOrCreateCA(rootDir)
			if err != nil {
				t.Fatal(err)
			}
			certPath, keyPath := filepath.Join(rootDir, "ca.pem"), filepath.Join(rootDir, "ca.key")
			if state == "mismatched key" {
				_, _, _, otherKey, err := createCA()
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(keyPath, otherKey, 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				switch state {
				case "expired":
					cert.NotBefore = time.Now().Add(-2 * time.Hour)
					cert.NotAfter = time.Now().Add(-time.Hour)
				case "not yet valid":
					cert.NotBefore = time.Now().Add(time.Hour)
				case "not a CA":
					cert.IsCA = false
				}
				der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0644); err != nil {
					t.Fatal(err)
				}
			}
			beforeCert, _ := os.ReadFile(certPath)
			beforeKey, _ := os.ReadFile(keyPath)
			if _, err := Load(settings.TLS{Enabled: true}, dir, "board.example"); err == nil {
				t.Fatal("accepted unusable root with cached leaf")
			}
			afterCert, _ := os.ReadFile(certPath)
			afterKey, _ := os.ReadFile(keyPath)
			if string(beforeCert) != string(afterCert) || string(beforeKey) != string(afterKey) {
				t.Fatal("replaced the trusted root")
			}
		})
	}
}

func TestLeafValidityDoesNotExceedRoot(t *testing.T) {
	ca, key, _, _, err := createCA()
	if err != nil {
		t.Fatal(err)
	}
	ca.NotAfter = time.Now().Add(time.Hour).Truncate(time.Second)
	certPEM, _, err := createLeaf([]string{"board.example"}, time.Now().Add(leafValidity), ca, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := parseCertificate(certPEM)
	if err != nil {
		t.Fatal(err)
	}
	if cert.NotAfter.After(ca.NotAfter) {
		t.Fatal("leaf outlives its root")
	}
}

func TestLoadRenewsLeafThatIsNotYetValid(t *testing.T) {
	dir := t.TempDir()
	original, err := Load(settings.TLS{Enabled: true}, dir, "board.example")
	if err != nil {
		t.Fatal(err)
	}
	rootDir := filepath.Join(dir, "tls")
	ca, caKey, _, err := loadOrCreateCA(rootDir)
	if err != nil {
		t.Fatal(err)
	}
	leaf := leafOf(t, original)
	leaf.NotBefore = time.Now().Add(time.Hour)
	der, err := x509.CreateCertificate(rand.Reader, leaf, ca, leaf.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootDir, "server.pem"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0644); err != nil {
		t.Fatal(err)
	}
	renewed, err := Load(settings.TLS{Enabled: true}, dir, "board.example")
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(original.CA)
	if _, err := leafOf(t, renewed).Verify(x509.VerifyOptions{Roots: roots, DNSName: "board.example"}); err != nil {
		t.Fatalf("reused an unusable leaf: %v", err)
	}
}
