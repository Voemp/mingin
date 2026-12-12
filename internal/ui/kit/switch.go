package kit

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SwitchOption configures Switch and ControlledSwitch.
type SwitchOption interface {
	isSwitchOption()
}

var (
	switchRowStyle = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(10),
		style.Cursor(style.CursorPointer),
		style.NoShrink(true),
	)

	switchTrackBase = style.Of(
		style.Width(40),
		style.Height(22),
		style.Radius(11),
		style.Padding(2),
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.NoShrink(true),
		style.Background(Tokens.SwitchTrackOff),
		SwitchTrackTransition,
	)

	switchThumbBase = style.Of(
		style.Width(18),
		style.Height(18),
		style.Radius(9),
		style.NoShrink(true),
		style.Background(style.Hex("#FFFFFF")),
		style.Shadow(style.BoxShadow{Y: 1, Blur: 3, Color: style.RGBA(0, 0, 0, 0.22)}),
		SwitchThumbTransition,
	)
)

func buildSwitchVisual(el ui.Element, checked func() bool, label string, opts []SwitchOption) ui.Element {
	var cfg commonConfig
	for _, opt := range opts {
		if o, ok := opt.(CommonOption); ok && o.fn != nil {
			o.fn(&cfg)
		}
	}

	el.BaseStyle(switchRowStyle, style.Disabled(style.Cursor(style.CursorDefault))).
		Group().
		FocusRing(false)

	if cfg.applyAria != nil {
		cfg.applyAria(el)
	} else if label != "" {
		el.Label(label)
	}
	cfg.applyTo(el, false)

	el.Children(func() {
		track := ui.Box().BaseStyle(switchTrackBase).Style(
			style.When(checked, style.Background(Tokens.Accent)),
		)
		focusVis := false
		track.DrawOver(func(p *ui.Painter, r ui.Rect) {
			if focusVis {
				p.FocusRing(r, r.H/2)
			}
		})
		ui.Effect(func() {
			focusVis = el.FocusVisible()
			track.Repaint()
		})
		track.Children(func() {
			ui.Box().BaseStyle(switchThumbBase).Style(
				style.When(checked, style.X(18)),
			)
		})
		if label != "" {
			ui.Text(label).Style(TextBody)
		}
	})
	return el
}

// Switch renders a two-way toggle bound directly to on using ui.SwitchBase.
func Switch(on *ui.Signal[bool], label string, opts ...SwitchOption) ui.Element {
	el := ui.SwitchBase(on)
	return buildSwitchVisual(el, on.Get, label, opts)
}

// ControlledSwitch renders a toggle switch whose checked state is driven by an
// external reactive getter and whose clicks invoke onClick without mutating state
// prematurely — ideal for async operations (proxy, TUN, app toggle).
func ControlledSwitch(checked func() bool, disabled func() bool, onClick func(), label string, key string, opts ...SwitchOption) ui.Element {
	el := ui.ButtonBase().Role(ui.RoleSwitch).Checked(checked)
	if disabled != nil {
		el.Disabled(disabled)
	}
	if onClick != nil {
		el.OnClick(onClick)
	}
	if key != "" {
		el.Key(key)
	}
	return buildSwitchVisual(el, checked, label, opts)
}
