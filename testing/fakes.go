package testkit

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/rapide-go/rapide/mail"
)

// Clock provides controllable time for tests (Rapide Carbon::setTestNow / travel()).
type Clock struct {
	mu     sync.RWMutex
	frozen *time.Time
	offset time.Duration
}

func NewClock() *Clock { return &Clock{} }

func (c *Clock) Now() time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.frozen != nil {
		return c.frozen.Add(c.offset)
	}
	return time.Now().Add(c.offset)
}

func (c *Clock) Freeze(at time.Time) {
	c.mu.Lock()
	c.frozen = &at
	c.offset = 0
	c.mu.Unlock()
}

func (c *Clock) Travel(d time.Duration) {
	c.mu.Lock()
	c.offset += d
	c.mu.Unlock()
}

func (c *Clock) Reset() {
	c.mu.Lock()
	c.frozen = nil
	c.offset = 0
	c.mu.Unlock()
}

// FakeMailer implements mail.Mailer and captures all sent messages in memory.
type FakeMailer struct {
	mu   sync.RWMutex
	Sent []mail.Message
}

var _ mail.Mailer = (*FakeMailer)(nil)

func (f *FakeMailer) Send(_ context.Context, msg mail.Message) error {
	f.mu.Lock()
	f.Sent = append(f.Sent, msg)
	f.mu.Unlock()
	return nil
}

func (f *FakeMailer) AssertSentCount(t testing.TB, want int) {
	t.Helper()
	f.mu.RLock()
	got := len(f.Sent)
	f.mu.RUnlock()
	if got != want {
		t.Fatalf("FakeMailer: expected %d sent email(s), got %d", want, got)
	}
}

func (f *FakeMailer) AssertNothingSent(t testing.TB) {
	t.Helper()
	f.AssertSentCount(t, 0)
}

// NewFakeMailer creates an isolated in-memory *FakeMailer for parallel tests.
func NewFakeMailer() *FakeMailer {
	return &FakeMailer{}
}
