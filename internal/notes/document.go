package notes

import (
	"encoding/json"

	"github.com/grejojoby/mindmax/internal/notedoc"
)

const MaxContentBytes = notedoc.MaxContentBytes

func ValidateDocument(raw json.RawMessage) (int, error) { return notedoc.ValidateDocument(raw) }
func ValidTaskOwner(s string) bool                      { return notedoc.ValidTaskOwner(s) }
func ValidTaskDue(s string) bool                        { return notedoc.ValidTaskDue(s) }

func documentSchema(raw json.RawMessage) (int, error) { return notedoc.ValidateDocument(raw) }
func validateDocument(raw json.RawMessage) error {
	_, err := notedoc.ValidateDocument(raw)
	return err
}
func strictJSON(raw []byte, target any) error { return notedoc.StrictJSON(raw, target) }
func validUUID(s string) bool                 { return notedoc.ValidUUID(s) }
func safeLink(s string) bool                  { return notedoc.SafeLink(s) }
