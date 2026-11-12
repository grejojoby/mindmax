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
	for _, address := range []string{"127.0.0.1:9766", "0.0.0.0:9766", "[::1]:9766", "[::]:9766"} {
		if !validListenAddress(address) {
			t.Errorf("valid address rejected: %s", address)
		}
	}
	for _, address := range []string{"localhost:9766", ":9766", "127.0.0.1:0", "127.0.0.1:-1", "127.0.0.1:65536", "127.0.0.1:http", "127.0.0.1:9766\n"} {
		if validListenAddress(address) {
			t.Errorf("invalid address accepted: %q", address)
		}
	}
}

func TestSetupKeyValidationWritesNoPlaintextToKeyOutput(t *testing.T) {
	for _, args := range [][]string{{"setup-key", "extra"}, {"setup-key", "--unknown"}, {"setup-key"}} {
		var diagnostics, key bytes.Buffer
		code := runWithKeyOutput(context.Background(), args, func(string) string { return "invalid-private-configuration" }, &diagnostics, &key)
		if code == 0 || key.Len() != 0 || strings.Contains(diagnostics.String(), "invalid-private-configuration") {
			t.Fatalf("code=%d keyBytes=%d diagnostics=%s", code, key.Len(), diagnostics.String())
		}
	}
}
