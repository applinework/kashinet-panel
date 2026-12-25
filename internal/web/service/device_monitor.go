package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

type ParsedDeviceMeta struct {
	AppName     string
	DeviceModel string
	DeviceOS    string
	OSVersion   string
	HasHWID     bool
	HWID        string
	RawUA       string
}

type ipMetaCacheEntry struct {
	ISP         string
	CountryCode string
	ExpiresAt   int64
}

var (
	ipMetaCache sync.Map // map[string]ipMetaCacheEntry

	androidBuildModelRe = regexp.MustCompile(`;\s*([^;)]+?)\s+Build/`)
	androidVerRe        = regexp.MustCompile(`Android\s+([0-9]+(?:\.[0-9]+)*)`)
	iosVerRe            = regexp.MustCompile(`(?:CPU (?:iPhone )?OS|iOS)\s+([0-9]+(?:[_\.][0-9]+)*)`)
)

func stripQuotes(s string) string {
	s = strings.TrimSpace(s)
	return strings.Trim(s, `"'`)
}

func prettifyModel(raw string) string {
	m := strings.TrimSpace(raw)
	if m == "" || m == "K" || strings.EqualFold(m, "wv") || strings.EqualFold(m, "mobile") || strings.EqualFold(m, "unknown") {
		return ""
	}
	upper := strings.ToUpper(m)
	if strings.HasPrefix(upper, "SAMSUNG ") || strings.HasPrefix(upper, "XIAOMI ") ||
		strings.HasPrefix(upper, "GOOGLE ") || strings.HasPrefix(upper, "APPLE ") ||
		strings.HasPrefix(upper, "IPHONE") || strings.HasPrefix(upper, "IPAD") {
		return m
	}
	switch {
	case strings.HasPrefix(upper, "SM-"):
		return "Samsung " + m
	case strings.HasPrefix(upper, "M2") || strings.HasPrefix(upper, "22") || strings.HasPrefix(upper, "23") || strings.HasPrefix(upper, "24") || strings.HasPrefix(upper, "REDMI") || strings.HasPrefix(upper, "POCO"):
		return "Xiaomi " + m
	case strings.HasPrefix(upper, "PIXEL"):
		return "Google " + m
	case strings.HasPrefix(upper, "CPH"):
		return "OPPO " + m
	case strings.HasPrefix(upper, "RMX"):
		return "Realme " + m
	default:
		return m
	}
}

func detectAppName(ua string) string {
	lower := strings.ToLower(ua)
	switch {
	case strings.Contains(lower, "happ"):
		return "Happ"
	case strings.Contains(lower, "hiddify"):
		return "Hiddify"
	case strings.Contains(lower, "v2rayng"):
		return "v2rayNG"
	case strings.Contains(lower, "v2raytun"):
		return "v2rayTun"
	case strings.Contains(lower, "streisand"):
		return "Streisand"
	case strings.Contains(lower, "shadowrocket"):
		return "Shadowrocket"
	case strings.Contains(lower, "v2box"):
		return "v2Box"
	case strings.Contains(lower, "nekobox") || strings.Contains(lower, "nekoray"):
		return "NekoBox"
	case strings.Contains(lower, "flclash"):
		return "FlClash"
	case strings.Contains(lower, "clashmeta") || strings.Contains(lower, "mihomo") || strings.Contains(lower, "clash"):
		return "Clash Meta"
	case strings.Contains(lower, "sing-box") || strings.Contains(lower, "sfa") || strings.Contains(lower, "sfi") || strings.Contains(lower, "sfm"):
		return "Sing-box"
	case strings.Contains(lower, "karing"):
		return "Karing"
	case strings.Contains(lower, "openvpn"):
		return "OpenVPN Connect"
	case strings.Contains(lower, "samsungbrowser"):
		return "Samsung Internet"
	case strings.Contains(lower, "edg/"):
		return "Edge"
	case strings.Contains(lower, "firefox"):
		return "Firefox"
	case strings.Contains(lower, "chrome") && !strings.Contains(lower, "edg/"):
		return "Chrome"
	case strings.Contains(lower, "safari") && !strings.Contains(lower, "chrome"):
		return "Safari"
	default:
		if ua == "" {
			return "Unknown"
		}
		if idx := strings.IndexAny(ua, " /"); idx > 0 {
			return ua[:idx]
		}
		if len(ua) > 32 {
			return ua[:32]
		}
		return ua
	}
}

