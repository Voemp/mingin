package workspace

import (
	"fmt"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"nelan/internal/app"
	"nelan/internal/routing"
	"nelan/internal/ui/kit"
)

var (
	heroArchBackPath = ui.MustParsePath(
		"M 30 84 L 30 42 A 28 28 0 0 1 86 42 L 86 84 L 76 84 L 76 42 A 18 18 0 0 0 40 42 L 40 84 Z",
	)
	heroPortalHighlightPath = ui.MustParsePath(
		"M 35 87 L 35 50 A 14 14 0 0 1 63 50 L 63 87 Z",
	)
	heroArchFrontPath = ui.MustParsePath(
		"M 14 92 L 14 48 A 28 28 0 0 1 70 48 L 70 92 L 60 92 L 60 48 A 18 18 0 0 0 24 48 L 24 92 Z",
	)
)

func (w *workspace) renderHomePage() {
	heroTone := func() kit.StatusTone {
		st := w.state.Get()
		if countOnline(st) > 0 {
			return kit.ToneSuccess
		}
		for _, p := range st.Profiles {
			if p.Status == app.Connecting {
				return kit.ToneWarning
			}
		}
		return kit.ToneNeutral
	}

	heroPulse := func() bool {
		t := heroTone()
		return t == kit.ToneSuccess || t == kit.ToneWarning
	}

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(0)).Children(func() {
		// Pinned 3-zone Asymmetric Bento Control Deck (never scrolls).
		ui.Column().Style(
			style.Width(style.Fill),
			style.PaddingTop(18),
			style.PaddingX(24),
			style.PaddingBottom(14),
			style.Gap(10),
			style.NoShrink(true),
		).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Stretch)).Children(func() {
				// Left Hero Status Card (Roxy Migurdia Blue gradient + translucent double-archway portal watermark).
				heroCard := ui.Column().Style(
					style.Grow(1),
					style.Basis(0),
					style.MinWidth(0),
					style.Padding(13, 16),
					style.Gap(6),
					style.Justify(style.SpaceBetween),
					style.Radius(14),
					ui.GradientFill(kit.HeroGradient),
					style.BorderWidth(1),
					style.BorderColor(style.RGBA(255, 255, 255, 0.18)),
					style.Shadow(kit.CardShadow),
					style.Overflow(style.Clip),
				)
				heroCard.Draw(func(p *ui.Painter, r ui.Rect) {
					p.Clip(r, 14, func() {
						const markScale = 1.24
						tx := r.X + r.W - 100*markScale + 14
						ty := r.Y + r.H - 100*markScale + 18
						p.Transform(ui.Scaling(markScale, markScale).Then(ui.Translation(tx, ty)), func() {
							p.FillPath(heroArchBackPath, style.RGBA(255, 255, 255, 0.07))
							p.FillPath(heroPortalHighlightPath, style.RGBA(255, 255, 255, 0.06))
							p.FillPath(heroArchFrontPath, style.RGBA(255, 255, 255, 0.11))
						})
					})
				})
				heroCard.Children(func() {
					// Top row: frosted live status pill + subtle caption
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
						ui.Row().Style(
							style.Align(style.Center),
							style.Justify(style.Center),
							style.Gap(6),
							style.Height(22),
							style.Padding(0, 9),
							style.Radius(999),
							style.Background(style.RGBA(255, 255, 255, 0.16)),
							style.BorderWidth(1),
							style.BorderColor(style.RGBA(255, 255, 255, 0.20)),
							style.NoShrink(true),
						).Children(func() {
							kit.LiveDot(heroTone, heroPulse)
							ui.Text(func() string {
								switch heroTone() {
								case kit.ToneSuccess:
									return "在线运行"
								case kit.ToneWarning:
									return "正在连接"
								default:
									return "待机"
								}
							}).Style(
								style.FontSize(11),
								style.FontWeight(style.Medium),
								style.TextColor(style.Hex("#FFFFFF")),
								style.SingleLine(true),
								style.NoWrap(true),
							)
						})

						ui.Text("运行状态").Style(
							style.FontSize(11.5),
							style.FontWeight(style.Medium),
							style.TextColor(style.RGBA(255, 255, 255, 0.78)),
							style.SingleLine(true),
						)
					})

					// Middle hero metric
					ui.Text(func() string {
						st := w.state.Get()
						return fmt.Sprintf("%d / %d 在线", countOnline(st), len(st.Profiles))
					}).Style(
						style.FontSize(25),
						style.FontWeight(style.Bold),
						style.TextColor(style.Hex("#FFFFFF")),
						style.LetterSpacing(-0.5),
						style.FontFeatures("tnum"),
						style.SingleLine(true),
					)

					// Bottom summary line
					ui.Text(func() string {
						st := w.stats.Get()
						if st.ActiveFlows > 0 || st.RxBytes+st.TxBytes > 0 {
							return fmt.Sprintf("%d 活跃连接 · ↑ %s  ↓ %s", st.ActiveFlows, app.FormatBytes(st.TxBytes), app.FormatBytes(st.RxBytes))
						}
						return homeSummaryLine(w.state.Get())
					}).Style(
						style.FontSize(12),
						style.FontFeatures("tnum"),
						style.TextColor(style.RGBA(255, 255, 255, 0.86)),
						style.MaxLines(2),
					)
				})

				// Right Column: SOCKS5 Entry card + 2 equal tactile Switch cards.
				const homeIconTileSize float32 = 34
				ui.Column().Style(style.Grow(2.65), style.Basis(0), style.MinWidth(0), style.Gap(10)).Children(func() {
					// Top Card: Unified SOCKS5 Entry
					kit.Card(func() {
						ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10)).Children(func() {
							kit.IconTileDynamic(kit.IconServer, func() kit.StatusTone {
								if w.socksErr.Get() != "" {
									return kit.ToneDanger
								}
								if w.socksEnabled.Get() && w.socksAddr.Get() != "" {
									return kit.ToneAccent
								}
								return kit.ToneNeutral
							}, homeIconTileSize).Key("home-socks-icon").Label("home-socks-icon")

							ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
								ui.Text("统一入口 (SOCKS5)").Style(kit.TextSection)
								ui.Text(func() string {
									if errMsg := w.socksErr.Get(); errMsg != "" {
										return "监听失败：" + errMsg
									}
									if !w.socksEnabled.Get() || w.socksAddr.Get() == "" {
										return "已关闭"
									}
									return "socks5://" + w.socksAddr.Get()
								}).Style(
									style.FontSize(12.5),
									style.TextColor(kit.Tokens.TextMuted),
									style.FontFeatures("tnum"),
									style.SingleLine(true),
									style.When(func() bool { return w.socksErr.Get() != "" }, style.TextColor(kit.Tokens.Danger)),
								)
							})

							renderCopyButton(
								"btn-copy-socks",
								"复制",
								func() bool { return !w.socksEnabled.Get() || w.socksAddr.Get() == "" },
								func() (string, string) {
									addr := w.socksAddr.Peek()
									if addr == "" {
										return "", ""
									}
									return "socks5://" + addr, "已复制统一入口地址"
								},
							)
						})
					},
						style.Padding(12, 14),
						style.Justify(style.Center),
						style.Hover(style.BorderColor(kit.Tokens.BorderStrong), style.Background(kit.Tokens.SubCardHover)),
						kit.HoverTransition,
					)

					// Bottom Row: System Proxy & TUN Mode tactile switch cards
					ui.Row().Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Stretch)).Children(func() {
						kit.Card(func() {
							ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10)).Children(func() {
								kit.IconTileDynamic(kit.IconGlobe, func() kit.StatusTone {
									if w.proxyOn.Get() {
										return kit.ToneAccent
									}
									return kit.ToneNeutral
								}, homeIconTileSize).Key("home-proxy-icon").Label("home-proxy-icon")
								ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
									ui.Text("系统代理").Style(style.FontSize(13), style.FontWeight(style.Semibold), style.TextColor(kit.Tokens.TextPrimary), style.SingleLine(true))
									ui.Text(func() string {
										if w.options.Proxy == nil {
											return "不支持"
										}
										if w.proxyOn.Get() {
											return "已启用"
										}
										return "未启用"
									}).Style(
										kit.TextCaption,
										style.SingleLine(true),
										style.When(w.proxyOn.Get, style.TextColor(kit.Tokens.AccentFg)),
									)
								})
								kit.ControlledSwitch(
									w.proxyOn.Get,
									func() bool { return w.options.Proxy == nil || w.busy.Get() },
									w.toggleSystemProxy,
									"",
									"switch-proxy",
									kit.WithAriaLabel("系统代理"),
								)
							})
						},
							style.Grow(1),
							style.Basis(0),
							style.MinWidth(0),
							style.Padding(12, 14),
							style.Justify(style.Center),
							style.When(w.proxyOn.Get, style.BorderColor(kit.Tokens.AccentBorder)),
							style.Hover(style.BorderColor(kit.Tokens.BorderStrong), style.Background(kit.Tokens.SubCardHover)),
							kit.HoverTransition,
						)

						kit.Card(func() {
							ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10)).Children(func() {
								kit.IconTileDynamic(kit.IconShield, func() kit.StatusTone {
									if w.tunOn.Get() {
										return kit.ToneAccent
									}
									return kit.ToneNeutral
								}, homeIconTileSize).Key("home-tun-icon").Label("home-tun-icon")
								ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
									ui.Text("TUN 模式").Style(style.FontSize(13), style.FontWeight(style.Semibold), style.TextColor(kit.Tokens.TextPrimary), style.SingleLine(true))
									ui.Text(func() string {
										if w.options.TUN == nil {
											return "不支持"
										}
										if w.tunOn.Get() {
											return "已启用"
										}
										return "未启用"
									}).Style(
										kit.TextCaption,
										style.SingleLine(true),
										style.When(w.tunOn.Get, style.TextColor(kit.Tokens.AccentFg)),
									)
								})
								kit.ControlledSwitch(
									w.tunOn.Get,
									func() bool { return w.options.TUN == nil || w.busy.Get() },
									w.toggleTUN,
									"",
									"switch-tun",
									kit.WithAriaLabel("TUN 模式"),
								)
							})
						},
							style.Grow(1),
							style.Basis(0),
							style.MinWidth(0),
							style.Padding(12, 14),
							style.Justify(style.Center),
							style.When(w.tunOn.Get, style.BorderColor(kit.Tokens.AccentBorder)),
							style.Hover(style.BorderColor(kit.Tokens.BorderStrong), style.Background(kit.Tokens.SubCardHover)),
							kit.HoverTransition,
						)
					})
				})
			})

			ui.Show(w.tunOn, func() {
				ui.Row().Style(
					style.Width(style.Fill),
					style.Align(style.Center),
					style.Gap(8),
					style.Padding(8, 12),
					style.Radius(10),
					style.Background(kit.Tokens.InfoSoft),
					style.BorderWidth(1),
					style.BorderColor(kit.Tokens.AccentBorder),
				).Children(func() {
					kit.Icon(kit.IconShield, 14, kit.Tokens.Info)
					ui.Text("TUN 正在转发 IPv4 TCP 流量，变更应用后请重开 TUN 更新路由。").Style(
						style.FontSize(11.5),
						style.TextColor(kit.Tokens.Info),
						style.Grow(1),
						style.MinWidth(0),
					)
				})
			})

			if w.options.StartupError != "" {
				kit.Card(func() {
					ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
						kit.Icon(kit.IconAlert, 16, kit.Tokens.Warning)
						ui.Text(w.options.StartupError).Style(kit.TextCaption, style.TextColor(kit.Tokens.Warning), style.Grow(1), style.MinWidth(0))
					})
				}, style.Background(kit.Tokens.WarningSoft), style.BorderColor(kit.Tokens.Warning))
			}

			w.renderConflictBanner()
		})

		ui.Divider()

		// Pinned Profiles section header bar above the scrollable profile list.
		ui.Row().Style(
			style.Width(style.Fill),
			style.PaddingTop(14),
			style.PaddingX(24),
			style.PaddingBottom(10),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Gap(10),
			style.NoShrink(true),
		).Children(func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				ui.Text("接入点").Style(kit.TextSection)
				ui.Show(func() bool { return len(w.state.Get().Profiles) > 0 }, func() {
					kit.Badge(func() string {
						return fmt.Sprintf("%d 个", len(w.state.Get().Profiles))
					}, kit.ToneNeutral, style.FontFeatures("tnum"))
				})
			})
			kit.Button("添加接入点",
				kit.WithVariant(kit.ButtonPrimary),
				kit.WithSize(kit.SizeSM),
				kit.WithIcon(kit.IconPlus),
				kit.WithKey("btn-add-profile"),
				kit.WithOnClick(w.openNewProfileModal),
			)
		})

		// Bottom scrollable profile list.
		ui.ScrollView().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.PaddingTop(2), style.PaddingX(24), style.PaddingBottom(20)).Children(func() {
				ui.Show(func() bool { return len(w.state.Get().Profiles) == 0 }, func() {
					kit.EmptyState(
						kit.IconServer,
						"还没有配置接入点",
						"添加一个 aTrust 网关接入点，即可连接内网应用并使用统一 SOCKS5 / 系统代理 / TUN。",
						func() {
							kit.Button("添加第一个接入点",
								kit.WithVariant(kit.ButtonPrimary),
								kit.WithSize(kit.SizeMD),
								kit.WithIcon(kit.IconPlus),
								kit.WithKey("btn-empty-add-profile"),
								kit.WithOnClick(w.openNewProfileModal),
							)
						},
					)
				})

				ui.Show(func() bool { return len(w.state.Get().Profiles) > 0 }, func() {
					ui.Column().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
						ui.For(func() []string {
							profiles := w.state.Get().Profiles
							ids := make([]string, 0, len(profiles))
							for _, p := range profiles {
								ids = append(ids, p.ID)
							}
							return ids
						}, func(id string) string { return id }, func(id string) {
							w.renderProfileCard(id)
						})
					})
				})
			})
		})
	})
}

