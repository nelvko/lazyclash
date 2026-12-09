# 验证指南

从仓库根目录运行命令。宿主构建需要 Go 1.26 或更新版本、Python 3 和 Make。Linux 服务与 TUN 的端到端测试会安装内核、操作服务和网络设备，应使用专用虚拟机。

## 本地检查

```sh
make check
make race
make build
python3 -m unittest discover -s scripts -p 'test_*.py'
```

`make check` 对主模块和项目固定的 Ultraviolet 依赖运行 Go 测试与 vet。`make race` 对同一组包运行竞态检测。Python 测试覆盖终端画面解析、下载请求审计、Go 构建缓存和测试产物保留。

已有与宿主架构匹配的 Mihomo 时，可单独运行控制 API 和配置集成测试。将环境变量指向实际的可执行文件。

```sh
LAZYCLASH_TEST_MIHOMO=/absolute/path/to/mihomo \
  ./scripts/project-go test ./internal/mihomo/controller -run 'TestMihomo.*Integration$' -count=1 -v
```

分享链接转换的测试矩阵可以在 Linux 用实际 Mihomo 验证。它为十二类链接各生成一份配置并运行内核的 `-t` 检查，不启动服务或连接节点：

```sh
LAZYCLASH_TEST_MIHOMO=/absolute/path/to/mihomo \
  ./scripts/project-go test ./internal/tui -run '^TestNodeShareLinkMihomoIntegration$' -count=1 -v
```

## 真实终端

概览、设置、代理、连接、规则和日志都有独立的 PTY 脚本。以下示例在终端中运行概览测试夹具，检查中文界面在不同尺寸下的渲染与交互。

```sh
python3 scripts/overview-pty.py --lang zh-Hans --profile truecolor --scenario running
```

macOS 和 Linux 均可检查产品启动时的终端配色。

```sh
make build
python3 scripts/theme-pty.py --binary "$PWD/bin/lazyclash" --colors-only
```

订阅导入和通知场景需要在 Linux 以普通用户运行，并指定可执行的本地 Mihomo。脚本会在临时实例中安装内核，让它保持停止，再检查真实的订阅导入、更新或通知。先将测试夹具构建到产品二进制旁边。

```sh
make build
./scripts/project-go build -o bin/lazyclash-fixture ./scripts/fixture
python3 scripts/profiles-pty.py --binary "$PWD/bin/lazyclash" --mihomo-bin "$MIHOMO"
python3 scripts/theme-pty.py --binary "$PWD/bin/lazyclash" --mihomo-bin "$MIHOMO" --notifications-only
```

`MIHOMO` 是这台 Linux 测试机上内核的绝对路径。订阅脚本加上 `--drag-only` 可单独验证卡片排序。各 PTY 脚本的 `--help` 列出可选的语言、颜色和场景。

## Linux 虚拟机

在 macOS 上用 `orb list` 选一台已有的专用 OrbStack VM，将其名称赋给 `VM`。通用 Linux 检查需要普通用户和 Python 3。脚本在宿主构建对应架构的测试程序，再到 VM 中按包执行。

```sh
./scripts/verify-linux.sh "$VM"
```

### systemd 和真实 Mihomo

使用用户 manager 可用、已启用 linger 的 systemd VM。用户服务验收通过独立的测试夹具注入随机服务名、临时数据目录和本机端口，检查安装、升级、配置应用、控制 API、终端交互及退出清理。默认直连下载官方内核。需要沿用 VM 的 HTTP(S) 代理环境时，使用第二条命令。

```sh
./scripts/e2e.sh "$VM"
# 使用环境代理时运行
./scripts/e2e.sh "$VM" --download-method environment
```

