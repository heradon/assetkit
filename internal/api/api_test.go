package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"assetkit/internal/api"
	"assetkit/internal/backup"
	"assetkit/internal/config"
	"assetkit/internal/store"
)

type testEnv struct {
	t      *testing.T
	server *httptest.Server
	cfg    *config.Config
	db     *store.DB
	client *testClient
	closed bool
}

type testClient struct {
	t      *testing.T
	base   string
	http   *http.Client
	csrf   string
	bearer string
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Default()
	cfg.Storage.DataDir = dir
	cfg.Storage.Database = filepath.Join(dir, "assetkit.db")
	cfg.Storage.AttachmentsDir = filepath.Join(dir, "attachments")
	cfg.Backup.Directory = filepath.Join(dir, "backups")
	cfg.Backup.Enabled = false
	cfg.Uploads.MaxFileSizeMB = 5
	cfg.Server.BodyLimitMB = 8
	cfg.Auth.SessionHours = 1
	db, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	for _, d := range []string{cfg.AttachmentsPath(), cfg.BackupsPath()} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}
	server := httptest.NewServer(api.New(db, cfg, "test").Handler())
	env := &testEnv{t: t, server: server, cfg: cfg, db: db}
	t.Cleanup(func() {
		if env.closed {
			return
		}
		server.Close()
		db.Close()
	})
	env.client = env.newClient()
	return env
}

func (e *testEnv) newClient() *testClient {
	jar, _ := cookiejar.New(nil)
	return &testClient{t: e.t, base: e.server.URL, http: &http.Client{Jar: jar, Timeout: 20 * time.Second}}
}

func (c *testClient) request(method, path string, body any) (int, map[string]any, []byte) {
	c.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			c.t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.base+path, reader)
	if err != nil {
		c.t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	var parsed map[string]any
	_ = json.Unmarshal(data, &parsed)
	return resp.StatusCode, parsed, data
}

func (c *testClient) mustStatus(method, path string, body any, want int) map[string]any {
	c.t.Helper()
	status, parsed, raw := c.request(method, path, body)
	if status != want {
		c.t.Fatalf("%s %s: expected status %d, got %d: %s", method, path, want, status, string(raw))
	}
	return parsed
}

func (e *testEnv) setup() *testClient {
	e.t.Helper()
	status, parsed, raw := e.client.request("GET", "/api/v1/meta", nil)
	if status != 200 {
		e.t.Fatalf("meta: %d %s", status, raw)
	}
	if parsed["setup_required"] != true {
		e.t.Fatalf("fresh instance should require setup")
	}
	result := e.client.mustStatus("POST", "/api/v1/setup", map[string]any{
		"admin": map[string]any{
			"username": "admin", "password": "SuperSecret123!", "display_name": "Administrator",
		},
		"settings":     map[string]any{"app_name": "AssetKit Test"},
		"template_ids": []string{"builtin:standard-infrastructure"},
	}, http.StatusCreated)
	csrf, _ := result["csrf_token"].(string)
	if csrf == "" {
		e.t.Fatalf("setup did not return a csrf token")
	}
	e.client.csrf = csrf
	return e.client
}

func (e *testEnv) login(username, password string) *testClient {
	e.t.Helper()
	client := e.newClient()
	result := client.mustStatus("POST", "/api/v1/auth/login", map[string]any{
		"username": username, "password": password,
	}, http.StatusOK)
	csrf, _ := result["csrf_token"].(string)
	if csrf == "" {
		e.t.Fatalf("login did not return a csrf token")
	}
	client.csrf = csrf
	return client
}

func firstAssetTypeID(t *testing.T, client *testClient, key string) string {
	t.Helper()
	_, parsed, raw := client.request("GET", "/api/v1/asset-types/"+key, nil)
	id, _ := parsed["id"].(string)
	if id == "" {
		t.Fatalf("asset type %s not found: %s", key, raw)
	}
	return id
}

