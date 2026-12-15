package web

import (
	"crypto/sha256"
	"crypto/subtle"
	"strings"

	"github.com/gofiber/fiber/v2"
)

// requireBearerToken makes handler require "Authorization: Bearer <token>".
// With an empty token it returns handler as is. Both sides are hashed so the
// constant-time compare doesn't leak the token's length.
func requireBearerToken(token string, handler fiber.Handler) fiber.Handler {
	if token == "" {
		return handler
	}
	want := sha256.Sum256([]byte(token))
	return func(c *fiber.Ctx) error {
		scheme, credentials, found := strings.Cut(c.Get(fiber.HeaderAuthorization), " ")
		got := sha256.Sum256([]byte(strings.TrimSpace(credentials)))
		if !found || !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			c.Set(fiber.HeaderWWWAuthenticate, `Bearer realm="atvloadly"`)
			return c.Status(fiber.StatusUnauthorized).JSON(apiError("unauthorized"))
		}
		return handler(c)
	}
}
