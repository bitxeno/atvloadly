package web

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bitxeno/atvloadly/internal/app"
	"github.com/gofiber/fiber/v2"
)

func newBearerTestApp(token string) *fiber.App {
	server := fiber.New()
	server.All("/mcp", requireBearerToken(token, func(c *fiber.Ctx) error {
		return c.SendString("mcp")
	}))
	return server
}

func bearerStatus(t *testing.T, server *fiber.App, authorization string) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	resp, err := server.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

// Without a configured token the MCP endpoint stays open, as before.
func TestRequireBearerTokenEmptyTokenKeepsEndpointOpen(t *testing.T) {
	server := newBearerTestApp("")
	if got := bearerStatus(t, server, ""); got != http.StatusOK {
		t.Fatalf("status = %d, want %d", got, http.StatusOK)
	}
}

// With a token, only "Bearer <token>" is accepted; the scheme is
// case-insensitive.
func TestRequireBearerTokenChecksAuthorization(t *testing.T) {
	server := newBearerTestApp("s3cret-token")
	cases := []struct {
		authorization string
		want          int
	}{
		{"", http.StatusUnauthorized},
		{"Bearer wrong", http.StatusUnauthorized},
		{"Bearer s3cret-token-extra", http.StatusUnauthorized},
		{"Basic s3cret-token", http.StatusUnauthorized},
		{"s3cret-token", http.StatusUnauthorized},
		{"Bearer s3cret-token", http.StatusOK},
		{"bearer s3cret-token", http.StatusOK},
	}
	for _, tc := range cases {
		if got := bearerStatus(t, server, tc.authorization); got != tc.want {
			t.Errorf("Authorization %q: status = %d, want %d", tc.authorization, got, tc.want)
		}
	}
}

// A refused request names the expected scheme.
func TestRequireBearerTokenSetsWWWAuthenticate(t *testing.T) {
	server := newBearerTestApp("s3cret-token")
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	resp, err := server.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if got := resp.Header.Get("WWW-Authenticate"); got == "" {
		t.Fatal("missing WWW-Authenticate header on 401")
	}
}

func TestMCPSettings(t *testing.T) {
	for _, tc := range []struct {
		name    string
		enabled bool
		token   string
		want    int
	}{
		{name: "disabled", want: http.StatusNotFound},
		{name: "token", enabled: true, token: "s3cret-token", want: http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			newTestServer(t)
			app.Config.MCP.Enabled = tc.enabled
			app.Config.MCP.Token = tc.token
			server := fiber.New()
			route(server)
			if got := bearerStatus(t, server, ""); got != tc.want {
				t.Fatalf("status = %d, want %d", got, tc.want)
			}
		})
	}
}
