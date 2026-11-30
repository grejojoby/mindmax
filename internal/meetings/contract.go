// Package meetings implements meeting audio capture, FastRouter transcription and
// minutes. Provider requests, slicing, timing, prompts and validation follow
// docs/meeting-ai-contract.md exactly; change that document first.
package meetings

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

const (
	SampleRate       = 16000
	sliceTargetSecs  = 180
	sliceLookbackSec = 8
	quietWindowSamps = SampleRate / 20 // 50 ms
	quietHopSamps    = SampleRate / 100
	maxTranscriptLen = 100_000 // longest transcript sent in one minutes request
	// P4.5: longer transcripts are summarised in windows of up to windowLen characters, then merged; up to
	// maxLongTranscriptLen characters in all (at most 10 windows and one merge request).
	windowLen            = 60_000
	maxLongTranscriptLen = 500_000
	MaxDurationSecs      = 2 * 60 * 60
	timingEstimated      = "estimated"
)

// Segment is one sentence. Start and End are estimated by character position
// inside the audio slice the sentence came from; they are never exact.
type Segment struct {
	ID       string  `json:"id"`
	Start    float64 `json:"start"`
	End      float64 `json:"end"`
	Text     string  `json:"text"`
	Language *string `json:"language,omitempty"`
	// Speaker is an anonymous label such as "Speaker 1" from a provider that separates speakers (P4.3).
	Speaker string `json:"speaker,omitempty"`
}

type Transcript struct {
	Provider        string    `json:"provider"`
	Locale          string    `json:"locale"`
	Timing          string    `json:"timing"`
	CreatedAt       string    `json:"createdAt"`
	DurationSeconds float64   `json:"durationSeconds"`
	Segments        []Segment `json:"segments"`
	// EditedAt is set when a person corrected the text or speakers (P4.4).
	EditedAt string `json:"editedAt,omitempty"`
}

type sliceRange struct{ start, end int64 } // sample offsets, end exclusive

// planSlices cuts a 16 kHz mono recording into slices of about 180 s. Each cut is
// the centre of the quietest 50 ms window within the last 8 s before the target.
func planSlices(r io.ReaderAt, total int64) ([]sliceRange, error) {
	return planSlicesOf(r, total, sliceTargetSecs)
}

// planSlicesOf cuts at the quietest point before each targetSecs boundary.
func planSlicesOf(r io.ReaderAt, total int64, targetSecs int) ([]sliceRange, error) {
	target := int64(targetSecs) * SampleRate
	lookback := int64(sliceLookbackSec * SampleRate)
	var out []sliceRange
	start := int64(0)
	for total-start > target {
		lo, hi := start+target-lookback, start+target
		buf := make([]byte, (hi-lo)*2)
		if _, err := r.ReadAt(buf, lo*2); err != nil {
			return nil, err
		}
		best, bestEnergy := int64(0), int64(-1)
		for w := int64(0); w+quietWindowSamps <= hi-lo; w += quietHopSamps {
			var e int64
			for i := w; i < w+quietWindowSamps; i++ {
				s := int64(int16(binary.LittleEndian.Uint16(buf[i*2:])))
				e += s * s
			}
			if bestEnergy < 0 || e < bestEnergy {
				best, bestEnergy = w, e
			}
		}
		cut := lo + best + quietWindowSamps/2
		out = append(out, sliceRange{start, cut})
		start = cut
	}
	return append(out, sliceRange{start, total}), nil
}

type sentence struct {
	text       string
	start, end int // rune offsets in the slice text
}

func isSentenceEnd(r rune) bool {
	return r == '.' || r == '!' || r == '?' || r == '।' || r == '॥' || r == '。' || r == '？' || r == '！'
}

// splitSentences ends a sentence after . ! ? or a danda followed by whitespace or the
// end of text, and at line breaks. "3.5" stays whole.
func splitSentences(text string) []sentence {
	runes := []rune(text)
	var out []sentence
	begin := 0
	emit := func(end int) {
		raw := string(runes[begin:end])
		trimmed := strings.TrimSpace(raw)
		if trimmed != "" {
			lead := utf8.RuneCountInString(raw[:len(raw)-len(strings.TrimLeft(raw, " \t\r\n"))])
			out = append(out, sentence{trimmed, begin + lead, begin + lead + utf8.RuneCountInString(trimmed)})
		}
		begin = end
	}
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '\n' {
			emit(i + 1)
			continue
		}
		if !isSentenceEnd(r) {
			continue
		}
		j := i + 1
		for j < len(runes) && isSentenceEnd(runes[j]) {
			j++
		}
		if j == len(runes) || runes[j] == ' ' || runes[j] == '\t' || runes[j] == '\r' || runes[j] == '\n' {
			emit(j)
			i = j - 1
		}
	}
	if begin < len(runes) {
		emit(len(runes))
	}
	return out
}

