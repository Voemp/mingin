package workspace

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"nelan/internal/app"
	"nelan/internal/assets"
	"nelan/internal/routing"
	"nelan/internal/store"
	"nelan/internal/ui/kit"
)

// PageID identifies a top-level page inside the main floating card.
type PageID string

const (
	PageHome     PageID = "home"
	PageApps     PageID = "apps"
	PageOverride PageID = "override"
	PageLogs     PageID = "logs"
	PageSettings PageID = "settings"

	overrideScopeAllLabel = "全部接入点"
)

type profileModalState struct {
	Profile store.Profile
	IsNew   bool
}

func mustDecodeBitmap(data []byte) *ui.Bitmap {
	b, err := ui.DecodeBitmap(data)
	if err != nil {
		panic("workspace: invalid embedded bitmap: " + err.Error())
	}
	return b
}

var (
	logoBitmap  = mustDecodeBitmap(assets.LogoPNG)
	wordmarkSVG = ui.MustParseSVG([]byte(assets.WordmarkSVG))

	filterPillBaseStyle = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Height(28),
		style.Padding(0, 12),
		style.Radius(999),
		style.BorderWidth(1),
		style.BorderColor(kit.Tokens.Border),
		style.Background(kit.Tokens.ControlBg),
		style.TextColor(kit.Tokens.TextSecondary),
		style.FontSize(12),
		style.FontWeight(style.Medium),
		style.Cursor(style.CursorPointer),
		style.NoShrink(true),
		style.Hover(
			style.Background(kit.Tokens.ControlHover),
			style.BorderColor(kit.Tokens.BorderStrong),
			style.TextColor(kit.Tokens.TextPrimary),
		),
		style.Checked(
			style.Background(kit.Tokens.AccentSoft),
			style.BorderColor(kit.Tokens.AccentBorder),
			style.TextColor(kit.Tokens.AccentFg),
			style.FontWeight(style.Semibold),
		),
		kit.HoverTransition,
	)

	loginMethods = []struct{ label, id string }{
		{"账号密码", "auth/psw"},
		{"短信验证码", "auth/smsCheckCode"},
		{"浏览器登录（CAS）", "auth/cas"},
		{"浏览器登录（OAuth2）", "auth/httpsOauth2"},
	}

	loginMethodLabels = func() []string {
		out := make([]string, len(loginMethods))
		for i, m := range loginMethods {
			out[i] = m.label
		}
		return out
	}()
)

// Controller exposes thread-safe UI actions so main.go (tray, window close,
// OS notifications) can trigger workspace modals cleanly.
type Controller struct {
	mu                  sync.Mutex
	onQuit              func()
	onFocusChallenge    func(string)
	onSyncNetwork       func()
	pendingQuit         bool
	pendingFocusProfile string
}

