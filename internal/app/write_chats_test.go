package app_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/ribeirogab/zapgate/internal/admin"
	"github.com/ribeirogab/zapgate/internal/apptest"
)

func createLockedToken(t *testing.T, h *apptest.Harness, extra ...string) string {
	t.Helper()
	created := h.CLI(t, append([]string{"tokens", "create", "bot", "--accounts", "work", "--write-chats", familyJID.String()}, extra...)...)
	if created.Code != 0 {
		t.Fatalf("tokens create: %q", created.Stderr)
	}
	return tokenFrom(t, created.Stdout)
}

func TestAnAccessWithWriteChatsWritesInThemAndNowhereElse(t *testing.T) {
	for _, path := range protocolPaths {
		t.Run(path.name, func(t *testing.T) {
			h := apptest.Start(t)
			h.AddAccount(t, "work", workPhone, "Alex")
			h.WhatsApp.Emit(workPhone, message(direct(mariaJID, "3EB0M1", "Maria", morning), text("oi")))
			o := &owner{answer: "accept"}
			session := h.Connect(t, createLockedToken(t, h, "--approval", "app"), apptest.WithProtocol(path.protocol), o.elicitation())

			for name, args := range writeTools {
				result := callTool(t, session, name, withWork(args))

				want := "the access bot cannot write to the chat 5531944443333@s.whatsapp.net, so nothing was done; the owner lets it write only to 120363012345678901@g.us"
				if !result.IsError || errorText(result) != want {
					t.Errorf("%s outside the write chats: error %v %q", name, result.IsError, errorText(result))
				}
			}
			byPhone := callTool(t, session, "send_message", withWork(map[string]any{"to": "+" + mariaPhone, "text": "oi"}))
			if !byPhone.IsError || len(h.WhatsApp.Sent(workPhone)) != 0 || len(h.WhatsApp.Receipts(workPhone)) != 0 {
				t.Fatalf("a write outside the write chats reached WhatsApp: %q", errorText(byPhone))
			}

			sent := callTool(t, session, "send_message", withWork(map[string]any{"to": familyJID.String(), "text": "Chego às 15h"}))

			if sent.IsError {
				t.Fatalf("send_message to the write chat failed: %s", errorText(sent))
			}
			if got := h.WhatsApp.Sent(workPhone); len(got) != 1 || got[0].To != familyJID || got[0].Message.GetConversation() != "Chego às 15h" {
				t.Fatalf("WhatsApp got %+v", got)
			}
			if read := getMessages(t, session, withWork(map[string]any{"chat": mariaJID.String()})); !strings.Contains(structured(t, read), `"id":"3EB0M1"`) {
				t.Fatalf("the write chats changed what the access reads: %s", structured(t, read))
			}
		})
	}
}

func TestAWriteOutsideTheWriteChatsIsRefusedBeforeTheOwnerIsAsked(t *testing.T) {
	h := apptest.Start(t)
	h.AddAccount(t, "work", workPhone, "Alex")
	o := &owner{answer: "accept"}
	session := h.Connect(t, createLockedToken(t, h), o.elicitation())

	result := callTool(t, session, "send_message", withWork(map[string]any{"to": mariaJID.String(), "text": "oi"}))

	if !result.IsError || len(o.questions()) != 0 || len(h.WhatsApp.Sent(workPhone)) != 0 {
		t.Fatalf("error %v, asked %q", result.IsError, o.questions())
	}
}

func TestAWriteChatGivenAsAPhoneNumberAcceptsTheLIDOfThatPerson(t *testing.T) {
	h := apptest.Start(t)
	h.AddAccount(t, "work", workPhone, "Alex")
	h.WhatsApp.MapLID(mariaLID, mariaJID)
	created := h.CLI(t, "tokens", "create", "bot", "--accounts", "work", "--approval", "app", "--write-chats", "+55 31 94444-3333")
	session := h.Connect(t, tokenFrom(t, created.Stdout))

	allowed := callTool(t, session, "send_message", withWork(map[string]any{"to": mariaLID.String(), "text": "oi"}))
	refused := callTool(t, session, "send_message", withWork(map[string]any{"to": joaoJID.String(), "text": "oi"}))

	if allowed.IsError || !refused.IsError {
		t.Fatalf("maria: %q, joão: %q", errorText(allowed), errorText(refused))
	}
}

