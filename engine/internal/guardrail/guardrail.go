package guardrail

import (
	"encoding/base64"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// Finding describes a single secret or sensitive PII match detected in content.
type Finding struct {
	RuleID      string
	Description string
	Snippet     string
	Line        int
}

// Error is returned when content is blocked by the secret and PII guardrail.
type Error struct {
	Findings []Finding
}

// Error formats all findings with safely redacted snippets (never echoing raw secrets).
func (e *Error) Error() string {
	if e == nil || len(e.Findings) == 0 {
		return "content blocked by secret/PII guardrail"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "blocked write: detected %d potential secret or PII finding(s):", len(e.Findings))
	for _, f := range e.Findings {
		if f.Line > 0 {
			fmt.Fprintf(&b, "\n  - [line %d] %s (%s)", f.Line, f.Description, f.Snippet)
		} else {
			fmt.Fprintf(&b, "\n  - %s (%s)", f.Description, f.Snippet)
		}
	}
	b.WriteString("\nRemove or redact the sensitive value, or pass --allow-secrets to override a false positive.")
	return b.String()
}

type patternRule struct {
	id          string
	description string
	re          *regexp.Regexp
	prefilter   func(line string) bool
	redact      func(full string, submatches []string) string
	validate    func(full string, submatches []string) bool
}

type span struct {
	start int
	end   int
}

var (
	// Ordered from most specific to most general so overlapping generic rules can be suppressed.
	patternRules = []patternRule{
		{
			id:          "private-key-pem",
			description: "Private key PEM header",
			re:          regexp.MustCompile(`-----BEGIN (?:[A-Z0-9 ]+ )?PRIVATE KEY-----`),
			prefilter:   func(line string) bool { return strings.Contains(line, "PRIVATE KEY-----") },
			redact: func(full string, _ []string) string {
				return "-----BEGIN ... PRIVATE KEY-----"
			},
		},
		{
			id:          "github-fine-grained-pat",
			description: "GitHub fine-grained personal access token",
			re:          regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{22,255}\b`),
			prefilter:   func(line string) bool { return strings.Contains(line, "github_pat_") },
			redact:      redactWholeToken,
		},
		{
			id:          "github-token",
			description: "GitHub access token",
			re:          regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{20,255}\b`),
			prefilter:   func(line string) bool { return strings.Contains(line, "gh") && strings.Contains(line, "_") },
			redact:      redactWholeToken,
		},
		{
			id:          "aws-access-key-id",
			description: "AWS access key ID",
			re:          regexp.MustCompile(`\b(?:AKIA|ASIA|ABIA|ACCA)[0-9A-Z]{16}\b`),
			prefilter: func(line string) bool {
				return strings.Contains(line, "AKIA") || strings.Contains(line, "ASIA") || strings.Contains(line, "ABIA") || strings.Contains(line, "ACCA")
			},
			redact: redactWholeToken,
		},
		{
			id:          "anthropic-api-key",
			description: "Anthropic API key",
			re:          regexp.MustCompile(`\bsk-ant-(?:api\d{2}-)?[A-Za-z0-9_-]{20,}\b`),
			prefilter:   func(line string) bool { return strings.Contains(line, "sk-ant-") },
			redact:      redactWholeToken,
		},
		{
			id:          "openai-api-key",
			description: "OpenAI API key",
			re:          regexp.MustCompile(`\bsk-(?:proj-|svcacct-|admin-)?[A-Za-z0-9_-]{20,}\b`),
			prefilter:   func(line string) bool { return strings.Contains(line, "sk-") },
			redact:      redactWholeToken,
			validate: func(full string, _ []string) bool {
				return !strings.HasPrefix(full, "sk-ant-") && !isObviousPlaceholder(full)
			},
		},
		{
			id:          "slack-token",
			description: "Slack token",
			re:          regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`),
			prefilter:   func(line string) bool { return strings.Contains(line, "xox") },
			redact:      redactWholeToken,
		},
		{
			id:          "google-api-key",
			description: "Google API key",
			re:          regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{30,45}\b`),
			prefilter:   func(line string) bool { return strings.Contains(line, "AIza") },
			redact:      redactWholeToken,
		},
		{
			id:          "stripe-live-key",
			description: "Stripe live API key",
			re:          regexp.MustCompile(`\b(?:sk|rk)_live_[0-9A-Za-z]{16,}\b`),
			prefilter:   func(line string) bool { return strings.Contains(line, "_live_") },
			redact:      redactWholeToken,
		},
		{
			id:          "connection-string-password",
			description: "Connection string with embedded password",
			re:          regexp.MustCompile(`\b((?:postgres(?:ql)?|mysql|mariadb|mongodb(?:\+srv)?|redis|rediss|amqp|amqps|mssql|sqlserver|cockroachdb|clickhouse|https?|ftp|sftp)://[^/\s:@]+):([^/\s@]{3,})@([^\s/]+)`),
			prefilter:   func(line string) bool { return strings.Contains(line, "://") && strings.Contains(line, "@") },
			validate: func(_ string, sub []string) bool {
				if len(sub) < 4 {
					return false
				}
				pass := sub[2]
				return !isTemplatePlaceholder(pass)
			},
			redact: func(_ string, sub []string) string {
				if len(sub) < 4 {
					return "[REDACTED connection string]"
				}
				return sub[1] + ":[REDACTED]@" + sub[3]
			},
		},
		{
			id:          "jwt-token",
			description: "JSON Web Token (JWT)",
			re:          regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`),
			prefilter:   func(line string) bool { return strings.Contains(line, "eyJ") },
			redact:      redactWholeToken,
		},
		{
			id:          "auth-bearer-header",
			description: "Bearer authorization header",
			re:          regexp.MustCompile(`(?i)\bAuthorization\s*:\s*Bearer\s+([A-Za-z0-9._~+/=-]{16,})`),
			prefilter:   func(line string) bool { return strings.Contains(line, ":") },
			validate: func(_ string, sub []string) bool {
				if len(sub) < 2 {
					return false
				}
				return !isObviousPlaceholder(sub[1])
			},
			redact: func(_ string, sub []string) string {
				if len(sub) < 2 {
					return "Authorization: Bearer [REDACTED]"
				}
				return "Authorization: Bearer " + RedactToken(sub[1])
			},
		},
		{
			id:          "auth-basic-header",
			description: "Basic authorization header",
			re:          regexp.MustCompile(`(?i)\bAuthorization\s*:\s*Basic\s+([A-Za-z0-9+/]{8,}={0,2})`),
			prefilter:   func(line string) bool { return strings.Contains(line, ":") },
			validate: func(_ string, sub []string) bool {
				if len(sub) < 2 {
					return false
				}
				return !isObviousPlaceholder(sub[1])
			},
			redact: func(_ string, sub []string) string {
				if len(sub) < 2 {
					return "Authorization: Basic [REDACTED]"
				}
				return "Authorization: Basic " + RedactToken(sub[1])
			},
		},
		{
			id:          "bearer-token",
			description: "Bearer auth token",
			re:          regexp.MustCompile(`\bBearer\s+([A-Za-z0-9._~+/=-]{20,})\b`),
			prefilter:   func(line string) bool { return strings.Contains(line, "Bearer") },
			validate: func(_ string, sub []string) bool {
				if len(sub) < 2 {
					return false
				}
				tok := sub[1]
				if isObviousPlaceholder(tok) {
					return false
				}
				return charClasses(tok) >= 2
			},
			redact: func(_ string, sub []string) string {
				if len(sub) < 2 {
					return "Bearer [REDACTED]"
				}
				return "Bearer " + RedactToken(sub[1])
			},
		},
		{
			id:          "basic-credentials",
			description: "Basic auth credentials",
			re:          regexp.MustCompile(`\bBasic\s+([A-Za-z0-9+/]{12,}={0,2})\b`),
			prefilter:   func(line string) bool { return strings.Contains(line, "Basic") },
			validate: func(_ string, sub []string) bool {
				if len(sub) < 2 {
					return false
				}
				return isEncodedBasicCredentials(sub[1])
			},
			redact: func(_ string, sub []string) string {
				if len(sub) < 2 {
					return "Basic [REDACTED]"
				}
				return "Basic " + RedactToken(sub[1])
			},
		},
		{
			id:          "pii-ssn",
			description: "US Social Security Number (PII)",
			re:          regexp.MustCompile(`(?i)\b(ssn|social[_\s-]?security(?:\s+number)?)\b\s*[:=]\s*(\d{3}-\d{2}-\d{4})\b`),
			prefilter:   func(line string) bool { return strings.Contains(line, "-") && strings.ContainsAny(line, ":=") },
			validate: func(_ string, sub []string) bool {
				if len(sub) < 3 {
					return false
				}
				return isValidSSN(sub[2])
			},
			redact: func(_ string, sub []string) string {
				if len(sub) < 2 {
					return "ssn=[REDACTED]"
				}
				return sub[1] + "=[REDACTED]"
			},
		},
		{
			id:          "pii-payment-card",
			description: "Payment card number (PII)",
			re:          regexp.MustCompile(`(?:^|[^0-9])((?:4\d{3}|5[1-5]\d{2}|3[47]\d{2}|6(?:011|5\d{2}))(?:[ -]?\d{4}){2,3})(?:[^0-9]|$)`),
			prefilter:   func(line string) bool { return hasAtLeastDigits(line, 15) },
			validate: func(_ string, sub []string) bool {
				if len(sub) < 2 {
					return false
				}
				digits := onlyDigits(sub[1])
				if len(digits) != 15 && len(digits) != 16 {
					return false
				}
				if len(digits) == 15 && !strings.HasPrefix(digits, "34") && !strings.HasPrefix(digits, "37") {
					return false
				}
				return luhnValid(digits)
			},
			redact: func(_ string, sub []string) string {
				if len(sub) < 2 {
					return "[REDACTED card]"
				}
				digits := onlyDigits(sub[1])
				if len(digits) >= 4 {
					return digits[:4] + "-****-****-[REDACTED]"
				}
				return "[REDACTED card]"
			},
		},
	}

	// Key/value secret assignment detector for high-entropy tokens.
	kvSecretRe = regexp.MustCompile(`(?i)\b([A-Z0-9_.-]{0,40}(?:api[_-]?key|apikey|access[_-]?key|secret[_-]?key|client[_-]?secret|auth[_-]?token|access[_-]?token|refresh[_-]?token|private[_-]?key|signing[_-]?key|encryption[_-]?key|webhook[_-]?secret|master[_-]?key|password|passwd|pwd|secret|token|credential|dsn))\b\s*(?::=|=|:)\s*(?:"([^"\r\n]{16,256})"|'([^'\r\n]{16,256})'|` + "`" + `([^` + "`" + `\r\n]{16,256})` + "`" + `|([^\s,;'"` + "`" + `()\[\]{}<>]{16,256}))`)

	hexOnlyRe = regexp.MustCompile(`^[0-9a-fA-F]+$`)
)

// Check scans content and returns a *Error if any secrets or sensitive PII are detected.
func Check(content string) error {
	findings := Scan(content)
	if len(findings) == 0 {
		return nil
	}
	return &Error{Findings: findings}
}

// CheckTexts scans one or more text segments and returns a *Error if any contain secrets or PII.
func CheckTexts(texts ...string) error {
	var all []Finding
	for _, t := range texts {
		if strings.TrimSpace(t) == "" {
			continue
		}
		all = append(all, Scan(t)...)
	}
	if len(all) == 0 {
		return nil
	}
	return &Error{Findings: all}
}

// Scan inspects content line-by-line for well-known secret prefixes, auth headers,
// connection strings with embedded passwords, high-confidence PII, and high-entropy
// key/value secret assignments.
func Scan(content string) []Finding {
	if strings.TrimSpace(content) == "" {
		return nil
	}
	normalized := strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(normalized, "\n")

	var findings []Finding
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		lineNum := i + 1
		var covered []span

		for _, rule := range patternRules {
			if rule.prefilter != nil && !rule.prefilter(line) {
				continue
			}
			locMatches := rule.re.FindAllStringSubmatchIndex(line, -1)
			for _, loc := range locMatches {
				fullStart, fullEnd := loc[0], loc[1]
				if overlapsAny(covered, fullStart, fullEnd) {
					continue
				}
				full := line[fullStart:fullEnd]
				subs := extractSubmatches(line, loc)
				if rule.validate != nil && !rule.validate(full, subs) {
					continue
				}
				covered = append(covered, span{start: fullStart, end: fullEnd})
				findings = append(findings, Finding{
					RuleID:      rule.id,
					Description: rule.description,
					Snippet:     rule.redact(full, subs),
					Line:        lineNum,
				})
			}
		}

		// High-entropy key/value assignment scan on spans not already matched by specific rules.
		if !strings.ContainsAny(line, "=:") {
			continue
		}
		kvMatches := kvSecretRe.FindAllStringSubmatchIndex(line, -1)
		for _, loc := range kvMatches {
			keyName := line[loc[2]:loc[3]]
			val, valStart, valEnd := firstMatchedGroup(line, loc, 2, 5)
			if val == "" {
				continue
			}
			if overlapsAny(covered, valStart, valEnd) {
				continue
			}
			if !isHighEntropySecretValue(val) {
				continue
			}
			covered = append(covered, span{start: valStart, end: valEnd})
			findings = append(findings, Finding{
				RuleID:      "high-entropy-secret",
				Description: "High-entropy secret assignment",
				Snippet:     fmt.Sprintf("%s=%s", keyName, RedactToken(val)),
				Line:        lineNum,
			})
		}
	}

	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].Line != findings[j].Line {
			return findings[i].Line < findings[j].Line
		}
		return findings[i].RuleID < findings[j].RuleID
	})
	return findings
}

