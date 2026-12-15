package vault

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestVaultEncryptedSQLiteAndPubkeys(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "vault.db")
	pass := []byte("test-passphrase-2026")

	v, err := Create(dbPath, pass)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	exp := time.Now().UTC().Add(24 * time.Hour)
	if err := v.SaveSession("Alice", "alice@pku.edu.cn", 42, "未名测试", "__Host-bbs_session", "tok_secret_123456", &exp, "gb18030"); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}
	if err := v.SetStoredPassword("alice", "alice@pku.edu.cn", "my-bbs-secret"); err != nil {
		t.Fatalf("SetStoredPassword: %v", err)
	}

	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatalf("NewPublicKey: %v", err)
	}
	line := string(ssh.MarshalAuthorizedKey(sshPub)) + " alice@laptop"
	ak, added, err := v.AddAuthorizedKey("alice", line)
	if err != nil || !added || ak.Fingerprint == "" {
		t.Fatalf("AddAuthorizedKey: ak=%v added=%v err=%v", ak, added, err)
	}
	// Duplicate add should be idempotent.
	_, added2, err := v.AddAuthorizedKey("alice", line)
	if err != nil || added2 {
		t.Fatalf("duplicate AddAuthorizedKey: added=%v err=%v", added2, err)
	}

	if err := v.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Verify raw SQLite bytes do NOT contain plaintext secrets (Adiantum page encryption).
	raw, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if len(raw) == 0 {
		t.Fatalf("expected non-empty encrypted db")
	}
	for _, needle := range []string{"tok_secret_123456", "my-bbs-secret", "alice@pku.edu.cn", "SQLite format 3"} {
		if containsBytes(raw, []byte(needle)) {
			t.Fatalf("encrypted vault leaked plaintext %q", needle)
		}
	}

	// Wrong passphrase must fail.
	if _, err := Open(dbPath, []byte("wrong-pass")); err == nil {
		t.Fatalf("expected error on wrong passphrase")
	}

	// Reopen with right passphrase and verify all persisted records.
	v2, err := Open(dbPath, pass)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer v2.Close()

	acc, err := v2.GetAccount("ALICE")
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.SessionToken != "tok_secret_123456" || acc.StoredPassword != "my-bbs-secret" || acc.Encoding != "gb18030" || acc.UID != 42 {
		t.Fatalf("unexpected account: %+v", acc)
	}

	matched, err := v2.MatchAuthorizedKey("alice", sshPub)
	if err != nil || matched.Fingerprint != ak.Fingerprint {
		t.Fatalf("MatchAuthorizedKey: %+v err=%v", matched, err)
	}
	keys, err := v2.ListAuthorizedKeys("alice")
	if err != nil || len(keys) != 1 {
		t.Fatalf("ListAuthorizedKeys: %v err=%v", keys, err)
	}
	deleted, err := v2.DeleteAuthorizedKey("alice", matched.ID, "")
	if err != nil || !deleted {
		t.Fatalf("DeleteAuthorizedKey: deleted=%v err=%v", deleted, err)
	}
	if _, err := v2.MatchAuthorizedKey("alice", sshPub); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}

	// Test encrypted offline clipboard slots 0..7.
	if err := v2.SetClipboard("alice", 3, "未名离线剪贴簿测试内容"); err != nil {
		t.Fatalf("SetClipboard: %v", err)
	}
	gotClip, err := v2.GetClipboard("alice", 3)
	if err != nil || gotClip != "未名离线剪贴簿测试内容" {
		t.Fatalf("GetClipboard: got=%q err=%v", gotClip, err)
	}
	if _, err := v2.GetClipboard("alice", 4); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound for empty slot, got %v", err)
	}

	// Test ListAccounts returns most recently updated accounts first.
	if err := v2.SaveSession("bob", "bob@pku.edu.cn", 99, "Bob", "__Host-bbs_session", "tok_bob_999", &exp, "utf-8"); err != nil {
		t.Fatalf("SaveSession bob: %v", err)
	}
	accts, err := v2.ListAccounts()
	if err != nil || len(accts) != 2 {
		t.Fatalf("ListAccounts: len=%d err=%v", len(accts), err)
	}
	if accts[0].SSHUser != "bob" || accts[1].SSHUser != "alice" {
		t.Fatalf("ListAccounts ordering unexpected: %+v", accts)
	}
}

func containsBytes(haystack, needle []byte) bool {
	if len(needle) == 0 || len(needle) > len(haystack) {
		return false
	}
	for i := 0; i <= len(haystack)-len(needle); i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}
