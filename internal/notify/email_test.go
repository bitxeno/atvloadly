package notify

import (
	"bufio"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bitxeno/atvloadly/internal/app"
)

type smtpCapture struct {
	from string
	rcpt []string
	data string
}

type fakeSMTPServer struct {
	listener net.Listener
	received chan smtpCapture
	closed   chan struct{}
	wg       sync.WaitGroup
}

func startFakeSMTPServer(t *testing.T) *fakeSMTPServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	s := &fakeSMTPServer{
		listener: ln,
		received: make(chan smtpCapture, 1),
		closed:   make(chan struct{}),
	}
	s.wg.Add(1)
	go s.serve()
	t.Cleanup(func() {
		close(s.closed)
		_ = ln.Close()
		s.wg.Wait()
	})
	return s
}

func (s *fakeSMTPServer) port() int {
	return s.listener.Addr().(*net.TCPAddr).Port
}

func (s *fakeSMTPServer) serve() {
	defer s.wg.Done()
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *fakeSMTPServer) handle(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	r := bufio.NewReader(conn)
	write := func(line string) {
		_, _ = conn.Write([]byte(line + "\r\n"))
	}
	write("220 localhost ESMTP")

	var capture smtpCapture
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
			write("250 localhost")
		case strings.HasPrefix(upper, "MAIL FROM:"):
			capture.from = strings.TrimSpace(line[len("MAIL FROM:"):])
			write("250 OK")
		case strings.HasPrefix(upper, "RCPT TO:"):
			capture.rcpt = append(capture.rcpt, strings.TrimSpace(line[len("RCPT TO:"):]))
			write("250 OK")
		case upper == "DATA":
			write("354 End data with <CR><LF>.<CR><LF>")
			var data strings.Builder
			for {
				part, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if part == ".\r\n" || part == ".\n" {
					break
				}
				if strings.HasPrefix(part, "..") {
					part = part[1:]
				}
				data.WriteString(part)
			}
			capture.data = data.String()
			write("250 OK")
		case upper == "RSET":
			write("250 OK")
		case upper == "QUIT":
			write("221 Bye")
			s.received <- capture
			return
		default:
			write("250 OK")
		}
	}
}

func TestSendWithConfigEmail(t *testing.T) {
	server := startFakeSMTPServer(t)

	var settings app.SettingsConfiguration
	settings.Notification.Enabled = true
	settings.Notification.Type = "email"
	settings.Notification.Email.SMTPHost = "127.0.0.1"
	settings.Notification.Email.SMTPPort = server.port()
	settings.Notification.Email.From = "sender@example.com"
	settings.Notification.Email.To = "first@example.com, second@example.com"

	title := "atvloadly refresh task execution failed"
	message := "YouTube: device not found"
	if err := SendWithConfig(Notification{Title: title, Message: message}, settings); err != nil {
		t.Fatalf("SendWithConfig() error = %v", err)
	}

	var got smtpCapture
	select {
	case got = <-server.received:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for SMTP message")
	}

	if got.from != "<sender@example.com>" {
		t.Errorf("MAIL FROM = %q, want %q", got.from, "<sender@example.com>")
	}
	wantRcpt := []string{"<first@example.com>", "<second@example.com>"}
	if fmt.Sprint(got.rcpt) != fmt.Sprint(wantRcpt) {
		t.Errorf("RCPT TO = %v, want %v", got.rcpt, wantRcpt)
	}
	if !strings.Contains(got.data, "Subject: "+title) {
		t.Errorf("message data missing subject %q:\n%s", title, got.data)
	}
	if !strings.Contains(got.data, "From: <sender@example.com>") {
		t.Errorf("message data missing From header:\n%s", got.data)
	}
	if !strings.Contains(got.data, message) {
		t.Errorf("message data missing body %q:\n%s", message, got.data)
	}
}

func TestSendWithConfigEmailValidation(t *testing.T) {
	valid := func() app.SettingsConfiguration {
		var settings app.SettingsConfiguration
		settings.Notification.Enabled = true
		settings.Notification.Type = "email"
		settings.Notification.Email.SMTPHost = "127.0.0.1"
		settings.Notification.Email.SMTPPort = 1
		settings.Notification.Email.From = "sender@example.com"
		settings.Notification.Email.To = "recipient@example.com"
		return settings
	}

	testCases := []struct {
		name   string
		mutate func(*app.SettingsConfiguration)
		want   string
	}{
		{
			name:   "missing host",
			mutate: func(s *app.SettingsConfiguration) { s.Notification.Email.SMTPHost = "" },
			want:   "requires SMTP host, from and to",
		},
		{
			name:   "missing from",
			mutate: func(s *app.SettingsConfiguration) { s.Notification.Email.From = "" },
			want:   "requires SMTP host, from and to",
		},
		{
			name:   "missing to",
			mutate: func(s *app.SettingsConfiguration) { s.Notification.Email.To = "" },
			want:   "requires SMTP host, from and to",
		},
		{
			name:   "invalid port",
			mutate: func(s *app.SettingsConfiguration) { s.Notification.Email.SMTPPort = 70000 },
			want:   "invalid SMTP port",
		},
		{
			name:   "username without password",
			mutate: func(s *app.SettingsConfiguration) { s.Notification.Email.Username = "user" },
			want:   "requires both username and password",
		},
		{
			name:   "password without username",
			mutate: func(s *app.SettingsConfiguration) { s.Notification.Email.Password = "secret" },
			want:   "requires both username and password",
		},
		{
			name:   "invalid from",
			mutate: func(s *app.SettingsConfiguration) { s.Notification.Email.From = "not-an-address" },
			want:   "invalid email sender",
		},
		{
			name:   "invalid to",
			mutate: func(s *app.SettingsConfiguration) { s.Notification.Email.To = "not-an-address" },
			want:   "invalid email recipient",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			settings := valid()
			tc.mutate(&settings)

			err := SendWithConfig(Notification{Title: "title", Message: "message"}, settings)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("SendWithConfig() error = %v, want containing %q", err, tc.want)
			}
		})
	}
}
