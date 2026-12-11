// Package platform adapts Mingin to operating system network configuration.
// The proxy files configure the system proxy on Windows and macOS and
// restore it after a normal disable or an abnormal exit.
package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Endpoint is one proxy server setting, used for the HTTP and HTTPS proxy
// of one network scope.
type Endpoint struct {
	Enabled bool   `json:"enabled"`
	Server  string `json:"server"`
	Port    int    `json:"port"`
}

// ServiceProxy holds the proxy settings of one network scope. Windows has a
// single scope named "Internet" shared by HTTP and HTTPS. macOS has one
// scope per network service, each with separate Web and Secure endpoints.
type ServiceProxy struct {
	Name   string   `json:"name"`
	Web    Endpoint `json:"web"`
	Secure Endpoint `json:"secure"`

	// PACEnabled and PACURL describe a PAC auto-configuration script. They
	// are read for detection only; Mingin never writes them.
	PACEnabled bool   `json:"pacEnabled,omitempty"`
	PACURL     string `json:"pacUrl,omitempty"`
}

// ProxySettings is the system proxy state across every network scope.
type ProxySettings struct {
	Services []ServiceProxy `json:"services"`
}

// proxyBackend is the platform-specific read and write layer over the
// operating system's proxy settings.
type proxyBackend interface {
	// Read returns the current system proxy settings.
	Read(ctx context.Context) (*ProxySettings, error)
	// WriteService applies the settings of one network scope.
	WriteService(ctx context.Context, svc ServiceProxy) error
	// Notify tells the operating system that the settings changed.
	// Best effort; it never fails the operation.
	Notify()
}

// Proxy configures and restores the system proxy. The journal at
// journalPath records the settings Enable replaced and the values written,
// so Disable or the next start after an abnormal exit can restore them.
// Only fields that still hold the written values are restored, so changes
// made by the user or other software during the run are kept.
type Proxy struct {
	backend     proxyBackend
	journalPath string
	mu          sync.Mutex
}

// OpenProxy builds the platform proxy controller and restores the settings
// left behind by the previous abnormal exit, if any. Platforms without
// system proxy support return an error.
func OpenProxy(journalPath string) (*Proxy, error) {
	backend, err := newProxyBackend()
	if err != nil {
		return nil, err
	}
	return openProxy(journalPath, backend)
}

func openProxy(journalPath string, backend proxyBackend) (*Proxy, error) {
	p := &Proxy{backend: backend, journalPath: journalPath}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := p.restore(ctx); err != nil {
		return nil, err
	}
	return p, nil
}

const journalVersion = 1

// writeAttempts bounds retries for one system proxy write. Writes can fail
// transiently while the OS configuration daemon is busy; a short retry
// covers that without masking a real failure.
const writeAttempts = 3

// Enable points the system proxy at the local HTTP entry point at address.
// An existing active third-party proxy or PAC script cannot be carried
// through Mingin, so Enable refuses with an explanation and leaves the
// settings untouched. The journal is written before any change, so a crash
// between the journal write and the application can still be recovered.
func (p *Proxy) Enable(ctx context.Context, address string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	host, port, err := splitProxyAddress(address)
	if err != nil {
		return err
	}
	old, err := p.backend.Read(ctx)
	if err != nil {
		return fmt.Errorf("读取系统代理设置失败：%w", err)
	}
	if len(old.Services) == 0 {
		return errors.New("没有可设置代理的网络服务")
	}
	prev, found, err := readJournal(p.journalPath)
	if err != nil {
		return err
	}
	for _, svc := range old.Services {
		if svc.PACEnabled {
			return fmt.Errorf("网络服务 %q 启用了 PAC 自动配置，Mingin 无法接续，已保留原设置", svc.Name)
		}
		if heldByMingin(svc, prev, found) {
			continue // The proxy at this scope is Mingin's own from a previous run.
		}
		if foreignEndpoint(svc.Web, host, port) {
			return fmt.Errorf("网络服务 %q 已启用系统代理 %s，Mingin 无法接续，已保留原设置", svc.Name, describeEndpoint(svc.Web))
		}
		if foreignEndpoint(svc.Secure, host, port) {
			return fmt.Errorf("网络服务 %q 已启用 HTTPS 系统代理 %s，Mingin 无法接续，已保留原设置", svc.Name, describeEndpoint(svc.Secure))
		}
	}
	saved := old
	if found && prev.Version == journalVersion && prev.Saved != nil {
		saved = prev.Saved // Keep the true old settings across repeated Enables.
	}
	written := &ProxySettings{Services: make([]ServiceProxy, len(old.Services))}
	for i, svc := range old.Services {
		written.Services[i] = ServiceProxy{
			Name:   svc.Name,
			Web:    Endpoint{Enabled: true, Server: host, Port: port},
			Secure: Endpoint{Enabled: true, Server: host, Port: port},
		}
	}
	entry := journal{Version: journalVersion, Address: address, Saved: saved, Written: written}
	if err := writeJournal(p.journalPath, entry); err != nil {
		return fmt.Errorf("记录系统代理恢复日志失败：%w", err)
	}
	for _, svc := range written.Services {
		if err := retryWrite(ctx, func(ctx context.Context) error {
			return p.backend.WriteService(ctx, svc)
		}); err != nil {
			rollback, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
			defer cancel()
			rollbackErr := p.restore(rollback)
			if rollbackErr != nil {
				return errors.Join(fmt.Errorf("写入网络服务 %q 的系统代理失败：%w", svc.Name, err), rollbackErr)
			}
			return fmt.Errorf("写入网络服务 %q 的系统代理失败，已回滚：%w", svc.Name, err)
		}
	}
	p.backend.Notify()
	return nil
}

