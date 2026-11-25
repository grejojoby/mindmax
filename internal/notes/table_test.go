package notes

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

var tableSeq int

func pid() string { tableSeq++; return fmt.Sprintf("aaaaaaaa-aaaa-4aaa-8aaa-%012d", tableSeq) }

func para(text string) string {
	if text == "" {
		return `{"type":"paragraph","attrs":{"id":"` + pid() + `"}}`
	}
	return `{"type":"paragraph","attrs":{"id":"` + pid() + `"},"content":[{"type":"text","text":"` + text + `"}]}`
}
func cell(kind, attrs, text string) string {
	if attrs == "" {
		attrs = `{"colspan":1,"rowspan":1,"colwidth":null}`
	}
	return `{"type":"` + kind + `","attrs":` + attrs + `,"content":[` + para(text) + `]}`
}
func row(cells ...string) string {
	return `{"type":"tableRow","content":[` + strings.Join(cells, ",") + `]}`
}
func table(rows ...string) string {
	return `{"type":"table","content":[` + strings.Join(rows, ",") + `]}`
}
func doc(blocks ...string) string {
	return `{"type":"doc","content":[` + strings.Join(blocks, ",") + `]}`
}

func schemaOf(t *testing.T, body string) (int, error) {
	t.Helper()
	return documentSchema(json.RawMessage(body))
}

func TestTableDocumentsRequireSchemaVersionTwo(t *testing.T) {
	plain := doc(para("hello"))
	if v, err := schemaOf(t, plain); err != nil || v != 1 {
		t.Fatalf("plain note must stay version 1: %d %v", v, err)
	}
	withTable := doc(table(row(cell("tableHeader", "", "Time"), cell("tableHeader", "", "Text")), row(cell("tableCell", "", "00:01"), cell("tableCell", "", "हिन्दी text"))))
	if v, err := schemaOf(t, withTable); err != nil || v != 2 {
		t.Fatalf("table note must be version 2: %d %v", v, err)
	}
	block := doc(`{"type":"meetingBlock","attrs":{"meetingId":"11111111-1111-4111-8111-111111111111"}}`)
	if v, err := schemaOf(t, block); err != nil || v != 2 {
		t.Fatalf("meeting block must be version 2: %d %v", v, err)
	}
	if v, err := schemaOf(t, doc(`{"type":"meetingBlock","attrs":{"meetingId":null}}`)); err != nil || v != 2 {
		t.Fatalf("empty meeting block: %d %v", v, err)
	}
	// The stated version must match exactly: a v1 client can never write these nodes.
	if documentMatchesSchema(json.RawMessage(withTable), 1) || !documentMatchesSchema(json.RawMessage(withTable), 2) || documentMatchesSchema(json.RawMessage(plain), 2) || !documentMatchesSchema(json.RawMessage(plain), 1) {
		t.Fatal("schema version must equal the version the content requires")
	}
	if ValidateContent("t", 1, json.RawMessage(withTable)) == nil || ValidateContent("t", 2, json.RawMessage(withTable)) != nil {
		t.Fatal("stored snapshots must use the same rule")
	}
}

