ALTER TABLE grants ADD COLUMN write_chats TEXT NOT NULL DEFAULT 'all' CHECK (write_chats IN ('all', 'listed'));

CREATE TABLE grant_write_chats (
  grant_id INTEGER NOT NULL REFERENCES grants (id) ON DELETE CASCADE,
  chat_jid TEXT NOT NULL,
  PRIMARY KEY (grant_id, chat_jid)
);
