package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResetSecurityPINCommand_RefusesWhenNoStoreExists(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "state", "secrets.sqlite")
	keyPath := filepath.Join(dir, "state", "secrets.key")
	t.Setenv("SECRETS_DB_PATH", dbPath)
	t.Setenv("SECRETS_KEY_PATH", keyPath)
	t.Setenv("HELMCENTRAL_MASTER_KEY", "")
	os.Unsetenv("HELMCENTRAL_MASTER_KEY")
	prev := globalSecretsStore
	t.Cleanup(func() { globalSecretsStore = prev })

	if code := runResetSecurityPINCommand(); code == 0 {
		t.Fatal("expected a non-zero exit when there is no secrets database")
	}
	if _, err := os.Stat(filepath.Join(dir, "state")); err == nil {
		t.Fatal("the command created a state directory")
	}
}

func TestResetSecurityPINCommand_RefusesWhenKeyWouldBeCreated(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "secrets.sqlite")
	keyPath := filepath.Join(dir, "secrets.key")
	// A database exists, but its key is nowhere: the command must not mint one.
	if err := os.WriteFile(dbPath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SECRETS_DB_PATH", dbPath)
	t.Setenv("SECRETS_KEY_PATH", keyPath)
	os.Unsetenv("HELMCENTRAL_MASTER_KEY")
	prev := globalSecretsStore
	t.Cleanup(func() { globalSecretsStore = prev })

	if code := runResetSecurityPINCommand(); code == 0 {
		t.Fatal("expected a non-zero exit when the master key is missing")
	}
	if _, err := os.Stat(keyPath); err == nil {
		t.Fatal("the command created a master key")
	}
}

func TestResetSecurityPINCommand_ClearsThePINInAnExistingStore(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "secrets.sqlite")
	keyPath := filepath.Join(dir, "secrets.key")
	store, err := newSecretsStore(dbPath, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set(securityPINSecret, "a-hash"); err != nil {
		t.Fatal(err)
	}
	if err := store.db.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SECRETS_DB_PATH", dbPath)
	t.Setenv("SECRETS_KEY_PATH", keyPath)
	os.Unsetenv("HELMCENTRAL_MASTER_KEY")
	prev := globalSecretsStore
	t.Cleanup(func() { globalSecretsStore = prev })

	if code := runResetSecurityPINCommand(); code != 0 {
		t.Fatalf("exit %d, want 0", code)
	}
	reopened, err := newSecretsStore(dbPath, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.db.Close()
	if _, ok, err := reopened.Get(securityPINSecret); err != nil || ok {
		t.Fatalf("PIN still set: ok=%v err=%v", ok, err)
	}
}
