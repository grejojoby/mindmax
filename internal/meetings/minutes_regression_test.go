package meetings

// Regression cases for action items (P4.6) and conclusions (P4.7): testdata/minutes_regression.json. The offline test
// checks the fixtures and the checker against each case's golden answer; TestMinutesRegressionLive (opt-in) sends the
// cases to a real summary model and reports which checks fail. Synthetic text only: never real meetings.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

type regressionCheck struct {
	Type      string   `json:"type"`
	Match     string   `json:"match"`
	Unless    string   `json:"unless"`
	Owner     string   `json:"owner"`
	Deadline  string   `json:"deadline"`
	Kinds     []string `json:"kinds"`
	Condition string   `json:"condition"`
}

type regressionCase struct {
	Name        string            `json:"name"`
	Language    string            `json:"language"`
	MeetingDate string            `json:"meetingDate"`
	Segments    []Segment         `json:"segments"`
	Checks      []regressionCheck `json:"checks"`
	Golden      json.RawMessage   `json:"golden"`
}

func loadRegression(t *testing.T) []regressionCase {
	t.Helper()
	raw, err := os.ReadFile("testdata/minutes_regression.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Cases []regressionCase `json:"cases"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f.Cases
}

func rx(pattern string) *regexp.Regexp { return regexp.MustCompile("(?i)" + pattern) }

func optional(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// failedChecks returns a description of every check the minutes fail.
func failedChecks(m Minutes, checks []regressionCheck) []string {
	var out []string
	kindOK := func(kind string, kinds []string) bool {
		for _, k := range kinds {
			if k == kind {
				return true
			}
		}
		return len(kinds) == 0
	}
	for _, c := range checks {
		match := rx(c.Match)
		unless := func(text string) bool { return c.Unless != "" && rx(c.Unless).MatchString(text) }
		switch c.Type {
		case "noAction":
			for _, a := range m.ActionItems {
				if match.MatchString(a.Task) && !unless(a.Task) {
					out = append(out, fmt.Sprintf("unexpected action %q", a.Task))
				}
			}
		case "noActionOwned":
			for _, a := range m.ActionItems {
				if match.MatchString(a.Task) && rx(c.Owner).MatchString(optional(a.Owner)) {
					out = append(out, fmt.Sprintf("unexpected action %q owned by %q", a.Task, optional(a.Owner)))
				}
			}
		case "actionOwner", "actionDeadline":
			found := false
			for _, a := range m.ActionItems {
				if !match.MatchString(a.Task) {
					continue
				}
				found = true
				if c.Type == "actionOwner" && !rx(c.Owner).MatchString(optional(a.Owner)) {
					out = append(out, fmt.Sprintf("action %q owner %q, want /%s/", a.Task, optional(a.Owner), c.Owner))
				}
				if c.Type == "actionDeadline" && !rx(c.Deadline).MatchString(optional(a.Deadline)) {
					out = append(out, fmt.Sprintf("action %q deadline %q, want /%s/", a.Task, optional(a.Deadline), c.Deadline))
				}
			}
			if !found {
				out = append(out, fmt.Sprintf("no action matching /%s/", c.Match))
			}
		case "conclusion":
			found := false
			for _, k := range m.Conclusions {
				if match.MatchString(k.Text) && kindOK(k.Kind, c.Kinds) && (c.Condition == "" || rx(c.Condition).MatchString(optional(k.Condition))) {
					found = true
				}
			}
			if !found {
				out = append(out, fmt.Sprintf("no %v conclusion matching /%s/%s", c.Kinds, c.Match, map[bool]string{true: " with condition /" + c.Condition + "/"}[c.Condition != ""]))
			}
		case "noConclusion":
			for _, k := range m.Conclusions {
				if match.MatchString(k.Text) && kindOK(k.Kind, c.Kinds) && !unless(k.Text) {
					out = append(out, fmt.Sprintf("unexpected %s conclusion %q", k.Kind, k.Text))
				}
			}
		default:
			out = append(out, "unknown check type "+c.Type)
		}
	}
	return out
}

func TestMinutesRegressionFixturesAndChecker(t *testing.T) {
	cases := loadRegression(t)
	if len(cases) < 8 {
		t.Fatalf("expected the eight regression cases, got %d", len(cases))
	}
	for _, c := range cases {
		m, err := parseMinutes(string(c.Golden), c.Segments)
		if err != nil {
			t.Fatalf("%s: golden answer is invalid: %v", c.Name, err)
		}
		if fails := failedChecks(m, c.Checks); len(fails) > 0 {
			t.Errorf("%s: golden answer fails its own checks: %v", c.Name, fails)
		}
		if _, ok := OutputLanguages[c.Language]; !ok || c.MeetingDate == "" {
			t.Errorf("%s: language and meeting date are required", c.Name)
		}
	}
	// The checker catches the mistakes it exists for.
	bad := Minutes{
		ActionItems: []ActionItem{{Task: "Update the sales deck", Evidence: []string{"s0001"}}},
		Conclusions: []Conclusion{{Kind: "decision", Text: "Ship on Friday", Evidence: []string{"s0001"}}},
	}
	if len(failedChecks(bad, []regressionCheck{{Type: "noAction", Match: "deck"}})) != 1 ||
		len(failedChecks(bad, []regressionCheck{{Type: "noConclusion", Match: "friday", Unless: "monday", Kinds: []string{"decision"}}})) != 1 ||
		len(failedChecks(bad, []regressionCheck{{Type: "actionOwner", Match: "quote", Owner: "asha"}})) != 1 {
		t.Fatal("the checker must report suggestion, reversal and missing-action failures")
	}
}

// TestMinutesRegressionLive sends every case to a real summary model. Opt-in: set MINDMAX_EVAL_CHAT_URL, _KEY and
// _MODEL. It reports each failed check; it is evidence for review, not a quality claim (eight synthetic cases).
func TestMinutesRegressionLive(t *testing.T) {
	base, key, model := os.Getenv("MINDMAX_EVAL_CHAT_URL"), os.Getenv("MINDMAX_EVAL_CHAT_KEY"), os.Getenv("MINDMAX_EVAL_CHAT_MODEL")
	if base == "" || key == "" || model == "" {
		t.Skip("opt-in: set MINDMAX_EVAL_CHAT_URL, _KEY and _MODEL to run the minutes regression cases against a real model")
	}
	p := &pipeline{provider: NewProvider(), now: time.Now}
	cfg := ProviderConfig{BaseURL: strings.TrimRight(base, "/"), Key: key, Model: model}
	passed := 0
	cases := loadRegression(t)
	for _, c := range cases {
		m, err := p.Minutes(context.Background(), cfg, c.Language, c.MeetingDate, c.Segments, func() {})
		if err != nil {
			t.Errorf("%s: %v", c.Name, err)
			continue
		}
		if fails := failedChecks(m, c.Checks); len(fails) > 0 {
			t.Errorf("%s: %s", c.Name, strings.Join(fails, "; "))
			continue
		}
		passed++
	}
	t.Logf("%s: %d of %d cases passed", model, passed, len(cases))
}
