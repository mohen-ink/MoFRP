package service

import (
	"context"
	stdcrypto "crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/go-acme/lego/v4/certcrypto"
	"github.com/go-acme/lego/v4/certificate"
	"github.com/go-acme/lego/v4/challenge/dns01"
	"github.com/go-acme/lego/v4/lego"
	"github.com/go-acme/lego/v4/providers/dns/cloudflare"
	"github.com/go-acme/lego/v4/registration"
	"gorm.io/gorm"

	"mofrp/internal/master/store"
	"mofrp/pkg/crypto"
)

// acmeUser implements lego's registration.User interface.
type acmeUser struct {
	Email        string
	Registration *registration.Resource
	Key          stdcrypto.PrivateKey
}

func (u *acmeUser) GetEmail() string                        { return u.Email }
func (u *acmeUser) GetRegistration() *registration.Resource { return u.Registration }
func (u *acmeUser) GetPrivateKey() stdcrypto.PrivateKey     { return u.Key }

type DNSProviderInput struct {
	Name       string `json:"name"`
	Provider   string `json:"provider"` // default cloudflare
	APIToken   string `json:"api_token"`
	Email      string `json:"email"`
	UseStaging bool   `json:"use_staging"`
}

func (s *MasterService) ListDNSProviders() ([]store.DNSProvider, error) {
	var list []store.DNSProvider
	if err := s.Store.DB.Order("id asc").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (s *MasterService) CreateDNSProvider(actorID uint, actorName string, in DNSProviderInput, ip string) (*store.DNSProvider, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Provider = strings.ToLower(strings.TrimSpace(in.Provider))
	in.APIToken = strings.TrimSpace(in.APIToken)
	in.Email = strings.TrimSpace(in.Email)
	if in.Provider == "" {
		in.Provider = "cloudflare"
	}
	if in.Provider != "cloudflare" {
		return nil, fmt.Errorf("%w: currently only 'cloudflare' DNS provider is supported", ErrBadRequest)
	}
	if in.Name == "" || in.APIToken == "" || in.Email == "" {
		return nil, fmt.Errorf("%w: name, email and api_token are required", ErrBadRequest)
	}
	enc, err := crypto.EncryptString(s.EncKey, in.APIToken)
	if err != nil {
		return nil, err
	}
	prov := store.DNSProvider{
		Name:         in.Name,
		Provider:     in.Provider,
		APITokenEnc:  enc,
		TokenPreview: maskSecret(in.APIToken),
		Email:        in.Email,
		UseStaging:   in.UseStaging,
	}
	if err := s.Store.DB.Create(&prov).Error; err != nil {
		return nil, fmt.Errorf("%w: %v", ErrConflict, err)
	}
	s.Store.AddAudit(actorID, actorName, "dns_provider.create", prov.Name, "provider="+prov.Provider, ip)
	return &prov, nil
}

func (s *MasterService) DeleteDNSProvider(actorID uint, actorName string, id uint, ip string) error {
	var prov store.DNSProvider
	if err := s.Store.DB.First(&prov, id).Error; err != nil {
		return ErrNotFound
	}
	var used int64
	s.Store.DB.Model(&store.Certificate{}).Where("provider_id = ?", id).Count(&used)
	if used > 0 {
		return fmt.Errorf("%w: provider is still referenced by %d certificate(s)", ErrConflict, used)
	}
	if err := s.Store.DB.Delete(&prov).Error; err != nil {
		return err
	}
	s.Store.AddAudit(actorID, actorName, "dns_provider.delete", prov.Name, "deleted", ip)
	return nil
}

func (s *MasterService) ListCertificates() ([]store.Certificate, error) {
	var certs []store.Certificate
	if err := s.Store.DB.Preload("Node").Preload("Provider").Order("id asc").Find(&certs).Error; err != nil {
		return nil, err
	}
	now := time.Now()
	for i := range certs {
		if certs[i].Status == store.CertStatusValid && certs[i].NotAfter != nil && now.After(*certs[i].NotAfter) {
			certs[i].Status = store.CertStatusExpired
		}
	}
	return certs, nil
}

// IssueNodeWildcardCert issues or renews a Let's Encrypt wildcard cert (*.SubDomainHost + SubDomainHost) via Cloudflare DNS-01.
func (s *MasterService) IssueNodeWildcardCert(actorID uint, actorName string, nodeID, providerID uint, ip string) (*store.Certificate, error) {
	s.certMu.Lock()
	defer s.certMu.Unlock()

	var node store.Node
	if err := s.Store.DB.First(&node, nodeID).Error; err != nil {
		return nil, fmt.Errorf("%w: node not found", ErrNotFound)
	}
	baseDomain := strings.ToLower(strings.TrimSpace(node.SubDomainHost))
	if baseDomain == "" || !strings.Contains(baseDomain, ".") {
		return nil, fmt.Errorf("%w: node %q must configure a valid subdomain_host (e.g. node1.example.com) first", ErrBadRequest, node.Name)
	}

	var prov store.DNSProvider
	if err := s.Store.DB.First(&prov, providerID).Error; err != nil {
		return nil, fmt.Errorf("%w: DNS provider not found", ErrNotFound)
	}
	apiToken, err := crypto.DecryptString(s.EncKey, prov.APITokenEnc)
	if err != nil || apiToken == "" {
		return nil, fmt.Errorf("failed to decrypt DNS API token: %v", err)
	}

	// Upsert certificate row in "issuing" state
	var cert store.Certificate
	err = s.Store.DB.Where("node_id = ?", node.ID).First(&cert).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		cert = store.Certificate{
			NodeID:     node.ID,
			ProviderID: &prov.ID,
			Domain:     "*." + baseDomain,
			Source:     "acme",
			Status:     store.CertStatusIssuing,
			AutoRenew:  true,
		}
		if err := s.Store.DB.Create(&cert).Error; err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	} else {
		cert.ProviderID = &prov.ID
		cert.Domain = "*." + baseDomain
		cert.Source = "acme"
		cert.Status = store.CertStatusIssuing
		cert.LastError = ""
		cert.AutoRenew = true
		_ = s.Store.DB.Save(&cert).Error
	}

	// Load or create ECDSA P256 ACME account key
	var acctKey *ecdsa.PrivateKey
	if cert.AccountKeyEnc != "" {
		if rawPEM, decErr := crypto.DecryptString(s.EncKey, cert.AccountKeyEnc); decErr == nil {
			if parsed, parseErr := parseECPrivateKeyPEM(rawPEM); parseErr == nil {
				acctKey = parsed
			}
		}
	}
	if acctKey == nil {
		acctKey, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return s.markCertError(&cert, err)
		}
		keyPEM, encErr := encodeECPrivateKeyPEM(acctKey)
		if encErr != nil {
			return s.markCertError(&cert, encErr)
		}
		cert.AccountKeyEnc, encErr = crypto.EncryptString(s.EncKey, keyPEM)
		if encErr != nil {
			return s.markCertError(&cert, encErr)
		}
	}

	user := &acmeUser{
		Email: prov.Email,
		Key:   acctKey,
	}
	legoCfg := lego.NewConfig(user)
	if prov.UseStaging {
		legoCfg.CADirURL = lego.LEDirectoryStaging
	} else {
		legoCfg.CADirURL = lego.LEDirectoryProduction
	}
	legoCfg.Certificate.KeyType = certcrypto.EC256

	client, err := lego.NewClient(legoCfg)
	if err != nil {
		return s.markCertError(&cert, fmt.Errorf("init acme client: %w", err))
	}

	cfCfg := cloudflare.NewDefaultConfig()
	cfCfg.AuthToken = apiToken
	cfCfg.ZoneToken = apiToken
	cfCfg.PropagationTimeout = 180 * time.Second
	cfCfg.PollingInterval = 5 * time.Second
	cfProv, err := cloudflare.NewDNSProviderConfig(cfCfg)
	if err != nil {
		return s.markCertError(&cert, fmt.Errorf("init cloudflare dns provider: %w", err))
	}
	if err := client.Challenge.SetDNS01Provider(
		cfProv,
		dns01.AddRecursiveNameservers([]string{"1.1.1.1:53", "8.8.8.8:53"}),
	); err != nil {
		return s.markCertError(&cert, fmt.Errorf("set dns01 provider: %w", err))
	}

	reg, err := client.Registration.Register(registration.RegisterOptions{TermsOfServiceAgreed: true})
	if err != nil {
		return s.markCertError(&cert, fmt.Errorf("acme register: %w", err))
	}
	user.Registration = reg

	domains := []string{"*." + baseDomain, baseDomain}
	res, err := client.Certificate.Obtain(certificate.ObtainRequest{
		Domains: domains,
		Bundle:  true,
	})
	if err != nil {
		return s.markCertError(&cert, fmt.Errorf("acme obtain %v: %w", domains, err))
	}

	notAfter, fp, err := inspectCertPair(string(res.Certificate), string(res.PrivateKey))
	if err != nil {
		return s.markCertError(&cert, err)
	}
	keyEnc, err := crypto.EncryptString(s.EncKey, string(res.PrivateKey))
	if err != nil {
		return s.markCertError(&cert, err)
	}

	cert.CertPEM = string(res.Certificate)
	cert.KeyPEMEnc = keyEnc
	cert.Fingerprint = fp
	cert.NotAfter = &notAfter
	cert.Status = store.CertStatusValid
	cert.LastError = ""
	if err := s.Store.DB.Save(&cert).Error; err != nil {
		return nil, err
	}

	// Automatically enable AutoHTTPS on the node (and default VhostHTTPSPort to 443 if unset)
	updates := map[string]any{"auto_https": true}
	if node.VhostHTTPSPort == 0 {
		updates["vhost_https_port"] = 443
	}
	if err := s.Store.DB.Model(&node).Updates(updates).Error; err != nil {
		return nil, err
	}
	_ = s.PushNodeConfig(node.ID)
	s.resyncClientsForNode(node.ID)

	s.Store.AddAudit(actorID, actorName, "cert.issue", cert.Domain, fmt.Sprintf("node#%d expires=%s", node.ID, notAfter.Format("2006-01-02")), ip)
	s.Store.DB.Preload("Node").Preload("Provider").First(&cert, cert.ID)
	return &cert, nil
}

