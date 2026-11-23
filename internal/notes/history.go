package notes

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// ValidateContent checks stored snapshots against the same content rules as saves.
func ValidateContent(title string, schema int, content json.RawMessage) error {
	if !utf8.ValidString(title) || strings.ContainsRune(title, 0) || utf8.RuneCountInString(title) > 300 {
		return errors.New("invalid note content")
	}
	required, err := documentSchema(content)
	if err != nil || schema != required {
		return errors.New("invalid note content")
	}
	return nil
}

// SnapshotPrevious records the accepted content and bounds retention in the caller's
// transaction. Callers hold membership and note row locks before using it.
func SnapshotPrevious(ctx context.Context, tx pgx.Tx, id string) error {
	_, err := tx.Exec(ctx, `INSERT INTO public.mindmax_note_versions(owner_id,workspace_id,note_id,revision,title,schema_version,content,updated_at) SELECT owner_id,workspace_id,id,revision,title,schema_version,content,updated_at FROM public.mindmax_notes WHERE id=$1`, id)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM public.mindmax_note_versions WHERE note_id=$1 AND revision NOT IN (SELECT revision FROM public.mindmax_note_versions WHERE note_id=$1 ORDER BY revision DESC LIMIT 20)`, id)
	return err
}
