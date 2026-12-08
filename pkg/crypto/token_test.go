package crypto

import (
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
