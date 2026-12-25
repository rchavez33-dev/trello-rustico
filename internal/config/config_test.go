package config

import (
	"testing"
	"time"
)

func TestLoad_Defaults(t *testing.T) {
	cfg, err := Load(nil, nil)
	if err != nil {
		t.Fatalf("Load(nil, nil) unexpected error: %v", err)
	}

	want := Default()
	if cfg != want {
		t.Fatalf("got %+v, want %+v", cfg, want)
	}
	if cfg.Addr != "127.0.0.1:8080" {
		t.Errorf("Addr = %q, want 127.0.0.1:8080", cfg.Addr)
	}
	if cfg.DataDir != "./data" {
		t.Errorf("DataDir = %q, want ./data", cfg.DataDir)
	}
	if cfg.IdleWarningSeconds != 300 || cfg.IdleGraceSeconds != 60 {
		t.Errorf("idle timers = (%d, %d), want (300, 60)", cfg.IdleWarningSeconds, cfg.IdleGraceSeconds)
	}
	if cfg.MaxUploadBytes != 5242880 {
		t.Errorf("MaxUploadBytes = %d, want 5242880", cfg.MaxUploadBytes)
	}
	if cfg.PBKDF2Iterations != 210000 {
		t.Errorf("PBKDF2Iterations = %d, want 210000", cfg.PBKDF2Iterations)
	}
	if cfg.CookieSecure != false {
		t.Errorf("CookieSecure = %v, want false", cfg.CookieSecure)
	}
	if cfg.SeedDemo != true {
		t.Errorf("SeedDemo = %v, want true", cfg.SeedDemo)
	}
	if cfg.LoginRateLimit != 30 {
		t.Errorf("LoginRateLimit = %d, want 30", cfg.LoginRateLimit)
	}
}

func TestLoad_EnvOverridesDefaults(t *testing.T) {
	env := map[string]string{
		"TRELLO_ADDR":                 "0.0.0.0:9090",
		"TRELLO_DATA_DIR":             "/var/lib/trello",
		"TRELLO_IDLE_WARNING_SECONDS": "120",
		"TRELLO_IDLE_GRACE_SECONDS":   "30",
		"TRELLO_MAX_UPLOAD_BYTES":     "1048576",
		"TRELLO_PBKDF2_ITERATIONS":    "10000",
		"TRELLO_COOKIE_SECURE":        "true",
		"TRELLO_SEED_DEMO":            "false",
		"TRELLO_LOGIN_RATE_LIMIT":     "15",
	}
	getenv := func(k string) string { return env[k] }

	cfg, err := Load(nil, getenv)
	if err != nil {
		t.Fatalf("Load with env unexpected error: %v", err)
	}
	if cfg.Addr != "0.0.0.0:9090" {
		t.Errorf("Addr = %q, want 0.0.0.0:9090", cfg.Addr)
	}
	if cfg.DataDir != "/var/lib/trello" {
		t.Errorf("DataDir = %q, want /var/lib/trello", cfg.DataDir)
	}
	if cfg.IdleWarningSeconds != 120 {
		t.Errorf("IdleWarningSeconds = %d, want 120", cfg.IdleWarningSeconds)
	}
	if cfg.IdleGraceSeconds != 30 {
		t.Errorf("IdleGraceSeconds = %d, want 30", cfg.IdleGraceSeconds)
	}
	if cfg.MaxUploadBytes != 1048576 {
		t.Errorf("MaxUploadBytes = %d, want 1048576", cfg.MaxUploadBytes)
	}
	if cfg.PBKDF2Iterations != 10000 {
		t.Errorf("PBKDF2Iterations = %d, want 10000", cfg.PBKDF2Iterations)
	}
	if !cfg.CookieSecure {
		t.Errorf("CookieSecure = false, want true")
	}
	if cfg.SeedDemo {
		t.Errorf("SeedDemo = true, want false")
	}
	if cfg.LoginRateLimit != 15 {
		t.Errorf("LoginRateLimit = %d, want 15", cfg.LoginRateLimit)
	}
}

