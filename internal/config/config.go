// Package config loads and validates the AssetKit YAML configuration.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config is the complete runtime configuration of AssetKit.
type Config struct {
	Server struct {
		Listen         string `yaml:"listen"`
		PublicURL      string `yaml:"public_url"`
		SecureCookies  bool   `yaml:"secure_cookies"`
		ReadTimeoutSec int    `yaml:"read_timeout_seconds"`
		BodyLimitMB    int    `yaml:"request_body_limit_mb"`
	} `yaml:"server"`
	Storage struct {
		DataDir        string `yaml:"data_dir"`
		Database       string `yaml:"database"`
		AttachmentsDir string `yaml:"attachments_dir"`
	} `yaml:"storage"`
	Logging struct {
		Level  string `yaml:"level"`
		Format string `yaml:"format"`
	} `yaml:"logging"`
	History struct {
		RetentionDays int `yaml:"retention_days"`
	} `yaml:"history"`
	Backup struct {
		Enabled        bool   `yaml:"enabled"`
		Directory      string `yaml:"directory"`
		Schedule       string `yaml:"schedule"`
		RetentionCount int    `yaml:"retention_count"`
	} `yaml:"backup"`
	Uploads struct {
		MaxFileSizeMB int `yaml:"max_file_size_mb"`
	} `yaml:"uploads"`
	Auth struct {
		SessionHours   int `yaml:"session_hours"`
		LoginRateLimit int `yaml:"login_attempts_per_minute"`
	} `yaml:"auth"`
}

// Default returns a configuration with all defaults applied.
func Default() *Config {
	c := &Config{}
	c.Server.Listen = "127.0.0.1:8080"
	c.Server.PublicURL = ""
	c.Server.SecureCookies = false
	c.Server.ReadTimeoutSec = 60
	c.Server.BodyLimitMB = 32
	c.Storage.DataDir = "./data"
	c.Storage.Database = ""
	c.Storage.AttachmentsDir = ""
	c.Logging.Level = "info"
	c.Logging.Format = "text"
	c.History.RetentionDays = 365
	c.Backup.Enabled = true
	c.Backup.Directory = ""
	c.Backup.Schedule = "0 3 * * *"
	c.Backup.RetentionCount = 7
	c.Uploads.MaxFileSizeMB = 50
	c.Auth.SessionHours = 24 * 7
	c.Auth.LoginRateLimit = 10
	return c
}

// Path returns the effective database file path.
func (c *Config) DBPath() string {
	if c.Storage.Database != "" {
		return c.Storage.Database
	}
	return filepath.Join(c.Storage.DataDir, "assetkit.db")
}

// AttachmentsPath returns the effective attachment directory.
func (c *Config) AttachmentsPath() string {
	if c.Storage.AttachmentsDir != "" {
		return c.Storage.AttachmentsDir
	}
	return filepath.Join(c.Storage.DataDir, "attachments")
}

// BackupsPath returns the effective backup directory.
func (c *Config) BackupsPath() string {
	if c.Backup.Directory != "" {
		return c.Backup.Directory
	}
	return filepath.Join(c.Storage.DataDir, "backups")
}

// Load reads a YAML configuration file (if present), applies defaults and
// environment overrides, then normalises derived paths.
func Load(path string) (*Config, error) {
	c := Default()
	if path != "" {
		data, err := os.ReadFile(path)
		switch {
		case err == nil:
			if err := yaml.Unmarshal(data, c); err != nil {
				return nil, fmt.Errorf("parse config %s: %w", path, err)
			}
		case os.IsNotExist(err):
			// A missing config file is not fatal: defaults are used.
		default:
			return nil, fmt.Errorf("read config %s: %w", path, err)
		}
	}
	applyEnv(c)
	if err := c.validate(); err != nil {
		return nil, err
	}
	return c, nil
}

// WriteDefault writes an example configuration file when none exists.
func WriteDefault(path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	c := Default()
	data, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	header := "# AssetKit configuration\n# All values can be overridden with ASSETKIT_* environment variables.\n"
	return os.WriteFile(path, append([]byte(header), data...), 0o644)
}