func TestAccessSetChangesTheWriteChatsOnTheNextCall(t *testing.T) {
	h := apptest.Start(t)
	h.AddAccount(t, "work", workPhone, "Alex")
	session := h.Connect(t, h.StaticToken(t, "bot", []string{"work"}, false))
	toMaria := withWork(map[string]any{"to": mariaJID.String(), "text": "oi"})

	locked := h.CLI(t, "access", "set", "bot", "--write-chats", familyJID.String())

	if locked.Code != 0 || locked.Stdout != "the access bot now writes to the chats: 120363012345678901@g.us\n" {
		t.Fatalf("exit %d, stdout %q, stderr %q", locked.Code, locked.Stdout, locked.Stderr)
	}
	if rows := tableRows(t, h.CLI(t, "access", "list").Stdout); rows[1] != "bot static work read-write elicitation 120363012345678901@g.us 2026-10-13T12:00:00Z" {
		t.Fatalf("access list %q", rows)
	}
	if result := callTool(t, session, "send_message", toMaria); !result.IsError {
		t.Fatal("the open session wrote outside the write chats")
	}
	h.CLI(t, "access", "set", "bot", "--approval", "app")
	if result := callTool(t, session, "send_message", toMaria); !result.IsError {
		t.Fatal("a change of the approval mode opened the write chats")
	}

	opened := h.CLI(t, "access", "set", "bot", "--write-chats", "all")

	if opened.Stdout != "the access bot now writes to the chats: all\n" {
		t.Fatalf("stdout %q, stderr %q", opened.Stdout, opened.Stderr)
	}
	if result := callTool(t, session, "send_message", toMaria); result.IsError {
		t.Fatalf("send_message failed: %s", errorText(result))
	}
}

func TestTokensCreateShowsAndAuditsTheWriteChats(t *testing.T) {
	h := apptest.Start(t)
	h.AddAccount(t, "work", workPhone, "Alex")

	created := h.CLI(t, "tokens", "create", "bot", "--accounts", "work", "--approval", "app", "--write-chats", familyJID.String()+",+"+mariaPhone)

	if !strings.HasPrefix(created.Stdout, "created the access bot (static token, accounts: work, approval: app, write chats: 120363012345678901@g.us,5531944443333@s.whatsapp.net)\n") {
		t.Fatalf("exit %d, stdout %q, stderr %q", created.Code, created.Stdout, created.Stderr)
	}
	actions := linesWithMessage(h.AuditLines(t), "admin")
	assertFields(t, actions[len(actions)-1], map[string]string{"action": "token_create", "grant": "bot", "write_chats": "listed"})
}

func TestInvalidWriteChatsCreateNoAccess(t *testing.T) {
	cases := map[string]struct {
		args   []string
		stderr string
	}{
		"empty list":       {args: []string{"--write-chats", ","}, stderr: "zapgate: the write chats need all, or a comma-separated list of group JIDs and phone numbers with the country code\n"},
		"not a chat":       {args: []string{"--write-chats", "família"}, stderr: "zapgate: the write chat \"família\" is not valid: use a group JID or a phone number with the country code\n"},
		"hidden identity":  {args: []string{"--write-chats", mariaLID.String()}, stderr: "zapgate: the write chat \"" + mariaLID.String() + "\" is not valid: use a group JID or a phone number with the country code\n"},
		"read-only access": {args: []string{"--read-only", "--write-chats", familyJID.String()}, stderr: "zapgate: a read-only access writes to no chat, so it takes no write chats\n"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := apptest.Start(t)
			h.AddAccount(t, "work", workPhone, "Alex")

			created := h.CLI(t, append([]string{"tokens", "create", "bot", "--accounts", "work"}, tc.args...)...)

			if created.Code != 1 || created.Stderr != tc.stderr {
				t.Fatalf("exit %d, stderr %q", created.Code, created.Stderr)
			}
			if list := h.CLI(t, "access", "list").Stdout; list != "no access yet\n" {
				t.Fatalf("access list %q", list)
			}
		})
	}
}

func TestAccessSetRefusesWriteChatsForAReadOnlyAccessAndUnclearChoices(t *testing.T) {
	h := apptest.Start(t)
	h.AddAccount(t, "work", workPhone, "Alex")
	h.StaticToken(t, "reader", []string{"work"}, true)
	h.StaticToken(t, "bot", []string{"work"}, false)
	cases := map[string]struct {
		access string
		req    admin.SetAccessRequest
	}{
		"read-only":    {access: "reader", req: admin.SetAccessRequest{WriteChats: []string{familyJID.String()}}},
		"empty list":   {access: "bot", req: admin.SetAccessRequest{WriteChats: []string{}}},
		"all and list": {access: "bot", req: admin.SetAccessRequest{AllWriteChats: true, WriteChats: []string{familyJID.String()}}},
	}
	for name, tc := range cases {
		_, err := h.Owner.SetAccess(context.Background(), tc.access, tc.req)

		var apiErr *admin.Error
		if !errors.As(err, &apiErr) || apiErr.Status != http.StatusBadRequest {
			t.Errorf("%s: error %v, want a 400 from the owner API", name, err)
		}
	}
}
