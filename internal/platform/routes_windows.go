package platform

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	iphlpapi                 = windows.NewLazySystemDLL("iphlpapi.dll")
	initializeIPForwardEntry = iphlpapi.NewProc("InitializeIpForwardEntry")
	createIPForwardEntry     = iphlpapi.NewProc("CreateIpForwardEntry2")
	deleteIPForwardEntry     = iphlpapi.NewProc("DeleteIpForwardEntry2")
)

type ipHelperRoutes struct{}

func newRoutesBackend() (routesBackend, error) { return ipHelperRoutes{}, nil }

func RoutesSupported() bool { return true }

func (ipHelperRoutes) Lookup(ctx context.Context, prefix netip.Prefix) ([]Route, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var table *windows.MibIpForwardTable2
	if err := windows.GetIpForwardTable2(windows.AF_INET, &table); err != nil {
		return nil, err
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))

	var found []Route
	for _, row := range table.Rows() {
		dst := windowsRoutePrefix(row)
		if dst != prefix {
			continue
		}
		iface, err := net.InterfaceByIndex(int(row.InterfaceIndex))
		if err != nil {
			return nil, err
		}
		found = append(found, Route{Prefix: dst, Interface: iface.Name, Gateway: windowsRouteGateway(row)})
	}
	return found, nil
}

func (ipHelperRoutes) Install(ctx context.Context, entry Route) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	iface, err := net.InterfaceByName(entry.Interface)
	if err != nil {
		return err
	}
	var row windows.MibIpForwardRow2
	initializeIPForwardEntry.Call(uintptr(unsafe.Pointer(&row)))
	row.InterfaceIndex = uint32(iface.Index)
	row.DestinationPrefix.PrefixLength = uint8(entry.Prefix.Bits())
	*(*windows.RawSockaddrInet4)(unsafe.Pointer(&row.DestinationPrefix.Prefix)) = windows.RawSockaddrInet4{
		Family: windows.AF_INET,
		Addr:   entry.Prefix.Addr().As4(),
	}
	row.NextHop.Family = windows.AF_INET
	row.Metric = 1
	row.Protocol = windows.MIB_IPPROTO_NETMGMT
	code, _, _ := createIPForwardEntry.Call(uintptr(unsafe.Pointer(&row)))
	return windowsRouteError(code)
}

func (ipHelperRoutes) Remove(ctx context.Context, entry Route) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	iface, err := net.InterfaceByName(entry.Interface)
	if err != nil {
		return err
	}
	var table *windows.MibIpForwardTable2
	if err := windows.GetIpForwardTable2(windows.AF_INET, &table); err != nil {
		return err
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))
	for _, row := range table.Rows() {
		if row.InterfaceIndex != uint32(iface.Index) || windowsRoutePrefix(row) != entry.Prefix || windowsRouteGateway(row) != entry.Gateway {
			continue
		}
		if row.Protocol != windows.MIB_IPPROTO_NETMGMT || row.Metric != 1 {
			continue
		}
		code, _, _ := deleteIPForwardEntry.Call(uintptr(unsafe.Pointer(&row)))
		if code == uintptr(windows.ERROR_NOT_FOUND) {
			return nil
		}
		return windowsRouteError(code)
	}
	return nil
}

func windowsRoutePrefix(row windows.MibIpForwardRow2) netip.Prefix {
	addr := windowsRouteIP(&row.DestinationPrefix.Prefix)
	return netip.PrefixFrom(addr, int(row.DestinationPrefix.PrefixLength)).Masked()
}

func windowsRouteGateway(row windows.MibIpForwardRow2) netip.Addr {
	addr := windowsRouteIP(&row.NextHop)
	if addr.IsUnspecified() {
		return netip.Addr{}
	}
	return addr
}

func windowsRouteIP(raw *windows.RawSockaddrInet) netip.Addr {
	if raw.Family != windows.AF_INET {
		return netip.Addr{}
	}
	return netip.AddrFrom4((*windows.RawSockaddrInet4)(unsafe.Pointer(raw)).Addr)
}

func windowsRouteError(code uintptr) error {
	if code == 0 {
		return nil
	}
	err := windows.Errno(code)
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return fmt.Errorf("请以管理员权限运行 Mingin：%w", err)
	}
	return err
}
