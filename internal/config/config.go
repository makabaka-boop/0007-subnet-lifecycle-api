package config

import (
	"os"
	"strconv"

	"subnet-lifecycle/internal/domain"
)

// Config holds all runtime settings assembled at startup.
type Config struct {
	DBPath        string
	HTTPAddr      string
	MinPrefix     int
	MaxPrefix     int
	BusyTimeoutMs int
	ReapIntervalS int
}

// Default returns a Config populated with safe defaults.
func Default() Config {
	return Config{
		DBPath:        "data/ipam.db",
		HTTPAddr:      ":8080",
		MinPrefix:     8,
		MaxPrefix:     30,
		BusyTimeoutMs: 5000,
		ReapIntervalS: 60,
	}
}

// Load populates cfg from the environment and validates it.
func Load() (Config, error) {
	cfg := Default()
	if v := os.Getenv("IPAM_DB_PATH"); v != "" {
		cfg.DBPath = v
	}
	if v := os.Getenv("IPAM_HTTP_ADDR"); v != "" {
		cfg.HTTPAddr = v
	}
	if v := os.Getenv("IPAM_MIN_PREFIX"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return cfg, domain.NewError(domain.CodeInvalidPrefix, "IPAM_MIN_PREFIX must be an integer")
		}
		cfg.MinPrefix = n
	}
	if v := os.Getenv("IPAM_MAX_PREFIX"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return cfg, domain.NewError(domain.CodeInvalidPrefix, "IPAM_MAX_PREFIX must be an integer")
		}
		cfg.MaxPrefix = n
	}
	if v := os.Getenv("IPAM_REAP_INTERVAL_S"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return cfg, domain.NewError(domain.CodeInvalidPrefix, "IPAM_REAP_INTERVAL_S must be an integer")
		}
		cfg.ReapIntervalS = n
	}
	if err := cfg.Validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// Validate checks prefix bounds and address ordering.
func (c Config) Validate() error {
	if c.MinPrefix < 0 || c.MinPrefix > 32 {
		return domain.NewError(domain.CodePrefixOutOfRange, "min_prefix out of range")
	}
	if c.MaxPrefix < 0 || c.MaxPrefix > 32 {
		return domain.NewError(domain.CodePrefixOutOfRange, "max_prefix out of range")
	}
	if c.MinPrefix > c.MaxPrefix {
		return domain.NewError(domain.CodePrefixOutOfRange, "min_prefix must be <= max_prefix")
	}
	if c.ReapIntervalS < 1 {
		return domain.NewError(domain.CodeInvalidPrefix, "reap_interval must be >= 1")
	}
	return nil
}
