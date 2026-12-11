# Mingin

Mingin 是一个使用 MyGo 原生 Go 界面的桌面 aTrust 客户端，面向 Windows 和 macOS。它使用 zju-connect 的公开接口管理多个接入点，并按网关发布的应用资源分流。 [zju-connect](https://github.com/Mythologyli/zju-connect)

## 当前功能

- 在同一窗口连接多个接入点，分别管理登录、会话和应用开关。
- 通过 `socks5://127.0.0.1:1080` 接入。mihomo 可以将内网目标交给这个入口。目标匹配多个接入点时，在窗口里指定归属。
- 在 Windows 和 macOS 上使用系统代理。普通 HTTP 和 HTTPS CONNECT 请求共用同一套分流规则。
- 提供 TUN 数据面开关，可创建 IPv4 接口并转发 IPv4 TCP 流量。系统路由仍需手动配置，连接状态或应用开关变化后需要重新启用 TUN 更新接管网段，UDP、IPv6 和 DNS 接管尚未实现。

系统代理与 TUN 互斥。系统代理恢复和 TUN 实机权限、路由行为、真实网关兼容性仍待 Windows 和 macOS 验收。 [开发文档](DEVELOPMENT.md)

## 从源码运行

在 Windows 或 macOS 上安装 Go 1.27.4 或更新版本，在仓库根目录运行 `go run .`。验证代码时运行以下命令。

```sh
go test ./...
go tool mygo vet .
go tool mygo vet internal/ui
```

## 许可证与致谢

Mingin 使用 GNU Affero General Public License v3.0。 [许可证全文](LICENSE)

协议实现来自 zju-connect。多接入点管理和应用分流的产品设计参考了 aTrustHub。 [zju-connect](https://github.com/Mythologyli/zju-connect) · [aTrustHub](https://github.com/weigram/aTrustHub)
