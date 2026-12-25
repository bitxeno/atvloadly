package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/bitxeno/atvloadly/internal/app"
	"github.com/bitxeno/atvloadly/internal/task"
	"github.com/gofiber/fiber/v2"
)

// safeUpdateSettings is the update section exposed through GET /api/settings.
// The plaintext token, its sealed blob and any mask are never returned;
// callers only learn whether a token is configured.
type safeUpdateSettings struct {
	CheckInterval  int  `json:"check_interval"`
	ReleaseNotify  bool `json:"release_notify"`
	GitHubTokenSet bool `json:"github_token_set"`
}

type safeTelegramSettings struct {
	BotTokenSet bool   `json:"bot_token_set"`
	ChatID      string `json:"chat_id"`
}

type safeWeixinSettings struct {
	CorpID        string `json:"corp_id"`
	CorpSecretSet bool   `json:"corp_secret_set"`
	AgentID       string `json:"agent_id"`
	ToUser        string `json:"to_user"`
}

type safeBarkSettings struct {
	BarkServer   string `json:"bark_server"`
	DeviceKeySet bool   `json:"device_key_set"`
}

type safeEmailSettings struct {
	SMTPHost    string `json:"smtp_host"`
	SMTPPort    int    `json:"smtp_port"`
	Username    string `json:"username"`
	PasswordSet bool   `json:"password_set"`
	From        string `json:"from"`
	To          string `json:"to"`
}

type safeWebhookSettings struct {
	URL         string `json:"url"`
	Method      string `json:"method"`
	ContentType string `json:"content_type"`
	HeaderSet   bool   `json:"header_set"`
	Body        string `json:"body"`
}

// safeNotificationSettings mirrors the notification section without returning
// credentials. Each secret is replaced by a *_set flag so the UI can tell
// whether a value is stored without ever receiving it.
type safeNotificationSettings struct {
	Enabled  bool                 `json:"enabled"`
	Type     string               `json:"type"`
	Telegram safeTelegramSettings `json:"telegram"`
	Weixin   safeWeixinSettings   `json:"weixin"`
	Bark     safeBarkSettings     `json:"bark"`
	Email    safeEmailSettings    `json:"email"`
	Webhook  safeWebhookSettings  `json:"webhook"`
}

// safeSettingsResponse mirrors app.SettingsConfiguration but replaces the
// update and notification sections with their safe projections and masks the
// proxy passwords.
type safeSettingsResponse struct {
	App          any                      `json:"app"`
	Task         any                      `json:"task"`
	Update       safeUpdateSettings       `json:"update"`
	Notification safeNotificationSettings `json:"notification"`
	Network      any                      `json:"network"`
	Advanced     any                      `json:"advanced"`
}

func safeSettings() safeSettingsResponse {
	s := app.Settings
	update := safeUpdateSettings{}
	if s != nil {
		update.CheckInterval = s.Update.CheckInterval
		update.ReleaseNotify = s.Update.ReleaseNotify
		update.GitHubTokenSet = app.GitHubTokenConfigured()
		notification := s.Notification
		network := s.Network
		network.HTTPProxy = maskProxyPassword(network.HTTPProxy)
		network.HTTPSProxy = maskProxyPassword(network.HTTPSProxy)
		return safeSettingsResponse{
			App:    s.App,
			Task:   s.Task,
			Update: update,
			Notification: safeNotificationSettings{
				Enabled: notification.Enabled,
				Type:    notification.Type,
				Telegram: safeTelegramSettings{
					BotTokenSet: notification.Telegram.BotToken != "",
					ChatID:      notification.Telegram.ChatID,
				},
				Weixin: safeWeixinSettings{
					CorpID:        notification.Weixin.CorpID,
					CorpSecretSet: notification.Weixin.CorpSecret != "",
					AgentID:       notification.Weixin.AgentID,
					ToUser:        notification.Weixin.ToUser,
				},
				Bark: safeBarkSettings{
					BarkServer:   notification.Bark.BarkServer,
					DeviceKeySet: notification.Bark.DeviceKey != "",
				},
				Email: safeEmailSettings{
					SMTPHost:    notification.Email.SMTPHost,
					SMTPPort:    notification.Email.SMTPPort,
					Username:    notification.Email.Username,
					PasswordSet: notification.Email.Password != "",
					From:        notification.Email.From,
					To:          notification.Email.To,
				},
				Webhook: safeWebhookSettings{
					URL:         notification.Webhook.URL,
					Method:      notification.Webhook.Method,
					ContentType: notification.Webhook.ContentType,
					HeaderSet:   notification.Webhook.Header != "",
					Body:        notification.Webhook.Body,
				},
			},
			Network:  network,
			Advanced: s.Advanced,
		}
	}
	return safeSettingsResponse{Update: update}
}

const proxyPasswordMask = "******"

// maskProxyPassword replaces the password in a proxy address. It does not parse
// the address as a URL, because the scheme is optional.
func maskProxyPassword(proxy string) string {
	scheme, address, ok := strings.Cut(proxy, "://")
	if ok {
		scheme += "://"
	} else {
		scheme, address = "", proxy
	}
	at := strings.LastIndex(address, "@")
	if at < 0 {
		return proxy
	}
	user, _, ok := strings.Cut(address[:at], ":")
	if !ok {
		return proxy
	}
	return scheme + user + ":" + proxyPasswordMask + address[at:]
}

