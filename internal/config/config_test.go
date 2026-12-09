package config

import (
	"strings"
	"testing"
	"time"
)

func lookup(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) { v, ok := values[key]; return v, ok }
}

func TestLoad(t *testing.T) {
	original := time.Local
	for _, tc := range []struct {
		name            string
		values          map[string]string
		authority, zone string
	}{
		{"default", nil, "127.0.0.1:3333", "Local"},
		{"legacy", map[string]string{"PORT": "8080"}, "127.0.0.1:8080", "Local"},
		{"precedence", map[string]string{"PECULI_PORT": "04444", "PORT": "invalid"}, "127.0.0.1:4444", "Local"},
		{"ipv4", map[string]string{"PECULI_HOST": "127.42.0.8", "PECULI_PORT": "65535"}, "127.42.0.8:65535", "Local"},
		{"ipv6", map[string]string{"PECULI_HOST": "0:0:0:0:0:0:0:1", "PECULI_PORT": "1", "PECULI_TIMEZONE": "UTC"}, "[::1]:1", "UTC"},
		{"timezone", map[string]string{"PECULI_TIMEZONE": "America/Sao_Paulo"}, "127.0.0.1:3333", "America/Sao_Paulo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Load(lookup(tc.values))
			if err != nil || cfg.Authority() != tc.authority || cfg.Location().String() != tc.zone {
				t.Fatalf("configuration mismatch: %v", err)
			}
		})
	}
	if time.Local != original {
		t.Fatal("global timezone changed")
	}
}

func TestInvalidConfiguration(t *testing.T) {
	cases := map[string][]string{
		"PECULI_HOST":     {"", "localhost", "0.0.0.0", "::", "192.168.1.2", "8.8.8.8", "::ffff:127.0.0.1", "::1%lo0", "[::1]", "127.0.0.1:3333", " 127.0.0.1"},
		"PECULI_PORT":     {"", "0", "65536", "-1", "+80", " 80", "80 ", "1.5", "1e3", ":80", "１２", "99999999999999999999"},
		"PORT":            {"", "0", "65536", "localhost:80"},
		"PECULI_TIMEZONE": {"", "not/a/timezone", "../sentinel"},
	}
	for variable, values := range cases {
		for _, value := range values {
			t.Run(variable+"/"+value, func(t *testing.T) {
				cfg, err := Load(lookup(map[string]string{variable: value}))
				if err == nil || err.Error() != "invalid "+variable || cfg.Authority() != "" {
					t.Fatalf("expected sanitized error naming %s", variable)
				}
			})
		}
	}
}

func TestDoesNotReadProviderKeys(t *testing.T) {
	_, err := Load(func(key string) (string, bool) {
		if strings.Contains(key, "TOKEN") || strings.Contains(key, "KEY") {
			t.Fatalf("unexpected provider lookup: %s", key)
		}
		return "", false
	})
	if err != nil {
		t.Fatal(err)
	}
	// An explicitly empty high-priority port must not fall back to PORT.
	if _, err := Load(lookup(map[string]string{"PECULI_PORT": "", "PORT": "3333"})); err == nil {
		t.Fatal("empty port accepted")
	}
}
