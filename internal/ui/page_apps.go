package workspace

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"nelan/internal/app"
	"nelan/internal/routing"
	"nelan/internal/ui/kit"
)

type appSummary struct {
	ID        string
	Name      string
	Endpoints string
	Disabled  bool
}

type appCounts struct {
	enabled int
	total   int
}

var appFilterOptions = []filterOption{
	{id: "all", label: "全部", key: "filter-apps-all"},
	{id: "enabled", label: "已启用", key: "filter-apps-enabled"},
	{id: "disabled", label: "已停用", key: "filter-apps-disabled"},
}

func summarizeApps(resources []routing.Resource, disabled map[string]bool) []appSummary {
	if len(resources) == 0 {
		return nil
	}
	type builder struct {
		name      string
		endpoints []string
	}
	byID := make(map[string]*builder)
	var ids []string
	for _, r := range resources {
		b, ok := byID[r.AppID]
		if !ok {
			b = &builder{}
			byID[r.AppID] = b
			ids = append(ids, r.AppID)
		}
		if b.name == "" && strings.TrimSpace(r.AppName) != "" {
			b.name = strings.TrimSpace(r.AppName)
		}
		ep := formatResourceEndpoint(r)
		if !slices.Contains(b.endpoints, ep) {
			b.endpoints = append(b.endpoints, ep)
		}
	}
	slices.Sort(ids)
	out := make([]appSummary, 0, len(ids))
	for _, id := range ids {
		b := byID[id]
		name := b.name
		if name == "" {
			name = id
		}
		out = append(out, appSummary{
			ID:        id,
			Name:      name,
			Endpoints: strings.Join(b.endpoints, "\n"),
			Disabled:  disabled[id],
		})
	}
	return out
}

func formatResourceEndpoint(r routing.Resource) string {
	host := r.Domain
	if host == "" {
		host = r.First.String()
		if r.First != r.Last {
			host += " – " + r.Last.String()
		}
	}
	ports := strconv.Itoa(int(r.FirstPort))
	if r.FirstPort != r.LastPort {
		ports += "–" + strconv.Itoa(int(r.LastPort))
	}
	return host + " · " + ports + " " + r.Protocol
}