func TestTableStructureRules(t *testing.T) {
	ok := cell("tableCell", "", "x")
	for name, body := range map[string]string{
		"table with no rows":       doc(`{"type":"table","content":[]}`),
		"row with no cells":        doc(table(`{"type":"tableRow","content":[]}`)),
		"cell directly in table":   doc(`{"type":"table","content":[` + ok + `]}`),
		"paragraph in row":         doc(table(`{"type":"tableRow","content":[` + para("x") + `]}`)),
		"cell with no content":     doc(table(row(`{"type":"tableCell","attrs":{"colspan":1,"rowspan":1,"colwidth":null},"content":[]}`))),
		"heading in a cell":        doc(table(row(`{"type":"tableCell","attrs":{"colspan":1,"rowspan":1,"colwidth":null},"content":[{"type":"heading","attrs":{"id":"` + pid() + `","level":1},"content":[{"type":"text","text":"x"}]}]}`))),
		"list in a cell":           doc(table(row(`{"type":"tableCell","attrs":{"colspan":1,"rowspan":1,"colwidth":null},"content":[{"type":"bulletList","attrs":{"id":"` + pid() + `"},"content":[]}]}`))),
		"nested table":             doc(table(row(`{"type":"tableCell","attrs":{"colspan":1,"rowspan":1,"colwidth":null},"content":[` + table(row(ok)) + `]}`))),
		"table attrs":              doc(`{"type":"table","attrs":{"x":1},"content":[` + row(ok) + `]}`),
		"row attrs":                doc(table(`{"type":"tableRow","attrs":{"x":1},"content":[` + ok + `]}`)),
		"colspan zero":             doc(table(row(cell("tableCell", `{"colspan":0,"rowspan":1,"colwidth":null}`, "x")))),
		"colspan nine":             doc(table(row(cell("tableCell", `{"colspan":9,"rowspan":1,"colwidth":null}`, "x")))),
		"rowspan nine":             doc(table(row(cell("tableCell", `{"colspan":1,"rowspan":9,"colwidth":null}`, "x")))),
		"colspan string":           doc(table(row(cell("tableCell", `{"colspan":"2","rowspan":1,"colwidth":null}`, "x")))),
		"colwidth zero":            doc(table(row(cell("tableCell", `{"colspan":1,"rowspan":1,"colwidth":[0]}`, "x")))),
		"colwidth not array":       doc(table(row(cell("tableCell", `{"colspan":1,"rowspan":1,"colwidth":100}`, "x")))),
		"unknown cell attr":        doc(table(row(cell("tableCell", `{"colspan":1,"rowspan":1,"colwidth":null,"style":"x"}`, "x")))),
		"block id on meetingBlock": doc(`{"type":"meetingBlock","attrs":{"meetingId":null,"id":"11111111-1111-4111-8111-111111111111"}}`),
		"bad meeting id":           doc(`{"type":"meetingBlock","attrs":{"meetingId":"../x"}}`),
		"meeting block content":    doc(`{"type":"meetingBlock","attrs":{"meetingId":null},"content":[` + para("x") + `]}`),
		"duplicate paragraph ids":  doc(table(row(`{"type":"tableCell","attrs":{"colspan":1,"rowspan":1,"colwidth":null},"content":[{"type":"paragraph","attrs":{"id":"11111111-1111-4111-8111-111111111111"}},{"type":"paragraph","attrs":{"id":"11111111-1111-4111-8111-111111111111"}}]}`))),
	} {
		if _, err := schemaOf(t, body); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	valid := map[string]string{
		"merged cells with widths": doc(table(row(cell("tableCell", `{"colspan":2,"rowspan":2,"colwidth":[120,80]}`, "x"), cell("tableCell", "", "y")))),
		"several paragraphs":       doc(table(row(`{"type":"tableCell","attrs":{"colspan":1,"rowspan":1,"colwidth":null},"content":[` + para("a") + `,` + para("") + `]}`))),
		"hard break and marks":     doc(table(row(`{"type":"tableCell","attrs":{"colspan":1,"rowspan":1,"colwidth":null},"content":[{"type":"paragraph","attrs":{"id":"` + pid() + `"},"content":[{"type":"text","text":"a","marks":[{"type":"bold"}]},{"type":"hardBreak"},{"type":"text","text":"b"}]}]}`))),
		"table in blockquote":      doc(`{"type":"blockquote","attrs":{"id":"` + pid() + `"},"content":[` + table(row(ok)) + `]}`),
		"attrs omitted":            doc(table(row(`{"type":"tableCell","content":[` + para("x") + `]}`))),
	}
	for name, body := range valid {
		if v, err := schemaOf(t, body); err != nil || v != 2 {
			t.Errorf("%s: %d %v", name, v, err)
		}
	}
}

func TestTableLimits(t *testing.T) {
	cellsN := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = cell("tableCell", "", "x")
		}
		return out
	}
	if _, err := schemaOf(t, doc(table(row(cellsN(8)...)))); err != nil {
		t.Fatalf("8 columns must be accepted: %v", err)
	}
	if _, err := schemaOf(t, doc(table(row(cellsN(9)...)))); err == nil {
		t.Fatal("9 columns accepted")
	}
	if _, err := schemaOf(t, doc(table(row(cell("tableCell", `{"colspan":5,"rowspan":1,"colwidth":null}`, "x"), cell("tableCell", `{"colspan":4,"rowspan":1,"colwidth":null}`, "y"))))); err == nil {
		t.Fatal("colspans summing to 9 accepted")
	}
	rows := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = row(cell("tableCell", "", "x"))
		}
		return out
	}
	if _, err := schemaOf(t, doc(table(rows(5000)...))); err != nil {
		t.Fatalf("5000 rows must be accepted: %v", err)
	}
	if _, err := schemaOf(t, doc(table(rows(5001)...))); err == nil {
		t.Fatal("5001 rows accepted")
	}
	tables := func(n int) string {
		out := make([]string, n)
		for i := range out {
			out[i] = table(row(cell("tableCell", "", "x")))
		}
		return doc(out...)
	}
	if _, err := schemaOf(t, tables(20)); err != nil {
		t.Fatalf("20 tables must be accepted: %v", err)
	}
	if _, err := schemaOf(t, tables(21)); err == nil {
		t.Fatal("21 tables accepted")
	}
}

func TestExistingNodeBudgetRaisedForTables(t *testing.T) {
	// A long transcript table needs far more than the old 5,000-node budget.
	rows := make([]string, 1500)
	for i := range rows {
		rows[i] = row(cell("tableCell", "", "00:01"), cell("tableCell", "", "text"))
	}
	if _, err := schemaOf(t, doc(table(rows...))); err != nil {
		t.Fatalf("1,500 transcript rows must fit: %v", err)
	}
}

