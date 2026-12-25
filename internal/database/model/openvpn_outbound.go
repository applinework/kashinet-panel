package model

// OpenVPNOutbound stores an operator-managed OpenVPN client profile used as an
// isolated Xray outbound via a dedicated Linux tun interface and policy routing.
type OpenVPNOutbound struct {
	Id            int    `json:"id" gorm:"primaryKey;autoIncrement"`
	Tag           string `json:"tag" gorm:"uniqueIndex;not null"`
	Remark        string `json:"remark"`
	Enabled       bool   `json:"enabled" gorm:"default:true"`
	ConfigOVPN    string `json:"configOvpn" gorm:"column:config_ovpn;type:text"`
	Username      string `json:"username"`
	Password      string `json:"-"`
	InterfaceName string `json:"interfaceName" gorm:"column:interface_name"`
	TunIP         string `json:"tunIp" gorm:"column:tun_ip"`
	Status        string `json:"status" gorm:"default:stopped"` // stopped, starting, running, error
	LastError     string `json:"lastError" gorm:"column:last_error;type:text"`
	CreatedAt     int64  `json:"createdAt" gorm:"autoCreateTime:milli"`
	UpdatedAt     int64  `json:"updatedAt" gorm:"autoUpdateTime:milli"`
}

func (OpenVPNOutbound) TableName() string { return "openvpn_outbounds" }
