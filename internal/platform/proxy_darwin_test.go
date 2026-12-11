//go:build darwin

package platform

import (
	"reflect"
	"testing"
)

func TestParseKeyValue(t *testing.T) {
	out := "Enabled: Yes\r\nServer: 10.0.0.1\r\nPort: 8080\r\nAuthenticated Proxy Enabled: 0\r\n"
	kv := parseKeyValue(out)
	want := map[string]string{
		"Enabled":                     "Yes",
		"Server":                      "10.0.0.1",
		"Port":                        "8080",
		"Authenticated Proxy Enabled": "0",
	}
	if !reflect.DeepEqual(kv, want) {
		t.Errorf("parseKeyValue = %v；期望 %v", kv, want)
	}
}

func TestParseKeyValuePACDisabled(t *testing.T) {
	kv := parseKeyValue("Enabled: No\nURL:\n")
	if kv["Enabled"] != "No" || kv["URL"] != "" {
		t.Errorf("禁用的 PAC 解析错误：%v", kv)
	}
}

func TestParseNetworkServices(t *testing.T) {
	out := "An asterisk (*) denotes that a network service is disabled.\nUSB LAN\n* Wi-Fi\nBluetooth PAN\n"
	got := parseNetworkServices(out)
	want := []string{"USB LAN", "Bluetooth PAN"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseNetworkServices = %v；期望 %v", got, want)
	}
}
