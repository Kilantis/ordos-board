package intent

import (
	"fmt"
	"net/url"
)

// checkAddress accepts HTTP(S) links without embedded credentials.
func checkAddress(address string) error {
	parsed, err := url.Parse(address)
	if err != nil {
		return fmt.Errorf("invalid address: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("address must use http or https")
	}
	if parsed.Host == "" {
		return fmt.Errorf("address must name a host")
	}
	if parsed.User != nil {
		return fmt.Errorf("address must not carry credentials")
	}
	return nil
}
