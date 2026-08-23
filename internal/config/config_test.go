package config

import (
	"testing"

	"subnet-lifecycle/internal/domain"
)

func TestDefaultValid(t *testing.T) {
	cfg := Default()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("default config should be valid: %v", err)
	}
}

func TestValidateMinGreaterThanMax(t *testing.T) {
	cfg := Default()
	cfg.MinPrefix = 24
	cfg.MaxPrefix = 16
	if err := cfg.Validate(); domain.AsError(err).Code != domain.CodePrefixOutOfRange {
		t.Fatalf("expected prefix_out_of_range, got %v", err)
	}
}

func TestValidateReapInterval(t *testing.T) {
	cfg := Default()
	cfg.ReapIntervalS = 0
	if err := cfg.Validate(); domain.AsError(err).Code != domain.CodeInvalidPrefix {
		t.Fatalf("expected invalid_prefix, got %v", err)
	}
}

func TestValidatePrefixBounds(t *testing.T) {
	cfg := Default()
	cfg.MaxPrefix = 33
	if err := cfg.Validate(); domain.AsError(err).Code != domain.CodePrefixOutOfRange {
		t.Fatalf("expected prefix_out_of_range, got %v", err)
	}
}