// UploadManualCert imports user-provided PEM cert & key for a node and pushes it in-memory.
func (s *MasterService) UploadManualCert(actorID uint, actorName string, nodeID uint, certPEM, keyPEM, ip string) (*store.Certificate, error) {
	s.certMu.Lock()
	defer s.certMu.Unlock()

	certPEM = strings.TrimSpace(certPEM)
	keyPEM = strings.TrimSpace(keyPEM)
	if certPEM == "" || keyPEM == "" {
		return nil, fmt.Errorf("%w: cert_pem and key_pem are required", ErrBadRequest)
	}
	var node store.Node
	if err := s.Store.DB.First(&node, nodeID).Error; err != nil {
		return nil, fmt.Errorf("%w: node not found", ErrNotFound)
	}
	notAfter, fp, err := inspectCertPair(certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid certificate/key PEM: %v", ErrBadRequest, err)
	}
	keyEnc, err := crypto.EncryptString(s.EncKey, keyPEM)
	if err != nil {
		return nil, err
	}

	domain := "*." + node.SubDomainHost
	if node.SubDomainHost == "" {
		domain = node.Host
	}

	var cert store.Certificate
	err = s.Store.DB.Where("node_id = ?", node.ID).First(&cert).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		cert = store.Certificate{
			NodeID:      node.ID,
			Domain:      domain,
			Source:      "manual",
			CertPEM:     certPEM,
			KeyPEMEnc:   keyEnc,
			Fingerprint: fp,
			NotAfter:    &notAfter,
			Status:      store.CertStatusValid,
			AutoRenew:   false,
		}
		if err := s.Store.DB.Create(&cert).Error; err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	} else {
		cert.ProviderID = nil
		cert.Domain = domain
		cert.Source = "manual"
		cert.CertPEM = certPEM
		cert.KeyPEMEnc = keyEnc
		cert.Fingerprint = fp
		cert.NotAfter = &notAfter
		cert.Status = store.CertStatusValid
		cert.LastError = ""
		cert.AutoRenew = false
		if err := s.Store.DB.Save(&cert).Error; err != nil {
			return nil, err
		}
	}

	updates := map[string]any{"auto_https": true}
	if node.VhostHTTPSPort == 0 {
		updates["vhost_https_port"] = 443
	}
	if err := s.Store.DB.Model(&node).Updates(updates).Error; err != nil {
		return nil, err
	}
	_ = s.PushNodeConfig(node.ID)
	s.resyncClientsForNode(node.ID)

	s.Store.AddAudit(actorID, actorName, "cert.upload", cert.Domain, fmt.Sprintf("manual node#%d expires=%s", node.ID, notAfter.Format("2006-01-02")), ip)
	s.Store.DB.Preload("Node").Preload("Provider").First(&cert, cert.ID)
	return &cert, nil
}

