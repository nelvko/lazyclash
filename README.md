# lazyclash

lazyclash 是 Linux 上的 [Mihomo](https://github.com/MetaCubeX/mihomo) TUI 客户端，可以导入订阅、切换节点和启停代理。

## 主要功能

- 导入订阅链接或本地 YAML 配置，在多份配置之间切换。
- 测量节点延迟，在策略组中选择节点，切换规则、全局或直连模式。
- 查看实时流量、活动连接和日志，了解请求匹配了哪条规则、经过了哪个节点。
- 在界面中安装、更新和启停 Mihomo，也可以用命令行查看状态或诊断连接问题。

## 快速开始

内核管理支持 Linux amd64 和 arm64。已有对应架构的构建包时，解压后运行 `./lazyclash`。从源码运行需要 Go 1.26 或更新版本、Python 3 和 Make。

```sh
git clone https://github.com/nelvko/lazyclash.git
cd lazyclash
make run
```

1. 在「概览」中安装 Mihomo。
2. 在「订阅」中导入链接或本地配置。导入时按钮显示「导入中」。快照保存后，卡片显示校验进度，结束时只弹一次结果通知。空库首条校验通过后自动选用。已有订阅时，新订阅自动用已保存的快照校验，当前订阅继续使用。卡片会显示校验失败的原因，点「重试」可再次校验这份快照。
3. 回到「概览」启动内核。状态显示「运行中」后，可在「代理」页选择节点。

如果启动时提示需要启用 linger，可运行 `loginctl enable-linger "$(id -un)"`，再回到概览启动内核。要让当前 Shell 使用代理，可在概览的网络设置中开启「终端代理」。

从源码构建后，运行 `./bin/lazyclash --help` 可查看命令行用法。
