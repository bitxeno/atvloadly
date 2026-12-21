package notify

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bitxeno/atvloadly/internal/app"
	"github.com/wneessen/go-mail"
)

const (
	defaultSMTPPort = 587
	emailTimeout    = 30 * time.Second
)

// sendEmail delivers a notification through the configured SMTP server.
func sendEmail(title, message string, settings app.SettingsConfiguration) error {
	cfg := settings.Notification.Email
	host := strings.TrimSpace(cfg.SMTPHost)
	from := strings.TrimSpace(cfg.From)
	to := strings.TrimSpace(cfg.To)
	port := cfg.SMTPPort
	if port == 0 {
		port = defaultSMTPPort
	}

	if host == "" || from == "" || to == "" {
		return errors.New("email notification requires SMTP host, from and to")
	}
	if port < 1 || port > 65535 {
		return fmt.Errorf("invalid SMTP port: %d", port)
	}
	if (cfg.Username == "") != (cfg.Password == "") {
		return errors.New("email notification requires both username and password, or neither")
	}

	subject := strings.NewReplacer("\r", " ", "\n", " ").Replace(title)
	msg := mail.NewMsg()
	if err := msg.From(from); err != nil {
		return fmt.Errorf("invalid email sender %q: %w", from, err)
	}
	if err := msg.ToFromString(to); err != nil {
		return fmt.Errorf("invalid email recipient %q: %w", to, err)
	}
	msg.Subject(subject)
	msg.SetBodyString(mail.TypeTextPlain, message)

	opts := []mail.Option{
		mail.WithPort(port),
		mail.WithTimeout(emailTimeout),
	}
	if port == 465 {
		opts = append(opts, mail.WithSSL())
	} else if cfg.Username == "" {
		// Local relays without credentials may not offer TLS.
		opts = append(opts, mail.WithTLSPolicy(mail.TLSOpportunistic))
	} else {
		opts = append(opts, mail.WithTLSPolicy(mail.TLSMandatory))
	}
	if cfg.Username != "" {
		opts = append(opts,
			mail.WithSMTPAuth(mail.SMTPAuthAutoDiscover),
			mail.WithUsername(cfg.Username),
			mail.WithPassword(cfg.Password),
		)
	}

	client, err := mail.NewClient(host, opts...)
	if err != nil {
		return fmt.Errorf("init SMTP client: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), emailTimeout)
	defer cancel()
	if err := client.DialAndSendWithContext(ctx, msg); err != nil {
		return fmt.Errorf("send email via %s:%d: %w", host, port, err)
	}
	return nil
}
