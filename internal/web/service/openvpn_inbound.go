package service

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
)

const openvpnServerConfigDir = "/etc/x-ui/openvpn-server"

var (
	openvpnClientNameRegex = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,47}$`)
	openvpnServerMu        sync.Mutex
	openvpnServerProcs     = map[int]*exec.Cmd{}
)

type OpenVPNInboundView struct {
	Id                int    `json:"id"`
	Tag               string `json:"tag"`
	Remark            string `json:"remark"`
	Enabled           bool   `json:"enabled"`
	Listen            string `json:"listen"`
	Port              int    `json:"port"`
	Proto             string `json:"proto"`
	ShareAddrStrategy string `json:"shareAddrStrategy"`
	ShareAddr         string `json:"shareAddr"`
	SharePort         int    `json:"sharePort"`
	BackupEndpoints   string `json:"backupEndpoints"`
	CFZoneID          string `json:"cfZoneId"`
	CFRecordName      string `json:"cfRecordName"`
	HasCFToken        bool   `json:"hasCfToken"`
	Subnet            string `json:"subnet"`
	DNS1              string `json:"dns1"`
	DNS2              string `json:"dns2"`
	OutboundTag       string `json:"outboundTag"`
	InterfaceName     string `json:"interfaceName"`
	Status            string `json:"status"`
	LastError         string `json:"lastError"`
	ClientCount       int64  `json:"clientCount"`
	CreatedAt         int64  `json:"createdAt"`
	UpdatedAt         int64  `json:"updatedAt"`
}

type OpenVPNInboundRequest struct {
	Tag               string `json:"tag"`
	Remark            string `json:"remark"`
	Enabled           bool   `json:"enabled"`
	Listen            string `json:"listen"`
	Port              int    `json:"port"`
	Proto             string `json:"proto"`
	ShareAddrStrategy string `json:"shareAddrStrategy"`
	ShareAddr         string `json:"shareAddr"`
	SharePort         int    `json:"sharePort"`
	BackupEndpoints   string `json:"backupEndpoints"`
	CFZoneID          string `json:"cfZoneId"`
	CFRecordName      string `json:"cfRecordName"`
	CFAPIToken        string `json:"cfApiToken"`
	Subnet            string `json:"subnet"`
	DNS1              string `json:"dns1"`
	DNS2              string `json:"dns2"`
	OutboundTag       string `json:"outboundTag"`
}

type OpenVPNInboundClientRequest struct {
	Name       string `json:"name"`
	Remark     string `json:"remark"`
	Enabled    bool   `json:"enabled"`
	ExpiryTime int64  `json:"expiryTime"`
	TotalBytes int64  `json:"totalBytes"`
}

type OpenVPNClientProfile struct {
	Filename  string `json:"filename"`
	Content   string `json:"content"`
	ShareHost string `json:"shareHost"`
	SharePort int    `json:"sharePort"`
	Proto     string `json:"proto"`
}

type OpenVPNLivePeer struct {
	InboundId   int    `json:"inboundId"`
	InboundTag  string `json:"inboundTag"`
	ClientName  string `json:"clientName"`
	RealAddress string `json:"realAddress"`
	VirtualIP   string `json:"virtualIp"`
	BytesRx     int64  `json:"bytesRx"`
	BytesTx     int64  `json:"bytesTx"`
	ConnectedAt string `json:"connectedAt"`
}

type OpenVPNInboundService struct{}

func openvpnServerIface(id int) string {
	return fmt.Sprintf("ovpns%d", id)
}

func openvpnServerRulePref(id int) int {
	return 1400 + id
}

func openvpnServerToView(row model.OpenVPNInbound, clientCount int64) OpenVPNInboundView {
	return OpenVPNInboundView{
		Id:                row.Id,
		Tag:               row.Tag,
		Remark:            row.Remark,
		Enabled:           row.Enabled,
		Listen:            row.Listen,
		Port:              row.Port,
		Proto:             row.Proto,
		ShareAddrStrategy: row.ShareAddrStrategy,
		ShareAddr:         row.ShareAddr,
		SharePort:         row.SharePort,
		BackupEndpoints:   row.BackupEndpoints,
		CFZoneID:          row.CFZoneID,
		CFRecordName:      row.CFRecordName,
		HasCFToken:        strings.TrimSpace(row.CFAPIToken) != "",
		Subnet:            row.Subnet,
		DNS1:              row.DNS1,
		DNS2:              row.DNS2,
		OutboundTag:       row.OutboundTag,
		InterfaceName:     row.InterfaceName,
		Status:            row.Status,
		LastError:         row.LastError,
		ClientCount:       clientCount,
		CreatedAt:         row.CreatedAt,
		UpdatedAt:         row.UpdatedAt,
	}
}

func randomSerial() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	return rand.Int(rand.Reader, limit)
}

func generateTLSCryptKey() (string, error) {
	buf := make([]byte, 256)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	hexStr := hex.EncodeToString(buf)
	var b strings.Builder
	b.WriteString("-----BEGIN OpenVPN Static key V1-----\n")
	for i := 0; i < len(hexStr); i += 32 {
		b.WriteString(hexStr[i : i+32])
		b.WriteByte('\n')
	}
	b.WriteString("-----END OpenVPN Static key V1-----\n")
	return b.String(), nil
}

func generateOpenVPNServerPKI(tag string) (caCertPEM, caKeyPEM, srvCertPEM, srvKeyPEM, tlsCryptPEM string, err error) {
	caKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", "", "", "", "", err
	}
	caSerial, err := randomSerial()
	if err != nil {
		return "", "", "", "", "", err
	}
	now := time.Now().Add(-5 * time.Minute)
	caTmpl := &x509.Certificate{
		SerialNumber:          caSerial,
		Subject:               pkix.Name{CommonName: "KashiNet-CA-" + tag},
		NotBefore:             now,
		NotAfter:              now.Add(10 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		return "", "", "", "", "", err
	}
	caCertPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}))
	caKeyPEM = string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(caKey)}))

	srvKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", "", "", "", "", err
	}
	srvSerial, err := randomSerial()
	if err != nil {
		return "", "", "", "", "", err
	}
	srvTmpl := &x509.Certificate{
		SerialNumber:          srvSerial,
		Subject:               pkix.Name{CommonName: "KashiNet-Server-" + tag},
		NotBefore:             now,
		NotAfter:              now.Add(10 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  false,
	}
	srvDER, err := x509.CreateCertificate(rand.Reader, srvTmpl, caTmpl, &srvKey.PublicKey, caKey)
	if err != nil {
		return "", "", "", "", "", err
	}
	srvCertPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srvDER}))
	srvKeyPEM = string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(srvKey)}))

	tlsCryptPEM, err = generateTLSCryptKey()
	if err != nil {
		return "", "", "", "", "", err
	}
	return caCertPEM, caKeyPEM, srvCertPEM, srvKeyPEM, tlsCryptPEM, nil
}

func generateOpenVPNClientCert(caCertPEM, caKeyPEM, commonName string) (certPEM, keyPEM string, err error) {
	caCertBlock, _ := pem.Decode([]byte(caCertPEM))
	if caCertBlock == nil {
		return "", "", errors.New("invalid CA certificate PEM")
	}
	caCert, err := x509.ParseCertificate(caCertBlock.Bytes)
	if err != nil {
		return "", "", err
	}
	caKeyBlock, _ := pem.Decode([]byte(caKeyPEM))
	if caKeyBlock == nil {
		return "", "", errors.New("invalid CA key PEM")
	}
	caKey, err := x509.ParsePKCS1PrivateKey(caKeyBlock.Bytes)
	if err != nil {
		return "", "", err
	}
	cliKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", "", err
	}
	serial, err := randomSerial()
	if err != nil {
		return "", "", err
	}
	now := time.Now().Add(-5 * time.Minute)
	cliTmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: commonName},
		NotBefore:             now,
		NotAfter:              now.Add(10 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		IsCA:                  false,
	}
	cliDER, err := x509.CreateCertificate(rand.Reader, cliTmpl, caCert, &cliKey.PublicKey, caKey)
	if err != nil {
		return "", "", err
	}
	certPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cliDER}))
	keyPEM = string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(cliKey)}))
	return certPEM, keyPEM, nil
}

func parseSubnetToNetmask(cidr string) (netIP, maskIP string, err error) {
	_, ipNet, err := net.ParseCIDR(strings.TrimSpace(cidr))
	if err != nil {
		return "", "", fmt.Errorf("invalid subnet CIDR %q: %w", cidr, err)
	}
	ip4 := ipNet.IP.To4()
	if ip4 == nil {
		return "", "", fmt.Errorf("subnet %q must be IPv4", cidr)
	}
	m := ipNet.Mask
	maskIP = fmt.Sprintf("%d.%d.%d.%d", m[0], m[1], m[2], m[3])
	return ip4.String(), maskIP, nil
}

func BuildOpenVPNServerConfig(row model.OpenVPNInbound, dir string) (string, error) {
	netIP, maskIP, err := parseSubnetToNetmask(row.Subnet)
	if err != nil {
		return "", err
	}
	iface := openvpnServerIface(row.Id)
	if row.Id <= 0 {
		iface = "ovpns0"
	}
	ccdDir := filepath.Join(dir, fmt.Sprintf("ccd-%d", row.Id))
	statusPath := filepath.Join(dir, fmt.Sprintf("status-%d.log", row.Id))
	proto := strings.ToLower(strings.TrimSpace(row.Proto))
	if proto != "tcp" {
		proto = "udp"
	}
	dns1 := strings.TrimSpace(row.DNS1)
	if dns1 == "" {
		dns1 = "1.1.1.1"
	}
	dns2 := strings.TrimSpace(row.DNS2)
	if dns2 == "" {
		dns2 = "8.8.8.8"
	}

	var b strings.Builder
	listen := strings.TrimSpace(row.Listen)
	if listen != "" && listen != "0.0.0.0" && listen != "::" {
		fmt.Fprintf(&b, "local %s\n", listen)
	}
	fmt.Fprintf(&b, "port %d\n", row.Port)
	if proto == "tcp" {
		b.WriteString("proto tcp-server\n")
	} else {
		b.WriteString("proto udp\n")
		b.WriteString("explicit-exit-notify 1\n")
	}
	fmt.Fprintf(&b, "dev %s\n", iface)
	b.WriteString("dev-type tun\n")
	b.WriteString("topology subnet\n")
	fmt.Fprintf(&b, "server %s %s\n", netIP, maskIP)
	b.WriteString("persist-key\n")
	b.WriteString("persist-tun\n")
	b.WriteString("keepalive 5 25\n")
	b.WriteString("dh none\n")
	b.WriteString("push-peer-info\n")
	b.WriteString("status-version 2\n")
	b.WriteString("data-ciphers AES-256-GCM:AES-128-GCM:CHACHA20-POLY1305\n")
	b.WriteString("data-ciphers-fallback AES-256-CBC\n")
	b.WriteString("auth SHA256\n")
	fmt.Fprintf(&b, "client-config-dir %s\n", ccdDir)
	fmt.Fprintf(&b, "status %s 10\n", statusPath)
	b.WriteString("push \"redirect-gateway def1 bypass-dhcp\"\n")
	fmt.Fprintf(&b, "push \"dhcp-option DNS %s\"\n", dns1)
	fmt.Fprintf(&b, "push \"dhcp-option DNS %s\"\n", dns2)
	b.WriteString("verb 3\n\n")
	b.WriteString("<ca>\n" + strings.TrimSpace(row.CACertPEM) + "\n</ca>\n")
	b.WriteString("<cert>\n" + strings.TrimSpace(row.ServerCertPEM) + "\n</cert>\n")
	b.WriteString("<key>\n" + strings.TrimSpace(row.ServerKeyPEM) + "\n</key>\n")
	b.WriteString("<tls-crypt>\n" + strings.TrimSpace(row.TLSCryptPEM) + "\n</tls-crypt>\n")
	return b.String(), nil
}

func ResolveShareEndpoint(row model.OpenVPNInbound, fallbackHost string) (string, int) {
	port := row.Port
	if row.ShareAddrStrategy == "custom" && row.SharePort > 0 && row.SharePort <= 65535 {
		port = row.SharePort
	}
	host := ""
	switch strings.ToLower(strings.TrimSpace(row.ShareAddrStrategy)) {
	case "custom":
		host = strings.TrimSpace(row.ShareAddr)
	case "listen":
		if listen := strings.TrimSpace(row.Listen); listen != "" && listen != "0.0.0.0" && listen != "::" {
			host = listen
		}
	}
	if host == "" {
		clean := strings.TrimSpace(fallbackHost)
		if h, _, err := net.SplitHostPort(clean); err == nil {
			clean = h
		}
		if clean != "" && clean != "127.0.0.1" && clean != "localhost" && clean != "::1" {
			host = clean
		}
	}
	if host == "" {
		if strings.TrimSpace(row.ShareAddr) != "" {
			host = strings.TrimSpace(row.ShareAddr)
		} else if listen := strings.TrimSpace(row.Listen); listen != "" && listen != "0.0.0.0" && listen != "::" {
			host = listen
		} else {
			host = "YOUR_SERVER_IP"
		}
	}
	return host, port
}

func BuildClientOVPN(row model.OpenVPNInbound, client model.OpenVPNInboundClient, fallbackHost string) (string, string, int) {
	host, port := ResolveShareEndpoint(row, fallbackHost)
	proto := strings.ToLower(strings.TrimSpace(row.Proto))
	clientProto := "udp"
	if proto == "tcp" {
		clientProto = "tcp-client"
	}
	var b strings.Builder
	b.WriteString("client\n")
	b.WriteString("dev tun\n")
	fmt.Fprintf(&b, "proto %s\n", clientProto)
	fmt.Fprintf(&b, "remote %s %d\n", host, port)
	for _, rawLine := range strings.FieldsFunc(row.BackupEndpoints, func(r rune) bool { return r == '\n' || r == ',' || r == ';' }) {
		entry := strings.TrimSpace(rawLine)
		if entry == "" {
			continue
		}
		bHost := entry
		bPort := port
		if h, pStr, err := net.SplitHostPort(entry); err == nil {
			bHost = strings.TrimSpace(h)
			if pVal, pErr := strconv.Atoi(pStr); pErr == nil && pVal > 0 && pVal <= 65535 {
				bPort = pVal
			}
		}
		if bHost != "" && !(bHost == host && bPort == port) {
			fmt.Fprintf(&b, "remote %s %d\n", bHost, bPort)
		}
	}
	b.WriteString("resolv-retry infinite\n")
	b.WriteString("nobind\n")
	b.WriteString("persist-key\n")
	b.WriteString("persist-tun\n")
	b.WriteString("keepalive 5 25\n")
	b.WriteString("remote-cert-tls server\n")
	b.WriteString("data-ciphers AES-256-GCM:AES-128-GCM:CHACHA20-POLY1305\n")
	b.WriteString("data-ciphers-fallback AES-256-CBC\n")
	b.WriteString("auth SHA256\n")
	b.WriteString("verb 3\n\n")
	b.WriteString("<ca>\n" + strings.TrimSpace(row.CACertPEM) + "\n</ca>\n")
	b.WriteString("<cert>\n" + strings.TrimSpace(client.CertPEM) + "\n</cert>\n")
	b.WriteString("<key>\n" + strings.TrimSpace(client.KeyPEM) + "\n</key>\n")
	b.WriteString("<tls-crypt>\n" + strings.TrimSpace(row.TLSCryptPEM) + "\n</tls-crypt>\n")
	return b.String(), host, port
}

func pickFreeOpenVPNSubnet(db interface{ Pluck(string, any) any }) string {
	return "10.19.1.0/24"
}

func allocateOpenVPNSubnet() string {
	db := database.GetDB()
	if db == nil {
		return "10.19.1.0/24"
	}
	var used []string
	_ = db.Model(&model.OpenVPNInbound{}).Pluck("subnet", &used).Error
	taken := map[string]bool{}
	for _, s := range used {
		taken[strings.TrimSpace(s)] = true
	}
	for i := 1; i <= 250; i++ {
		cand := fmt.Sprintf("10.19.%d.0/24", i)
		if !taken[cand] {
			return cand
		}
	}
	return "10.19.251.0/24"
}

func (s *OpenVPNInboundService) List() ([]OpenVPNInboundView, bool, error) {
	_, lookErr := exec.LookPath("openvpn")
	installed := lookErr == nil
	db := database.GetDB()
	var rows []model.OpenVPNInbound
	if err := db.Order("id asc").Find(&rows).Error; err != nil {
		return nil, installed, err
	}
	views := make([]OpenVPNInboundView, 0, len(rows))
	for _, r := range rows {
		var cnt int64
		_ = db.Model(&model.OpenVPNInboundClient{}).Where("inbound_id = ?", r.Id).Count(&cnt).Error
		views = append(views, openvpnServerToView(r, cnt))
	}
	return views, installed, nil
}

func normalizeOpenVPNInboundRequest(req *OpenVPNInboundRequest) error {
	req.Tag = strings.TrimSpace(req.Tag)
	if !openvpnTagRegex.MatchString(req.Tag) {
		return errors.New("tag must start with a letter/number and contain only a-z, 0-9, _ or -")
	}
	if req.Port <= 0 || req.Port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	req.Proto = strings.ToLower(strings.TrimSpace(req.Proto))
	if req.Proto != "tcp" {
		req.Proto = "udp"
	}
	req.Listen = strings.TrimSpace(req.Listen)
	if req.Listen == "" {
		req.Listen = "0.0.0.0"
	}
	req.ShareAddrStrategy = strings.ToLower(strings.TrimSpace(req.ShareAddrStrategy))
	if req.ShareAddrStrategy != "listen" && req.ShareAddrStrategy != "custom" {
		req.ShareAddrStrategy = "default"
	}
	req.ShareAddr = strings.TrimSpace(req.ShareAddr)
	if req.SharePort < 0 || req.SharePort > 65535 {
		return errors.New("sharePort must be between 0 and 65535")
	}
	req.Subnet = strings.TrimSpace(req.Subnet)
	if req.Subnet != "" {
		if _, _, err := parseSubnetToNetmask(req.Subnet); err != nil {
			return err
		}
	}
	if strings.TrimSpace(req.DNS1) == "" {
		req.DNS1 = "1.1.1.1"
	}
	if strings.TrimSpace(req.DNS2) == "" {
		req.DNS2 = "8.8.8.8"
	}
	req.OutboundTag = strings.TrimSpace(req.OutboundTag)
	if req.OutboundTag == "direct" {
		req.OutboundTag = ""
	}
	return nil
}

func (s *OpenVPNInboundService) Create(req OpenVPNInboundRequest) (*OpenVPNInboundView, error) {
	if err := normalizeOpenVPNInboundRequest(&req); err != nil {
		return nil, err
	}
	if req.Subnet == "" {
		req.Subnet = allocateOpenVPNSubnet()
	}
	caCert, caKey, srvCert, srvKey, tlsCrypt, err := generateOpenVPNServerPKI(req.Tag)
	if err != nil {
		return nil, fmt.Errorf("failed to generate OpenVPN PKI: %w", err)
	}
	row := model.OpenVPNInbound{
		Tag:               req.Tag,
		Remark:            strings.TrimSpace(req.Remark),
		Enabled:           req.Enabled,
		Listen:            req.Listen,
		Port:              req.Port,
		Proto:             req.Proto,
		ShareAddrStrategy: req.ShareAddrStrategy,
		ShareAddr:         req.ShareAddr,
		SharePort:         req.SharePort,
		BackupEndpoints:   strings.TrimSpace(req.BackupEndpoints),
		CFZoneID:          strings.TrimSpace(req.CFZoneID),
		CFRecordName:      strings.TrimSpace(req.CFRecordName),
		CFAPIToken:        strings.TrimSpace(req.CFAPIToken),
		Subnet:            req.Subnet,
		DNS1:              strings.TrimSpace(req.DNS1),
		DNS2:              strings.TrimSpace(req.DNS2),
		OutboundTag:       req.OutboundTag,
		CACertPEM:         caCert,
		CAKeyPEM:          caKey,
		ServerCertPEM:     srvCert,
		ServerKeyPEM:      srvKey,
		TLSCryptPEM:       tlsCrypt,
		Status:            "stopped",
	}
	if err := database.GetDB().Create(&row).Error; err != nil {
		return nil, err
	}
	view := openvpnServerToView(row, 0)
	return &view, nil
}

func (s *OpenVPNInboundService) Update(id int, req OpenVPNInboundRequest) (*OpenVPNInboundView, error) {
	if id <= 0 {
		return nil, errors.New("invalid id")
	}
	if err := normalizeOpenVPNInboundRequest(&req); err != nil {
		return nil, err
	}
	db := database.GetDB()
	var row model.OpenVPNInbound
	if err := db.Where("id = ?", id).First(&row).Error; err != nil {
		return nil, err
	}
	if req.Subnet == "" {
		req.Subnet = row.Subnet
	}
	wasRunning := row.Status == "running"
	if wasRunning {
		_ = s.Stop(id)
	}
	updates := map[string]any{
		"tag":                 req.Tag,
		"remark":              strings.TrimSpace(req.Remark),
		"enabled":             req.Enabled,
		"listen":              req.Listen,
		"port":                req.Port,
		"proto":               req.Proto,
		"share_addr_strategy": req.ShareAddrStrategy,
		"share_addr":          req.ShareAddr,
		"share_port":          req.SharePort,
		"backup_endpoints":    strings.TrimSpace(req.BackupEndpoints),
		"cf_zone_id":          strings.TrimSpace(req.CFZoneID),
		"cf_record_name":      strings.TrimSpace(req.CFRecordName),
		"subnet":              req.Subnet,
		"dns1":                strings.TrimSpace(req.DNS1),
		"dns2":                strings.TrimSpace(req.DNS2),
		"outbound_tag":        req.OutboundTag,
	}
	if strings.TrimSpace(req.CFAPIToken) != "" {
		updates["cf_api_token"] = strings.TrimSpace(req.CFAPIToken)
	}
	if err := db.Model(&model.OpenVPNInbound{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return nil, err
	}
	_ = db.Where("id = ?", id).First(&row).Error
	if wasRunning && row.Enabled {
		if view, err := s.Start(id); err == nil {
			return view, nil
		}
	}
	var cnt int64
	_ = db.Model(&model.OpenVPNInboundClient{}).Where("inbound_id = ?", row.Id).Count(&cnt).Error
	view := openvpnServerToView(row, cnt)
	return &view, nil
}

func (s *OpenVPNInboundService) Delete(id int) error {
	if id <= 0 {
		return errors.New("invalid id")
	}
	_ = s.Stop(id)
	db := database.GetDB()
	_ = db.Where("inbound_id = ?", id).Delete(&model.OpenVPNInboundClient{}).Error
	_ = os.Remove(filepath.Join(openvpnServerConfigDir, fmt.Sprintf("server-%d.conf", id)))
	_ = os.Remove(filepath.Join(openvpnServerConfigDir, fmt.Sprintf("status-%d.log", id)))
	_ = os.RemoveAll(filepath.Join(openvpnServerConfigDir, fmt.Sprintf("ccd-%d", id)))
	return db.Where("id = ?", id).Delete(&model.OpenVPNInbound{}).Error
}

func syncInboundCCD(inboundId int) {
	ccdDir := filepath.Join(openvpnServerConfigDir, fmt.Sprintf("ccd-%d", inboundId))
	if err := os.MkdirAll(ccdDir, 0o700); err != nil {
		return
	}
	db := database.GetDB()
	if db == nil {
		return
	}
	var clients []model.OpenVPNInboundClient
	if err := db.Where("inbound_id = ?", inboundId).Find(&clients).Error; err != nil {
		return
	}
	nowMs := time.Now().UnixMilli()
	for _, c := range clients {
		p := filepath.Join(ccdDir, c.Name)
		expired := c.ExpiryTime > 0 && c.ExpiryTime <= nowMs
		depleted := c.TotalBytes > 0 && (c.UpBytes+c.DownBytes) >= c.TotalBytes
		if !c.Enabled || expired || depleted {
			_ = os.WriteFile(p, []byte("disable\n"), 0o600)
		} else {
			_ = os.Remove(p)
		}
	}
}

func applyInboundNetworking(row model.OpenVPNInbound) error {
	_ = exec.Command("sysctl", "-w", "net.ipv4.ip_forward=1").Run()
	inIface := openvpnServerIface(row.Id)
	pref := strconv.Itoa(openvpnServerRulePref(row.Id))
	_ = exec.Command("ip", "rule", "del", "pref", pref).Run()

	if strings.TrimSpace(row.OutboundTag) != "" && row.OutboundTag != "direct" {
		db := database.GetDB()
		var outRow model.OpenVPNOutbound
		if err := db.Where("tag = ?", row.OutboundTag).First(&outRow).Error; err != nil {
			return fmt.Errorf("linked OpenVPN outbound %q not found", row.OutboundTag)
		}
		if outRow.Status != "running" {
			if _, err := (&OpenVPNOutboundService{}).Start(outRow.Id); err != nil {
				return fmt.Errorf("failed to start linked OpenVPN outbound %q: %w", row.OutboundTag, err)
			}
		}
		outIface := openvpnInterfaceName(outRow.Id)
		tableStr := strconv.Itoa(openvpnRouteTable(outRow.Id))
		if out, err := exec.Command("ip", "rule", "add", "from", row.Subnet, "table", tableStr, "pref", pref).CombinedOutput(); err != nil {
			return fmt.Errorf("ip rule add failed: %v (%s)", err, strings.TrimSpace(string(out)))
		}
		_ = exec.Command("iptables", "-t", "nat", "-C", "POSTROUTING", "-s", row.Subnet, "-o", outIface, "-j", "MASQUERADE").Run()
		if err := exec.Command("iptables", "-t", "nat", "-A", "POSTROUTING", "-s", row.Subnet, "-o", outIface, "-j", "MASQUERADE").Run(); err != nil {
			return fmt.Errorf("iptables NAT failed: %w", err)
		}
		_ = exec.Command("iptables", "-A", "FORWARD", "-i", inIface, "-o", outIface, "-j", "ACCEPT").Run()
		_ = exec.Command("iptables", "-A", "FORWARD", "-i", outIface, "-o", inIface, "-m", "state", "--state", "RELATED,ESTABLISHED", "-j", "ACCEPT").Run()
		_ = exec.Command("iptables", "-t", "mangle", "-A", "FORWARD", "-s", row.Subnet, "-p", "tcp", "--tcp-flags", "SYN,RST", "SYN", "-j", "TCPMSS", "--clamp-mss-to-pmtu").Run()
		return nil
	}

	_ = exec.Command("iptables", "-t", "nat", "-A", "POSTROUTING", "-s", row.Subnet, "!", "-d", row.Subnet, "-j", "MASQUERADE").Run()
	_ = exec.Command("iptables", "-A", "FORWARD", "-i", inIface, "-j", "ACCEPT").Run()
	_ = exec.Command("iptables", "-A", "FORWARD", "-o", inIface, "-m", "state", "--state", "RELATED,ESTABLISHED", "-j", "ACCEPT").Run()
	_ = exec.Command("iptables", "-t", "mangle", "-A", "FORWARD", "-s", row.Subnet, "-p", "tcp", "--tcp-flags", "SYN,RST", "SYN", "-j", "TCPMSS", "--clamp-mss-to-pmtu").Run()
	return nil
}

func removeInboundNetworking(row model.OpenVPNInbound) {
	inIface := openvpnServerIface(row.Id)
	pref := strconv.Itoa(openvpnServerRulePref(row.Id))
	_ = exec.Command("ip", "rule", "del", "pref", pref).Run()
	if strings.TrimSpace(row.Subnet) == "" {
		return
	}
	if strings.TrimSpace(row.OutboundTag) != "" && row.OutboundTag != "direct" {
		db := database.GetDB()
		var outRow model.OpenVPNOutbound
		if err := db.Where("tag = ?", row.OutboundTag).First(&outRow).Error; err == nil {
			outIface := openvpnInterfaceName(outRow.Id)
			_ = exec.Command("iptables", "-t", "nat", "-D", "POSTROUTING", "-s", row.Subnet, "-o", outIface, "-j", "MASQUERADE").Run()
			_ = exec.Command("iptables", "-D", "FORWARD", "-i", inIface, "-o", outIface, "-j", "ACCEPT").Run()
			_ = exec.Command("iptables", "-D", "FORWARD", "-i", outIface, "-o", inIface, "-m", "state", "--state", "RELATED,ESTABLISHED", "-j", "ACCEPT").Run()
		}
	}
	_ = exec.Command("iptables", "-t", "nat", "-D", "POSTROUTING", "-s", row.Subnet, "!", "-d", row.Subnet, "-j", "MASQUERADE").Run()
	_ = exec.Command("iptables", "-D", "FORWARD", "-i", inIface, "-j", "ACCEPT").Run()
	_ = exec.Command("iptables", "-D", "FORWARD", "-o", inIface, "-m", "state", "--state", "RELATED,ESTABLISHED", "-j", "ACCEPT").Run()
	_ = exec.Command("iptables", "-t", "mangle", "-D", "FORWARD", "-s", row.Subnet, "-p", "tcp", "--tcp-flags", "SYN,RST", "SYN", "-j", "TCPMSS", "--clamp-mss-to-pmtu").Run()
}

func (s *OpenVPNInboundService) Start(id int) (*OpenVPNInboundView, error) {
	if _, err := exec.LookPath("openvpn"); err != nil {
		return nil, errors.New("openvpn binary is not installed on this server (install with: apt-get install -y openvpn)")
	}
	db := database.GetDB()
	var row model.OpenVPNInbound
	if err := db.Where("id = ?", id).First(&row).Error; err != nil {
		return nil, err
	}
	_ = s.Stop(id)

	if err := os.MkdirAll(openvpnServerConfigDir, 0o700); err != nil {
		return nil, err
	}
	syncInboundCCD(row.Id)

	cfg, err := BuildOpenVPNServerConfig(row, openvpnServerConfigDir)
	if err != nil {
		_ = db.Model(&model.OpenVPNInbound{}).Where("id = ?", id).Updates(map[string]any{"status": "error", "last_error": err.Error()}).Error
		return nil, err
	}
	cfgPath := filepath.Join(openvpnServerConfigDir, fmt.Sprintf("server-%d.conf", row.Id))
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		return nil, err
	}

	cmd := exec.Command("openvpn", "--config", cfgPath)
	if err := cmd.Start(); err != nil {
		_ = db.Model(&model.OpenVPNInbound{}).Where("id = ?", id).Updates(map[string]any{"status": "error", "last_error": err.Error()}).Error
		return nil, err
	}
	openvpnServerMu.Lock()
	openvpnServerProcs[id] = cmd
	openvpnServerMu.Unlock()

	iface := openvpnServerIface(row.Id)
	if _, err := waitForTunIPv4(iface, 12*time.Second); err != nil {
		_ = s.Stop(id)
		_ = db.Model(&model.OpenVPNInbound{}).Where("id = ?", id).Updates(map[string]any{"status": "error", "last_error": err.Error()}).Error
		return nil, err
	}
	if err := applyInboundNetworking(row); err != nil {
		_ = s.Stop(id)
		_ = db.Model(&model.OpenVPNInbound{}).Where("id = ?", id).Updates(map[string]any{"status": "error", "last_error": err.Error()}).Error
		return nil, err
	}
	_ = db.Model(&model.OpenVPNInbound{}).Where("id = ?", id).Updates(map[string]any{
		"interface_name": iface,
		"status":         "running",
		"last_error":     "",
	}).Error
	_ = db.Where("id = ?", id).First(&row).Error
	var cnt int64
	_ = db.Model(&model.OpenVPNInboundClient{}).Where("inbound_id = ?", row.Id).Count(&cnt).Error
	view := openvpnServerToView(row, cnt)
	return &view, nil
}

func (s *OpenVPNInboundService) Stop(id int) error {
	openvpnServerMu.Lock()
	cmd := openvpnServerProcs[id]
	delete(openvpnServerProcs, id)
	openvpnServerMu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	db := database.GetDB()
	if db == nil {
		return nil
	}
	var row model.OpenVPNInbound
	if err := db.Where("id = ?", id).First(&row).Error; err == nil {
		removeInboundNetworking(row)
		_ = db.Model(&model.OpenVPNInbound{}).Where("id = ?", id).Updates(map[string]any{"status": "stopped"}).Error
	}
	return nil
}

func (s *OpenVPNInboundService) StartAllEnabled() {
	db := database.GetDB()
	if db == nil {
		return
	}
	var rows []model.OpenVPNInbound
	if err := db.Where("enabled = ?", true).Find(&rows).Error; err != nil {
		return
	}
	for _, r := range rows {
		if _, err := s.Start(r.Id); err != nil {
			logger.Warningf("OpenVPN inbound %s failed to auto-start: %v", r.Tag, err)
		}
	}
}

func (s *OpenVPNInboundService) StopAll() {
	openvpnServerMu.Lock()
	ids := make([]int, 0, len(openvpnServerProcs))
	for id := range openvpnServerProcs {
		ids = append(ids, id)
	}
	openvpnServerMu.Unlock()
	for _, id := range ids {
		_ = s.Stop(id)
	}
}

func (s *OpenVPNInboundService) ListClients(inboundId int) ([]model.OpenVPNInboundClient, error) {
	var rows []model.OpenVPNInboundClient
	err := database.GetDB().Where("inbound_id = ?", inboundId).Order("id desc").Find(&rows).Error
	return rows, err
}

func generateSubToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *OpenVPNInboundService) AddClient(inboundId int, req OpenVPNInboundClientRequest) (*model.OpenVPNInboundClient, error) {
	name := strings.TrimSpace(req.Name)
	if !openvpnClientNameRegex.MatchString(name) {
		return nil, errors.New("client name must start with a letter/number and contain only a-z, 0-9, _, . or -")
	}
	db := database.GetDB()
	var inb model.OpenVPNInbound
	if err := db.Where("id = ?", inboundId).First(&inb).Error; err != nil {
		return nil, err
	}
	var existing int64
	_ = db.Model(&model.OpenVPNInboundClient{}).Where("inbound_id = ? AND name = ?", inboundId, name).Count(&existing).Error
	if existing > 0 {
		return nil, fmt.Errorf("client %q already exists on this inbound", name)
	}
	certPEM, keyPEM, err := generateOpenVPNClientCert(inb.CACertPEM, inb.CAKeyPEM, name)
	if err != nil {
		return nil, err
	}
	cli := model.OpenVPNInboundClient{
		InboundId:  inboundId,
		Name:       name,
		SubToken:   generateSubToken(),
		Remark:     strings.TrimSpace(req.Remark),
		Enabled:    req.Enabled,
		ExpiryTime: req.ExpiryTime,
		TotalBytes: req.TotalBytes,
		CertPEM:    certPEM,
		KeyPEM:     keyPEM,
	}
	if err := db.Create(&cli).Error; err != nil {
		return nil, err
	}
	syncInboundCCD(inboundId)
	return &cli, nil
}

func (s *OpenVPNInboundService) UpdateClient(clientId int, req OpenVPNInboundClientRequest) (*model.OpenVPNInboundClient, error) {
	db := database.GetDB()
	var cli model.OpenVPNInboundClient
	if err := db.Where("id = ?", clientId).First(&cli).Error; err != nil {
		return nil, err
	}
	updates := map[string]any{
		"remark":      strings.TrimSpace(req.Remark),
		"enabled":     req.Enabled,
		"expiry_time": req.ExpiryTime,
		"total_bytes": req.TotalBytes,
	}
	if err := db.Model(&model.OpenVPNInboundClient{}).Where("id = ?", clientId).Updates(updates).Error; err != nil {
		return nil, err
	}
	_ = db.Where("id = ?", clientId).First(&cli).Error
	syncInboundCCD(cli.InboundId)
	return &cli, nil
}

func (s *OpenVPNInboundService) DeleteClient(clientId int) error {
	db := database.GetDB()
	var cli model.OpenVPNInboundClient
	if err := db.Where("id = ?", clientId).First(&cli).Error; err != nil {
		return err
	}
	if err := db.Where("id = ?", clientId).Delete(&model.OpenVPNInboundClient{}).Error; err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(openvpnServerConfigDir, fmt.Sprintf("ccd-%d", cli.InboundId), cli.Name))
	return nil
}

func (s *OpenVPNInboundService) GetClientOVPN(clientId int, fallbackHost string) (*OpenVPNClientProfile, error) {
	db := database.GetDB()
	var cli model.OpenVPNInboundClient
	if err := db.Where("id = ?", clientId).First(&cli).Error; err != nil {
		return nil, err
	}
	var inb model.OpenVPNInbound
	if err := db.Where("id = ?", cli.InboundId).First(&inb).Error; err != nil {
		return nil, err
	}
	content, host, port := BuildClientOVPN(inb, cli, fallbackHost)
	return &OpenVPNClientProfile{
		Filename:  fmt.Sprintf("%s-%s.ovpn", inb.Tag, cli.Name),
		Content:   content,
		ShareHost: host,
		SharePort: port,
		Proto:     inb.Proto,
	}, nil
}

func (s *OpenVPNInboundService) GetClientOVPNByToken(token, fallbackHost string) (*OpenVPNClientProfile, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New("invalid token")
	}
	db := database.GetDB()
	var cli model.OpenVPNInboundClient
	if err := db.Where("sub_token = ?", token).First(&cli).Error; err != nil {
		return nil, err
	}
	if !cli.Enabled {
		return nil, errors.New("client disabled")
	}
	if cli.ExpiryTime > 0 && cli.ExpiryTime <= time.Now().UnixMilli() {
		return nil, errors.New("client expired")
	}
	return s.GetClientOVPN(cli.Id, fallbackHost)
}

func (s *OpenVPNInboundService) ListLivePeers() []OpenVPNLivePeer {
	out := make([]OpenVPNLivePeer, 0)
	db := database.GetDB()
	if db == nil {
		return out
	}
	var inbounds []model.OpenVPNInbound
	_ = db.Find(&inbounds).Error
	for _, inb := range inbounds {
		statusPath := filepath.Join(openvpnServerConfigDir, fmt.Sprintf("status-%d.log", inb.Id))
		raw, err := os.ReadFile(statusPath)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(raw), "\n") {
			if !strings.HasPrefix(line, "CLIENT_LIST,") {
				continue
			}
			parts := strings.Split(strings.TrimSpace(line), ",")
			if len(parts) < 8 {
				continue
			}
			rx, _ := strconv.ParseInt(parts[5], 10, 64)
			tx, _ := strconv.ParseInt(parts[6], 10, 64)
			out = append(out, OpenVPNLivePeer{
				InboundId:   inb.Id,
				InboundTag:  inb.Tag,
				ClientName:  parts[1],
				RealAddress: parts[2],
				VirtualIP:   parts[3],
				BytesRx:     rx,
				BytesTx:     tx,
				ConnectedAt: parts[7],
			})
		}
	}
	return out
}

func (s *OpenVPNInboundService) SwitchTunnelCloudflareIP(inboundId int, newIP, zoneID, recordName, apiToken string) error {
	newIP = strings.TrimSpace(newIP)
	if net.ParseIP(newIP) == nil {
		return errors.New("invalid IP address")
	}
	db := database.GetDB()
	var row model.OpenVPNInbound
	if err := db.Where("id = ?", inboundId).First(&row).Error; err != nil {
		return err
	}
	if strings.TrimSpace(zoneID) != "" {
		row.CFZoneID = strings.TrimSpace(zoneID)
	}
	if strings.TrimSpace(recordName) != "" {
		row.CFRecordName = strings.TrimSpace(recordName)
	}
	if strings.TrimSpace(apiToken) != "" {
		row.CFAPIToken = strings.TrimSpace(apiToken)
	}
	if row.CFZoneID == "" || row.CFRecordName == "" || row.CFAPIToken == "" {
		return errors.New("Cloudflare zoneId, recordName and apiToken are required")
	}
	_ = db.Model(&model.OpenVPNInbound{}).Where("id = ?", inboundId).Updates(map[string]any{
		"cf_zone_id":          row.CFZoneID,
		"cf_record_name":      row.CFRecordName,
		"cf_api_token":        row.CFAPIToken,
		"share_addr_strategy": "custom",
		"share_addr":          row.CFRecordName,
	}).Error

	client := &http.Client{Timeout: 10 * time.Second}
	listURL := fmt.Sprintf("https://api.cloudflare.com/client/v4/zones/%s/dns_records?type=A&name=%s", row.CFZoneID, row.CFRecordName)
	req, _ := http.NewRequest(http.MethodGet, listURL, nil)
	req.Header.Set("Authorization", "Bearer "+row.CFAPIToken)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var listRes struct {
		Success bool `json:"success"`
		Result  []struct {
			ID string `json:"id"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&listRes); err != nil || !listRes.Success {
		return errors.New("failed to query Cloudflare DNS record")
	}

	payload, _ := json.Marshal(map[string]any{
		"type":    "A",
		"name":    row.CFRecordName,
		"content": newIP,
		"ttl":     60,
		"proxied": false,
	})
	var writeReq *http.Request
	if len(listRes.Result) > 0 {
		writeURL := fmt.Sprintf("https://api.cloudflare.com/client/v4/zones/%s/dns_records/%s", row.CFZoneID, listRes.Result[0].ID)
		writeReq, _ = http.NewRequest(http.MethodPut, writeURL, bytes.NewReader(payload))
	} else {
		writeURL := fmt.Sprintf("https://api.cloudflare.com/client/v4/zones/%s/dns_records", row.CFZoneID)
		writeReq, _ = http.NewRequest(http.MethodPost, writeURL, bytes.NewReader(payload))
	}
	writeReq.Header.Set("Authorization", "Bearer "+row.CFAPIToken)
	writeReq.Header.Set("Content-Type", "application/json")
	wResp, err := client.Do(writeReq)
	if err != nil {
		return err
	}
	defer wResp.Body.Close()
	var wRes struct {
		Success bool `json:"success"`
	}
	if err := json.NewDecoder(wResp.Body).Decode(&wRes); err != nil || !wRes.Success {
		return errors.New("Cloudflare DNS update failed")
	}
	return nil
}
