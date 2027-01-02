package app_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"

	"github.com/ribeirogab/zapgate/internal/apptest"
	"github.com/ribeirogab/zapgate/internal/config"
)

const (
	voiceID        = "3EB0V1"
	voiceContent   = "OggS the voice of Maria"
	spokenText     = "o pedido chega na terça"
	shortWait      = 50 * time.Millisecond
	generousWait   = 10 * time.Second
	stillRunning   = "the transcription is still running; call transcribe_media again now with the same arguments to get the text"
	notTranscribed = "the file was not transcribed: "
)

func (f cdnFile) voiceNote() *waE2E.Message {
	return &waE2E.Message{AudioMessage: &waE2E.AudioMessage{
		Mimetype: proto.String("audio/ogg; codecs=opus"), PTT: proto.Bool(true), Seconds: proto.Uint32(7), FileLength: proto.Uint64(uint64(len(f.content))),
		MediaKey: f.key, DirectPath: proto.String(f.path), FileSHA256: make([]byte, 32), FileEncSHA256: make([]byte, 32),
	}}
}

func voiceFromMaria(t *testing.T, h *apptest.Harness) *mcp.ClientSession {
	t.Helper()
	session := workSession(t, h)
	voice := newCDNFile("voice", []byte(voiceContent)).publish(h)
	h.WhatsApp.Emit(workPhone, message(direct(mariaJID, voiceID, "Maria", morning), voice.voiceNote()))
	return session
}

func transcribe(t *testing.T, session *mcp.ClientSession, id string, extra map[string]any) *mcp.CallToolResult {
	t.Helper()
	args := withWork(map[string]any{"chat": mariaJID.String(), "message_id": id})
	for key, value := range extra {
		args[key] = value
	}
	return callTool(t, session, "transcribe_media", args)
}

type transcribedMedia struct {
	Account    string `json:"account"`
	MessageID  string `json:"message_id"`
	Kind       string `json:"kind"`
	NoSpeech   bool   `json:"no_speech"`
	NextCursor string `json:"next_cursor"`
	ThirdParty struct {
		Transcript string `json:"transcript"`
	} `json:"third_party"`
}

func transcribed(t *testing.T, result *mcp.CallToolResult) transcribedMedia {
	t.Helper()
	if result.IsError {
		t.Fatalf("transcribe_media failed: %s", errorText(result))
	}
	var out transcribedMedia
	decode(t, result.StructuredContent, &out)
	return out
}

func wantTranscribeError(t *testing.T, result *mcp.CallToolResult, want string) {
	t.Helper()
	if got := errorText(result); !result.IsError || got != want {
		t.Fatalf("error %v %q, want %q", result.IsError, got, want)
	}
}

