package workspace

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"nelan/internal/store"
	"nelan/internal/ui/kit"
)

type routingOption struct {
	id          string
	label       string
	description string
}

var routingOptions = []routingOption{
	{
		id:          store.RoutingModeSplit,
		label:       "按应用分流（默认）",
		description: "系统代理仅将匹配已启用应用的流量走隧道，其余直连；SOCKS5 仅转发匹配已启用应用的流量。",
	},
	{
		id:          store.RoutingModeBypassDirect,
		label:       "按应用分流（含 SOCKS5 直连）",
		description: "系统代理与 SOCKS5 对匹配已启用应用的流量走隧道，未匹配目标自动直连放行。",
	},
	{
		id:          store.RoutingModeOnlyApps,
		label:       "仅转发已启用应用",
		description: "系统代理与 SOCKS5 均严格只转发已启用应用匹配的流量，未匹配目标将被拒绝。",
	},
}

var routingOptionLabels = func() []string {
	out := make([]string, len(routingOptions))
	for i, o := range routingOptions {
		out[i] = o.label
	}
	return out
}()

func routingLabelFor(id string) string {
	for _, o := range routingOptions {
		if o.id == id {
			return o.label
		}
	}
	return routingOptions[0].label
}

func routingIDFor(label string) string {
	for _, o := range routingOptions {
		if o.label == label {
			return o.id
		}
	}
	return store.RoutingModeSplit
}

func routingDescFor(label string) string {
	for _, o := range routingOptions {
		if o.label == label {
			return o.description
		}
	}
	return routingOptions[0].description
}

type thanksProject struct {
	name string
	desc string
	url  string
}

var openSourceThanks = []thanksProject{
	{name: "MyGo", desc: "纯 Go 跨平台桌面 GUI 框架", url: "https://github.com/egoist/mygo"},
	{name: "zju-connect", desc: "aTrust 协议与隧道底层支持", url: "https://github.com/Mythologyli/zju-connect"},
	{name: "sing-tun", desc: "跨平台 TUN 虚拟网卡实现", url: "https://github.com/SagerNet/sing-tun"},
	{name: "gVisor", desc: "用户态网络协议栈 (netstack)", url: "https://github.com/google/gvisor"},
	{name: "aTrustHub", desc: "多接入点管理与分流产品参考", url: "https://github.com/weigram/aTrustHub"},
}

func validateListenAddr(raw string) (string, string) {
	addr := strings.TrimSpace(raw)
	if addr == "" {
		return "", "监听地址不能为空"
	}
	if strings.EqualFold(addr, "localhost") {
		return "localhost", ""
	}
	ip := net.ParseIP(addr)
	if ip == nil || !ip.IsLoopback() {
		return "", "SOCKS5 监听地址必须是回环地址（如 127.0.0.1、::1 或 localhost）"
	}
	return addr, ""
}

func validateSOCKSPort(raw string) (int, string) {
	port, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || port < 1 || port > 65535 {
		return 0, "统一入口端口必须是 1 到 65535 之间的整数"
	}
	return port, ""
}

func validateHealthInterval(raw string) (int, string) {
	interval, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || interval < store.MinHealthCheckIntervalSeconds || interval > store.MaxHealthCheckIntervalSeconds {
		return 0, fmt.Sprintf("健康检查间隔必须是 %d 到 %d 秒之间的整数", store.MinHealthCheckIntervalSeconds, store.MaxHealthCheckIntervalSeconds)
	}
	return interval, ""
}

func settingsEqual(a, b store.Settings) bool {
	return a.ListenAddress == b.ListenAddress &&
		a.SOCKSPort == b.SOCKSPort &&
		a.IsSOCKSEnabled() == b.IsSOCKSEnabled() &&
		a.HealthCheckIntervalSeconds == b.HealthCheckIntervalSeconds &&
		a.RoutingMode == b.RoutingMode &&
		a.IsAutoReconnect() == b.IsAutoReconnect()
}

func socksSettingsChanged(a, b store.Settings) bool {
	return a.ListenAddress != b.ListenAddress ||
		a.SOCKSPort != b.SOCKSPort ||
		a.IsSOCKSEnabled() != b.IsSOCKSEnabled()
}

