package transcription

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/ribeirogab/zapgate/internal/clock"
	"github.com/ribeirogab/zapgate/internal/media"
	"github.com/ribeirogab/zapgate/internal/store"
)

const (
	MaxConcurrent  = 2
	serviceTimeout = 10 * time.Minute
	failureMemory  = 5 * time.Minute
)

var (
	ErrStillRunning = errors.New("the transcription is still running")
	errStopped      = errors.New("zapgate is stopping")
)

type Deps struct {
	Config Config
	Store  *store.Store
	Files  *media.Files
	Clock  clock.Clock
	Log    *slog.Logger
}

type Transcriber struct {
	deps    Deps
	service *service
	life    context.Context
	stop    context.CancelFunc
	slots   chan struct{}
	wg      sync.WaitGroup

	mu      sync.Mutex
	stopped bool
	jobs    map[store.MediaRef]*job
}

type job struct {
	done     chan struct{}
	text     string
	err      error
	failedAt time.Time
}

func New(deps Deps) *Transcriber {
	life, stop := context.WithCancel(context.Background())
	return &Transcriber{
		deps:    deps,
		service: newService(deps.Config),
		life:    life,
		stop:    stop,
		slots:   make(chan struct{}, MaxConcurrent),
		jobs:    map[store.MediaRef]*job{},
	}
}

func HasSound(file store.MediaFile) bool {
	if file.Kind == store.MessageAudio || file.Kind == store.MessageVideo {
		return true
	}
	mediaType := bareType(file.Media.Mime)
	return strings.HasPrefix(mediaType, "audio/") || strings.HasPrefix(mediaType, "video/")
}

func (t *Transcriber) Run(ctx context.Context) error {
	<-ctx.Done()
	t.Stop()
	t.wg.Wait()
	return nil
}

func (t *Transcriber) Stop() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stopped = true
	t.stop()
}

func (t *Transcriber) Ensure(ctx context.Context, file store.MediaFile) (string, error) {
	j := t.begin(file)
	select {
	case <-j.done:
	case <-ctx.Done():
		return "", ErrStillRunning
	}
	if j.err != nil {
		t.forget(file.MediaRef, j)
	}
	return j.text, j.err
}

func (t *Transcriber) begin(file store.MediaFile) *job {
	t.mu.Lock()
	defer t.mu.Unlock()
	if j, ok := t.jobs[file.MediaRef]; ok && !t.stale(j) {
		return j
	}
	j := &job{done: make(chan struct{})}
	if t.stopped {
		j.err = errStopped
		close(j.done)
		return j
	}
	t.jobs[file.MediaRef] = j
	t.wg.Go(func() { t.run(file, j) })
	return j
}

func (t *Transcriber) stale(j *job) bool {
	return !j.failedAt.IsZero() && t.deps.Clock.Now().Sub(j.failedAt) > failureMemory
}

func (t *Transcriber) forget(ref store.MediaRef, j *job) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.jobs[ref] == j {
		delete(t.jobs, ref)
	}
}

func (t *Transcriber) run(file store.MediaFile, j *job) {
	text, err := t.saved(file)
	t.mu.Lock()
	j.text, j.err = text, err
	if err == nil {
		delete(t.jobs, file.MediaRef)
	} else {
		j.failedAt = t.deps.Clock.Now()
	}
	t.mu.Unlock()
	close(j.done)
}

func (t *Transcriber) saved(file store.MediaFile) (string, error) {
	text, ok, err := t.deps.Store.Transcript(t.life, file.MediaRef)
	if ok || err != nil {
		return text, err
	}
	select {
	case t.slots <- struct{}{}:
		defer func() { <-t.slots }()
	case <-t.life.Done():
		return "", errStopped
	}
	text, err = t.transcribe(file)
	if t.life.Err() != nil {
		return "", errStopped
	}
	if err != nil {
		t.report(file, err)
		return "", err
	}
	return text, t.deps.Store.SetTranscript(t.life, file.MediaRef, text)
}

func (t *Transcriber) transcribe(file store.MediaFile) (string, error) {
	content, err := t.deps.Files.Open(file.Path)
	if err != nil {
		return "", err
	}
	defer content.Close()
	info, err := content.Stat()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(t.life, serviceTimeout)
	defer cancel()
	return t.service.transcribe(ctx, audio{
		name:        media.DownloadName(file),
		contentType: media.ContentType(file),
		size:        info.Size(),
		content:     content,
	})
}

func (t *Transcriber) report(file store.MediaFile, err error) {
	detail := ""
	var failure *serviceError
	if errors.As(err, &failure) {
		detail = failure.detail
	}
	t.deps.Log.Warn("cannot transcribe a media file", "account_id", file.AccountID, "error", err, "detail", detail)
}
