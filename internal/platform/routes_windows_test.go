package platform

import (
	"net/netip"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestWindowsRouteAddresses(t *testing.T) {
	var row windows.MibIpForwardRow2
	row.DestinationPrefix.PrefixLength = 12
	*(*windows.RawSockaddrInet4)(unsafe.Pointer(&row.DestinationPrefix.Prefix)) = windows.RawSockaddrInet4{
		Family: windows.AF_INET,
		Addr:   [4]byte{172, 16, 0, 0},
	}
	row.NextHop.Family = windows.AF_INET
	if got := windowsRoutePrefix(row); got != netip.MustParsePrefix("172.16.0.0/12") {
		t.Fatalf("前缀解析错误：%s", got)
	}
	if got := windowsRouteGateway(row); got.IsValid() {
		t.Fatalf("直连路由下一跳应为空：%s", got)
	}
}
