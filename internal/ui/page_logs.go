package workspace

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"nelan/internal/app"
	"nelan/internal/ui/kit"
)

var logLevelFilterOptions = []filterOption{
	{id: "", label: "全部", key: "filter-logs-all"},
	{id: string(app.LogInfo), label: "INFO", key: "filter-logs-info"},
	{id: string(app.LogWarn), label: "WARN", key: "filter-logs-warn"},
	{id: string(app.LogError), label: "ERROR", key: "filter-logs-error"},
}

func logLevelColors(level app.LogLevel) (fg, bg style.Color) {
	switch level {
	case app.LogWarn:
		return kit.Tokens.Warning, kit.Tokens.WarningSoft
	case app.LogError:
		return kit.Tokens.Danger, kit.Tokens.DangerSoft
	default:
		return kit.Tokens.Info, kit.Tokens.InfoSoft
	}
}

func (w *workspace) renderLogsPage() {
	c := ui.Current()

	filteredLogs := ui.NewMemoFunc(func() []app.LogEntry {
		entries := w.logs.Get()
		if len(entries) == 0 {
			return nil
		}
		level := w.logsLevel.Get()
		q := strings.ToLower(strings.TrimSpace(w.logsSearch.Get()))
		if level == "" && q == "" {
			return entries
		}
		out := make([]app.LogEntry, 0, len(entries))
		for _, e := range entries {
			if level != "" && string(e.Level) != level {
				continue
			}
			if q != "" && !strings.Contains(strings.ToLower(e.Message), q) && !strings.Contains(strings.ToLower(string(e.Level)), q) {
				continue
			}
			out = append(out, e)
		}
		return out
	}, slices.Equal)

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(0)).Children(func() {
		// Compact filter toolbar: level pills + keyword search
		ui.Row().Style(
			style.Width(style.Fill),
			style.PaddingTop(18),
			style.PaddingX(24),
			style.PaddingBottom(12),
			style.Align(style.Center),
			style.Gap(10),
			style.Wrap(true),
			style.NoShrink(true),
		).Children(func() {
			renderFilterPills(w.logsLevel, logLevelFilterOptions)
			ui.Box().Style(style.Grow(1), style.MinWidth(160)).Children(func() {
				kit.TextField(w.logsSearch,
					kit.WithLeadingIcon(kit.IconSearch),
					kit.WithPlaceholder("筛选日志关键字…"),
					kit.WithKey("input-logs-search"),
					kit.WithAriaLabel("筛选日志"),
					kit.WithInputRef(&w.logsSearchEl),
					kit.WithInputSize(kit.SizeSM),
					kit.WithFullWidth(),
				)
			})
		})

		// Sleek bordered virtualized log surface
		ui.Box().Style(
			style.Width(style.Fill),
			style.Grow(1),
			style.MinHeight(0),
			style.PaddingX(24),
			style.PaddingBottom(20),
		).Children(func() {
			ui.Column().Style(
				style.Width(style.Fill),
				style.Height(style.Fill),
				style.Radius(12),
				style.Background(kit.Tokens.SubCardBg),
				style.BorderWidth(1),
				style.BorderColor(kit.Tokens.Border),
				style.Padding(0),
				style.Gap(0),
				style.Overflow(style.Clip),
			).Children(func() {
				ui.Row().Style(
					style.Width(style.Fill),
					style.Padding(8, 12),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Gap(10),
					style.Wrap(true),
					style.NoShrink(true),
				).Children(func() {
					kit.Badge(func() string {
						total := len(w.logs.Get())
						shown := len(filteredLogs.Get())
						if w.logsLevel.Get() == "" && strings.TrimSpace(w.logsSearch.Get()) == "" {
							return fmt.Sprintf("%d 条", total)
						}
						return fmt.Sprintf("%d / %d 条", shown, total)
					}, kit.ToneAccent, style.FontFeatures("tnum"))

					ui.Row().Style(style.Align(style.Center), style.Gap(8), style.NoShrink(true)).Children(func() {
						kit.Switch(w.autoScrollLogs, "自动滚动", kit.WithKey("switch-auto-scroll"))

						renderCopyButton(
							"btn-copy-logs",
							"复制全部",
							func() bool { return len(w.logs.Get()) == 0 },
							func() (string, string) {
								return w.service.Logs().FormatAll(), "已复制全部日志"
							},
						)

						kit.Button("清空",
							kit.WithVariant(kit.ButtonSecondary),
							kit.WithSize(kit.SizeSM),
							kit.WithIcon(kit.IconTrash),
							kit.WithKey("btn-clear-logs"),
							kit.WithDisabled(func() bool { return len(w.logs.Get()) == 0 }),
							kit.WithOnClick(func() {
								w.service.Logs().Clear()
								kit.ToastInfo(c, "日志已清空")
							}),
						)
					})
				})
				ui.Divider()

				ui.Box().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0)).Children(func() {
					ui.Show(func() bool { return len(w.logs.Get()) == 0 }, func() {
						kit.EmptyState(
							kit.IconTerminal,
							"暂无运行日志",
							"接入点登录、健康检查、代理与 TUN 事件将实时显示在这里。",
							nil,
						)
					})

					ui.Show(func() bool { return len(w.logs.Get()) > 0 && len(filteredLogs.Get()) == 0 }, func() {
						kit.EmptyState(
							kit.IconSearch,
							"没有匹配的日志",
							"尝试调整日志级别或清空关键字筛选。",
							func() {
								kit.Button("清除筛选",
									kit.WithVariant(kit.ButtonSecondary),
									kit.WithKey("btn-clear-logs-filter"),
									kit.WithOnClick(func() {
										w.logsLevel.Set("")
										w.logsSearch.Set("")
									}),
								)
							},
						)
					})

					ui.Show(func() bool { return len(filteredLogs.Get()) > 0 }, func() {
						logList := ui.List(filteredLogs, func(e app.LogEntry) uint64 { return e.ID }, func(e app.LogEntry, _ ui.ListRow) {
							fg, bg := logLevelColors(e.Level)
							ui.Row().Style(
								style.Width(style.Fill),
								style.Align(style.Start),
								style.Gap(10),
								style.Padding(5, 8),
								style.Radius(7),
								style.Hover(style.Background(kit.Tokens.SubCardHover)),
							).Children(func() {
								ui.Text(e.Time.Format("15:04:05")).Style(
									style.FontSize(12),
									style.FontFeatures("tnum"),
									style.TextColor(kit.Tokens.TextMuted),
									style.PaddingTop(3),
									style.NoShrink(true),
								)
								ui.Box().Style(
									style.MinWidth(52),
									style.Height(22),
									style.Padding(0, 8),
									style.Radius(6),
									style.Align(style.Center),
									style.Justify(style.Center),
									style.Background(bg),
									style.BorderWidth(1),
									style.BorderColor(fg.Alpha(0.22)),
									style.NoShrink(true),
								).Children(func() {
									ui.Text(string(e.Level)).Style(
										style.FontSize(11),
										style.FontWeight(style.Semibold),
										style.TextColor(fg),
										style.SingleLine(true),
									)
								})
								ui.Text(e.Message).Style(
									style.FontSize(12.5),
									style.TextColor(kit.Tokens.TextPrimary),
									style.PaddingTop(2),
									style.Grow(1),
									style.MinWidth(0),
								)
							})
						}).
							EstimatedRowHeight(32).
							FollowEnd().
							Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(10)).
							RowStyle(style.Radius(7))

						ui.Effect(func() {
							count := len(filteredLogs.Get())
							scroll := w.autoScrollLogs.Get()
							if count == 0 {
								return
							}
							if scroll {
								logList.ScrollToEnd()
							} else {
								logList.HoldPlace()
							}
						})
					})
				})
			})
		})
	})
}
