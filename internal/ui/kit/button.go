package kit

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ButtonVariant selects the visual style of a Button or IconButton.
type ButtonVariant uint8

const (
	ButtonSecondary ButtonVariant = iota
	ButtonPrimary
	ButtonGhost
	ButtonDanger
	ButtonSoftAccent
)

// ButtonSize selects the padding, typography, and corner radius scale.
type ButtonSize uint8

const (
	SizeMD ButtonSize = iota
	SizeSM
	SizeLG
)

type commonConfig struct {
	applyDisabled func(ui.Element)
	applyAria     func(ui.Element)
	key           any
	fullWidth     bool
	extraStyles   []style.Attr
}

func (c *commonConfig) applyTo(el ui.Element, setLabel bool) {
	if c.applyDisabled != nil {
		c.applyDisabled(el)
	}
	if setLabel && c.applyAria != nil {
		c.applyAria(el)
	}
	if c.key != nil {
		el.Key(c.key)
	}
	if c.fullWidth {
		el.Style(style.Width(style.Fill))
	}
	if len(c.extraStyles) > 0 {
		el.Style(c.extraStyles...)
	}
}

// CommonOption configures common properties shared across kit controls.
type CommonOption struct {
	fn func(*commonConfig)
}

func (CommonOption) isButtonOption() {}
func (CommonOption) isSelectOption() {}
func (CommonOption) isInputOption()  {}
func (CommonOption) isSwitchOption() {}
func (CommonOption) isTabsOption()   {}

// PlaceholderOption configures placeholder text for Select and TextField.
type PlaceholderOption struct {
	static string
	apply  func(*ui.TextInputElement)
}

func (PlaceholderOption) isSelectOption() {}
func (PlaceholderOption) isInputOption()  {}

// WithPlaceholder sets placeholder text on a Select or TextField.
func WithPlaceholder[V ui.StringValue](v V) PlaceholderOption {
	var static string
	if s, ok := any(v).(string); ok {
		static = s
	}
	return PlaceholderOption{
		static: static,
		apply:  func(el *ui.TextInputElement) { el.Placeholder(v) },
	}
}

// WithDisabled binds the disabled state of a control.
func WithDisabled[V ui.BoolValue](v V) CommonOption {
	return CommonOption{fn: func(c *commonConfig) {
		c.applyDisabled = func(el ui.Element) { el.Disabled(v) }
	}}
}

// WithKey assigns an accessibility / lookup key to the control.
func WithKey(k any) CommonOption {
	return CommonOption{fn: func(c *commonConfig) { c.key = k }}
}

// WithStyle appends extra style attributes to the control.
func WithStyle(attrs ...style.Attr) CommonOption {
	return CommonOption{fn: func(c *commonConfig) {
		c.extraStyles = append(c.extraStyles, attrs...)
	}}
}

// WithFullWidth expands the control to fill its parent's width.
func WithFullWidth() CommonOption {
	return CommonOption{fn: func(c *commonConfig) { c.fullWidth = true }}
}

// WithAriaLabel overrides the accessibility label on the control.
func WithAriaLabel[V ui.StringValue](v V) CommonOption {
	return CommonOption{fn: func(c *commonConfig) {
		c.applyAria = func(el ui.Element) { el.Label(v) }
	}}
}

// ButtonOption configures Button and IconButton.
type ButtonOption interface {
	isButtonOption()
}

type buttonOption struct {
	fn func(*buttonConfig)
}

func (buttonOption) isButtonOption() {}

type buttonConfig struct {
	common  commonConfig
	variant ButtonVariant
	size    ButtonSize
	icon    *ui.SVG
	iconFn  func() *ui.SVG
	onClick func()
}

// WithVariant sets the ButtonVariant of a Button or IconButton.
func WithVariant(v ButtonVariant) ButtonOption {
	return buttonOption{fn: func(c *buttonConfig) { c.variant = v }}
}

// WithSize sets the ButtonSize of a Button or IconButton.
func WithSize(s ButtonSize) ButtonOption {
	return buttonOption{fn: func(c *buttonConfig) { c.size = s }}
}

// WithIcon sets a leading icon on a Button.
func WithIcon(svg *ui.SVG) ButtonOption {
	return buttonOption{fn: func(c *buttonConfig) { c.icon = svg }}
}

// WithDynamicIcon sets a reactive leading icon on a Button with smooth symbol replacement.
func WithDynamicIcon(fn func() *ui.SVG) ButtonOption {
	return buttonOption{fn: func(c *buttonConfig) { c.iconFn = fn }}
}

// WithOnClick sets the click handler of a Button or IconButton.
func WithOnClick(fn func()) ButtonOption {
	return buttonOption{fn: func(c *buttonConfig) { c.onClick = fn }}
}

