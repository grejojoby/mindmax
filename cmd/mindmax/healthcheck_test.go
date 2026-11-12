package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestHealthcheckResponse(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   bool
	}{
		{"ready", 200, `{"status":"ready"}`, true},
		{"malformed", 200, `{"status":`, false},
		{"wrong status", 200, `{"status":"not ready"}`, false},
		{"trailing JSON", 200, `{"status":"ready"} {}`, false},
		{"oversized", 200, `{"status":"ready","padding":"` + strings.Repeat("x", 1024) + `"}`, false},
		{"non-200", 503, `{"status":"ready"}`, false},
		{"redirect", 302, `{"status":"ready"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := newHealthcheckClient()
			client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodGet || r.URL.String() != "http://127.0.0.1:8080/readyz" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				}
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": []string{"http://example.com/"}}, Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}, nil
			})
			if got := healthcheck(context.Background(), client); got != tc.want {
				t.Errorf("got %t, want %t", got, tc.want)
			}
		})
	}
}

func TestHealthcheckClientAndTimeout(t *testing.T) {
	client := newHealthcheckClient()
	transport, ok := client.Transport.(*http.Transport)
	if !ok || transport.Proxy != nil || client.Timeout != 2*time.Second {
		t.Fatal("healthcheck client must disable proxies and use a two-second timeout")
	}
	client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) { <-r.Context().Done(); return nil, r.Context().Err() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if healthcheck(ctx, client) {
		t.Fatal("timed out check succeeded")
	}
	client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, errors.New("sensitive details") })
	if healthcheck(context.Background(), client) {
		t.Fatal("failed request succeeded")
	}
}

func TestHealthcheckCommandDoesNotReadConfiguration(t *testing.T) {
	for _, tc := range []struct {
		args []string
		code int
	}{{[]string{"healthcheck"}, 1}, {[]string{"healthcheck", "extra"}, 2}, {[]string{"healthcheck", "--help"}, 2}} {
		var output bytes.Buffer
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		code := run(ctx, tc.args, func(string) string { t.Error("healthcheck read configuration"); return "" }, &output)
		if code != tc.code {
			t.Errorf("args %v: exit %d, want %d", tc.args, code, tc.code)
		}
		if strings.Contains(output.String(), "127.0.0.1") || strings.Contains(output.String(), "context") {
			t.Errorf("unexpected output: %s", output.String())
		}
	}
}

func TestHealthcheckDoesNotFollowRedirect(t *testing.T) {
	client := newHealthcheckClient()
	calls := 0
	client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"http://example.com/"}}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	})
	if healthcheck(context.Background(), client) || calls != 1 {
		t.Fatalf("redirect followed: %d requests", calls)
	}
}

type contextBody struct{ ctx context.Context }

func (b contextBody) Read([]byte) (int, error) { <-b.ctx.Done(); return 0, b.ctx.Err() }
func (b contextBody) Close() error             { return nil }

func TestHealthcheckTimeoutIncludesBody(t *testing.T) {
	client := newHealthcheckClient()
	client.Timeout = 50 * time.Millisecond
	client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: contextBody{r.Context()}, Request: r}, nil
	})
	if healthcheck(context.Background(), client) {
		t.Fatal("stalled body succeeded")
	}
}
