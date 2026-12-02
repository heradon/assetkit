// Package backup creates and restores consistent AssetKit backups.
package backup

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"assetkit/internal/config"
	"assetkit/internal/store"
)

// FormatVersion is the backup archive format version.
const FormatVersion = 1

// Manifest describes the contents of a backup archive.
type Manifest struct {
	FormatVersion int      `json:"format_version"`
	AppVersion    string   `json:"app_version"`
	SchemaVersion int      `json:"schema_version"`
	CreatedAt     string   `json:"created_at"`
	Attachments   int      `json:"attachments"`
	Includes      []string `json:"includes"`
}

// Info is a listed backup file.
type Info struct {
	Name     string   `json:"name"`
	Size     int64    `json:"size"`
	Modified string   `json:"modified"`
	Manifest Manifest `json:"manifest"`
}

// Create writes a consistent backup archive and returns its path.
func Create(ctx context.Context, db *store.DB, cfg *config.Config, appVersion string) (string, error) {
	dir := cfg.BackupsPath()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create backup directory: %w", err)
	}
	work, err := os.MkdirTemp(dir, ".work-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)

	snapshot := filepath.Join(work, "assetkit.db")
	escaped := strings.ReplaceAll(filepath.ToSlash(snapshot), "'", "''")
	if _, err := db.ExecContext(ctx, "VACUUM INTO '"+escaped+"'"); err != nil {
		return "", fmt.Errorf("create database snapshot: %w", err)
	}
	schemaVersion, err := db.SchemaVersion(ctx)
	if err != nil {
		return "", err
	}

	attachments := 0
	attachmentsDir := cfg.AttachmentsPath()
	workAttachments := filepath.Join(work, "attachments")
	if err := os.MkdirAll(workAttachments, 0o755); err != nil {
		return "", err
	}
	// Copy exactly the attachments referenced by the database snapshot so the
	// archive never contains dangling references or unreferenced orphans.
	names, err := snapshotAttachmentNames(snapshot)
	if err != nil {
		return "", fmt.Errorf("read attachments from snapshot: %w", err)
	}
	for _, name := range names {
		src := filepath.Join(attachmentsDir, name)
		if _, err := os.Stat(src); err != nil {
			return "", fmt.Errorf("attachment %s referenced by the database is missing: %w", name, err)
		}
		if err := copyFile(src, filepath.Join(workAttachments, name)); err != nil {
			return "", err
		}
	}
	attachments = len(names)

	cfgData, err := yaml.Marshal(cfg)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(work, "assetkit.yaml"), cfgData, 0o600); err != nil {
		return "", err
	}
	manifest := Manifest{
		FormatVersion: FormatVersion,
		AppVersion:    appVersion,
		SchemaVersion: schemaVersion,
		CreatedAt:     time.Now().UTC().Format(time.RFC3339),
		Attachments:   attachments,
		Includes:      []string{"database", "attachments", "config", "manifest"},
	}
	manifestData, _ := json.MarshalIndent(manifest, "", "  ")
	if err := os.WriteFile(filepath.Join(work, "manifest.json"), manifestData, 0o600); err != nil {
		return "", err
	}

	name := "assetkit-backup-" + time.Now().UTC().Format("20060102-150405") + ".zip"
	target := filepath.Join(dir, name)
	if err := writeArchive(target, work); err != nil {
		_ = os.Remove(target)
		return "", err
	}
	return target, nil
}

// snapshotAttachmentNames lists the attachment files referenced by the
// database snapshot.
func snapshotAttachmentNames(snapshot string) ([]string, error) {
	dsn := "file:" + filepath.ToSlash(snapshot) + "?_pragma=query_only(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT stored_name FROM attachments ORDER BY stored_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		if name != "" {
			names = append(names, name)
		}
	}
	return names, rows.Err()
}

func writeArchive(target, work string) error {
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	zw := zip.NewWriter(out)
	addFile := func(name, path string) error {
		src, err := os.Open(path)
		if err != nil {
			return err
		}
		defer src.Close()
		info, err := src.Stat()
		if err != nil {
			return err
		}
		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		hdr.Name = name
		hdr.Method = zip.Deflate
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		_, err = io.Copy(w, src)
		return err
	}
	if err := addFile("assetkit.db", filepath.Join(work, "assetkit.db")); err != nil {
		return err
	}
	if err := addFile("manifest.json", filepath.Join(work, "manifest.json")); err != nil {
		return err
	}
	if err := addFile("assetkit.yaml", filepath.Join(work, "assetkit.yaml")); err != nil {
		return err
	}
	attachmentsDir := filepath.Join(work, "attachments")
	if entries, err := os.ReadDir(attachmentsDir); err == nil {
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			if err := addFile("attachments/"+entry.Name(), filepath.Join(attachmentsDir, entry.Name())); err != nil {
				return err
			}
		}
	}
	return zw.Close()
}

// Validate checks an archive without modifying any data.
func Validate(archivePath string) (*Manifest, error) {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return nil, fmt.Errorf("open backup: %w", err)
	}
	defer zr.Close()
	var manifest *Manifest
	hasDB := false
	for _, f := range zr.File {
		if !safeArchiveName(f.Name) {
			return nil, fmt.Errorf("backup contains an unsafe path: %s", f.Name)
		}
		if f.Name == "manifest.json" {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			var m Manifest
			err = json.NewDecoder(rc).Decode(&m)
			rc.Close()
			if err != nil {
				return nil, fmt.Errorf("invalid manifest: %w", err)
			}
			manifest = &m
		}
		if f.Name == "assetkit.db" {
			hasDB = true
		}
	}
	if manifest == nil {
		return nil, errors.New("backup has no manifest.json")
	}
	if !hasDB {
		return nil, errors.New("backup has no database")
	}
	if manifest.FormatVersion != FormatVersion {
		return nil, fmt.Errorf("unsupported backup format version %d", manifest.FormatVersion)
	}
	return manifest, nil
}