func round3(v float64) float64 { return float64(int64(v*1000+0.5)) / 1000 }

// segmentsFor builds sentence segments for one slice. Times are estimates by
// character position within [startSec, endSec].
func segmentsFor(text string, startSec, endSec float64, next *int) []Segment {
	total := utf8.RuneCountInString(text)
	if total == 0 {
		return nil
	}
	var out []Segment
	for _, s := range splitSentences(text) {
		*next++
		out = append(out, Segment{
			ID:    fmt.Sprintf("s%04d", *next),
			Start: round3(startSec + (endSec-startSec)*float64(s.start)/float64(total)),
			End:   round3(startSec + (endSec-startSec)*float64(s.end)/float64(total)),
			Text:  s.text,
		})
	}
	return out
}

// ---- Minutes ----

type SummaryPoint struct {
	Text     string   `json:"text"`
	Evidence []string `json:"evidence"`
}
type ActionItem struct {
	Task     string   `json:"task"`
	Owner    *string  `json:"owner"`
	Deadline *string  `json:"deadline"` // YYYY-MM-DD when unambiguous, otherwise the words used
	Evidence []string `json:"evidence"`
	// Review is a short reason when the owner, deadline or commitment is uncertain (P4.6).
	Review *string `json:"review,omitempty"`
}
type Conclusion struct {
	Kind     string   `json:"kind"` // decision, conditional, rejected, proposal or open
	Text     string   `json:"text"`
	Evidence []string `json:"evidence"`
	// Condition is what a conditional agreement depends on; Replaces describes an earlier outcome this one changes
	// or reverses (P4.7).
	Condition *string `json:"condition,omitempty"`
	Replaces  *string `json:"replaces,omitempty"`
}
// SpeakerSummary is what one participant said, raised or agreed to. Inferred is true when the transcript had no
// speaker labels and the model told participants apart from the conversation itself (review, 30 November 2026).
type SpeakerSummary struct {
	Speaker  string         `json:"speaker"`
	Inferred bool           `json:"inferred"`
	Points   []SummaryPoint `json:"points"`
}
type Minutes struct {
	Provider    string         `json:"provider"`
	Language    string         `json:"language"`
	CreatedAt   string         `json:"createdAt"`
	Summary     []SummaryPoint `json:"summary"`
	ActionItems []ActionItem   `json:"actionItems"`
	Conclusions []Conclusion   `json:"conclusions"`
	// Glance is 2-4 very short lines read in seconds; Speakers is the per-participant summary. Both are optional, so
	// minutes written before 30 November 2026 (and by the Mac's own engines) stay valid.
	Glance   []SummaryPoint   `json:"glance,omitempty"`
	Speakers []SpeakerSummary `json:"speakers,omitempty"`
}

const (
	maxGlance          = 4
	maxSpeakers        = 12
	maxSpeakerPoints   = 12
	maxSpeakerNameRune = 80
)

var (
	errBadOutput = errors.New("minutes output was not valid JSON")
	errEvidence  = errors.New("minutes output cited missing or unknown transcript segments")
)

const minutesSchema = `{"glance":[{"text":"","evidence":["s0001"]}],
 "summary":[{"text":"","evidence":["s0001"]}],
 "speakers":[{"speaker":"","inferred":true,"points":[{"text":"","evidence":["s0001"]}]}],
 "actionItems":[{"task":"","owner":null,"deadline":null,"review":null,"evidence":["s0001"]}],
 "conclusions":[{"kind":"decision|conditional|rejected|proposal|open","text":"","condition":null,"replaces":null,"evidence":["s0001"]}]}`

const minutesSystem = "You write meeting minutes from a transcript. Write all output text in %s, keeping names, numbers and negations exact. Only state what the transcript says.%s Every item must cite the transcript segment ids it relies on, such as s0003. " +
	"Never invent an owner or deadline. Action items are only commitments someone accepted; a request, suggestion or hypothetical is not one unless someone agreed to it. The owner is the person who committed, who may not be the speaker; leave owner null unless the transcript makes it clear. Give deadline as YYYY-MM-DD only when the transcript fixes the date unambiguously; otherwise give the words used, such as \"next Friday\", or null. Set review to a short reason whenever the owner, the deadline or the commitment itself is uncertain; otherwise null. " +
	"Conclusions: an agreed outcome is kind \"decision\"; an agreement that depends on something is \"conditional\", with the dependency in condition; an option that was explicitly turned down is \"rejected\"; a proposal that was neither accepted nor rejected is \"proposal\"; anything unresolved is \"open\". When a later outcome changes or reverses an earlier one, give only the later outcome, describe the earlier one in replaces, and cite both. If the meeting reached no decision, add an \"open\" conclusion that says so. " +
	"glance is 2 to 4 very short lines someone can read in five seconds: the main outcomes and what happens next. " +
	"speakers lists each participant with short points on what they said, raised, proposed or agreed to. Never invent a participant. Reply with one JSON object and nothing else."

