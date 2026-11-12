package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

func newHealthcheckClient() *http.Client {
	return &http.Client{
		Transport:     &http.Transport{Proxy: nil},
		Timeout:       2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func healthcheck(ctx context.Context, client *http.Client) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:8080/readyz", nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1025))
	if err != nil || len(body) > 1024 {
		return false
	}
	var result struct {
		Status string `json:"status"`
	}
	return json.Unmarshal(body, &result) == nil && result.Status == "ready"
}
