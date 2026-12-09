package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"mofrp/internal/master/service"
	"mofrp/internal/master/store"
	"mofrp/pkg/crypto"
	"mofrp/pkg/version"
)

func (s *Server) handlePublicSettings(c *gin.Context) {
	cfg, err := s.Svc.Store.GetSettings()
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"site_name":         cfg.SiteName,
		"registration_mode": cfg.RegistrationMode,
		"version":           version.Version,
	})
}

func (s *Server) handleLogin(c *gin.Context) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid json"})
		return
	}
	user, err := s.Svc.AuthenticateUser(body.Username, body.Password)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	token, err := s.Svc.IssueJWT(user)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	s.Svc.Store.AddAudit(user.ID, user.Username, "auth.login", user.Username, "web login", c.ClientIP())
	c.JSON(http.StatusOK, gin.H{"token": token, "user": user})
}

func (s *Server) handleRegister(c *gin.Context) {
	var body struct {
		Username   string `json:"username"`
		Password   string `json:"password"`
		InviteCode string `json:"invite_code"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid json"})
		return
	}
	user, err := s.Svc.RegisterUser(body.Username, body.Password, body.InviteCode, c.ClientIP())
	if err != nil {
		writeServiceError(c, err)
		return
	}
	token, err := s.Svc.IssueJWT(user)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"token": token, "user": user})
}

func (s *Server) handleClientLogin(c *gin.Context) {
	var body struct {
		Username         string `json:"username"`
		Password         string `json:"password"`
		LaunchKey        string `json:"launch_key"`
		DeviceName       string `json:"device_name"`
		DeviceUID        string `json:"device_uid"`
		OSArch           string `json:"os_arch"`
		Version          string `json:"version"`
		ExistingClientID uint   `json:"existing_client_id"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid json"})
		return
	}
	var (
		user         *store.User
		client       *store.Client
		sessionToken string
		err          error
	)
	if strings.TrimSpace(body.LaunchKey) != "" {
		user, client, sessionToken, err = s.Svc.ClientLoginWithLaunchKey(
			body.LaunchKey, body.DeviceName, body.DeviceUID,
			body.OSArch, body.Version, c.ClientIP(), body.ExistingClientID,
		)
	} else {
		user, client, sessionToken, err = s.Svc.ClientLogin(
			body.Username, body.Password, body.DeviceName, body.DeviceUID,
			body.OSArch, body.Version, c.ClientIP(), body.ExistingClientID,
		)
	}
	if err != nil {
		writeServiceError(c, err)
		return
	}
	jwtToken, err := s.Svc.IssueJWT(user)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"jwt_token":            jwtToken,
		"device_session_token": sessionToken,
		"user":                 user,
		"client":               client,
	})
}

func (s *Server) handleMe(c *gin.Context) {
	u := currentUser(c)
	c.JSON(http.StatusOK, gin.H{"user": u})
}

