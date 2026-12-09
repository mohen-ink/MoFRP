package client

import (
	"bytes"
	"crypto/rand"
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

// LoginWithPassword authenticates via POST /api/auth/client-login and returns a revocable Session.
func LoginWithPassword(masterURL, username, password, deviceName, deviceUID string, existingClientID uint) (*Session, error) {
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
		"username":           strings.TrimSpace(username),
		"password":           password,
		"device_name":        deviceName,
		"device_uid":         deviceUID,
		"os_arch":            runtime.GOOS + "/" + runtime.GOARCH,
		"version":            ClientVersion,
		"existing_client_id": existingClientID,
	}
	b, _ := json.Marshal(reqBody)

	httpClient := &http.Client{Timeout: 15 * time.Second}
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
