package app

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"sync"

	"mingin/internal/tun"
)

// Mode is the toggle surface shared by Mingin's mutually exclusive network
// modes: the system proxy and the TUN plane. Each mode refuses to start while
// its peer is active; the loopback SOCKS5 entry point runs independently.
type Mode interface {
	Active() bool
	Set(ctx context.Context, enabled bool) error
	Close(ctx context.Context) error
}

// TunDevice is the running TUN data plane surface TunMode needs. *tun.Tunnel
// satisfies it, so tests can substitute a fake.
type TunDevice interface {
	InterfaceName() string
	Close() error
}

// TunStarter starts the TUN data plane. Passing nil to NewTunMode uses
// startTUN; tests substitute a fake.
type TunStarter func(ctx context.Context, routes []netip.Prefix, dial tun.Dial) (TunDevice, error)

func startTUN(ctx context.Context, routes []netip.Prefix, dial tun.Dial) (TunDevice, error) {
	tunnel, err := tun.Start(ctx, routes, dial)
	if err != nil {
		return nil, err
	}
	return tunnel, nil
}

// TunMode owns the TUN data plane lifecycle. Starting captures the service's
// currently enabled IPv4 TCP routes; every TUN connection is dialed through
// the service, keeping app switches and ownership choices in effect. The mode
// never installs system routes itself: the platform layer installs the CIDRs
// on InterfaceName and restores them when the tunnel stops. Only the IPv4 TCP
// destinations the tun data plane supports are covered.
type TunMode struct {
	mu     sync.Mutex
	routes func() []netip.Prefix
	start  TunStarter
	dial   tun.Dial
	peer   Mode
	tunnel TunDevice
	cancel context.CancelFunc
	closed bool
}

// NewTunMode builds the TUN mode controller. routes reports the service's
// current IPv4 TCP route set and dial is the service's DialContext. start may
// be nil to use tun.Start.
func NewTunMode(routes func() []netip.Prefix, dial tun.Dial, start TunStarter) *TunMode {
	if start == nil {
		start = startTUN
	}
	return &TunMode{routes: routes, dial: dial, start: start}
}

// WithPeer links the mutually exclusive system proxy mode. Enabling TUN while
// the peer is active fails, so only one mode captures traffic at a time.
func (m *TunMode) WithPeer(peer Mode) { m.peer = peer }

// Set starts or stops the data plane. The tunnel outlives this call: only
// stopping or Close cancels it. Starting again while active is a no-op.
func (m *TunMode) Set(ctx context.Context, enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !enabled {
		return m.stop()
	}
	if m.closed {
		return errors.New("客户端正在退出")
	}
	if m.tunnel != nil {
		return nil
	}
	if m.peer != nil && m.peer.Active() {
		return errors.New("系统代理正在使用，请先关闭系统代理再启用 TUN")
	}
	routes := m.routes()
	if len(routes) == 0 {
		return errors.New("没有可用的 IPv4 TCP 路由，请先连接接入点并启用应用")
	}
	tunnelCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	device, err := m.start(tunnelCtx, routes, m.dial)
	if err != nil {
		cancel()
		return fmt.Errorf("启用 TUN 失败：%w", err)
	}
	m.tunnel, m.cancel = device, cancel
	return nil
}

// Active reports whether the TUN data plane is running.
func (m *TunMode) Active() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.tunnel != nil
}

// InterfaceName is the system interface the tunnel runs on, or "" while
// stopped. The platform layer installs the route CIDRs on it.
func (m *TunMode) InterfaceName() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tunnel == nil {
		return ""
	}
	return m.tunnel.InterfaceName()
}

// Close stops the data plane and refuses further toggles.
func (m *TunMode) Close(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	return m.stop()
}

func (m *TunMode) stop() error {
	if m.tunnel == nil {
		return nil
	}
	device, cancel := m.tunnel, m.cancel
	m.tunnel, m.cancel = nil, nil
	cancel()
	return device.Close()
}
