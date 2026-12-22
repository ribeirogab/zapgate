package store

import (
	"context"
	"database/sql"
)

const (
	WriteChatsAll    = "all"
	WriteChatsListed = "listed"
)

func (g Grant) LimitsWriteChats() bool { return g.WriteChats != WriteChatsAll }

func (s *Store) GrantWriteChats(ctx context.Context, g Grant) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT chat_jid FROM grant_write_chats WHERE grant_id = ? ORDER BY chat_jid`, g.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jids []string
	for rows.Next() {
		var jid string
		if err := rows.Scan(&jid); err != nil {
			return nil, err
		}
		jids = append(jids, jid)
	}
	return jids, rows.Err()
}

func replaceWriteChats(ctx context.Context, tx *sql.Tx, grantID int64, jids []string) error {
	kind := WriteChatsAll
	if len(jids) > 0 {
		kind = WriteChatsListed
	}
	if _, err := tx.ExecContext(ctx, `UPDATE grants SET write_chats = ? WHERE id = ?`, kind, grantID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM grant_write_chats WHERE grant_id = ?`, grantID); err != nil {
		return err
	}
	for _, jid := range jids {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO grant_write_chats (grant_id, chat_jid) VALUES (?, ?)`, grantID, jid); err != nil {
			return err
		}
	}
	return nil
}
