package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"go.mau.fi/whatsmeow/types"

	"github.com/ribeirogab/zapgate/internal/whatsapp"
)

var (
	errReadOnlyWriteChats = &apiError{status: http.StatusBadRequest, message: "a read-only access writes to no chat, so it takes no write chats"}
	errNoWriteChats       = &apiError{status: http.StatusBadRequest, message: "the write chats need all, or a comma-separated list of group JIDs and phone numbers with the country code"}
)

func chosenWriteChats(ctx context.Context, req SetAccessRequest) ([]string, error) {
	if req.AllWriteChats && req.WriteChats != nil {
		return nil, &apiError{status: http.StatusBadRequest, message: "choose all write chats or a list of write chats, not both"}
	}
	return parseWriteChats(ctx, req.WriteChats)
}

func parseWriteChats(ctx context.Context, values []string) ([]string, error) {
	if values == nil {
		return nil, nil
	}
	if len(values) == 0 {
		return nil, errNoWriteChats
	}
	jids := make([]string, 0, len(values))
	for _, value := range values {
		jid, err := writeChat(ctx, value)
		if err != nil {
			return nil, err
		}
		jids = append(jids, jid.String())
	}
	return jids, nil
}

func writeChat(ctx context.Context, value string) (types.JID, error) {
	jid, err := whatsapp.ParseChat(ctx, nil, value)
	if errors.Is(err, whatsapp.ErrNotPhoneOrJID) || (err == nil && jid.Server == types.HiddenUserServer) {
		return types.JID{}, &apiError{status: http.StatusBadRequest, message: fmt.Sprintf("the write chat %q is not valid: use a group JID or a phone number with the country code", value)}
	}
	if err != nil {
		return types.JID{}, &apiError{status: http.StatusBadRequest, message: err.Error()}
	}
	return jid, nil
}
