package kit

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SelectOption configures Select and SelectDynamic.
type SelectOption interface {
	isSelectOption()
}

type selectOption struct {
	fn func(*selectConfig)
}

func (selectOption) isSelectOption() {}

type selectConfig struct {
	common      commonConfig
	placeholder string
	minWidth    float32
	size        ControlSize
}

// WithSelectWidth sets the minimum width of the Select trigger.
func WithSelectWidth(w float32) SelectOption {
	return selectOption{fn: func(c *selectConfig) { c.minWidth = w }}
}

// WithSelectSize sets the ControlSize of the Select trigger.
func WithSelectSize(size ControlSize) SelectOption {
	return selectOption{fn: func(c *selectConfig) { c.size = size }}
}

func selectSizeMetrics(sz ControlSize) (attr style.Attr, fontSize float32) {
	sc := controlScaleOf(sz)
	var padX float32 = 12
	switch sz {
	case SizeSM:
		padX = 10
	case SizeLG:
		padX = 14
	}
	return style.Of(
		style.Height(sc.height),
		style.Padding(0, padX),
		style.Radius(sc.radius),
	), sc.fontSize
}

var (
	selectTriggerStyle = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
		style.NoShrink(true),
		style.Gap(8),
		style.Cursor(style.CursorPointer),
		style.Background(Tokens.ControlBg),
		style.BorderWidth(1),
		style.BorderColor(Tokens.Border),
		style.TextColor(Tokens.TextPrimary),
		style.Hover(style.Background(Tokens.ControlHover), style.BorderColor(Tokens.BorderStrong)),
		style.Pressed(style.Scale(0.985)),
		style.Disabled(style.Cursor(style.CursorDefault)),
		PressTransition,
	)

	selectPanelStyle = style.Of(
		style.Direction(style.Vertical),
		style.Padding(4),
		style.Gap(2),
		style.Radius(12),
		style.Background(Tokens.CardBg),
		style.BorderWidth(1),
		style.BorderColor(Tokens.Border),
		style.Shadow(FloatingShadow),
		style.Enter(style.Opacity(0), style.Scale(0.96), style.Y(-4)),
		style.Exit(style.Opacity(0), style.Scale(0.96), style.Y(-4)),
		PopupTransition,
	)

	selectOptionStyle = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(8),
		style.Padding(7, 10),
		style.Radius(8),
		style.Cursor(style.CursorPointer),
		style.TextColor(Tokens.TextPrimary),
		style.Hover(style.Background(Tokens.SubCardHover)),
		style.Focused(style.Background(Tokens.SubCardHover)),
		style.Checked(style.Background(Tokens.AccentSoft), style.TextColor(Tokens.AccentFg), style.FontWeight(style.Medium)),
		HoverTransition,
	)

	chevronRotateTransition = ui.Animate(&ui.Transition{
		Animation: ui.Animation{Duration: DurSelect, Ease: EaseOut},
		Pose:      true,
	})
)

// Select creates an animated single-choice dropdown bound to selected.
func Select(selected *ui.Signal[string], options []string, opts ...SelectOption) ui.Element {
	return buildSelect(selected, func() []string { return options }, opts...)
}

// SelectDynamic creates an animated single-choice dropdown whose option list is
// evaluated reactively each time the menu opens.
func SelectDynamic(selected *ui.Signal[string], options func() []string, opts ...SelectOption) ui.Element {
	return buildSelect(selected, options, opts...)
}

func buildSelect(selected *ui.Signal[string], options func() []string, opts ...SelectOption) ui.Element {
	cfg := selectConfig{minWidth: 160, size: SizeMD}
	for _, opt := range opts {
		switch o := opt.(type) {
		case CommonOption:
			if o.fn != nil {
				o.fn(&cfg.common)
			}
		case PlaceholderOption:
			cfg.placeholder = o.static
		case selectOption:
			if o.fn != nil {
				o.fn(&cfg)
			}
		}
	}

	sizeAttr, fontSize := selectSizeMetrics(cfg.size)
	open := ui.NewSignal(false)
	sel := ui.SelectBaseOpen(selected, open)
	trigger := sel.Trigger.BaseStyle(selectTriggerStyle, sizeAttr, style.MinWidth(cfg.minWidth)).Value(selected)
	cfg.common.applyTo(trigger, true)

	trigger.Children(func() {
		ui.Text(func() string {
			if v := selected.Get(); v != "" {
				return v
			}
			return cfg.placeholder
		}).Style(
			style.SingleLine(true),
			style.Grow(1),
			style.MinWidth(0),
			style.FontSize(fontSize),
			style.When(func() bool { return selected.Get() == "" }, style.TextColor(Tokens.TextMuted)),
		)
		Icon(IconChevronDown, 14, Tokens.TextMuted).Style(
			chevronRotateTransition,
			style.When(open, style.Rotate(180)),
		)
	})

	sel.Popup(func(panel ui.Element) {
		minW := max(trigger.LayoutBounds().W, cfg.minWidth)
		panel.BaseStyle(selectPanelStyle, style.MinWidth(minW))
		var list []string
		if options != nil {
			list = ui.Untrack(options)
		}
		for _, opt := range list {
			item := sel.Item(opt).Label(opt).BaseStyle(selectOptionStyle)
			item.Children(func() {
				ui.Box().Style(style.Size(14, 14), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
					ui.Show(func() bool { return selected.Get() == opt }, func() {
						Icon(IconCheck, 14, Tokens.AccentFg)
					})
				})
				ui.Text(opt).Style(style.SingleLine(true), style.FontSize(13.5))
			})
		}
	})

	return trigger
}
