package workspace

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mingin/internal/app"
	"mingin/internal/atrust"
	"mingin/internal/network"
	"mingin/internal/routing"
	"mingin/internal/store"
)

var (
	muted   = style.TextColor(style.Palette.TextMuted)
	heading = style.Of(style.FontWeight(style.Bold), style.FontSize(23))
	section = style.Of(style.FontWeight(style.Bold), style.FontSize(15))
	fillRow = style.Of(style.Width(style.Fill), style.Gap(10), style.Align(style.Center))
)

var loginMethods = []struct{ label, id string }{
	{"账号密码", "auth/psw"},
	{"短信验证码", "auth/smsCheckCode"},
	{"浏览器登录（CAS）", "auth/cas"},
	{"浏览器登录（OAuth2）", "auth/httpsOauth2"},
}

type workspace struct {
	service  *app.Service
	state    *ui.Signal[app.State]
	selected *ui.Signal[string]
	busy     *ui.Signal[bool]
	failure  *ui.Signal[string]
	form     *ui.Signal[*store.Profile]
	remove   *ui.Signal[bool]
	socks    string
	ctx      context.Context
	options  NetworkOptions
	proxyOn  *ui.Signal[bool]
	tunOn    *ui.Signal[bool]
}

type NetworkOptions struct {
	Proxy        *app.ProxyMode
	TUN          *app.TunMode
	StartupError string
}

func View(service *app.Service, socks string, options NetworkOptions) func() {
	return func() {
		state := service.State()
		selected := ""
		if len(state.Profiles) > 0 {
			selected = state.Profiles[0].ID
		}
		w := &workspace{
			service: service, socks: socks,
			state: ui.NewSignalFunc(state, nil), selected: ui.NewSignal(selected),
			busy: ui.NewSignal(false), failure: ui.NewSignal(""), form: ui.NewSignal[*store.Profile](nil),
			remove:  ui.NewSignal(false),
			options: options, proxyOn: ui.NewSignal(false), tunOn: ui.NewSignal(false),
		}
		c := ui.Current()
		ctx, cancel := context.WithCancel(context.Background())
		w.ctx = ctx
		ui.OnCleanup(cancel)
		go func() {
			for {
				select {
				case <-service.Changes():
					state := service.State()
					c.Post(func() {
						if ctx.Err() == nil {
							w.state.Set(state)
						}
					})
				case <-ctx.Done():
					return
				}
			}
		}()
		w.render()
	}
}

func (w *workspace) run(action func() error, done func()) {
	if w.busy.Peek() {
		return
	}
	w.failure.Set("")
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
				w.failure.Set(err.Error())
				return
			}
			if done != nil {
				done()
			}
		})
	}()
}

func lookup(state app.State, id string) app.ProfileState {
	for _, profile := range state.Profiles {
		if profile.ID == id {
			return profile
		}
	}
	return app.ProfileState{}
}

