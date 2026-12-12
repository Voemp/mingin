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
		style.Width(style.Fill),
		style.Height(40),
		style.PaddingX(12),
		style.Gap(10),
		style.Radius(10),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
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
	ui.Column().Style(
		style.Width(func() float32 {
			if w.sidebarCollapsed.Get() {
				return sidebarCollapsedWidth
			}
			return sidebarExpandedWidth
		}),
		style.Height(style.Fill),
		style.PaddingTop(18),
		style.PaddingBottom(16),
		style.PaddingX(12),
		style.Gap(18),
		style.NoShrink(true),
		sidebarTransition,
	).Children(func() {
		// Brand header & collapse/expand toggle.
		ui.Column().Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
			ui.Show(func() bool { return !w.sidebarCollapsed.Get() }, func() {
				ui.Row().Style(
					style.Width(style.Fill),
					style.Align(style.Center),
					style.Gap(10),
					style.PaddingX(4),
				).Children(func() {
					ui.Image(logoBitmap).Style(style.Size(30, 30), style.Radius(8), style.NoShrink(true))
					ui.Icon(wordmarkSVG).Style(
						style.Width(78),
						style.Height(26),
						style.TextColor(kit.Tokens.TextPrimary),
						style.NoShrink(true),
					).Label("nelan")
					ui.Box().Style(style.Grow(1))
					kit.IconButton(kit.IconSidebarCollapse, "收起侧边栏",
						kit.WithSize(kit.SizeSM),
						kit.WithKey("sidebar-toggle"),
						kit.WithOnClick(func() { w.sidebarCollapsed.Set(true) }),
					)
				})
			})
			ui.Show(w.sidebarCollapsed, func() {
				ui.Column().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(10)).Children(func() {
					ui.Box().Style(
						style.Size(30, 30),
						style.Align(style.Center),
						style.Justify(style.Center),
					).Children(func() {
						ui.Image(logoBitmap).Style(style.Size(30, 30), style.Radius(8), style.NoShrink(true))
					})
					kit.IconButton(kit.IconSidebarExpand, "展开侧边栏",
						kit.WithSize(kit.SizeSM),
						kit.WithKey("sidebar-toggle"),
						kit.WithOnClick(func() { w.sidebarCollapsed.Set(false) }),
					)
				})
			})
		})

		// Primary top navigation items.
		ui.Column().Style(
			style.Width(style.Fill),
			style.Gap(5),
			style.When(w.sidebarCollapsed, style.Align(style.Center)),
		).Children(func() {
			w.navItem(PageHome, "首页", kit.IconHome, "nav-home")
			w.navItem(PageApps, "应用", kit.IconApps, "nav-apps")
			w.navItem(PageOverride, "覆写", kit.IconCode, "nav-override")
			w.navItem(PageLogs, "日志", kit.IconLogs, "nav-logs")
		})

		ui.Box().Style(style.Grow(1))

		// Bottom settings navigation item.
		ui.Column().Style(
			style.Width(style.Fill),
			style.Gap(5),
			style.When(w.sidebarCollapsed, style.Align(style.Center)),
		).Children(func() {
			w.navItem(PageSettings, "设置", kit.IconSettings, "nav-settings")
		})
	})
}

func (w *workspace) navItem(id PageID, title string, icon *ui.SVG, key string) {
	isActive := func() bool { return w.activePage.Get() == id }
	isCollapsed := w.sidebarCollapsed.Get

	el := ui.ButtonBase().
		Label(title).
		Key(key).
		Checked(isActive).
		BaseStyle(navItemBaseStyle).
		Style(
			style.When(isCollapsed, style.Justify(style.Center), style.PaddingX(0), style.Width(40), style.Height(40), style.Radius(10)),
		).
		OnClick(func() { w.activePage.Set(id) })

	el.Children(func() {
		kit.Icon(icon, 18, style.Color{})
		ui.Show(func() bool { return !isCollapsed() }, func() {
			ui.Text(title).Style(
				style.FontSize(13.5),
				style.SingleLine(true),
				style.NoWrap(true),
			)
		})
	})
}
