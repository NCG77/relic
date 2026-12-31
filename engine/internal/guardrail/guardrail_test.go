package guardrail

import (
	"errors"
	"strings"
	"testing"
)

func TestScanWellKnownPatterns(t *testing.T) {
	// Construct synthetic test tokens via concatenation so repository secret scanners
	// do not mistake unit test fixtures for real credentials.
	cases := []struct {
		name           string
		input          string
		wantRuleID     string
		forbiddenExact string
	}{
		{
			name:           "GitHub classic PAT ghp_",
			input:          "Use token " + "ghp_" + "9xK2mP4qR7sT1vW3yZ5bC8dF0gH2jL4nM6pQ" + " for CI",
			wantRuleID:     "github-token",
			forbiddenExact: "9xK2mP4qR7sT1vW3yZ5bC8dF0gH2jL4nM6pQ",
		},
		{
			name:           "GitHub OAuth token gho_",
			input:          "oauth=" + "gho_" + "Aa1Bb2Cc3Dd4Ee5Ff6Gg7Hh8Ii9Jj0Kk1Ll2",
			wantRuleID:     "github-token",
			forbiddenExact: "Aa1Bb2Cc3Dd4Ee5Ff6Gg7Hh8Ii9Jj0Kk1Ll2",
		},
		{
			name:           "GitHub fine-grained PAT",
			input:          "token: " + "github_pat_" + "11ABCDEFG0123456789_xyz9876543210ABCDEFGH",
			wantRuleID:     "github-fine-grained-pat",
			forbiddenExact: "11ABCDEFG0123456789_xyz9876543210ABCDEFGH",
		},
		{
			name:           "AWS Access Key ID",
			input:          "AWS_ACCESS_KEY_ID=" + "AKIA" + "IOSFODNN7EXAMPLE",
			wantRuleID:     "aws-access-key-id",
			forbiddenExact: "IOSFODNN7EXAMPLE",
		},
		{
			name:           "Anthropic API key",
			input:          "ANTHROPIC_API_KEY=" + "sk-ant-" + "api03-AbCdEfGhIjKlMnOpQrStUvWxYz0123456789",
			wantRuleID:     "anthropic-api-key",
			forbiddenExact: "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789",
		},
		{
			name:           "OpenAI API key",
			input:          "OPENAI_API_KEY=" + "sk-proj-" + "XyZ9876543210aBcDeFgHiJkLmNoPqRsTuVw",
			wantRuleID:     "openai-api-key",
			forbiddenExact: "XyZ9876543210aBcDeFgHiJkLmNoPqRsTuVw",
		},
		{
			name:           "Slack bot token",
			input:          "SLACK_BOT_TOKEN=" + "xoxb-" + "123456789012-1234567890123-aBcDeFgHiJkLmNoPqRsTuVwX",
			wantRuleID:     "slack-token",
			forbiddenExact: "aBcDeFgHiJkLmNoPqRsTuVwX",
		},
		{
			name:           "Google API key",
			input:          "GOOGLE_API_KEY=" + "AIza" + "SyDaBcDeFgHiJkLmNoPqRsTuVwXyZ0123456789",
			wantRuleID:     "google-api-key",
			forbiddenExact: "SyDaBcDeFgHiJkLmNoPqRsTuVwXyZ0123456789",
		},
		{
			name:           "Stripe live secret key",
			input:          "STRIPE_KEY=" + "sk_live_" + "51AbCdEfGhIjKlMnOpQrStUvWxYz012345",
			wantRuleID:     "stripe-live-key",
			forbiddenExact: "51AbCdEfGhIjKlMnOpQrStUvWxYz012345",
		},
		{
			name:           "Stripe live restricted key",
			input:          "STRIPE_RK=" + "rk_live_" + "99ZzYyXxWwVvUuTtSsRrQqPpOoNnMmLlKk",
			wantRuleID:     "stripe-live-key",
			forbiddenExact: "99ZzYyXxWwVvUuTtSsRrQqPpOoNnMmLlKk",
		},
		{
			name:           "Private key PEM header",
			input:          "-----BEGIN " + "RSA PRIVATE KEY-----",
			wantRuleID:     "private-key-pem",
			forbiddenExact: "RSA PRIVATE KEY",
		},
		{
			name:           "OpenSSH private key PEM header",
			input:          "-----BEGIN " + "OPENSSH PRIVATE KEY-----",
			wantRuleID:     "private-key-pem",
			forbiddenExact: "OPENSSH PRIVATE KEY",
		},
		{
			name:           "Authorization Bearer header",
			input:          "Authorization: Bearer " + "mF_9.B5f-4.1JqM8kL2pQ5rT8vW1xY",
			wantRuleID:     "auth-bearer-header",
			forbiddenExact: "mF_9.B5f-4.1JqM8kL2pQ5rT8vW1xY",
		},
		{
			name:           "Authorization Basic header",
			input:          "Authorization: Basic " + "YWxpY2U6c3VwZXJzZWNyZXQ=",
			wantRuleID:     "auth-basic-header",
			forbiddenExact: "YWxpY2U6c3VwZXJzZWNyZXQ=",
		},
		{
			name:           "Standalone Basic auth credentials",
			input:          "Use Basic " + "YWxpY2U6c3VwZXJzZWNyZXQ=" + " to call staging",
			wantRuleID:     "basic-credentials",
			forbiddenExact: "YWxpY2U6c3VwZXJzZWNyZXQ=",
		},
		{
			name:           "Postgres connection string with password",
			input:          "DATABASE_URL=" + "postgres://admin:S3cr3tDbP@ss!@db.internal:5432/prod",
			wantRuleID:     "connection-string-password",
			forbiddenExact: "S3cr3tDbP",
		},
		{
			name:           "MongoDB SRV connection string with password",
			input:          "mongodb+srv://svc_user:" + "MyM0ng0P4ssw0rd" + "@cluster0.example.net/app",
			wantRuleID:     "connection-string-password",
			forbiddenExact: "MyM0ng0P4ssw0rd",
		},
		{
			name:           "JWT token",
			input:          "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9." + "eyJzdWIiOiIxMjM0NTY3ODkwIiwibmFtZSI6IkpvaG4ifQ." + "SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c",
			wantRuleID:     "jwt-token",
			forbiddenExact: "SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c",
		},
		{
			name:           "Context-labeled SSN",
			input:          "Customer SSN: " + "123-45-6789",
			wantRuleID:     "pii-ssn",
			forbiddenExact: "123-45-6789",
		},
		{
			name:           "Luhn-valid payment card",
			input:          "Test card " + "4532-0151-1283-0366" + " on checkout",
			wantRuleID:     "pii-payment-card",
			forbiddenExact: "0151-1283-0366",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			findings := Scan(tc.input)
			if len(findings) == 0 {
				t.Fatalf("expected finding %q for input %q, got none", tc.wantRuleID, tc.input)
			}
			matched := false
			for _, f := range findings {
				if f.RuleID == tc.wantRuleID {
					matched = true
				}
				if tc.forbiddenExact != "" && strings.Contains(f.Snippet, tc.forbiddenExact) {
					t.Errorf("snippet leaked secret material: %q contains %q", f.Snippet, tc.forbiddenExact)
				}
			}
			if !matched {
				t.Errorf("expected rule %q, got findings: %+v", tc.wantRuleID, findings)
			}

			err := Check(tc.input)
			var guardErr *Error
			if !errors.As(err, &guardErr) {
				t.Fatalf("expected *guardrail.Error, got %T: %v", err, err)
			}
			if tc.forbiddenExact != "" && strings.Contains(err.Error(), tc.forbiddenExact) {
				t.Errorf("error string leaked secret material: %q contains %q", err.Error(), tc.forbiddenExact)
			}
			if !strings.Contains(err.Error(), "--allow-secrets") {
				t.Errorf("expected --allow-secrets override hint in error: %s", err.Error())
			}
		})
	}
}

