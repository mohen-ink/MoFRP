package service

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"

	"mofrp/internal/master/hub"
	"mofrp/internal/master/store"
	"mofrp/pkg/crypto"
	"mofrp/pkg/protocol"
)

var (
	ErrUnauthorized       = errors.New("unauthorized")
	ErrForbidden          = errors.New("forbidden")
	ErrNotFound           = errors.New("resource not found")
	ErrConflict           = errors.New("resource conflict")
	ErrBadRequest         = errors.New("invalid request")
	ErrQuotaExceeded      = errors.New("quota exceeded")
	ErrRegistrationClosed = errors.New("registration is closed")
)

type JWTClaims struct {
	UserID   uint   `json:"uid"`
	Username string `json:"username"`
	Role     string `json:"role"`
	jwt.RegisteredClaims
}

type MasterService struct {
	Store         *store.Store
	Hub           *hub.Hub
	JWTSecret     []byte
	EncKey        string
	DownloadsDir  string
	selfRestartFn func()

	certMu   sync.Mutex
	updateMu sync.Mutex
}

func NewMasterService(st *store.Store, h *hub.Hub, jwtSecret string) *MasterService {
	encKey := ""
	if cfg, err := st.GetSettings(); err == nil && cfg.EncKey != "" {
		encKey = cfg.EncKey
	} else {
		encKey, _ = crypto.RandomHex(32)
	}
	svc := &MasterService{
		Store:        st,
		Hub:          h,
		JWTSecret:    []byte(jwtSecret),
		EncKey:       encKey,
		DownloadsDir: "./data/downloads",
	}
	h.Callbacks = hub.Callbacks{
		OnNodeConnected: func(nodeID uint) {
			now := time.Now()
			st.DB.Model(&store.Node{}).Where("id = ?", nodeID).Updates(map[string]any{
				"status":       store.NodeStatusOnline,
				"last_seen_at": now,
			})
			_ = svc.PushNodeConfig(nodeID)
			_ = svc.PushNodeHTTPSHosts(nodeID)
		},
		OnNodeDisconnected: func(nodeID uint) {
			st.DB.Model(&store.Node{}).Where("id = ?", nodeID).Updates(map[string]any{
				"status":         store.NodeStatusOffline,
				"active_conns":   0,
				"active_proxies": 0,
				"frps_status":    "",
				"frps_error":     "",
				"cpu_percent":    0,
				"net_rx_bps":     0,
				"net_tx_bps":     0,
			})
			st.DB.Model(&store.Tunnel{}).Where("node_id = ?", nodeID).Updates(map[string]any{
				"run_status": store.TunnelRunStopped,
				"cur_conns":  0,
			})
		},
		OnClientConnected: func(clientID uint, ip string) {
			now := time.Now()
			st.DB.Model(&store.Client{}).Where("id = ?", clientID).Updates(map[string]any{
				"status":       store.ClientStatusOnline,
				"last_ip":      ip,
				"last_seen_at": now,
			})
			_ = svc.SyncClientTunnels(clientID)
		},
		OnClientGrace: func(clientID uint) {
			st.DB.Model(&store.Client{}).Where("id = ?", clientID).Update("status", store.ClientStatusGrace)
		},
		OnClientOffline: func(clientID uint) {
			st.DB.Model(&store.Client{}).Where("id = ?", clientID).Update("status", store.ClientStatusOffline)
			var cl store.Client
			if err := st.DB.First(&cl, clientID).Error; err == nil {
				// Only mark account tunnels stopped when the user has no other online/grace client
				var otherClients []store.Client
				st.DB.Where("user_id = ? AND id != ?", cl.UserID, clientID).Find(&otherClients)
				hasOtherActive := false
				for _, oc := range otherClients {
					if h.IsClientAllowedForActiveSession(oc.ID) {
						hasOtherActive = true
						break
					}
				}
				if !hasOtherActive {
					st.DB.Model(&store.Tunnel{}).Where("user_id = ?", cl.UserID).Updates(map[string]any{
						"run_status": store.TunnelRunStopped,
						"cur_conns":  0,
					})
				}
			}
		},
	}
	return svc
}

func (s *MasterService) SetDownloadsDir(dir string) {
	if strings.TrimSpace(dir) != "" {
		s.DownloadsDir = strings.TrimSpace(dir)
	}
}