func TestSetupAuthAndPermissions(t *testing.T) {
	env := newTestEnv(t)
	anonymous := env.newClient()

	status, _, _ := anonymous.request("GET", "/api/v1/meta", nil)
	if status != http.StatusOK {
		t.Fatalf("meta endpoint failed: %d", status)
	}

	admin := env.setup()

	// After setup, unauthenticated access is rejected.
	status, _, _ = anonymous.request("GET", "/api/v1/assets", nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("expected 401 for anonymous assets after setup, got %d", status)
	}

	_, parsed, raw := admin.request("GET", "/api/v1/asset-types", nil)
	if parsed["total"].(float64) < 12 {
		t.Fatalf("expected at least 12 builtin asset types, got %s", raw)
	}

	admin.mustStatus("POST", "/api/v1/users", map[string]any{
		"username": "viewer1", "password": "ViewerSecret123", "role": "viewer",
	}, http.StatusCreated)

	viewer := env.login("viewer1", "ViewerSecret123")
	viewer.mustStatus("GET", "/api/v1/assets", nil, http.StatusOK)
	viewer.mustStatus("POST", "/api/v1/assets", map[string]any{
		"name": "forbidden", "asset_type": "physical_server",
	}, http.StatusForbidden)

	// CSRF protection: a cookie authenticated mutation without the header fails.
	viewer.csrf = ""
	viewer.mustStatus("POST", "/api/v1/assets", map[string]any{
		"name": "csrf", "asset_type": "physical_server",
	}, http.StatusForbidden)

	// Setup cannot be repeated.
	anonymous.mustStatus("POST", "/api/v1/setup", map[string]any{}, http.StatusConflict)
}

func TestAssetValidationAndPartialUpdate(t *testing.T) {
	env := newTestEnv(t)
	client := env.setup()

	created := client.mustStatus("POST", "/api/v1/assets", map[string]any{
		"name":       "docker01",
		"asset_type": "physical_server",
		"status":     "in_use",
		"tags":       []string{"smoke", "debian"},
		"fields": map[string]any{
			"manufacturer": "Dell",
			"ram_mb":       16384,
			"ip_address":   "192.168.11.160",
			"cpu_cores":    8,
			"installed_software": []any{
				map[string]any{"name": "nginx", "version": "1.26.3", "architecture": "amd64"},
				map[string]any{"name": "openssl", "version": "3.5.4", "architecture": "amd64"},
			},
		},
	}, http.StatusCreated)
	assetID, _ := created["id"].(string)

	// Canonical values.
	fields := created["fields"].(map[string]any)
	if fields["ip_address"] != "192.168.11.160" {
		t.Fatalf("unexpected canonical ip: %v", fields["ip_address"])
	}
	if rows, ok := fields["installed_software"].([]any); !ok || len(rows) != 2 {
		t.Fatalf("table value was not stored as a list: %v", fields["installed_software"])
	}

	// Unknown fields and constraint violations are rejected.
	client.mustStatus("POST", "/api/v1/assets", map[string]any{
		"name": "bad", "asset_type": "physical_server",
		"fields": map[string]any{"does_not_exist": 1},
	}, http.StatusUnprocessableEntity)
	client.mustStatus("POST", "/api/v1/assets", map[string]any{
		"name": "bad", "asset_type": "physical_server",
		"fields": map[string]any{"cpu_cores": 0},
	}, http.StatusUnprocessableEntity)
	client.mustStatus("POST", "/api/v1/assets", map[string]any{
		"name": "bad", "asset_type": "physical_server",
		"fields": map[string]any{"installed_software": []any{map[string]any{"name": "x"}}},
	}, http.StatusUnprocessableEntity)

	// Partial update only touches the provided fields.
	client.mustStatus("PATCH", "/api/v1/assets/"+assetID, map[string]any{
		"description": "updated",
	}, http.StatusOK)
	_, after, _ := client.request("GET", "/api/v1/assets/"+assetID, nil)
	afterFields := after["fields"].(map[string]any)
	if afterFields["ram_mb"].(float64) != 16384 || afterFields["os"] != nil {
		t.Fatalf("partial update lost or invented values: %v", afterFields)
	}
	if after["description"] != "updated" {
		t.Fatalf("description was not updated")
	}

	// Container has a required field.
	client.mustStatus("POST", "/api/v1/assets", map[string]any{
		"name": "ct1", "asset_type": "container",
		"fields": map[string]any{"runtime": "Docker"},
	}, http.StatusUnprocessableEntity)
	ct := client.mustStatus("POST", "/api/v1/assets", map[string]any{
		"name": "ct1", "asset_type": "container",
		"fields": map[string]any{"container_id": "abc", "runtime": "Docker"},
	}, http.StatusCreated)
	ctID := ct["id"].(string)
	client.mustStatus("PATCH", "/api/v1/assets/"+ctID, map[string]any{
		"fields": map[string]any{"container_id": nil},
	}, http.StatusUnprocessableEntity)
}

