package main

import (
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"mingin/internal/app"
	"mingin/internal/network"
	"mingin/internal/platform"
	"mingin/internal/tun"
	"mingin/internal/ui"
)

func main() {
	logger := log.New(os.Stderr, "mingin: ", log.LstdFlags)
	// zju-connect writes raw gateway errors to the standard logger.
	log.SetOutput(io.Discard)
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		logger.Fatal(err)
	}
	appDir := filepath.Join(configDir, "mingin")
	var settings *platform.Proxy
	var options workspace.NetworkOptions
	if platform.ProxySupported() {
		settings, err = platform.OpenProxy(filepath.Join(appDir, "system-proxy.json"))
		if err != nil {
			options.StartupError = "系统代理恢复失败：" + err.Error()
			logger.Print(options.StartupError)
		}
	}
	service, err := app.Open(filepath.Join(appDir, "config.json"), mygo.Secrets, nil)
	if err != nil {
		logger.Fatal(err)
	}
	defer service.Close()
	socks, err := network.ListenSOCKS(network.DefaultSOCKSAddress, service.DialContext)
	if err != nil {
		logger.Printf("SOCKS5 启动失败：%v", err)
	}
	address := ""
	if socks != nil {
		defer socks.Close()
		address = socks.Addr().String()
	}
	if settings != nil {
		options.Proxy = app.NewProxyMode(settings, service.DialHTTPContext)
		defer func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if err := options.Proxy.Close(ctx); err != nil {
				logger.Printf("还原系统代理失败：%v", err)
			}
		}()
	}
	if tun.Supported() {
		options.TUN = app.NewTunMode(service.IPv4Routes, service.DialContext, nil)
		if options.Proxy != nil {
			options.Proxy.WithPeer(options.TUN)
			options.TUN.WithPeer(options.Proxy)
		}
		defer func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if err := options.TUN.Close(ctx); err != nil {
				logger.Printf("关闭 TUN 失败：%v", err)
			}
		}()
	}
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title: "Mingin", Width: 920, Height: 640, MinWidth: 660, MinHeight: 440,
			StateKey: "main", Content: ui.View(workspace.View(service, address, options)),
		})
	})
	if err := mygo.App.Run(); err != nil {
		logger.Print(err)
	}
}