// Disable restores the system proxy settings Mingin replaced. A field the
// user or another program changed while Mingin held it is left alone. Safe
// to call when the proxy was never enabled.
func (p *Proxy) Disable(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.restore(ctx)
}

// restore applies the journal: for every written scope whose current
// endpoints still equal the written values, the saved endpoints are written
// back. The journal is removed once nothing is left to restore; a failed
// restore keeps it so the next start retries.
func (p *Proxy) restore(ctx context.Context) error {
	journal, found, err := readJournal(p.journalPath)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	if journal.Version != journalVersion || journal.Saved == nil || journal.Written == nil {
		return fmt.Errorf("系统代理恢复日志 %s 内容无效，未做改动", p.journalPath)
	}
	current, err := p.backend.Read(ctx)
	if err != nil {
		return fmt.Errorf("读取系统代理设置失败：%w", err)
	}
	var failed []string
	restored := false
	for _, written := range journal.Written.Services {
		cur := findService(current, written.Name)
		if cur == nil {
			continue // The network service no longer exists.
		}
		saved := findService(journal.Saved, written.Name)
		if saved == nil {
			continue
		}
		next := *cur
		next.Web = restoreEndpoint(cur.Web, written.Web, saved.Web)
		next.Secure = restoreEndpoint(cur.Secure, written.Secure, saved.Secure)
		if next == *cur {
			continue
		}
		if err := retryWrite(ctx, func(ctx context.Context) error {
			return p.backend.WriteService(ctx, next)
		}); err != nil {
			failed = append(failed, fmt.Sprintf("%s：%v", written.Name, err))
			continue
		}
		restored = true
	}
	if restored {
		p.backend.Notify()
	}
	if len(failed) > 0 {
		return fmt.Errorf("恢复系统代理设置失败（%s），日志已保留，下次启动会重试", strings.Join(failed, "；"))
	}
	if err := os.Remove(p.journalPath); err != nil {
		return fmt.Errorf("系统代理已恢复，但删除日志 %s 失败：%w", p.journalPath, err)
	}
	return nil
}

func restoreEndpoint(current, written, saved Endpoint) Endpoint {
	if current.Server != written.Server || current.Port != written.Port {
		return current
	}
	if current.Enabled != written.Enabled {
		saved.Enabled = current.Enabled
	}
	return saved
}

// heldByMingin reports whether the scope's current endpoints equal the
// values a previous Enable wrote, meaning Mingin still holds them.
func heldByMingin(svc ServiceProxy, prev journal, found bool) bool {
	if !found || prev.Written == nil {
		return false
	}
	written := findService(prev.Written, svc.Name)
	return written != nil && svc.Web == written.Web && svc.Secure == written.Secure
}

// foreignEndpoint reports whether an endpoint is an active proxy that is
// not the one Mingin is about to write. Mingin cannot carry it through.
func foreignEndpoint(ep Endpoint, host string, port int) bool {
	return ep.Enabled && (ep.Server != host || ep.Port != port)
}

func findService(settings *ProxySettings, name string) *ServiceProxy {
	for i := range settings.Services {
		if settings.Services[i].Name == name {
			return &settings.Services[i]
		}
	}
	return nil
}

func describeEndpoint(ep Endpoint) string {
	if ep.Port > 0 {
		return net.JoinHostPort(ep.Server, strconv.Itoa(ep.Port))
	}
	return ep.Server
}

func splitProxyAddress(address string) (host string, port int, err error) {
	host, portStr, err := net.SplitHostPort(address)
	if err != nil || host == "" {
		return "", 0, fmt.Errorf("系统代理地址 %q 无效，应为 主机:端口", address)
	}
	port, err = strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		return "", 0, fmt.Errorf("系统代理地址 %q 的端口无效", address)
	}
	return host, port, nil
}

// retryWrite runs write up to writeAttempts times, with a short pause
// between attempts, and honors context cancellation.
func retryWrite(ctx context.Context, write func(context.Context) error) error {
	var err error
	for attempt := 0; attempt < writeAttempts; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err = write(ctx); err == nil {
			return nil
		}
		if attempt < writeAttempts-1 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	return err
}

// journal records what Enable replaced and wrote, so a later start or a
// Disable can restore it field by field.
type journal struct {
	Version int            `json:"version"`
	Address string         `json:"address"`
	Saved   *ProxySettings `json:"saved"`
	Written *ProxySettings `json:"written"`
}

func readJournal(path string) (journal, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return journal{}, false, nil
	}
	if err != nil {
		return journal{}, false, fmt.Errorf("读取系统代理恢复日志失败：%w", err)
	}
	var j journal
	if err := json.Unmarshal(data, &j); err != nil {
		return journal{}, false, fmt.Errorf("系统代理恢复日志 %s 已损坏：%w", path, err)
	}
	return j, true, nil
}

// writeJournal replaces the journal atomically: a temp file in the same
// directory, synced, then renamed over the target.
func writeJournal(path string, j journal) error {
	data, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".mingin-proxy-*.json")
	if err != nil {
		return err
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
