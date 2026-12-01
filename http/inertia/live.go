package inertia

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	igo "github.com/rapide-go/inertia-go"
	"github.com/rapide-go/rapide"
	broadcast "github.com/rapide-go/rapide/broadcasting"
)

const (
	liveChannelPrefix  = "inertia.live:"
	maxLiveChannels    = 16
	maxChannelNameLen  = 64
	liveKeepaliveEvery = 25 * time.Second
)

// MaxLiveConnections caps simultaneous `/_inertia/live` SSE streams.
var MaxLiveConnections int64 = 256

var activeLiveConns atomic.Int64

// LiveAuthorizer decides whether the current HTTP request may subscribe to channel.
type LiveAuthorizer func(r *http.Request, channel string) bool

// LiveRegistry holds channel authorizers for Live Inertia SSE streams.
type LiveRegistry struct {
	mu      sync.RWMutex
	authFns map[string]LiveAuthorizer
}

// NewLiveRegistry creates an isolated LiveRegistry.
func NewLiveRegistry() *LiveRegistry {
	return &LiveRegistry{authFns: make(map[string]LiveAuthorizer)}
}

// Authorize registers a channel authorization callback.
// Any channel prefixed with "private." or "presence." is denied by default unless authorized.
func (lr *LiveRegistry) Authorize(pattern string, fn LiveAuthorizer) {
	if pattern == "" || fn == nil {
		return
	}
	lr.mu.Lock()
	lr.authFns[pattern] = fn
	lr.mu.Unlock()
}

func (lr *LiveRegistry) isAuthorized(r *http.Request, ch string) bool {
	if lr != nil {
		lr.mu.RLock()
		if fn, ok := lr.authFns[ch]; ok {
			lr.mu.RUnlock()
			return fn(r, ch)
		}
		for pat, fn := range lr.authFns {
			if prefix, ok := strings.CutSuffix(pat, "*"); ok && strings.HasPrefix(ch, prefix) {
				lr.mu.RUnlock()
				return fn(r, ch)
			}
		}
		lr.mu.RUnlock()
	}
	if strings.HasPrefix(ch, "private.") || strings.HasPrefix(ch, "presence.") {
		return false
	}
	return true
}

type livePing struct {
	Channel string `json:"channel"`
	Event   string `json:"event"`
}

// Live wraps a value as an Inertia v3 Live prop.
func Live[T any](value T, channel string, eventNames ...string) *igo.Prop {
	return igo.Live(value, igo.NewLiveListener(igo.PublicChannel(channel), eventNames...))
}

// NotifyLive broadcasts a lightweight SSE invalidation ping to all connected browsers on hub.
func NotifyLive(hub *broadcast.Hub, channel, event string) error {
	if hub == nil || !isSafeChannelName(channel) || event == "" || strings.ContainsAny(event, "\r\n") {
		return nil
	}
	return hub.PublishJSON(liveChannelPrefix+channel, "live", livePing{
		Channel: channel,
		Event:   event,
	})
}

// MountLive mounts the multiplexed SSE endpoint (default `/_inertia/live`) on r.
func MountLive(r *rapide.Router, hub *broadcast.Hub, authReg *LiveRegistry, path ...string) {
	p := "/_inertia/live"
	if len(path) > 0 && path[0] != "" {
		p = path[0]
	}
	r.Get(p, LiveHandler(hub, authReg)).Name("inertia.live")
}

// LiveHandler returns a hardened multiplexed SSE handler subscribing to `?channels=...` on hub.
func LiveHandler(hub *broadcast.Hub, authReg *LiveRegistry) rapide.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		channels := parseLiveChannels(r.URL.Query().Get("channels"))
		if len(channels) == 0 {
			return rapide.Abort(http.StatusBadRequest, "at least one valid channel is required")
		}
		for _, chName := range channels {
			if !authReg.isAuthorized(r, chName) {
				return rapide.Abort(http.StatusForbidden, "unauthorized live channel")
			}
		}

		if MaxLiveConnections > 0 && activeLiveConns.Add(1) > MaxLiveConnections {
			activeLiveConns.Add(-1)
			return rapide.Abort(http.StatusServiceUnavailable, "too many active live connections")
		}
		defer activeLiveConns.Add(-1)

		flusher, ok := w.(http.Flusher)
		if !ok {
			return rapide.Abort(http.StatusInternalServerError, "streaming unsupported")
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache, no-store")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		flusher.Flush()

		merged := make(chan broadcast.Message, 32)
		var (
			wg     sync.WaitGroup
			unsubs = make([]func(), 0, len(channels))
		)

		ctx := r.Context()
		for _, chName := range channels {
			sub, unsub := hub.Subscribe(liveChannelPrefix + chName)
			unsubs = append(unsubs, unsub)
			wg.Add(1)
			go func(src <-chan broadcast.Message) {
				defer wg.Done()
				for {
					select {
					case <-ctx.Done():
						return
					case msg, ok := <-src:
						if !ok {
							return
						}
						select {
						case merged <- msg:
						case <-ctx.Done():
							return
						default:
						}
					}
				}
			}(sub)
		}

		defer func() {
			for _, u := range unsubs {
				u()
			}
			wg.Wait()
		}()

		ticker := time.NewTicker(liveKeepaliveEvery)
		defer ticker.Stop()

		sendSSE := func(event, data string) {
			if event != "" {
				fmt.Fprintf(w, "event: %s\n", event)
			}
			fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
		}

		for {
			select {
			case <-ctx.Done():
				return nil
			case <-ticker.C:
				sendSSE("ping", "{}")
			case msg := <-merged:
				sendSSE(msg.Event, string(msg.Data))
			}
		}
	}
}

func parseLiveChannels(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	for part := range strings.SplitSeq(raw, ",") {
		ch := strings.TrimSpace(part)
		if !isSafeChannelName(ch) || seen[ch] {
			continue
		}
		seen[ch] = true
		out = append(out, ch)
		if len(out) >= maxLiveChannels {
			break
		}
	}
	return out
}

func isSafeChannelName(ch string) bool {
	if len(ch) == 0 || len(ch) > maxChannelNameLen {
		return false
	}
	for i := 0; i < len(ch); i++ {
		b := ch[i]
		ok := (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') ||
			b == '.' || b == '_' || b == '-' || b == ':'
		if !ok {
			return false
		}
	}
	return true
}

var _ = json.Marshal
