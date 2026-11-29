package scan

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/model"
)

func TestDetectionAndMasking(t *testing.T) {
	user := "example-" + "resident"
	home := "/custom/" + "local-resident"
	d := newDetector(UserIdentity(home, func(name string) string {
		return map[string]string{"USER": user, "USERNAME": "ab", "HOME": "/other/" + "private-resident"}[name]
	}))
	tests := []struct {
		value, rule string
	}{
		{"-----" + "BEGIN RSA PRIVATE KEY" + "-----", model.RulePrivateKey},
		{"-----" + "BEGIN EC PRIVATE KEY" + "-----", model.RulePrivateKey},
		{"-----" + "BEGIN OPENSSH PRIVATE KEY" + "-----", model.RulePrivateKey},
		{"-----" + "BEGIN PRIVATE KEY" + "-----", model.RulePrivateKey},
		{"-----" + "BEGIN PGP PRIVATE KEY BLOCK" + "-----", model.RulePrivateKey},
		{"-----BEGIN PUBLIC KEY-----", ""},
		{"AK" + "IA" + strings.Repeat("A", 16), model.RuleAPIKey},
		{"AK" + "IA" + strings.Repeat("A", 17), ""},
		{"git" + "hub_pat_" + strings.Repeat("a", 22), model.RuleAPIKey},
		{"git" + "hub_pat_" + strings.Repeat("a", 21), ""},
		{"sk" + "-ant-" + strings.Repeat("a", 20), model.RuleAPIKey},
		{"sk" + "-ant-" + strings.Repeat("a", 19), ""},
		{"sk" + "-proj-" + strings.Repeat("a", 20), model.RuleAPIKey},
		{"sk" + "-" + strings.Repeat("a", 19), ""},
		{"AI" + "za" + strings.Repeat("a", 35), model.RuleAPIKey},
		{"AI" + "za" + strings.Repeat("a", 34), ""},
		{"hooks.slack.com/" + "services/T123/B456/abcdefgh", model.RuleWebhookURL},
		{"hooks.slack.com/" + "services/T…/B…/…", ""},
		{"discord.com/api/" + "webhooks/12345/aBc_dEf-0123", model.RuleWebhookURL},
		{"discordapp.com/api/" + "webhooks/12345/aBc_dEf-0123", model.RuleWebhookURL},
		{"discord.com/api/" + "webhooks/12345/", ""},
		{"name" + "@mail.project.dev", model.RuleEmail},
		{"r@sub.example.org", ""},
		{"r@example.com", ""},
		{"r@sub.example.net", ""},
		{"r@site.example", ""},
		{"r@site.test", ""},
		{"r@site.invalid", ""},
		{"r@site.localhost", ""},
		{"r@users.noreply.github.com", ""},
		{"noreply" + "@mail.project.dev", ""},
		{"C:\\" + "Users\\" + user, model.RuleHomePath},
		{"c:/USERS/" + user, model.RuleHomePath},
		{"/mnt/c/Users/" + user, model.RuleHomePath},
		{"/home/" + user, model.RuleHomePath},
		{"/Users/" + user, model.RuleHomePath},
		{home, model.RuleHomePath},
		{"/other/" + "private-resident", model.RuleHomePath},
		{"/home/" + "ab", model.RuleHomePath},
		{"/home/" + "abc", ""},
		{"C:/Users/" + user + "-other", ""},
		{"ab", ""},
	}
	for _, kind := range "posu" {
		prefix := "gh" + string(kind) + "_"
		tests = append(tests, struct{ value, rule string }{prefix + strings.Repeat("a", 36), model.RuleAPIKey},
			struct{ value, rule string }{prefix + strings.Repeat("a", 35), ""})
	}
	for _, kind := range "abprs" {
		prefix := "xox" + string(kind) + "-"
		tests = append(tests, struct{ value, rule string }{prefix + "1234-abcdef01234", model.RuleAPIKey},
			struct{ value, rule string }{prefix, ""})
	}
	for i, tt := range tests {
		s := scanState{detector: d}
		s.line("fixture.txt", 4, "", "value: "+tt.value)
		if tt.rule == "" {
			if len(s.result.Findings) != 0 {
				t.Errorf("case %d: got unexpected findings %+v", i, s.result)
			}
			continue
		}
		if len(s.result.Findings) != 1 || s.result.Findings[0].Rule != tt.rule ||
			s.result.Findings[0].Path != "fixture.txt" || s.result.Findings[0].Line != 4 {
			t.Fatalf("case %d: want %s, got %+v", i, tt.rule, s.result)
		}
		output, err := json.Marshal(s.result)
		var human bytes.Buffer
		if err != nil || s.result.Write(&human) != nil || bytes.Contains(output, []byte(tt.value)) || strings.Contains(human.String(), tt.value) {
			t.Fatalf("case %d: expected redacted output", i)
		}
	}
}

func TestSecretFileAndAllowances(t *testing.T) {
	for _, name := range []string{".env", "d/.env.local", "d/key.pem", "x.key", "x.pfx", "x.p12", "id_rsa", "id_ed25519", "id_ecdsa"} {
		if !secretName(name) {
			t.Errorf("expected sensitive file: %s", name)
		}
	}
	for _, name := range []string{".env.example", ".env.sample", ".env.template", "id_rsa.pub", "id_ed25519.pub", "id_ecdsa.pub", "key.pem.md"} {
		if secretName(name) {
			t.Errorf("unexpected sensitive file: %s", name)
		}
	}

	key := "gh" + "p_" + strings.Repeat("A", 36)
	address := "allowed" + "@mail.project.dev"
	other := "another" + "@mail.project.dev"
	home := "/home/" + "sample-resident"
	private := "-----" + "BEGIN PRIVATE KEY" + "-----"
	s := scanState{
		detector: newDetector(Identity{Homes: []string{home}}),
		allow: []model.ScanAllowance{
			{Rule: model.RuleEmail, Value: address},
			{Rule: model.RuleAPIKey, Path: "testdata/*.txt"},
			{Rule: model.RuleHomePath, Value: home, Path: "testdata/*.txt"},
			{Rule: model.RulePrivateKey, Value: private},
		},
	}
	s.line("testdata/test.txt", 1, "", key+" "+address+" "+home+" "+private)
	s.line("other.txt", 1, "", key+" "+other+" reifu:allow-secret")
	s.line("other.txt", 2, "", home)
	s.line("other.txt", 3, "", address+"x")
	if s.result.Errors != 2 || s.result.Warnings != 1 || s.result.Findings[0].Rule != model.RuleAPIKey ||
		s.result.Findings[1].Rule != model.RuleHomePath || s.result.Findings[2].Rule != model.RuleEmail {
		t.Fatalf("unexpected findings %+v", s.result)
	}

	for _, setting := range []model.ScanAllowance{
		{Path: "*.txt"},
		{Rule: model.RulePrivateKey, Path: "test.txt"},
		{Rule: model.RuleHomePath, Path: "test.txt"},
		{Rule: model.RuleScanConfigChanged, Value: "test"},
		{Rule: model.RuleEmail, Path: "../*.txt"},
		{Rule: model.RuleEmail, Path: "bad["},
		{Rule: model.RuleEmail},
	} {
		if err := (model.ScanConfig{Allow: []model.ScanAllowance{setting}}).Validate(); err == nil {
			t.Fatalf("invalid setting accepted: %+v", setting)
		}
	}
}
