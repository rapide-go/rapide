package broadcast

import (
	"fmt"
	"net/http"
)

// SSEHandler returns a standard http.HandlerFunc that streams Server-Sent Events
// for channel from hub.
func SSEHandler(hub *Hub, channel string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		flusher.Flush()

		ch, unsub := hub.Subscribe(channel)
		defer unsub()

		ctx := r.Context()
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-ch:
				if !ok {
					return
				}
				if msg.Event != "" {
					fmt.Fprintf(w, "event: %s\n", msg.Event)
				}
				fmt.Fprintf(w, "data: %s\n\n", msg.Data)
				flusher.Flush()
			}
		}
	}
}