func homeSummaryLine(st app.State) string {
	if len(st.Profiles) == 0 {
		return "暂无接入点"
	}
	enabledApps := 0
	auto := 0
	seenApps := make(map[string]struct{})
	for _, p := range st.Profiles {
		if p.AutoLogin {
			auto++
		}
		if p.Status == app.Online {
			for _, r := range p.Resources {
				if p.Disabled[r.AppID] {
					continue
				}
				key := p.ID + ":" + r.AppID
				if _, ok := seenApps[key]; !ok {
					seenApps[key] = struct{}{}
					enabledApps++
				}
			}
		}
	}
	switch {
	case enabledApps > 0 && auto > 0:
		return fmt.Sprintf("%d 个已启用应用 · %d 个自动登录", enabledApps, auto)
	case enabledApps > 0:
		return fmt.Sprintf("%d 个已启用应用", enabledApps)
	case auto > 0:
		return fmt.Sprintf("%d 个启动自动登录", auto)
	default:
		return "添加并登录接入点以启用分流"
	}
}

func (w *workspace) renderConflictBanner() {
	ui.DynamicOn(func() *routing.Conflict { return w.state.Get().Conflict }, func(conflict *routing.Conflict) {
		if conflict == nil {
			return
		}
		kit.Card(func() {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
				kit.Icon(kit.IconAlert, 18, kit.Tokens.Warning)
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Text("检测到路由归属冲突").Style(kit.TextSection)
					ui.Text("目标 "+conflict.Target.Address()+" 匹配多个在线接入点，请选择归属：").Style(kit.TextCaption)
				})
				ui.Row().Style(style.Gap(8), style.NoShrink(true)).Children(func() {
					for _, cid := range formatConflictCandidates(w.state.Peek(), conflict) {
						id := cid
						kit.Button(func() string { return lookup(w.state.Get(), id).Name },
							kit.WithSize(kit.SizeSM),
							kit.WithVariant(kit.ButtonSoftAccent),
							kit.WithDisabled(w.busy),
							kit.WithOnClick(func() {
								w.run(func() error { return w.service.Choose(conflict.Target, id) }, nil)
							}),
						)
					}
				})
			})
		}, style.Background(kit.Tokens.WarningSoft), style.BorderColor(kit.Tokens.Warning))
	})
}

