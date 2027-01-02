package transcription

import (
	"strings"
	"testing"
)

func TestTheLoggedAnswerIsShortAndHidesTheKey(t *testing.T) {
	s := newService(Config{URL: "https://speech.example.test/", Key: "service-key"})

	got := s.loggable([]byte("bad key service-key " + strings.Repeat("x", 2*maxLoggedErrBytes)))

	if !strings.HasPrefix(got, "bad key [key] ") || len(got) != maxLoggedErrBytes {
		t.Fatalf("%d bytes: %q", len(got), got)
	}
}
