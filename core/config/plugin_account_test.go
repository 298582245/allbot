package config

import "testing"

func TestCustomPluginAccountMigrationDoesNotRestoreDeletedRows(t *testing.T) {
	db, err := NewDatabase(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	_, err = db.db.Exec(`
		INSERT INTO plugin_accounts (plugin_id, union_id, platform, user_id, account_name, env_name, env_value, status)
		VALUES ('fxsh', 'u1', 'telegram', 'user1', '账号1', 'FXSH_COOKIE', 'legacy-cookie', 'active')
	`)
	if err != nil {
		t.Fatal(err)
	}

	accounts, err := db.ListPluginAccounts("fxsh", PluginAccountQuery{TableName: "fxsh_accounts", Scope: "all", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	if len(accounts) != 1 {
		t.Fatalf("迁移后账号数=%d，期望 1", len(accounts))
	}

	deleted, err := db.DeletePluginAccount("fxsh", "fxsh_accounts", accounts[0].ID, "u1", true)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 1 {
		t.Fatalf("删除行数=%d，期望 1", deleted)
	}

	accounts, err = db.ListPluginAccounts("fxsh", PluginAccountQuery{TableName: "fxsh_accounts", Scope: "all", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	if len(accounts) != 0 {
		t.Fatalf("删除后账号数=%d，旧记录被重新迁移", len(accounts))
	}

	var legacyCount int
	if err := db.db.QueryRow(`SELECT COUNT(1) FROM plugin_accounts WHERE plugin_id = 'fxsh'`).Scan(&legacyCount); err != nil {
		t.Fatal(err)
	}
	if legacyCount != 0 {
		t.Fatalf("旧表残留账号数=%d", legacyCount)
	}
}
