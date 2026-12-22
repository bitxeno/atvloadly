package email

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"fmt"
	"io"
	"math/big"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

type smtpCapture struct {
	from string
	rcpt []string
	data string
}

type smtpSnapshot struct {
	commands      []string
	rawLines      []string
	authMechanism string
	authUser      string
	authPass      string
	authEncrypted bool
	sawAuth       bool
}

type fakeSMTPConfig struct {
	implicitTLS bool
	startTLS    bool
	authMechs   string
}

type fakeSMTPServer struct {
	listener  net.Listener
	cfg       fakeSMTPConfig
	tlsConfig *tls.Config

	mu     sync.Mutex
	conns  []net.Conn
	closed bool

	commands      []string
	rawLines      []string
	authMechanism string
	authUser      string
	authPass      string
	authEncrypted bool
	sawAuth       bool

	received chan smtpCapture
	wg       sync.WaitGroup
}

func newTestCertificate(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	template := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse certificate: %v", err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

func startFakeSMTPServer(t *testing.T, cfg fakeSMTPConfig) (*fakeSMTPServer, *x509.CertPool) {
	t.Helper()
	cert, pool := newTestCertificate(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	s := &fakeSMTPServer{
		listener: ln,
		cfg:      cfg,
		tlsConfig: &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
		},
		received: make(chan smtpCapture, 1),
	}
	s.wg.Add(1)
	go s.serve()
	t.Cleanup(func() {
		_ = ln.Close()
		s.mu.Lock()
		s.closed = true
		for _, conn := range s.conns {
			_ = conn.Close()
		}
		s.mu.Unlock()
		s.wg.Wait()
	})
	return s, pool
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
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			_ = conn.Close()
			return
		}
		s.conns = append(s.conns, conn)
		s.mu.Unlock()
		go s.handle(conn)
	}
}

func (s *fakeSMTPServer) recordCommand(cmd string) {
	s.mu.Lock()
	s.commands = append(s.commands, cmd)
	s.mu.Unlock()
}

func (s *fakeSMTPServer) recordLine(line string) {
	s.mu.Lock()
	s.rawLines = append(s.rawLines, line)
	s.mu.Unlock()
}

func (s *fakeSMTPServer) recordAuth(mechanism, user, pass string, encrypted bool) {
	s.mu.Lock()
	s.sawAuth = true
	s.authMechanism = mechanism
	s.authUser = user
	s.authPass = pass
	s.authEncrypted = encrypted
	s.mu.Unlock()
}

func (s *fakeSMTPServer) snapshot() smtpSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return smtpSnapshot{
		commands:      append([]string(nil), s.commands...),
		rawLines:      append([]string(nil), s.rawLines...),
		authMechanism: s.authMechanism,
		authUser:      s.authUser,
		authPass:      s.authPass,
		authEncrypted: s.authEncrypted,
		sawAuth:       s.sawAuth,
	}
}

