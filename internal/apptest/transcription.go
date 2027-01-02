package apptest

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/ribeirogab/zapgate/internal/config"
)

const TranscriptionPath = "/v1/audio/transcriptions"

type TranscriptionRequest struct {
	Authorization   string
	Fields          map[string][]string
	FileName        string
	FileContentType string
	File            string
	ContentLength   int64
}

type TranscriptionService struct {
	URL string

	mu       sync.Mutex
	answers  []Answer
	requests []TranscriptionRequest
}

func NewTranscriptionService(t testing.TB, answers ...Answer) *TranscriptionService {
	t.Helper()
	service := &TranscriptionService{answers: answers}
	server := httptest.NewServer(http.HandlerFunc(service.serve))
	t.Cleanup(server.Close)
	service.URL = server.URL + TranscriptionPath
	return service
}

func Transcript(text string) Answer {
	body, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		panic(err)
	}
	return ReplyWithBody(http.StatusOK, string(body))
}

func HeldTranscript(release <-chan struct{}, text string) Answer {
	answer := Transcript(text)
	answer.Hold = release
	return answer
}

func WithTranscription(service *TranscriptionService, key, model string) Option {
	return WithConfig(func(cfg *config.Config) {
		cfg.TranscriptionURL = service.URL
		cfg.TranscriptionKey = key
		cfg.TranscriptionModel = model
	})
}

func (s *TranscriptionService) Requests() []TranscriptionRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}

func (s *TranscriptionService) serve(w http.ResponseWriter, r *http.Request) {
	answer, ok := s.record(r)
	if !ok {
		http.Error(w, "the test planned no answer for this request", http.StatusTeapot)
		return
	}
	if answer.Hold != nil {
		select {
		case <-answer.Hold:
		case <-r.Context().Done():
			return
		}
	}
	if answer.HangUp {
		panic(http.ErrAbortHandler)
	}
	for name, values := range answer.Header {
		w.Header()[name] = values
	}
	w.WriteHeader(answer.Status)
	io.WriteString(w, answer.Body)
}

func (s *TranscriptionService) record(r *http.Request) (Answer, bool) {
	request := TranscriptionRequest{Authorization: r.Header.Get("Authorization"), ContentLength: r.ContentLength}
	if file, header, err := r.FormFile("file"); err == nil {
		defer file.Close()
		content, _ := io.ReadAll(file)
		request.File = string(content)
		request.FileName = header.Filename
		request.FileContentType = header.Header.Get("Content-Type")
		request.Fields = r.MultipartForm.Value
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, request)
	if len(s.answers) == 0 {
		return Answer{}, false
	}
	answer := s.answers[0]
	s.answers = s.answers[1:]
	return answer, true
}
