package jsonc

import "testing"

func TestSetNetworkAccess(t *testing.T) {
	for _, tc := range []struct {
		name, before, after string
		enabled             bool
	}{
		{"crlf missing key", "{\r\n  \"sandbox\": {\r\n    \"mode\": \"workspace-write\"\r\n  }\r\n}\r\n",
			"{\r\n  \"sandbox\": {\r\n    \"mode\": \"workspace-write\",\r\n    \"network_access\": true\r\n  }\r\n}\r\n", true},
		{"crlf missing sandbox", "{\r\n  \"version\": 1\r\n}\r\n",
			"{\r\n  \"version\": 1,\r\n  \"sandbox\": {\"network_access\": false}\r\n}\r\n", false},
		{"tab indent", "{\n\t\"sandbox\": {\n\t\t\"mode\": \"workspace-write\"\n\t}\n}\n",
			"{\n\t\"sandbox\": {\n\t\t\"mode\": \"workspace-write\",\n\t\t\"network_access\": true\n\t}\n}\n", true},
		{"empty multiline sandbox", "{\n\t\"sandbox\": {\n\t}\n}\n",
			"{\n\t\"sandbox\": {\n\t\t\"network_access\": true\n\t}\n}\n", true},
		{"nested last member", "{\n  \"sandbox\": {\n    \"mode\": \"workspace-write\"\n  },\n  \"hooks\": {\n    \"verify_command\": \"\"\n  }\n}\n",
			"{\n  \"sandbox\": {\n    \"mode\": \"workspace-write\",\n    \"network_access\": true\n  },\n  \"hooks\": {\n    \"verify_command\": \"\"\n  }\n}\n", true},
		{"trailing comma", "{\n  \"sandbox\": {\n    \"mode\": \"workspace-write\",\n  }\n}\n",
			"{\n  \"sandbox\": {\n    \"mode\": \"workspace-write\",\n    \"network_access\": true\n  }\n}\n", true},
		{"null sandbox", `{"sandbox": null}`, `{"sandbox": {"network_access": true}}`, true},
		{"case-insensitive key", `{"Sandbox": {"Network_Access": true}}`, `{"Sandbox": {"Network_Access": false}}`, false},
		{"last duplicate wins", `{"sandbox": {"network_access": true, "network_access": false}}`,
			`{"sandbox": {"network_access": true, "network_access": true}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SetNetworkAccess([]byte(tc.before), tc.enabled)
			if err != nil || string(got) != tc.after {
				t.Fatalf("SetNetworkAccess = %q (%v), want %q", got, err, tc.after)
			}
		})
	}
	for _, input := range []string{`[]`, `{"sandbox": "on"}`, `{"sandbox": {`, `{} /* open`} {
		if got, err := SetNetworkAccess([]byte(input), true); err == nil {
			t.Fatalf("SetNetworkAccess(%q) = %q, want error", input, got)
		}
	}
}
