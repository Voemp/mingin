package main

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"mingin/internal/app"
	"mingin/internal/network"
	"mingin/internal/store"
	"mingin/internal/ui"
)

func TestWorkspace(t *testing.T) {
	service, err := app.Open(filepath.Join(t.TempDir(), "config.json"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	if err := service.SaveProfile(store.Profile{ID: "test", Name: "办公网", Gateway: "vpn.example.com", Method: "auth/psw"}); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(workspace.View(service, network.DefaultSOCKSAddress, workspace.NetworkOptions{}), 920, 640)
	defer tt.Close()
	if !tt.HasText("办公网") || !tt.HasText("https://vpn.example.com · 未连接") {
		t.Fatalf("接入点未显示，当前文本 %q", tt.Texts())
	}
	if err := tt.Click("复制地址"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != "socks5://127.0.0.1:1080" {
		t.Fatalf("复制的 SOCKS5 地址为 %q", got)
	}
	if err := tt.Click("添加"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("接入点设置") {
		t.Fatalf("接入点设置未打开，当前文本 %q", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("接入点设置") {
		t.Fatal("取消后仍显示接入点设置")
	}
	if untracked := tt.Untracked(); len(untracked) != 0 {
		t.Errorf("发现未跟踪的信号读取 %v", untracked)
	}
	if effects := tt.StaticEffects(); len(effects) != 0 {
		t.Errorf("发现无依赖的 effect %v", effects)
	}
}