func (s *fakeSMTPServer) handle(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	c := conn
	tlsActive := false
	if s.cfg.implicitTLS {
		tlsConn := tls.Server(conn, s.tlsConfig)
		if err := tlsConn.Handshake(); err != nil {
			return
		}
		c = tlsConn
		tlsActive = true
	}

	r := bufio.NewReader(c)
	write := func(line string) {
		_, _ = io.WriteString(c, line+"\r\n")
	}
	write("220 localhost ESMTP")

	var capture smtpCapture
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		s.recordLine(line)
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
			s.recordCommand("EHLO")
			writeEHLO(write, s.cfg, tlsActive)
		case upper == "STARTTLS" && s.cfg.startTLS && !tlsActive:
			s.recordCommand("STARTTLS")
			write("220 2.0.0 Ready to start TLS")
			tlsConn := tls.Server(c, s.tlsConfig)
			if err := tlsConn.Handshake(); err != nil {
				return
			}
			c = tlsConn
			tlsActive = true
			r = bufio.NewReader(c)
		case strings.HasPrefix(upper, "AUTH "):
			fields := strings.Fields(line)
			mech := ""
			if len(fields) >= 2 {
				mech = strings.ToUpper(fields[1])
			}
			s.recordCommand("AUTH " + mech)
			s.recordAuth(mech, "", "", tlsActive)
			if mech != "PLAIN" {
				write("504 5.5.4 Unsupported authentication mechanism")
				continue
			}
			if len(fields) < 3 {
				write("501 5.5.2 Missing authentication response")
				continue
			}
			decoded, err := base64.StdEncoding.DecodeString(fields[2])
			if err != nil {
				write("501 5.5.2 Invalid authentication response")
				continue
			}
			parts := strings.Split(string(decoded), "\x00")
			if len(parts) != 3 {
				write("501 5.5.2 Invalid authentication response")
				continue
			}
			s.recordAuth(mech, parts[1], parts[2], tlsActive)
			write("235 2.7.0 Authentication successful")
		case strings.HasPrefix(upper, "MAIL FROM:"):
			s.recordCommand("MAIL")
			capture.from = strings.TrimSpace(line[len("MAIL FROM:"):])
			write("250 OK")
		case strings.HasPrefix(upper, "RCPT TO:"):
			s.recordCommand("RCPT")
			capture.rcpt = append(capture.rcpt, strings.TrimSpace(line[len("RCPT TO:"):]))
			write("250 OK")
		case upper == "DATA":
			s.recordCommand("DATA")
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
			s.recordCommand("RSET")
			write("250 OK")
		case upper == "QUIT":
			s.recordCommand("QUIT")
			write("221 Bye")
			select {
			case s.received <- capture:
			default:
			}
			return
		default:
			write("250 OK")
		}
	}
}

func writeEHLO(write func(string), cfg fakeSMTPConfig, tlsActive bool) {
	extensions := make([]string, 0, 2)
	if cfg.startTLS && !tlsActive {
		extensions = append(extensions, "STARTTLS")
	}
	if cfg.authMechs != "" {
		extensions = append(extensions, "AUTH "+cfg.authMechs)
	}
	if len(extensions) == 0 {
		write("250 localhost")
		return
	}
	write("250-localhost")
	for i, ext := range extensions {
		if i == len(extensions)-1 {
			write("250 " + ext)
		} else {
			write("250-" + ext)
		}
	}
}

func testTLSConfig(pool *x509.CertPool) *tls.Config {
	return &tls.Config{
		RootCAs:    pool,
		ServerName: "127.0.0.1",
		MinVersion: tls.VersionTLS12,
	}
}

func waitForCapture(t *testing.T, server *fakeSMTPServer) smtpCapture {
	t.Helper()
	select {
	case capture := <-server.received:
		return capture
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for SMTP message")
		return smtpCapture{}
	}
}

func TestNewDefaultsAndImplicitTLSPort(t *testing.T) {
	if svc := New(&Config{Host: "smtp.example.com"}); svc.port != DefaultPort || svc.implicitTLS {
		t.Fatalf("default config: port = %d, implicitTLS = %v", svc.port, svc.implicitTLS)
	}
	svc := New(&Config{Host: "smtp.example.com", Port: 465})
	if svc.port != 465 || !svc.implicitTLS {
		t.Fatalf("port 465 config: port = %d, implicitTLS = %v", svc.port, svc.implicitTLS)
	}
}

func TestServiceSendImplicitTLS(t *testing.T) {
	server, pool := startFakeSMTPServer(t, fakeSMTPConfig{
		implicitTLS: true,
		authMechs:   "LOGIN PLAIN",
	})

	// Port 465 selects implicit TLS in New; redirect only the dial port here
	// because the test cannot bind the privileged port.
	svc := New(&Config{
		Host:     "127.0.0.1",
		Port:     465,
		Username: "user@example.com",
		Password: "smtp-secret",
		From:     "sender@example.com",
	})
	svc.port = server.port()
	svc.tlsConfig = testTLSConfig(pool)
	svc.AddReceivers("first@example.com, second@example.com")

	if err := svc.Send(context.Background(), "subject", "body"); err != nil {
		t.Fatalf("Send() error = %v", err)
	}

	capture := waitForCapture(t, server)
	if capture.from != "<sender@example.com>" {
		t.Errorf("MAIL FROM = %q, want <sender@example.com>", capture.from)
	}
	if fmt.Sprint(capture.rcpt) != "[<first@example.com> <second@example.com>]" {
		t.Errorf("RCPT TO = %v", capture.rcpt)
	}
	snap := server.snapshot()
	if snap.sawAuth != true || snap.authMechanism != "PLAIN" {
		t.Errorf("auth = (saw %v, mechanism %q), want PLAIN", snap.sawAuth, snap.authMechanism)
	}
	if !snap.authEncrypted {
		t.Error("AUTH was not sent over TLS")
	}
	if snap.authUser != "user@example.com" || snap.authPass != "smtp-secret" {
		t.Errorf("AUTH credentials = %q/%q", snap.authUser, snap.authPass)
	}
	for _, cmd := range snap.commands {
		if cmd == "STARTTLS" {
			t.Errorf("implicit TLS connection unexpectedly sent STARTTLS: %v", snap.commands)
		}
	}
}