// ParseDeviceHeaders extracts accurate device model, OS, version and app name
// strictly from real headers/UA tokens — never fabricating a fake phone model.
func ParseDeviceHeaders(headers http.Header, overrideModel, overrideOS, overrideOSVer string) ParsedDeviceMeta {
	ua := ""
	hwid := ""
	devModel := ""
	devOS := ""
	osVer := ""
	if headers != nil {
		ua = strings.TrimSpace(headers.Get("User-Agent"))
		hwid = strings.TrimSpace(headers.Get("X-HWID"))
		devModel = stripQuotes(headers.Get("X-Device-Model"))
		devOS = stripQuotes(headers.Get("X-Device-OS"))
		osVer = stripQuotes(headers.Get("X-Ver-OS"))

		if devModel == "" {
			devModel = stripQuotes(headers.Get("Sec-CH-UA-Model"))
		}
		if devOS == "" {
			devOS = stripQuotes(headers.Get("Sec-CH-UA-Platform"))
		}
		if osVer == "" {
			osVer = stripQuotes(headers.Get("Sec-CH-UA-Platform-Version"))
		}
	}

	if v := stripQuotes(overrideModel); v != "" {
		devModel = v
	}
	if v := stripQuotes(overrideOS); v != "" {
		devOS = v
	}
	if v := stripQuotes(overrideOSVer); v != "" {
		osVer = v
	}

	devModel = prettifyModel(devModel)

	if devModel == "" && ua != "" {
		if m := androidBuildModelRe.FindStringSubmatch(ua); len(m) == 2 {
			devModel = prettifyModel(m[1])
		} else if strings.Contains(ua, "iPhone") {
			devModel = "iPhone"
		} else if strings.Contains(ua, "iPad") {
			devModel = "iPad"
		} else if strings.Contains(ua, "Macintosh") {
			devModel = "Mac"
		}
	}

	if devOS == "" && ua != "" {
		switch {
		case strings.Contains(ua, "Android"):
			devOS = "Android"
		case strings.Contains(ua, "iPhone") || strings.Contains(ua, "iPad") || strings.Contains(ua, "iOS"):
			devOS = "iOS"
		case strings.Contains(ua, "Windows"):
			devOS = "Windows"
		case strings.Contains(ua, "Macintosh") || strings.Contains(ua, "macOS"):
			devOS = "macOS"
		case strings.Contains(ua, "Linux"):
			devOS = "Linux"
		}
	}

	if osVer == "" && ua != "" {
		if m := androidVerRe.FindStringSubmatch(ua); len(m) == 2 {
			osVer = m[1]
		} else if m := iosVerRe.FindStringSubmatch(ua); len(m) == 2 {
			osVer = strings.ReplaceAll(m[1], "_", ".")
		}
	}

	return ParsedDeviceMeta{
		AppName:     detectAppName(ua),
		DeviceModel: devModel,
		DeviceOS:    devOS,
		OSVersion:   osVer,
		HasHWID:     len(hwid) >= minHwidLength,
		HWID:        hwid,
		RawUA:       ua,
	}
}

func ipPrefix24(ip string) string {
	parsed := net.ParseIP(strings.TrimSpace(ip))
	if parsed == nil {
		return ip
	}
	v4 := parsed.To4()
	if v4 == nil {
		return ip
	}
	return strings.Join(strings.Split(v4.String(), ".")[:3], ".")
}

func isPublicIP(ip string) bool {
	p := net.ParseIP(strings.TrimSpace(ip))
	if p == nil || p.IsLoopback() || p.IsPrivate() || p.IsLinkLocalUnicast() {
		return false
	}
	return true
}

func lookupIPMetaCached(ip string) (isp, countryCode string) {
	ip = strings.TrimSpace(ip)
	if !isPublicIP(ip) {
		return "", ""
	}
	now := time.Now().Unix()
	if v, ok := ipMetaCache.Load(ip); ok {
		entry := v.(ipMetaCacheEntry)
		if entry.ExpiresAt > now {
			return entry.ISP, entry.CountryCode
		}
	}
	client := &http.Client{Timeout: 2500 * time.Millisecond}
	resp, err := client.Get("http://ip-api.com/json/" + ip + "?fields=status,countryCode,isp")
	if err != nil || resp == nil {
		return "", ""
	}
	defer resp.Body.Close()
	var data struct {
		Status      string `json:"status"`
		CountryCode string `json:"countryCode"`
		ISP         string `json:"isp"`
	}
	if json.NewDecoder(resp.Body).Decode(&data) == nil && data.Status == "success" {
		ipMetaCache.Store(ip, ipMetaCacheEntry{
			ISP:         data.ISP,
			CountryCode: data.CountryCode,
			ExpiresAt:   now + 24*3600,
		})
		return data.ISP, data.CountryCode
	}
	return "", ""
}

type DeviceMonitorService struct{}