func (w *workspace) renderProfileCard(id string) {
	profile := func() app.ProfileState { return lookup(w.state.Get(), id) }
	profileTone := func() kit.StatusTone {
		switch profile().Status {
		case app.Online:
			return kit.ToneSuccess
		case app.Connecting:
			return kit.ToneWarning
		default:
			return kit.ToneNeutral
		}
	}

	card := kit.Card(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
			// Left profile info (MinWidth(0) prevents long names/URLs from squishing right buttons).
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(6)).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8), style.Wrap(true)).Children(func() {
					ui.Text(func() string { return profile().Name }).Style(kit.TextTitle, style.MaxWidth(style.Fill))

					kit.StatusBadgeDynamic(func() string {
						return string(profile().Status)
					}, profileTone)

					ui.Show(func() bool { return profile().AutoLogin }, func() {
						kit.Badge("启动自启", kit.ToneAccent)
					})
				})

				ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10), style.Wrap(true)).Children(func() {
					ui.Text(func() string { return profile().Gateway }).Style(kit.TextMuted, style.MaxWidth(style.Fill))
					ui.Text(func() string { return formatMethodSummary(profile().Profile) }).Style(kit.TextMuted, style.MaxWidth(style.Fill))

					ui.Show(func() bool {
						p := profile()
						return p.Status == app.Online && countUniqueApps(p.Resources) > 0
					}, func() {
						ui.ButtonBase().
							Key("btn-profile-apps-" + id).
							Label(func() string {
								return fmt.Sprintf("查看 %d 个应用", countUniqueApps(profile().Resources))
							}).
							BaseStyle(
								style.Direction(style.Horizontal),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Height(22),
								style.Padding(0, 8),
								style.Radius(999),
								style.BorderWidth(1),
								style.BorderColor(kit.Tokens.AccentBorder),
								style.Background(kit.Tokens.AccentSoft),
								style.TextColor(kit.Tokens.AccentFg),
								style.FontSize(11),
								style.FontWeight(style.Medium),
								style.Cursor(style.CursorPointer),
								style.NoShrink(true),
								style.Hover(style.Background(kit.Tokens.AccentSoftHover)),
								style.Pressed(style.Scale(0.965)),
								kit.PressTransition,
							).
							OnClick(func() {
								w.appsTabID.Set(id)
								w.activePage.Set(PageApps)
							}).
							Children(func() {
								ui.Text(func() string {
									return fmt.Sprintf("%d 个应用", countUniqueApps(profile().Resources))
								}).Style(style.FontSize(11), style.FontWeight(style.Medium), style.SingleLine(true), style.NoWrap(true))
							})
					})
				})
			})

			// Right actions (wrapped in NoShrink(true) so buttons never squish).
			ui.Box().Style(style.NoShrink(true)).Children(func() {
				ui.DynamicOn(func() string {
					p := profile()
					return fmt.Sprintf("%s:%t", p.Status, p.Pending != nil)
				}, func(_ string) {
					p := lookup(w.state.Peek(), id)
					ui.Row().Style(style.Align(style.Center), style.Gap(8), style.NoShrink(true)).Children(func() {
						switch p.Status {
						case app.Offline:
							kit.Button("登录",
								kit.WithVariant(kit.ButtonPrimary),
								kit.WithSize(kit.SizeSM),
								kit.WithIcon(kit.IconPower),
								kit.WithKey("btn-login-"+id),
								kit.WithAriaLabel("登录 "+p.Name),
								kit.WithDisabled(w.busy),
								kit.WithOnClick(func() { w.startConnect(id) }),
							)
							kit.Button("编辑",
								kit.WithVariant(kit.ButtonSecondary),
								kit.WithSize(kit.SizeSM),
								kit.WithIcon(kit.IconEdit),
								kit.WithKey("btn-edit-"+id),
								kit.WithAriaLabel("编辑 "+p.Name),
								kit.WithDisabled(w.busy),
								kit.WithOnClick(func() {
									cur := lookup(w.state.Peek(), id).Profile
									w.form.Set(&profileModalState{Profile: cur, IsNew: false})
								}),
							)
						case app.Connecting:
							if p.Pending != nil {
								kit.Button("继续验证",
									kit.WithVariant(kit.ButtonSoftAccent),
									kit.WithSize(kit.SizeSM),
									kit.WithIcon(kit.IconKey),
									kit.WithKey("btn-verify-"+id),
									kit.WithAriaLabel("继续验证 "+p.Name),
									kit.WithOnClick(func() {
										w.challengeProfileID.Set(id)
										w.challengeOpen.Set(true)
									}),
								)
							}
							kit.Button("取消登录",
								kit.WithVariant(kit.ButtonSecondary),
								kit.WithSize(kit.SizeSM),
								kit.WithKey("btn-cancel-login-"+id),
								kit.WithAriaLabel("取消登录 "+p.Name),
								kit.WithOnClick(func() {
									w.run(func() error { return w.service.Disconnect(id, false) }, nil)
								}),
							)
						case app.Online:
							kit.Button("断开",
								kit.WithVariant(kit.ButtonSecondary),
								kit.WithSize(kit.SizeSM),
								kit.WithKey("btn-disconnect-"+id),
								kit.WithAriaLabel("断开 "+p.Name),
								kit.WithDisabled(w.busy),
								kit.WithOnClick(func() {
									w.run(func() error { return w.service.Disconnect(id, false) }, nil)
								}),
							)
							kit.Button("退出登录",
								kit.WithVariant(kit.ButtonGhost),
								kit.WithSize(kit.SizeSM),
								kit.WithIcon(kit.IconLogOut),
								kit.WithKey("btn-logout-"+id),
								kit.WithAriaLabel("退出登录 "+p.Name),
								kit.WithStyle(style.BorderColor(kit.Tokens.Border)),
								kit.WithDisabled(w.busy),
								kit.WithOnClick(func() {
									w.run(func() error { return w.service.Disconnect(id, true) }, nil)
								}),
							)
						}
					})
				})
			})
		})

		ui.Show(func() bool { return profile().Problem != "" }, func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
				kit.Icon(kit.IconAlert, 14, kit.Tokens.Danger)
				ui.Text(func() string { return profile().Problem }).Style(
					kit.TextCaption,
					style.TextColor(kit.Tokens.Danger),
					style.Grow(1),
					style.MinWidth(0),
				)
			})
		})
	},
		style.Hover(style.BorderColor(kit.Tokens.BorderStrong), style.Background(kit.Tokens.SubCardHover)),
		kit.HoverTransition,
	)
	card.Key("profile-card-" + id)
}

func countUniqueApps(resources []routing.Resource) int {
	if len(resources) == 0 {
		return 0
	}
	seen := make(map[string]struct{}, len(resources))
	for _, r := range resources {
		seen[r.AppID] = struct{}{}
	}
	return len(seen)
}
