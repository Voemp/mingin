package kit

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TabItem describes a single tab in Tabs.
type TabItem struct {
	ID       string
	Label    string
	Badge    string
	Disabled bool
}

// TabsOption configures Tabs.
type TabsOption interface {
	isTabsOption()
}

type tabsOption struct {
	fn func(*tabsConfig)
}

func (tabsOption) isTabsOption() {}

type tabsConfig struct {
	common commonConfig
	size   ButtonSize
}

// WithTabSize sets the size scale of the Tabs bar.
func WithTabSize(s ButtonSize) TabsOption {
	return tabsOption{fn: func(c *tabsConfig) { c.size = s }}
}

func tabMetrics(sz ButtonSize) (trackPad, radius, pillRadius float32, tabAttr style.Attr) {
	switch sz {
	case SizeSM:
		return 3, 9, 7, style.Of(style.Padding(5, 10), style.Radius(7), style.FontSize(12.5), style.Gap(5))
	case SizeLG:
		return 4, 12, 9, style.Of(style.Padding(9, 16), style.Radius(9), style.FontSize(14), style.Gap(7))
	default:
		return 3, 10, 8, style.Of(style.Padding(7, 13), style.Radius(8), style.FontSize(13.5), style.Gap(6))
	}
}

// Tabs renders a horizontal pill tab bar with an animated sliding active
// indicator (200ms EaseInOut) painted cleanly behind the tab items.
// Dynamic additions, removals, and renames in items() are handled safely.
func Tabs(selected *ui.Signal[string], items func() []TabItem, opts ...TabsOption) ui.Element {
	cfg := tabsConfig{size: SizeMD}
	for _, opt := range opts {
		switch o := opt.(type) {
		case CommonOption:
			if o.fn != nil {
				o.fn(&cfg.common)
			}
		case tabsOption:
			if o.fn != nil {
				o.fn(&cfg)
			}
		}
	}

	trackPad, trackRadius, pillRadius, tabSizeAttr := tabMetrics(cfg.size)
	tabEls := map[string]ui.Element{}
	tw := newRectTween(DurTab, EaseInOut)

	scroller := ui.Row().BaseStyle(
		style.Overflow(style.Scroll),
		style.MaxWidth(style.Fill),
		style.NoShrink(true),
	).ScrollbarAxes(true, false).Scrollbars(false)

	if cfg.common.key != nil {
		scroller.Key(cfg.common.key)
	}
	if cfg.common.applyAria != nil {
		cfg.common.applyAria(scroller)
	}
	if cfg.common.fullWidth {
		scroller.Style(style.Width(style.Fill))
	}
	if len(cfg.common.extraStyles) > 0 {
		scroller.Style(cfg.common.extraStyles...)
	}

	var track ui.Element
	scroller.Children(func() {
		track = ui.Row().BaseStyle(
			style.Direction(style.Horizontal),
			style.Align(style.Center),
			style.Padding(trackPad),
			style.Gap(2),
			style.Radius(trackRadius),
			style.Background(Tokens.TabTrackBg),
			style.BorderWidth(1),
			style.BorderColor(Tokens.Border),
			style.NoShrink(true),
		).Role(ui.RoleTabList).FocusGroup(ui.Horizontal | ui.Vertical)

		if cfg.common.fullWidth {
			track.Style(style.Width(style.Fill))
		}

		// Keyboard navigation across currently mounted enabled tabs.
		track.OnKey(func(k ui.KeyEvent) bool {
			if k.Mods != 0 || items == nil {
				return false
			}
			list := ui.Untrack(items)
			if len(list) == 0 {
				return false
			}
			curID := selected.Peek()
			at := -1
			for i, it := range list {
				if it.ID == curID {
					at = i
					break
				}
			}
			step := func(start, dir int) bool {
				n := len(list)
				for k := range n {
					idx := ((start+k*dir)%n + n) % n
					it := list[idx]
					if !it.Disabled {
						selected.Set(it.ID)
						if el, ok := tabEls[it.ID]; ok && el.Valid() {
							el.Focus()
						}
						return true
					}
				}
				return false
			}
			switch k.Key {
			case ui.KeyRight, ui.KeyDown:
				if at < 0 {
					return step(0, 1)
				}
				return step(at+1, 1)
			case ui.KeyLeft, ui.KeyUp:
				if at < 0 {
					return step(len(list)-1, -1)
				}
				return step(at-1, -1)
			case ui.KeyHome:
				return step(0, 1)
			case ui.KeyEnd:
				return step(len(list)-1, -1)
			default:
				return false
			}
		})

		// Paint the sliding active pill behind the tab buttons.
		// Only reads Peek() and LayoutBounds() — zero signals subscribed here.
		track.Draw(func(p *ui.Painter, r ui.Rect) {
			activeID := selected.Peek()
			el, ok := tabEls[activeID]
			if !ok || !el.Valid() {
				return
			}
			tb := el.LayoutBounds()
			cb := track.LayoutBounds()
			if tb.W <= 0 || tb.H <= 0 {
				return
			}
			target := ui.Rect{
				X: tb.X - cb.X,
				Y: tb.Y - cb.Y,
				W: tb.W,
				H: tb.H,
			}
			pill := tw.Step(p, target)
			drawRect := ui.Rect{
				X: r.X + pill.X,
				Y: r.Y + pill.Y,
				W: pill.W,
				H: pill.H,
			}
			p.Shadow(drawRect, pillRadius, 0, 1, 3, 0, style.RGBA(0, 0, 0, 0.08))
			p.Fill(drawRect, Tokens.TabPillBg, pillRadius)
			p.Border(drawRect, Tokens.Border, 1, pillRadius)
		})

		ui.Effect(func() {
			selected.Get()
			if items != nil {
				items()
			}
			track.Repaint()
		})

		track.Children(func() {
			ui.For(items, func(it TabItem) string { return it.ID }, func(it TabItem) {
				isSel := func() bool { return selected.Get() == it.ID }
				tab := ui.ButtonBase().
					Role(ui.RoleTab).
					Label(it.Label).
					Disabled(it.Disabled).
					Checked(isSel).
					AccessSelected(isSel).
					BaseStyle(
						style.Direction(style.Horizontal),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.NoShrink(true),
						style.Cursor(style.CursorPointer),
						style.TextColor(Tokens.TextMuted),
						style.Hover(style.TextColor(Tokens.TextPrimary)),
						style.Checked(style.TextColor(Tokens.TextPrimary), style.FontWeight(style.Semibold)),
						style.Disabled(style.Cursor(style.CursorDefault)),
						tabSizeAttr,
						HoverTransition,
					)

				if cfg.common.fullWidth {
					tab.Style(style.Grow(1), style.Width(0))
				}

				tab.OnClick(func() {
					if !it.Disabled {
						selected.Set(it.ID)
					}
				})

				tabEls[it.ID] = tab
				ui.OnCleanup(func() {
					if cur, ok := tabEls[it.ID]; ok && cur.ID() == tab.ID() {
						delete(tabEls, it.ID)
					}
				})

				tab.Children(func() {
					ui.ZStack().Children(func() {
						// Reserve the Semibold label box so bolding the selected tab never shifts widths.
						ui.Text(it.Label).
							AccessHidden(true).
							Style(
								style.FontWeight(style.Semibold),
								style.SingleLine(true),
								style.NoWrap(true),
								style.Invisible(true),
							)
						ui.Text(it.Label).Style(style.SingleLine(true), style.NoWrap(true))
					})
					if it.Badge != "" {
						ui.Box().BaseStyle(
							style.Padding(1, 6),
							style.Radius(999),
							style.Background(Tokens.ControlHover),
							style.TextColor(Tokens.TextMuted),
						).Style(
							style.When(isSel, style.Background(Tokens.AccentSoft), style.TextColor(Tokens.AccentFg)),
						).Children(func() {
							ui.Text(it.Badge).Style(style.FontSize(11), style.FontWeight(style.Medium), style.SingleLine(true))
						})
					}
				})
			})
		})
	})

	return scroller
}