func TestUpsertIdentityAndHistory(t *testing.T) {
	env := newTestEnv(t)
	client := env.setup()

	payload := map[string]any{
		"source": "ansible", "external_id": "docker01",
		"name": "docker01", "asset_type": "physical_server",
		"fields": map[string]any{"ram_mb": 16384, "os": "Debian", "os_version": "13"},
	}
	first := client.mustStatus("POST", "/api/v1/assets/upsert", payload, http.StatusCreated)
	id := first["id"].(string)

	// A manual field that is not part of later inventory payloads must survive.
	client.mustStatus("PATCH", "/api/v1/assets/"+id, map[string]any{
		"fields": map[string]any{"manufacturer": "Dell"},
	}, http.StatusOK)

	second := client.mustStatus("POST", "/api/v1/assets/upsert", map[string]any{
		"source": "ansible", "external_id": "docker01",
		"fields": map[string]any{"ram_mb": 32768},
	}, http.StatusOK)
	if second["id"] != id {
		t.Fatalf("upsert did not reuse the asset identity: %v", second["id"])
	}
	_, asset, _ := client.request("GET", "/api/v1/assets/"+id, nil)
	fields := asset["fields"].(map[string]any)
	if fields["manufacturer"] != "Dell" || fields["os"] != "Debian" {
		t.Fatalf("partial upsert deleted fields: %v", fields)
	}
	if asset["name"] != "docker01" || asset["inventory_source"] != "ansible" {
		t.Fatalf("upsert did not refresh inventory metadata: %v", asset)
	}

	// An identical upsert must not create additional history entries.
	_, historyBefore, _ := client.request("GET", "/api/v1/assets/"+id+"/history?per_page=100", nil)
	client.mustStatus("POST", "/api/v1/assets/upsert", map[string]any{
		"source": "ansible", "external_id": "docker01",
		"fields": map[string]any{"ram_mb": 32768},
	}, http.StatusOK)
	_, historyAfter, _ := client.request("GET", "/api/v1/assets/"+id+"/history?per_page=100", nil)
	if historyBefore["total"].(float64) != historyAfter["total"].(float64) {
		t.Fatalf("redundant history entries were created: %v -> %v", historyBefore["total"], historyAfter["total"])
	}

	// Bulk upsert reports per item results.
	bulk := client.mustStatus("POST", "/api/v1/assets/bulk-upsert", map[string]any{
		"assets": []any{
			map[string]any{"source": "ansible", "external_id": "bulk1", "name": "bulk1", "asset_type": "physical_server"},
			map[string]any{"source": "ansible", "external_id": "bulk2", "name": "bulk2", "asset_type": "does_not_exist"},
		},
	}, http.StatusOK)
	if bulk["created"].(float64) != 1 || bulk["failed"].(float64) != 1 {
		t.Fatalf("unexpected bulk result: %v", bulk)
	}
}