// RedactToken returns a safely redacted representation of a secret token.
// It never echoes the full token; for tokens of at least 12 characters, it preserves
// at most a short 4-character prefix so the user can identify what triggered the rule.
func RedactToken(token string) string {
	trimmed := strings.TrimSpace(token)
	if len(trimmed) < 12 {
		return "[REDACTED]"
	}
	return trimmed[:4] + "...[REDACTED]"
}

// ShannonEntropy computes the Shannon entropy (in bits per rune) of s.
func ShannonEntropy(s string) float64 {
	if len(s) == 0 {
		return 0
	}
	counts := make(map[rune]int)
	total := 0
	for _, r := range s {
		counts[r]++
		total++
	}
	if total == 0 {
		return 0
	}
	var entropy float64
	invTotal := 1.0 / float64(total)
	for _, c := range counts {
		p := float64(c) * invTotal
		entropy -= p * math.Log2(p)
	}
	return entropy
}

func redactWholeToken(full string, _ []string) string {
	return RedactToken(full)
}

func extractSubmatches(line string, loc []int) []string {
	subs := make([]string, len(loc)/2)
	for i := 0; i < len(loc); i += 2 {
		if loc[i] >= 0 && loc[i+1] >= 0 {
			subs[i/2] = line[loc[i]:loc[i+1]]
		}
	}
	return subs
}

