package app_test

import (
	"context"
	"errors"
	"io"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"mingin/internal/app"
	"mingin/internal/atrust"
	"mingin/internal/routing"
	"mingin/internal/store"
	"mingin/internal/tun"
)

var (
	_ app.Mode = (*app.TunMode)(nil)
	_ app.Mode = (*app.ProxyMode)(nil)
)

type fakeTunnel struct {
	name     string
	closeErr error
	closed   bool
}

func (f *fakeTunnel) InterfaceName() string { return f.name }
func (f *fakeTunnel) Close() error          { f.closed = true; return f.closeErr }

type fakePeer struct{ active bool }

func (f *fakePeer) Active() bool                    { return f.active }
func (f *fakePeer) Set(context.Context, bool) error { return nil }
func (f *fakePeer) Close(context.Context) error     { return nil }

func TestTunModeUsesServiceRoutesAndDialer(t *testing.T) {
	db := netip.MustParseAddr("192.0.2.5")
	off := netip.MustParseAddr("192.0.2.8")
	udp := netip.MustParseAddr("192.0.2.16")
	service, err := app.Open(filepath.Join(t.TempDir(), "config.json"), nil, func(_ context.Context, settings atrust.Settings, _ func(context.Context, atrust.Challenge) (atrust.Answer, error)) (app.Session, error) {
		return gateway{label: "A", resources: []routing.Resource{
			{AppID: "db", First: db, Last: db, FirstPort: 5432, LastPort: 5432, Protocol: "tcp"},
			{AppID: "off", First: off, Last: off, FirstPort: 443, LastPort: 443, Protocol: "tcp"},
			{AppID: "udp", First: udp, Last: udp, FirstPort: 53, LastPort: 53, Protocol: "udp"},
		}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	if err := service.SaveProfile(store.Profile{ID: "A", Name: "A", Username: "A", Gateway: "vpn.example.org"}); err != nil {
		t.Fatal(err)
	}
	if err := service.Connect("A", ""); err != nil {
		t.Fatal(err)
	}
	waitForOnline(t, service)
	if err := service.SetEnabled("A", "off", false); err != nil {
		t.Fatal(err)
	}
	var gotRoutes []netip.Prefix
	var gotDial tun.Dial
	device := &fakeTunnel{name: "Mingin"}
	mode := app.NewTunMode(service.IPv4Routes, service.DialContext, func(_ context.Context, routes []netip.Prefix, dial tun.Dial) (app.TunDevice, error) {
		gotRoutes, gotDial = slices.Clone(routes), dial
		return device, nil
	})
	t.Cleanup(func() { _ = mode.Close(context.Background()) })
	ctx := context.Background()
	if err := mode.Set(ctx, true); err != nil {
		t.Fatal(err)
	}
	if !mode.Active() || mode.InterfaceName() != "Mingin" {
		t.Fatalf("TUN 未处于活动状态，接口 %q", mode.InterfaceName())
	}
	want := []netip.Prefix{netip.MustParsePrefix("192.0.2.5/32")}
	if !slices.Equal(gotRoutes, want) {
		t.Fatalf("路由 %v，预期 %v", gotRoutes, want)
	}
	conn, err := gotDial(ctx, "tcp", "192.0.2.5:5432")
	if err != nil {
		t.Fatalf("经服务拨号失败：%v", err)
	}
	t.Cleanup(func() { conn.Close() })
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	var reply [1]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil || reply[0] != 'A' {
		t.Fatalf("TUN 拨号未经过接入点 A：%q，错误 %v", reply[:], err)
	}
	if _, err := gotDial(ctx, "tcp", "192.0.2.8:443"); !errors.Is(err, routing.ErrDisabled) {
		t.Fatalf("停用应用的拨号错误 %v，预期已停用", err)
	}
	if err := mode.Set(ctx, false); err != nil {
		t.Fatal(err)
	}
	if mode.Active() || mode.InterfaceName() != "" || !device.closed {
		t.Fatal("关闭后 TUN 数据面仍在运行")
	}
}

func TestTunModeNeedsEnabledRoutes(t *testing.T) {
	service, err := app.Open(filepath.Join(t.TempDir(), "config.json"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	started := false
	mode := app.NewTunMode(service.IPv4Routes, service.DialContext, func(context.Context, []netip.Prefix, tun.Dial) (app.TunDevice, error) {
		started = true
		return &fakeTunnel{}, nil
	})
	err = mode.Set(context.Background(), true)
	if err == nil || !strings.Contains(err.Error(), "接入点") {
		t.Fatalf("没有路由时应说明原因，实际 %v", err)
	}
	if started || mode.Active() {
		t.Fatal("没有路由时不应启动数据面")
	}
}

func TestTunModeIsExclusiveWithSystemProxy(t *testing.T) {
	routes := func() []netip.Prefix { return []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")} }
	peer := &fakePeer{active: true}
	device := &fakeTunnel{name: "Mingin"}
	started := 0
	mode := app.NewTunMode(routes, nil, func(context.Context, []netip.Prefix, tun.Dial) (app.TunDevice, error) {
		started++
		return device, nil
	})
	mode.WithPeer(peer)
	ctx := context.Background()
	if err := mode.Set(ctx, true); err == nil || !strings.Contains(err.Error(), "系统代理") {
		t.Fatalf("系统代理开启时应拒绝启用 TUN，实际 %v", err)
	}
	if started != 0 || mode.Active() {
		t.Fatal("拒绝后不应启动数据面")
	}
	peer.active = false
	if err := mode.Set(ctx, true); err != nil {
		t.Fatal(err)
	}
	if started != 1 || !mode.Active() {
		t.Fatalf("系统代理关闭后应能启用 TUN，启动次数 %d", started)
	}
	if err := mode.Set(ctx, true); err != nil || started != 1 {
		t.Fatalf("重复启用不应重启数据面，启动次数 %d", started)
	}
}

func TestTunModeReportsStartFailure(t *testing.T) {
	routes := func() []netip.Prefix { return []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")} }
	startErr := errors.New("create interface denied")
	mode := app.NewTunMode(routes, nil, func(context.Context, []netip.Prefix, tun.Dial) (app.TunDevice, error) {
		return nil, startErr
	})
	ctx := context.Background()
	err := mode.Set(ctx, true)
	if err == nil || !strings.Contains(err.Error(), "启用 TUN 失败") || !errors.Is(err, startErr) {
		t.Fatalf("启动失败应返回可读错误并保留原因，实际 %v", err)
	}
	if mode.Active() {
		t.Fatal("启动失败后不应处于活动状态")
	}
	if err := mode.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err := mode.Set(ctx, true); err == nil || !strings.Contains(err.Error(), "退出") {
		t.Fatalf("关闭后应拒绝启用，实际 %v", err)
	}
}

func TestTunModeCloseStopsTunnel(t *testing.T) {
	routes := func() []netip.Prefix { return []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")} }
	device := &fakeTunnel{name: "Mingin"}
	mode := app.NewTunMode(routes, nil, func(context.Context, []netip.Prefix, tun.Dial) (app.TunDevice, error) {
		return device, nil
	})
	ctx := context.Background()
	if err := mode.Set(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := mode.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if !device.closed || mode.Active() || mode.InterfaceName() != "" {
		t.Fatal("Close 后数据面应停止")
	}
	if err := mode.Set(ctx, false); err != nil {
		t.Fatalf("停止后再次停止应为空操作：%v", err)
	}
}

func waitForOnline(t *testing.T, service *app.Service) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		if service.State().Profiles[0].Status == app.Online {
			return
		}
		select {
		case <-service.Changes():
		case <-deadline:
			t.Fatal("接入点未上线")
		}
	}
}