func (c *Config) validate() error {
	if strings.TrimSpace(c.Server.Listen) == "" {
		return fmt.Errorf("server.listen must not be empty")
	}
	if strings.TrimSpace(c.BindAddress()) == "" {
		return fmt.Errorf("server.listen is invalid")
	}
	if c.Server.BodyLimitMB <= 0 {
		c.Server.BodyLimitMB = 32
	}
	if c.Uploads.MaxFileSizeMB <= 0 {
		c.Uploads.MaxFileSizeMB = 50
	}
	if c.Uploads.MaxFileSizeMB > c.Server.BodyLimitMB {
		c.Server.BodyLimitMB = c.Uploads.MaxFileSizeMB + 4
	}
	if c.History.RetentionDays < 0 {
		return fmt.Errorf("history.retention_days must be >= 0 (0 means unlimited)")
	}
	if c.Auth.SessionHours <= 0 {
		c.Auth.SessionHours = 24 * 7
	}
	if c.Auth.LoginRateLimit <= 0 {
		c.Auth.LoginRateLimit = 10
	}
	if c.Backup.RetentionCount < 1 {
		c.Backup.RetentionCount = 1
	}
	switch strings.ToLower(c.Logging.Level) {
	case "debug", "info", "warn", "error":
		c.Logging.Level = strings.ToLower(c.Logging.Level)
	default:
		return fmt.Errorf("logging.level must be one of debug, info, warn, error")
	}
	return nil
}

// BindAddress returns the listening address without an optional scheme.
func (c *Config) BindAddress() string {
	return strings.TrimPrefix(strings.TrimPrefix(c.Server.Listen, "http://"), "https://")
}

func env(name string) (string, bool) {
	v, ok := os.LookupEnv(name)
	if !ok || strings.TrimSpace(v) == "" {
		return "", false
	}
	return strings.TrimSpace(v), true
}

func envBool(dst *bool, name string) {
	if v, ok := env(name); ok {
		if b, err := strconv.ParseBool(v); err == nil {
			*dst = b
		}
	}
}

func envInt(dst *int, name string) {
	if v, ok := env(name); ok {
		if n, err := strconv.Atoi(v); err == nil {
			*dst = n
		}
	}
}

func envStr(dst *string, name string) {
	if v, ok := env(name); ok {
		*dst = v
	}
}

// applyEnv overlays supported environment variables on the configuration.
func applyEnv(c *Config) {
	envStr(&c.Server.Listen, "ASSETKIT_LISTEN")
	envStr(&c.Server.PublicURL, "ASSETKIT_PUBLIC_URL")
	envBool(&c.Server.SecureCookies, "ASSETKIT_SECURE_COOKIES")
	envInt(&c.Server.BodyLimitMB, "ASSETKIT_BODY_LIMIT_MB")
	envStr(&c.Storage.DataDir, "ASSETKIT_DATA_DIR")
	envStr(&c.Storage.Database, "ASSETKIT_DATABASE")
	envStr(&c.Storage.AttachmentsDir, "ASSETKIT_ATTACHMENTS_DIR")
	envStr(&c.Logging.Level, "ASSETKIT_LOG_LEVEL")
	envStr(&c.Logging.Format, "ASSETKIT_LOG_FORMAT")
	envInt(&c.History.RetentionDays, "ASSETKIT_HISTORY_RETENTION_DAYS")
	envBool(&c.Backup.Enabled, "ASSETKIT_BACKUP_ENABLED")
	envStr(&c.Backup.Directory, "ASSETKIT_BACKUP_DIR")
	envStr(&c.Backup.Schedule, "ASSETKIT_BACKUP_SCHEDULE")
	envInt(&c.Backup.RetentionCount, "ASSETKIT_BACKUP_RETENTION_COUNT")
	envInt(&c.Uploads.MaxFileSizeMB, "ASSETKIT_MAX_FILE_SIZE_MB")
	envInt(&c.Auth.SessionHours, "ASSETKIT_SESSION_HOURS")
	envInt(&c.Auth.LoginRateLimit, "ASSETKIT_LOGIN_RATE_LIMIT")
}
