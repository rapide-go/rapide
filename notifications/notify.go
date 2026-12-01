package notify

import (
	"context"
	"errors"
	"net/http"

	broadcast "github.com/rapide-go/rapide/broadcasting"
	httpclient "github.com/rapide-go/rapide/http/client"
	"github.com/rapide-go/rapide/mail"
)

// Notifiable is implemented by recipients to route notifications.
type Notifiable interface {
	NotificationEmail() string
	NotificationChannel() string
}

// Notification declares which channels ("mail", "broadcast", "database", "webhook") a notification uses.
type Notification interface {
	Via() []string
}

// MailNotification is implemented by notifications deliverable over email.
type MailNotification interface {
	ToMail(recipient Notifiable) mail.Message
}

// BroadcastNotification is implemented by notifications deliverable over real-time SSE.
type BroadcastNotification interface {
	ToBroadcast(recipient Notifiable) (event string, payload map[string]any)
}

// Dispatcher delivers notifications across configured mail, broadcast, database, and webhook channels.
type Dispatcher struct {
	Mailer mail.Mailer
	Hub    *broadcast.Hub
	Store  *Store
	Client *httpclient.Client
}

// NewDispatcher creates a Dispatcher with the provided channel backends (any may be nil if unused).
func NewDispatcher(mailer mail.Mailer, hub *broadcast.Hub, store *Store) *Dispatcher {
	return &Dispatcher{
		Mailer: mailer,
		Hub:    hub,
		Store:  store,
		Client: httpclient.New(),
	}
}

// Send delivers notification n to recipient synchronously across all channels returned by n.Via().
func (d *Dispatcher) Send(ctx context.Context, recipient Notifiable, n Notification) error {
	var errs []error
	for _, ch := range n.Via() {
		switch ch {
		case "mail":
			if d.Mailer == nil {
				continue
			}
			if mn, ok := n.(MailNotification); ok {
				msg := mn.ToMail(recipient)
				if len(msg.To) == 0 && recipient.NotificationEmail() != "" {
					msg.To = []string{recipient.NotificationEmail()}
				}
				if err := d.Mailer.Send(ctx, msg); err != nil {
					errs = append(errs, err)
				}
			}
		case "broadcast":
			if d.Hub == nil {
				continue
			}
			if bn, ok := n.(BroadcastNotification); ok {
				if channel := recipient.NotificationChannel(); channel != "" {
					event, payload := bn.ToBroadcast(recipient)
					if err := d.Hub.PublishJSON(channel, event, payload); err != nil {
						errs = append(errs, err)
					}
				}
			}
		case "database":
			if d.Store == nil {
				continue
			}
			if dn, ok := n.(DatabaseNotification); ok {
				id, typ, data := dn.ToDatabase(recipient)
				if err := d.Store.Record(ctx, id, typ, data); err != nil {
					errs = append(errs, err)
				}
			}
		case "webhook":
			if wn, ok := n.(WebhookNotification); ok {
				url, payload := wn.ToWebhook(recipient)
				if url != "" {
					c := d.Client
					if c == nil {
						c = httpclient.New()
					}
					resp, err := c.Do(ctx, http.MethodPost, url, payload)
					if err != nil {
						errs = append(errs, err)
					} else {
						_ = resp.Body.Close()
					}
				}
			}
		}
	}
	return errors.Join(errs...)
}