func TestLoad_FlagsOverrideEnv(t *testing.T) {
	env := map[string]string{
		"TRELLO_ADDR":                 "0.0.0.0:9090",
		"TRELLO_DATA_DIR":             "/env/data",
		"TRELLO_IDLE_WARNING_SECONDS": "120",
		"TRELLO_IDLE_GRACE_SECONDS":   "30",
		"TRELLO_MAX_UPLOAD_BYTES":     "1048576",
		"TRELLO_PBKDF2_ITERATIONS":    "10000",
		"TRELLO_COOKIE_SECURE":        "false",
		"TRELLO_SEED_DEMO":            "true",
		"TRELLO_LOGIN_RATE_LIMIT":     "15",
	}
	getenv := func(k string) string { return env[k] }

	args := []string{
		"--addr=127.0.0.1:0",
		"-data-dir", "/cli/data",
		"-idle-warning=10",
		"-idle-grace=5",
		"-max-upload-bytes=2048",
		"-pbkdf2-iterations=1000",
		"-cookie-secure=true",
		"-seed-demo=false",
		"-login-rate-limit=0",
	}

	cfg, err := Load(args, getenv)
	if err != nil {
		t.Fatalf("Load with flags unexpected error: %v", err)
	}
	if cfg.Addr != "127.0.0.1:0" {
		t.Errorf("Addr = %q, want 127.0.0.1:0", cfg.Addr)
	}
	if cfg.DataDir != "/cli/data" {
		t.Errorf("DataDir = %q, want /cli/data", cfg.DataDir)
	}
	if cfg.IdleWarningSeconds != 10 {
		t.Errorf("IdleWarningSeconds = %d, want 10", cfg.IdleWarningSeconds)
	}
	if cfg.IdleGraceSeconds != 5 {
		t.Errorf("IdleGraceSeconds = %d, want 5", cfg.IdleGraceSeconds)
	}
	if cfg.MaxUploadBytes != 2048 {
		t.Errorf("MaxUploadBytes = %d, want 2048", cfg.MaxUploadBytes)
	}
	if cfg.PBKDF2Iterations != 1000 {
		t.Errorf("PBKDF2Iterations = %d, want 1000", cfg.PBKDF2Iterations)
	}
	if !cfg.CookieSecure {
		t.Errorf("CookieSecure = false, want true")
	}
	if cfg.SeedDemo {
		t.Errorf("SeedDemo = true, want false")
	}
	if cfg.LoginRateLimit != 0 {
		t.Errorf("LoginRateLimit = %d, want 0", cfg.LoginRateLimit)
	}
}

func TestLoad_InvalidEnvAndFlags(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		args []string
	}{
		{name: "bad idle warning env", env: map[string]string{"TRELLO_IDLE_WARNING_SECONDS": "abc"}},
		{name: "bad idle grace env", env: map[string]string{"TRELLO_IDLE_GRACE_SECONDS": "nope"}},
		{name: "bad max upload env", env: map[string]string{"TRELLO_MAX_UPLOAD_BYTES": "5mb"}},
		{name: "bad pbkdf2 env", env: map[string]string{"TRELLO_PBKDF2_ITERATIONS": "fast"}},
		{name: "bad cookie secure env", env: map[string]string{"TRELLO_COOKIE_SECURE": "yesplease"}},
		{name: "bad seed demo env", env: map[string]string{"TRELLO_SEED_DEMO": "nah"}},
		{name: "bad rate limit env", env: map[string]string{"TRELLO_LOGIN_RATE_LIMIT": "ten"}},
		{name: "unknown flag", args: []string{"-does-not-exist=1"}},
		{name: "unexpected positional arg", args: []string{"extra-arg"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			getenv := func(k string) string { return tc.env[k] }
			if _, err := Load(tc.args, getenv); err == nil {
				t.Fatalf("expected error for case %q, got nil", tc.name)
			}
		})
	}
}

func TestConfig_Validate(t *testing.T) {
	validPorts := []string{"127.0.0.1:0", ":8080", "localhost:65535", "[::1]:8080"}
	for _, addr := range validPorts {
		cfg := Default()
		cfg.Addr = addr
		if err := cfg.Validate(); err != nil {
			t.Errorf("expected valid addr %q, got error: %v", addr, err)
		}
	}

	invalidCases := []struct {
		name   string
		mutate func(*Config)
	}{
		{"empty addr", func(c *Config) { c.Addr = "   " }},
		{"malformed addr no port", func(c *Config) { c.Addr = "127.0.0.1" }},
		{"non-numeric port", func(c *Config) { c.Addr = "127.0.0.1:http" }},
		{"negative port", func(c *Config) { c.Addr = "127.0.0.1:-1" }},
		{"port too high", func(c *Config) { c.Addr = "127.0.0.1:70000" }},
		{"empty data dir", func(c *Config) { c.DataDir = "  " }},
		{"zero idle warning", func(c *Config) { c.IdleWarningSeconds = 0 }},
		{"negative idle warning", func(c *Config) { c.IdleWarningSeconds = -10 }},
		{"zero idle grace", func(c *Config) { c.IdleGraceSeconds = 0 }},
		{"negative idle grace", func(c *Config) { c.IdleGraceSeconds = -1 }},
		{"zero max upload", func(c *Config) { c.MaxUploadBytes = 0 }},
		{"pbkdf2 below min", func(c *Config) { c.PBKDF2Iterations = 999 }},
		{"pbkdf2 above max", func(c *Config) { c.PBKDF2Iterations = 5000001 }},
		{"negative rate limit", func(c *Config) { c.LoginRateLimit = -1 }},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Default()
			tc.mutate(&cfg)
			if err := cfg.Validate(); err == nil {
				t.Fatalf("expected validation error for %q, got nil", tc.name)
			}
		})
	}
}

func TestConfig_Durations(t *testing.T) {
	cfg := Default()
	cfg.IdleWarningSeconds = 300
	cfg.IdleGraceSeconds = 60

	if got := cfg.IdleWarning(); got != 5*time.Minute {
		t.Errorf("IdleWarning() = %v, want 5m", got)
	}
	if got := cfg.IdleGrace(); got != 1*time.Minute {
		t.Errorf("IdleGrace() = %v, want 1m", got)
	}
	if got := cfg.TotalIdleTimeout(); got != 6*time.Minute {
		t.Errorf("TotalIdleTimeout() = %v, want 6m", got)
	}
}
