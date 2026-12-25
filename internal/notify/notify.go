package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	stdhttp "net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/bitxeno/atvloadly/internal/app"
	"github.com/bitxeno/atvloadly/internal/notify/email"
	"github.com/bitxeno/atvloadly/internal/notify/wecom"
	"github.com/bitxeno/atvloadly/internal/utils"
	"github.com/nikoksr/notify"
	"github.com/nikoksr/notify/service/bark"
	"github.com/nikoksr/notify/service/http"
	"github.com/nikoksr/notify/service/telegram"
	"github.com/silenceper/wechat/v2/cache"
)

// telegramPlainText turns off the HTML mode of the Telegram service. Titles and
// messages are plain text, and Telegram rejects a message with a "<" that starts
// no valid tag. The mode is a global in nikoksr/notify, so it is set only
// once: sends can run at the same time.
var telegramPlainText sync.Once

// Event tells a webhook what a notification is about.
type Event string

const (
	EventRefreshFailed   Event = "refresh_failed"
	EventBackupFailed    Event = "backup_failed"
	EventUpdateAvailable Event = "update_available"
	EventUpdateInstalled Event = "update_installed"
	EventRelease         Event = "release"
	EventMessage         Event = "message"
	EventTest            Event = "test"
)

type Notification struct {
	Event   Event
	Title   string
	Message string
	// Apps names the apps the notification is about, if any.
	Apps []string
}

func Send(n Notification) error {
	return SendWithConfig(n, *app.Settings)
}

func SendWithConfig(n Notification, settings app.SettingsConfiguration) error {
	no := notify.New()
	switch settings.Notification.Type {
	case "email":
		cfg := settings.Notification.Email
		host := strings.TrimSpace(cfg.SMTPHost)
		from := strings.TrimSpace(cfg.From)
		to := strings.TrimSpace(cfg.To)
		port := cfg.SMTPPort
		if port == 0 {
			port = email.DefaultPort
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
		emailService := email.New(&email.Config{
			Host:     host,
			Port:     port,
			Username: cfg.Username,
			Password: cfg.Password,
			From:     from,
		})
		emailService.AddReceivers(to)
		no.UseServices(emailService)
	case "bark":
		deviceKey := settings.Notification.Bark.DeviceKey
		barkServer := settings.Notification.Bark.BarkServer
		if deviceKey == "" || barkServer == "" {
			return errors.New("配置错误")
		}
		barkService := bark.NewWithServers(deviceKey, barkServer)
		no.UseServices(barkService)
	case "telegram":
		chatId := utils.MustParseInt64(settings.Notification.Telegram.ChatID)
		if chatId == 0 || settings.Notification.Telegram.BotToken == "" {
			return errors.New("配置错误")
		}
		telegramService, err := telegram.New(settings.Notification.Telegram.BotToken)
		if err != nil {
			return err
		}
		telegramPlainText.Do(func() { telegramService.SetParseMode("") })
		telegramService.AddReceivers(chatId)
		no.UseServices(telegramService)
	case "weixin":
		if settings.Notification.Weixin.CorpID == "" ||
			settings.Notification.Weixin.CorpSecret == "" ||
			settings.Notification.Weixin.ToUser == "" ||
			settings.Notification.Weixin.AgentID == "" {
			return errors.New("配置错误")
		}
		wecomService := wecom.New(&wecom.Config{
			CorpID:     settings.Notification.Weixin.CorpID,
			CorpSecret: settings.Notification.Weixin.CorpSecret,
			AgentID:    settings.Notification.Weixin.AgentID,
			Cache:      cache.NewMemory(),
		})
		wecomService.AddReceivers(settings.Notification.Weixin.ToUser)
		no.UseServices(wecomService)
	case "webhook":
		if settings.Notification.Webhook.URL == "" {
			return errors.New("配置错误")
		}
		contentType := settings.Notification.Webhook.ContentType
		if contentType == "" {
			contentType = "application/json"
		}
		method := settings.Notification.Webhook.Method
		if method == "" {
			method = "POST"
		}
		httpService := http.New()
		webhookURL := n.fillTemplate(settings.Notification.Webhook.URL, url.QueryEscape)
		headers := stdhttp.Header{}
		if settings.Notification.Webhook.Header != "" {
			for _, h := range strings.Split(settings.Notification.Webhook.Header, ";") {
				parts := strings.SplitN(h, ":", 2)
				if len(parts) == 2 {
					headers.Add(strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]))
				}
			}
		}
		if headers.Get("User-Agent") == "" {
			headers.Set("User-Agent", "atvloadly")
		}
		webhook := &http.Webhook{
			URL:         webhookURL,
			Header:      headers,
			Method:      method,
			ContentType: contentType,
			BuildPayload: func(string, string) (payload any) {
				escape := func(value string) string { return value }
				if isJSONContentType(contentType) {
					escape = sanitizeJSONTemplateValue
				}
				body := n.fillTemplate(settings.Notification.Webhook.Body, escape)

				if strings.HasPrefix(strings.ToLower(contentType), "application/json") {
					var parsed any
					if err := json.Unmarshal([]byte(body), &parsed); err == nil {
						return parsed
					}
				}

				return body
			},
		}
		httpService.AddReceivers(webhook)
		no.UseServices(httpService)
	}

	return no.Send(
		context.Background(),
		n.Title,
		n.Message,
	)
}

// fillTemplate replaces the variables of a webhook template with the escaped
// values of the notification.
func (n Notification) fillTemplate(template string, escape func(string) string) string {
	return strings.NewReplacer(
		"{{title}}", escape(n.Title),
		"{{message}}", escape(n.Message),
		"{{event}}", escape(string(n.Event)),
		"{{apps}}", escape(strings.Join(n.Apps, ", ")),
	).Replace(template)
}

func isJSONContentType(contentType string) bool {
	return strings.Contains(strings.ToLower(contentType), "json")
}

func sanitizeJSONTemplateValue(value string) string {
	normalized := strings.ToValidUTF8(value, "")
	quoted, err := json.Marshal(normalized)
	if err != nil || len(quoted) < 2 {
		return normalized
	}
	return string(quoted[1 : len(quoted)-1])
}
