package web

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bitxeno/atvloadly/internal/app"
	"github.com/gofiber/fiber/v2"
)

func TestCrossOriginProtection(t *testing.T) {
	server := fiber.New()
	server.Use(crossOriginProtection([]string{"https://dashboard.example.com", "not an origin"}))
	server.All("/*", func(c *fiber.Ctx) error { return c.SendString("ok") })

	websocket := map[string]string{"Connection": "Upgrade", "Upgrade": "websocket"}
	tests := []struct {
		name    string
		method  string
		path    string
		host    string
		origin  string
		site    string
		headers map[string]string
		want    int
	}{
		{name: "same origin", method: http.MethodPost, origin: "http://atv:9000", site: "same-origin", want: http.StatusOK},
		{name: "other site", method: http.MethodPost, origin: "https://other.example", site: "cross-site", want: http.StatusForbidden},
		{name: "no browser headers", method: http.MethodPost, want: http.StatusOK},
		{name: "trusted origin", method: http.MethodPost, origin: "https://dashboard.example.com", site: "cross-site", want: http.StatusOK},
		{name: "GET same origin", method: http.MethodGet, site: "same-origin", want: http.StatusOK},
		{name: "GET without browser headers", method: http.MethodGet, want: http.StatusOK},
		{name: "GET from other site", method: http.MethodGet, site: "cross-site", want: http.StatusForbidden},
		{name: "GET from other site, other case", method: http.MethodGet, path: "/API/upload", site: "cross-site", want: http.StatusForbidden},
		{name: "page opened from other site", method: http.MethodGet, path: "/", site: "cross-site", want: http.StatusOK},
		{name: "WebSocket same origin", method: http.MethodGet, origin: "http://atv:9000", headers: websocket, want: http.StatusOK},
		{name: "WebSocket from other site", method: http.MethodGet, origin: "https://other.example", headers: websocket, want: http.StatusForbidden},
		{name: "plain HTTP same origin", method: http.MethodPost, origin: "http://atv:9000", want: http.StatusOK},
		{name: "plain HTTP other site", method: http.MethodPost, origin: "http://other.example", want: http.StatusForbidden},
		{name: "plain HTTP other port", method: http.MethodPost, origin: "http://atv:8080", want: http.StatusForbidden},
		{name: "proxy drops the port", method: http.MethodPost, host: "atv", origin: "http://atv:8123", want: http.StatusOK},
		{name: "proxy replaces Host", method: http.MethodPost, host: "backend:5533", origin: "http://atv:8123", headers: map[string]string{"X-Forwarded-Host": "atv:8123"}, want: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := tt.path
			if path == "" {
				path = "/api/upload"
			}
			req := httptest.NewRequest(tt.method, path, nil)
			req.Host = "atv:9000"
			if tt.host != "" {
				req.Host = tt.host
			}
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			if tt.site != "" {
				req.Header.Set("Sec-Fetch-Site", tt.site)
			}
			for name, value := range tt.headers {
				req.Header.Set(name, value)
			}
			resp, err := server.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode != tt.want {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tt.want)
			}
		})
	}
}

func TestCheckOriginSetting(t *testing.T) {
	newTestServer(t)
	for enabled, want := range map[bool]int{false: http.StatusNotFound, true: http.StatusForbidden} {
		app.Config.Server.CheckOrigin = enabled
		server := newServer()
		setup(server)
		req := httptest.NewRequest(http.MethodPost, "/api/missing", nil)
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		resp, err := server.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("check_origin = %v: status = %d, want %d", enabled, resp.StatusCode, want)
		}
	}
}
