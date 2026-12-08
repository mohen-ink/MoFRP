package crypto

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalidToken  = errors.New("invalid token format or signature")
	ErrTokenExpired  = errors.New("token expired")
	ErrTokenReplayed = errors.New("token already consumed or unknown")
)

// HashPassword hashes a plaintext password with bcrypt.
func HashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// CheckPassword verifies a plaintext password against a bcrypt hash.
func CheckPassword(password, hash string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// RandomHex returns a cryptographically secure random hex string of nBytes bytes.
func RandomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// SHA256Hex returns the hex-encoded SHA-256 digest of s (used to store high-entropy tokens safely).
func SHA256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// ConnectTokenClaims represents the payload embedded in a short-lived one-time connection token.
type ConnectTokenClaims struct {
	UserID    uint
	ClientID  uint
	NodeID    uint
	Nonce     string
	ExpiresAt time.Time
}

// OneTimeTokenManager issues and consumes short-lived HMAC-signed one-time tokens.
// Tokens are valid for TTL (default 30s) and can only be consumed once.
type OneTimeTokenManager struct {
	secret []byte
	ttl    time.Duration
	mu     sync.Mutex
	active map[string]ConnectTokenClaims
}

func NewOneTimeTokenManager(secret string, ttl time.Duration) *OneTimeTokenManager {
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	return &OneTimeTokenManager{
		secret: []byte(secret),
		ttl:    ttl,
		active: make(map[string]ConnectTokenClaims),
	}
}

// Issue creates a signed one-time token bound to (userID, clientID, nodeID).
func (m *OneTimeTokenManager) Issue(userID, clientID, nodeID uint) (string, time.Time, error) {
	nonce, err := RandomHex(16)
	if err != nil {
		return "", time.Time{}, err
	}
	exp := time.Now().Add(m.ttl)
	claims := ConnectTokenClaims{
		UserID:    userID,
		ClientID:  clientID,
		NodeID:    nodeID,
		Nonce:     nonce,
		ExpiresAt: exp,
	}

	payload := fmt.Sprintf("%d:%d:%d:%d:%s", userID, clientID, nodeID, exp.Unix(), nonce)
	sig := m.sign(payload)
	token := base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + sig

	m.mu.Lock()
	m.cleanupLocked(time.Now())
	m.active[nonce] = claims
	m.mu.Unlock()

	return token, exp, nil
}

// Consume verifies the signature, expiration, target (clientID, nodeID), and atomically consumes the nonce.
func (m *OneTimeTokenManager) Consume(token string, expectedClientID, expectedNodeID uint) (*ConnectTokenClaims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return nil, ErrInvalidToken
	}
	rawBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, ErrInvalidToken
	}
	payload := string(rawBytes)
	expectedSig := m.sign(payload)
	if !hmac.Equal([]byte(parts[1]), []byte(expectedSig)) {
		return nil, ErrInvalidToken
	}

	fields := strings.Split(payload, ":")
	if len(fields) != 5 {
		return nil, ErrInvalidToken
	}
	uid, err1 := strconv.ParseUint(fields[0], 10, 64)
	cid, err2 := strconv.ParseUint(fields[1], 10, 64)
	nid, err3 := strconv.ParseUint(fields[2], 10, 64)
	expUnix, err4 := strconv.ParseInt(fields[3], 10, 64)
	nonce := fields[4]
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil || nonce == "" {
		return nil, ErrInvalidToken
	}

	now := time.Now()
	if now.Unix() > expUnix {
		return nil, ErrTokenExpired
	}
	if uint(cid) != expectedClientID || uint(nid) != expectedNodeID {
		return nil, ErrInvalidToken
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.cleanupLocked(now)

	claims, ok := m.active[nonce]
	if !ok {
		return nil, ErrTokenReplayed
	}
	delete(m.active, nonce)

	if claims.UserID != uint(uid) || claims.ClientID != expectedClientID || claims.NodeID != expectedNodeID {
		return nil, ErrInvalidToken
	}
	if now.After(claims.ExpiresAt) {
		return nil, ErrTokenExpired
	}
	return &claims, nil
}

func (m *OneTimeTokenManager) sign(payload string) string {
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (m *OneTimeTokenManager) cleanupLocked(now time.Time) {
	for nonce, c := range m.active {
		if now.After(c.ExpiresAt) {
			delete(m.active, nonce)
		}
	}
}
