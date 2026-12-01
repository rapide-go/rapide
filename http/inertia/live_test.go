package inertia

import (
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rapide-go/rapide"
	broadcast "github.com/rapide-go/rapide/broadcasting"
)

func TestNotifyLiveBroadcastsInvalidation(t *testing.T) {
	t.Parallel()

	hub := broadcast.NewHub()
	ch, unsub := hub.Subscribe(liveChannelPrefix + "dashboard")
	defer unsub()

	if err := NotifyLive(hub, "dashboard", "post.created"); err != nil {
		t.Fatal(err)
	}

	select {
	case msg := <-ch:
		if msg.Event != "live" {
			t.Fatalf("expected event 'live', got %q", msg.Event)
		}
		var ping livePing
		if err := json.Unmarshal(msg.Data, &ping); err != nil {
			t.Fatalf("unmarshal ping: %v", err)
		}
		if ping.Channel != "dashboard" || ping.Event != "post.created" {
			t.Fatalf("unexpected ping: %+v", ping)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for live invalidation broadcast")
	}
}

func TestParseLiveChannelsCapsAndDeduplicates(t *testing.T) {
	t.Parallel()

	got := parseLiveChannels("blog, dashboard, blog, bad\r\nch, ../evil, stats")
	if len(got) != 3 || got[0] != "blog" || got[1] != "dashboard" || got[2] != "stats" {
		t.Fatalf("unexpected parsed channels: %#v", got)
	}
	if isSafeChannelName(strings.Repeat("a", maxChannelNameLen+1)) {
		t.Fatal("expected over-length channel name to be rejected")
	}
}

func TestLiveChannelAuthorizationFailClosed(t *testing.T) {
	t.Parallel()

	reg := NewLiveRegistry()
	handler := LiveHandler(broadcast.NewHub(), reg)

	// Private channel without authorizer -> 403 Forbidden
	err := handler(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/_inertia/live?channels=private.secret", nil))
	var httpErr *rapide.HTTPError
	if !errors.As(err, &httpErr) || httpErr.Status != http.StatusForbidden {
		t.Fatalf("expected 403 for unauthorized private channel, got %v", err)
	}

	// Register wildcard authorizer that checks header
	reg.Authorize("private.team.*", func(r *http.Request, _ string) bool {
		return r.Header.Get("X-Allow") == "1"
	})

	err = handler(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/_inertia/live?channels=private.team.42", nil))
	if err == nil {
		t.Fatal("expected 403 when authorizer returns false")
	}

	// Verify connection saturation returns 503
	prevMax := MaxLiveConnections
	MaxLiveConnections = 1
	activeLiveConns.Store(1)
	defer func() {
		activeLiveConns.Store(0)
		MaxLiveConnections = prevMax
	}()

	reqAllowed := httptest.NewRequest(http.MethodGet, "/_inertia/live?channels=private.team.42", nil)
	reqAllowed.Header.Set("X-Allow", "1")
	err = handler(httptest.NewRecorder(), reqAllowed)
	if !errors.As(err, &httpErr) || httpErr.Status != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when saturated, got %v", err)
	}
}
