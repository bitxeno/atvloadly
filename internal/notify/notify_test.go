package notify

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/bitxeno/atvloadly/internal/app"
)

func TestSendWithConfig_WebhookJSONBodyTemplate(t *testing.T) {
	var gotBody string
	var gotUserAgent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("failed to read request body: %v", err)
		}
		gotBody = string(body)
		gotUserAgent = r.Header.Get("User-Agent")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	var settings app.SettingsConfiguration
	settings.Notification.Enabled = true
	settings.Notification.Type = "webhook"
	settings.Notification.Webhook.URL = server.URL
	settings.Notification.Webhook.Method = http.MethodPost
	settings.Notification.Webhook.ContentType = "application/json"
	settings.Notification.Webhook.Body = `{"content":"Installation Failed: {{title}} - {{message}}"}`

	if err := SendWithConfig(Notification{Title: "atvloadly", Message: "test message"}, settings); err != nil {
		t.Fatalf("SendWithConfig() error = %v", err)
	}

	want := `{"content":"Installation Failed: atvloadly - test message"}`
	if gotBody != want {
		t.Fatalf("unexpected webhook body\nwant: %s\ngot:  %s", want, gotBody)
	}
	if gotUserAgent != "atvloadly" {
		t.Fatalf("unexpected User-Agent\nwant: %s\ngot:  %s", "atvloadly", gotUserAgent)
	}
}

func TestSendWithConfig_WebhookVariables(t *testing.T) {
	var gotBody, gotQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("failed to read request body: %v", err)
		}
		gotBody, gotQuery = string(body), r.URL.RawQuery
	}))
	defer server.Close()

	var settings app.SettingsConfiguration
	settings.Notification.Type = "webhook"
	settings.Notification.Webhook.URL = server.URL + "?event={{event}}&apps={{apps}}"
	settings.Notification.Webhook.Body = `{"event":"{{event}}","apps":"{{apps}}","text":"{{message}}"}`

	n := Notification{Event: EventRefreshFailed, Title: "Failed", Message: "see {{event}}", Apps: []string{"One", `The "Two"`}}
	if err := SendWithConfig(n, settings); err != nil {
		t.Fatalf("SendWithConfig() error = %v", err)
	}
	if want := `{"apps":"One, The \"Two\"","event":"refresh_failed","text":"see {{event}}"}`; gotBody != want {
		t.Errorf("body = %s, want %s", gotBody, want)
	}
	if want := "event=refresh_failed&apps=One%2C+The+%22Two%22"; gotQuery != want {
		t.Errorf("query = %s, want %s", gotQuery, want)
	}
}

func TestIsJSONContentType(t *testing.T) {
	testCases := []struct {
		name        string
		contentType string
		expected    bool
	}{
		{
			name:        "plain json",
			contentType: "application/json",
			expected:    true,
		},
		{
			name:        "json with charset",
			contentType: "application/json; charset=utf-8",
			expected:    true,
		},
		{
			name:        "non json",
			contentType: "text/plain",
			expected:    false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			actual := isJSONContentType(tc.contentType)
			if actual != tc.expected {
				t.Errorf("expected %v, got %v", tc.expected, actual)
			}
		})
	}
}

func TestSanitizeJSONTemplateValue(t *testing.T) {
	testCases := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "escape quote and newline",
			input:    "hello \"world\"\nline2",
			expected: "hello \\\"world\\\"\\nline2",
		},
		{
			name:     "remove invalid utf8 bytes",
			input:    string([]byte{'o', 'k', 0xff, 'x'}),
			expected: "okx",
		},
		{
			name:     "escape tab and carriage return",
			input:    "a\tb\rc",
			expected: "a\\tb\\rc",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			actual := sanitizeJSONTemplateValue(tc.input)
			if actual != tc.expected {
				t.Errorf("expected %q, got %q", tc.expected, actual)
			}
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSendWithConfig_TelegramPlainText(t *testing.T) {
	var mu sync.Mutex
	var sent []url.Values
	transport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = transport })
	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if err := r.ParseForm(); err != nil {
			return nil, err
		}
		if strings.HasSuffix(r.URL.Path, "/sendMessage") {
			mu.Lock()
			sent = append(sent, r.PostForm)
			mu.Unlock()
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{},
			Body:       io.NopCloser(strings.NewReader(`{"ok":true,"result":{}}`)),
			Request:    r,
		}, nil
	})

	var settings app.SettingsConfiguration
	settings.Notification.Type = "telegram"
	settings.Notification.Telegram.BotToken = "token"
	settings.Notification.Telegram.ChatID = "42"

	message := `App: Plist error: Serde("invalid type: string \"<html>\", expected a map")`
	// Scheduled checks can send at the same time.
	const sends = 4
	var wg sync.WaitGroup
	for range sends {
		wg.Go(func() {
			if err := SendWithConfig(Notification{Title: "Refresh failed", Message: message}, settings); err != nil {
				t.Errorf("SendWithConfig() error = %v", err)
			}
		})
	}
	wg.Wait()

	if len(sent) != sends {
		t.Fatalf("sent %d messages, want %d", len(sent), sends)
	}
	for _, form := range sent {
		if got, want := form.Get("text"), "Refresh failed\n"+message; got != want {
			t.Errorf("unexpected text\nwant: %s\ngot:  %s", want, got)
		}
		// With a parse mode, Telegram answers 400 "can't parse entities" to this text.
		if got := form.Get("parse_mode"); got != "" {
			t.Errorf("parse_mode = %q, want plain text", got)
		}
	}
}
