package service

import (
	"crypto/x509"
	"encoding/pem"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestKashiNetOpenVPNInboundPKIAndServerConfig(t *testing.T) {
	caCert, caKey, srvCert, srvKey, tlsCrypt, err := generateOpenVPNServerPKI("ir-test")
	if err != nil {
		t.Fatalf("generateOpenVPNServerPKI: %v", err)
	}
	if !strings.Contains(tlsCrypt, "BEGIN OpenVPN Static key V1") {
		t.Fatalf("invalid tls-crypt key")
	}
	srvBlock, _ := pem.Decode([]byte(srvCert))
	parsedSrv, err := x509.ParseCertificate(srvBlock.Bytes)
	if err != nil {
		t.Fatalf("parse server cert: %v", err)
	}
	if len(parsedSrv.ExtKeyUsage) == 0 || parsedSrv.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth {
		t.Fatalf("expected ExtKeyUsageServerAuth on server cert")
	}

	cliCert, _, err := generateOpenVPNClientCert(caCert, caKey, "user1")
	if err != nil {
		t.Fatalf("generateOpenVPNClientCert: %v", err)
	}
	cliBlock, _ := pem.Decode([]byte(cliCert))
	parsedCli, err := x509.ParseCertificate(cliBlock.Bytes)
	if err != nil {
		t.Fatalf("parse client cert: %v", err)
	}
	if parsedCli.Subject.CommonName != "user1" {
		t.Fatalf("expected CN=user1, got %s", parsedCli.Subject.CommonName)
	}

	row := model.OpenVPNInbound{
		Id:            1,
		Tag:           "ir-test",
		Listen:        "0.0.0.0",
		Port:          1194,
		Proto:         "udp",
		Subnet:        "10.19.1.0/24",
		CACertPEM:     caCert,
		ServerCertPEM: srvCert,
		ServerKeyPEM:  srvKey,
		TLSCryptPEM:   tlsCrypt,
	}
	udpCfg, err := BuildOpenVPNServerConfig(row, "/tmp/ovpn-test")
	if err != nil {
		t.Fatalf("udp config: %v", err)
	}
	if !strings.Contains(udpCfg, "proto udp") || !strings.Contains(udpCfg, "explicit-exit-notify 1") {
		t.Fatalf("expected udp + explicit-exit-notify in udp config")
	}

	row.Proto = "tcp"
	tcpCfg, err := BuildOpenVPNServerConfig(row, "/tmp/ovpn-test")
	if err != nil {
		t.Fatalf("tcp config: %v", err)
	}
	if !strings.Contains(tcpCfg, "proto tcp-server") || strings.Contains(tcpCfg, "explicit-exit-notify") {
		t.Fatalf("expected tcp-server without explicit-exit-notify in tcp config")
	}
}

func TestKashiNetOpenVPNInboundShareAddressAndClientOVPN(t *testing.T) {
	setupBulkDB(t)
	svc := &OpenVPNInboundService{}
	inb, err := svc.Create(OpenVPNInboundRequest{
		Tag:               "ovpn-tunnel",
		Remark:            "Iran to Foreign",
		Enabled:           true,
		Listen:            "0.0.0.0",
		Port:              1194,
		Proto:             "tcp",
		ShareAddrStrategy: "custom",
		ShareAddr:         "185.10.20.30",
		SharePort:         8443,
		OutboundTag:       "surfshark-tr",
	})
	if err != nil {
		t.Fatalf("create inbound: %v", err)
	}
	if inb.OutboundTag != "surfshark-tr" || inb.ShareAddr != "185.10.20.30" || inb.SharePort != 8443 {
		t.Fatalf("unexpected inbound fields: %+v", inb)
	}
	cli, err := svc.AddClient(inb.Id, OpenVPNInboundClientRequest{
		Name:    "ali",
		Remark:  "phone",
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("add client: %v", err)
	}
	profile, err := svc.GetClientOVPN(cli.Id, "foreign.example.com:2053")
	if err != nil {
		t.Fatalf("get ovpn: %v", err)
	}
	if !strings.Contains(profile.Content, "remote 185.10.20.30 8443") {
		t.Fatalf("expected custom Iran tunnel endpoint in profile, got:\n%s", profile.Content)
	}
	if !strings.Contains(profile.Content, "proto tcp-client") {
		t.Fatalf("expected proto tcp-client in profile")
	}
}
