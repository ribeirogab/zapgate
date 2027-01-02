package transcription

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"time"

	"github.com/ribeirogab/zapgate/internal/netguard"
)

const (
	userAgent         = "zapgate"
	maxAnswerBytes    = 8 << 20
	maxLoggedErrBytes = 500
	dialTimeout       = 10 * time.Second
	tlsTimeout        = 10 * time.Second
	hiddenKey         = "[key]"
)

type Config struct {
	URL   string
	Key   string
	Model string
}

type audio struct {
	name        string
	contentType string
	size        int64
	content     io.Reader
}

type serviceError struct {
	message string
	detail  string
}

func (e *serviceError) Error() string { return e.message }

type service struct {
	cfg    Config
	client *http.Client
}

func newService(cfg Config) *service {
	dialer := &net.Dialer{Timeout: dialTimeout}
	if strings.HasPrefix(strings.ToLower(cfg.URL), "http://") {
		dialer.Control = netguard.LocalControl
	}
	return &service{cfg: cfg, client: &http.Client{
		Transport:     &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: tlsTimeout, ForceAttemptHTTP2: true, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (s *service) transcribe(ctx context.Context, file audio) (string, error) {
	req, err := s.request(ctx, file)
	if err != nil {
		return "", err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return "", unreachable(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswerBytes+1))
	if err != nil {
		return "", unreachable(err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", &serviceError{message: "the transcription service answered " + statusText(resp.StatusCode), detail: s.loggable(body)}
	}
	return textOf(body)
}

func (s *service) request(ctx context.Context, file audio) (*http.Request, error) {
	head, tail, contentType, err := s.form(file)
	if err != nil {
		return nil, err
	}
	body := io.MultiReader(bytes.NewReader(head), file.content, bytes.NewReader(tail))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.URL, body)
	if err != nil {
		return nil, err
	}
	req.ContentLength = int64(len(head)) + file.size + int64(len(tail))
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	if s.cfg.Key != "" {
		req.Header.Set("Authorization", "Bearer "+s.cfg.Key)
	}
	return req, nil
}

func (s *service) form(file audio) (head, tail []byte, contentType string, err error) {
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	err = form.WriteField("response_format", "json")
	if s.cfg.Model != "" {
		err = errors.Join(err, form.WriteField("model", s.cfg.Model))
	}
	_, partErr := form.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {multipart.FileContentDisposition("file", file.name)},
		"Content-Type":        {file.contentType},
	})
	split := buf.Len()
	err = errors.Join(err, partErr, form.Close())
	return buf.Bytes()[:split], buf.Bytes()[split:], form.FormDataContentType(), err
}

func (s *service) loggable(body []byte) string {
	text := string(body)
	if s.cfg.Key != "" {
		text = strings.ReplaceAll(text, s.cfg.Key, hiddenKey)
	}
	return text[:min(len(text), maxLoggedErrBytes)]
}

func textOf(body []byte) (string, error) {
	var answer struct {
		Text *string `json:"text"`
	}
	if len(body) > maxAnswerBytes || json.Unmarshal(body, &answer) != nil || answer.Text == nil {
		return "", &serviceError{message: "the transcription service answered without a JSON text"}
	}
	return strings.TrimSpace(*answer.Text), nil
}

func unreachable(err error) error {
	detail := err
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		detail = urlErr.Err
	}
	message := "the transcription service did not answer"
	if errors.Is(err, netguard.ErrBlocked) {
		message = "the transcription service has a public address, so its URL must use https"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		message = fmt.Sprintf("the transcription service did not finish within %s", serviceTimeout)
	}
	return &serviceError{message: message, detail: detail.Error()}
}

func statusText(code int) string {
	return strings.TrimSpace(fmt.Sprintf("%d %s", code, http.StatusText(code)))
}

func bareType(contentType string) string {
	mediaType, _, _ := mime.ParseMediaType(contentType)
	return mediaType
}
