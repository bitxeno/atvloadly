package app

import "testing"

// TestMCPEnabledByDefault verifies the MCP endpoint stays on, without a token,
// when the config file does not mention it.
func TestMCPEnabledByDefault(t *testing.T) {
	path := writeConfig(t, "server:\n  work_dir: /tmp\n")
	if _, err := InitConfig(path, false); err != nil {
		t.Fatalf("InitConfig: %v", err)
	}
	if !Config.MCP.Enabled || !MCPEnabled() {
		t.Fatal("MCP should be enabled by default")
	}
	if MCPToken() != "" {
		t.Fatalf("MCP token = %q, want empty by default", MCPToken())
	}
}

// TestMCPConfiguredByFile verifies mcp.enabled and mcp.token are read from the
// config file.
func TestMCPConfiguredByFile(t *testing.T) {
	path := writeConfig(t, "mcp:\n  enabled: false\n  token: from-file\nserver:\n  work_dir: /tmp\n")
	if _, err := InitConfig(path, false); err != nil {
		t.Fatalf("InitConfig: %v", err)
	}
	if Config.MCP.Enabled || MCPEnabled() {
		t.Fatal("mcp.enabled: false should disable the endpoint")
	}
	if MCPToken() != "from-file" {
		t.Fatalf("MCP token = %q, want %q", MCPToken(), "from-file")
	}
}

// TestMCPEnvOverridesConfig verifies MCP_ENABLED and MCP_TOKEN override the
// config file values.
func TestMCPEnvOverridesConfig(t *testing.T) {
	t.Setenv("MCP_ENABLED", "true")
	t.Setenv("MCP_TOKEN", "from-env")
	path := writeConfig(t, "mcp:\n  enabled: false\n  token: from-file\nserver:\n  work_dir: /tmp\n")
	if _, err := InitConfig(path, false); err != nil {
		t.Fatalf("InitConfig: %v", err)
	}
	if !Config.MCP.Enabled {
		t.Fatal("MCP_ENABLED=true should override mcp.enabled: false")
	}
	if MCPToken() != "from-env" {
		t.Fatalf("MCP token = %q, want %q", MCPToken(), "from-env")
	}
}

// TestMCPInvalidEnvIgnored verifies an unparseable MCP_ENABLED keeps the
// configured value.
func TestMCPInvalidEnvIgnored(t *testing.T) {
	t.Setenv("MCP_ENABLED", "not-a-bool")
	path := writeConfig(t, "mcp:\n  enabled: false\nserver:\n  work_dir: /tmp\n")
	if _, err := InitConfig(path, false); err != nil {
		t.Fatalf("InitConfig: %v", err)
	}
	if Config.MCP.Enabled {
		t.Fatal("invalid MCP_ENABLED should keep the configured value")
	}
}