func (w *workspace) render() {
	c := ui.Current()
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Palette.Background)).Children(func() {
		ui.Row().Style(fillRow, style.PaddingX(24), style.PaddingY(16)).Children(func() {
			ui.Text("Mingin").Style(heading)
			ui.Text(func() string {
				online := 0
				for _, p := range w.state.Get().Profiles {
					if p.Status == app.Online {
						online++
					}
				}
				return fmt.Sprintf("%d 个在线", online)
			}).Style(muted, style.Grow(1))
			if w.options.Proxy != nil {
				ui.Button(func() string {
					if w.proxyOn.Get() {
						return "关闭系统代理"
					}
					return "启用系统代理"
				}).Disabled(w.busy).OnClick(w.toggleSystemProxy)
			}
			if w.options.TUN != nil {
				ui.Button(func() string {
					if w.tunOn.Get() {
						return "关闭 TUN"
					}
					return "启用 TUN"
				}).Disabled(w.busy).OnClick(w.toggleTUN)
			}
			if w.socks == "" {
				ui.Text("SOCKS5 未能监听 " + network.DefaultSOCKSAddress).Style(muted)
			} else {
				ui.Text("SOCKS5  " + w.socks).Style(muted)
				ui.Button("复制地址").OnClick(func() { c.Clipboard().SetText("socks5://" + w.socks) })
			}
		})
		ui.Divider()
		if w.options.TUN != nil {
			ui.Show(w.tunOn, func() {
				ui.Text("TUN 转发 IPv4 TCP。接入点或应用变更后，重新启用 TUN 可更新系统路由。").Style(muted, style.PaddingX(24), style.PaddingY(8))
			})
		}
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Grow(1)).Children(func() {
			w.sidebar()
			ui.Divider()
			ui.ScrollView().Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill)).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Padding(24), style.Gap(16)).Children(func() {
					if w.options.StartupError != "" {
						ui.Text(w.options.StartupError)
					}
					ui.Show(func() bool { return w.failure.Get() != "" && w.form.Get() == nil }, func() {
						ui.Text(w.failure)
					})
					w.conflict()
					ui.DynamicOn(func() string { return w.selected.Get() }, func(id string) {
						if id == "" {
							ui.Text("添加第一个接入点").Style(heading)
							ui.Text("准备好 aTrust 网关地址和登录账号后，即可连接内网应用。").Style(muted)
							return
						}
						w.detail(id)
					})
				})
			})
		})
	})
	w.profileForm()
	ui.Dialog(w.remove, func(panel ui.Element) {
		panel.Style(style.Padding(20), style.Gap(14), style.Width(330)).Children(func() {
			ui.Text("删除接入点？").Style(heading)
			ui.Text("此操作会移除该接入点的配置和已保存的凭据。").Style(muted)
			ui.Row().Style(fillRow).Children(func() {
				ui.Button("取消").OnClick(func() { w.remove.Set(false) })
				ui.Button("删除").Disabled(w.busy).OnClick(func() {
					id := w.selected.Peek()
					w.run(func() error { return w.service.DeleteProfile(id) }, func() {
						w.remove.Set(false)
						w.selected.Set("")
					})
				})
			})
		})
	})
}

func (w *workspace) toggleSystemProxy() {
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
	}, nil)
}

func (w *workspace) toggleTUN() {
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
	}, nil)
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

func (w *workspace) sidebar() {
	ui.Column().Style(style.Width(225), style.Height(style.Fill), style.Padding(16), style.Gap(12)).Children(func() {
		ui.Row().Style(fillRow).Children(func() {
			ui.Text("接入点").Style(section, style.Grow(1))
			ui.Button("添加").OnClick(func() {
				w.failure.Set("")
				w.form.Set(&store.Profile{ID: rand.Text(), Method: "auth/psw"})
			})
		})
		ui.ScrollView().Style(style.Width(style.Fill), style.Grow(1)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				ui.For(func() []string {
					profiles := w.state.Get().Profiles
					ids := make([]string, 0, len(profiles))
					for _, profile := range profiles {
						ids = append(ids, profile.ID)
					}
					return ids
				}, func(id string) string { return id }, func(id string) {
					ui.Button(func() string {
						p := lookup(w.state.Get(), id)
						return p.Name + " · " + string(p.Status)
					}).Style(style.Width(style.Fill), style.When(func() bool { return w.selected.Get() == id }, style.Background(style.Palette.Surface), style.BorderColor(style.Palette.Accent), style.BorderWidth(1))).OnClick(func() {
						w.selected.Set(id)
						w.failure.Set("")
					})
				})
			})
		})
	})
}