func (w *workspace) renderAppsPage() {
	c := ui.Current()

	allApps := ui.NewMemoFunc(func() []appSummary {
		st := w.state.Get()
		p := lookup(st, w.appsTabID.Get())
		if p.ID == "" || len(p.Resources) == 0 {
			return nil
		}
		return summarizeApps(p.Resources, p.Disabled)
	}, slices.Equal)

	appStats := ui.NewMemo(func() appCounts {
		list := allApps.Get()
		enabled := 0
		for _, a := range list {
			if !a.Disabled {
				enabled++
			}
		}
		return appCounts{enabled: enabled, total: len(list)}
	})

	filteredApps := ui.NewMemoFunc(func() []appSummary {
		list := allApps.Get()
		if len(list) == 0 {
			return nil
		}
		filter := w.appsFilter.Get()
		q := strings.ToLower(strings.TrimSpace(w.appsSearch.Get()))
		out := make([]appSummary, 0, len(list))
		for _, a := range list {
			switch filter {
			case "enabled":
				if a.Disabled {
					continue
				}
			case "disabled":
				if !a.Disabled {
					continue
				}
			}
			if q != "" {
				if !strings.Contains(strings.ToLower(a.Name), q) &&
					!strings.Contains(strings.ToLower(a.ID), q) &&
					!strings.Contains(strings.ToLower(a.Endpoints), q) {
					continue
				}
			}
			out = append(out, a)
		}
		return out
	}, slices.Equal)

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(0)).Children(func() {
		// Pinned profile tabs, batch actions & filter toolbar.
		ui.Show(func() bool { return len(w.state.Get().Profiles) > 0 }, func() {
			ui.Column().Style(
				style.Width(style.Fill),
				style.PaddingTop(18),
				style.PaddingX(24),
				style.PaddingBottom(12),
				style.Gap(10),
				style.NoShrink(true),
			).Children(func() {
				ui.Row().Style(
					style.Width(style.Fill),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Gap(10),
					style.Wrap(true),
				).Children(func() {
					ui.Box().Style(style.Grow(1), style.MinWidth(180)).Children(func() {
						kit.Tabs(w.appsTabID, func() []kit.TabItem {
							profiles := w.state.Get().Profiles
							items := make([]kit.TabItem, 0, len(profiles))
							for _, p := range profiles {
								badge := ""
								if n := countUniqueApps(p.Resources); n > 0 {
									badge = strconv.Itoa(n)
								} else if p.Status == app.Online {
									badge = "在线"
								}
								items = append(items, kit.TabItem{
									ID:    p.ID,
									Label: p.Name,
									Badge: badge,
								})
							}
							return items
						}, kit.WithKey("apps-profile-tabs"), kit.WithAriaLabel("接入点标签页"))
					})

					ui.Show(func() bool { return appStats.Get().total > 0 }, func() {
						ui.Row().Style(style.Align(style.Center), style.Gap(8), style.NoShrink(true)).Children(func() {
							kit.StatusBadge(func() string {
								s := appStats.Get()
								return fmt.Sprintf("已启用 %d / %d", s.enabled, s.total)
							}, kit.ToneAccent)
							kit.Button("全部启用",
								kit.WithVariant(kit.ButtonSoftAccent),
								kit.WithSize(kit.SizeSM),
								kit.WithKey("btn-apps-enable-all"),
								kit.WithDisabled(func() bool {
									s := appStats.Get()
									return w.busy.Get() || s.enabled == s.total
								}),
								kit.WithOnClick(func() {
									tabID := w.appsTabID.Peek()
									w.run(func() error { return w.service.SetAllEnabled(tabID, true) }, func() {
										kit.ToastSuccess(c, "已全部启用应用")
									})
								}),
							)
							kit.Button("全部停用",
								kit.WithVariant(kit.ButtonSecondary),
								kit.WithSize(kit.SizeSM),
								kit.WithKey("btn-apps-disable-all"),
								kit.WithDisabled(func() bool {
									s := appStats.Get()
									return w.busy.Get() || s.enabled == 0
								}),
								kit.WithOnClick(func() {
									tabID := w.appsTabID.Peek()
									w.run(func() error { return w.service.SetAllEnabled(tabID, false) }, func() {
										kit.ToastInfo(c, "已全部停用应用")
									})
								}),
							)
						})
					})
				})

				ui.Show(func() bool { return appStats.Get().total > 0 }, func() {
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10), style.Wrap(true)).Children(func() {
						ui.Box().Style(style.Grow(1), style.MinWidth(180)).Children(func() {
							kit.TextField(w.appsSearch,
								kit.WithLeadingIcon(kit.IconSearch),
								kit.WithPlaceholder("搜索应用名称、域名或 IP…"),
								kit.WithKey("input-apps-search"),
								kit.WithAriaLabel("搜索应用"),
								kit.WithInputRef(&w.appsSearchEl),
								kit.WithInputSize(kit.SizeSM),
								kit.WithFullWidth(),
							)
						})
						renderFilterPills(w.appsFilter, appFilterOptions)
					})
				})
			})
			ui.Divider()
		})

		// Bounded list container (virtualized ui.List must not sit inside ScrollView).
		ui.Column().Style(
			style.Width(style.Fill),
			style.Grow(1),
			style.MinHeight(0),
			style.PaddingTop(func() float32 {
				if len(w.state.Get().Profiles) == 0 {
					return 18
				}
				return 14
			}),
			style.PaddingX(24),
			style.PaddingBottom(16),
		).Children(func() {
			ui.DynamicOn(func() string {
				st := w.state.Get()
				if len(st.Profiles) == 0 {
					return "no-profiles"
				}
				tabID := w.appsTabID.Get()
				p := lookup(st, tabID)
				if p.ID == "" {
					return "no-profiles"
				}
				if len(p.Resources) == 0 {
					return "empty:" + p.ID + ":" + string(p.Status)
				}
				return "list:" + p.ID
			}, func(mode string) {
				if mode == "no-profiles" {
					kit.EmptyState(
						kit.IconApps,
						"暂无接入点",
						"请先在首页添加并登录接入点，登录后网关发布的应用将展示在这里。",
						func() {
							kit.Button("前往首页",
								kit.WithVariant(kit.ButtonPrimary),
								kit.WithOnClick(func() { w.activePage.Set(PageHome) }),
							)
						},
					)
					return
				}

				if strings.HasPrefix(mode, "empty:") {
					tabID := w.appsTabID.Peek()
					p := lookup(w.state.Peek(), tabID)
					if p.Status == app.Online {
						kit.EmptyState(
							kit.IconApps,
							"暂无可用应用",
							"当前网关未向「"+p.Name+"」发布任何内网应用资源。",
							nil,
						)
					} else {
						kit.EmptyState(
							kit.IconApps,
							"接入点未连接",
							"登录「"+p.Name+"」后即可查看并控制该接入点发布的应用。",
							func() {
								kit.Button("立即登录",
									kit.WithVariant(kit.ButtonPrimary),
									kit.WithIcon(kit.IconPower),
									kit.WithDisabled(w.busy),
									kit.WithOnClick(func() { w.startConnect(p.ID) }),
								)
							},
						)
					}
					return
				}

				tabID := w.appsTabID.Peek()
				ui.Show(func() bool { return len(filteredApps.Get()) == 0 }, func() {
					kit.EmptyState(
						kit.IconSearch,
						"未找到匹配的应用",
						"尝试更换搜索关键字或切换应用状态筛选条件。",
						func() {
							kit.Button("清除筛选",
								kit.WithVariant(kit.ButtonSecondary),
								kit.WithKey("btn-clear-apps-filter"),
								kit.WithOnClick(func() {
									w.appsSearch.Set("")
									w.appsFilter.Set("all")
								}),
							)
						},
					)
				})

				ui.Show(func() bool { return len(filteredApps.Get()) > 0 }, func() {
					ui.List(filteredApps, func(a appSummary) string { return a.ID }, func(a appSummary, _ ui.ListRow) {
						ui.Box().Style(style.Width(style.Fill), style.PaddingBottom(10)).Children(func() {
							card := kit.Card(func() {
								ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
									ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
										ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8), style.Wrap(true)).Children(func() {
											ui.Text(a.Name).Style(kit.TextSection, style.MaxWidth(style.Fill))
											if a.Name != a.ID {
												kit.Badge(a.ID, kit.ToneNeutral)
											}
										})
										ui.Text(a.Endpoints).Style(kit.TextMuted, style.MaxWidth(style.Fill))
									})

									kit.ControlledSwitch(
										func() bool { return !a.Disabled },
										w.busy.Get,
										func() {
											enable := a.Disabled
											w.run(func() error { return w.service.SetEnabled(tabID, a.ID, enable) }, nil)
										},
										"",
										"app-switch-"+a.ID,
										kit.WithAriaLabel(a.Name),
									)
								})
							},
								style.Padding(12, 16),
								style.Hover(style.BorderColor(kit.Tokens.BorderStrong), style.Background(kit.Tokens.SubCardHover)),
								kit.HoverTransition,
							)
							card.Key("app-card-" + a.ID)
						})
					}).
						EstimatedRowHeight(74).
						Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0)).
						RowStyle(style.Radius(0))
				})
			})
		})
	})
}
