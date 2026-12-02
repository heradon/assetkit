// Command assetkit is the single-binary AssetKit application.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/google/uuid"
	"golang.org/x/term"

	"assetkit/internal/auth"
	"assetkit/internal/backup"
	"assetkit/internal/config"
	"assetkit/internal/server"
	"assetkit/internal/store"
)

// Build metadata, overridden via -ldflags.
var (
	version   = "1.0.0"
	commit    = "dev"
	buildDate = "unknown"
)

const defaultConfigPath = "assetkit.yaml"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	command := os.Args[1]
	args := os.Args[2:]
	var err error
	switch command {
	case "serve":
		err = runServe(args)
	case "version", "--version", "-v":
		fmt.Printf("AssetKit %s (commit %s, built %s, %s/%s, %s)\n",
			version, commit, buildDate, runtime.GOOS, runtime.GOARCH, runtime.Version())
	case "backup":
		err = runBackup(args)
	case "admin":
		err = runAdmin(args)
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", command)
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Print(`AssetKit - small by design, flexible by nature.

Usage:
  assetkit serve [-config assetkit.yaml] [-listen 127.0.0.1:8080]
  assetkit version
  assetkit backup create [-config assetkit.yaml]
  assetkit backup list [-config assetkit.yaml]
  assetkit backup restore <backup.zip> [-config assetkit.yaml]
  assetkit admin reset-password [-config assetkit.yaml] [-username NAME]
  assetkit admin create-user [-config assetkit.yaml] -username NAME [-role admin|editor|viewer]
  assetkit help

Environment overrides: ASSETKIT_LISTEN, ASSETKIT_DATA_DIR, ASSETKIT_LOG_LEVEL,
ASSETKIT_BACKUP_DIR, ASSETKIT_SECURE_COOKIES, ...
`)
}

func loadConfig(path string) (*config.Config, error) {
	cfg, err := config.Load(path)
	if err != nil {
		return nil, err
	}
	for _, dir := range []string{cfg.Storage.DataDir, cfg.AttachmentsPath(), cfg.BackupsPath()} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create directory %s: %w", dir, err)
		}
	}
	return cfg, nil
}

func setupLogging(cfg *config.Config) {
	level := slog.LevelInfo
	switch cfg.Logging.Level {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	opts := &slog.HandlerOptions{Level: level}
	var handler slog.Handler
	if cfg.Logging.Format == "json" {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		handler = slog.NewTextHandler(os.Stdout, opts)
	}
	slog.SetDefault(slog.New(handler))
}

func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	configPath := fs.String("config", defaultConfigPath, "path to assetkit.yaml")
	listen := fs.String("listen", "", "override the listen address")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if _, err := os.Stat(*configPath); os.IsNotExist(err) {
		if err := config.WriteDefault(*configPath); err != nil {
			fmt.Fprintf(os.Stderr, "warning: could not write default config: %v\n", err)
		} else {
			fmt.Printf("wrote default configuration to %s\n", *configPath)
		}
	}
	cfg, err := loadConfig(*configPath)
	if err != nil {
		return err
	}
	if *listen != "" {
		cfg.Server.Listen = *listen
	}
	setupLogging(cfg)
	slog.Info("starting AssetKit", "version", version, "config", *configPath,
		"data_dir", cfg.Storage.DataDir, "database", cfg.DBPath())

	db, err := store.Open(cfg.DBPath())
	if err != nil {
		return err
	}
	defer db.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return server.Run(ctx, db, cfg, version)
}

func runBackup(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: assetkit backup create|list|restore")
	}
	sub := args[0]
	configPath, rest := extractConfigFlag(args[1:], defaultConfigPath)
	fs := flag.NewFlagSet("backup "+sub, flag.ExitOnError)
	if err := fs.Parse(rest); err != nil {
		return err
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	setupLogging(cfg)
	switch sub {
	case "create":
		db, err := store.Open(cfg.DBPath())
		if err != nil {
			return err
		}
		defer db.Close()
		path, err := backup.Create(context.Background(), db, cfg, version)
		if err != nil {
			return err
		}
		if err := backup.Prune(cfg.BackupsPath(), cfg.Backup.RetentionCount); err != nil {
			fmt.Fprintf(os.Stderr, "warning: retention cleanup failed: %v\n", err)
		}
		fmt.Println(path)
		return nil
	case "list":
		items, err := backup.List(cfg.BackupsPath())
		if err != nil {
			return err
		}
		if len(items) == 0 {
			fmt.Println("no backups found in", cfg.BackupsPath())
			return nil
		}
		for _, item := range items {
			fmt.Printf("%-40s %10d bytes  schema=%d  created=%s\n", item.Name, item.Size, item.Manifest.SchemaVersion, item.Manifest.CreatedAt)
		}
		return nil
	case "restore":
		positional := fs.Args()
		if len(positional) != 1 {
			return errors.New("usage: assetkit backup restore <backup.zip> [-config assetkit.yaml]")
		}
		if lock := filepath.Join(cfg.Storage.DataDir, ".assetkit-running"); fileExists(lock) {
			return fmt.Errorf("AssetKit appears to be running (found %s); stop the server before restoring", lock)
		}
		manifest, err := backup.Validate(positional[0])
		if err != nil {
			return err
		}
		fmt.Printf("validated backup: app %s, schema %d, created %s\n", manifest.AppVersion, manifest.SchemaVersion, manifest.CreatedAt)
		if err := backup.Restore(positional[0], cfg, version); err != nil {
			return err
		}
		return nil
	default:
		return fmt.Errorf("unknown backup command %q", sub)
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// extractConfigFlag removes -config/--config (and its value) from args so that
// flags may appear before or after positional arguments.
func extractConfigFlag(args []string, def string) (string, []string) {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-config" || arg == "--config":
			if i+1 < len(args) {
				def = args[i+1]
				i++
			}
		case strings.HasPrefix(arg, "-config="):
			def = strings.TrimPrefix(arg, "-config=")
		case strings.HasPrefix(arg, "--config="):
			def = strings.TrimPrefix(arg, "--config=")
		default:
			out = append(out, arg)
		}
	}
	return def, out
}