func (s *MasterService) SetSelfRestartFunc(fn func()) {
	s.selfRestartFn = fn
}

// FetchNodeLogs queries an online mofrp-node for its recent in-memory runtime logs over WS RPC.
func (s *MasterService) FetchNodeLogs(nodeID uint, limit int) ([]protocol.NodeLogEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	var node store.Node
	if err := s.Store.DB.First(&node, nodeID).Error; err != nil {
		return nil, ErrNotFound
	}
	if !s.Hub.IsNodeOnline(node.ID) {
		return nil, fmt.Errorf("%w: node %q is offline", ErrBadRequest, node.Name)
	}
	var resp protocol.ReqNodeLogsResp
	if err := s.Hub.CallNodeRPC(node.ID, protocol.TypeReqNodeLogs, protocol.ReqNodeLogsReq{Limit: limit}, &resp); err != nil {
		return nil, err
	}
	if resp.Logs == nil {
		return []protocol.NodeLogEntry{}, nil
	}
	return resp.Logs, nil
}

// --- JWT & Auth ---

func (s *MasterService) IssueJWT(user *store.User) (string, error) {
	claims := JWTClaims{
		UserID:   user.ID,
		Username: user.Username,
		Role:     user.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(7 * 24 * time.Hour)),
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return tok.SignedString(s.JWTSecret)
}

func (s *MasterService) ParseJWT(tokenStr string) (*JWTClaims, error) {
	tok, err := jwt.ParseWithClaims(tokenStr, &JWTClaims{}, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, ErrUnauthorized
		}
		return s.JWTSecret, nil
	})
	if err != nil || !tok.Valid {
		return nil, ErrUnauthorized
	}
	claims, ok := tok.Claims.(*JWTClaims)
	if !ok {
		return nil, ErrUnauthorized
	}
	return claims, nil
}

func (s *MasterService) AuthenticateUser(username, password string) (*store.User, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return nil, ErrUnauthorized
	}
	var user store.User
	if err := s.Store.DB.Where("username = ?", username).First(&user).Error; err != nil {
		return nil, ErrUnauthorized
	}
	if user.Status != store.UserStatusActive {
		return nil, fmt.Errorf("%w: account disabled", ErrForbidden)
	}
	if !crypto.CheckPassword(password, user.PasswordHash) {
		return nil, ErrUnauthorized
	}
	return &user, nil
}

// RegisterUser handles public or invite-based registration according to SystemSetting.
func (s *MasterService) RegisterUser(username, password, inviteCode, ip string) (*store.User, error) {
	username = strings.TrimSpace(username)
	if len(username) < 3 || len(username) > 32 {
		return nil, fmt.Errorf("%w: username must be 3-32 characters", ErrBadRequest)
	}
	if len(password) < 6 {
		return nil, fmt.Errorf("%w: password must be at least 6 characters", ErrBadRequest)
	}

	settings, err := s.Store.GetSettings()
	if err != nil {
		return nil, err
	}
	if settings.RegistrationMode == store.RegisterClosed {
		return nil, ErrRegistrationClosed
	}

	var inv *store.InviteCode
	if settings.RegistrationMode == store.RegisterInvite {
		code := strings.TrimSpace(inviteCode)
		if code == "" {
			return nil, fmt.Errorf("%w: invite code required", ErrBadRequest)
		}
		var ic store.InviteCode
		if err := s.Store.DB.Where("code = ?", code).First(&ic).Error; err != nil {
			return nil, fmt.Errorf("%w: invalid invite code", ErrBadRequest)
		}
		if ic.ExpiresAt != nil && time.Now().After(*ic.ExpiresAt) {
			return nil, fmt.Errorf("%w: invite code expired", ErrBadRequest)
		}
		if ic.MaxUses > 0 && ic.UsedCount >= ic.MaxUses {
			return nil, fmt.Errorf("%w: invite code exhausted", ErrBadRequest)
		}
		inv = &ic
	}

	var existing int64
	s.Store.DB.Model(&store.User{}).Where("username = ?", username).Count(&existing)
	if existing > 0 {
		return nil, fmt.Errorf("%w: username already exists", ErrConflict)
	}

	hash, err := crypto.HashPassword(password)
	if err != nil {
		return nil, err
	}

	user := store.User{
		Username:          username,
		PasswordHash:      hash,
		Role:              store.RoleUser,
		Status:            store.UserStatusActive,
		MaxTunnels:        settings.DefaultMaxTunnels,
		MaxBandwidthMbps:  settings.DefaultMaxBandwidth,
		TrafficQuotaBytes: settings.DefaultTrafficQuotaGB * 1024 * 1024 * 1024,
	}

	err = s.Store.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&user).Error; err != nil {
			return err
		}
		if inv != nil {
			if err := tx.Model(&store.InviteCode{}).Where("id = ?", inv.ID).
				Update("used_count", gorm.Expr("used_count + 1")).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.Store.AddAudit(user.ID, user.Username, "user.register", user.Username, "self registered", ip)
	return &user, nil
}

