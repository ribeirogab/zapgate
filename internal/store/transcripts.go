package store

import (
	"context"
	"database/sql"
	"errors"
)

func (s *Store) Transcript(ctx context.Context, ref MediaRef) (string, bool, error) {
	var text sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT transcript FROM media WHERE account_id = ? AND chat_jid = ? AND message_id = ?`,
		ref.AccountID, ref.ChatJID, ref.MessageID).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, ErrNotFound
	}
	return text.String, text.Valid, err
}

func (s *Store) SetTranscript(ctx context.Context, ref MediaRef, text string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE media SET transcript = ? WHERE account_id = ? AND chat_jid = ? AND message_id = ?`,
		text, ref.AccountID, ref.ChatJID, ref.MessageID)
	return err
}