func (s *Server) handleUpdateProfile(c *gin.Context) {
	u := currentUser(c)
	var body struct {
		Username string `json:"username"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid json"})
		return
	}
	newUsername := strings.TrimSpace(body.Username)
	if len(newUsername) < 3 || len(newUsername) > 32 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "username must be 3-32 characters"})
		return
	}
	oldUsername := u.Username
	if newUsername != oldUsername {
		err := s.Svc.Store.DB.Transaction(func(tx *gorm.DB) error {
			var existing int64
			if err := tx.Model(&store.User{}).Where("username = ? AND id != ?", newUsername, u.ID).Count(&existing).Error; err != nil {
				return err
			}
			if existing > 0 {
				return fmt.Errorf("%w: username already exists", service.ErrConflict)
			}
			if err := tx.Model(&store.User{}).Where("id = ?", u.ID).Update("username", newUsername).Error; err != nil {
				return fmt.Errorf("%w: username already exists", service.ErrConflict)
			}
			return nil
		})
		if err != nil {
			writeServiceError(c, err)
			return
		}
		u.Username = newUsername
		s.Svc.Store.AddAudit(u.ID, u.Username, "auth.update_profile", u.Username, fmt.Sprintf("username: %s -> %s", oldUsername, newUsername), c.ClientIP())
	}
	token, err := s.Svc.IssueJWT(u)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"user": u, "token": token})
}

func (s *Server) handleChangePassword(c *gin.Context) {
	u := currentUser(c)
	var body struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || len(body.NewPassword) < 6 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "new password must be at least 6 characters"})
		return
	}
	if !crypto.CheckPassword(body.OldPassword, u.PasswordHash) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "current password is incorrect"})
		return
	}
	hash, err := crypto.HashPassword(body.NewPassword)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	if err := s.Svc.Store.DB.Model(u).Update("password_hash", hash).Error; err != nil {
		writeServiceError(c, err)
		return
	}
	s.Svc.Store.AddAudit(u.ID, u.Username, "auth.change_password", u.Username, "password updated", c.ClientIP())
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (s *Server) handleDashboard(c *gin.Context) {
	u := currentUser(c)
	isAdmin := u.Role == store.RoleAdmin

	var totalNodes, onlineNodes int64
	if isAdmin {
		s.Svc.Store.DB.Model(&store.Node{}).Count(&totalNodes)
		s.Svc.Store.DB.Model(&store.Node{}).Where("status = ?", store.NodeStatusOnline).Count(&onlineNodes)
	} else {
		nodes, _ := s.Svc.ListAccessibleNodes(u)
		totalNodes = int64(len(nodes))
		for _, n := range nodes {
			if n.Status == store.NodeStatusOnline {
				onlineNodes++
			}
		}
	}

	var totalClients, onlineClients int64
	cq := s.Svc.Store.DB.Model(&store.Client{})
	if !isAdmin {
		cq = cq.Where("user_id = ?", u.ID)
	}
	cq.Count(&totalClients)
	cqOnline := s.Svc.Store.DB.Model(&store.Client{}).Where("status = ?", store.ClientStatusOnline)
	if !isAdmin {
		cqOnline = cqOnline.Where("user_id = ?", u.ID)
	}
	cqOnline.Count(&onlineClients)

	var totalTunnels, runningTunnels int64
	tq := s.Svc.Store.DB.Model(&store.Tunnel{})
	if !isAdmin {
		tq = tq.Where("user_id = ?", u.ID)
	}
	tq.Count(&totalTunnels)
	tqRun := s.Svc.Store.DB.Model(&store.Tunnel{}).Where("run_status = ?", store.TunnelRunRunning)
	if !isAdmin {
		tqRun = tqRun.Where("user_id = ?", u.ID)
	}
	tqRun.Count(&runningTunnels)

	// Last 24 hours traffic series
	since := time.Now().Add(-23 * time.Hour).Truncate(time.Hour)
	type hourRow struct {
		BucketHour time.Time
		BytesIn    int64
		BytesOut   int64
	}
	var rows []hourRow
	hq := s.Svc.Store.DB.Model(&store.TrafficHourly{}).
		Select("bucket_hour, SUM(bytes_in) as bytes_in, SUM(bytes_out) as bytes_out").
		Where("bucket_hour >= ?", since).
		Group("bucket_hour").
		Order("bucket_hour asc")
	if !isAdmin {
		hq = hq.Where("user_id = ?", u.ID)
	}
	hq.Scan(&rows)

	rowMap := make(map[int64]hourRow, len(rows))
	for _, r := range rows {
		rowMap[r.BucketHour.Truncate(time.Hour).Unix()] = r
	}
	series := make([]gin.H, 0, 24)
	var todayIn, todayOut int64
	for i := 0; i < 24; i++ {
		h := since.Add(time.Duration(i) * time.Hour)
		r := rowMap[h.Unix()]
		todayIn += r.BytesIn
		todayOut += r.BytesOut
		series = append(series, gin.H{
			"hour":      h.Format("15:04"),
			"ts":        h.Unix(),
			"bytes_in":  r.BytesIn,
			"bytes_out": r.BytesOut,
		})
	}

	var totalUsers int64
	if isAdmin {
		s.Svc.Store.DB.Model(&store.User{}).Count(&totalUsers)
	}

	c.JSON(http.StatusOK, gin.H{
		"nodes":            gin.H{"total": totalNodes, "online": onlineNodes},
		"clients":          gin.H{"total": totalClients, "online": onlineClients},
		"tunnels":          gin.H{"total": totalTunnels, "running": runningTunnels},
		"users_total":      totalUsers,
		"traffic_24h_in":   todayIn,
		"traffic_24h_out":  todayOut,
		"traffic_series":   series,
		"user_quota_bytes": u.TrafficQuotaBytes,
		"user_used_bytes":  u.TrafficUsedBytes,
	})
}

// --- Admin Users & Quotas ---

func (s *Server) handleListUsers(c *gin.Context) {
	var users []store.User
	if err := s.Svc.Store.DB.Order("id asc").Find(&users).Error; err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"users": users})
}

func (s *Server) handleCreateUser(c *gin.Context) {
	actor := currentUser(c)
	var body struct {
		Username          string `json:"username"`
		Password          string `json:"password"`
		Role              string `json:"role"`
		MaxTunnels        int    `json:"max_tunnels"`
		MaxBandwidthMbps  int    `json:"max_bandwidth_mbps"`
		TrafficQuotaBytes int64  `json:"traffic_quota_bytes"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid json"})
		return
	}
	body.Username = strings.TrimSpace(body.Username)
	if len(body.Username) < 3 || len(body.Username) > 32 || len(body.Password) < 6 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "username must be 3-32 chars and password >= 6 chars"})
		return
	}
	role := store.RoleUser
	if body.Role == store.RoleAdmin {
		role = store.RoleAdmin
	}
	hash, err := crypto.HashPassword(body.Password)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	u := store.User{
		Username:          body.Username,
		PasswordHash:      hash,
		Role:              role,
		Status:            store.UserStatusActive,
		MaxTunnels:        body.MaxTunnels,
		MaxBandwidthMbps:  body.MaxBandwidthMbps,
		TrafficQuotaBytes: body.TrafficQuotaBytes,
	}
	if err := s.Svc.Store.DB.Create(&u).Error; err != nil {
		writeServiceError(c, fmt.Errorf("%w: username already exists", service.ErrConflict))
		return
	}
	s.Svc.Store.AddAudit(actor.ID, actor.Username, "user.create", u.Username, "role="+u.Role, c.ClientIP())
	c.JSON(http.StatusCreated, gin.H{"user": u})
}

