package app

import (
	"slices"
	"testing"
)

func TestCheckOriginIsOffByDefault(t *testing.T) {
	path := writeConfig(t, "server:\n  work_dir: /tmp\n")
	if _, err := InitConfig(path, false); err != nil {
		t.Fatalf("InitConfig: %v", err)
	}
	if Config.Server.CheckOrigin {
		t.Fatal("check_origin should be off by default")
	}
}

func TestCheckOriginFromConfig(t *testing.T) {
	path := writeConfig(t, "server:\n  check_origin: true\n  trusted_origins:\n    - https://dashboard.example.com\n    - http://10.0.0.5:8080\n")
	if _, err := InitConfig(path, false); err != nil {
		t.Fatalf("InitConfig: %v", err)
	}
	want := []string{"https://dashboard.example.com", "http://10.0.0.5:8080"}
	if got := Config.Server.TrustedOrigins; !Config.Server.CheckOrigin || !slices.Equal(got, want) {
		t.Fatalf("check_origin = %v, trusted_origins = %v", Config.Server.CheckOrigin, got)
	}
}

func TestCheckOriginFromEnvironment(t *testing.T) {
	t.Setenv("CHECK_ORIGIN", "true")
	path := writeConfig(t, "server:\n  work_dir: /tmp\n")
	if _, err := InitConfig(path, false); err != nil {
		t.Fatalf("InitConfig: %v", err)
	}
	if !Config.Server.CheckOrigin {
		t.Fatal("CHECK_ORIGIN=true should turn the check on")
	}
}
