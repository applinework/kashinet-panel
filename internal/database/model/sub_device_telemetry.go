package model

// SubDeviceTelemetry records every device that imported a subscription link,
// opened the HTML subscription page, or copied a config from it — even when
// HWID limiting is disabled on the client.
type SubDeviceTelemetry struct {
	Id           int    `json:"id" gorm:"primaryKey;autoIncrement"`
	SubID        string `json:"subId" gorm:"column:sub_id;index;not null"`
	Fingerprint  string `json:"fingerprint" gorm:"column:fingerprint;size:64;index;not null"`
	EventType    string `json:"eventType" gorm:"column:event_type"` // sub_fetch | sub_page_open | config_copy
	AppName      string `json:"appName" gorm:"column:app_name"`
	DeviceModel  string `json:"deviceModel" gorm:"column:device_model"`
	DeviceOS     string `json:"deviceOs" gorm:"column:device_os"`
	OSVersion    string `json:"osVersion" gorm:"column:os_version"`
	HasHWID      bool   `json:"hasHwid" gorm:"column:has_hwid"`
	RawUserAgent string `json:"rawUserAgent" gorm:"column:raw_user_agent"`
	LastIP       string `json:"lastIp" gorm:"column:last_ip;index"`
	ISP          string `json:"isp" gorm:"column:isp"`
	CountryCode  string `json:"countryCode" gorm:"column:country_code"`
	CopiedConfig bool   `json:"copiedConfig" gorm:"column:copied_config;default:false"`
	FetchCount   int    `json:"fetchCount" gorm:"column:fetch_count;default:1"`
	FirstSeen    int64  `json:"firstSeen" gorm:"column:first_seen"`
	LastSeen     int64  `json:"lastSeen" gorm:"column:last_seen;index"`
}

func (SubDeviceTelemetry) TableName() string { return "sub_device_telemetries" }
