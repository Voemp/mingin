package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"mingin/internal/network"
)

type SystemProxy interface {
	Enable(context.Context, string) error
	Disable(context.Context) error
}

// ProxyMode owns the local HTTP listener and the system settings pointing to it.
type ProxyMode struct {
	mu       sync.Mutex
	settings SystemProxy
	dial     network.Dial
	peer     Mode
	listener *network.HTTPProxy
	closed   bool
}

func NewProxyMode(settings SystemProxy, dial network.Dial) *ProxyMode {
	return &ProxyMode{settings: settings, dial: dial}
}

// WithPeer links the mutually exclusive TUN mode. Enabling the proxy while the
// peer is active fails, so only one mode captures traffic at a time.
func (m *ProxyMode) WithPeer(peer Mode) { m.peer = peer }

func (m *ProxyMode) Set(ctx context.Context, enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errors.New("客户端正在退出")
	}
	if !enabled {
		return m.disable(ctx)
	}
	if m.listener != nil {
		return nil
	}
	if m.peer != nil && m.peer.Active() {
		return errors.New("TUN 正在使用，请先关闭 TUN 再启用系统代理")
	}
	listener, err := network.ListenHTTPProxy(m.dial)
	if err != nil {
		return err
	}
	m.listener = listener
	if err := m.settings.Enable(ctx, listener.Address()); err != nil {
		// Keep the listener available if rollback cannot yet restore the setting.
		rollback, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		return errors.Join(err, m.disable(rollback))
	}
	return nil
}

func (m *ProxyMode) Active() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.listener != nil
}

func (m *ProxyMode) Close(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	return m.disable(ctx)
}

func (m *ProxyMode) disable(ctx context.Context) error {
	if m.listener == nil {
		return nil
	}
	if err := m.settings.Disable(ctx); err != nil {
		return err
	}
	err := m.listener.Close()
	m.listener = nil
	return err
}