func (w *workspace) renderSettingsPage() {
	c := ui.Current()
	committed := w.service.Settings()

	listenAddr := ui.NewSignal(committed.ListenAddress)
	socksPort := ui.NewSignal(strconv.Itoa(committed.SOCKSPort))
	socksEnabled := ui.NewSignal(committed.IsSOCKSEnabled())
	routingLabel := ui.NewSignal(routingLabelFor(committed.RoutingMode))
	healthInterval := ui.NewSignal(strconv.Itoa(committed.HealthCheckIntervalSeconds))
	autoReconnect := ui.NewSignal(committed.IsAutoReconnect())

	listenAddrErr := ui.NewSignal("")
	socksPortErr := ui.NewSignal("")
	healthIntervalErr := ui.NewSignal("")

	var pendingTimer func()
	pendingDirty := false

	commitSettings := func() {
		if pendingTimer != nil {
			pendingTimer()
			pendingTimer = nil
		}
		pendingDirty = false

		next := committed

		if addr, errMsg := validateListenAddr(listenAddr.Peek()); errMsg != "" {
			listenAddrErr.Set(errMsg)
		} else {
			listenAddrErr.Set("")
			next.ListenAddress = addr
		}

		if port, errMsg := validateSOCKSPort(socksPort.Peek()); errMsg != "" {
			socksPortErr.Set(errMsg)
		} else {
			socksPortErr.Set("")
			next.SOCKSPort = port
		}

		if interval, errMsg := validateHealthInterval(healthInterval.Peek()); errMsg != "" {
			healthIntervalErr.Set(errMsg)
		} else {
			healthIntervalErr.Set("")
			next.HealthCheckIntervalSeconds = interval
		}

		next.SOCKSEnabled = store.BoolPtr(socksEnabled.Peek())
		next.RoutingMode = routingIDFor(routingLabel.Peek())
		next.AutoReconnect = store.BoolPtr(autoReconnect.Peek())

		if settingsEqual(next, committed) {
			return
		}

		prev := committed
		if err := w.service.UpdateSettings(next); err != nil {
			if !errors.Is(err, net.ErrClosed) {
				listenAddrErr.Set(err.Error())
			}
			return
		}
		committed = w.service.Settings()

		if socksSettingsChanged(committed, prev) {
			_ = w.applySOCKSSettings(committed)
		}
	}

	type textDraft struct {
		listenAddr     string
		socksPort      string
		healthInterval string
	}

	scheduleTextCommit := func(v textDraft) {
		if strings.TrimSpace(v.listenAddr) == committed.ListenAddress &&
			strings.TrimSpace(v.socksPort) == strconv.Itoa(committed.SOCKSPort) &&
			strings.TrimSpace(v.healthInterval) == strconv.Itoa(committed.HealthCheckIntervalSeconds) {
			if pendingTimer != nil {
				pendingTimer()
				pendingTimer = nil
			}
			pendingDirty = false
			listenAddrErr.Set("")
			socksPortErr.Set("")
			healthIntervalErr.Set("")
			return
		}
		if pendingTimer != nil {
			pendingTimer()
			pendingTimer = nil
		}
		pendingDirty = true
		pendingTimer = c.After(350*time.Millisecond, func() {
			pendingTimer = nil
			commitSettings()
		})
	}

	textMounted := false
	ui.Watch(func() textDraft {
		return textDraft{
			listenAddr:     listenAddr.Get(),
			socksPort:      socksPort.Get(),
			healthInterval: healthInterval.Get(),
		}
	}, func(v, _ textDraft) {
		if !textMounted {
			textMounted = true
			return
		}
		scheduleTextCommit(v)
	})

	type discreteSettings struct {
		socksEnabled  bool
		routingLabel  string
		autoReconnect bool
	}

	discreteMounted := false
	ui.Watch(func() discreteSettings {
		return discreteSettings{
			socksEnabled:  socksEnabled.Get(),
			routingLabel:  routingLabel.Get(),
			autoReconnect: autoReconnect.Get(),
		}
	}, func(_, _ discreteSettings) {
		if !discreteMounted {
			discreteMounted = true
			return
		}
		commitSettings()
	})

	ui.OnCleanup(func() {
		if pendingTimer != nil {
			pendingTimer()
			pendingTimer = nil
		}
		if pendingDirty {
			commitSettings()
		}
	})

	ui.ScrollView().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.PaddingTop(18), style.PaddingX(24), style.PaddingBottom(20), style.Gap(12)).Children(func() {
			// Network & Proxy card
			kit.Card(func() {
				ui.Text("网络与代理").Style(kit.TextTitle)

				ui.Row().Style(style.Width(style.Fill), style.Align(style.Start), style.Gap(12)).Children(func() {
					ui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
						kit.TextField(listenAddr,
							kit.WithLabel("监听地址"),
							kit.WithPlaceholder("127.0.0.1"),
							kit.WithKey("input-listen-addr"),
							kit.WithError(listenAddrErr),
							kit.WithOnSubmit(commitSettings),
							kit.WithFullWidth(),
						)
					})
					ui.Box().Style(style.Width(160), style.NoShrink(true)).Children(func() {
						kit.TextField(socksPort,
							kit.WithLabel("统一入口端口"),
							kit.WithPlaceholder("1080"),
							kit.WithKey("input-socks-port"),
							kit.WithError(socksPortErr),
							kit.WithOnSubmit(commitSettings),
							kit.WithFullWidth(),
						)
					})
				})

				kit.Switch(socksEnabled, "开启统一入口 SOCKS5 代理", kit.WithKey("switch-socks-enabled"))

				ui.Show(func() bool { return w.socksErr.Get() != "" }, func() {
					ui.Row().Style(
						style.Width(style.Fill),
						style.Align(style.Center),
						style.Gap(8),
						style.Padding(8, 12),
						style.Radius(10),
						style.Background(kit.Tokens.DangerSoft),
						style.BorderWidth(1),
						style.BorderColor(kit.Tokens.Danger.Alpha(0.28)),
					).Children(func() {
						kit.Icon(kit.IconAlert, 15, kit.Tokens.Danger)
						ui.Text(func() string {
							return "SOCKS5 监听失败：" + w.socksErr.Get()
						}).Style(
							kit.TextCaption,
							style.TextColor(kit.Tokens.Danger),
							style.Grow(1),
							style.MinWidth(0),
						)
						kit.Button("重试监听",
							kit.WithVariant(kit.ButtonSecondary),
							kit.WithSize(kit.SizeSM),
							kit.WithIcon(kit.IconRefresh),
							kit.WithKey("btn-retry-socks"),
							kit.WithDisabled(w.busy),
							kit.WithOnClick(func() {
								if err := w.applySOCKSSettings(w.service.Settings()); err != nil {
									kit.ToastError(c, "SOCKS5 监听失败："+err.Error())
									return
								}
								kit.ToastSuccess(c, "SOCKS5 监听已恢复")
							}),
						)
					})
				})

				ui.Column().Style(style.Width(style.Fill), style.Gap(5)).Children(func() {
					ui.Text("分流模式").Style(
						style.FontSize(12.5),
						style.FontWeight(style.Medium),
						style.TextColor(kit.Tokens.TextSecondary),
					)
					kit.Select(routingLabel, routingOptionLabels,
						kit.WithKey("select-routing-mode"),
						kit.WithAriaLabel("分流模式"),
						kit.WithSelectWidth(280),
					)
					ui.Text(func() string {
						return routingDescFor(routingLabel.Get())
					}).Style(kit.TextCaption)
				})
			}, style.Padding(14), style.Gap(10))

			// Health Check & Auto Reconnect card
			kit.Card(func() {
				ui.Text("健康检查与重连").Style(kit.TextTitle)

				ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
					kit.TextField(healthInterval,
						kit.WithLabel("健康检查间隔（秒）"),
						kit.WithPlaceholder("60"),
						kit.WithKey("input-health-interval"),
						kit.WithError(healthIntervalErr),
						kit.WithOnSubmit(commitSettings),
						kit.WithFullWidth(),
					)
					ui.Row().Style(style.Align(style.Center), style.Gap(6), style.Wrap(true)).Children(func() {
						ui.Text("快速填入：").Style(kit.TextCaption)
						for _, preset := range []int{30, 60, 120, 300} {
							sec := preset
							isSelected := func() bool {
								return strings.TrimSpace(healthInterval.Get()) == strconv.Itoa(sec)
							}
							kit.Button(fmt.Sprintf("%d秒", sec),
								kit.WithSize(kit.SizeSM),
								kit.WithVariant(kit.ButtonSecondary),
								kit.WithStyle(
									style.When(isSelected,
										style.Background(kit.Tokens.AccentSoft),
										style.BorderColor(kit.Tokens.AccentBorder),
										style.TextColor(kit.Tokens.AccentFg),
									),
								),
								kit.WithOnClick(func() {
									healthInterval.Set(strconv.Itoa(sec))
									commitSettings()
								}),
							)
						}
					})
				})

				ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
					kit.Switch(autoReconnect, "连接断开时自动重连", kit.WithKey("switch-auto-reconnect"))
					ui.Text("检测到断开时自动尝试重新登录，需要验证时将发送系统通知提醒").Style(kit.TextCaption)
				})
			}, style.Padding(14), style.Gap(10))

			// About nelan card
			kit.Card(func() {
				ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(14)).Children(func() {
					ui.Image(logoBitmap).Style(style.Size(48, 48), style.Radius(11), style.NoShrink(true))
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
						ui.Row().Style(style.Align(style.Center), style.Gap(10), style.Wrap(true)).Children(func() {
							ui.Icon(wordmarkSVG).Style(
								style.Width(99),
								style.Height(33),
								style.TextColor(kit.Tokens.TextPrimary),
								style.NoShrink(true),
							).Label("nelan")
							kit.Badge("v0.1.0", kit.ToneAccent)
						})
						ui.Text("多接入点 aTrust 桌面客户端").Style(kit.TextMuted)
						ui.Text("作者 Voemp · 开源协议 AGPL-3.0").Style(kit.TextCaption)
					})
					ui.Row().Style(style.Align(style.Center), style.Gap(8), style.NoShrink(true)).Children(func() {
						kit.Button("导出配置",
							kit.WithVariant(kit.ButtonSecondary),
							kit.WithSize(kit.SizeSM),
							kit.WithIcon(kit.IconCopy),
							kit.WithKey("btn-export-config"),
							kit.WithOnClick(func() {
								data, err := w.service.ExportConfigJSON()
								if err != nil {
									kit.ToastError(c, "导出配置失败："+err.Error())
									return
								}
								c.Clipboard().SetText(string(data))
								kit.ToastSuccess(c, "已复制配置 JSON（不含密码）")
							}),
						)
						kit.Button("访问开源仓库",
							kit.WithVariant(kit.ButtonSecondary),
							kit.WithSize(kit.SizeSM),
							kit.WithIcon(kit.IconExternalLink),
							kit.WithKey("btn-open-repo"),
							kit.WithOnClick(func() {
								c.OpenURL("https://github.com/Voemp/nelan")
							}),
						)
					})
				})

				ui.Divider()

				ui.Text("致谢开源项目").Style(kit.TextSection)
				ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
					for _, proj := range openSourceThanks {
						p := proj
						ui.Row().Style(
							style.Width(style.Fill),
							style.Align(style.Center),
							style.Gap(10),
							style.Padding(8, 12),
							style.Radius(10),
							style.Background(kit.Tokens.CardBg),
							style.BorderWidth(1),
							style.BorderColor(kit.Tokens.Border),
							style.Hover(style.BorderColor(kit.Tokens.BorderStrong), style.Background(kit.Tokens.SubCardHover)),
							kit.HoverTransition,
						).Children(func() {
							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
								ui.Text(p.name).Style(kit.TextBody, style.FontWeight(style.Semibold))
								ui.Text(p.desc).Style(kit.TextCaption)
							})
							kit.Button("GitHub",
								kit.WithSize(kit.SizeSM),
								kit.WithVariant(kit.ButtonSecondary),
								kit.WithIcon(kit.IconExternalLink),
								kit.WithAriaLabel("访问 "+p.name),
								kit.WithOnClick(func() { c.OpenURL(p.url) }),
							)
						})
					}
				})
			}, style.Padding(14), style.Gap(10))
		})
	})
}