func (s *DeviceMonitorService) RecordSubEvent(subID, eventType, clientIP string, headers http.Header, overrideModel, overrideOS, overrideOSVer string) {
	subID = strings.TrimSpace(subID)
	if subID == "" {
		return
	}
	db := database.GetDB()
	if db == nil {
		return
	}
	var count int64
	if err := db.Model(&model.ClientRecord{}).Where("sub_id = ?", subID).Count(&count).Error; err != nil || count == 0 {
		return
	}

	meta := ParseDeviceHeaders(headers, overrideModel, overrideOS, overrideOSVer)
	clientIP = strings.TrimSpace(clientIP)
	fpSource := ""
	if meta.HasHWID {
		fpSource = "hwid:" + meta.HWID
	} else {
		fpSource = "ua:" + strings.ToLower(meta.AppName+"|"+meta.DeviceOS+"|"+meta.DeviceModel+"|"+ipPrefix24(clientIP))
	}
	sum := sha256.Sum256([]byte(fpSource))
	fp := hex.EncodeToString(sum[:])[:20]
	now := time.Now().UnixMilli()

	var row model.SubDeviceTelemetry
	err := db.Where("sub_id = ? AND fingerprint = ?", subID, fp).First(&row).Error
	if err != nil {
		row = model.SubDeviceTelemetry{
			SubID:        subID,
			Fingerprint:  fp,
			EventType:    eventType,
			AppName:      meta.AppName,
			DeviceModel:  meta.DeviceModel,
			DeviceOS:     meta.DeviceOS,
			OSVersion:    meta.OSVersion,
			HasHWID:      meta.HasHWID,
			RawUserAgent: meta.RawUA,
			LastIP:       clientIP,
			CopiedConfig: eventType == "config_copy",
			FetchCount:   1,
			FirstSeen:    now,
			LastSeen:     now,
		}
		if err := db.Create(&row).Error; err != nil {
			return
		}
	} else {
		updates := map[string]any{
			"last_seen":   now,
			"fetch_count": row.FetchCount + 1,
		}
		if eventType != "" {
			updates["event_type"] = eventType
		}
		if eventType == "config_copy" {
			updates["copied_config"] = true
		}
		if clientIP != "" {
			updates["last_ip"] = clientIP
		}
		if meta.DeviceModel != "" {
			updates["device_model"] = meta.DeviceModel
		}
		if meta.DeviceOS != "" {
			updates["device_os"] = meta.DeviceOS
		}
		if meta.OSVersion != "" {
			updates["os_version"] = meta.OSVersion
		}
		if meta.AppName != "" && meta.AppName != "Unknown" {
			updates["app_name"] = meta.AppName
		}
		if meta.RawUA != "" {
			updates["raw_user_agent"] = meta.RawUA
		}
		_ = db.Model(&model.SubDeviceTelemetry{}).Where("id = ?", row.Id).Updates(updates).Error
	}

	if clientIP != "" && row.ISP == "" && isPublicIP(clientIP) {
		rowID := row.Id
		ipCopy := clientIP
		go func() {
			isp, cc := lookupIPMetaCached(ipCopy)
			if isp != "" || cc != "" {
				_ = database.GetDB().Model(&model.SubDeviceTelemetry{}).Where("id = ?", rowID).Updates(map[string]any{
					"isp":          isp,
					"country_code": cc,
				}).Error
			}
		}()
	}
}

type LiveConnectionView struct {
	IP          string `json:"ip"`
	Source      string `json:"source"` // sub_verified | copied_direct
	DeviceModel string `json:"deviceModel"`
	DeviceOS    string `json:"deviceOs"`
	AppName     string `json:"appName"`
	ISP         string `json:"isp"`
	CountryCode string `json:"countryCode"`
}

type DeviceMonitorUserRow struct {
	SubID           string                     `json:"subId"`
	Emails          []string                   `json:"emails"`
	SubDevices      []model.SubDeviceTelemetry `json:"subDevices"`
	LiveConnections []LiveConnectionView       `json:"liveConnections"`
	LiveCount       int                        `json:"liveCount"`
	SubDeviceCount  int                        `json:"subDeviceCount"`
	CopiedCount     int                        `json:"copiedCount"`
}

type DeviceMonitorSnapshot struct {
	TotalSubDevices              int                    `json:"totalSubDevices"`
	TotalLiveIPs                 int                    `json:"totalLiveIps"`
	TotalCopiedDirectConnections int                    `json:"totalCopiedDirectConnections"`
	MultiDeviceUsers             int                    `json:"multiDeviceUsers"`
	Users                        []DeviceMonitorUserRow `json:"users"`
	OpenVPNLivePeers             []OpenVPNLivePeer      `json:"openvpnLivePeers"`
}