func TestFiltersReferencesAndMerge(t *testing.T) {
	env := newTestEnv(t)
	client := env.setup()

	server := client.mustStatus("POST", "/api/v1/assets", map[string]any{
		"name": "pve01", "asset_type": "physical_server",
		"fields": map[string]any{
			"ram_mb": 65536,
			"installed_software": []any{
				map[string]any{"name": "openssl", "version": "3.5.4"},
			},
		},
	}, http.StatusCreated)
	serverID := server["id"].(string)

	vm := client.mustStatus("POST", "/api/v1/assets", map[string]any{
		"name": "docker01", "asset_type": "virtual_machine",
		"fields": map[string]any{"hypervisor": serverID, "ram_mb": 8192},
	}, http.StatusCreated)
	vmID := vm["id"].(string)

	_, backlinks, _ := client.request("GET", "/api/v1/assets/"+serverID+"/backlinks", nil)
	list := backlinks["backlinks"].([]any)
	if len(list) != 1 {
		t.Fatalf("expected one backlink, got %v", backlinks)
	}
	link := list[0].(map[string]any)
	if link["field"] != "hypervisor" || link["asset_id"] != vmID {
		t.Fatalf("unexpected backlink: %v", link)
	}

	filters := `[{"field":"ram_mb","op":"gt","value":20000}]`
	status, page, raw := client.request("GET", "/api/v1/assets?filters="+url.QueryEscape(filters), nil)
	if status != 200 {
		t.Fatalf("numeric filter failed: %d %s", status, raw)
	}
	if page["total"].(float64) != 1 {
		t.Fatalf("numeric filter returned %v items", page["total"])
	}
	tableFilters := `[{"field":"installed_software","op":"contains","value":"openssl"}]`
	_, tablePage, _ := client.request("GET", "/api/v1/assets?filters="+url.QueryEscape(tableFilters), nil)
	if tablePage["total"].(float64) != 1 {
		t.Fatalf("table filter returned %v items", tablePage["total"])
	}

	// Deleting a referenced asset is blocked unless references are detached.
	client.mustStatus("DELETE", "/api/v1/assets/"+serverID, nil, http.StatusConflict)
	client.mustStatus("DELETE", "/api/v1/assets/"+serverID+"?detach_refs=true", nil, http.StatusNoContent)
	_, vmAfter, _ := client.request("GET", "/api/v1/assets/"+vmID, nil)
	if vmAfter["fields"].(map[string]any)["hypervisor"] != nil {
		t.Fatalf("reference was not detached: %v", vmAfter["fields"])
	}

	// Merge moves data and records a merge entry.
	target := client.mustStatus("POST", "/api/v1/assets", map[string]any{
		"name": "merged-target", "asset_type": "physical_server",
	}, http.StatusCreated)
	source := client.mustStatus("POST", "/api/v1/assets", map[string]any{
		"name": "merged-source", "asset_type": "physical_server",
		"fields": map[string]any{"manufacturer": "HP"},
	}, http.StatusCreated)
	mergeStatus, mergeBody, raw := client.request("POST", "/api/v1/assets/"+target["id"].(string)+"/merge", map[string]any{
		"source_asset_id": source["id"].(string),
	})
	if mergeStatus != http.StatusOK {
		t.Fatalf("merge failed: %d %s", mergeStatus, raw)
	}
	if mergeBody["status"] != "merged" {
		t.Fatalf("unexpected merge response: %v", mergeBody)
	}
	client.mustStatus("GET", "/api/v1/assets/"+source["id"].(string), nil, http.StatusNotFound)
}

