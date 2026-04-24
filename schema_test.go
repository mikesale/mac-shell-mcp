package main

import (
	"encoding/json"
	"testing"
)

// TestRunCommandInputSchema_ArgsIsPlainArray pins the `args` property to
// `type: "array"` (not the union `["null", "array"]` that jsonschema-go
// infers from a Go slice). The union form is valid JSON Schema but some
// MCP clients and tool-use adapters silently drop the type, which causes
// array values to be string-coerced and rejected by the server.
func TestRunCommandInputSchema_ArgsIsPlainArray(t *testing.T) {
	bs, err := json.Marshal(runCommandInputSchema())
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var got struct {
		Type       string `json:"type"`
		Properties map[string]struct {
			Type  json.RawMessage `json:"type"`
			Items *struct {
				Type string `json:"type"`
			} `json:"items"`
		} `json:"properties"`
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(bs, &got); err != nil {
		t.Fatalf("unmarshal: %v — raw: %s", err, bs)
	}

	if got.Type != "object" {
		t.Errorf("root type=%q, want %q", got.Type, "object")
	}

	args, ok := got.Properties["args"]
	if !ok {
		t.Fatalf("no args property in schema: %s", bs)
	}
	if string(args.Type) != `"array"` {
		t.Errorf(`args.type=%s, want "array" (not the ["null","array"] union)`, args.Type)
	}
	if args.Items == nil || args.Items.Type != "string" {
		t.Errorf("args.items=%+v, want items.type=string", args.Items)
	}

	cmd, ok := got.Properties["command"]
	if !ok || string(cmd.Type) != `"string"` {
		t.Errorf("command.type=%s, want \"string\"", cmd.Type)
	}

	foundRequired := false
	for _, r := range got.Required {
		if r == "command" {
			foundRequired = true
		}
	}
	if !foundRequired {
		t.Errorf("required=%v, want to include command", got.Required)
	}
}
