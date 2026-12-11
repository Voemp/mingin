//go:build darwin

package platform

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// networksetupBackend configures the system proxy per network service
// through the networksetup command line tool.
type networksetupBackend struct{}

func newProxyBackend() (proxyBackend, error) { return &networksetupBackend{}, nil }

// ProxySupported reports whether the platform can configure the system proxy.
func ProxySupported() bool { return true }

func (b *networksetupBackend) Read(ctx context.Context) (*ProxySettings, error) {
	services, err := listNetworkServices(ctx)
	if err != nil {
		return nil, err
	}
	settings := &ProxySettings{Services: make([]ServiceProxy, 0, len(services))}
	for _, name := range services {
		web, err := getEndpoint(ctx, name, "web")
		if err != nil {
			return nil, err
		}
		secure, err := getEndpoint(ctx, name, "secureweb")
		if err != nil {
			return nil, err
		}
		pacEnabled, pacURL, err := getPAC(ctx, name)
		if err != nil {
			return nil, err
		}
		settings.Services = append(settings.Services, ServiceProxy{
			Name:       name,
			Web:        web,
			Secure:     secure,
			PACEnabled: pacEnabled,
			PACURL:     pacURL,
		})
	}
	return settings, nil
}

func (b *networksetupBackend) WriteService(ctx context.Context, svc ServiceProxy) error {
	for _, proxy := range []struct {
		kind   string
		target Endpoint
	}{{"web", svc.Web}, {"secureweb", svc.Secure}} {
		current, err := getEndpoint(ctx, svc.Name, proxy.kind)
		if err != nil {
			return err
		}
		if proxy.target != current {
			if err := setEndpoint(ctx, svc.Name, proxy.kind, proxy.target); err != nil {
				return err
			}
		}
	}
	return nil
}

// Notify is a no-op: networksetup changes reach applications through the
// system configuration store on their own.
func (b *networksetupBackend) Notify() {}

// listNetworkServices returns the enabled network services, in the order
// networksetup lists them.
func listNetworkServices(ctx context.Context) ([]string, error) {
	out, err := runNetworkSetup(ctx, "-listallnetworkservices")
	if err != nil {
		return nil, fmt.Errorf("列出网络服务失败：%w", err)
	}
	return parseNetworkServices(out), nil
}

// parseNetworkServices drops the description header and the services
// marked disabled with a leading asterisk.
func parseNetworkServices(out string) []string {
	var names []string
	for i, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if i == 0 || line == "" || strings.HasPrefix(line, "*") {
			continue
		}
		names = append(names, line)
	}
	return names
}

func getEndpoint(ctx context.Context, service, kind string) (Endpoint, error) {
	out, err := runNetworkSetup(ctx, "-get"+kind+"proxy", service)
	if err != nil {
		return Endpoint{}, fmt.Errorf("读取网络服务 %q 的 %s 代理设置失败：%w", service, kind, err)
	}
	kv := parseKeyValue(out)
	ep := Endpoint{
		Enabled: strings.EqualFold(kv["Enabled"], "Yes"),
		Server:  kv["Server"],
	}
	if port, err := strconv.Atoi(kv["Port"]); err == nil {
		ep.Port = port
	}
	return ep, nil
}

func getPAC(ctx context.Context, service string) (enabled bool, url string, err error) {
	out, err := runNetworkSetup(ctx, "-getautoproxyurl", service)
	if err != nil {
		return false, "", fmt.Errorf("读取网络服务 %q 的自动代理配置失败：%w", service, err)
	}
	kv := parseKeyValue(out)
	return strings.EqualFold(kv["Enabled"], "Yes"), kv["URL"], nil
}

// setEndpoint applies one endpoint. A disabled endpoint only flips the
// state; its stale server and port stay stored but stop being used.
func setEndpoint(ctx context.Context, service, kind string, ep Endpoint) error {
	if ep.Server != "" {
		if _, err := runNetworkSetup(ctx, "-set"+kind+"proxy", service, ep.Server, strconv.Itoa(ep.Port)); err != nil {
			return fmt.Errorf("设置网络服务 %q 的 %s 代理失败：%w", service, kind, err)
		}
	}
	state := "off"
	if ep.Enabled {
		state = "on"
	}
	if _, err := runNetworkSetup(ctx, "-set"+kind+"proxystate", service, state); err != nil {
		return fmt.Errorf("设置网络服务 %q 的 %s 代理状态失败：%w", service, kind, err)
	}
	return nil
}

func parseKeyValue(out string) map[string]string {
	kv := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		kv[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	return kv
}

func runNetworkSetup(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "/usr/sbin/networksetup", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if detail := strings.TrimSpace(stderr.String()); detail != "" {
			return "", fmt.Errorf("%w：%s", err, detail)
		}
		return "", err
	}
	return stdout.String(), nil
}