// mergeProxyPassword returns the proxy address to store: the current one when
// the client sends it back masked. The password is not kept for a changed
// address, so that it is never sent to another host.
func mergeProxyPassword(current, incoming string) (string, error) {
	if !strings.Contains(incoming, ":"+proxyPasswordMask+"@") {
		return incoming, nil
	}
	if incoming != maskProxyPassword(current) {
		return "", errors.New("enter the proxy password again to change the proxy address")
	}
	return current, nil
}

func saveNetworkSettings(incoming app.SettingsConfiguration) error {
	network := incoming.Network
	var err error
	if network.HTTPProxy, err = mergeProxyPassword(app.Settings.Network.HTTPProxy, network.HTTPProxy); err != nil {
		return err
	}
	if network.HTTPSProxy, err = mergeProxyPassword(app.Settings.Network.HTTPSProxy, network.HTTPSProxy); err != nil {
		return err
	}
	app.Settings.Network = network
	return nil
}

// notificationSecretsRequest records which notification secrets are present in
// a request body. A missing field keeps the stored secret; an explicit empty
// string clears it.
type notificationSecretsRequest struct {
	Notification struct {
		Telegram struct {
			BotToken *string `json:"bot_token"`
		} `json:"telegram"`
		Weixin struct {
			CorpSecret *string `json:"corp_secret"`
		} `json:"weixin"`
		Bark struct {
			DeviceKey *string `json:"device_key"`
		} `json:"bark"`
		Email struct {
			Password *string `json:"password"`
		} `json:"email"`
		Webhook struct {
			Header *string `json:"header"`
		} `json:"webhook"`
	} `json:"notification"`
}

// mergeNotificationSecrets keeps stored notification secrets when the payload
// omits them. The safe GET response never includes secrets, so a round-trip
// save would otherwise wipe them. Non-secret fields come from incoming.
func mergeNotificationSecrets(current, incoming app.SettingsConfiguration, body []byte) (app.SettingsConfiguration, error) {
	var req notificationSecretsRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return incoming, err
	}
	merged := incoming
	if req.Notification.Telegram.BotToken == nil {
		merged.Notification.Telegram.BotToken = current.Notification.Telegram.BotToken
	} else {
		merged.Notification.Telegram.BotToken = *req.Notification.Telegram.BotToken
	}
	if req.Notification.Weixin.CorpSecret == nil {
		merged.Notification.Weixin.CorpSecret = current.Notification.Weixin.CorpSecret
	} else {
		merged.Notification.Weixin.CorpSecret = *req.Notification.Weixin.CorpSecret
	}
	if req.Notification.Bark.DeviceKey == nil {
		merged.Notification.Bark.DeviceKey = current.Notification.Bark.DeviceKey
	} else {
		merged.Notification.Bark.DeviceKey = *req.Notification.Bark.DeviceKey
	}
	if req.Notification.Email.Password == nil {
		merged.Notification.Email.Password = current.Notification.Email.Password
	} else {
		merged.Notification.Email.Password = *req.Notification.Email.Password
	}
	if req.Notification.Webhook.Header == nil {
		merged.Notification.Webhook.Header = current.Notification.Webhook.Header
	} else {
		merged.Notification.Webhook.Header = *req.Notification.Webhook.Header
	}
	return merged, nil
}

// updateSettingsRequest accepts the new flat payload and the legacy nested
// update object sent by older frontends. A present but blank github_token
// removes the stored token; an absent one keeps it.
type updateSettingsRequest struct {
	CheckInterval    *int    `json:"check_interval"`
	ReleaseNotify    *bool   `json:"release_notify"`
	GitHubToken      *string `json:"github_token"`
	ClearGitHubToken bool    `json:"clear_github_token"`
	Update           *struct {
		CheckInterval *int    `json:"check_interval"`
		GitHubToken   *string `json:"github_token"`
	} `json:"update"`
}

func saveUpdateSettings(c *fiber.Ctx) error {
	var req updateSettingsRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(http.StatusOK).JSON(apiError("Invalid argument. error: " + err.Error()))
	}

	interval := app.Settings.Update.CheckInterval
	if req.CheckInterval != nil {
		interval = *req.CheckInterval
	} else if req.Update != nil && req.Update.CheckInterval != nil {
		interval = *req.Update.CheckInterval
	}
	switch interval {
	case 0, 1, 3, 6, 12, 24:
	default:
		return c.Status(http.StatusOK).JSON(apiError("invalid check interval"))
	}

	tokenProvided := req.ClearGitHubToken
	tokenValue := ""
	if req.GitHubToken != nil {
		tokenProvided = true
		tokenValue = strings.TrimSpace(*req.GitHubToken)
	} else if req.Update != nil && req.Update.GitHubToken != nil {
		tokenProvided = true
		tokenValue = strings.TrimSpace(*req.Update.GitHubToken)
	}

	if req.ClearGitHubToken {
		app.DeleteGitHubToken()
	} else if tokenProvided {
		// Saving an empty value removes the token.
		if tokenValue == "" {
			app.DeleteGitHubToken()
		} else if err := app.SetGitHubToken(tokenValue); err != nil {
			return c.Status(http.StatusOK).JSON(apiError(err.Error()))
		}
	}
	// An absent github_token keeps the stored token.

	app.Settings.Update.CheckInterval = interval
	// An absent release_notify keeps the current choice.
	if req.ReleaseNotify != nil {
		app.Settings.Update.ReleaseNotify = *req.ReleaseNotify
	}

	if err := task.ReloadTask(); err != nil {
		return c.Status(http.StatusOK).JSON(apiError(err.Error()))
	}

	app.SaveSettings()
	return c.Status(http.StatusOK).JSON(apiSuccess(true))
}