// ClientLogin authenticates a user and registers or reuses a client device, returning a revocable session token.
func (s *MasterService) ClientLogin(username, password, deviceName, deviceUID, osArch, version, ip string, existingClientID uint) (*store.User, *store.Client, string, error) {
	user, err := s.AuthenticateUser(username, password)
	if err != nil {
		return nil, nil, "", err
	}
	return s.issueClientSession(user, deviceName, deviceUID, osArch, version, ip, existingClientID)
}

// ClientLoginWithLaunchKey authenticates a user via a revocable account launch key and issues a client session.
func (s *MasterService) ClientLoginWithLaunchKey(launchKey, deviceName, deviceUID, osArch, version, ip string, existingClientID uint) (*store.User, *store.Client, string, error) {
	launchKey = strings.TrimSpace(launchKey)
	if launchKey == "" {
		return nil, nil, "", ErrUnauthorized
	}
	var user store.User
	if err := s.Store.DB.Where("launch_key_hash = ?", crypto.SHA256Hex(launchKey)).First(&user).Error; err != nil {
		return nil, nil, "", fmt.Errorf("%w: invalid or expired launch code", ErrUnauthorized)
	}
	if user.Status != store.UserStatusActive {
		return nil, nil, "", fmt.Errorf("%w: account disabled", ErrForbidden)
	}
	return s.issueClientSession(&user, deviceName, deviceUID, osArch, version, ip, existingClientID)
}

// GenerateUserLaunchCode rotates an account's revocable launch key and returns a Base64URL-encoded launch code.
func (s *MasterService) GenerateUserLaunchCode(actorID uint, actorName string, userID uint, masterURL, ip string) (string, *store.User, error) {
	var user store.User
	if err := s.Store.DB.First(&user, userID).Error; err != nil {
		return "", nil, ErrNotFound
	}
	masterURL = strings.TrimRight(strings.TrimSpace(masterURL), "/")
	if masterURL == "" {
		return "", nil, fmt.Errorf("%w: master_url is required", ErrBadRequest)
	}
	if !strings.HasPrefix(masterURL, "http://") && !strings.HasPrefix(masterURL, "https://") {
		masterURL = "http://" + masterURL
	}

	rawKey, err := crypto.RandomHex(24)
	if err != nil {
		return "", nil, err
	}
	if err := s.Store.DB.Model(&user).Update("launch_key_hash", crypto.SHA256Hex(rawKey)).Error; err != nil {
		return "", nil, err
	}

	payload := struct {
		Master   string `json:"m"`
		Username string `json:"u"`
		Key      string `json:"k"`
	}{
		Master:   masterURL,
		Username: user.Username,
		Key:      rawKey,
	}
	rawJSON, err := json.Marshal(payload)
	if err != nil {
		return "", nil, err
	}
	code := "mofrp1_" + base64.RawURLEncoding.EncodeToString(rawJSON)
	s.Store.AddAudit(actorID, actorName, "user.launch_code", user.Username, "master="+masterURL, ip)
	return code, &user, nil
}