func awaitTranscriptionRequests(t *testing.T, service *apptest.TranscriptionService, count int) {
	t.Helper()
	deadline := time.Now().Add(generousWait)
	for len(service.Requests()) < count {
		if time.Now().After(deadline) {
			t.Fatalf("the service got %d requests, want %d", len(service.Requests()), count)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestTheTranscriptionToolAppearsOnlyWithAServiceAndIsAReadTool(t *testing.T) {
	service := apptest.NewTranscriptionService(t)
	h := apptest.Start(t, apptest.WithTranscription(service, "", ""))
	h.AddAccount(t, "work", workPhone, "Alex")

	tools := listTools(t, h.Connect(t, h.StaticToken(t, "reader", []string{"work"}, true)))

	want := append(slices.Clone(readTools), "transcribe_media")
	slices.Sort(want)
	if names := toolNames(tools); !slices.Equal(names, want) {
		t.Fatalf("a read-only access sees %v, want %v", names, want)
	}
	if tool := tools["transcribe_media"]; tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
		t.Error("transcribe_media has no readOnlyHint")
	}
}

func TestAVoiceNoteIsTranscribedByTheService(t *testing.T) {
	service := apptest.NewTranscriptionService(t, apptest.Transcript(" "+spokenText+"\n"))
	h := apptest.Start(t, apptest.WithTranscription(service, "service-key", "whisper-1"))
	session := voiceFromMaria(t, h)

	got := transcribed(t, transcribe(t, session, voiceID, nil))

	if got.ThirdParty.Transcript != spokenText || got.Account != "work" || got.MessageID != voiceID || got.Kind != "audio" || got.NoSpeech || got.NextCursor != "" {
		t.Fatalf("result %+v", got)
	}
	requests := service.Requests()
	if len(requests) != 1 {
		t.Fatalf("the service got %d requests, want 1", len(requests))
	}
	sent := requests[0]
	if sent.File != voiceContent || sent.FileName != "audio-"+voiceID+".ogg" || sent.FileContentType != "audio/ogg; codecs=opus" {
		t.Errorf("the file was sent as %q, %q, %q", sent.File, sent.FileName, sent.FileContentType)
	}
	if sent.Authorization != "Bearer service-key" || !slices.Equal(sent.Fields["model"], []string{"whisper-1"}) || !slices.Equal(sent.Fields["response_format"], []string{"json"}) {
		t.Errorf("the request has authorization %q and fields %v", sent.Authorization, sent.Fields)
	}
	if sent.ContentLength <= int64(len(voiceContent)) {
		t.Errorf("the request has the content length %d", sent.ContentLength)
	}
	if strings.Contains(h.AuditRaw(), spokenText) {
		t.Error("the audit log has the transcript")
	}
}

func TestAServiceWithoutKeyAndModelGetsNeither(t *testing.T) {
	service := apptest.NewTranscriptionService(t, apptest.Transcript(spokenText))
	h := apptest.Start(t, apptest.WithTranscription(service, "", ""))
	session := voiceFromMaria(t, h)

	transcribed(t, transcribe(t, session, voiceID, nil))

	sent := service.Requests()[0]
	if _, hasModel := sent.Fields["model"]; hasModel || sent.Authorization != "" {
		t.Fatalf("the request has authorization %q and fields %v", sent.Authorization, sent.Fields)
	}
}

func TestATranscriptIsKeptWithTheMessageAcrossARestart(t *testing.T) {
	service := apptest.NewTranscriptionService(t, apptest.Transcript(spokenText))
	h := apptest.Start(t, apptest.WithTranscription(service, "", ""))
	session := voiceFromMaria(t, h)
	transcribed(t, transcribe(t, session, voiceID, nil))

	again := transcribed(t, transcribe(t, session, voiceID, nil))
	h.Restart(t)
	restarted := transcribed(t, transcribe(t, h.Connect(t, h.StaticToken(t, "other", []string{"work"}, true)), voiceID, nil))

	if again.ThirdParty.Transcript != spokenText || restarted.ThirdParty.Transcript != spokenText {
		t.Fatalf("second call %+v, after the restart %+v", again, restarted)
	}
	if count := len(service.Requests()); count != 1 {
		t.Fatalf("the service got %d requests, want 1", count)
	}
}

func TestAnAudioWithoutSpeechSaysSoAndIsNotSentAgain(t *testing.T) {
	service := apptest.NewTranscriptionService(t, apptest.Transcript(""))
	h := apptest.Start(t, apptest.WithTranscription(service, "", ""))
	session := voiceFromMaria(t, h)

	for range 2 {
		if got := transcribed(t, transcribe(t, session, voiceID, nil)); !got.NoSpeech || got.ThirdParty.Transcript != "" {
			t.Fatalf("result %+v", got)
		}
	}

	if count := len(service.Requests()); count != 1 {
		t.Fatalf("the service got %d requests, want 1", count)
	}
}

func TestALongTranscriptionContinuesAfterTheCallAndTheNextCallGetsTheText(t *testing.T) {
	release := make(chan struct{})
	service := apptest.NewTranscriptionService(t, apptest.HeldTranscript(release, spokenText))
	h := apptest.Start(t, apptest.WithTranscription(service, "", ""), apptest.WithTranscriptionWait(shortWait))
	session := voiceFromMaria(t, h)
	awaitMediaFiles(t, h, 1)

	wantTranscribeError(t, transcribe(t, session, voiceID, nil), stillRunning)
	wantTranscribeError(t, transcribe(t, session, voiceID, nil), stillRunning)
	close(release)

	if got := awaitSettledTranscription(t, session); transcribed(t, got).ThirdParty.Transcript != spokenText {
		t.Fatalf("result %s", structured(t, got))
	}
	if count := len(service.Requests()); count != 1 {
		t.Fatalf("the service got %d requests, want 1", count)
	}
}

func awaitSettledTranscription(t *testing.T, session *mcp.ClientSession) *mcp.CallToolResult {
	t.Helper()
	deadline := time.Now().Add(generousWait)
	for {
		result := transcribe(t, session, voiceID, nil)
		if !result.IsError || errorText(result) != stillRunning {
			return result
		}
		if time.Now().After(deadline) {
			t.Fatal("the transcription never ended")
		}
	}
}

func TestAFailureThatNoCallSawIsToldToTheNextCallAndThenTriedAgain(t *testing.T) {
	release := make(chan struct{})
	failure := apptest.Reply(http.StatusServiceUnavailable)
	failure.Hold = release
	service := apptest.NewTranscriptionService(t, failure, apptest.Transcript(spokenText))
	h := apptest.Start(t, apptest.WithTranscription(service, "", ""), apptest.WithTranscriptionWait(shortWait))
	session := voiceFromMaria(t, h)
	awaitMediaFiles(t, h, 1)
	wantTranscribeError(t, transcribe(t, session, voiceID, nil), stillRunning)
	awaitTranscriptionRequests(t, service, 1)
	close(release)

	wantTranscribeError(t, awaitSettledTranscription(t, session), notTranscribed+"the transcription service answered 503 Service Unavailable")

	if got := transcribed(t, awaitSettledTranscription(t, session)); got.ThirdParty.Transcript != spokenText {
		t.Fatalf("result %+v", got)
	}
}

func TestAFailureOfTheServiceIsExplainedWithoutItsBodyAndTheNextCallTriesAgain(t *testing.T) {
	cases := map[string]struct {
		answer apptest.Answer
		want   string
	}{
		"refused key": {apptest.ReplyWithBody(http.StatusUnauthorized, `{"error":{"message":"bad key service-key"}}`), "the transcription service answered 401 Unauthorized"},
		"too large":   {apptest.Reply(http.StatusRequestEntityTooLarge), "the transcription service answered 413 Request Entity Too Large"},
		"redirect":    {apptest.Redirect(http.StatusTemporaryRedirect, "https://other.example.test/"), "the transcription service answered 307 Temporary Redirect"},
		"hang up":     {apptest.HangUp(), "the transcription service did not answer"},
		"no JSON":     {apptest.ReplyWithBody(http.StatusOK, "<html>"), "the transcription service answered without a JSON text"},
		"no text":     {apptest.ReplyWithBody(http.StatusOK, `{"error":"queue"}`), "the transcription service answered without a JSON text"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			service := apptest.NewTranscriptionService(t, tc.answer, apptest.Transcript(spokenText))
			h := apptest.Start(t, apptest.WithTranscription(service, "service-key", ""))
			session := voiceFromMaria(t, h)

			wantTranscribeError(t, transcribe(t, session, voiceID, nil), notTranscribed+tc.want)

			if got := transcribed(t, transcribe(t, session, voiceID, nil)); got.ThirdParty.Transcript != spokenText {
				t.Fatalf("result %+v", got)
			}
		})
	}
}

func TestOnlyAFileWithSoundGoesToTheService(t *testing.T) {
	service := apptest.NewTranscriptionService(t, apptest.Transcript(spokenText))
	h := apptest.Start(t, apptest.WithTranscription(service, "", ""))
	session := workSession(t, h)
	photo := newCDNFile("photo", photoBytes).publish(h)
	song := newCDNFile("song", []byte("ID3 song")).publish(h)
	h.WhatsApp.Emit(workPhone, message(direct(mariaJID, "3EB0P1", "Maria", morning), photo.image("nota")))
	h.WhatsApp.Emit(workPhone, message(direct(mariaJID, "3EB0T1", "Maria", morning), text("oi")))
	h.WhatsApp.Emit(workPhone, message(direct(mariaJID, "3EB0D1", "Maria", morning), song.document("reunião.mp3", "audio/mpeg")))

	wantTranscribeError(t, transcribe(t, session, "3EB0P1", nil), `the message "3EB0P1" has the kind image and has no sound; call download_media to get its file`)
	wantTranscribeError(t, transcribe(t, session, "3EB0T1", nil), `the message "3EB0T1" is a text message and has no file`)
	if got := transcribed(t, transcribe(t, session, "3EB0D1", nil)); got.Kind != "document" || got.ThirdParty.Transcript != spokenText {
		t.Fatalf("result %+v", got)
	}

	if requests := service.Requests(); len(requests) != 1 || requests[0].FileName != "reunião.mp3" {
		t.Fatalf("requests %+v", requests)
	}
}

func TestALongTranscriptComesInPagesThatMakeTheWholeText(t *testing.T) {
	cases := map[string]string{
		"words":     strings.TrimSpace(strings.Repeat("reunião de terça ", 2500)),
		"no spaces": strings.Repeat("語", 9000),
	}
	for name, whole := range cases {
		t.Run(name, func(t *testing.T) {
			service := apptest.NewTranscriptionService(t, apptest.Transcript(whole))
			h := apptest.Start(t, apptest.WithTranscription(service, "", ""))
			session := voiceFromMaria(t, h)

			page := transcribed(t, transcribe(t, session, voiceID, nil))
			joined, pages := page.ThirdParty.Transcript, 1
			for page.NextCursor != "" {
				page = transcribed(t, transcribe(t, session, voiceID, map[string]any{"cursor": page.NextCursor}))
				joined += page.ThirdParty.Transcript
				pages++
			}

			if joined != whole || pages < 3 {
				t.Fatalf("%d pages with %d bytes, want the %d bytes of the text", pages, len(joined), len(whole))
			}
			for _, cursor := range []string{"abc", "-1", "0", "999999"} {
				if result := transcribe(t, session, voiceID, map[string]any{"cursor": cursor}); !result.IsError || !strings.Contains(errorText(result), "cursor is not a next_cursor of transcribe_media") {
					t.Errorf("cursor %q: %v %q", cursor, result.IsError, errorText(result))
				}
			}
		})
	}
}

func TestAWaitingTranscriptionDoesNotHoldTheShutdownAndRunsAgainLater(t *testing.T) {
	release := make(chan struct{})
	service := apptest.NewTranscriptionService(t, apptest.HeldTranscript(release, "lost"), apptest.Transcript(spokenText))
	t.Cleanup(func() { close(release) })
	h := apptest.Start(t, apptest.WithTranscription(service, "", ""))
	session := voiceFromMaria(t, h)
	waiting := make(chan struct{})
	go func() {
		defer close(waiting)
		session.CallTool(context.Background(), &mcp.CallToolParams{Name: "transcribe_media", Arguments: withWork(map[string]any{"chat": mariaJID.String(), "message_id": voiceID})})
	}()
	awaitTranscriptionRequests(t, service, 1)

	started := time.Now()
	h.Stop(t)
	if took := time.Since(started); took > generousWait {
		t.Fatalf("the shutdown took %s", took)
	}
	<-waiting
	h.Resume(t)

	if got := transcribed(t, transcribe(t, h.Connect(t, h.StaticToken(t, "other", []string{"work"}, true)), voiceID, nil)); got.ThirdParty.Transcript != spokenText {
		t.Fatalf("result %+v", got)
	}
}

func TestTheServiceGetsAtMostTwoFilesAtTheSameTime(t *testing.T) {
	release := make(chan struct{})
	service := apptest.NewTranscriptionService(t, apptest.HeldTranscript(release, "1"), apptest.HeldTranscript(release, "2"), apptest.HeldTranscript(release, "3"))
	h := apptest.Start(t, apptest.WithTranscription(service, "", ""), apptest.WithTranscriptionWait(shortWait))
	session := workSession(t, h)
	voice := newCDNFile("voice", []byte(voiceContent)).publish(h)
	ids := []string{"3EB0V1", "3EB0V2", "3EB0V3"}
	for _, id := range ids {
		h.WhatsApp.Emit(workPhone, message(direct(mariaJID, id, "Maria", morning), voice.voiceNote()))
	}
	awaitMediaFiles(t, h, len(ids))

	for _, id := range ids {
		wantTranscribeError(t, transcribe(t, session, id, nil), stillRunning)
	}
	awaitTranscriptionRequests(t, service, 2)
	time.Sleep(shortWait)
	if count := len(service.Requests()); count != 2 {
		t.Fatalf("the service got %d requests at the same time, want 2", count)
	}

	close(release)
	awaitTranscriptionRequests(t, service, 3)
}

func TestAPlainHTTPServiceOnAPublicAddressGetsNothing(t *testing.T) {
	h := apptest.Start(t, apptest.WithConfig(func(cfg *config.Config) {
		cfg.TranscriptionURL = "http://203.0.113.9/v1/audio/transcriptions"
	}))
	session := voiceFromMaria(t, h)

	wantTranscribeError(t, transcribe(t, session, voiceID, nil), notTranscribed+"the transcription service has a public address, so its URL must use https")
}
