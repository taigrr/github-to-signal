package main

import (
	"context"
	"testing"
)

func TestDaemonHostPort(t *testing.T) {
	tests := []struct {
		name, endpoint, host string
		port                 int
		wantErr              bool
	}{
		{"default URL", defaultSignalURL, "127.0.0.1", 8081, false},
		{"hostname", "http://signal.internal:9080", "signal.internal", 9080, false},
		{"IPv6 loopback", "http://[::1]:8081", "::1", 8081, false},
		{"wildcard IPv6", "http://[::]:8081", "::", 8081, false},
		{"empty host fallback", "http://:8081", defaultDaemonHost, 8081, false},
		{"RPC path", "http://localhost:8081/api/v1/rpc", "localhost", 8081, false},
		{"missing port", "http://localhost", "", 0, true},
		{"empty port", "http://localhost:", "", 0, true},
		{"empty URL", "", "", 0, true},
		{"nonnumeric port", "http://localhost:invalid", "", 0, true},
		{"malformed escape", "http://%zz:8081", "", 0, true},
		{"unclosed IPv6", "http://[::1:8081", "", 0, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			host, port, err := daemonHostPort(test.endpoint)
			if test.wantErr {
				if err == nil {
					t.Fatal("expected invalid address to fail")
				}
				if host != "" || port != 0 {
					t.Fatalf("error returned usable address: %q:%d", host, port)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if host != test.host || port != test.port {
				t.Fatalf("got %q:%d, want %q:%d", host, port, test.host, test.port)
			}
		})
	}
}

func TestStartManagedDaemonRejectsInvalidAddress(t *testing.T) {
	// Invalid configuration must fail before attempting to execute signal-cli.
	baseURL, stop, err := startManagedDaemon(context.Background(), Config{SignalURL: "http://localhost"})
	if err == nil {
		t.Fatal("expected missing port error")
	}
	if baseURL != "" || stop != nil {
		t.Fatal("failed startup returned a URL or cleanup function")
	}
}