func (w *workspace) profileForm() {
	ui.DialogFor(w.form, func(profile *store.Profile, panel ui.Element) {
		name := ui.NewSignal(profile.Name)
		gateway := ui.NewSignal(profile.Gateway)
		username := ui.NewSignal(profile.Username)
		domain := ui.NewSignal(profile.Domain)
		phone := ui.NewSignal(profile.Phone)
		remember := ui.NewSignal(profile.Remember)
		labels := make([]string, 0, len(loginMethods))
		index := 0
		for i, choice := range loginMethods {
			labels = append(labels, choice.label)
			if choice.id == profile.Method {
				index = i
			}
		}
		method := ui.NewSignal(labels[index])
		panel.Style(style.Padding(22), style.Width(430), style.Gap(10)).Children(func() {
			ui.Text("接入点设置").Style(heading)
			ui.TextInput(name).Placeholder("名称").Label("名称").Style(style.Width(style.Fill))
			ui.TextInput(gateway).Placeholder("vpn.example.com").Label("网关地址").Style(style.Width(style.Fill))
			ui.Select(method, labels).Label("认证方式")
			ui.Show(func() bool { return method.Get() == labels[0] }, func() {
				ui.TextInput(username).Placeholder("账号").Label("账号").Style(style.Width(style.Fill))
			})
			ui.Show(func() bool { return method.Get() == labels[1] }, func() {
				ui.TextInput(phone).Placeholder("手机号").Label("手机号").Style(style.Width(style.Fill))
			})
			ui.TextInput(domain).Placeholder("认证域（可选）").Label("认证域").Style(style.Width(style.Fill))
			ui.Checkbox(remember, "在系统凭据库中记住登录信息")
			ui.Show(func() bool { return w.failure.Get() != "" }, func() { ui.Text(w.failure) })
			ui.Row().Style(fillRow).Children(func() {
				ui.Button("取消").Disabled(w.busy).OnClick(func() { w.form.Set(nil); w.failure.Set("") })
				ui.PrimaryButton("保存接入点").Disabled(w.busy).OnClick(func() {
					selected := loginMethods[slices.Index(labels, method.Peek())]
					next := store.Profile{ID: profile.ID, Name: name.Peek(), Gateway: gateway.Peek(), Username: username.Peek(), Domain: domain.Peek(), Phone: phone.Peek(), Method: selected.id, Remember: remember.Peek()}
					w.run(func() error { return w.service.SaveProfile(next) }, func() {
						w.form.Set(nil)
						w.selected.Set(next.ID)
					})
				})
			})
		})
	})
}

func (w *workspace) conflict() {
	ui.DynamicOn(func() *routing.Conflict { return w.state.Get().Conflict }, func(conflict *routing.Conflict) {
		if conflict == nil {
			return
		}
		ui.Column().Style(style.Width(style.Fill), style.Gap(10), style.Padding(14), style.Radius(8), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
			ui.Text("为冲突目标指定接入点").Style(section)
			ui.Text(conflict.Target.Address()).Style(muted)
			ui.Row().Style(fillRow).Children(func() {
				for _, id := range conflict.Candidates {
					ui.Button(func() string { return lookup(w.state.Get(), id).Name }).Disabled(w.busy).OnClick(func() {
						w.run(func() error { return w.service.Choose(conflict.Target, id) }, nil)
					})
				}
			})
		})
	})
}

func (w *workspace) detail(id string) {
	profile := func() app.ProfileState { return lookup(w.state.Get(), id) }
	ui.Text(func() string { return profile().Name }).Style(heading)
	ui.Text(func() string { return profile().Gateway + " · " + string(profile().Status) }).Style(muted)
	ui.Show(func() bool { return profile().Problem != "" }, func() {
		ui.Text(func() string { return profile().Problem })
	})
	ui.DynamicOn(func() app.Status { return profile().Status }, func(status app.Status) {
		switch status {
		case app.Offline:
			passphrase := ui.NewSignal("")
			ui.Show(func() bool { return profile().Method == "auth/psw" }, func() {
				ui.TextInput(passphrase).Password(true).Placeholder("密码").Label("密码").Style(style.Width(style.Fill))
			})
			ui.Row().Style(fillRow).Children(func() {
				ui.PrimaryButton("登录").Disabled(w.busy).OnClick(func() {
					value := passphrase.Peek()
					passphrase.Set("")
					w.run(func() error { return w.service.Connect(id, value) }, nil)
				})
				ui.Button("编辑").OnClick(func() {
					current := lookup(w.state.Peek(), id).Profile
					w.failure.Set("")
					w.form.Set(&current)
				})
				ui.Button("删除…").OnClick(func() { w.remove.Set(true) })
				ui.Show(func() bool { return profile().Remember }, func() {
					ui.Button("清除登录信息").Disabled(w.busy).OnClick(func() { w.run(func() error { return w.service.Disconnect(id, true) }, nil) })
				})
			})
		case app.Connecting:
			ui.Button("取消登录").OnClick(func() { w.run(func() error { return w.service.Disconnect(id, false) }, nil) })
		case app.Online:
			ui.Row().Style(fillRow).Children(func() {
				ui.Button("断开").Disabled(w.busy).OnClick(func() { w.run(func() error { return w.service.Disconnect(id, false) }, nil) })
				ui.Button("退出登录").Disabled(w.busy).OnClick(func() { w.run(func() error { return w.service.Disconnect(id, true) }, nil) })
			})
		}
	})
	ui.DynamicOn(func() uint64 {
		if prompt := profile().Pending; prompt != nil {
			return prompt.ID
		}
		return 0
	}, func(promptID uint64) {
		if promptID != 0 {
			w.challenge(id, lookup(w.state.Peek(), id).Pending)
		}
	})
	ui.Divider()
	ui.Text("应用").Style(section)
	ui.Show(func() bool { return len(profile().Resources) == 0 }, func() {
		ui.Text(func() string {
			if profile().Status == app.Online {
				return "网关没有发布可用应用。"
			}
			return "登录后查看网关发布的应用。"
		}).Style(muted)
	})
	ui.For(func() []string {
		seen := make(map[string]bool)
		var ids []string
		for _, r := range profile().Resources {
			if !seen[r.AppID] {
				seen[r.AppID] = true
				ids = append(ids, r.AppID)
			}
		}
		slices.Sort(ids)
		return ids
	}, func(id string) string { return id }, func(appID string) {
		ui.Row().Style(fillRow, style.PaddingY(8)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
				ui.Text(appID).Style(section)
				ui.Text(func() string { return addresses(profile().Resources, appID) }).Style(muted)
			})
			ui.Button(func() string {
				if profile().Disabled[appID] {
					return "启用"
				}
				return "停用"
			}).Disabled(w.busy).OnClick(func() {
				enabled := lookup(w.state.Peek(), id).Disabled[appID]
				w.run(func() error { return w.service.SetEnabled(id, appID, enabled) }, nil)
			})
		})
		ui.Divider()
	})
}

