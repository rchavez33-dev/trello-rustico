package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultAddr               = "127.0.0.1:8080"
	DefaultDataDir            = "./data"
	DefaultIdleWarningSeconds = 300
	DefaultIdleGraceSeconds   = 60
	DefaultMaxUploadBytes     = 5242880 // 5 MiB
	DefaultPBKDF2Iterations   = 210000
	DefaultCookieSecure       = false
	DefaultSeedDemo           = true
	DefaultLoginRateLimit     = 30

	MinPBKDF2Iterations = 1000
	MaxPBKDF2Iterations = 5000000
)

// Config holds runtime server configuration loaded from defaults, environment
// variables, and CLI flags (in increasing order of precedence).
type Config struct {
	Addr               string
	DataDir            string
	IdleWarningSeconds int
	IdleGraceSeconds   int
	MaxUploadBytes     int64
	PBKDF2Iterations   int
	CookieSecure       bool
	SeedDemo           bool
	LoginRateLimit     int
}

// Default returns the default server configuration.
func Default() Config {
	return Config{
		Addr:               DefaultAddr,
		DataDir:            DefaultDataDir,
		IdleWarningSeconds: DefaultIdleWarningSeconds,
		IdleGraceSeconds:   DefaultIdleGraceSeconds,
		MaxUploadBytes:     DefaultMaxUploadBytes,
		PBKDF2Iterations:   DefaultPBKDF2Iterations,
		CookieSecure:       DefaultCookieSecure,
		SeedDemo:           DefaultSeedDemo,
		LoginRateLimit:     DefaultLoginRateLimit,
	}
}

// Load parses configuration from defaults, then environment variables via getenv,
// then CLI flags in args, and validates the final configuration.
func Load(args []string, getenv func(string) string) (Config, error) {
	cfg := Default()

	if getenv != nil {
		if err := applyEnv(&cfg, getenv); err != nil {
			return Config{}, err
		}
	}

	fs := flag.NewFlagSet("trello-server", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	fs.StringVar(&cfg.Addr, "addr", cfg.Addr, "HTTP listen address (host:port)")
	fs.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "Data directory for state.json and uploads/")
	fs.IntVar(&cfg.IdleWarningSeconds, "idle-warning", cfg.IdleWarningSeconds, "Inactivity seconds before warning dialog")
	fs.IntVar(&cfg.IdleGraceSeconds, "idle-grace", cfg.IdleGraceSeconds, "Grace countdown seconds after warning")
	fs.Int64Var(&cfg.MaxUploadBytes, "max-upload-bytes", cfg.MaxUploadBytes, "Max image upload size in bytes")
	fs.IntVar(&cfg.PBKDF2Iterations, "pbkdf2-iterations", cfg.PBKDF2Iterations, "PBKDF2-HMAC-SHA256 iterations")
	fs.BoolVar(&cfg.CookieSecure, "cookie-secure", cfg.CookieSecure, "Set Secure flag on session cookies")
	fs.BoolVar(&cfg.SeedDemo, "seed-demo", cfg.SeedDemo, "Seed demo account and starter board when store is empty")
	fs.IntVar(&cfg.LoginRateLimit, "login-rate-limit", cfg.LoginRateLimit, "Max login attempts per IP per minute (0 disables)")

	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}
	if fs.NArg() > 0 {
		return Config{}, fmt.Errorf("config: unexpected positional arguments: %v", fs.Args())
	}

	cfg.Addr = strings.TrimSpace(cfg.Addr)
	cfg.DataDir = strings.TrimSpace(cfg.DataDir)

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func applyEnv(cfg *Config, getenv func(string) string) error {
	if v := strings.TrimSpace(getenv("TRELLO_ADDR")); v != "" {
		cfg.Addr = v
	}
	if v := strings.TrimSpace(getenv("TRELLO_DATA_DIR")); v != "" {
		cfg.DataDir = v
	}
	if v := strings.TrimSpace(getenv("TRELLO_IDLE_WARNING_SECONDS")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("config: invalid TRELLO_IDLE_WARNING_SECONDS %q: %w", v, err)
		}
		cfg.IdleWarningSeconds = n
	}
	if v := strings.TrimSpace(getenv("TRELLO_IDLE_GRACE_SECONDS")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("config: invalid TRELLO_IDLE_GRACE_SECONDS %q: %w", v, err)
		}
		cfg.IdleGraceSeconds = n
	}
	if v := strings.TrimSpace(getenv("TRELLO_MAX_UPLOAD_BYTES")); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return fmt.Errorf("config: invalid TRELLO_MAX_UPLOAD_BYTES %q: %w", v, err)
		}
		cfg.MaxUploadBytes = n
	}
	if v := strings.TrimSpace(getenv("TRELLO_PBKDF2_ITERATIONS")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("config: invalid TRELLO_PBKDF2_ITERATIONS %q: %w", v, err)
		}
		cfg.PBKDF2Iterations = n
	}
	if v := strings.TrimSpace(getenv("TRELLO_COOKIE_SECURE")); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return fmt.Errorf("config: invalid TRELLO_COOKIE_SECURE %q: %w", v, err)
		}
		cfg.CookieSecure = b
	}
	if v := strings.TrimSpace(getenv("TRELLO_SEED_DEMO")); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return fmt.Errorf("config: invalid TRELLO_SEED_DEMO %q: %w", v, err)
		}
		cfg.SeedDemo = b
	}
	if v := strings.TrimSpace(getenv("TRELLO_LOGIN_RATE_LIMIT")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("config: invalid TRELLO_LOGIN_RATE_LIMIT %q: %w", v, err)
		}
		cfg.LoginRateLimit = n
	}
	return nil
}

