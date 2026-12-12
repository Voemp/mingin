package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"nelan/internal/network"
)

type SystemProxy interface {
	Enable(context.Context, string) error
	Disable(context.Context) error
}

// ProxyMode owns the local HTTP listener and the system settings pointing to it.
type ProxyMode struct {
	mu       sync.Mutex
	enableMu *sync.Mutex
	settings SystemProxy
	dial     network.Dial
	peer     Mode
	listener *network.HTTPProxy
	logs     *LogStore
	closed   bool
}

func NewProxyMode(settings SystemProxy, dial network.Dial) *ProxyMode {
	return &ProxyMode{settings: settings, dial: dial}
}

// WithLogger attaches an optional LogStore to record proxy mode lifecycle events.
func (m *ProxyMode) WithLogger(logs *LogStore) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.logs = logs
}

func (m *ProxyMode) Set(ctx context.Context, enabled bool) error {
	if enabled && m.enableMu != nil {
		m.enableMu.Lock()
		defer m.enableMu.Unlock()
	}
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
		m.logs.Addf(LogError, "启用系统代理失败：%v", err)
		return err
	}
	m.listener = listener
	if err := m.settings.Enable(ctx, listener.Address()); err != nil {
		// Keep the listener available if rollback cannot yet restore the setting.
		rollback, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		m.logs.Addf(LogError, "写入系统代理设置失败：%v", err)
		return errors.Join(err, m.disable(rollback))
	}
	m.logs.Addf(LogInfo, "系统代理已启用：%s", listener.Address())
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
		m.logs.Addf(LogError, "还原系统代理失败：%v", err)
		return err
	}
	err := m.listener.Close()
	m.listener = nil
	if err != nil {
		m.logs.Addf(LogWarn, "关闭系统代理监听时出现错误：%v", err)
	} else {
		m.logs.Add(LogInfo, "系统代理已关闭")
	}
	return err
}