func (s *Server) handleUpdateUser(c *gin.Context) {
	actor := currentUser(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	var body struct {
		Username          *string `json:"username"`
		Password          string  `json:"password"`
		Role              string  `json:"role"`
		Status            string  `json:"status"`
		MaxTunnels        *int    `json:"max_tunnels"`
		MaxBandwidthMbps  *int    `json:"max_bandwidth_mbps"`
		TrafficQuotaBytes *int64  `json:"traffic_quota_bytes"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid json"})
		return
	}

	var newUsername *string
	if body.Username != nil {
		u := strings.TrimSpace(*body.Username)
		if len(u) < 3 || len(u) > 32 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "username must be 3-32 characters"})
			return
		}
		newUsername = &u
	}

	var newPassHash string
	if body.Password != "" {
		if len(body.Password) < 6 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "password >= 6 chars required"})
			return
		}
		hash, err := crypto.HashPassword(body.Password)
		if err != nil {
			writeServiceError(c, err)
			return
		}
		newPassHash = hash
	}

	var user store.User
	var oldUsername, oldRole string
	var wasActive bool

	err := s.Svc.Store.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&user, id).Error; err != nil {
			return service.ErrNotFound
		}
		oldUsername = user.Username
		oldRole = user.Role
		wasActive = user.Status == store.UserStatusActive

		nextRole := user.Role
		if body.Role == store.RoleAdmin || body.Role == store.RoleUser {
			nextRole = body.Role
		}
		nextStatus := user.Status
		if body.Status == store.UserStatusActive || body.Status == store.UserStatusDisabled {
			nextStatus = body.Status
		}

		if user.ID == actor.ID && user.Role == store.RoleAdmin && nextRole != store.RoleAdmin {
			return fmt.Errorf("%w: cannot demote yourself from admin", service.ErrBadRequest)
		}
		if user.ID == actor.ID && nextStatus == store.UserStatusDisabled {
			return fmt.Errorf("%w: cannot disable yourself", service.ErrBadRequest)
		}

		wasActiveAdmin := user.Role == store.RoleAdmin && user.Status == store.UserStatusActive
		willBeActiveAdmin := nextRole == store.RoleAdmin && nextStatus == store.UserStatusActive
		if wasActiveAdmin && !willBeActiveAdmin {
			var otherActiveAdmins int64
			if err := tx.Model(&store.User{}).
				Where("role = ? AND status = ? AND id != ?", store.RoleAdmin, store.UserStatusActive, user.ID).
				Count(&otherActiveAdmins).Error; err != nil {
				return err
			}
			if otherActiveAdmins == 0 {
				return fmt.Errorf("%w: at least one active admin must remain", service.ErrBadRequest)
			}
		}

		if newUsername != nil && *newUsername != user.Username {
			var existing int64
			if err := tx.Model(&store.User{}).Where("username = ? AND id != ?", *newUsername, user.ID).Count(&existing).Error; err != nil {
				return err
			}
			if existing > 0 {
				return fmt.Errorf("%w: username already exists", service.ErrConflict)
			}
			user.Username = *newUsername
		}
		if newPassHash != "" {
			user.PasswordHash = newPassHash
		}
		user.Role = nextRole
		user.Status = nextStatus
		if body.MaxTunnels != nil {
			user.MaxTunnels = *body.MaxTunnels
		}
		if body.MaxBandwidthMbps != nil {
			user.MaxBandwidthMbps = *body.MaxBandwidthMbps
		}
		if body.TrafficQuotaBytes != nil {
			user.TrafficQuotaBytes = *body.TrafficQuotaBytes
		}
		return tx.Save(&user).Error
	})
	if err != nil {
		writeServiceError(c, err)
		return
	}

	// If disabled, immediately kick all clients owned by this user
	if wasActive && user.Status == store.UserStatusDisabled {
		var clients []store.Client
		s.Svc.Store.DB.Where("user_id = ?", user.ID).Find(&clients)
		for _, cl := range clients {
			s.Svc.Hub.KickClientImmediately(cl.ID, "account disabled by admin", false)
		}
	}

	details := []string{"status=" + user.Status}
	if oldRole != user.Role {
		details = append(details, fmt.Sprintf("role=%s->%s", oldRole, user.Role))
	}
	if oldUsername != user.Username {
		details = append(details, fmt.Sprintf("username=%s->%s", oldUsername, user.Username))
	}
	actorName := actor.Username
	if actor.ID == user.ID {
		actorName = user.Username
	}
	s.Svc.Store.AddAudit(actor.ID, actorName, "user.update", user.Username, strings.Join(details, ", "), c.ClientIP())

	resp := gin.H{"user": user}
	if actor.ID == user.ID {
		if token, err := s.Svc.IssueJWT(&user); err == nil {
			resp["token"] = token
		}
	}
	c.JSON(http.StatusOK, resp)
}

func (s *Server) handleResetUserTraffic(c *gin.Context) {
	actor := currentUser(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	if err := s.Svc.Store.DB.Model(&store.User{}).Where("id = ?", id).Update("traffic_used_bytes", 0).Error; err != nil {
		writeServiceError(c, err)
		return
	}
	s.Svc.Store.AddAudit(actor.ID, actor.Username, "user.reset_traffic", fmt.Sprintf("user#%d", id), "traffic counter reset", c.ClientIP())
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (s *Server) handleAddUserTraffic(c *gin.Context) {
	actor := currentUser(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	var body struct {
		DeltaBytes int64 `json:"delta_bytes"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.DeltaBytes <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "delta_bytes must be a positive integer"})
		return
	}
	var user store.User
	var oldQuota int64
	err := s.Svc.Store.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&user, id).Error; err != nil {
			return service.ErrNotFound
		}
		oldQuota = user.TrafficQuotaBytes
		user.TrafficQuotaBytes += body.DeltaBytes
		return tx.Model(&user).Update("traffic_quota_bytes", user.TrafficQuotaBytes).Error
	})
	if err != nil {
		writeServiceError(c, err)
		return
	}
	s.Svc.Store.AddAudit(actor.ID, actor.Username, "user.add_traffic", user.Username,
		fmt.Sprintf("delta=%d quota=%d->%d", body.DeltaBytes, oldQuota, user.TrafficQuotaBytes), c.ClientIP())
	c.JSON(http.StatusOK, gin.H{"user": user})
}

