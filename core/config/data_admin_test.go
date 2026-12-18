package config

import (
	"testing"
	"time"
)

func TestImportTablesDoesNotDeadlockSingleConnection(t *testing.T) {
	db, err := NewDatabase(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec(`CREATE TABLE plugin_demo_import (id INTEGER PRIMARY KEY, name TEXT)`); err != nil {
		t.Fatal(err)
	}

	data := []byte(`{"version":"1","tables":[{"table":"plugin_demo_import","rows":[{"id":1,"name":"imported"}]}]}`)
	done := make(chan error, 1)
	go func() { done <- db.ImportTables(data, false) }()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ImportTables returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ImportTables deadlocked waiting for the only database connection")
	}
	defer db.Close()

	var name string
	if err := db.db.QueryRow(`SELECT name FROM plugin_demo_import WHERE id = 1`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name != "imported" {
		t.Fatalf("imported name = %q", name)
	}
}

func TestQueryTableRowsSearchesRowValues(t *testing.T) {
	db, err := NewDatabase(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if _, err := db.db.Exec(`CREATE TABLE plugin_demo_search (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT, note TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec(`INSERT INTO plugin_demo_search (name, note) VALUES (?, ?), (?, ?)`, "苹果", "红色水果", "香蕉", "黄色水果"); err != nil {
		t.Fatal(err)
	}

	rows, err := db.QueryTableRows("plugin_demo_search", 1, 20, "香蕉")
	if err != nil {
		t.Fatal(err)
	}
	if rows.Total != 1 || len(rows.Rows) != 1 {
		t.Fatalf("expected one matched row, got total=%d len=%d", rows.Total, len(rows.Rows))
	}
	if rows.Rows[0]["name"] != "香蕉" {
		t.Fatalf("unexpected matched row: %#v", rows.Rows[0])
	}
}

func TestQueryTableRowsSearchesTableMetadata(t *testing.T) {
	db, err := NewDatabase(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if _, err := db.db.Exec(`CREATE TABLE plugin_demo_meta (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec(`INSERT INTO plugin_demo_meta (name) VALUES (?), (?)`, "第一行", "第二行"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDataView(DataViewConfig{TableName: "plugin_demo_meta", ViewName: "客户资料", GroupName: "业务数据", Description: "客户数据表"}); err != nil {
		t.Fatal(err)
	}

	rows, err := db.QueryTableRows("plugin_demo_meta", 1, 20, "客户")
	if err != nil {
		t.Fatal(err)
	}
	if rows.Total != 2 || len(rows.Rows) != 2 {
		t.Fatalf("expected metadata match to return all rows, got total=%d len=%d", rows.Total, len(rows.Rows))
	}
}

func TestQueryTableRowsEscapesSearchWildcards(t *testing.T) {
	db, err := NewDatabase(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if _, err := db.db.Exec(`CREATE TABLE plugin_demo_escape (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec(`INSERT INTO plugin_demo_escape (name) VALUES (?), (?)`, "100%匹配", "1000匹配"); err != nil {
		t.Fatal(err)
	}

	rows, err := db.QueryTableRows("plugin_demo_escape", 1, 20, "100%")
	if err != nil {
		t.Fatal(err)
	}
	if rows.Total != 1 || len(rows.Rows) != 1 || rows.Rows[0]["name"] != "100%匹配" {
		t.Fatalf("expected literal wildcard match, got total=%d rows=%#v", rows.Total, rows.Rows)
	}
}

func TestDataAdminRejectsCoreAndCredentialTables(t *testing.T) {
	db, err := NewDatabase(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for _, table := range []string{
		"adapters", "developer_apps", "developer_app_audit", "system_settings",
		"users", "user_accounts", "web_chat_users", "web_chat_sessions",
		"plugin_accounts", "plugin_authorizations", "plugin_template_metadata", "plugin_task_logs", "plugin_trigger_stats",
		"unknown_table", "plugin_without_table",
	} {
		if err := db.ensureDataAdminTableName(table); err == nil {
			t.Errorf("expected data admin to reject table %q", table)
		}
	}

	if err := db.ensureDataAdminTableName("data_views"); err != nil {
		t.Errorf("expected data_views to be allowed: %v", err)
	}
	if _, err := db.db.Exec(`CREATE TABLE plugin_example_preferences (id INTEGER PRIMARY KEY, value TEXT)`); err != nil {
		t.Fatal(err)
	}
	if err := db.ensureDataAdminTableName("plugin_example_preferences"); err != nil {
		t.Errorf("expected plugin-owned business table to be allowed: %v", err)
	}

	if _, err := db.QueryTableRows("developer_apps", 1, 20, ""); err == nil {
		t.Error("expected data admin query to reject developer_apps")
	}
	if err := db.InsertTableRow("system_settings", map[string]interface{}{"key": "test", "value": "test"}); err == nil {
		t.Error("expected data admin insert to reject system_settings")
	}
	if err := db.UpdateTableRow("developer_apps", 1, map[string]interface{}{"permissions": "[\"*\"]"}); err == nil {
		t.Error("expected data admin update to reject developer_apps")
	}
	if err := db.DeleteTableRow("developer_apps", 1); err == nil {
		t.Error("expected data admin delete to reject developer_apps")
	}
	if err := db.ClearTable("developer_apps"); err == nil {
		t.Error("expected data admin clear to reject developer_apps")
	}
	if err := db.DropTable("developer_apps"); err == nil {
		t.Error("expected data admin drop to reject developer_apps")
	}
	if err := db.RenameTable("developer_apps", "plugin_demo_apps"); err == nil {
		t.Error("expected data admin rename to reject developer_apps")
	}
	if _, err := db.ExportTables("system_settings"); err == nil {
		t.Error("expected data admin export to reject system_settings")
	}
	if err := db.ImportTables([]byte(`{"tables":[{"table":"developer_apps","rows":[{"id":"test"}]}]}`), true); err == nil {
		t.Error("expected data admin import to reject developer_apps")
	}
}
