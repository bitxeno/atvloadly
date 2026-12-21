// Package email implements a notify service that sends notifications over SMTP.
//
// It uses github.com/wneessen/go-mail instead of the mail service bundled with
// nikoksr/notify: the bundled service delegates to smtp.SendMail, which has no
// support for implicit TLS on port 465 and no timeout or context handling.
package email

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/wneessen/go-mail"
)

const (
	// DefaultPort is the default SMTP submission port used when Config.Port is 0.
	DefaultPort = 587

	emailTimeout = 30 * time.Second
)

// Config is the Service configuration.
type Config struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
}

// Service encapsulates the SMTP client configuration along with the recipients.
type Service struct {
	config      *Config
	port        int
	recipients  []string
	implicitTLS bool

	// tlsConfig lets tests trust a local certificate. Production leaves it nil
	// so the go-mail defaults (system roots, hostname verification) apply.
	tlsConfig *tls.Config
}

// New returns a new instance of an email notification service.
func New(cfg *Config) *Service {
	port := cfg.Port
	if port == 0 {
		port = DefaultPort
	}
	return &Service{
		config:      cfg,
		port:        port,
		recipients:  []string{},
		implicitTLS: port == 465,
	}
}

// AddReceivers adds recipient addresses. Each argument may contain a
// comma-separated list of addresses.
func (s *Service) AddReceivers(addresses ...string) {
	for _, address := range addresses {
		for _, part := range strings.Split(address, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				s.recipients = append(s.recipients, trimmed)
			}
		}
	}
}

// Send delivers the notification to all configured recipients.
func (s *Service) Send(ctx context.Context, subject, content string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(s.recipients) == 0 {
		return errors.New("email notification requires at least one recipient")
	}

	host := strings.TrimSpace(s.config.Host)
	from := strings.TrimSpace(s.config.From)
	msg := mail.NewMsg()
	if err := msg.From(from); err != nil {
		return fmt.Errorf("invalid email sender %q: %w", from, err)
	}
	if err := msg.To(s.recipients...); err != nil {
		return fmt.Errorf("invalid email recipient %q: %w", strings.Join(s.recipients, ", "), err)
	}
	msg.Subject(sanitizeSubject(subject))
	msg.SetBodyString(mail.TypeTextPlain, content)

	opts := []mail.Option{
		mail.WithPort(s.port),
		mail.WithTimeout(emailTimeout),
	}
	switch {
	case s.implicitTLS:
		opts = append(opts, mail.WithSSL())
	case s.config.Username == "":
		// Local relays without credentials may not offer TLS.
		opts = append(opts, mail.WithTLSPolicy(mail.TLSOpportunistic))
	default:
		opts = append(opts, mail.WithTLSPolicy(mail.TLSMandatory))
	}
	if s.tlsConfig != nil {
		opts = append(opts, mail.WithTLSConfig(s.tlsConfig))
	}
	if s.config.Username != "" {
		opts = append(opts,
			mail.WithSMTPAuth(mail.SMTPAuthAutoDiscover),
			mail.WithUsername(s.config.Username),
			mail.WithPassword(s.config.Password),
		)
	}

	client, err := mail.NewClient(host, opts...)
	if err != nil {
		return fmt.Errorf("init SMTP client: %w", err)
	}
	sendCtx, cancel := context.WithTimeout(ctx, emailTimeout)
	defer cancel()
	if err := client.DialAndSendWithContext(sendCtx, msg); err != nil {
		return fmt.Errorf("send email via %s:%d: %w", host, s.port, err)
	}
	return nil
}

func sanitizeSubject(subject string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(subject)
}