func runAdmin(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: assetkit admin reset-password|create-user")
	}
	sub := args[0]
	configPath, rest := extractConfigFlag(args[1:], defaultConfigPath)
	fs := flag.NewFlagSet("admin "+sub, flag.ExitOnError)
	username := fs.String("username", "", "username")
	password := fs.String("password", "", "password (non-interactive; prefer the prompt)")
	role := fs.String("role", "admin", "role for create-user")
	displayName := fs.String("display-name", "", "display name for create-user")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	db, err := store.Open(cfg.DBPath())
	if err != nil {
		return err
	}
	defer db.Close()
	if *username == "" {
		*username = promptLine("Username: ")
	}
	*username = strings.TrimSpace(*username)
	if *username == "" {
		return errors.New("username is required")
	}
	switch sub {
	case "reset-password":
		var targetID string
		err := db.QueryRow(`SELECT id FROM users WHERE username = ?`, *username).Scan(&targetID)
		if err != nil {
			return fmt.Errorf("user %q not found", *username)
		}
		pw, err := readPassword(*password, true)
		if err != nil {
			return err
		}
		hash, err := auth.HashPassword(pw)
		if err != nil {
			return err
		}
		if _, err := db.Exec(`UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, hash, store.Now(), targetID); err != nil {
			return err
		}
		if _, err := db.Exec(`DELETE FROM sessions WHERE user_id = ?`, targetID); err != nil {
			return err
		}
		fmt.Printf("password updated for %s; existing sessions were invalidated\n", *username)
		return nil
	case "create-user":
		if *role != "admin" && *role != "editor" && *role != "viewer" {
			return errors.New("role must be admin, editor or viewer")
		}
		pw, err := readPassword(*password, true)
		if err != nil {
			return err
		}
		hash, err := auth.HashPassword(pw)
		if err != nil {
			return err
		}
		name := *displayName
		if name == "" {
			name = *username
		}
		now := store.Now()
		_, err = db.Exec(`INSERT INTO users (id, username, display_name, password_hash, role, active, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, 1, ?, ?)`, uuid.NewString(), *username, name, hash, *role, now, now)
		if err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "unique") {
				return fmt.Errorf("username %q already exists", *username)
			}
			return err
		}
		fmt.Printf("created user %s with role %s\n", *username, *role)
		return nil
	default:
		return fmt.Errorf("unknown admin command %q", sub)
	}
}

func promptLine(label string) string {
	fmt.Print(label)
	reader := bufio.NewReader(os.Stdin)
	line, _ := reader.ReadString('\n')
	return strings.TrimSpace(line)
}

// readPassword reads a password from the flag, the terminal (without echo) or
// stdin, and validates the minimum policy.
func readPassword(provided string, confirm bool) (string, error) {
	password := provided
	if password == "" {
		if term.IsTerminal(int(os.Stdin.Fd())) {
			fmt.Print("Password: ")
			data, err := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Println()
			if err != nil {
				return "", err
			}
			password = string(data)
			if confirm {
				fmt.Print("Repeat password: ")
				again, err := term.ReadPassword(int(os.Stdin.Fd()))
				fmt.Println()
				if err != nil {
					return "", err
				}
				if string(again) != password {
					return "", errors.New("passwords do not match")
				}
			}
		} else {
			reader := bufio.NewReader(os.Stdin)
			line, err := reader.ReadString('\n')
			if err != nil && line == "" {
				return "", err
			}
			password = strings.TrimSpace(line)
		}
	}
	if err := auth.ValidatePassword(password); err != nil {
		return "", err
	}
	return password, nil
}

func newID() string { return uuid.NewString() }
