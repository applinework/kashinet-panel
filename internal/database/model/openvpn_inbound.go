package model

// OpenVPNInbound stores an operator-managed OpenVPN server listener with
// auto-generated PKI/tls-crypt keys, optional custom share address/port (for
// Iran-to-Foreign tunneling), TCP/UDP mode, and optional chaining to an
// OpenVPNOutbound interface.
type OpenVPNInbound struct {
	Id                int    `json:"id" gorm:"primaryKey;autoIncrement"`
	Tag               string `json:"tag" gorm:"uniqueIndex;not null"`
	Remark            string `json:"remark"`
	Enabled           bool   `json:"enabled" gorm:"default:true"`
	Listen            string `json:"listen" gorm:"default:'0.0.0.0'"`
	Port              int    `json:"port" gorm:"not null"`
	Proto             string `json:"proto" gorm:"default:'udp'"` // udp | tcp
	ShareAddrStrategy string `json:"shareAddrStrategy" gorm:"column:share_addr_strategy;default:'default'"`
	ShareAddr         string `json:"shareAddr" gorm:"column:share_addr"`
	SharePort         int    `json:"sharePort" gorm:"column:share_port;default:0"`
	BackupEndpoints   string `json:"backupEndpoints" gorm:"column:backup_endpoints;type:text"`
	CFZoneID          string `json:"cfZoneId" gorm:"column:cf_zone_id"`
	CFRecordName      string `json:"cfRecordName" gorm:"column:cf_record_name"`
	CFAPIToken        string `json:"-" gorm:"column:cf_api_token"`
	Subnet            string `json:"subnet" gorm:"default:'10.19.1.0/24'"`
	DNS1              string `json:"dns1" gorm:"default:'1.1.1.1'"`
	DNS2              string `json:"dns2" gorm:"default:'8.8.8.8'"`
	OutboundTag       string `json:"outboundTag" gorm:"column:outbound_tag"` // "" or "direct" = direct NAT; otherwise OpenVPNOutbound.Tag
	CACertPEM         string `json:"-" gorm:"column:ca_cert_pem;type:text"`
	CAKeyPEM          string `json:"-" gorm:"column:ca_key_pem;type:text"`
	ServerCertPEM     string `json:"-" gorm:"column:server_cert_pem;type:text"`
	ServerKeyPEM      string `json:"-" gorm:"column:server_key_pem;type:text"`
	TLSCryptPEM       string `json:"-" gorm:"column:tls_crypt_pem;type:text"`
	InterfaceName     string `json:"interfaceName" gorm:"column:interface_name"`
	Status            string `json:"status" gorm:"default:'stopped'"` // stopped | running | error
	LastError         string `json:"lastError" gorm:"column:last_error;type:text"`
	CreatedAt         int64  `json:"createdAt" gorm:"autoCreateTime:milli"`
	UpdatedAt         int64  `json:"updatedAt" gorm:"autoUpdateTime:milli"`
}

func (OpenVPNInbound) TableName() string { return "openvpn_inbounds" }

// OpenVPNInboundClient stores an individual client certificate belonging to an
// OpenVPNInbound. Clients can be enabled/disabled or expired live via CCD.
type OpenVPNInboundClient struct {
	Id         int    `json:"id" gorm:"primaryKey;autoIncrement"`
	InboundId  int    `json:"inboundId" gorm:"column:inbound_id;index;not null"`
	Name       string `json:"name" gorm:"not null"`
	SubToken   string `json:"subToken" gorm:"column:sub_token;index"`
	Remark     string `json:"remark"`
	Enabled    bool   `json:"enabled" gorm:"default:true"`
	ExpiryTime int64  `json:"expiryTime" gorm:"column:expiry_time;default:0"` // unix milli, 0 = unlimited
	TotalBytes int64  `json:"totalBytes" gorm:"column:total_bytes;default:0"` // 0 = unlimited
	UpBytes    int64  `json:"upBytes" gorm:"column:up_bytes;default:0"`
	DownBytes  int64  `json:"downBytes" gorm:"column:down_bytes;default:0"`
	CertPEM    string `json:"-" gorm:"column:cert_pem;type:text"`
	KeyPEM     string `json:"-" gorm:"column:key_pem;type:text"`
	CreatedAt  int64  `json:"createdAt" gorm:"autoCreateTime:milli"`
	UpdatedAt  int64  `json:"updatedAt" gorm:"autoUpdateTime:milli"`
}

func (OpenVPNInboundClient) TableName() string { return "openvpn_inbound_clients" }
