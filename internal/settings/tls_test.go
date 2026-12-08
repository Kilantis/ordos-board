package settings

import (
	"reflect"
	"strings"
	"testing"
)

func TestConfigAdditionalCertificateHosts(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		want        []string
		invalid     bool
	}{
		{"names and IPs", "[ordos-board, ordos-board.internal, 192.0.2.10, '::1']", []string{"ordos-board", "ordos-board.internal", "192.0.2.10", "::1"}, false},
		{"duplicates", "[ordos-board, ordos-board]", []string{"ordos-board"}, false},
		{"empty", "[]", nil, false},
		{"scalar", "ordos-board", nil, true},
		{"URL", "[https://ordos-board]", nil, true},
		{"port", "['ordos-board:8443']", nil, true},
		{"blank", "['']", nil, true},
		{"bad label", "[bad_name]", nil, true},
		{"nested", "[[ordos-board]]", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, faults := readConfig([]byte(config + "\nhttps:\n  additional-hosts: " + tc.value))
			if tc.invalid {
				if len(faults) == 0 || !strings.HasPrefix(faults[0].Field, "https.additional-hosts") {
					t.Fatalf("expected certificate host error, got %v", faults)
				}
			} else if len(faults) != 0 || !reflect.DeepEqual(got.TLS.AdditionalHosts, tc.want) {
				t.Fatalf("hosts = %v, faults = %v; want %v", got.TLS.AdditionalHosts, faults, tc.want)
			}
		})
	}
	_, faults := readConfig([]byte(config + "\nhttps:\n  additional-hosts: [ordos-board]\n  certificate-file: cert.pem\n  key-file: key.pem"))
	if len(faults) == 0 {
		t.Fatal("accepted additional hosts for a supplied certificate")
	}
}
