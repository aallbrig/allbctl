// Package redact masks secrets before they reach a terminal, a log or a
// telemetry backend. allbctl output is routinely pasted into issues and
// shared screens, so anything credential-shaped is hidden by default.
package redact

import (
	"net/url"
	"strings"
)

// Mask is what a hidden value is replaced with.
const Mask = "********"

// secretKeyParts are substrings that mark an environment variable (or any
// key/value pair) as holding a credential.
var secretKeyParts = []string{
	"PASSWORD", "PASSWD", "PWD", "SECRET", "TOKEN", "APIKEY", "API_KEY",
	"ACCESS_KEY", "PRIVATE", "CREDENTIAL", "AUTH", "SESSION", "COOKIE", "SIGNATURE",
}

// IsSecretKey reports whether a key name looks like it holds a credential.
func IsSecretKey(key string) bool {
	upper := strings.ToUpper(key)
	for _, part := range secretKeyParts {
		if strings.Contains(upper, part) {
			return true
		}
	}
	return false
}

// EnvValue returns value in a form safe to display for the given key:
// fully masked for secret-looking keys, and with any embedded URL password
// masked otherwise (e.g. DATABASE_URL=postgres://user:pass@host/db).
func EnvValue(key, value string) string {
	if value == "" {
		return value
	}
	if IsSecretKey(key) {
		return Mask
	}
	return URLPassword(value)
}

// URLPassword masks the password of a URL that embeds credentials. Values
// that are not URLs, or carry no password, are returned unchanged.
func URLPassword(value string) string {
	if !strings.Contains(value, "://") || !strings.Contains(value, "@") {
		return value
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.User == nil {
		return value
	}
	if _, hasPassword := parsed.User.Password(); !hasPassword {
		return value
	}
	// Rebuild by hand: url.String() would percent-encode the mask.
	scheme, rest, _ := strings.Cut(value, "://")
	at := strings.LastIndex(rest, "@")
	return scheme + "://" + parsed.User.Username() + ":" + Mask + rest[at:]
}