func TestScanHighEntropyAssignments(t *testing.T) {
	positives := []struct {
		name           string
		input          string
		forbiddenExact string
	}{
		{
			name:           "api_key mixed-case alnum",
			input:          `api_key="aB3dE5fG7hI9jK1lM3nO5pQ7"`,
			forbiddenExact: "aB3dE5fG7hI9jK1lM3nO5pQ7",
		},
		{
			name:           "token with symbols",
			input:          `auth_token = "K9$mP2@xL7#nQ4!vR8&wT1z"`,
			forbiddenExact: "K9$mP2@xL7#nQ4!vR8&wT1z",
		},
		{
			name:           "password unquoted high entropy",
			input:          `db_password=Tr0ub4dor&3xK9mQ2vZ8`,
			forbiddenExact: "Tr0ub4dor&3xK9mQ2vZ8",
		},
		{
			name:           "secret 32-char hex",
			input:          `webhook_secret: 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08`,
			forbiddenExact: "884c7d659a2feaa0c55ad015",
		},
		{
			name:           "go walrus assignment",
			input:          `clientSecret := "Zx9Cv8Bn7Mk6Lp5Oq4Wr3Et2"`,
			forbiddenExact: "Zx9Cv8Bn7Mk6Lp5Oq4Wr3Et2",
		},
	}

	for _, tc := range positives {
		t.Run(tc.name, func(t *testing.T) {
			findings := Scan(tc.input)
			if len(findings) != 1 {
				t.Fatalf("expected 1 finding, got %d: %+v", len(findings), findings)
			}
			if findings[0].RuleID != "high-entropy-secret" {
				t.Errorf("expected rule high-entropy-secret, got %q", findings[0].RuleID)
			}
			if strings.Contains(findings[0].Snippet, tc.forbiddenExact) {
				t.Errorf("snippet leaked secret value: %q", findings[0].Snippet)
			}
		})
	}
}