func firstMatchedGroup(line string, loc []int, fromGroup, toGroup int) (string, int, int) {
	for g := fromGroup; g <= toGroup; g++ {
		idx := g * 2
		if idx+1 < len(loc) && loc[idx] >= 0 && loc[idx+1] >= 0 {
			return line[loc[idx]:loc[idx+1]], loc[idx], loc[idx+1]
		}
	}
	return "", -1, -1
}

func overlapsAny(spans []span, start, end int) bool {
	for _, s := range spans {
		if start < s.end && end > s.start {
			return true
		}
	}
	return false
}

func isTemplatePlaceholder(val string) bool {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" {
		return true
	}
	if (strings.HasPrefix(trimmed, "<") && strings.HasSuffix(trimmed, ">")) ||
		(strings.HasPrefix(trimmed, "${") && strings.HasSuffix(trimmed, "}")) ||
		(strings.HasPrefix(trimmed, "{{") && strings.HasSuffix(trimmed, "}}")) ||
		strings.HasPrefix(trimmed, "$") {
		return true
	}
	if allSameChar(trimmed) {
		return true
	}
	return false
}

func isObviousPlaceholder(val string) bool {
	if isTemplatePlaceholder(val) {
		return true
	}
	lower := strings.ToLower(strings.TrimSpace(val))
	for _, marker := range []string{
		"placeholder",
		"your_api_key",
		"your-api-key",
		"your_token",
		"your-token",
		"your_secret",
		"your-secret",
		"your_password",
		"your-password",
		"replace_with",
		"replace-with",
		"replace_me",
		"replace-me",
		"changeme",
		"change_me",
		"change-me",
		"redacted",
		"process.env",
		"os.getenv",
		"os.environ",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func isHighEntropySecretValue(val string) bool {
	v := strings.TrimSpace(val)
	if len(v) < 16 {
		return false
	}
	if isObviousPlaceholder(v) || looksLikeURL(v) || looksLikeFilePath(v) {
		return false
	}
	// Reject values with spaces (sentences/prose inside quotes).
	if strings.ContainsAny(v, " \t") {
		return false
	}

	entropy := ShannonEntropy(v)
	classes := charClasses(v)

	// Pure hex secrets (e.g. 32+ char HMAC/webhook secrets) assigned to secret keys.
	// Hex max entropy is 4.0 bits/char; random hex is typically >= 3.5.
	if hexOnlyRe.MatchString(v) {
		return len(v) >= 32 && entropy >= 3.45 && hasLettersAndDigits(v)
	}

	// Reject pure lowercase snake_case or kebab-case identifiers (e.g. "my_custom_auth_token_name")
	// that lack uppercase letters and digits.
	if isPureLowerIdentifier(v) {
		return false
	}

	// Strong multi-class tokens (e.g. upper + lower + digits, or alnum + symbols).
	if classes >= 3 && entropy >= 3.5 {
		return true
	}

	// Longer 2-class tokens (e.g. uppercase+digits or lower+digits base32/alnum tokens).
	if len(v) >= 24 && classes >= 2 && hasLettersAndDigits(v) && entropy >= 3.7 {
		return true
	}

	return false
}

func looksLikeURL(v string) bool {
	lower := strings.ToLower(v)
	return strings.HasPrefix(lower, "http://") ||
		strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "ftp://") ||
		strings.HasPrefix(lower, "mailto:") ||
		strings.HasPrefix(lower, "ssh://")
}

func looksLikeFilePath(v string) bool {
	if strings.HasPrefix(v, "/") ||
		strings.HasPrefix(v, "./") ||
		strings.HasPrefix(v, "../") ||
		strings.HasPrefix(v, "~/") {
		return true
	}
	// Windows drive path (e.g. C:\Users\...)
	if len(v) >= 3 && unicode.IsLetter(rune(v[0])) && v[1] == ':' && (v[2] == '\\' || v[2] == '/') {
		return true
	}
	// Relative path with multiple segments and a known file extension.
	if strings.Count(v, "/") >= 2 {
		lower := strings.ToLower(v)
		for _, ext := range []string{".go", ".md", ".txt", ".json", ".yaml", ".yml", ".toml", ".env", ".pem", ".key", ".js", ".ts", ".py", ".sh"} {
			if strings.HasSuffix(lower, ext) {
				return true
			}
		}
	}
	return false
}

func charClasses(s string) int {
	var hasLower, hasUpper, hasDigit, hasSymbol bool
	for _, r := range s {
		switch {
		case unicode.IsLower(r):
			hasLower = true
		case unicode.IsUpper(r):
			hasUpper = true
		case unicode.IsDigit(r):
			hasDigit = true
		default:
			hasSymbol = true
		}
	}
	n := 0
	if hasLower {
		n++
	}
	if hasUpper {
		n++
	}
	if hasDigit {
		n++
	}
	if hasSymbol {
		n++
	}
	return n
}

func hasLettersAndDigits(s string) bool {
	var hasLetter, hasDigit bool
	for _, r := range s {
		if unicode.IsLetter(r) {
			hasLetter = true
		} else if unicode.IsDigit(r) {
			hasDigit = true
		}
		if hasLetter && hasDigit {
			return true
		}
	}
	return false
}

func isPureLowerIdentifier(s string) bool {
	hasLetter := false
	for _, r := range s {
		if unicode.IsLower(r) {
			hasLetter = true
			continue
		}
		if r == '_' || r == '-' || r == '.' {
			continue
		}
		return false
	}
	return hasLetter
}

func allSameChar(s string) bool {
	var first rune
	for i, r := range s {
		if i == 0 {
			first = r
			continue
		}
		if r != first {
			return false
		}
	}
	return len(s) > 0
}

func isEncodedBasicCredentials(token string) bool {
	decoded, err := base64.StdEncoding.DecodeString(token)
	if err != nil {
		decoded, err = base64.RawStdEncoding.DecodeString(token)
		if err != nil {
			return false
		}
	}
	s := string(decoded)
	idx := strings.IndexByte(s, ':')
	if idx <= 0 || idx >= len(s)-1 {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r > 0x7e {
			return false
		}
	}
	return true
}

func isValidSSN(ssn string) bool {
	parts := strings.Split(ssn, "-")
	if len(parts) != 3 {
		return false
	}
	area, group, serial := parts[0], parts[1], parts[2]
	if area == "000" || area == "666" || area[0] == '9' {
		return false
	}
	if group == "00" || serial == "0000" {
		return false
	}
	return true
}

func hasAtLeastDigits(s string, minDigits int) bool {
	count := 0
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			count++
			if count >= minDigits {
				return true
			}
		}
	}
	return false
}

func onlyDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func luhnValid(digits string) bool {
	if len(digits) < 13 || len(digits) > 19 {
		return false
	}
	sum := 0
	double := false
	for i := len(digits) - 1; i >= 0; i-- {
		d := int(digits[i] - '0')
		if double {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return sum%10 == 0
}
