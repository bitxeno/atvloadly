package web

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/bitxeno/atvloadly/internal/log"
	"github.com/gofiber/contrib/websocket"
	"github.com/gofiber/fiber/v2"
)

// crossOriginProtection applies net/http.CrossOriginProtection to every route.
// It always allows GETs, but some API routes do something on a GET, such as
// /api/apps/refresh, and WebSocket upgrades are GETs too. Those are checked as
// POSTs.
func crossOriginProtection(trustedOrigins []string) fiber.Handler {
	protection := http.NewCrossOriginProtection()
	for _, origin := range trustedOrigins {
		if err := protection.AddTrustedOrigin(origin); err != nil {
			log.Warnf("Ignoring server.trusted_origins entry %q: %v", origin, err)
		}
	}
	return func(c *fiber.Ctx) error {
		method := c.Method()
		// Routes are not case-sensitive.
		api := strings.HasPrefix(strings.ToLower(c.Path()), "/api/")
		if api || websocket.IsWebSocketUpgrade(c) {
			method = http.MethodPost
		}
		origin := c.Get(fiber.HeaderOrigin)
		// The adaptor's request conversion would read the whole body.
		req := &http.Request{
			Method: method,
			URL:    &url.URL{Path: c.Path()},
			Host:   requestedHost(c, origin),
			Header: http.Header{
				"Sec-Fetch-Site": {c.Get("Sec-Fetch-Site")},
				"Origin":         {origin},
			},
		}
		if err := protection.Check(req); err != nil {
			log.Warnf("Rejected %s %s from origin %q: %v", c.Method(), c.Path(), origin, err)
			return c.Status(http.StatusForbidden).JSON(apiError("cross-origin request rejected"))
		}
		return c.Next()
	}
}

// requestedHost returns the host the browser asked for, to compare with the
// Origin header. Browsers leave out Sec-Fetch-Site over plain HTTP, and a
// reverse proxy may replace Host and send the original in X-Forwarded-Host, or
// drop its port ($host in nginx).
func requestedHost(c *fiber.Ctx, origin string) string {
	host, _, _ := strings.Cut(c.Get(fiber.HeaderXForwardedHost), ",")
	host = strings.TrimSpace(host)
	if host == "" {
		host = string(c.Request().Host())
	}
	if u, err := url.Parse(origin); err == nil && u.Port() != "" && host == strings.TrimSuffix(u.Host, ":"+u.Port()) {
		return u.Host
	}
	return host
}
