package tools

import (
	"context"
	"slices"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Register panics when the SDK cannot build a JSON schema for a tool's input
// or output type, and that would stop the server from starting with MCP on.
// Register every tool and list them through a client session.
func TestRegisterListsEveryTool(t *testing.T) {
	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "atvloadly-mcp", Version: "test"}, nil)
	Register(server)

	ctx := context.Background()
	clientTransport, serverTransport := sdkmcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer func() { _ = serverSession.Close() }()

	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test", Version: "test"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer func() { _ = session.Close() }()

	res, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}

	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		if schema, ok := tool.InputSchema.(map[string]any); !ok || schema["type"] != "object" {
			t.Errorf("%s: input schema is %v, want an object schema", tool.Name, tool.InputSchema)
		}
		if tool.OutputSchema == nil {
			continue
		}
		if schema, ok := tool.OutputSchema.(map[string]any); !ok || schema["type"] != "object" {
			t.Errorf("%s: output schema is %v, want an object schema", tool.Name, tool.OutputSchema)
		}
	}
	slices.Sort(names)
	want := []string{
		"get_account_list",
		"get_app_list",
		"get_device_list",
		"get_install_status",
		"get_refresh_status",
		"install_app",
		"refresh_app",
	}
	if !slices.Equal(names, want) {
		t.Errorf("tools = %v, want %v", names, want)
	}
}
