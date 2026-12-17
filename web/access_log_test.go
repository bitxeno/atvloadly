package web

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/logger"
)

func TestAccessLogSkipsHealthcheck(t *testing.T) {
	var out bytes.Buffer
	server := fiber.New()
	server.Use(logger.New(logger.Config{Next: skipHealthcheck, Output: &out}))
	server.Get("/healthcheck", func(c *fiber.Ctx) error {
		return c.SendStatus(fiber.StatusServiceUnavailable)
	})
	server.Get("/api/apps", func(c *fiber.Ctx) error {
		return c.SendString("[]")
	})

	for _, path := range []string{"/healthcheck", "/api/apps", "/healthcheck"} {
		resp, err := server.Test(httptest.NewRequest("GET", path, nil))
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		_ = resp.Body.Close()
	}

	logged := out.String()
	if strings.Contains(logged, "/healthcheck") {
		t.Errorf("access log contains /healthcheck:\n%s", logged)
	}
	if strings.Count(logged, "/api/apps") != 1 {
		t.Errorf("access log should have one /api/apps line:\n%s", logged)
	}
}
