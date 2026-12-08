//go:build integration

package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAPIAnswersOnAdditionalCertificateHosts(t *testing.T) {
	directory := working(t)
	config, err := os.ReadFile(filepath.Join(directory, "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, directory, "config.yaml", strings.Replace(string(config), "https: false", "https:\n  additional-hosts: [ordos-board, 127.0.0.1]", 1))
	board, err := open(t.Context(), directory)
	if err != nil {
		t.Fatal(err)
	}
	defer board.Close()
	handler, err := board.server(directory, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(handler)
	server.TLS = board.tls.Config.Clone()
	server.StartTLS()
	defer server.Close()

	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(board.tls.CA) {
		t.Fatal("invalid CA")
	}
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: roots},
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
		},
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second}
	for _, host := range []string{"ordos-board.example.net", "ordos-board", "127.0.0.1"} {
		response, err := client.Get("https://" + host + "/api/v1/health")
		if err != nil {
			t.Fatalf("%s: %v", host, err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Errorf("%s: status %d", host, response.StatusCode)
		}
	}
	if response, err := client.Get("https://unlisted.example.net/api/v1/health"); err == nil {
		response.Body.Close()
		t.Fatal("TLS accepted an unlisted hostname")
	}
}