func (s *MasterService) RenewCert(actorID uint, actorName string, certID uint, ip string) (*store.Certificate, error) {
	var cert store.Certificate
	if err := s.Store.DB.First(&cert, certID).Error; err != nil {
		return nil, ErrNotFound
	}
	if cert.Source != "acme" || cert.ProviderID == nil {
		return nil, fmt.Errorf("%w: only ACME certificates with a DNS provider can be renewed", ErrBadRequest)
	}
	return s.IssueNodeWildcardCert(actorID, actorName, cert.NodeID, *cert.ProviderID, ip)
}

func (s *MasterService) DeleteCert(actorID uint, actorName string, certID uint, ip string) error {
	var cert store.Certificate
	if err := s.Store.DB.First(&cert, certID).Error; err != nil {
		return ErrNotFound
	}
	if err := s.Store.DB.Delete(&cert).Error; err != nil {
		return err
	}
	if err := s.Store.DB.Model(&store.Node{}).Where("id = ?", cert.NodeID).Update("auto_https", false).Error; err != nil {
		return err
	}
	_ = s.PushNodeConfig(cert.NodeID)
	s.resyncClientsForNode(cert.NodeID)
	s.Store.AddAudit(actorID, actorName, "cert.delete", cert.Domain, fmt.Sprintf("node#%d", cert.NodeID), ip)
	return nil
}

