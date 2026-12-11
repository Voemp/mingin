package app_test

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"mingin/internal/app"
)

type fakeSystemProxy struct {
	address string
	restore error
}

func (f *fakeSystemProxy) Enable(_ context.Context, address string) error {
	conn, err := net.DialTimeout("tcp", address, time.Second)
	if err != nil {
		return err
	}
	_ = conn.Close()
	f.address = address
	return nil
}

func (f *fakeSystemProxy) Disable(_ context.Context) error {
	if f.restore != nil {
		return f.restore
	}
	f.address = ""
	return nil
}

func TestProxyModeIsExclusiveWithTun(t *testing.T) {
	ctx := context.Background()
	settings := &fakeSystemProxy{}
	mode := app.NewProxyMode(settings, func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("test destination")
	})
	peer := &fakePeer{active: true}
	mode.WithPeer(peer)
	if err := mode.Set(ctx, true); err == nil || !strings.Contains(err.Error(), "TUN") {
		t.Fatalf("TUN 开启时应拒绝启用系统代理，实际 %v", err)
	}
	if mode.Active() {
		t.Fatal("拒绝后系统代理不应启用")
	}
	peer.active = false
	t.Cleanup(func() { _ = mode.Close(ctx) })
	if err := mode.Set(ctx, true); err != nil {
		t.Fatal(err)
	}
	if !mode.Active() {
		t.Fatal("TUN 关闭后系统代理应能启用")
	}
}

func TestSystemProxyKeepsListenerUntilRestore(t *testing.T) {
	ctx := context.Background()
	settings := &fakeSystemProxy{}
	mode := app.NewProxyMode(settings, func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("test destination")
	})
	t.Cleanup(func() { settings.restore = nil; _ = mode.Close(ctx) })
	if err := mode.Set(ctx, true); err != nil {
		t.Fatal(err)
	}
	address := settings.address
	settings.restore = errors.New("test restore error")
	if err := mode.Set(ctx, false); !errors.Is(err, settings.restore) {
		t.Fatalf("应返回恢复失败，实际 %v", err)
	}
	conn, err := net.DialTimeout("tcp", address, time.Second)
	if err != nil {
		t.Fatalf("系统代理仍指向 %s，监听器应继续工作：%v", address, err)
	}
	_ = conn.Close()
	settings.restore = nil
	if err := mode.Set(ctx, false); err != nil || settings.address != "" || mode.Active() {
		t.Fatalf("重试后未恢复系统代理：%v", err)
	}
	if conn, err := net.DialTimeout("tcp", address, time.Second); err == nil {
		conn.Close()
		t.Fatal("系统设置已恢复，本地监听仍在运行")
	}
}