func safeArchiveName(name string) bool {
	if name == "" {
		return false
	}
	clean := strings.ReplaceAll(name, "\\", "/")
	if strings.HasPrefix(clean, "/") || strings.Contains(clean, "../") || clean == ".." {
		return false
	}
	if len(clean) > 1 && clean[1] == ':' {
		return false
	}
	return true
}

// Restore replaces the database and attachments with the archive contents.
// The caller must ensure the server is stopped.
func Restore(archivePath string, cfg *config.Config, appVersion string) error {
	manifest, err := Validate(archivePath)
	if err != nil {
		return err
	}
	currentSchema, err := readSchemaVersion(cfg.DBPath())
	if err != nil && !os.IsNotExist(err) {
		// A missing database is fine; other errors are not.
		if !strings.Contains(err.Error(), "no such file") {
			return err
		}
	}
	if currentSchema > 0 && manifest.SchemaVersion > currentSchema && manifest.AppVersion != "" {
		// Allow restoring newer backups: migrations run on next start. Warn only.
		fmt.Printf("warning: backup schema version %d is newer than the local database (%d)\n", manifest.SchemaVersion, currentSchema)
	}
	work, err := os.MkdirTemp(cfg.BackupsPath(), ".restore-")
	if err != nil {
		if err := os.MkdirAll(cfg.BackupsPath(), 0o755); err != nil {
			return err
		}
		work, err = os.MkdirTemp(cfg.BackupsPath(), ".restore-")
		if err != nil {
			return err
		}
	}
	defer os.RemoveAll(work)
	if err := extractArchive(archivePath, work); err != nil {
		return err
	}
	dbPath := filepath.Join(work, "assetkit.db")
	if err := verifyDatabase(dbPath); err != nil {
		return fmt.Errorf("backup database failed validation: %w", err)
	}
	// Safety copy of the current database before replacing it.
	if _, statErr := os.Stat(cfg.DBPath()); statErr == nil {
		snapshot := filepath.Join(work, "previous.db")
		if err := copyFile(cfg.DBPath(), snapshot); err == nil {
			prev := filepath.Join(cfg.BackupsPath(), "pre-restore-"+time.Now().UTC().Format("20060102-150405")+".db")
			_ = copyFile(snapshot, prev)
		}
	}
	// Replace database atomically.
	tmpDB := cfg.DBPath() + ".restore"
	if err := copyFile(dbPath, tmpDB); err != nil {
		return err
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		_ = os.Remove(cfg.DBPath() + suffix)
	}
	if err := os.Remove(cfg.DBPath()); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(tmpDB, cfg.DBPath()); err != nil {
		return err
	}
	// Replace attachments. The archive defines the complete set, so a backup
	// without attachments intentionally clears the directory.
	attachmentsDir := cfg.AttachmentsPath()
	extractedAttachments := filepath.Join(work, "attachments")
	if err := os.RemoveAll(attachmentsDir); err != nil {
		return err
	}
	if err := os.MkdirAll(attachmentsDir, 0o755); err != nil {
		return err
	}
	if entries, err := os.ReadDir(extractedAttachments); err == nil {
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			if err := copyFile(filepath.Join(extractedAttachments, entry.Name()), filepath.Join(attachmentsDir, entry.Name())); err != nil {
				return err
			}
		}
	}
	fmt.Printf("restore complete: schema version %d, %d attachment(s)\n", manifest.SchemaVersion, manifest.Attachments)
	return nil
}

func extractArchive(archivePath, dst string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if !safeArchiveName(f.Name) {
			return fmt.Errorf("unsafe path in archive: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			continue
		}
		target := filepath.Join(dst, filepath.FromSlash(f.Name))
		if !strings.HasPrefix(target, filepath.Clean(dst)+string(os.PathSeparator)) {
			return fmt.Errorf("path traversal detected: %s", f.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, io.LimitReader(rc, 8<<30))
		out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}

func verifyDatabase(path string) error {
	dsn := "file:" + filepath.ToSlash(path) + "?_pragma=query_only(1)&_time_format=sqlite"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	var result string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return fmt.Errorf("integrity check failed: %s", result)
	}
	var users int
	if err := db.QueryRow("SELECT COUNT(*) FROM users").Scan(&users); err != nil {
		return fmt.Errorf("missing users table: %w", err)
	}
	return nil
}

func readSchemaVersion(dbPath string) (int, error) {
	if _, err := os.Stat(dbPath); err != nil {
		return 0, err
	}
	dsn := "file:" + filepath.ToSlash(dbPath) + "?_pragma=query_only(1)&_time_format=sqlite"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var v sql.NullInt64
	err = db.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&v)
	if err != nil {
		return 0, err
	}
	return int(v.Int64), nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// List returns all backup archives in the configured directory.
func List(dir string) ([]Info, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []Info{}, nil
		}
		return nil, err
	}
	out := []Info{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".zip") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		info, err := entry.Info()
		if err != nil {
			continue
		}
		item := Info{Name: entry.Name(), Size: info.Size(), Modified: info.ModTime().UTC().Format(time.RFC3339)}
		if manifest, err := Validate(path); err == nil {
			item.Manifest = *manifest
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

// Prune removes the oldest archives so that at most keep remain.
func Prune(dir string, keep int) error {
	if keep < 1 {
		keep = 1
	}
	items, err := List(dir)
	if err != nil {
		return err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	for len(items) > keep {
		path := filepath.Join(dir, items[0].Name)
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		items = items[1:]
	}
	return nil
}