func TestScanNoDuplicateOverlapForPrefixedKeyInKV(t *testing.T) {
	input := `GITHUB_TOKEN="` + "ghp_" + "9xK2mP4qR7sT1vW3yZ5bC8dF0gH2jL4nM6pQ" + `"`
	findings := Scan(input)
	if len(findings) != 1 {
		t.Fatalf("expected 1 deduplicated finding, got %d: %+v", len(findings), findings)
	}
	if findings[0].RuleID != "github-token" {
		t.Errorf("expected specific github-token rule, got %q", findings[0].RuleID)
	}
}

func TestScanFalsePositiveResistance(t *testing.T) {
	cleanInputs := []struct {
		name  string
		input string
	}{
		{
			name:  "normal coding style rule",
			input: "Prefer early returns over deeply nested conditionals and wrap errors with %w.",
		},
		{
			name:  "markdown with links and commit SHA",
			input: "Fixed regression from commit 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b in https://github.com/NCG77/relic/pull/42.",
		},
		{
			name:  "file paths assigned to token-like vars",
			input: "private_key=/etc/ssl/private/server.pem\ntoken_path=./internal/auth/token_store.go",
		},
		{
			name:  "URL assigned to dsn or token endpoint",
			input: "token_endpoint=https://oauth2.googleapis.com/token\ndsn=https://docs.example.com/database-setup",
		},
		{
			name:  "connection string with template placeholder",
			input: "DATABASE_URL=postgres://user:${DB_PASSWORD}@localhost:5432/mydb\nREDIS_URL=redis://default:<password>@localhost:6379/0",
		},
		{
			name:  "placeholder api_key values",
			input: `api_key="your_api_key_here"` + "\n" + `token="${GITHUB_TOKEN}"` + "\n" + `secret="replace_with_real_secret_value"`,
		},
		{
			name:  "snake_case identifier in secret var",
			input: `auth_token=default_local_session_cookie_name`,
		},
		{
			name:  "prose mentioning Bearer and Basic auth",
			input: "Always validate Authorization headers for Bearer tokens and avoid Basic authentication over plain HTTP.",
		},
		{
			name:  "non-Luhn 16-digit tracking number",
			input: "Order reference 4532-0151-1283-0367 shipped yesterday.",
		},
		{
			name:  "Go code snippet",
			input: "```go\nfunc loadToken(env string) string {\n    return os.Getenv(\"RELIC_API_TOKEN\")\n}\n```",
		},
		{
			name:  "repeated characters placeholder",
			input: `api_key="xxxxxxxxxxxxxxxxxxxxxxxx"`,
		},
		{
			name:  "short password in prose",
			input: "Set password=dev for local docker compose.",
		},
	}

	for _, tc := range cleanInputs {
		t.Run(tc.name, func(t *testing.T) {
			if findings := Scan(tc.input); len(findings) > 0 {
				t.Errorf("unexpected false positive(s) for %q: %+v", tc.input, findings)
			}
		})
	}
}

func TestRedactToken(t *testing.T) {
	if got := RedactToken("short"); got != "[REDACTED]" {
		t.Errorf("expected [REDACTED] for short token, got %q", got)
	}
	secret := "ghp_1234567890abcdef1234567890abcdef1234"
	got := RedactToken(secret)
	if got != "ghp_...[REDACTED]" {
		t.Errorf("expected ghp_...[REDACTED], got %q", got)
	}
	if strings.Contains(got, "1234567890") {
		t.Errorf("redacted token leaked secret payload: %q", got)
	}
}

func TestShannonEntropy(t *testing.T) {
	if e := ShannonEntropy(""); e != 0 {
		t.Errorf("expected 0 entropy for empty string, got %f", e)
	}
	if e := ShannonEntropy("aaaaaaaaaaaa"); e != 0 {
		t.Errorf("expected 0 entropy for uniform string, got %f", e)
	}
	if e := ShannonEntropy("aB3$kL9mN2pQ5rT8vW1xY4z"); e < 4.0 {
		t.Errorf("expected high entropy >= 4.0 for random-looking token, got %f", e)
	}
}
