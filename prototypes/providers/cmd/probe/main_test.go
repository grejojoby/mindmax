package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestDryRunAndDeniedExecutionNeverReadCredentials(t *testing.T) {
	for _, args := range [][]string{
		{"-provider", "openrouter", "-model", "example/model", "-route", "example-provider"},
		{"-provider", "openrouter", "-model", "example/model", "-route", "example-provider", "-live"},
		{"-provider", "unknown", "-live", "-allow-external-text"},
		{"-help"},
	} {
		var output bytes.Buffer
		getenv := func(string) string { t.Fatal("credential lookup occurred before explicit valid permission"); return "" }
		run(args, getenv, &output)
		if output.Len() == 0 {
			t.Fatal("missing result")
		}
	}
}

func TestLiveMissingKeyReadsOnlySelectedProviderVariable(t *testing.T) {
	var output bytes.Buffer
	calls := 0
	code := run([]string{"-provider", "fastrouter", "-model", "example/model", "-route", "example-provider", "-live", "-allow-external-text"}, func(key string) string {
		calls++
		if key != "MINDMAX_FASTROUTER_API_KEY" {
			t.Fatal("unexpected secret lookup")
		}
		return ""
	}, &output)
	if code != 1 || calls != 1 || !strings.Contains(output.String(), "invalid probe configuration") {
		t.Fatalf("missing key accepted: %s", output.String())
	}
}

func TestInvalidFlagValuesAreNotEchoed(t *testing.T) {
	var output bytes.Buffer
	code := run([]string{"-live=private-secret"}, func(string) string { t.Fatal("unexpected credential lookup"); return "" }, &output)
	if code != 1 || strings.Contains(output.String(), "private-secret") {
		t.Fatal("flag error exposed input")
	}
}