// Validate checks all configuration fields for valid values and bounds.
func (c Config) Validate() error {
	addr := strings.TrimSpace(c.Addr)
	if addr == "" {
		return errors.New("config: addr must not be empty")
	}
	_, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("config: invalid addr %q: %w", addr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 0 || port > 65535 {
		return fmt.Errorf("config: invalid port %q in addr %q: must be 0..65535", portStr, addr)
	}

	if strings.TrimSpace(c.DataDir) == "" {
		return errors.New("config: data-dir must not be empty")
	}
	if c.IdleWarningSeconds <= 0 {
		return fmt.Errorf("config: idle-warning must be > 0, got %d", c.IdleWarningSeconds)
	}
	if c.IdleGraceSeconds <= 0 {
		return fmt.Errorf("config: idle-grace must be > 0, got %d", c.IdleGraceSeconds)
	}
	if c.MaxUploadBytes <= 0 {
		return fmt.Errorf("config: max-upload-bytes must be > 0, got %d", c.MaxUploadBytes)
	}
	if c.PBKDF2Iterations < MinPBKDF2Iterations || c.PBKDF2Iterations > MaxPBKDF2Iterations {
		return fmt.Errorf("config: pbkdf2-iterations must be between %d and %d, got %d", MinPBKDF2Iterations, MaxPBKDF2Iterations, c.PBKDF2Iterations)
	}
	if c.LoginRateLimit < 0 {
		return fmt.Errorf("config: login-rate-limit must be >= 0, got %d", c.LoginRateLimit)
	}
	return nil
}

// IdleWarning returns the inactivity warning threshold duration.
func (c Config) IdleWarning() time.Duration {
	return time.Duration(c.IdleWarningSeconds) * time.Second
}

// IdleGrace returns the post-warning countdown grace duration.
func (c Config) IdleGrace() time.Duration {
	return time.Duration(c.IdleGraceSeconds) * time.Second
}

// TotalIdleTimeout returns the total inactivity duration before forced expiration.
func (c Config) TotalIdleTimeout() time.Duration {
	return c.IdleWarning() + c.IdleGrace()
}