// meetingDateNote tells the model when the meeting happened so it can resolve relative dates.
const meetingDateNote = " The meeting took place on %s; use it to resolve relative dates."

// ConclusionKinds are the allowed conclusion kinds. decision, proposal and open are the original three.
var ConclusionKinds = map[string]bool{"decision": true, "conditional": true, "rejected": true, "proposal": true, "open": true}

// mergeSystem merges per-window minutes of a long meeting (P4.5). Later decisions replace earlier ones; evidence IDs
// may only come from the parts.
const mergeSystem = "You merge meeting minutes that were written separately for consecutive parts of one meeting, given in order. Write all output text in %s, keeping names, numbers and negations exact. Combine items that say the same thing into one item that keeps all of their evidence ids. When a later part changes, reverses or decides something that an earlier part proposed or decided, keep only the later outcome and say what changed. Keep anything still unresolved as kind \"open\". Keep each item's owner, deadline, review, condition and replaces. Rewrite glance as 2 to 4 short lines for the whole meeting. Combine speakers that are clearly the same participant across parts, keeping their points and evidence; inferred names in different parts may refer to different people, so keep them apart unless the conversation shows they are the same, and keep inferred true for any inferred participant. Do not add facts, owners or deadlines that are not in the parts. Use only evidence ids that appear in the parts. Reply with one JSON object and nothing else."

// mergeMessages builds the merge request: the schema, then the parts as JSON in meeting order.
func mergeMessages(language string, parts []Minutes) (system, user string) {
	type part struct {
		Part        int              `json:"part"`
		Glance      []SummaryPoint   `json:"glance,omitempty"`
		Summary     []SummaryPoint   `json:"summary"`
		Speakers    []SpeakerSummary `json:"speakers,omitempty"`
		ActionItems []ActionItem     `json:"actionItems"`
		Conclusions []Conclusion     `json:"conclusions"`
	}
	list := make([]part, len(parts))
	for i, m := range parts {
		list[i] = part{i + 1, m.Glance, m.Summary, m.Speakers, m.ActionItems, m.Conclusions}
	}
	b, _ := json.Marshal(list)
	return fmt.Sprintf(mergeSystem, OutputLanguages[language]), minutesSchema + "\n\nParts:\n" + string(b)
}

// windows cuts segments into consecutive groups of at most windowLen characters, at segment boundaries.
func windows(segments []Segment, limit int) [][]Segment {
	var out [][]Segment
	start, size := 0, 0
	for i, s := range segments {
		n := utf8.RuneCountInString(s.Text)
		if size > 0 && size+n > limit {
			out = append(out, segments[start:i])
			start, size = i, 0
		}
		size += n
	}
	if start < len(segments) {
		out = append(out, segments[start:])
	}
	return out
}

// OutputLanguages maps the API code to the language name used in the prompt.
var OutputLanguages = map[string]string{"en": "English", "hi": "Hindi", "hinglish": "Hinglish"}

func transcriptLines(segments []Segment) string {
	var b strings.Builder
	for _, s := range segments {
		if s.Speaker != "" {
			b.WriteString("[" + s.ID + "] " + s.Speaker + ": " + s.Text + "\n")
		} else {
			b.WriteString("[" + s.ID + "] " + s.Text + "\n")
		}
	}
	return b.String()
}

func transcriptLength(segments []Segment) int {
	n := 0
	for _, s := range segments {
		n += utf8.RuneCountInString(s.Text)
	}
	return n
}

// speakerNote is added to the system message when the transcript has speaker labels: they are anonymous, so they
// must not become owners.
const speakerNote = " Lines may start with an anonymous speaker label such as \"Speaker 1\"; never use such a label as an owner's name. In speakers, use exactly these labels and set inferred to false."