func taskItemJSON(attrs string) string {
	return `{"type":"taskList","attrs":{"id":"` + pid() + `"},"content":[{"type":"taskItem","attrs":{"id":"` + pid() + `",` + attrs + `},"content":[` + para("Ship it") + `]}]}`
}
func taskDoc(attrs string) string { return doc(taskItemJSON(attrs)) }

func TestTaskOwnerDueRequireSchemaVersionThree(t *testing.T) {
	for attrs, want := range map[string]int{
		`"checked":false`:                                            1,
		`"checked":false,"owner":null,"due":null`:                    1,
		`"checked":false,"owner":"Asha K","due":null`:                3,
		`"checked":true,"due":"2026-12-01"`:                          3,
		`"checked":true,"owner":"नेहा","due":"2028-02-29"`:           3,
		`"checked":false,"owner":"` + strings.Repeat("é", 100) + `"`: 3,
	} {
		if v, err := schemaOf(t, taskDoc(attrs)); err != nil || v != want {
			t.Errorf("%s: got %d %v, want %d", attrs, v, err, want)
		}
	}
	withDue := taskDoc(`"checked":false,"due":"2026-12-01"`)
	if documentMatchesSchema(json.RawMessage(withDue), 1) || documentMatchesSchema(json.RawMessage(withDue), 2) || !documentMatchesSchema(json.RawMessage(withDue), 3) {
		t.Fatal("owner/due must require exactly version 3")
	}
	// A note with both a table and a task owner needs version 3; either alone keeps its version.
	mixed := doc(table(row(cell("tableCell", "", "x"))), taskItemJSON(`"checked":false,"owner":"A"`))
	if v, err := schemaOf(t, mixed); err != nil || v != 3 {
		t.Fatalf("mixed table and task owner: %d %v", v, err)
	}
	if v, err := schemaOf(t, doc(taskItemJSON(`"checked":false,"owner":"A"`), table(row(cell("tableCell", "", "x"))))); err != nil || v != 3 {
		t.Fatalf("task owner before table: %d %v", v, err)
	}
	if ValidateContent("t", 3, json.RawMessage(withDue)) != nil || ValidateContent("t", 2, json.RawMessage(withDue)) == nil {
		t.Fatal("stored snapshots must use the same rule")
	}
}

func TestTaskOwnerDueRejections(t *testing.T) {
	for name, attrs := range map[string]string{
		"empty owner":         `"checked":false,"owner":""`,
		"blank owner":         `"checked":false,"owner":"   "`,
		"untrimmed owner":     `"checked":false,"owner":" Asha"`,
		"101 character owner": `"checked":false,"owner":"` + strings.Repeat("a", 101) + `"`,
		"control character":   `"checked":false,"owner":"A\u0007B"`,
		"newline":             `"checked":false,"owner":"A\nB"`,
		"owner not a string":  `"checked":false,"owner":5`,
		"owner object":        `"checked":false,"owner":{"name":"A"}`,
		"due not a string":    `"checked":false,"due":20261201`,
		"due wrong format":    `"checked":false,"due":"2026-1-5"`,
		"due slashes":         `"checked":false,"due":"2026/12/01"`,
		"due with time":       `"checked":false,"due":"2026-12-01T00:00:00Z"`,
		"due not a real day":  `"checked":false,"due":"2026-02-30"`,
		"due not leap year":   `"checked":false,"due":"2027-02-29"`,
		"due month 13":        `"checked":false,"due":"2026-13-01"`,
		"due empty":           `"checked":false,"due":""`,
		"unknown attribute":   `"checked":false,"assignee":"A"`,
	} {
		if v, err := schemaOf(t, taskDoc(attrs)); err == nil {
			t.Errorf("%s: accepted as version %d", name, v)
		}
	}
	// owner and due belong only to task items.
	if _, err := schemaOf(t, doc(`{"type":"paragraph","attrs":{"id":"`+pid()+`","owner":"A"}}`)); err == nil {
		t.Error("owner on a paragraph was accepted")
	}
	if _, err := schemaOf(t, doc(`{"type":"taskList","attrs":{"id":"`+pid()+`","due":"2026-12-01"},"content":[]}`)); err == nil {
		t.Error("due on a taskList was accepted")
	}
}

// The web tests (web/tests/task-owner-due.test.mjs) load the same fixtures, so the Go
// validator and the client validators are checked against identical documents.
func TestSharedTaskFixturesAgreeWithClient(t *testing.T) {
	for file, want := range map[string]int{"testdata/task-owner-due.json": 3, "testdata/task-plain.json": 1} {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if v, err := documentSchema(raw); err != nil || v != want {
			t.Fatalf("%s: version %d, %v; want %d", file, v, err, want)
		}
		if !documentMatchesSchema(raw, want) || documentMatchesSchema(raw, want%3+1) {
			t.Fatalf("%s: stated version must equal %d exactly", file, want)
		}
	}
}
