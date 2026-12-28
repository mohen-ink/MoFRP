package client

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"mofrp/pkg/version"
)

var ClientVersion = version.Version

var (
	ErrRefreshUnsupported = errors.New("master server does not support automatic token refresh")
	ErrSessionRevoked     = errors.New("device session revoked or account disabled")
)

type RefreshResult struct {
	JWTToken   string
	Username   string
	Role       string
	DeviceName string
}

// JWTNeedsRefresh inspects a JWT's exp claim locally (without verifying signature)
// and returns true if the token is missing, malformed, expired, or expiring within `within`.
func JWTNeedsRefresh(jwtToken string, within time.Duration) bool {
	parts := strings.Split(strings.TrimSpace(jwtToken), ".")
	if len(parts) != 3 || parts[1] == "" {
		return true
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return true
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || claims.Exp <= 0 {
		return true
	}
	return time.Until(time.Unix(claims.Exp, 0)) <= within
}

// RefreshClientJWT exchanges a valid revocable device_session_token for a fresh Master API JWT.
func RefreshClientJWT(masterURL, deviceSessionToken string) (*RefreshResult, error) {
	masterURL = strings.TrimRight(strings.TrimSpace(masterURL), "/")
	if masterURL == "" || strings.TrimSpace(deviceSessionToken) == "" {
		return nil, errors.New("master URL and device session token are required")
	}
	if !strings.HasPrefix(masterURL, "http://") && !strings.HasPrefix(masterURL, "https://") {
		masterURL = "http://" + masterURL
	}
	body, _ := json.Marshal(map[string]string{
		"device_session_token": deviceSessionToken,
	})
	httpClient := &http.Client{Timeout: 15 * time.Second}
	resp, err := httpClient.Post(masterURL+"/api/auth/client-refresh", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("connect to master failed: %w", err)
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
		return nil, ErrRefreshUnsupported
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		var errObj struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(respBytes, &errObj)
		if errObj.Error != "" {
			return nil, fmt.Errorf("%w: %s", ErrSessionRevoked, errObj.Error)
		}
		return nil, ErrSessionRevoked
	}
	if resp.StatusCode != http.StatusOK {
		var errObj struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(respBytes, &errObj)
		if errObj.Error != "" {
			return nil, errors.New(errObj.Error)
		}
		return nil, fmt.Errorf("refresh token failed: HTTP %d", resp.StatusCode)
	}

	var parsed struct {
		JWTToken string `json:"jwt_token"`
		User     struct {
			Username string `json:"username"`
			Role     string `json:"role"`
		} `json:"user"`
		Client struct {
			Name string `json:"name"`
		} `json:"client"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("decode refresh response: %w", err)
	}
	if strings.TrimSpace(parsed.JWTToken) == "" {
		return nil, errors.New("master returned empty jwt_token")
	}
	return &RefreshResult{
		JWTToken:   parsed.JWTToken,
		Username:   parsed.User.Username,
		Role:       parsed.User.Role,
		DeviceName: parsed.Client.Name,
	}, nil
}

// Session holds the local revocable device session (never stores plaintext password or frpc.toml).
type Session struct {
	MasterURL          string `json:"master_url"`
	Username           string `json:"username"`
	Role               string `json:"role"`
	JWTToken           string `json:"jwt_token"`
	DeviceSessionToken string `json:"device_session_token"`
	ClientID           uint   `json:"client_id"`
	DeviceName         string `json:"device_name"`
	DeviceUID          string `json:"device_uid"`
}

func DefaultSessionPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		dir = "."
	}
	return filepath.Join(dir, "mofrp", "session.json")
}

func LoadSession(path string) (*Session, error) {
	if path == "" {
		path = DefaultSessionPath()
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s Session
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	if s.MasterURL == "" || s.DeviceSessionToken == "" || s.ClientID == 0 {
		return nil, errors.New("incomplete session")
	}
	return &s, nil
}

func SaveSession(path string, s *Session) error {
	if path == "" {
		path = DefaultSessionPath()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

func ClearSession(path string) error {
	if path == "" {
		path = DefaultSessionPath()
	}
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func EnsureDeviceUID(existing string) string {
	if existing != "" {
		return existing
	}
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// DeviceIDPath returns the persistent machine-local device_uid file path alongside session.json.
func DeviceIDPath(sessionPath string) string {
	if sessionPath == "" {
		sessionPath = DefaultSessionPath()
	}
	return filepath.Join(filepath.Dir(sessionPath), "device_id")
}

// LoadOrCreateDeviceUID returns a stable per-machine device UID that survives login timeouts and logouts.
func LoadOrCreateDeviceUID(sessionPath, existing string) string {
	idPath := DeviceIDPath(sessionPath)
	if uid := strings.TrimSpace(existing); uid != "" {
		if _, err := os.Stat(idPath); errors.Is(err, os.ErrNotExist) {
			_ = os.MkdirAll(filepath.Dir(idPath), 0o700)
			_ = os.WriteFile(idPath, []byte(uid+"\n"), 0o600)
		}
		return uid
	}
	if b, err := os.ReadFile(idPath); err == nil {
		if uid := strings.TrimSpace(string(b)); uid != "" {
			return uid
		}
	}
	uid := EnsureDeviceUID("")
	_ = os.MkdirAll(filepath.Dir(idPath), 0o700)
	_ = os.WriteFile(idPath, []byte(uid+"\n"), 0o600)
	return uid
}

// LaunchCodePayload is the JSON payload encoded inside a MoFRP one-click launch code.
type LaunchCodePayload struct {
	Master   string `json:"m"`
	Username string `json:"u"`
	Key      string `json:"k"`
}

// ParseLaunchCode decodes a Base64-encoded launch code (with optional mofrp1_ / mofrp:// prefix).
func ParseLaunchCode(raw string) (*LaunchCodePayload, error) {
	cleaned := strings.TrimSpace(raw)
	cleaned = strings.ReplaceAll(cleaned, "\r", "")
	cleaned = strings.ReplaceAll(cleaned, "\n", "")
	cleaned = strings.ReplaceAll(cleaned, " ", "")
	if cleaned == "" {
		return nil, errors.New("launch code is required")
	}
	cleaned = strings.TrimPrefix(cleaned, "mofrp1_")
	cleaned = strings.TrimPrefix(cleaned, "mofrp://")

	var decoded []byte
	var err error
	for _, enc := range []*base64.Encoding{
		base64.RawURLEncoding,
		base64.URLEncoding,
		base64.RawStdEncoding,
		base64.StdEncoding,
	} {
		if b, decErr := enc.DecodeString(cleaned); decErr == nil {
			decoded = b
			err = nil
			break
		} else {
			err = decErr
		}
	}
	if err != nil {
		return nil, errors.New("无效的启动码格式（Base64 解码失败）")
	}
	var payload LaunchCodePayload
	if err := json.Unmarshal(decoded, &payload); err != nil {
		return nil, errors.New("无效的启动码内容")
	}
	payload.Master = strings.TrimRight(strings.TrimSpace(payload.Master), "/")
	payload.Key = strings.TrimSpace(payload.Key)
	if payload.Master == "" || payload.Key == "" {
		return nil, errors.New("启动码缺少服务器地址或认证密钥")
	}
	if !strings.HasPrefix(payload.Master, "http://") && !strings.HasPrefix(payload.Master, "https://") {
		payload.Master = "http://" + payload.Master
	}
	return &payload, nil
}

// LoginWithLaunchCode decodes a launch code and authenticates via POST /api/auth/client-login.
func LoginWithLaunchCode(code, deviceName, deviceUID string, existingClientID uint) (*Session, error) {
	payload, err := ParseLaunchCode(code)
	if err != nil {
		return nil, err
	}
	return doClientLogin(payload.Master, map[string]any{
		"launch_key": payload.Key,
	}, deviceName, deviceUID, existingClientID)
}

// LoginWithPassword authenticates via POST /api/auth/client-login and returns a revocable Session.
func LoginWithPassword(masterURL, username, password, deviceName, deviceUID string, existingClientID uint) (*Session, error) {
	return doClientLogin(masterURL, map[string]any{
		"username": strings.TrimSpace(username),
		"password": password,
	}, deviceName, deviceUID, existingClientID)
}

func doClientLogin(masterURL string, authFields map[string]any, deviceName, deviceUID string, existingClientID uint) (*Session, error) {
	masterURL = strings.TrimRight(strings.TrimSpace(masterURL), "/")
	if masterURL == "" {
		return nil, errors.New("master URL is required")
	}
	if !strings.HasPrefix(masterURL, "http://") && !strings.HasPrefix(masterURL, "https://") {
		masterURL = "http://" + masterURL
	}
	if deviceName == "" {
		h, _ := os.Hostname()
		if h == "" {
			h = "MoFRP-Device"
		}
		deviceName = h
	}
	deviceUID = EnsureDeviceUID(deviceUID)

	reqBody := map[string]any{
		"device_name":        deviceName,
		"device_uid":         deviceUID,
		"os_arch":            runtime.GOOS + "/" + runtime.GOARCH,
		"version":            ClientVersion,
		"existing_client_id": existingClientID,
	}
	for k, v := range authFields {
		reqBody[k] = v
	}
	b, _ := json.Marshal(reqBody)

	httpClient := &http.Client{Timeout: 20 * time.Second}
	resp, err := httpClient.Post(masterURL+"/api/auth/client-login", "application/json", bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("connect to master failed: %w", err)
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		var errObj struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(respBytes, &errObj)
		if errObj.Error != "" {
			return nil, errors.New(errObj.Error)
		}
		return nil, fmt.Errorf("login failed: HTTP %d", resp.StatusCode)
	}

	var parsed struct {
		JWTToken           string `json:"jwt_token"`
		DeviceSessionToken string `json:"device_session_token"`
		User               struct {
			Username string `json:"username"`
			Role     string `json:"role"`
		} `json:"user"`
		Client struct {
			ID        uint   `json:"id"`
			Name      string `json:"name"`
			DeviceUID string `json:"device_uid"`
		} `json:"client"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("decode login response: %w", err)
	}
	return &Session{
		MasterURL:          masterURL,
		Username:           parsed.User.Username,
		Role:               parsed.User.Role,
		JWTToken:           parsed.JWTToken,
		DeviceSessionToken: parsed.DeviceSessionToken,
		ClientID:           parsed.Client.ID,
		DeviceName:         parsed.Client.Name,
		DeviceUID:          parsed.Client.DeviceUID,
	}, nil
}