// RequestQuit opens the quit confirmation modal. Safe from any goroutine.
func (ctrl *Controller) RequestQuit() {
	if ctrl == nil {
		return
	}
	ctrl.mu.Lock()
	fn := ctrl.onQuit
	if fn == nil {
		ctrl.pendingQuit = true
	}
	ctrl.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// FocusProfileChallenge brings the user to the active challenge modal for profileID
// (or Home if no challenge is currently pending). Safe from any goroutine.
func (ctrl *Controller) FocusProfileChallenge(profileID string) {
	if ctrl == nil {
		return
	}
	ctrl.mu.Lock()
	fn := ctrl.onFocusChallenge
	if fn == nil {
		ctrl.pendingFocusProfile = profileID
	}
	ctrl.mu.Unlock()
	if fn != nil {
		fn(profileID)
	}
}

// SyncNetworkState refreshes UI switches (System Proxy / TUN) from live state.
// Safe from any goroutine.
func (ctrl *Controller) SyncNetworkState() {
	if ctrl == nil {
		return
	}
	ctrl.mu.Lock()
	fn := ctrl.onSyncNetwork
	ctrl.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (ctrl *Controller) bind(onQuit func(), onFocusChallenge func(string), onSyncNetwork func()) {
	ctrl.mu.Lock()
	ctrl.onQuit = onQuit
	ctrl.onFocusChallenge = onFocusChallenge
	ctrl.onSyncNetwork = onSyncNetwork
	quit := ctrl.pendingQuit
	focus := ctrl.pendingFocusProfile
	ctrl.pendingQuit = false
	ctrl.pendingFocusProfile = ""
	ctrl.mu.Unlock()
	if focus != "" && onFocusChallenge != nil {
		onFocusChallenge(focus)
	}
	if quit && onQuit != nil {
		onQuit()
	}
}

func (ctrl *Controller) unbind() {
	ctrl.mu.Lock()
	ctrl.onQuit = nil
	ctrl.onFocusChallenge = nil
	ctrl.onSyncNetwork = nil
	ctrl.mu.Unlock()
}

// NetworkOptions configures platform/network dependencies and lifecycle callbacks.
type NetworkOptions struct {
	Proxy         *app.ProxyMode
	TUN           *app.TunMode
	SOCKS         *app.SOCKSManager
	StartupError  string
	Controller    *Controller
	OnConfirmQuit func()
}

type workspace struct {
	service *app.Service
	options NetworkOptions
	ctx     context.Context

	activePage       *ui.Signal[PageID]
	sidebarCollapsed *ui.Signal[bool]
	titleBar         ui.Reader[ui.TitleBar]

	state *ui.Signal[app.State]
	stats *ui.Signal[app.TrafficStats]
	logs  *ui.Signal[[]app.LogEntry]

	busy    *ui.Signal[bool]
	proxyOn *ui.Signal[bool]
	tunOn   *ui.Signal[bool]

	socksAddr    *ui.Signal[string]
	socksEnabled *ui.Signal[bool]
	socksErr     *ui.Signal[string]

	appsTabID           *ui.Signal[string]
	appsSearch          *ui.Signal[string]
	appsFilter          *ui.Signal[string]
	appsSearchEl        ui.Element
	form                *ui.Signal[*profileModalState]
	deleteTarget        *ui.Signal[*store.Profile]
	loginPasswordTarget *ui.Signal[string]

	challengeOpen      *ui.Signal[bool]
	challengeProfileID *ui.Signal[string]
	quitOpen           *ui.Signal[bool]

	autoScrollLogs *ui.Signal[bool]
	logsLevel      *ui.Signal[string]
	logsSearch     *ui.Signal[string]
	logsSearchEl   ui.Element

	overrideFormat      *ui.Signal[string]
	overrideScopeLabel  *ui.Signal[string]
	overrideProxyName   *ui.Signal[string]
	overrideNoResolve   *ui.Signal[bool]
	overrideComments    *ui.Signal[bool]
	overrideOnlyEnabled *ui.Signal[bool]
	overrideOnlyOnline  *ui.Signal[bool]
	overrideTestInput   *ui.Signal[string]
	overrideTestResult  *ui.Signal[*app.RouteTestResult]
	overrideSearchEl    ui.Element
}

// View returns the root MyGo UI view function for nelan.
func View(service *app.Service, socks string, options NetworkOptions) func() {
	return func() {
		c := ui.Current()
		c.SetThemes(kit.LightTheme(), kit.DarkTheme())

		// Subscribe before taking initial snapshots so no startup state/log updates
		// (e.g. from StartAutoLogin) are missed between reading and watching.
		stateCh, unsubState := service.Subscribe()
		logCh, unsubLogs := service.Logs().Subscribe()
		ui.OnCleanup(unsubState)
		ui.OnCleanup(unsubLogs)

		state := service.State()
		logEntries := service.Logs().Entries()
		initialTab := pickDefaultAppsTab(state, "")
		initialChallengeID := ""
		for _, p := range state.Profiles {
			if p.Pending != nil {
				initialChallengeID = p.ID
				break
			}
		}

		socksAddr := socks
		socksEnabled := socks != ""
		socksErr := ""
		if options.SOCKS != nil {
			if addr := options.SOCKS.Address(); addr != "" {
				socksAddr = addr
			}
			socksEnabled = options.SOCKS.Enabled()
			socksErr = options.SOCKS.Error()
		}

		w := &workspace{
			service: service,
			options: options,

			activePage:       ui.NewSignal(PageHome),
			sidebarCollapsed: ui.NewSignal(false),

			state: ui.NewSignalFunc(state, nil),
			stats: ui.NewSignal(state.Stats),
			logs:  ui.NewSignalFunc(logEntries, nil),

			busy:    ui.NewSignal(false),
			proxyOn: ui.NewSignal(options.Proxy != nil && options.Proxy.Active()),
			tunOn:   ui.NewSignal(options.TUN != nil && options.TUN.Active()),

			socksAddr:    ui.NewSignal(socksAddr),
			socksEnabled: ui.NewSignal(socksEnabled),
			socksErr:     ui.NewSignal(socksErr),

			appsTabID:           ui.NewSignal(initialTab),
			appsSearch:          ui.NewSignal(""),
			appsFilter:          ui.NewSignal("all"),
			form:                ui.NewSignal[*profileModalState](nil),
			deleteTarget:        ui.NewSignal[*store.Profile](nil),
			loginPasswordTarget: ui.NewSignal(""),

			challengeOpen:      ui.NewSignal(initialChallengeID != ""),
			challengeProfileID: ui.NewSignal(initialChallengeID),
			quitOpen:           ui.NewSignal(false),

			autoScrollLogs: ui.NewSignal(true),
			logsLevel:      ui.NewSignal(""),
			logsSearch:     ui.NewSignal(""),

			overrideFormat:      ui.NewSignal(string(routing.OverrideYAML)),
			overrideScopeLabel:  ui.NewSignal(overrideScopeAllLabel),
			overrideProxyName:   ui.NewSignal("nelan"),
			overrideNoResolve:   ui.NewSignal(true),
			overrideComments:    ui.NewSignal(true),
			overrideOnlyEnabled: ui.NewSignal(true),
			overrideOnlyOnline:  ui.NewSignal(true),
			overrideTestInput:   ui.NewSignal(""),
			overrideTestResult:  ui.NewSignalFunc[*app.RouteTestResult](nil, nil),
		}

		ctx, cancel := context.WithCancel(context.Background())
		w.ctx = ctx
		ui.OnCleanup(cancel)

		if options.Controller != nil {
			options.Controller.bind(
				func() {
					c.Post(func() {
						if ctx.Err() == nil {
							w.quitOpen.Set(true)
						}
					})
				},
				func(profileID string) {
					c.Post(func() {
						if ctx.Err() != nil {
							return
						}
						if profileID != "" {
							p := lookup(w.service.State(), profileID)
							if p.Pending != nil {
								w.challengeProfileID.Set(profileID)
								w.challengeOpen.Set(true)
								return
							}
						}
						w.activePage.Set(PageHome)
					})
				},
				func() {
					if ctx.Err() == nil {
						w.postNetworkState(c)
					}
				},
			)
			ui.OnCleanup(options.Controller.unbind)
		}

		go w.watchBackend(c, ctx, stateCh, unsubState, logCh, unsubLogs)

		w.render()
	}
}

func (w *workspace) watchBackend(
	c *ui.Context,
	ctx context.Context,
	stateCh <-chan struct{},
	unsubState func(),
	logCh <-chan struct{},
	unsubLogs func(),
) {
	defer unsubState()
	defer unsubLogs()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	lastStats := w.stats.Peek()

	for {
		select {
		case <-stateCh:
			next := w.service.State()
			lastStats = next.Stats
			c.Post(func() {
				if ctx.Err() != nil {
					return
				}
				prev := w.state.Peek()
				w.state.Set(next)
				w.stats.Set(next.Stats)
				w.handleStateTransition(prev, next, c)
			})
		case <-logCh:
			entries := w.service.Logs().Entries()
			c.Post(func() {
				if ctx.Err() == nil {
					w.logs.Set(entries)
				}
			})
		case <-ticker.C:
			cur := w.service.Stats()
			if cur != lastStats {
				lastStats = cur
				c.Post(func() {
					if ctx.Err() == nil {
						w.stats.Set(cur)
					}
				})
			}
		case <-ctx.Done():
			return
		}
	}
}

func (w *workspace) handleStateTransition(prev, next app.State, c *ui.Context) {
	prevByID := make(map[string]app.ProfileState, len(prev.Profiles))
	for _, p := range prev.Profiles {
		prevByID[p.ID] = p
	}

	activeChallengeID := w.challengeProfileID.Peek()
	if activeChallengeID != "" {
		activeProfile := lookup(next, activeChallengeID)
		if activeProfile.ID == "" || activeProfile.Status == app.Online || activeProfile.Status == app.Offline {
			w.challengeProfileID.Set("")
			w.challengeOpen.Set(false)
			activeChallengeID = ""
		}
	}

	for _, p := range next.Profiles {
		old, hadOld := prevByID[p.ID]

		if hadOld && old.Status != app.Online && p.Status == app.Online {
			kit.ToastSuccess(c, "接入点「"+p.Name+"」已连接")
		} else if hadOld && p.Status == app.Offline && p.Problem != "" && (old.Status == app.Connecting || p.Problem != old.Problem) {
			kit.ToastError(c, "接入点「"+p.Name+"」连接失败："+p.Problem)
		}

		if p.Pending != nil {
			hadPrompt := hadOld && old.Pending != nil
			isNewPrompt := !hadPrompt || old.Pending.ID != p.Pending.ID
			noModalOpen := !w.challengeOpen.Peek() || activeChallengeID == ""
			if (isNewPrompt && noModalOpen) || p.ID == activeChallengeID {
				activeChallengeID = p.ID
				w.challengeProfileID.Set(p.ID)
				w.challengeOpen.Set(true)
			}
		}
	}

	// If no challenge modal is open but a profile has a pending prompt (for
	// example, queued while another profile's modal was open), surface it now.
	if !w.challengeOpen.Peek() || activeChallengeID == "" {
		for _, p := range next.Profiles {
			if p.Pending != nil {
				w.challengeProfileID.Set(p.ID)
				w.challengeOpen.Set(true)
				break
			}
		}
	}

	// Keep Apps tab selection valid across additions/removals.
	curTab := w.appsTabID.Peek()
	tabValid := false
	for _, p := range next.Profiles {
		if p.ID == curTab {
			tabValid = true
			break
		}
	}
	if !tabValid {
		w.appsTabID.Set(pickDefaultAppsTab(next, ""))
	}

	curScope := w.overrideScopeLabel.Peek()
	if curScope != "" && curScope != overrideScopeAllLabel {
		scopeValid := false
		for _, p := range next.Profiles {
			if p.Name == curScope {
				scopeValid = true
				break
			}
		}
		if !scopeValid {
			w.overrideScopeLabel.Set(overrideScopeAllLabel)
		}
	}
}

func pickDefaultAppsTab(state app.State, preferred string) string {
	if preferred != "" {
		for _, p := range state.Profiles {
			if p.ID == preferred {
				return preferred
			}
		}
	}
	for _, p := range state.Profiles {
		if p.Status == app.Online {
			return p.ID
		}
	}
	if len(state.Profiles) > 0 {
		return state.Profiles[0].ID
	}
	return ""
}

func (w *workspace) openNewProfileModal() {
	w.form.Set(&profileModalState{
		Profile: store.Profile{
			ID:       rand.Text(),
			Method:   "auth/psw",
			Remember: true,
		},
		IsNew: true,
	})
}

func (w *workspace) focusActiveSearch() {
	switch w.activePage.Peek() {
	case PageApps:
		if w.appsSearchEl.Valid() {
			w.appsSearchEl.Focus()
		}
	case PageOverride:
		if w.overrideSearchEl.Valid() {
			w.overrideSearchEl.Focus()
		}
	case PageLogs:
		if w.logsSearchEl.Valid() {
			w.logsSearchEl.Focus()
		}
	}
}

func (w *workspace) render() {
	c := ui.Current()
	w.titleBar = c.TitleBar()

	ui.Shortcut(ui.Cmd, ui.Key1, func() { w.activePage.Set(PageHome) })
	ui.Shortcut(ui.Cmd, ui.Key2, func() { w.activePage.Set(PageApps) })
	ui.Shortcut(ui.Cmd, ui.Key3, func() { w.activePage.Set(PageOverride) })
	ui.Shortcut(ui.Cmd, ui.Key4, func() { w.activePage.Set(PageLogs) })
	ui.Shortcut(ui.Cmd, ui.Key5, func() { w.activePage.Set(PageSettings) })
	ui.Shortcut(ui.Cmd, ui.KeyB, func() { w.sidebarCollapsed.Set(!w.sidebarCollapsed.Peek()) })
	ui.Shortcut(ui.Cmd, ui.KeyN, func() {
		if w.form.Peek() == nil {
			w.openNewProfileModal()
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyF, w.focusActiveSearch)

	ui.Column().Style(
		style.Width(style.Fill),
		style.Height(style.Fill),
		style.Background(kit.Tokens.WindowBg),
	).Children(func() {
		ui.Box().Key("window-titlebar").DragWindow().Style(
			style.Width(style.Fill),
			style.NoShrink(true),
			style.Height(func() float32 {
				if h := w.titleBar.Get().Height; h > 0 {
					return h
				}
				return 12
			}),
		)

		ui.Row().Style(
			style.Width(style.Fill),
			style.Grow(1),
			style.MinHeight(0),
		).Children(func() {
			w.renderSidebar()
			ui.Box().Style(
				style.Grow(1),
				style.MinWidth(0),
				style.Height(style.Fill),
				style.PaddingTop(0),
				style.PaddingRight(12),
				style.PaddingBottom(12),
				style.PaddingLeft(2),
				style.Background(kit.Tokens.WindowBg),
				style.ZIndex(1),
			).Children(func() {
				kit.FloatingMainCard(func() {
					ui.DynamicOn(w.activePage.Get, func(page PageID) {
						switch page {
						case PageApps:
							w.renderAppsPage()
						case PageOverride:
							w.renderOverridePage()
						case PageLogs:
							w.renderLogsPage()
						case PageSettings:
							w.renderSettingsPage()
						default:
							w.renderHomePage()
						}
					})
				},
					style.Width(style.Fill),
					style.Height(style.Fill),
					style.Padding(0),
					style.Gap(0),
					style.Overflow(style.Clip),
				).Key("main-card").Label("main-card")
			})
		})

		kit.MountToastViewport()
	})

	w.renderProfileModal()
	w.renderDeleteProfileModal()
	w.renderLoginPasswordModal()
	w.renderChallengeModal()
	w.renderQuitModal()
}

type filterOption struct {
	id    string
	label string
	key   string
}

func renderFilterPills(selected *ui.Signal[string], options []filterOption) {
	ui.Row().Style(style.Align(style.Center), style.Gap(6), style.NoShrink(true)).Children(func() {
		for _, opt := range options {
			o := opt
			isActive := func() bool { return selected.Get() == o.id }
			ui.ButtonBase().
				Role(ui.RoleRadio).
				Label(o.label).
				Key(o.key).
				Checked(isActive).
				BaseStyle(filterPillBaseStyle).
				OnClick(func() { selected.Set(o.id) }).
				Children(func() {
					ui.Text(o.label).Style(style.SingleLine(true), style.NoWrap(true))
				})
		}
	})
}

func renderCopyButton(key, initialLabel string, disabled func() bool, getText func() (string, string)) ui.Element {
	c := ui.Current()
	copied := ui.NewSignal(false)
	var resetTimer func()
	ui.OnCleanup(func() {
		if resetTimer != nil {
			resetTimer()
		}
	})

	return kit.Button(func() string {
		if copied.Get() {
			return "已复制"
		}
		return initialLabel
	},
		kit.WithVariant(kit.ButtonSecondary),
		kit.WithSize(kit.SizeSM),
		kit.WithDynamicIcon(func() *ui.SVG {
			if copied.Get() {
				return kit.IconCheck
			}
			return kit.IconCopy
		}),
		kit.WithKey(key),
		kit.WithDisabled(disabled),
		kit.WithOnClick(func() {
			text, toastMsg := getText()
			if text == "" {
				return
			}
			c.Clipboard().SetText(text)
			if resetTimer != nil {
				resetTimer()
			}
			copied.Set(true)
			resetTimer = c.After(1500*time.Millisecond, func() {
				copied.Set(false)
			})
			if toastMsg != "" {
				kit.ToastSuccess(c, toastMsg)
			}
		}),
	)
}

func (w *workspace) run(action func() error, done func()) {
	if w.busy.Peek() {
		return
	}
	w.busy.Set(true)
	c := ui.Current()
	go func() {
		err := action()
		c.Post(func() {
			if w.ctx.Err() != nil {
				return
			}
			w.busy.Set(false)
			if err != nil {
				kit.ToastError(c, err.Error())
				return
			}
			if done != nil {
				done()
			}
		})
	}()
}

func (w *workspace) startConnect(id string) {
	p := lookup(w.state.Peek(), id)
	if p.ID == "" {
		return
	}
	if (p.Method == "" || p.Method == "auth/psw") && !w.service.HasSavedPassword(id) {
		w.loginPasswordTarget.Set(id)
		return
	}
	w.run(func() error { return w.service.Connect(id, "") }, nil)
}

func (w *workspace) cancelLogin(id string, c *ui.Context) {
	if id == "" {
		return
	}
	go func() {
		err := w.service.Disconnect(id, false)
		if err != nil {
			c.Post(func() {
				if w.ctx.Err() == nil {
					kit.ToastError(c, err.Error())
				}
			})
		}
	}()
}

func (w *workspace) toggleSystemProxy() {
	if w.options.Proxy == nil {
		return
	}
	enabled := !w.proxyOn.Peek()
	c := ui.Current()
	w.run(func() error {
		ctx, cancel := context.WithTimeout(w.ctx, 20*time.Second)
		defer cancel()
		defer w.postNetworkState(c)
		wasTUNActive := enabled && w.options.TUN != nil && w.options.TUN.Active()
		if wasTUNActive {
			if err := w.options.TUN.Set(ctx, false); err != nil {
				return fmt.Errorf("关闭 TUN 失败，未启用系统代理：%w", err)
			}
		}
		err := w.options.Proxy.Set(ctx, enabled)
		if err != nil && wasTUNActive && !w.options.Proxy.Active() {
			restore, stop := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
			defer stop()
			err = errors.Join(err, w.options.TUN.Set(restore, true))
		}
		return err
	}, func() {
		if enabled {
			kit.ToastSuccess(c, "系统代理已启用")
		} else {
			kit.ToastInfo(c, "系统代理已关闭")
		}
	})
}

func (w *workspace) toggleTUN() {
	if w.options.TUN == nil {
		return
	}
	enabled := !w.tunOn.Peek()
	c := ui.Current()
	w.run(func() error {
		ctx, cancel := context.WithTimeout(w.ctx, 30*time.Second)
		defer cancel()
		defer w.postNetworkState(c)
		wasProxyActive := enabled && w.options.Proxy != nil && w.options.Proxy.Active()
		if wasProxyActive {
			if err := w.options.Proxy.Set(ctx, false); err != nil {
				return fmt.Errorf("关闭系统代理失败，未启用 TUN：%w", err)
			}
		}
		err := w.options.TUN.Set(ctx, enabled)
		if err != nil && wasProxyActive && !w.options.TUN.Active() {
			restore, stop := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
			defer stop()
			err = errors.Join(err, w.options.Proxy.Set(restore, true))
		}
		return err
	}, func() {
		if enabled {
			kit.ToastSuccess(c, "TUN 模式已启用")
		} else {
			kit.ToastInfo(c, "TUN 模式已关闭")
		}
	})
}

func (w *workspace) postNetworkState(c *ui.Context) {
	proxyActive := w.options.Proxy != nil && w.options.Proxy.Active()
	tunActive := w.options.TUN != nil && w.options.TUN.Active()
	c.Post(func() {
		if w.ctx.Err() == nil {
			w.proxyOn.Set(proxyActive)
			w.tunOn.Set(tunActive)
		}
	})
}

func (w *workspace) applySOCKSSettings(next store.Settings) error {
	if w.options.SOCKS != nil {
		err := w.options.SOCKS.Apply(next)
		w.socksAddr.Set(w.options.SOCKS.Address())
		w.socksEnabled.Set(w.options.SOCKS.Enabled())
		w.socksErr.Set(w.options.SOCKS.Error())
		return err
	}
	if next.IsSOCKSEnabled() {
		w.socksAddr.Set(net.JoinHostPort(next.ListenAddress, strconv.Itoa(next.SOCKSPort)))
		w.socksEnabled.Set(true)
		w.socksErr.Set("")
	} else {
		w.socksAddr.Set("")
		w.socksEnabled.Set(false)
		w.socksErr.Set("")
	}
	return nil
}

func lookup(state app.State, id string) app.ProfileState {
	for _, profile := range state.Profiles {
		if profile.ID == id {
			return profile
		}
	}
	return app.ProfileState{}
}

func countOnline(state app.State) int {
	n := 0
	for _, p := range state.Profiles {
		if p.Status == app.Online {
			n++
		}
	}
	return n
}

func methodLabelFor(id string) string {
	for _, m := range loginMethods {
		if m.id == id {
			return m.label
		}
	}
	if id == "" {
		return loginMethods[0].label
	}
	return id
}

func methodIDFor(label string) string {
	for _, m := range loginMethods {
		if m.label == label {
			return m.id
		}
	}
	return loginMethods[0].id
}

func formatConflictCandidates(state app.State, conflict *routing.Conflict) []string {
	if conflict == nil {
		return nil
	}
	out := make([]string, 0, len(conflict.Candidates))
	for _, id := range conflict.Candidates {
		if p := lookup(state, id); p.ID != "" {
			out = append(out, id)
		}
	}
	return out
}

func formatMethodSummary(p store.Profile) string {
	label := methodLabelFor(p.Method)
	switch p.Method {
	case "auth/smsCheckCode":
		if strings.TrimSpace(p.Phone) != "" {
			return label + " · " + p.Phone
		}
	default:
		if strings.TrimSpace(p.Username) != "" {
			return label + " · " + p.Username
		}
	}
	if strings.TrimSpace(p.Domain) != "" {
		return label + " · " + p.Domain
	}
	return label
}