func (s *MasterService) issueClientSession(user *store.User, deviceName, deviceUID, osArch, version, ip string, existingClientID uint) (*store.User, *store.Client, string, error) {
	rawToken, err := crypto.RandomHex(32)
	if err != nil {
		return nil, nil, "", err
	}
	tokenHash := crypto.SHA256Hex(rawToken)
	now := time.Now()

	var client store.Client
	if existingClientID > 0 {
		if err := s.Store.DB.Where("id = ? AND user_id = ?", existingClientID, user.ID).First(&client).Error; err != nil {
			return nil, nil, "", fmt.Errorf("%w: target device not found", ErrNotFound)
		}
		client.SessionTokenHash = tokenHash
		if osArch != "" {
			client.OSArch = osArch
		}
		if version != "" {
			client.Version = version
		}
		if deviceName != "" {
			client.Name = deviceName
		}
		client.LastIP = ip
		client.LastSeenAt = &now
		if err := s.Store.DB.Save(&client).Error; err != nil {
			return nil, nil, "", err
		}
	} else {
		if deviceUID == "" {
			deviceUID, _ = crypto.RandomHex(12)
		}
		if deviceName == "" {
			deviceName = "Device-" + deviceUID[:6]
		}
		err = s.Store.DB.Where("user_id = ? AND device_uid = ?", user.ID, deviceUID).First(&client).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			client = store.Client{
				UserID:           user.ID,
				Name:             deviceName,
				DeviceUID:        deviceUID,
				OSArch:           osArch,
				Version:          version,
				SessionTokenHash: tokenHash,
				Status:           store.ClientStatusOffline,
				LastIP:           ip,
				LastSeenAt:       &now,
			}
			if err := s.Store.DB.Create(&client).Error; err != nil {
				return nil, nil, "", err
			}
		} else if err != nil {
			return nil, nil, "", err
		} else {
			client.Name = deviceName
			client.OSArch = osArch
			client.Version = version
			client.SessionTokenHash = tokenHash
			client.LastIP = ip
			client.LastSeenAt = &now
			if err := s.Store.DB.Save(&client).Error; err != nil {
				return nil, nil, "", err
			}
		}
	}

	s.Store.AddAudit(user.ID, user.Username, "client.login", fmt.Sprintf("client#%d (%s)", client.ID, client.Name), osArch, ip)
	return user, &client, rawToken, nil
}

// VerifyClientSession validates a revocable device session token for WS /ws/client.
func (s *MasterService) VerifyClientSession(rawToken string) (*store.Client, *store.User, error) {
	if rawToken == "" {
		return nil, nil, ErrUnauthorized
	}
	hash := crypto.SHA256Hex(rawToken)
	var client store.Client
	if err := s.Store.DB.Where("session_token_hash = ?", hash).First(&client).Error; err != nil {
		return nil, nil, ErrUnauthorized
	}
	var user store.User
	if err := s.Store.DB.First(&user, client.UserID).Error; err != nil {
		return nil, nil, ErrUnauthorized
	}
	if user.Status != store.UserStatusActive {
		return nil, nil, ErrForbidden
	}
	return &client, &user, nil
}

// RevokeClientSession invalidates a client's device session token and kicks it immediately.
func (s *MasterService) RevokeClientSession(actorID uint, actorName string, isAdmin bool, clientID uint, ip string) error {
	var client store.Client
	if err := s.Store.DB.First(&client, clientID).Error; err != nil {
		return ErrNotFound
	}
	if !isAdmin && client.UserID != actorID {
		return ErrForbidden
	}
	if err := s.Store.DB.Model(&client).Update("session_token_hash", "").Error; err != nil {
		return err
	}
	s.Hub.KickClientImmediately(client.ID, "device session revoked", true)
	s.Store.AddAudit(actorID, actorName, "client.revoke", fmt.Sprintf("client#%d (%s)", client.ID, client.Name), "revoked and kicked", ip)
	return nil
}

// VerifyNodeAuth checks nodeID + secret for /ws/node.
func (s *MasterService) VerifyNodeAuth(nodeID uint, secret string) (*store.Node, error) {
	if nodeID == 0 || secret == "" {
		return nil, ErrUnauthorized
	}
	var node store.Node
	if err := s.Store.DB.First(&node, nodeID).Error; err != nil {
		return nil, ErrUnauthorized
	}
	if node.SecretHash != crypto.SHA256Hex(secret) {
		return nil, ErrUnauthorized
	}
	return &node, nil
}

func computeNodeConfigHash(n *store.Node) string {
	raw := fmt.Sprintf("%d|%s|%d|%d|%d|%s|%t|%s|%s|%s",
		n.ID, n.Host, n.BindPort, n.VhostHTTPPort, n.VhostHTTPSPort,
		n.SubDomainHost, n.AutoHTTPS, n.AllowPorts, n.AllowProtocols, n.SharedToken)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:8])
}
