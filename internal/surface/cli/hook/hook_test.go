package hook

import (
	"encoding/json"
	"testing"
)

func decide(t *testing.T, payload string) (decision, reason string) {
	t.Helper()
	out := Decide([]byte(payload), policy("mgr-"))
	if out == nil {
		return "", ""
	}
	var v struct {
		HookSpecificOutput struct {
			HookEventName            string `json:"hookEventName"`
			PermissionDecision       string `json:"permissionDecision"`
			PermissionDecisionReason string `json:"permissionDecisionReason"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatalf("output %q is not JSON: %v", out, err)
	}
	if v.HookSpecificOutput.HookEventName != "PreToolUse" {
		t.Fatalf("hookEventName = %q", v.HookSpecificOutput.HookEventName)
	}
	return v.HookSpecificOutput.PermissionDecision, v.HookSpecificOutput.PermissionDecisionReason
}

func TestDecide(t *testing.T) {
	cases := []struct {
		name, payload, want string
	}{
		{"pass prints nothing", `{"tool_name":"Bash","tool_input":{"command":"rex ls"}}`, ""},
		{"ask", `{"tool_name":"Bash","tool_input":{"command":"rex rm ab12 -force"}}`, "ask"},
		{"deny", `{"tool_name":"Bash","tool_input":{"command":"rex daemon stop"}}`, "deny"},
		{"other tools pass", `{"tool_name":"Read","tool_input":{"file_path":"/tmp/x"}}`, ""},
		{"bad json asks", `{"tool_name":`, "ask"},
		{"bash without command passes", `{"tool_name":"Bash","tool_input":{}}`, ""},
	}
	for _, tc := range cases {
		got, reason := decide(t, tc.payload)
		if got != tc.want {
			t.Errorf("%s: decision %q (%s), want %q", tc.name, got, reason, tc.want)
		}
		if got != "" && reason == "" {
			t.Errorf("%s: empty reason", tc.name)
		}
	}
}
