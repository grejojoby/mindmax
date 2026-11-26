package meetings

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// countingMeter allows `allow` reservations, then refuses as an exhausted budget would.
type countingMeter struct {
	mu       sync.Mutex
	allow    int
	reserved map[string]int64
	calls    int
}

func (m *countingMeter) Reserve(_ context.Context, capability string, units int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	if m.calls > m.allow {
		return budgetExceeded(capability)
	}
	if m.reserved == nil {
		m.reserved = map[string]int64{}
	}
	m.reserved[capability] += units
	return nil
}

func TestExhaustedBudgetSendsNothing(t *testing.T) {
	router := newFakeRouter(t, nil)
	router.chat = `{"summary":[],"actionItems":[],"conclusions":[]}`
	p, _ := testPipeline(t, 5)
	meter := &countingMeter{allow: 0}
	cfg := ProviderConfig{BaseURL: router.URL + "/v1", Key: "k-12345678", Model: "m", Meter: meter}
	_, err := p.Transcribe(context.Background(), cfg, parts(t, "ogg"), func() {})
	if je, ok := err.(*jobError); !ok || je.code != "budget_exceeded" {
		t.Fatalf("want budget_exceeded, got %v", err)
	}
	_, err = p.Minutes(context.Background(), cfg, "en", "", testSegments, func() {})
	if je, ok := err.(*jobError); !ok || je.code != "budget_exceeded" {
		t.Fatalf("want budget_exceeded for minutes, got %v", err)
	}
	if len(router.requests) != 0 {
		t.Fatalf("an exhausted budget must send nothing and fall back to nothing: %d requests", len(router.requests))
	}
}

func TestEveryAttemptIsReserved(t *testing.T) {
	router := newFakeRouter(t, []string{"", "", "Recovered."})
	router.failFirst = 2
	p, _ := testPipeline(t, 5)
	meter := &countingMeter{allow: 100}
	if _, err := p.Transcribe(context.Background(), ProviderConfig{BaseURL: router.URL + "/v1", Key: "k-12345678", Model: "m", Meter: meter}, parts(t, "ogg"), func() {}); err != nil {
		t.Fatal(err)
	}
	if meter.calls != 3 || meter.reserved["audio"] != 15 {
		t.Fatalf("three 5-second attempts must reserve 15 seconds: %d calls, %d s", meter.calls, meter.reserved["audio"])
	}
	// A budget that runs out between retries stops the retries.
	router2 := newFakeRouter(t, nil)
	router2.failFirst = 99
	meter2 := &countingMeter{allow: 1}
	_, err := p.Transcribe(context.Background(), ProviderConfig{BaseURL: router2.URL + "/v1", Key: "k-12345678", Model: "m", Meter: meter2}, parts(t, "ogg"), func() {})
	if je, ok := err.(*jobError); !ok || je.code != "budget_exceeded" || len(router2.requests) != 1 {
		t.Fatalf("retries must stop at the budget: %v, %d requests", err, len(router2.requests))
	}
}

func TestBudgetUnits(t *testing.T) {
	m, r, e := int32(10), int32(3), int64(5000)
	s := settingsRow{BudgetAudioMinutes: &m, BudgetTextRequests: &r, BudgetEmbeddingChars: &e}
	if *s.budget("audio") != 600 || *s.budget("text") != 3 || *s.budget("embedding") != 5000 || (settingsRow{}).budget("audio") != nil {
		t.Fatal("budgets in metered units")
	}
}

func TestEmbedClient(t *testing.T) {
	var got map[string]any
	answer := `{"data":[{"index":1,"embedding":[0.5,0.25]},{"index":0,"embedding":[1,2]}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/embeddings" || r.Header.Get("Authorization") != "Bearer k-12345678" {
			http.Error(w, "no", 404)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	h := &Handler{provider: NewProvider()}
	meter := &countingMeter{allow: 10}
	cfg := ProviderConfig{BaseURL: srv.URL + "/v1", Key: "k-12345678", Model: "embed-1", Meter: meter}
	v, err := h.Embed(context.Background(), cfg, []string{"abc", "बजट"})
	if err != nil || len(v) != 2 || v[0][0] != 1 || v[1][0] != 0.5 {
		t.Fatalf("vectors must follow input order: %v %v", v, err)
	}
	if got["model"] != "embed-1" || meter.reserved["embedding"] != 6 {
		t.Fatalf("request %v, reserved %d characters", got, meter.reserved["embedding"])
	}
	answer = `{"data":[{"index":0,"embedding":[1,2]},{"index":0,"embedding":[3]}]}`
	if _, err := h.Embed(context.Background(), cfg, []string{"a", "b"}); err == nil {
		t.Fatal("malformed answers (duplicate index, mixed dimensions) must be refused")
	}
	if _, err := h.Embed(context.Background(), ProviderConfig{BaseURL: srv.URL + "/v1", Key: "k-12345678", Model: "m", Meter: &countingMeter{}}, []string{"x"}); ErrorCode(err) != "budget_exceeded" {
		t.Fatalf("over budget must send nothing: %v", err)
	}
}
