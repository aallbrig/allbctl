package redact_test

import (
	"strings"
	"testing"

	"github.com/aallbrig/allbctl/pkg/redact"
)

func TestEnvValue(t *testing.T) {
	const secret = "hunter2"
	tests := []struct {
		name, key, value, want string
	}{
		{"password key is masked", "PGPASSWORD", secret, redact.Mask},
		{"mixed-case secret key is masked", "Mysql_Pwd", secret, redact.Mask},
		{"token key is masked", "REDIS_AUTH_TOKEN", secret, redact.Mask},
		{"plain key is shown", "PGHOST", "localhost", "localhost"},
		{"port is shown", "PGPORT", "5432", "5432"},
		{"empty secret stays empty", "PGPASSWORD", "", ""},
		{"url password is masked", "DATABASE_URL", "postgres://app:" + secret + "@db.internal:5432/app?sslmode=require",
			"postgres://app:" + redact.Mask + "@db.internal:5432/app?sslmode=require"},
		{"url without password is shown", "MONGO_URL", "mongodb://db.internal:27017/app", "mongodb://db.internal:27017/app"},
		{"url with user only is shown", "REDIS_URL", "redis://app@cache:6379", "redis://app@cache:6379"},
		{"password containing @ is masked", "DATABASE_URL", "mysql://root:p@ss@host/db", "mysql://root:" + redact.Mask + "@host/db"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := redact.EnvValue(tt.key, tt.value)
			if got != tt.want {
				t.Errorf("EnvValue(%q, …) = %q, want %q", tt.key, got, tt.want)
			}
			if tt.value != "" && strings.Contains(tt.value, secret) && strings.Contains(got, secret) {
				t.Errorf("secret leaked into output: %q", got)
			}
		})
	}
}

func TestAWSAccountIDs(t *testing.T) {
	// 123456789012 is the account ID AWS uses in its own documentation.
	tests := []struct {
		name, value, want string
	}{
		{"bare account ID", "123456789012", redact.Mask},
		{"SSO profile name", "AdministratorAccess-123456789012", "AdministratorAccess-" + redact.Mask},
		{"ARN", "arn:aws:iam::123456789012:role/example", "arn:aws:iam::" + redact.Mask + ":role/example"},
		{"two IDs sharing a separator", "123456789012,210987654321", redact.Mask + "," + redact.Mask},
		{"two IDs in a sentence", "from 123456789012 to 210987654321.", "from " + redact.Mask + " to " + redact.Mask + "."},
		{"eleven digits are not an account ID", "12345678901", "12345678901"},
		{"thirteen digits are not an account ID", "1234567890123", "1234567890123"},
		{"a name without digits", "default", "default"},
		{"empty", "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := redact.AWSAccountIDs(tt.value); got != tt.want {
				t.Errorf("AWSAccountIDs(%q) = %q, want %q", tt.value, got, tt.want)
			}
		})
	}
}

func TestIsSecretKey(t *testing.T) {
	for _, key := range []string{"AWS_SECRET_ACCESS_KEY", "GITHUB_TOKEN", "db_password", "API_KEY", "SESSION_ID"} {
		if !redact.IsSecretKey(key) {
			t.Errorf("IsSecretKey(%q) = false, want true", key)
		}
	}
	for _, key := range []string{"PGHOST", "PGDATABASE", "HOME", "MYSQL_PORT"} {
		if redact.IsSecretKey(key) {
			t.Errorf("IsSecretKey(%q) = true, want false", key)
		}
	}
}
