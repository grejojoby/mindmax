package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestCommandValidationDoesNotDiscloseConfiguration(t *testing.T) {
	const secret = "synthetic-secret-do-not-print"
	for _, test := range []struct {
		name string
		args []string
		code int
	}{
		{"help", nil, 0},
		{"unknown command", []string{secret}, 2},
		{"unknown option", []string{"serve", "--" + secret}, 2},
		{"unexpected argument", []string{"migrate", secret}, 2},
		{"bad listen address", []string{"serve", "-listen", secret}, 2},
		{"bad database URL", []string{"migrate"}, 1},
		{"help before configuration", []string{"migrate", "--help"}, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			var output bytes.Buffer
			code := run(context.Background(), test.args, func(string) string { return secret }, &output)
			if code != test.code || strings.Contains(output.String(), secret) {
				t.Fatalf("exit=%d, redacted=%t; expected exit %d", code, !strings.Contains(output.String(), secret), test.code)
			}
		})
	}
}

func TestListenAddressRequiresExplicitIPAndPort(t *testing.T) {
	for _, address := range []string{"127.0.0.1:8080", "0.0.0.0:8080", "[::1]:8080", "[::]:8080"} {
		if !validListenAddress(address) {
			t.Errorf("valid address rejected: %s", address)
		}
	}
	for _, address := range []string{"localhost:8080", ":8080", "127.0.0.1:0", "127.0.0.1:-1", "127.0.0.1:65536", "127.0.0.1:http", "127.0.0.1:8080\n"} {
		if validListenAddress(address) {
			t.Errorf("invalid address accepted: %q", address)
		}
	}
}