// StartAutoRenewLoop periodically checks ACME certificates expiring within 30 days and renews them automatically.
func (s *MasterService) StartAutoRenewLoop(ctx context.Context) {
	go func() {
		// Delay initial check briefly after boot
		select {
		case <-ctx.Done():
			return
		case <-time.After(1 * time.Minute):
		}
		s.renewExpiringCertificates()

		ticker := time.NewTicker(12 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.renewExpiringCertificates()
			}
		}
	}()
}

func (s *MasterService) renewExpiringCertificates() {
	var certs []store.Certificate
	s.Store.DB.Where("source = ? AND auto_renew = ? AND provider_id IS NOT NULL", "acme", true).Find(&certs)
	threshold := time.Now().Add(30 * 24 * time.Hour)
	for _, c := range certs {
		if c.NotAfter != nil && c.NotAfter.After(threshold) && c.Status == store.CertStatusValid {
			continue
		}
		log.Printf("[master] auto-renewing certificate #%d (%s) for node#%d", c.ID, c.Domain, c.NodeID)
		if _, err := s.IssueNodeWildcardCert(0, "system", c.NodeID, *c.ProviderID, "127.0.0.1"); err != nil {
			log.Printf("[master] auto-renew certificate #%d failed: %v", c.ID, err)
		}
	}
}

func (s *MasterService) resyncClientsForNode(nodeID uint) {
	var userIDs []uint
	s.Store.DB.Model(&store.Tunnel{}).Where("node_id = ?", nodeID).Distinct("user_id").Pluck("user_id", &userIDs)
	for _, uid := range userIDs {
		s.SyncUserTunnels(uid)
	}
	_ = s.PushNodeHTTPSHosts(nodeID)
}

func (s *MasterService) markCertError(cert *store.Certificate, err error) (*store.Certificate, error) {
	cert.Status = store.CertStatusError
	cert.LastError = err.Error()
	_ = s.Store.DB.Save(cert).Error
	return cert, err
}

func inspectCertPair(certPEM, keyPEM string) (time.Time, string, error) {
	pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		return time.Time{}, "", err
	}
	if len(pair.Certificate) == 0 {
		return time.Time{}, "", errors.New("certificate chain is empty")
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return time.Time{}, "", err
	}
	sum := sha256.Sum256(leaf.Raw)
	return leaf.NotAfter, hex.EncodeToString(sum[:16]), nil
}

func encodeECPrivateKeyPEM(key *ecdsa.PrivateKey) (string, error) {
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})), nil
}

func parseECPrivateKeyPEM(pemStr string) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(pemStr))
	if block == nil {
		return nil, errors.New("invalid pem")
	}
	return x509.ParseECPrivateKey(block.Bytes)
}

func maskSecret(secret string) string {
	n := len(secret)
	if n <= 8 {
		return "****"
	}
	return secret[:4] + "…" + secret[n-4:]
}