func TestTemplateConflicts(t *testing.T) {
	env := newTestEnv(t)
	client := env.setup()

	// Re-importing the builtin template must be idempotent.
	builtin, err := os.ReadFile(filepath.Join("..", "..", "templates", "standard-infrastructure.json"))
	if err != nil {
		t.Fatalf("read builtin template: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(builtin, &doc); err != nil {
		t.Fatalf("decode template: %v", err)
	}
	result := client.mustStatus("POST", "/api/v1/templates/import", map[string]any{"content": doc}, http.StatusOK)
	report := result["report"].(map[string]any)
	if len(report["conflicts"].([]any)) != 0 {
		t.Fatalf("builtin template should import without conflicts: %v", report)
	}

	// A conflicting definition must be rejected until it is resolved.
	conflicting := map[string]any{
		"format_version": 1,
		"name":           "Conflicting",
		"custom_fields": []any{
			map[string]any{"key": "ram_mb", "label": "RAM Text", "type": "text"},
		},
		"asset_types": []any{},
	}
	status, body, raw := client.request("POST", "/api/v1/templates/import", map[string]any{"content": conflicting})
	if status != http.StatusConflict {
		t.Fatalf("expected template conflict, got %d %s", status, raw)
	}
	if body["error"].(map[string]any)["code"] != "template_conflicts" {
		t.Fatalf("unexpected conflict response: %s", raw)
	}
	// Reuse resolves the conflict without changing the existing field.
	client.mustStatus("POST", "/api/v1/templates/import", map[string]any{
		"content": conflicting, "resolutions": map[string]string{"ram_mb": "reuse"},
	}, http.StatusOK)
	client.mustStatus("GET", "/api/v1/custom-fields/ram_mb", nil, http.StatusOK)
}

func TestCSVImportAndExport(t *testing.T) {
	env := newTestEnv(t)
	client := env.setup()

	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	filePart, err := writer.CreateFormFile("file", "assets.csv")
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	csvData := "name;ram_mb;manufacturer\ncsv-server-1;32768;Dell\ncsv-server-2;4096;HP\n"
	if _, err := filePart.Write([]byte(csvData)); err != nil {
		t.Fatalf("write csv: %v", err)
	}
	options := map[string]any{
		"asset_type": "physical_server",
		"mapping": map[string]string{
			"name": "name", "ram_mb": "field:ram_mb", "manufacturer": "field:manufacturer",
		},
	}
	optionsJSON, _ := json.Marshal(options)
	if err := writer.WriteField("options", string(optionsJSON)); err != nil {
		t.Fatalf("write options: %v", err)
	}
	writer.Close()

	req, _ := http.NewRequest("POST", env.server.URL+"/api/v1/import/csv", &buffer)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("X-CSRF-Token", client.csrf)
	resp, err := client.http.Do(req)
	if err != nil {
		t.Fatalf("csv import: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("csv import status %d: %s", resp.StatusCode, body)
	}
	var importResult map[string]any
	_ = json.Unmarshal(body, &importResult)
	if importResult["created"].(float64) != 2 || importResult["failed"].(float64) != 0 {
		t.Fatalf("unexpected csv import result: %s", body)
	}

	status, _, exportBody := client.request("GET", "/api/v1/export/assets.csv", nil)
	if status != 200 {
		t.Fatalf("csv export failed: %d", status)
	}
	if !strings.Contains(string(exportBody), "csv-server-1") {
		t.Fatalf("csv export does not contain imported asset: %s", exportBody)
	}
}

func TestBackupCreateAndRestore(t *testing.T) {
	env := newTestEnv(t)
	client := env.setup()
	created := client.mustStatus("POST", "/api/v1/assets", map[string]any{
		"name": "backup-asset", "asset_type": "physical_server",
		"fields": map[string]any{"ram_mb": 8192},
	}, http.StatusCreated)
	assetID := created["id"].(string)

	archive, err := backup.Create(context.Background(), env.db, env.cfg, "test")
	if err != nil {
		t.Fatalf("create backup: %v", err)
	}
	manifest, err := backup.Validate(archive)
	if err != nil {
		t.Fatalf("validate backup: %v", err)
	}
	if manifest.SchemaVersion < 1 {
		t.Fatalf("unexpected schema version: %d", manifest.SchemaVersion)
	}

	// Restore into a fresh data directory of the same instance after closing it.
	env.server.Close()
	env.db.Close()
	env.closed = true
	if err := backup.Restore(archive, env.cfg, "test"); err != nil {
		t.Fatalf("restore backup: %v", err)
	}
	restored, err := store.Open(env.cfg.DBPath())
	if err != nil {
		t.Fatalf("reopen restored database: %v", err)
	}
	defer restored.Close()
	var name string
	if err := restored.QueryRow(`SELECT name FROM assets WHERE id = ?`, assetID).Scan(&name); err != nil {
		t.Fatalf("restored asset missing: %v", err)
	}
	if name != "backup-asset" {
		t.Fatalf("unexpected restored asset name %q", name)
	}
}

func TestSetupWithUploadedTemplate(t *testing.T) {
	env := newTestEnv(t)
	content := map[string]any{
		"format_version": 1,
		"name":           "Solar",
		"description":    "Uploaded during setup",
		"author":         "Test",
		"version":        "1.0.0",
		"custom_fields": []any{
			map[string]any{"key": "panel_count", "label": "Panels", "type": "integer", "validation": map[string]any{"min": 0}},
			map[string]any{"key": "inverter", "label": "Wechselrichter", "type": "text"},
		},
		"asset_types": []any{
			map[string]any{
				"key": "solar_plant", "name": "Solaranlage",
				"fields": []any{
					map[string]any{"field": "panel_count", "required": true, "position": 10},
					map[string]any{"field": "inverter", "position": 20},
				},
			},
		},
	}
	result := env.client.mustStatus("POST", "/api/v1/setup", map[string]any{
		"admin":    map[string]any{"username": "admin", "password": "SuperSecret123!"},
		"settings": map[string]any{"app_name": "Solar"},
		"templates": []any{
			map[string]any{"name": "solar.json", "content": content},
		},
	}, http.StatusCreated)
	if csrf, _ := result["csrf_token"].(string); csrf != "" {
		env.client.csrf = csrf
	}
	env.client.mustStatus("GET", "/api/v1/asset-types/solar_plant", nil, http.StatusOK)

	// The required field is enforced by the imported type.
	env.client.mustStatus("POST", "/api/v1/assets", map[string]any{
		"name": "pv1", "asset_type": "solar_plant",
	}, http.StatusUnprocessableEntity)
	created := env.client.mustStatus("POST", "/api/v1/assets", map[string]any{
		"name": "pv1", "asset_type": "solar_plant",
		"fields": map[string]any{"panel_count": 24, "inverter": "SMA"},
	}, http.StatusCreated)
	if created["fields"].(map[string]any)["panel_count"].(float64) != 24 {
		t.Fatalf("unexpected imported field value: %v", created["fields"])
	}
}

func TestCustomFieldTypeChangeAndRuleValidation(t *testing.T) {
	env := newTestEnv(t)
	client := env.setup()

	client.mustStatus("POST", "/api/v1/custom-fields", map[string]any{
		"key": "power_kw", "label": "Leistung", "type": "text",
	}, http.StatusCreated)
	client.mustStatus("PUT", "/api/v1/asset-types/other/fields", map[string]any{
		"fields": []any{map[string]any{"field": "power_kw", "required": false}},
	}, http.StatusOK)

	asset := client.mustStatus("POST", "/api/v1/assets", map[string]any{
		"name": "machine", "asset_type": "other",
		"fields": map[string]any{"power_kw": "12.5"},
	}, http.StatusCreated)
	assetID := asset["id"].(string)

	// A non-lossless type change is rejected.
	client.mustStatus("PATCH", "/api/v1/custom-fields/power_kw", map[string]any{
		"type": "integer",
	}, http.StatusUnprocessableEntity)

	// A lossless conversion is applied to all existing values.
	client.mustStatus("PATCH", "/api/v1/custom-fields/power_kw", map[string]any{
		"type": "decimal",
	}, http.StatusOK)
	_, after, _ := client.request("GET", "/api/v1/assets/"+assetID, nil)
	if after["fields"].(map[string]any)["power_kw"].(float64) != 12.5 {
		t.Fatalf("converted value is wrong: %v", after["fields"])
	}

	// Stricter validation rules are checked against existing data.
	client.mustStatus("PATCH", "/api/v1/custom-fields/power_kw", map[string]any{
		"validation": map[string]any{"min": 100},
	}, http.StatusUnprocessableEntity)
	client.mustStatus("PATCH", "/api/v1/custom-fields/power_kw", map[string]any{
		"validation": map[string]any{"min": 1},
	}, http.StatusOK)
}

func TestAdminProtectionsAndAPITokens(t *testing.T) {
	env := newTestEnv(t)
	admin := env.setup()

	editor := admin.mustStatus("POST", "/api/v1/users", map[string]any{
		"username": "ed1", "password": "EditorSecret123", "role": "editor",
	}, http.StatusCreated)
	editorID := editor["id"].(string)

	created := admin.mustStatus("POST", "/api/v1/tokens", map[string]any{
		"name": "editor-token", "scope": "write", "user_id": editorID,
	}, http.StatusCreated)
	token, _ := created["token"].(string)
	if token == "" {
		t.Fatalf("token was not returned on creation")
	}

	// A write token may create assets but never administer users.
	tokenClient := env.newClient()
	tokenClient.bearer = token
	tokenClient.mustStatus("GET", "/api/v1/assets", nil, http.StatusOK)
	tokenClient.mustStatus("POST", "/api/v1/assets", map[string]any{
		"name": "via-token", "asset_type": "physical_server",
	}, http.StatusCreated)
	tokenClient.mustStatus("POST", "/api/v1/users", map[string]any{
		"username": "nope", "password": "NopeSecret123", "role": "admin",
	}, http.StatusForbidden)
	tokenClient.mustStatus("DELETE", "/api/v1/asset-types/physical_server", nil, http.StatusForbidden)

	// A read-scoped token cannot write.
	readToken := admin.mustStatus("POST", "/api/v1/tokens", map[string]any{
		"name": "read-token", "scope": "read",
	}, http.StatusCreated)["token"].(string)
	readClient := env.newClient()
	readClient.bearer = readToken
	readClient.mustStatus("GET", "/api/v1/assets", nil, http.StatusOK)
	readClient.mustStatus("POST", "/api/v1/assets", map[string]any{
		"name": "read-only", "asset_type": "physical_server",
	}, http.StatusForbidden)

	// The last active administrator cannot be disabled or deleted.
	me := admin.mustStatus("GET", "/api/v1/auth/me", nil, http.StatusOK)
	adminID := me["user"].(map[string]any)["id"].(string)
	admin.mustStatus("PATCH", "/api/v1/users/"+adminID, map[string]any{"active": false}, http.StatusConflict)
	admin.mustStatus("DELETE", "/api/v1/users/"+adminID, nil, http.StatusConflict)

	// Disabling a user invalidates sessions and API tokens immediately.
	editorSession := env.login("ed1", "EditorSecret123")
	admin.mustStatus("PATCH", "/api/v1/users/"+editorID, map[string]any{"active": false}, http.StatusOK)
	editorSession.mustStatus("GET", "/api/v1/assets", nil, http.StatusUnauthorized)
	tokenClient.mustStatus("GET", "/api/v1/assets", nil, http.StatusUnauthorized)
}

func TestAssetTypeFieldMetadata(t *testing.T) {
	env := newTestEnv(t)
	client := env.setup()

	fieldsByKey := func(typeKey string) map[string]map[string]any {
		status, parsed, raw := client.request("GET", "/api/v1/asset-types/"+typeKey, nil)
		if status != http.StatusOK {
			t.Fatalf("asset type %s: %d %s", typeKey, status, raw)
		}
		fields, ok := parsed["fields"].([]any)
		if !ok {
			t.Fatalf("asset type %s has no fields: %s", typeKey, raw)
		}
		out := map[string]map[string]any{}
		for _, item := range fields {
			field := item.(map[string]any)
			out[field["key"].(string)] = field
		}
		return out
	}

	physical := fieldsByKey("physical_server")
	for key, wantColumns := range map[string][]string{
		"installed_software": {"name", "version", "architecture"},
		"disks":              {"name", "size_gb", "kind", "serial"},
		"network_interfaces": {"name", "mac", "ip", "speed_mbit"},
	} {
		field, ok := physical[key]
		if !ok {
			t.Fatalf("field %s missing in physical_server", key)
		}
		columns, ok := field["columns"].([]any)
		if !ok || len(columns) != len(wantColumns) {
			t.Fatalf("field %s: expected %d columns, got %v", key, len(wantColumns), field["columns"])
		}
		for i, column := range columns {
			got := column.(map[string]any)["key"]
			if got != wantColumns[i] {
				t.Fatalf("field %s column %d: expected %s, got %v", key, i, wantColumns[i], got)
			}
		}
	}

	// Select options must be available as well so dropdowns render.
	container := fieldsByKey("container")
	runtime, ok := container["runtime"]
	if !ok {
		t.Fatalf("runtime field missing")
	}
	validation, ok := runtime["validation"].(map[string]any)
	if !ok {
		t.Fatalf("runtime field has no validation metadata: %v", runtime)
	}
	options, ok := validation["options"].([]any)
	if !ok || len(options) == 0 {
		t.Fatalf("runtime select options missing: %v", validation)
	}
}
