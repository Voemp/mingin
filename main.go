package main

import (
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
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
	var routes *platform.Routes
	var options workspace.NetworkOptions
	var startupErrors []string
	if platform.ProxySupported() {
		settings, err = platform.OpenProxy(filepath.Join(appDir, "system-proxy.json"))
		if err != nil {
			startupErrors = append(startupErrors, "系统代理恢复失败："+err.Error())
		}
	}
	if tun.Supported() && platform.RoutesSupported() {
		routes, err = platform.OpenRoutes(filepath.Join(appDir, "tun-routes.json"))
		if err != nil {
			startupErrors = append(startupErrors, "TUN 路由恢复失败："+err.Error())
		}
	}
	options.StartupError = strings.Join(startupErrors, "\n")
	for _, problem := range startupErrors {
		logger.Print(problem)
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
	if routes != nil {
		options.TUN = app.NewTunMode(service.IPv4Routes, service.DialContext, nil)
		options.TUN.WithRoutes(routes)
		if options.Proxy != nil {
			app.LinkModes(options.Proxy, options.TUN)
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