// inferSpeakersNote is added when the transcript has no labels: participants must be told apart from the text.
const inferSpeakersNote = " The transcript does not say who is talking. For speakers, tell participants apart from the conversation itself (turn-taking, questions and answers, names people use for each other), call each one by a name the transcript uses for them or else Speaker A, Speaker B and so on, and set inferred to true; leave speakers empty if you cannot tell people apart."

// minutesMessages builds the minutes request. meetingDate (for example "Thursday 26 November 2026, time zone
// Asia/Kolkata") is optional.
func minutesMessages(language string, segments []Segment, meetingDate string) (system, user string) {
	date := ""
	if meetingDate != "" {
		date = fmt.Sprintf(meetingDateNote, meetingDate)
	}
	system = fmt.Sprintf(minutesSystem, OutputLanguages[language], date)
	labelled := false
	for _, s := range segments {
		labelled = labelled || s.Speaker != ""
	}
	if labelled {
		system += speakerNote
	} else {
		system += inferSpeakersNote
	}
	return system, minutesSchema + "\n\nTranscript:\n" + transcriptLines(segments)
}

// parseMinutes takes the text from the first "{" to the last "}", decodes it and
// validates evidence. Failing output is rejected, never stored.
func parseMinutes(raw string, segments []Segment) (Minutes, error) {
	var m Minutes
	a, b := strings.Index(raw, "{"), strings.LastIndex(raw, "}")
	if a < 0 || b < a {
		return m, errBadOutput
	}
	if err := json.Unmarshal([]byte(raw[a:b+1]), &m); err != nil {
		return Minutes{}, errBadOutput
	}
	if err := validateMinutes(&m, segments); err != nil {
		return Minutes{}, err
	}
	if m.Summary == nil {
		m.Summary = []SummaryPoint{}
	}
	if m.ActionItems == nil {
		m.ActionItems = []ActionItem{}
	}
	if m.Conclusions == nil {
		m.Conclusions = []Conclusion{}
	}
	return m, nil
}

// shortText trims an optional text field to nil when empty and reports whether it is within 500 characters.
func shortText(v **string) bool {
	if *v == nil {
		return true
	}
	t := strings.TrimSpace(**v)
	if t == "" {
		*v = nil
		return true
	}
	*v = &t
	return utf8.RuneCountInString(t) <= 500
}

// validateMinutes checks that every item has text and cites existing segments.
func validateMinutes(m *Minutes, segments []Segment) error {
	known := make(map[string]bool, len(segments))
	for _, s := range segments {
		known[s.ID] = true
	}
	check := func(text string, evidence []string) error {
		if strings.TrimSpace(text) == "" || len(evidence) == 0 {
			return errEvidence
		}
		for _, id := range evidence {
			if !known[id] {
				return errEvidence
			}
		}
		return nil
	}
	for _, p := range m.Summary {
		if err := check(p.Text, p.Evidence); err != nil {
			return err
		}
	}
	if len(m.Glance) > maxGlance {
		m.Glance = m.Glance[:maxGlance]
	}
	for _, p := range m.Glance {
		if err := check(p.Text, p.Evidence); err != nil {
			return err
		}
	}
	// Speaker labels in the transcript are the only facts about who spoke. Anything else is inferred.
	labels := map[string]bool{}
	for _, s := range segments {
		if s.Speaker != "" {
			labels[s.Speaker] = true
		}
	}
	if len(m.Speakers) > maxSpeakers {
		return errBadOutput
	}
	for i := range m.Speakers {
		sp := &m.Speakers[i]
		sp.Speaker = strings.TrimSpace(sp.Speaker)
		if sp.Speaker == "" || utf8.RuneCountInString(sp.Speaker) > maxSpeakerNameRune || len(sp.Points) == 0 || len(sp.Points) > maxSpeakerPoints {
			return errBadOutput
		}
		sp.Inferred = !labels[sp.Speaker]
		for _, p := range sp.Points {
			if err := check(p.Text, p.Evidence); err != nil {
				return err
			}
		}
	}
	for i := range m.ActionItems {
		a := &m.ActionItems[i]
		if err := check(a.Task, a.Evidence); err != nil {
			return err
		}
		if !shortText(&a.Review) || !shortText(&a.Owner) || !shortText(&a.Deadline) {
			return errBadOutput
		}
	}
	for i := range m.Conclusions {
		c := &m.Conclusions[i]
		if err := check(c.Text, c.Evidence); err != nil {
			return err
		}
		if !ConclusionKinds[c.Kind] || !shortText(&c.Condition) || !shortText(&c.Replaces) {
			return errBadOutput
		}
		if c.Kind == "conditional" && c.Condition == nil {
			return errBadOutput // a conditional agreement must say what it depends on
		}
	}
	return nil
}
