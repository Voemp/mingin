package app

import (
	"errors"
	"net"
	"strconv"
	"sync"

	"nelan/internal/network"
	"nelan/internal/store"
)

// SOCKSManager manages a live loopback SOCKS5 listener according to Settings.
type SOCKSManager struct {
	applyMu  sync.Mutex
	mu       sync.Mutex
	service  *Service
	listener *network.SOCKS
	address  string
	target   string
	enabled  bool
	lastErr  string
	closed   bool
}

func NewSOCKSManager(service *Service) *SOCKSManager {
	return &SOCKSManager{service: service}
}

func (m *SOCKSManager) Apply(settings store.Settings) error {
	m.applyMu.Lock()
	defer m.applyMu.Unlock()

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return net.ErrClosed
	}
	service := m.service
	oldListener := m.listener
	currentTarget := m.target
	currentErr := m.lastErr
	m.mu.Unlock()

	if service == nil {
		return errors.New("SOCKS5 服务未初始化")
	}

	if !settings.IsSOCKSEnabled() {
		var closeErr error
		if oldListener != nil {
			closeErr = oldListener.Close()
			service.Log(LogInfo, "SOCKS5 代理已停止")
		}
		m.mu.Lock()
		m.listener = nil
		m.address = ""
		m.target = ""
		m.enabled = false
		m.lastErr = ""
		m.mu.Unlock()
		return closeErr
	}

	validated, err := validateAndNormalizeSettings(settings)
	if err != nil {
		m.mu.Lock()
		m.lastErr = err.Error()
		m.mu.Unlock()
		service.Logf(LogError, "SOCKS5 配置无效：%v", err)
		return err
	}

	target := net.JoinHostPort(validated.ListenAddress, strconv.Itoa(validated.SOCKSPort))
	if oldListener != nil && currentTarget == target && currentErr == "" {
		m.mu.Lock()
		m.enabled = true
		m.mu.Unlock()
		return nil
	}

	var closeErr error
	if oldListener != nil {
		closeErr = oldListener.Close()
		service.Logf(LogInfo, "正在重启 SOCKS5 代理（旧监听已关闭）")
	}

	ln, listenErr := network.ListenSOCKS(target, service.DialSOCKSContext)
	if listenErr != nil {
		m.mu.Lock()
		m.listener = nil
		m.address = ""
		m.target = ""
		m.enabled = false
		m.lastErr = listenErr.Error()
		m.mu.Unlock()
		service.Logf(LogError, "SOCKS5 代理启动失败（%s）：%v", target, listenErr)
		return errors.Join(closeErr, listenErr)
	}

	bound := ln.Addr().String()
	m.mu.Lock()
	m.listener = ln
	m.address = bound
	m.target = target
	m.enabled = true
	m.lastErr = ""
	m.mu.Unlock()
	service.Logf(LogInfo, "SOCKS5 代理已启动：%s", bound)
	return closeErr
}

func (m *SOCKSManager) Address() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.address
}

func (m *SOCKSManager) Enabled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.enabled
}

func (m *SOCKSManager) Error() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastErr
}

func (m *SOCKSManager) Close() error {
	m.applyMu.Lock()
	defer m.applyMu.Unlock()

	m.mu.Lock()
	m.closed = true
	oldListener := m.listener
	service := m.service
	m.listener = nil
	m.address = ""
	m.target = ""
	m.enabled = false
	m.lastErr = ""
	m.mu.Unlock()

	if oldListener != nil {
		err := oldListener.Close()
		if service != nil {
			service.Log(LogInfo, "SOCKS5 代理已停止")
		}
		return err
	}
	return nil
}
