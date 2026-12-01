package mail

import (
	"context"
	"log/slog"
	"strings"
)

// Mailer is the contract implemented by mail drivers (SMTP, LogDriver, Resend, Memory, etc.).
type Mailer interface {
	Send(ctx context.Context, msg Message) error
}

// SendMailable builds a typed Mailable and delivers it via mailer.
func SendMailable(ctx context.Context, mailer Mailer, m Mailable) error {
	msg, err := m.Build()
	if err != nil {
		return err
	}
	return mailer.Send(ctx, msg)
}

// LogDriver logs outbound emails instead of sending them (ideal for local dev).
type LogDriver struct {
	Logger *slog.Logger
}

func (d LogDriver) Send(ctx context.Context, msg Message) error {
	l := d.Logger
	if l == nil {
		l = slog.Default()
	}
	l.InfoContext(ctx, "mail.log",
		"from", msg.From,
		"to", strings.Join(msg.To, ","),
		"subject", msg.Subject,
		"attachments", len(msg.Attachments),
	)
	return nil
}
