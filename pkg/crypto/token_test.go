package crypto

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPasswordHash(t *testing.T) {
	hash, err := HashPassword("s3cr3t-pass!")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if !CheckPassword("s3cr3t-pass!", hash) {
		t.Fatal("expected password match")
	}
	if CheckPassword("wrong", hash) {
		t.Fatal("expected password mismatch")
	}
}

func TestOneTimeTokenConsumeAndReplayProtection(t *testing.T) {
	mgr := NewOneTimeTokenManager("master-test-secret", 2*time.Second)

	token, _, err := mgr.Issue(10, 20, 30)
	if err != nil {
		t.Fatalf("Issue failed: %v", err)
	}

	// Wrong node must fail without consuming valid token? Actually wrong node returns ErrInvalidToken before delete.
	if _, err := mgr.Consume(token, 20, 99); err != ErrInvalidToken {
		t.Fatalf("expected ErrInvalidToken for wrong node, got %v", err)
	}

	// First valid consumption succeeds.
	claims, err := mgr.Consume(token, 20, 30)
	if err != nil {
		t.Fatalf("expected valid consumption, got %v", err)
	}
	if claims.UserID != 10 || claims.ClientID != 20 || claims.NodeID != 30 {
		t.Fatalf("unexpected claims: %+v", claims)
	}

	// Second consumption (replay) must fail.
	if _, err := mgr.Consume(token, 20, 30); err != ErrTokenReplayed {
		t.Fatalf("expected ErrTokenReplayed, got %v", err)
	}
}

func TestOneTimeTokenExpiry(t *testing.T) {
	mgr := NewOneTimeTokenManager("master-test-secret", 50*time.Millisecond)
	token, _, err := mgr.Issue(1, 2, 3)
	if err != nil {
		t.Fatalf("Issue failed: %v", err)
	}
	time.Sleep(1100 * time.Millisecond)
	if _, err := mgr.Consume(token, 2, 3); err != ErrTokenExpired {
		t.Fatalf("expected ErrTokenExpired, got %v", err)
	}
}

func TestAES256GCMEncryptDecrypt(t *testing.T) {
	keyHex, err := RandomHex(32)
	if err != nil {
		t.Fatalf("RandomHex failed: %v", err)
	}
	secret := "cf_api_token_super_secret_123456"
	enc, err := EncryptString(keyHex, secret)
	if err != nil {
		t.Fatalf("EncryptString failed: %v", err)
	}
	if enc == secret || enc == "" {
		t.Fatalf("expected encrypted output, got %q", enc)
	}
	dec, err := DecryptString(keyHex, enc)
	if err != nil {
		t.Fatalf("DecryptString failed: %v", err)
	}
	if dec != secret {
		t.Fatalf("expected %q, got %q", secret, dec)
	}
	wrongKey, _ := RandomHex(32)
	if _, err := DecryptString(wrongKey, enc); err == nil {
		t.Fatal("expected decryption failure with wrong key")
	}
}

func TestSHA256SumsAndVerify(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "sample.bin")
	if err := os.WriteFile(file, []byte("mofrp-release-binary"), 0o600); err != nil {
		t.Fatalf("write file: %v", err)
	}
	sum, err := FileSHA256(file)
	if err != nil {
		t.Fatalf("FileSHA256: %v", err)
	}
	if err := VerifySHA256(file, sum); err != nil {
		t.Fatalf("VerifySHA256 expected pass, got %v", err)
	}
	if err := VerifySHA256(file, "0000000000000000000000000000000000000000000000000000000000000000"); err == nil {
		t.Fatal("expected VerifySHA256 mismatch error")
	}
	parsed := ParseSHA256Sums(sum + "  mofrp-node-linux-amd64\n" + sum + " *./mofrp-master-linux-arm64\n")
	if parsed["mofrp-node-linux-amd64"] != sum || parsed["mofrp-master-linux-arm64"] != sum {
		t.Fatalf("unexpected parsed sums: %+v", parsed)
	}
}