func addresses(resources []routing.Resource, id string) string {
	var values []string
	for _, r := range resources {
		if r.AppID != id {
			continue
		}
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
		value := host + " · " + ports + " " + r.Protocol
		if !slices.Contains(values, value) {
			values = append(values, value)
		}
	}
	return strings.Join(values, "\n")
}

func (w *workspace) challenge(id string, prompt *app.Prompt) {
	challenge := prompt.Challenge
	text := ui.NewSignal("")
	var points [][2]int
	var imageWidth, imageHeight int
	ui.Column().Style(style.Width(style.Fill), style.Padding(14), style.Gap(9), style.Radius(8), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
		ui.Text("完成登录验证").Style(section)
		if challenge.Message != "" {
			ui.Text(challenge.Message).Style(muted)
		}
		if len(challenge.Image) > 0 {
			bitmap, err := ui.DecodeBitmap(challenge.Image)
			if err == nil {
				width, height := ui.ImageSize(bitmap)
				imageWidth, imageHeight = int(width), int(height)
				if width > 320 {
					height = height * 320 / width
					width = 320
				}
				image := ui.Image(bitmap).Style(style.Width(width), style.Height(height))
				if challenge.Kind == "click-captcha" {
					count := ui.NewSignal(0)
					image.OnPointer(func(event ui.PointerEvent) {
						if event.Kind == ui.PointerPress && event.Button == 0 && event.X >= 0 && event.X < width && event.Y >= 0 && event.Y < height {
							points = append(points, [2]int{int(event.X * float32(imageWidth) / width), int(event.Y * float32(imageHeight) / height)})
							count.Set(len(points))
						}
					})
					ui.Textf("已选 %d 处", count).Style(muted)
					ui.Button("重选").OnClick(func() { points = nil; count.Set(0) })
				}
			} else {
				ui.Text("无法显示验证码图片，请重新登录。")
			}
		}
		if challenge.Kind == "external" {
			c := ui.Current()
			ui.Button("打开浏览器").OnClick(func() { c.OpenURL(challenge.URL) })
		}
		if challenge.Kind != "click-captcha" {
			label := "验证码"
			if challenge.Kind == "external" {
				label = "认证完成后的回调地址"
			}
			ui.TextInput(text).Password(true).Placeholder(label).Label(label).Style(style.Width(style.Fill))
		}
		ui.PrimaryButton("提交验证").OnClick(func() {
			if (challenge.Kind == "click-captcha" && len(points) == 0) || (challenge.Kind != "click-captcha" && strings.TrimSpace(text.Peek()) == "") {
				return
			}
			w.service.Answer(id, prompt.ID, atrust.Answer{Text: strings.TrimSpace(text.Peek()), Points: slices.Clone(points), Width: imageWidth, Height: imageHeight})
			text.Set("")
		})
	})
}