func (s *Server) handleGenerateUserLaunchCode(c *gin.Context) {
	actor := currentUser(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	var body struct {
		MasterURL string `json:"master_url"`
	}
	_ = c.ShouldBindJSON(&body)
	masterURL := strings.TrimSpace(body.MasterURL)
	if masterURL == "" {
		if cfg, err := s.Svc.Store.GetSettings(); err == nil && strings.TrimSpace(cfg.DownloadBaseURL) != "" {
			masterURL = strings.TrimSpace(cfg.DownloadBaseURL)
		} else {
			masterURL = resolveRequestBaseURL(c)
		}
	}
	code, user, err := s.Svc.GenerateUserLaunchCode(actor.ID, actor.Username, id, masterURL, c.ClientIP())
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"launch_code": code,
		"master_url":  strings.TrimRight(masterURL, "/"),
		"username":    user.Username,
		"user_id":     user.ID,
	})
}

func (s *Server) handleDeleteUser(c *gin.Context) {
	actor := currentUser(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	if id == actor.ID {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cannot delete yourself"})
		return
	}
	var clients []store.Client
	var targetName string
	err := s.Svc.Store.DB.Transaction(func(tx *gorm.DB) error {
		var user store.User
		if err := tx.First(&user, id).Error; err != nil {
			return service.ErrNotFound
		}
		if user.Role == store.RoleAdmin && user.Status == store.UserStatusActive {
			var otherActiveAdmins int64
			if err := tx.Model(&store.User{}).
				Where("role = ? AND status = ? AND id != ?", store.RoleAdmin, store.UserStatusActive, user.ID).
				Count(&otherActiveAdmins).Error; err != nil {
				return err
			}
			if otherActiveAdmins == 0 {
				return fmt.Errorf("%w: at least one active admin must remain", service.ErrBadRequest)
			}
		}
		targetName = user.Username
		tx.Where("user_id = ?", id).Find(&clients)
		if err := tx.Where("user_id = ?", id).Delete(&store.Tunnel{}).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", id).Delete(&store.Client{}).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", id).Delete(&store.UserNodePermission{}).Error; err != nil {
			return err
		}
		return tx.Delete(&store.User{}, id).Error
	})
	if err != nil {
		writeServiceError(c, err)
		return
	}
	for _, cl := range clients {
		s.Svc.Hub.KickClientImmediately(cl.ID, "user deleted", true)
	}
	s.Svc.Store.AddAudit(actor.ID, actor.Username, "user.delete", fmt.Sprintf("user#%d (%s)", id, targetName), "deleted with resources", c.ClientIP())
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// --- Invite Codes ---

func (s *Server) handleListInvites(c *gin.Context) {
	var invites []store.InviteCode
	s.Svc.Store.DB.Order("id desc").Find(&invites)
	c.JSON(http.StatusOK, gin.H{"invites": invites})
}

func (s *Server) handleCreateInvite(c *gin.Context) {
	actor := currentUser(c)
	var body struct {
		MaxUses      int `json:"max_uses"`
		ExpiresHours int `json:"expires_hours"`
	}
	_ = c.ShouldBindJSON(&body)
	if body.MaxUses <= 0 {
		body.MaxUses = 1
	}
	code, err := crypto.RandomHex(6)
	if err != nil {
		writeServiceError(c, err)
		return
	}
	inv := store.InviteCode{
		Code:      strings.ToUpper(code),
		CreatedBy: actor.ID,
		MaxUses:   body.MaxUses,
	}
	if body.ExpiresHours > 0 {
		t := time.Now().Add(time.Duration(body.ExpiresHours) * time.Hour)
		inv.ExpiresAt = &t
	}
	if err := s.Svc.Store.DB.Create(&inv).Error; err != nil {
		writeServiceError(c, err)
		return
	}
	s.Svc.Store.AddAudit(actor.ID, actor.Username, "invite.create", inv.Code, fmt.Sprintf("max_uses=%d", inv.MaxUses), c.ClientIP())
	c.JSON(http.StatusCreated, gin.H{"invite": inv})
}

func (s *Server) handleDeleteInvite(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	s.Svc.Store.DB.Delete(&store.InviteCode{}, id)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// --- Settings & Audit Logs ---

func (s *Server) handleGetSettings(c *gin.Context) {
	cfg, err := s.Svc.Store.GetSettings()
	if err != nil {
		writeServiceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"settings": cfg})
}

func (s *Server) handleUpdateSettings(c *gin.Context) {
	actor := currentUser(c)
	cfg, err := s.Svc.Store.GetSettings()
	if err != nil {
		writeServiceError(c, err)
		return
	}
	var body struct {
		SiteName              string  `json:"site_name"`
		RegistrationMode      string  `json:"registration_mode"`
		DefaultMaxTunnels     *int    `json:"default_max_tunnels"`
		DefaultMaxBandwidth   *int    `json:"default_max_bandwidth_mbps"`
		DefaultTrafficQuotaGB *int64  `json:"default_traffic_quota_gb"`
		ReservedSubdomains    string  `json:"reserved_subdomains"`
		GitHubRepo            string  `json:"github_repo"`
		GitHubMirror          string  `json:"github_mirror"`
		UseGitHubMirror       *bool   `json:"use_github_mirror"`
		UpdateProxyURL        *string `json:"update_proxy_url"`
		DownloadBaseURL       *string `json:"download_base_url"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid json"})
		return
	}
	if strings.TrimSpace(body.SiteName) != "" {
		cfg.SiteName = strings.TrimSpace(body.SiteName)
	}
	if body.RegistrationMode == store.RegisterClosed || body.RegistrationMode == store.RegisterInvite || body.RegistrationMode == store.RegisterOpen {
		cfg.RegistrationMode = body.RegistrationMode
	}
	if body.DefaultMaxTunnels != nil {
		cfg.DefaultMaxTunnels = *body.DefaultMaxTunnels
	}
	if body.DefaultMaxBandwidth != nil {
		cfg.DefaultMaxBandwidth = *body.DefaultMaxBandwidth
	}
	if body.DefaultTrafficQuotaGB != nil {
		cfg.DefaultTrafficQuotaGB = *body.DefaultTrafficQuotaGB
	}
	if body.ReservedSubdomains != "" {
		cfg.ReservedSubdomains = body.ReservedSubdomains
	}
	if strings.TrimSpace(body.GitHubRepo) != "" {
		cfg.GitHubRepo = strings.TrimSpace(body.GitHubRepo)
	}
	if strings.TrimSpace(body.GitHubMirror) != "" {
		cfg.GitHubMirror = strings.TrimSpace(body.GitHubMirror)
	}
	if body.UseGitHubMirror != nil {
		cfg.UseGitHubMirror = *body.UseGitHubMirror
	}
	if body.UpdateProxyURL != nil {
		proxyURL := strings.TrimSpace(*body.UpdateProxyURL)
		if _, err := service.ValidateProxyURL(proxyURL); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		cfg.UpdateProxyURL = proxyURL
	}
	if body.DownloadBaseURL != nil {
		cfg.DownloadBaseURL = strings.TrimSpace(*body.DownloadBaseURL)
	}
	if err := s.Svc.Store.DB.Save(cfg).Error; err != nil {
		writeServiceError(c, err)
		return
	}
	s.Svc.Store.AddAudit(actor.ID, actor.Username, "settings.update", "global", "reg_mode="+cfg.RegistrationMode, c.ClientIP())
	c.JSON(http.StatusOK, gin.H{"settings": cfg})
}

func (s *Server) handleListAuditLogs(c *gin.Context) {
	var logs []store.AuditLog
	q := s.Svc.Store.DB.Order("id desc").Limit(200)
	if action := strings.TrimSpace(c.Query("action")); action != "" {
		q = q.Where("action LIKE ?", "%"+action+"%")
	}
	q.Find(&logs)
	c.JSON(http.StatusOK, gin.H{"logs": logs})
}
