package tools

import (
	"context"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/ribeirogab/zapgate/internal/store"
)

type mediaMessage struct {
	account store.Account
	chat    store.Chat
	message store.Message
}

func (m mediaMessage) ref() store.MediaRef {
	return store.MediaRef{AccountID: m.account.ID, ChatJID: m.message.ChatJID, MessageID: m.message.ID}
}

func (r *Registry) mediaMessage(ctx context.Context, req *mcp.CallToolRequest, accountName, chat, messageID string) (mediaMessage, error) {
	account, err := r.account(ctx, req, accountName)
	if err != nil {
		return mediaMessage{}, err
	}
	jid, err := parseChat(ctx, r.directory(account), chat)
	if err != nil {
		return mediaMessage{}, err
	}
	msg, err := r.deps.Store.Message(ctx, account.ID, jid.String(), messageID)
	if errors.Is(err, store.ErrNotFound) {
		return mediaMessage{}, fmt.Errorf("the account %s has no stored message %q in the chat %s; call get_messages to find the message id", account.Name, messageID, jid)
	}
	if err != nil {
		return mediaMessage{}, err
	}
	if msg.Media == nil {
		return mediaMessage{}, fmt.Errorf("the message %q is a %s message and has no file", msg.ID, msg.Kind)
	}
	stored, err := r.deps.Store.Chat(ctx, account.ID, msg.ChatJID)
	return mediaMessage{account: account, chat: stored, message: msg}, err
}

func mediaViewOf(m *store.Media) mediaView {
	return mediaView{Mime: m.Mime, Size: m.Size, Seconds: m.Seconds, VoiceNote: m.VoiceNote}
}