var (
	btnPrimaryStyle = style.Of(
		style.Background(Tokens.Accent),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.TextColor(Tokens.AccentText),
		style.Hover(style.Background(Tokens.AccentHover)),
		style.Pressed(style.Background(Tokens.AccentPressed), style.Scale(0.965)),
	)
	btnSecondaryStyle = style.Of(
		style.Background(Tokens.ControlBg),
		style.BorderWidth(1),
		style.BorderColor(Tokens.Border),
		style.TextColor(Tokens.TextPrimary),
		style.Hover(style.Background(Tokens.ControlHover), style.BorderColor(Tokens.BorderStrong)),
		style.Pressed(style.Background(Tokens.ControlPressed), style.Scale(0.965)),
	)
	btnGhostStyle = style.Of(
		style.Background(style.Transparent),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.TextColor(Tokens.TextSecondary),
		style.Hover(style.Background(Tokens.SidebarHoverBg), style.TextColor(Tokens.TextPrimary)),
		style.Pressed(style.Background(Tokens.ControlPressed), style.Scale(0.965)),
	)
	btnDangerStyle = style.Of(
		style.Background(Tokens.Danger),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.TextColor(Tokens.DangerText),
		style.Hover(style.Background(Tokens.DangerHover)),
		style.Pressed(style.Background(Tokens.DangerPressed), style.Scale(0.965)),
	)
	btnSoftAccentStyle = style.Of(
		style.Background(Tokens.AccentSoft),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.TextColor(Tokens.AccentFg),
		style.Hover(style.Background(Tokens.AccentSoftHover)),
		style.Pressed(style.Background(Tokens.AccentSoftHover), style.Scale(0.965)),
	)

	btnDisabledStyle = style.Disabled(style.Cursor(style.CursorDefault))

	buttonBaseStyle = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.NoShrink(true),
		style.Gap(6),
		style.FontWeight(style.Medium),
		style.Cursor(style.CursorPointer),
		btnDisabledStyle,
		PressTransition,
	)

	iconButtonBaseStyle = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.NoShrink(true),
		style.Cursor(style.CursorPointer),
		btnDisabledStyle,
		PressTransition,
	)
)

func variantStyle(v ButtonVariant) style.Attr {
	switch v {
	case ButtonPrimary:
		return btnPrimaryStyle
	case ButtonDanger:
		return btnDangerStyle
	case ButtonGhost:
		return btnGhostStyle
	case ButtonSoftAccent:
		return btnSoftAccentStyle
	default:
		return btnSecondaryStyle
	}
}

func buttonSizeMetrics(sz ButtonSize) (attr style.Attr, iconSize float32) {
	switch sz {
	case SizeSM:
		return style.Of(style.Height(32), style.Padding(0, 12), style.Radius(9), style.FontSize(12.5), style.Gap(5)), 14
	case SizeLG:
		return style.Of(style.Height(40), style.Padding(0, 20), style.Radius(11), style.FontSize(14), style.Gap(8)), 18
	default:
		return style.Of(style.Height(36), style.Padding(0, 16), style.Radius(10), style.FontSize(13.5), style.Gap(7)), 16
	}
}

func iconButtonSizeMetrics(sz ButtonSize) (attr style.Attr, iconSize float32) {
	switch sz {
	case SizeSM:
		return style.Of(style.Size(32, 32), style.Padding(0), style.Radius(9)), 14
	case SizeLG:
		return style.Of(style.Size(40, 40), style.Padding(0), style.Radius(11)), 18
	default:
		return style.Of(style.Size(36, 36), style.Padding(0), style.Radius(10)), 16
	}
}

func collectButtonConfig(defVariant ButtonVariant, opts []ButtonOption) buttonConfig {
	cfg := buttonConfig{variant: defVariant, size: SizeMD}
	for _, opt := range opts {
		switch o := opt.(type) {
		case CommonOption:
			if o.fn != nil {
				o.fn(&cfg.common)
			}
		case buttonOption:
			if o.fn != nil {
				o.fn(&cfg)
			}
		}
	}
	return cfg
}

// Button creates a tactile, animated desktop button with rounded corners and
// support for reactive labels (string, func() string, *ui.Signal[string]).
func Button[V ui.StringValue](label V, opts ...ButtonOption) ui.Element {
	cfg := collectButtonConfig(ButtonSecondary, opts)
	sizeAttr, iconSize := buttonSizeMetrics(cfg.size)

	el := ui.ButtonBase().BaseStyle(
		buttonBaseStyle,
		sizeAttr,
		variantStyle(cfg.variant),
	)

	if cfg.common.applyAria != nil {
		cfg.common.applyAria(el)
	} else {
		el.Label(label)
	}
	if cfg.onClick != nil {
		el.OnClick(cfg.onClick)
	}
	cfg.common.applyTo(el, false)

	el.Children(func() {
		if cfg.iconFn != nil {
			ui.Icon(cfg.iconFn).Style(style.Size(iconSize), style.NoShrink(true)).ContentTransition(ui.ContentTransition{
				Animation: ui.Animation{Duration: DurFast, Ease: EaseOut},
			})
		} else if cfg.icon != nil {
			Icon(cfg.icon, iconSize, style.Color{})
		}
		if s, ok := any(label).(string); !ok || s != "" {
			t := ui.Text(label).Style(style.NoWrap(true), style.MaxLines(1), style.SingleLine(true))
			if cfg.iconFn != nil {
				t.ContentTransition(ui.ContentTransition{
					Animation: ui.Animation{Duration: DurFast, Ease: EaseOut},
				})
			}
		}
	})
	return el
}

// IconButton creates a compact square button displaying only an icon with an
// accessible label and tactile press animation.
func IconButton(icon *ui.SVG, label string, opts ...ButtonOption) ui.Element {
	cfg := collectButtonConfig(ButtonGhost, opts)
	sizeAttr, iconSize := iconButtonSizeMetrics(cfg.size)

	el := ui.ButtonBase().BaseStyle(
		iconButtonBaseStyle,
		sizeAttr,
		variantStyle(cfg.variant),
	).Label(label)

	if cfg.onClick != nil {
		el.OnClick(cfg.onClick)
	}
	cfg.common.applyTo(el, true)

	el.Children(func() {
		if icon != nil {
			Icon(icon, iconSize, style.Color{})
		}
	})
	return el
}
