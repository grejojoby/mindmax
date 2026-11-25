package attachments

import (
	"context"
	"errors"
	"io"

	"github.com/grejojoby/mindmax/internal/identity"
)

// Errors returned by Ingest. They carry no filesystem or database detail.
var (
	ErrIngestName     = errors.New("attachment name is not allowed")
	ErrIngestContent  = errors.New("attachment content is not accepted")
	ErrIngestTooLarge = errors.New("attachment is larger than the limit")
	ErrIngestQuota    = errors.New("attachment limits are reached")
	ErrIngestNote     = errors.New("note not found")
	ErrIngestConflict = errors.New("attachment id is already used by different content")
	ErrIngestBusy     = errors.New("attachments are unavailable")
)

// Ingest stores a file from a server feature (an importer) with exactly the rules an upload
// follows: name, size, content detection, quotas and an idempotent insert by id. Repeating a
// call with the same id, note, name and bytes returns the stored attachment unchanged.
func (h *Handler) Ingest(ctx context.Context, p identity.Principal, id, note, name string, r io.Reader) (Attachment, error) {
	var empty Attachment
	if !validUUID(id) || !validUUID(note) {
		return empty, ErrIngestNote
	}
	if !validName(name) {
		return empty, ErrIngestName
	}
	item, err := h.store.receive(r)
	if err != nil {
		switch {
		case errors.Is(err, errTooLarge):
			return empty, ErrIngestTooLarge
		case errors.Is(err, errContent):
			return empty, ErrIngestContent
		}
		return empty, ErrIngestBusy
	}
	defer h.store.remove(item.key)
	f, err := h.store.open(item.key)
	if err != nil {
		return empty, ErrIngestBusy
	}
	media, err := validateContent(f, name, item.size)
	closeErr := f.Close()
	if err != nil {
		if errors.Is(err, errContent) {
			return empty, ErrIngestContent
		}
		return empty, ErrIngestBusy
	}
	if closeErr != nil {
		return empty, ErrIngestBusy
	}
	accepted, status := h.finalize(ctx, p, id, note, name, media, item)
	switch status {
	case 200:
		return accepted, nil
	case 404:
		return empty, ErrIngestNote
	case 409:
		return empty, ErrIngestConflict
	case 413:
		return empty, ErrIngestQuota
	}
	return empty, ErrIngestBusy
}
