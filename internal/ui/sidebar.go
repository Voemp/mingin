package workspace

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"nelan/internal/ui/kit"
)

const (
	sidebarExpandedWidth  float32 = 212
	sidebarCollapsedWidth float32 = 68
)

var (
	sidebarTransition = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: kit.DurTab, Ease: kit.EaseInOut},
		Width:     true,
	})

	navItemBaseStyle = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Justify(style.Start),
		style.Width(style.Fill),
		style.MinWidth(0),
		style.Height(40),
		style.PaddingLeft(12),
		style.PaddingRight(0),
		style.Gap(13),
		style.Radius(10),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.Overflow(style.Clip),
		style.NoShrink(true),
		style.Cursor(style.CursorPointer),
		style.TextColor(kit.Tokens.TextSecondary),
		style.Hover(
			style.Background(kit.Tokens.SidebarHoverBg),
			style.TextColor(kit.Tokens.TextPrimary),
		),
		style.Checked(
			style.Background(kit.Tokens.SidebarActiveBg),
			style.TextColor(kit.Tokens.AccentFg),
			style.FontWeight(style.Semibold),
		),
		kit.HoverTransition,
	)
)

func (w *workspace) renderSidebar() {
	ui.Column().Key("sidebar").Label("sidebar").Style(
		style.Width(func() float32 {
			if w.sidebarCollapsed.Get() {
				return sidebarCollapsedWidth
			}
			return sidebarExpandedWidth
		}),
		style.Height(style.Fill),
		style.PaddingTop(0),
		style.PaddingBottom(12),
		style.PaddingX(12),
		style.Gap(12),
		style.Align(style.Start),
		style.NoShrink(true),
		style.Overflow(style.Clip),
		style.ZIndex(0),
		sidebarTransition,
	).Children(func() {
		// Brand header: Height(57) aligns horizontally with FloatingMainCard's 1px top border + 56px pageHeader.
		// Logo stays motionless while wordmark slides behind content.
		ui.Row().DragWindow().Style(
			style.Width(style.Fill),
			style.Height(57),
			style.Align(style.Center),
			style.Overflow(style.Clip),
			style.NoShrink(true),
		).Children(func() {
			ui.Row().Style(
				style.Width(188),
				style.Height(57),
				style.Align(style.Center),
				style.NoShrink(true),
			).Children(func() {
				ui.Box().
					Key("sidebar-logo").
					Label("sidebar-logo").
					Style(
						style.Size(44, 40),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.NoShrink(true),
					).
					Children(func() {
						ui.Image(logoBitmap).
							Key("sidebar-logo-image").
							Label("sidebar-logo-image").
							Style(style.Size(30, 30), style.Radius(8), style.NoShrink(true))
					})

				ui.Box().Style(style.Width(3), style.NoShrink(true))

				ui.Icon(wordmarkSVG).Key("sidebar-wordmark").Style(
					style.Width(78),
					style.Height(26),
					style.TextColor(kit.Tokens.TextPrimary),
					style.NoShrink(true),
				).Label("nelan")
			})
		})

		// Primary top navigation items.
		ui.Column().Style(
			style.Width(style.Fill),
			style.Gap(5),
		).Children(func() {
			w.navItem(PageHome, "首页", kit.IconHome, "nav-home")
			w.navItem(PageApps, "应用", kit.IconApps, "nav-apps")
			w.navItem(PageOverride, "覆写", kit.IconCode, "nav-override")
			w.navItem(PageLogs, "日志", kit.IconLogs, "nav-logs")
		})

		ui.Box().Style(style.Grow(1))

		// Bottom collapse toggle and settings navigation item.
		ui.Column().Style(
			style.Width(style.Fill),
			style.Gap(5),
		).Children(func() {
			ui.ButtonBase().
				Key("sidebar-toggle").
				Label(func() string {
					if w.sidebarCollapsed.Get() {
						return "展开侧边栏"
					}
					return "收起侧边栏"
				}).
				BaseStyle(navItemBaseStyle).
				OnClick(func() {
					w.sidebarCollapsed.Set(!w.sidebarCollapsed.Peek())
				}).
				Children(func() {
					ui.Box().
						Key("sidebar-toggle-icon").
						Label("sidebar-toggle-icon").
						Style(
							style.Size(18, 18),
							style.Align(style.Center),
							style.Justify(style.Center),
							style.NoShrink(true),
						).
						Children(func() {
							ui.DynamicOn(w.sidebarCollapsed.Get, func(collapsed bool) {
								if collapsed {
									kit.Icon(kit.IconSidebarExpand, 18, style.Color{})
								} else {
									kit.Icon(kit.IconSidebarCollapse, 18, style.Color{})
								}
							})
						})

					ui.Text("收起侧边栏").Style(
						style.FontSize(13.5),
						style.SingleLine(true),
						style.NoWrap(true),
						style.NoShrink(true),
					)
				})

			w.navItem(PageSettings, "设置", kit.IconSettings, "nav-settings")
		})
	})
}

func (w *workspace) navItem(id PageID, title string, icon *ui.SVG, key string) {
	isActive := func() bool { return w.activePage.Get() == id }

	el := ui.ButtonBase().
		Label(title).
		Key(key).
		Checked(isActive).
		BaseStyle(navItemBaseStyle).
		OnClick(func() { w.activePage.Set(id) })

	el.Children(func() {
		kit.Icon(icon, 18, style.Color{}).Key(key + "-icon").Label(key + "-icon")
		ui.Text(title).Style(
			style.FontSize(13.5),
			style.SingleLine(true),
			style.NoWrap(true),
			style.NoShrink(true),
		)
	})
}