局域网访问用例从设置弹窗保存，在 VM 内用 `ss` 核对 Mihomo 的 TCP 和 UDP 监听，并通过 OrbStack 的 `mac curl` 从 macOS 宿主机请求 VM 内的回环 HTTP 服务。开启并绑定虚拟机网卡后应返回 HTTP 200，关闭后仅回环可用。用例同时开启所有接口并补齐临时实例缺失的 GeoSite 数据，以触发需要重启的保存。选择「返回编辑」后进程继续运行，确认「应用并重启」后，用户服务日志应只新增一次停止和一次启动，且 PID 随之变化。

同一套件还会在独立的普通用户实例中通过设置页验证三种恢复行为。

- **TCP 保活**关闭后，新建 SOCKS 连接的服务端没有保活计时器。重新开启后，从 Linux TCP 表读取首次探测前的 3 秒和发送探测后重新计时的 11 秒。
- **外部控制**停用时，HTTP 和 HTTPS 均拒绝连接，私有 Unix 套接字仍可管理内核。重新开启后，测试使用 VM 内 `openssl` 生成的临时证书验证 TLS，并检查原 API 密钥、CORS 私有网络响应头和自定义 DoH 路径返回的本地 DNS 记录。普通用户实例在内核停止时验证保存的非零路由标记，运行时使用标记 0。
- **免验证网段**配置为 `127.0.0.2/32`。删除最后一个账号后，两个测试来源都可匿名访问。添加新账号后，该网段仍可匿名访问，另一个来源匿名请求返回 HTTP 407，使用新账号返回 HTTP 200。

可在同一类虚拟机上使用已有的真实 Mihomo 单独运行配置验收。将 Linux 架构匹配的产品和测试夹具 `lazyclash-fixture` 放在同一目录。脚本创建独立实例和用户服务，检查 YAML 合并、订阅刷新、规则意图保留、热加载及回滚。

```sh
python3 scripts/configuration-e2e.py --binary "$PWD/bin/lazyclash" --mihomo-bin "$MIHOMO"
```

用户与 root 实例并存、主机 TUN 及故障恢复使用发行包验收。在宿主执行 `make package VERSION=dev`，解压与 VM 架构匹配的归档。传入宿主上解压出的 lazyclash 和 VM 内已有的 Mihomo，两者均使用绝对路径。此场景需要 VM 内的免密码 sudo 和空闲的测试资源。

主机 TUN 用例检查 IPv4 HTTP 转发、DNS 劫持和停止后的资源清理。VM 有全局 IPv6 地址时，也验证 IPv6 HTTP 流量经过 TUN。验证 IPv4-only 启动时，使用没有全局 IPv6 地址的专用 VM。

```sh
./scripts/service-scopes-e2e.sh "$VM" /absolute/packaged/lazyclash /absolute/vm/mihomo
```

### 无 systemd 的内置托管

在专用 Alpine VM 中验证监护进程、退出 SSH 后的运行状态、异常重启、用户与 root 实例并存，以及 TUN 清理。环境需要 iproute2、Python 3 和 OpenSSH。将仓库的 `scripts/` 放在 VM 中，并把匹配该机架构的 `lazyclash`、`lazyclash-fixture` 和 `mihomo` 放在同一目录。增加可执行的 `mihomo-old` 可验证实际换版。

```sh
sudo python3 scripts/builtin-e2e.py /absolute/path/to/test-binaries --evidence /tmp/lazyclash-builtin-evidence
```

## 结果和证据

经统一记录器运行的测试将最近一次摘要写入 `.test-artifacts/managed/summaries/`。失败材料保存在 `.test-artifacts/managed/failures/`，共用 2 GB 预算。支持截图的 PTY 脚本可加 `--png --keep-artifacts --output 目录` 导出画面。向他人分享前应检查订阅地址、API 密钥和原始配置是否已脱敏。

2026 年 12 月 2 日的端到端验收覆盖 Debian 12/arm64 的 systemd 后端和 Alpine 3.23.8/arm64 的内置后端，使用 Mihomo v1.19.33。两个发行架构均已验证打包。上述服务、SSH 和 TUN 运行结果来自 arm64。历史逐次记录可在本文件的 Git 历史中查阅。