func (s *DeviceMonitorService) GetSnapshot(query string) (*DeviceMonitorSnapshot, error) {
	db := database.GetDB()
	var records []model.ClientRecord
	_ = db.Select("email, sub_id").Find(&records).Error

	subToEmails := make(map[string][]string)
	emailToSub := make(map[string]string)
	for _, r := range records {
		if r.SubID == "" {
			continue
		}
		emailToSub[r.Email] = r.SubID
		subToEmails[r.SubID] = append(subToEmails[r.SubID], r.Email)
	}

	var telemetries []model.SubDeviceTelemetry
	_ = db.Order("last_seen desc").Find(&telemetries).Error
	subToDevices := make(map[string][]model.SubDeviceTelemetry)
	for _, t := range telemetries {
		subToDevices[t.SubID] = append(subToDevices[t.SubID], t)
	}

	cutoff := time.Now().Unix() - 30*60
	var ipRows []model.InboundClientIps
	_ = db.Find(&ipRows).Error
	subToLiveIPs := make(map[string]map[string]bool)
	for _, row := range ipRows {
		subID := emailToSub[row.ClientEmail]
		if subID == "" {
			continue
		}
		ips := parseFreshIPs(row.Ips, cutoff)
		if len(ips) == 0 {
			continue
		}
		if subToLiveIPs[subID] == nil {
			subToLiveIPs[subID] = make(map[string]bool)
		}
		for _, ip := range ips {
			subToLiveIPs[subID][ip] = true
		}
	}

	allSubs := make(map[string]bool)
	for subID := range subToDevices {
		allSubs[subID] = true
	}
	for subID := range subToLiveIPs {
		allSubs[subID] = true
	}

	q := strings.ToLower(strings.TrimSpace(query))
	snap := &DeviceMonitorSnapshot{
		Users:            make([]DeviceMonitorUserRow, 0),
		OpenVPNLivePeers: (&OpenVPNInboundService{}).ListLivePeers(),
	}

	for subID := range allSubs {
		emails := subToEmails[subID]
		if q != "" {
			matched := strings.Contains(strings.ToLower(subID), q)
			if !matched {
				for _, e := range emails {
					if strings.Contains(strings.ToLower(e), q) {
						matched = true
						break
					}
				}
			}
			if !matched {
				continue
			}
		}

		devices := subToDevices[subID]
		liveSet := subToLiveIPs[subID]
		liveConns := make([]LiveConnectionView, 0, len(liveSet))
		copiedCount := 0

		for ip := range liveSet {
			var matchedDev *model.SubDeviceTelemetry
			for i := range devices {
				if devices[i].LastIP == ip {
					matchedDev = &devices[i]
					break
				}
			}
			if matchedDev == nil {
				prefix := ipPrefix24(ip)
				for i := range devices {
					if devices[i].LastIP != "" && ipPrefix24(devices[i].LastIP) == prefix {
						matchedDev = &devices[i]
						break
					}
				}
			}
			conn := LiveConnectionView{IP: ip}
			if matchedDev != nil {
				conn.Source = "sub_verified"
				conn.DeviceModel = matchedDev.DeviceModel
				conn.DeviceOS = matchedDev.DeviceOS
				conn.AppName = matchedDev.AppName
				conn.ISP = matchedDev.ISP
				conn.CountryCode = matchedDev.CountryCode
			} else {
				conn.Source = "copied_direct"
				copiedCount++
				if v, ok := ipMetaCache.Load(ip); ok {
					e := v.(ipMetaCacheEntry)
					conn.ISP = e.ISP
					conn.CountryCode = e.CountryCode
				}
			}
			liveConns = append(liveConns, conn)
		}

		sort.Slice(liveConns, func(i, j int) bool {
			if liveConns[i].Source != liveConns[j].Source {
				return liveConns[i].Source == "copied_direct"
			}
			return liveConns[i].IP < liveConns[j].IP
		})

		row := DeviceMonitorUserRow{
			SubID:           subID,
			Emails:          emails,
			SubDevices:      devices,
			LiveConnections: liveConns,
			LiveCount:       len(liveConns),
			SubDeviceCount:  len(devices),
			CopiedCount:     copiedCount,
		}
		snap.TotalSubDevices += len(devices)
		snap.TotalLiveIPs += len(liveConns)
		snap.TotalCopiedDirectConnections += copiedCount
		if len(devices) > 1 || len(liveConns) > 1 {
			snap.MultiDeviceUsers++
		}
		snap.Users = append(snap.Users, row)
	}

	sort.Slice(snap.Users, func(i, j int) bool {
		if snap.Users[i].CopiedCount != snap.Users[j].CopiedCount {
			return snap.Users[i].CopiedCount > snap.Users[j].CopiedCount
		}
		return snap.Users[i].LiveCount > snap.Users[j].LiveCount
	})
	return snap, nil
}

func (s *DeviceMonitorService) DeleteTelemetry(id int) error {
	return database.GetDB().Where("id = ?", id).Delete(&model.SubDeviceTelemetry{}).Error
}