func TestServiceSendStartTLSWithCredentials(t *testing.T) {
	server, pool := startFakeSMTPServer(t, fakeSMTPConfig{
		startTLS:  true,
		authMechs: "LOGIN PLAIN",
	})

	svc := New(&Config{
		Host:     "127.0.0.1",
		Port:     server.port(),
		Username: "user@example.com",
		Password: "smtp-secret",
		From:     "sender@example.com",
	})
	svc.tlsConfig = testTLSConfig(pool)
	svc.AddReceivers("recipient@example.com")

	if err := svc.Send(context.Background(), "subject", "body"); err != nil {
		t.Fatalf("Send() error = %v", err)
	}

	capture := waitForCapture(t, server)
	if !strings.Contains(capture.data, "Subject: subject") {
		t.Errorf("message missing subject:\n%s", capture.data)
	}
	if !strings.Contains(capture.data, "body") {
		t.Errorf("message missing body:\n%s", capture.data)
	}

	snap := server.snapshot()
	if !snap.sawAuth || snap.authMechanism != "PLAIN" {
		t.Errorf("autodiscovery auth = (saw %v, mechanism %q), want PLAIN", snap.sawAuth, snap.authMechanism)
	}
	if !snap.authEncrypted {
		t.Error("AUTH was not sent over TLS")
	}
	if snap.authUser != "user@example.com" || snap.authPass != "smtp-secret" {
		t.Errorf("AUTH credentials = %q/%q", snap.authUser, snap.authPass)
	}
	startTLSIndex, authIndex := -1, -1
	for i, cmd := range snap.commands {
		switch cmd {
		case "STARTTLS":
			if startTLSIndex == -1 {
				startTLSIndex = i
			}
		case "AUTH PLAIN":
			if authIndex == -1 {
				authIndex = i
			}
		}
	}
	if startTLSIndex == -1 || authIndex == -1 || startTLSIndex > authIndex {
		t.Fatalf("commands = %v, want STARTTLS before AUTH", snap.commands)
	}
}

func TestServiceNeverSendsCredentialsOverPlaintext(t *testing.T) {
	server, _ := startFakeSMTPServer(t, fakeSMTPConfig{
		// Advertise AUTH on a plaintext connection to make sure the client
		// still refuses before sending any credential.
		authMechs: "LOGIN PLAIN",
	})

	const username = "leak-user@example.com"
	const password = "leak-password"
	svc := New(&Config{
		Host:     "127.0.0.1",
		Port:     server.port(),
		Username: username,
		Password: password,
		From:     "sender@example.com",
	})
	svc.AddReceivers("recipient@example.com")

	err := svc.Send(context.Background(), "subject", "body")
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("Send() error = %v, want STARTTLS failure", err)
	}

	snap := server.snapshot()
	if snap.sawAuth {
		t.Fatalf("plaintext server received AUTH: mechanism %q", snap.authMechanism)
	}
	encoded := base64.StdEncoding.EncodeToString([]byte("\x00" + username + "\x00" + password))
	for _, line := range snap.rawLines {
		if strings.HasPrefix(strings.ToUpper(line), "AUTH") ||
			strings.Contains(line, username) ||
			strings.Contains(line, password) ||
			strings.Contains(line, encoded) {
			t.Errorf("plaintext server received credentials in line %q", line)
		}
	}
}

func TestServiceSendWithoutRecipients(t *testing.T) {
	svc := New(&Config{Host: "127.0.0.1", From: "sender@example.com"})
	if err := svc.Send(context.Background(), "subject", "body"); err == nil {
		t.Fatal("Send() without recipients succeeded")
	}
}
