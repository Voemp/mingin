package platform

import (
	"net/netip"
	"testing"

	"golang.org/x/net/route"
	"golang.org/x/sys/unix"
)

func TestDarwinRoutePrefix(t *testing.T) {
	row := &route.RouteMessage{Addrs: make([]route.Addr, unix.RTAX_MAX)}
	row.Addrs[unix.RTAX_DST] = &route.Inet4Addr{IP: [4]byte{172, 16, 0, 0}}
	row.Addrs[unix.RTAX_NETMASK] = &route.Inet4Addr{IP: [4]byte{255, 240, 0, 0}}
	if got := darwinRoutePrefix(row); got != netip.MustParsePrefix("172.16.0.0/12") {
		t.Fatalf("网段解析错误：%s", got)
	}
	row.Flags = unix.RTF_HOST
	row.Addrs[unix.RTAX_NETMASK] = nil
	if got := darwinRoutePrefix(row); got != netip.MustParsePrefix("172.16.0.0/32") {
		t.Fatalf("主机路由解析错误：%s", got)
	}
}
