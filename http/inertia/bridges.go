package inertia

import (
	igo "github.com/rapide-go/inertia-go"
	broadcast "github.com/rapide-go/rapide/broadcasting"
)

// BroadcastTo publishes an event with optional live Inertia prop updates directly onto hub.
func BroadcastTo(hub *broadcast.Hub, channel, event string, payload map[string]any, liveProps map[string]any) error {
	if hub == nil {
		return nil
	}
	if len(liveProps) > 0 {
		payload = igo.BroadcastProps(payload, liveProps)
	}
	return hub.PublishJSON(channel, event, payload)
}
