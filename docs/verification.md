# 验证入口

## Linux 内置托管（2026-12-02）

Alpine 3.23.8/arm64 专用虚拟机使用 Linux 7.2.12、iproute2、Python 3 和 OpenSSH。从发行包解出的 lazyclash 和测试夹具共享一个专用目录。夹具由 `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 ./scripts/project-go build -o bin/lazyclash-fixture ./scripts/fixture` 构建。目录中的 `mihomo` 为 v1.19.33，`mihomo-old` 为用于验证换版的 v1.19.32。将仓库的 `scripts/` 放在虚拟机中后，在该机运行：

```sh
sudo python3 scripts/builtin-e2e.py /absolute/path/to/test-binaries --evidence /tmp/lazyclash-builtin-evidence
```

- 普通用户从真实 SSH PTY 启动代理，退出 TUI 和最后一个 SSH 会话后重新登录，Mihomo 与监护进程的 PID 均保持。重新打开界面可以切换节点、查看运行状态并停止内核。强杀用户内核后，监护进程拉起新内核，控制 socket 和 HTTP 代理恢复。[160×45 启动结果](../.test-artifacts/builtin-alpine-20261202/overview-started-160x45.png) · [160×45 设置](../.test-artifacts/builtin-alpine-20261202/settings-user-160x45.png) · [80×24 概览](../.test-artifacts/builtin-alpine-20261202/overview-user-80x24.png)
- 用户和 root 实例同时提供 HTTP 代理。系统实例实际内核使用专用非 root 账号，普通代理的有效 capabilities 为零，显式开启 TUN 后为 `CAP_NET_ADMIN` 和 `CAP_NET_RAW`。本地夹具确认 HTTP 与 DNS 流量实际经过主机 TUN。内核就绪前及运行中被强杀、仅监护进程被强杀、两者同时被强杀，以及重试期间显式停止，均核对了双栈规则、路由、设备和归属记录。独立添加的外部规则和用户实例保留。[Alpine 验收记录](../.test-artifacts/builtin-alpine-20261202/alpine-e2e.log)
- 使用本地候选内核时，配置验证失败会在发布前拒绝换版。旧文件摘要、配置代际、两个 PID、控制 API 与实际代理均正常。随后从 v1.19.32 安装 v1.19.33，原进程继续提供代理，显式重启后运行 v1.19.33。另一次升级在确认候选文件、配置代际和事务日志已发布后，让候选在启动时失败。应用恢复 v1.19.32 的摘要、旧代际、控制 API 和真实代理。候选运行期间强杀升级进程后，显式停止能恢复旧文件并清除日志和备份，再次启动时只出现一个内核和一个监护进程。
- Debian 12/arm64 运行 `./scripts/verify-linux.sh proxyctl-e2e`、`./scripts/e2e.sh proxyctl-e2e --download-method environment` 和打包版双作用域验收，覆盖 systemd 用户代理、root TUN、故障清理及真实 PTY。Linux/amd64 和 Linux/arm64 发行归档均已构建并核对 SHA256，运行时验收使用 arm64。

## 中文滚动黑块与 SSH 终端能力（2026-12-01）

macOS 原生窗口运行中文 TUI。每个终端在 80×24 的隔离设置页和实际窗口尺寸的规则页分别接收 120 次滚轮输入。规则页使用 300 条内存测试规则。下表计数来自窗口像素采样。规则页回到同一位置时保留相同的鼠标悬停，逐像素比较前后画面。

| 客户端 | 规则页尺寸 | 设置页 / 规则页采样数 | 滚动时露出默认底色的采样 | 规则页滚回后的差异像素 |
| --- | --- | --- | --- | --- |
| Termius 10.3.0 | 189×48 | 282 / 284 | 0 | 0 |
| Ghostty 1.4.0 | 106×36 | 278 / 281 | 0 | 0 |
| Otty 1.6.5 | 168×54 | 279 / 280 | 0 | 0 |

Termius 对同步输出查询报告不支持，Ghostty 和 Otty 报告支持。另用 Termius 安装包内的 Canvas 渲染器，在 80×24 与 120×24 的实际 ANSI 输出中逐条停在擦除或滚动指令后。旧版分别最多露出 320 和 240 个默认背景格，修复版的 376 个停点均为零。77 个终态对照包含缩放、宽字变短、清空和靠右缘的宽字，可见字符、样式和像素均与参考画面一致。[原生窗口结果](../.test-artifacts/scroll-fix-20261201/native/summary.json) · [分包与终态结果](../.test-artifacts/scroll-fix-20261201/oracle/summary.json)

macOS 本地以及系统 OpenSSH 连接专用 Debian/arm64 测试 VM 各跑了 10 组中文设置页。匿名 `TERM=xterm-256color` 裸启动时画布为 `#2e3842`，显式 `COLORTERM=256color` 时为 `#303030`。已知的 Ghostty、tmux、普通 xterm 与 `NO_COLOR` 也分别检查了输出。SSH 网关默认省略 `SSH_TTY`，测试用实际远端 PTY 的路径设置该变量，并由夹具模拟支持或无应答。收到支持应答的六次滚动均使用同步帧，无应答时也能完成滚动。[本地与 SSH 配色结果](../.test-artifacts/scroll-fix-20261201/ssh/summary.json)

TX 的 Linux/amd64 服务器部署修复版后，用户分别用 Windows Terminal 和 Windows 版 Termius 执行 `ssh tx`，直接运行 `lazyclash`。两端的主题配色均正常，无需手动设置 `COLORTERM=truecolor`。用户在两个客户端滚动中文页面，均未再观察到黑块闪烁或残影。

移除仓库内的 Ultraviolet 副本后，从独立 Go 模块缓存构建的二进制引用 fork 提交 `9e1ad5955d41`。macOS 的 `make check`、`make build` 和 Debian/arm64 虚拟机的全包测试通过。用 Termius 10.3.0 的 Canvas 渲染器重放新版二进制的中文设置页输出，80×24 和 120×24 共 376 个擦除或滚屏停点均未露出默认底色。26 个完整画面与参考画面逐像素相同，滚回起点时差异为零。[fork 版本滚动复测](../.test-artifacts/scroll-fix-20261201/fork/summary.json)

## 测试记录与空间占用

`make test`、`make check`、`make race`、Linux 验证和 PTY 测试在 `.test-artifacts/managed/summaries/` 为每个测试入口保留最近一次的摘要。`make check` 分别记录测试和 vet 结果。通过后回收本次运行的日志、录制和截图。失败记录集中存放在 `.test-artifacts/managed/failures/`，总预算为 2 GB，优先保留最近结束的运行。运行中的测试可暂时使用更多空间。

例如，`python3 scripts/overview-pty.py --lang en --profile truecolor` 会临时构建 TUI 测试程序，结束后自动回收。已有测试程序可通过 `--binary` 复用。需要交付截图时，加上 `--png --keep-artifacts --output 目标目录`，成功后将证据导出到指定目录；单独传入 `--output` 只导出摘要。手动导出的材料和旧版脚本的历史记录由使用者保管。

## 订阅导入的安装门槛

首次安装前，从订阅页选择「前往安装」进入概览。若首页正在查询版本，仍可使用键盘或鼠标导航。卸载后已有订阅继续显示，重新安装后可更新来源。

在 Linux/arm64 的隔离实例用 Mihomo v1.19.33 和回环 HTTP 订阅验证了安装前请求数为零、服务停止时导入 Base64 YAML、内核拒绝无效更新时保留原订阅，以及卸载后的查看和删除。订阅和通知 PTY 脚本中需要导入的场景在 Linux 普通用户下通过 `--mihomo-bin` 指定本地内核，`--colors-only` 可单独检查未安装页面。[未安装，80×24](../.test-artifacts/profile-install-gate/uninstalled-80x24.png) · [已停止，120×32](../.test-artifacts/profile-install-gate/stopped-120x32.png) · [卸载后，80×24](../.test-artifacts/profile-install-gate/retained-80x24.png)

## 订阅卡片拖拽排序

将 `lazyclash-fixture` 构建到产品二进制同目录，用 `python3 scripts/profiles-pty.py --drag-only --binary /absolute/path/to/lazyclash --mihomo-bin /absolute/path/to/mihomo` 在隔离数据目录复验。macOS 真彩 PTY 在 160×40 核对六点与名称之间的一格间距、斜向箭头、Esc 取消和横向释放，在 80×24 核对单列纵向排序。横向测试在目标卡片的更新按钮上松开，检查保存只修改卡片顺序。关闭并重开后检查顺序仍与保存结果一致。[六点把手](../.test-artifacts/profile-grip-spaced/profiles-drag-hover-160x40.png) · [单列拖拽](../.test-artifacts/profile-grip-spaced/profiles-drag-vertical-80x24.png)

去掉 `--drag-only` 可跑完整订阅流程。重复导入用例从设置页直接进入订阅页，等来源输入框获得焦点后提交。macOS 全流程通过，检查同名订阅获得独立 ID 与 `(1)` 后缀，且只请求一次对应来源。整轮共发送 15 次本地 HTTP 请求。

## 设置页和安装向导的下载设置

`python3 scripts/settings-pty.py --download-only` 验证设置页的标签切换、地址预览、连接测试、取消和保存，覆盖中英文及真彩、256 色、无色终端。安装向导用 `scripts/onboarding-pty.py --binary <TUI 测试程序> --test-binary --scenario options` 验证相同操作。保存新的下载方式后会再查询一次最新稳定版。用例核对查询次数，并检查预检、安装、启动的调用次数均为零。

`python3 scripts/i18n-pty.py bin/lazyclash` 使用真实客户端和临时数据目录，从设置页保存指定代理后重新启动，在中文安装入口核对原地址。切换到直连后取消，再次读取偏好文件确认原值。四种显式代理协议的请求由 `internal/downloadnet` 中的本地 HTTP、HTTPS 和 SOCKS 隧道测试验证。在专用 Debian/arm64 测试机上，`./scripts/verify-linux.sh proxyctl-e2e` 通过全包测试，`./scripts/e2e.sh proxyctl-e2e` 通过直连模式的真实安装、升级和连接测试。

## 未安装内核的概览（2026-11-29）

运行 `scripts/onboarding-pty.py --binary <TUI 测试程序> --test-binary`。安装结果页的 `--scenario success` 验证「查看概览」后服务保持停止，`--scenario start` 验证点击「启动内核」并等待成功后进入运行中的概览，`--scenario start-retry` 验证启动失败后在同一页重试。测试程序用 `./scripts/project-go test -c -o /tmp/lazyclash-tui.test ./internal/tui` 构建。测试后端在下载与启动阶段等待 PTY 确认，便于复查进度条和等待启动的界面。

概览首装 PTY 用例支持 `--scenario options`（摘要、选择器、本地路径）、`check-retry` 与 `check-local`（版本查询失败），以及 `success`、`cancel`、`partial` 和 `geo-cancel`。用 `resume` 与 `restart` 检查统一的「重试」按钮和下一次传输的起始位置。用 `slow-stall` 观察慢速估时、连续十秒没有数据及恢复传输后的速率。这里的进度来自测试后端；`internal/mihomo` 和 `internal/cli` 的本地 HTTP 测试验证真实 Range 请求与回退。可分别用 `--size 160x45`、`--size 80x24` 和 `--size 60x20` 复查布局。

专用 Debian 12/arm64 虚拟机通过了 `./scripts/verify-linux.sh proxyctl-e2e` 全包测试和上述三个尺寸的中文 PTY 成功流程。`./scripts/e2e.sh proxyctl-e2e` 验证了真实 Mihomo 下载、GeoData、systemd 和本地二进制安装 PTY，包括手动返回概览后服务处于已停止状态。

安装卡的 `geo-cancel`、`partial` 和 `success` 用例核对内核与 GeoData 的分组、进度条起点，以及从 0/4 到 4/4 的就绪计数。中文真彩终端使用 160×45、60×36 和 60×20，短屏通过滚动核对安装总用时、文件体积和按钮。英文无色终端另验证断点续传、重新下载和启动重试。[宽屏取消](../.test-artifacts/install-grouped-files/20261130-022421-7dd61f/zh-Hans-truecolor-160x45-geo-cancel-result-files.png) · [窄屏取消](../.test-artifacts/install-grouped-files/20261130-022421-7dd61f/zh-Hans-truecolor-60x36-geo-cancel-result-files.png) · [部分失败](../.test-artifacts/install-grouped-files/20261130-022421-7dd61f/zh-Hans-truecolor-160x45-partial-result-files.png)

用 `--scenario slow-stall` 检查文件速率、剩余时间和整次安装的计时。从内核下载切换到 GeoData 后，核对卡头显示「已安装」、Mihomo 行保留绿色 ✓，GeoData 标题的「下载中 · 已就绪」随文件完成更新。160×45 下，文件名、进度、体积、速率和慢速估时同排。60×36 下，速率和估时显示在体积下一行。宽窄屏都在 GeoData 标题下留一行。卡片标题右侧的「已用时」在停滞时继续走，完成后定格。60×20 用例还会向下滚动，检查时间仍靠右且只出现一次。[宽屏下载内核](../.test-artifacts/install-clock-heading-zh/20261130-025352-bec8ab/zh-Hans-truecolor-160x45-success-download.png) · [宽屏 GeoData 下载](../.test-artifacts/install-geodata-phase/frames/160x45-geo-mid.png) · [窄屏 GeoData 下载](../.test-artifacts/install-geodata-phase/frames/60x20-geo-mid.png)

在 Debian/arm64 专用用户实例中，已通过 `python3 scripts/pty-smoke.py --mode install-local-start --binary "$app" --home "$test_home" --service-name "$test_service" --mihomo-bin "$mihomo" --mixed-port "$mixed" --controller-port "$controller" --output "$test_output"`。将 `lazyclash-fixture` 放在客户端同目录，用 `--mixed-port` 和 `--controller-port` 指定两个空闲端口。实测 Mihomo v1.19.33 本地安装后服务停止，点击「启动内核」后概览显示运行中，独立读取的 systemd 状态为 active 且 PID 有效。结束后用相同的 `LAZYCLASH_HOME` 与 `LAZYCLASH_SERVICE` 依次执行 `lazyclash stop` 和 `lazyclash uninstall` 清理。终端夹具另通过中文真彩 160×45 和 60×20，以及英文无色 80×24 的查看、启动和失败重试。[宽屏双按钮](../.test-artifacts/install-result-actions/20261130-020424-7790ec/zh-Hans-truecolor-160x45-start-success.png) · [窄屏重试](../.test-artifacts/install-result-actions/20261130-020424-7790ec/zh-Hans-truecolor-60x20-start-retry-start-error.png)

## GeoData 校验、订阅换源与恢复

在专用 OrbStack Linux VM 上运行 `./scripts/service-scopes-e2e.sh "$VM" /absolute/linux/lazyclash /absolute/vm/mihomo --geodata-only`。脚本为普通用户和系统各建一个随机命名的实例，使用本地 HTTP 服务提供两份同名 GeoSite 库。两份库的 `cn` 分类匹配不同的测试域名，实际代理请求能够识别内核使用了哪一份。

Debian/arm64 与真实 Mihomo v1.19.33 已验证未选中订阅的校验不会写入活动目录、来源不可用时保留原进程、显式切换以及同一订阅刷新换源后的路由结果。两种 scope 都在候选配置和数据库发布后占用测试控制端口，验证就绪失败时同时恢复配置与数据库。随后在同一阶段用 SIGKILL 终止管理进程，确认下一次管理操作可在旧源离线时恢复服务及原路由。测试会核对数据库权限，并清理专用 unit、账号和文件。[双作用域验收记录](../.test-artifacts/service-scopes-geodata-e2e.log)

在两种作用域下，通过真实 TUI 的「设置 → 资源与缓存」更新同一 URL 的 GeoSite 后，Mihomo 保持原 PID，并立即按新库匹配域名。测试延迟第二次下载，点击「停止等待」后才释放响应，确认内核自行完成更新。停机补齐用例检查四份默认数据库及其 SHA-256，第二次补齐应产生零个下载请求。随后导入两份订阅，分别启用 MMDB 和 DAT 模式，以真实请求核对 GEOSITE、GEOIP 和 IP-ASN 规则。[运行中 160×45](../.test-artifacts/geodata-final/pty-geo-running-160x45.png) · [停止时 80×24](../.test-artifacts/geodata-final/pty-geo-stopped-80x24.png)

## 概览卡片布局与出口 IP（2026-11-27）

在原生终端窗口中运行 Linux/arm64 TUI，以固定示例数据截图。160×48 时，路由模式与 IP 信息的底色在右栏连续，IP 信息与左栏运行环境对齐，实时流量在最下方占满两列。80×32 时，卡片依次纵向排列，滚动即可查看下方的流量图。[160×48 宽屏](../.test-artifacts/overview-route-ip/native/overview-160x48.png) · [80×32 窄屏](../.test-artifacts/overview-route-ip/native/overview-80x32.png)

中文真彩和英文无色 PTY 都验证了路由和 IP 卡各自的焦点、进入卡片、刷新失败与重试。中文真彩 PTY 还覆盖从 160×45 缩到 40×16 后再恢复的流量卡。`make check` 和专用 Linux/arm64 虚拟机全包测试均通过。[Linux 测试记录](../.test-artifacts/overview-layout-linux-final.log)

## 概览出口 IP 信息卡（2026-11-27）

概览 PTY 使用示例地址和组织名称。160×45 和 120×32 下，「IP 信息」与左侧「运行环境」的宽度、高度和顶边一致。80×24 下，两卡按上下顺序获得键盘焦点。中文真彩和英文无色终端中，首次自动查询后按 Enter 刷新，模拟服务返回失败时焦点保留在「刷新」，再次按 Enter 后显示新的示例地址。内核停止场景记录到零次 IP 查询。专用 Debian 12/arm64 虚拟机通过全包测试。另用启用代理鉴权的临时 Mihomo 实例实际查询 `ipwho.is`，成功读回 IP、国家、地区、城市、服务商、组织、ASN 和时区。[160×45 双列截图](../.test-artifacts/ip-information/screens/overview-160x45-cards.png) · [80×32 单列截图](../.test-artifacts/ip-information/screens/overview-80x32-cards.png)

## 首版 CLI 与 Shell 集成（2026-11-27）

Linux/arm64 使用真实 Mihomo 和 systemd。普通终端以裸命令打开 TUI，重定向输入或输出时返回 2。`status` 默认输出本地化摘要，`status --json` 仍可由脚本读取。真实 PTY 中拒绝升级返回 1 并保留 v1.19.33，确认后升级至 v1.19.34，原本停止的服务保持停止，再次升级返回 0。进程收到 SIGINT、SIGTERM 后完成清理，分别返回 130、143。[交互升级结果](../.test-artifacts/cli-release/upgrade-terminal.log)

完整端到端测试还覆盖了正在运行的服务。`upgrade --check` 保留原 PID，`upgrade --yes` 重启至审阅过的版本并恢复控制 API。订阅应用与回滚、节点选择、规则、日志、连接和端口设置均通过，退出后确认专用 unit 已移除，测试端口已释放。Linux amd64 和 arm64 发行包均已构建并核对 SHA256，实际 Linux 运行验证使用 arm64。[端到端结果](../.test-artifacts/e2e.log) · [清理回执](../.test-artifacts/cleanup.txt) · [Linux 测试](../.test-artifacts/cli-final-linux.log)

发行包在 Bash、Zsh、Fish 的七种启动配置中加载成功。三个 Shell 都验证了双会话隔离、首次激活、变更端口、关闭时精确恢复原变量，以及在已接管的终端卸载后移除初始化引用。[启动测试](../.test-artifacts/cli-release/shell-nf9j8gtx/startup/summary.json) · [卸载结果](../.test-artifacts/cli-release/shell-nf9j8gtx/active-uninstall.json)

双作用域验收使用隔离 VM 和实际发行二进制。普通用户以环境变量隔离测试实例，root 使用发行默认实例。测试前确认数据、unit 和账号不存在。另一个仅用于竞争场景的测试构建使用独立默认服务名。验收覆盖资源归属、内核异常退出后的重启、TUN 与 DNS、配置损坏时的停止及资源释放。root TUI 在 120×36 和 80×24 下均默认取消开启主机 TUN。[完整作用域验收](../.test-artifacts/service-scopes-e2e.log) · [TUN 确认测试](../.test-artifacts/service-scopes-ui-e2e.log)

## 概览内核卡的管理与启停（2026-11-27）

160×45 中文真彩色 PTY 中，用键盘激活概览「管理 ›」，设置页显示内核管理卡并聚焦「已安装版本」。按 Enter 打开版本详情，按 Esc 返回版本行，再按 Esc 回到概览的「管理 ›」。80×24 下，鼠标点击同一入口即可看到内核管理标题、当前版本和「检查更新」，按一次 Esc 返回概览入口。完整概览脚本另通过英文无色的服务状态未知场景及中文 256 色的版本不一致场景。[宽屏键盘跳转](../.test-artifacts/core-manage-settings/core-management-160x45.png) · [窄屏鼠标跳转](../.test-artifacts/core-manage-settings/core-management-80x24.png) · [窄屏返回概览](../.test-artifacts/core-manage-settings/overview-return-80x24.png)

150×48 的中文真彩色终端中，内核卡底部的状态和启停按钮上方保留一行空白。由真实 PTY 字符格重绘的卡片截图与确认稿逐像素相同（671×200 像素）。80×24 的紧凑卡片与上版截图也逐像素相同，运行时长仍在状态行下方。调整留白后，另用概览 PTY 脚本完整复验了中文真彩运行、中文 256 色版本不一致及英文无色服务状态未知三组场景。[150×48 内核卡](../.test-artifacts/core-no-divider/core-150x48.png) · [80×24 内核卡](../.test-artifacts/core-no-divider/core-80x24.png) · [宽屏像素比较](../.test-artifacts/core-no-divider/comparison-150x48.json)

管理与启停的布局在 macOS 真实 PTY 中覆盖中英文、真彩色、256 色和无色终端，共 36 组。夹具包含运行、停止、服务状态未知、版本不一致、订阅更新未生效和直连模式。160×45 和 120×32 下，启停按钮的底色或方括号与「管理 ›」右缘对齐。80×24、60×20、40×16 下，状态行紧跟 Mihomo。运行中的 120×10 矮窗也显示卡内时长。[36 组 PTY 结果](../.test-artifacts/core-trailing-action/core-pty-matrix.log)

Linux/arm64 专用 VM 使用独立 systemd 用户服务和实际 Mihomo，验证了点击新位置启动、键盘停止、端口被占用时的失败回读，以及外部启停、重启后的计时归零和窄屏跨分钟更新。运行结束后已清理临时服务。[Linux 服务结果](../.test-artifacts/core-trailing-action/linux-service-final/result.json)

## 策略组类型的悬停反馈（2026-11-27）

在 160×45 和 80×32 的真实 PTY 中，将鼠标依次移到五种英文类型名上。逐格比较悬停前后的文字和底色，只有当前组头的背景提亮。截图中鼠标停在 AUTO 的 URLTest 上，键盘焦点仍在 PROXY。另用鼠标点击类型所在的字符格，验证宽屏可折叠已展开的组，窄屏可打开该组成员。[160×45 宽屏](../.test-artifacts/proxy-hover-type-removal/pty/zh-Hans/truecolor/group-type-hover-160x45.png) · [80×32 窄屏](../.test-artifacts/proxy-hover-type-removal/pty/zh-Hans/truecolor/group-type-hover-80x32.png)

## Termius 真彩色（2026-11-27）

在 Termius 10.3.0 的 189×47 本地标签中进入 Debian/arm64 虚拟机，以隔离数据目录运行产品二进制。会话自然提供 `TERM=xterm-256color` 和 `TERM_PROGRAM=Termius`，`COLORTERM` 为空；实测概览背景为 `#2e3842`。

用 `scripts/theme-pty.py --colors-only` 在 macOS 和 Linux 核对了 160×45 概览。Termius 与显式真彩色的主背景和卡片底色一致；匿名 256 色会话使用灰阶备用色，`NO_COLOR` 会话也通过。[Termius 配色](../.test-artifacts/termius-colors/linux/termius-overview-160x45.png) · [256 色配色](../.test-artifacts/termius-colors/linux/256-overview-160x45.png)

## 雾蓝灰浅色主题（2026-11-27）

用正式程序在独立配置目录中保存主题并重启。手动「浅色」在深色终端也显示雾蓝灰。「自动」收到浅色、深色报告时切换配色，等待首次报告时使用 Mariana，延迟回复后随即更新。另在 120×32 终端验证了 256 色、16 色和无色输出。[自动浅色](../.test-artifacts/mist-blue-release/auto-light.png) · [自动深色](../.test-artifacts/mist-blue-release/auto-dark.png)

七页使用内存示例数据走正式 TUI 渲染，在中文 144×42 终端逐页检查，并验证缩到 80×24 后恢复。 [概览](../.test-artifacts/mist-blue-release/overview.png) · [代理](../.test-artifacts/mist-blue-release/proxies.png) · [订阅](../.test-artifacts/mist-blue-release/profiles.png) · [连接](../.test-artifacts/mist-blue-release/connections.png) · [规则](../.test-artifacts/mist-blue-release/rules.png) · [日志](../.test-artifacts/mist-blue-release/logs.png) · [设置](../.test-artifacts/mist-blue-release/settings.png)

## 代理组头的宽窄布局与英文类型（2026-11-26）

调整间距后，160×45 下同一批组的类型和当前节点分别从第 36、49 列移至第 47、63 列，右侧成员数和折叠箭头保持原位。80×32 的前三个组名分别位于第 4、7、10 行，点击组间空白不会展开任一组。80×20 下组名位于第 4、6、8 行。[160×45 宽屏](../.test-artifacts/proxy-responsive-spacing/pty/zh-Hans/truecolor/directory-wide-160x45.png) · [80×32 窄屏](../.test-artifacts/proxy-responsive-spacing/pty/zh-Hans/truecolor/directory-narrow-80x32.png) · [80×20 矮窗](../.test-artifacts/proxy-responsive-spacing/pty/zh-Hans/truecolor/directory-short-80x20.png)

在中文和英文真彩终端中，160×45 的组名、英文类型和当前节点按列对齐，80×32 时首行显示组名和成员数，次行显示「类型 · 当前节点」，左缘与组名对齐。切换语言后，五种策略组的类型名一致，排序、测速和运行状态随语言显示。引用组卡片显示被引用组的类型和最终节点，例如 `URLTest · HK 02`。[160×45 中文截图](../.test-artifacts/proxy-responsive-types/pty/zh-Hans/truecolor/directory-wide-160x45.png) · [80×32 中文截图](../.test-artifacts/proxy-responsive-types/pty/zh-Hans/truecolor/directory-narrow-80x32.png)

Go 用例覆盖 114 与 115 列的切换边界、极窄正文中节点名的显示，以及点击、悬停的命中范围。使用内存后端的真实 PTY 验证了展开组头后各列保持原位，并在两种语言下各从固定位置切换路由模式 24 次。[中文 PTY 记录](../.test-artifacts/proxy-responsive-types/pty/zh-Hans.log) · [英文 PTY 记录](../.test-artifacts/proxy-responsive-types/pty/en.log)

## 问号键切换底部提示栏（2026-11-26）

在 macOS 的 160×45、80×24 中文终端中，设置页按 `?` 隐藏底栏，按 `？` 恢复。焦点停在同一控件，隐藏时正文多显示一行。聚焦带 `ⓘ` 的控件后，`F1` 可打开说明。规则搜索框能输入 `a?？b`。[80×24 显示底栏](../.test-artifacts/question-key/screens/shown-80x24.png) · [80×24 隐藏底栏](../.test-artifacts/question-key/screens/hidden-80x24.png) · [160×45 控件说明](../.test-artifacts/question-key/screens/f1-tooltip-160x45.png)

在 macOS 和 Debian/arm64 的 120×40 终端中，用 `python3 scripts/i18n-pty.py bin/lazyclash` 验证了关闭程序后重新启动仍沿用底栏选择，再按问号可以恢复。[Linux PTY 记录](../.test-artifacts/footer-toggle/linux-pty/result.log)

## 通知正文与按需详情（2026-11-25）

在 Debian/arm64 专用 VM 中使用 Mihomo v1.19.33、两个独立的 systemd 用户服务和临时端口验证订阅切换。160×45 下，内核运行和停止时均只显示“已选用订阅「Maruko」”和关闭按钮。40×24 下，长订阅名截断时出现详情，点击可读到名字末尾，按 Esc 返回订阅页。运行态从控制 API 读回规则，停止态确认 PID 保持为零，验收后已卸载两个服务。[运行时](../.test-artifacts/concise-notifications/zh-Hans-running-wide-160x45.png) · [停止时](../.test-artifacts/concise-notifications/zh-Hans-stopped-wide-160x45.png) · [窄屏预览](../.test-artifacts/concise-notifications/zh-Hans-stopped-narrow-40x24.png) · [窄屏全文](../.test-artifacts/concise-notifications/zh-Hans-stopped-detail-40x24.png)

运行 `make build` 后，可用 `python3 scripts/theme-pty.py --notifications-only --binary "$PWD/bin/lazyclash" --mihomo-bin /absolute/path/to/mihomo --output .test-artifacts/concise-notifications/pty` 复验。脚本在隔离目录中检查普通成功、独立错误和多行诊断，使用键盘和鼠标核对卡片的关闭、详情、滚动和焦点恢复。macOS 和 Debian/arm64 均通过真彩、256 色和无色终端的七种尺寸验证。[macOS 记录](../.test-artifacts/concise-notifications/macos/results.json) · [Linux 记录](../.test-artifacts/concise-notifications/linux/results.json) · [宽屏多条通知](../.test-artifacts/concise-notifications/zh-Hans-stack-160x45.png) · [窄屏多条通知](../.test-artifacts/concise-notifications/zh-Hans-stack-40x24.png)

## 右上角通知卡片（2026-11-25，简化正文前）

用产品二进制运行 `scripts/theme-pty.py`，会在隔离数据目录中触发多个独立操作，并用 18 个临时订阅制造一条多行错误。宽屏检查每张卡各自的边框、详情和关闭按钮，窄屏用键盘和鼠标滚动到后续卡片及最后一条错误原因。还检查空列表按 Ctrl+N 保留当前页、Esc 回到原条目，以及点击外侧只收起通知。可用 `--notifications-only` 单独复验这些场景。

中文真实终端的字符格重绘展示了 160×45 和 40×24 的设置页。卡片在右上角展开，页头及下方内容保持可见。[宽屏多条通知](../.test-artifacts/inline-notifications/zh-Hans-list-160x45.png) · [窄屏多条通知](../.test-artifacts/inline-notifications/zh-Hans-list-40x24.png) · [窄屏长详情](../.test-artifacts/inline-notifications/zh-Hans-detail-40x24.png)

## 通知与订阅切换（2026-11-25，统一成功文案前）

中英文真实 PTY 各验证两种状态。160×45 下切换后能看到订阅名和“内核运行中”，40×24 下单行摘要保留订阅名，打开详情可读到“下次启动内核时生效”。四组测试使用内存后端，并核对每次只提交一次目标订阅 ID。图片由实际终端字符格重绘。[中文宽屏](../.test-artifacts/notification-refactor/zh-Hans-160x45.png) · [中文窄屏](../.test-artifacts/notification-refactor/zh-Hans-40x24.png) · [英文宽屏](../.test-artifacts/notification-refactor/en-160x45.png) · [英文窄屏](../.test-artifacts/notification-refactor/en-40x24.png)

运行 `make build` 后，可用 `python3 scripts/theme-pty.py --notifications-only --binary "$PWD/bin/lazyclash" --mihomo-bin /absolute/path/to/mihomo --output .test-artifacts/notification-refactor/pty` 复验通知交互。macOS 和 Linux 的产品二进制均在真彩、256 色和无色模式下覆盖六种尺寸，验证折叠摘要、关闭指定通知、跨页保留及取消未提交表单。Go 回归另覆盖跨安装阶段的进度替换、遮挡和溢出时暂停计时，以及批量更新的部分成功和回滚异常。[macOS PTY 结果](../.test-artifacts/notification-refactor/macos-theme-pty.json) · [Linux PTY 结果](../.test-artifacts/notification-refactor/linux-theme-pty.json)

在专用 Debian/arm64 VM 中另用产品二进制、Mihomo v1.19.33、独立 systemd 服务和非默认端口，先后选用两个本地订阅。服务停止时，两次通知均提示下次启动生效，PID 保持 0，生成配置与清单一致。服务运行时，两次通知均显示“内核运行中”，随后从控制 API 读到各自订阅的规则。测试结束后已清理服务和临时目录。完整安装 E2E 通过了空实例与下载网络的 PTY 检查，在下载官方发布包时超时。[停止时验收](../.test-artifacts/notification-refactor/linux-stopped-profile-switch.json) · [运行时验收](../.test-artifacts/notification-refactor/linux-running-profile-switch.json)

## 下拉框交互（2026-11-27）

中文真实 PTY 使用隔离的测试后端。120×32 的 Mist 浅色 16 色终端可看到候选游标，无色终端展开时游标从语言字段移入列表，Esc 后回到字段。两种情况下取消的语言保存次数均为零。[浅色 16 色](../.test-artifacts/dropdown-polish/dropdown-focus/ansi16/language-pending.png) · [无色展开](../.test-artifacts/dropdown-polish/dropdown-focus/no-color/language-pending.png)

在删除订阅的接替者菜单中，160×45 能同时看到两个长名称末尾的「上海」和「南京」。42×24 会展开高亮项的全文，36×16 可用 PgDn 翻到「杭州终点」，点击该行能选中对应配置。另一次运行中，列表刷新移除了正在浏览的 Beta，紧接着按 Enter 再次打开时，游标和勾选均在原先选定的 Gamma，两次运行的删除调用均为零。[42×24 长名称](../.test-artifacts/dropdown-polish/long/narrow-42x24.png) · [36×16 名称末尾](../.test-artifacts/dropdown-polish/long/tail-36x16.png) · [刷新后重开](../.test-artifacts/dropdown-polish/3-reopened-gamma.png)

绑定地址的 PTY 场景由 `scripts/settings-pty.py` 的 `--bind-only` 参数选择。160×45 下，指针在弹窗外滚动后按 Enter，输入框保留 `*`。40×24 下，滚动 IPv6 的续行后按 Enter，会填入完整地址，之后仍需审阅和应用。

## 统一下拉框（2026-11-25）

设置页的语言、主题与 Mihomo 日志等级，日志页筛选、代理组排序以及删除当前配置时的替代配置，都经过真实 PTY 验证。终端截图按 PTY 字符格和颜色重绘。中文真彩用底色标出游标，英文无色用行首 `›`，两者都在当前值行尾显示 `✓`。[真彩语言菜单](../.test-artifacts/unified-dropdown/language-menu-pending.png) · [无色语言菜单](../.test-artifacts/unified-dropdown/language-menu-monochrome.png)

设置页覆盖 28×24 换行和 40×16 窄屏，独立运行产品二进制确认重启后读回语言。代理组测试覆盖跨组排序、缩放及原焦点恢复。120×32 删除弹窗测试使用隔离配置和内存后端，通过鼠标和键盘选择接替者后取消，删除调用为零。[代理组排序](../.test-artifacts/unified-dropdown/proxies/zh-Hans/truecolor/group-sort-pending.png) · [替代配置](../.test-artifacts/unified-dropdown/profile-replacement-120x32.png)

## 终端代理待激活（2026-11-25）

隔离 PTY 从终端代理关闭开始，分别以中文真彩、英文无色或 256 色运行。120×32 双栏和 40×16 堆叠下，鼠标点击「激活命令」会立即开窗，Esc 返回后可按 Enter 重开。路径含空格的 Shell 命令在窄屏按字符格折行，复制请求逐字节保留原命令。打开、复制和关闭只使用当前会话快照。[网络设置卡](../.test-artifacts/terminal-activation-dialog/final/card-120x32-zh-Hans-truecolor.png) · [宽屏弹窗](../.test-artifacts/terminal-activation-dialog/final/dialog-120x32-zh-Hans-truecolor.png) · [窄屏弹窗](../.test-artifacts/terminal-activation-dialog/final/dialog-40x16-zh-Hans-truecolor.png)

## 发行包安装与终端代理首次开启（2026-11-25）

在 Linux/arm64 专用虚拟机的真实 PTY 和临时 HOME 中运行发行包的 `install.sh`。五种 Bash 启动方式、Zsh 自定义 ZDOTDIR、Fish conf.d 均能自动加载脚本，新终端默认关闭代理，保留原有代理变量和提示符。[七组启动结果](../.test-artifacts/shell-auto-setup/startup/summary.json)

直接使用二进制时，真实 Bash 中点击一次开启便自动补装，退出 TUI 后提示一次 `source`。执行后用 curl 经隔离的 Mihomo 用户服务发起 HTTPS 请求成功。端口更新、关闭恢复、再次开启和卸载均通过。[首次开关与恢复结果](../.test-artifacts/shell-auto-setup/toggle/result.json)

在临时 HOME 中保留已有 Bash 脚本和 `.profile` 引用，仅移除 `.bashrc` 里的托管段。卡片显示「待修复」，一次点击后追加一份加载引用，原有 `.bashrc` 内容和 `.profile` 均保留。随后在同一终端执行 `source` 并通过实际代理请求。[Linux PTY 修复结果](../.test-artifacts/shell-reference-repair/result.json)

`make check build` 和专用 Linux/arm64 虚拟机的全包测试通过。通用 `e2e.sh` 预检发现 9097 已被占用，提前退出。上述终端代理验收使用独立动态端口。

## 网络设置左右分区（2026-11-25）

「配置前留白」在 46 列和 36 列卡宽下与选定 demo 逐格一致，覆盖 TUN 保存状态与运行状态一致、有差异两种情况。真实 PTY 另核对了两个分区的空行、鼠标点击「配置」、Esc 返回及 Enter 重开弹窗。[120×32 双栏](../.test-artifacts/network-spacing-implemented/network-card-120x32.png) · [40×16 堆叠](../.test-artifacts/network-spacing-implemented/network-card-40x16.png)

居中布局在中英文、真彩、256 色和无色 PTY 中验证。各项可见文字距分区两侧的留白最多相差一个字符格，聚焦时文字位置稳定。鼠标点击居中的「配置」可打开对应弹窗，Esc 返回原控件。[居中卡片](../.test-artifacts/network-centered/network-card.png) · [40×16 上下排列](../.test-artifacts/network-centered/network-card-40x16.png)

卡片外宽 43 格上下排列，44 格开始左右并排。中英文回归覆盖分区边界、奇数宽度、长状态与多行操作的鼠标命中。四组真实 PTY 使用隔离数据，分别验证中文真彩系统实例、中文服务观测不可用、英文无色普通用户和英文 256 色系统实例。在 120×32、80×24 和 40×16 检查分区位置，点击各自的「配置」打开对应弹窗；每组读取两次端口配置，取消后写入次数为零。宽屏和窄屏按 Tab 与 Shift+Tab 均沿两个分区的阅读顺序往返。[宽屏卡片](../.test-artifacts/network-sections/network-card.png) · [40×16 窄屏](../.test-artifacts/network-sections/navigation/20261125-140049-685328/zh-Hans/truecolor/pending/network-card-40x16.png)

## 网络设置卡与配置弹窗（2026-11-25）

概览 PTY 使用隔离后端，覆盖中文真彩、英文无色及英文 256 色，共六组运行场景。鼠标分别打开终端代理和虚拟网卡配置，在 160×45、80×24、40×16 下核对弹窗相对整个终端居中、两侧至少两列、上下至少一行留白。正文翻页后取消按钮仍可见，点击窗外不会触发概览操作。Esc 或点击取消后按 Enter 可重开原弹窗。系统实例切换 TUN 草稿再取消，每场最终均记录两次端口读取，各项写入均为零。截图按真实 PTY 字符格重绘。[网络卡](../.test-artifacts/network-config-modals/final/20261125-111356-33f164/zh-Hans/truecolor/pending/network-card-160x45.png) · [80×24 终端代理设置](../.test-artifacts/network-config-modals/final/20261125-111356-33f164/zh-Hans/truecolor/pending/terminal-config-80x24.png) · [40×16 英文只读 TUN 设置](../.test-artifacts/network-config-modals/final/20261125-111356-c2537a/en/no-color/running/tun-config-40x16.png)

`make check build`、10 项 Python 回归和 `./scripts/verify-linux.sh lazyclash-e2e` 通过。在专用 Linux/arm64 VM 中，真实 Bash、Mihomo 和随机 systemd 用户服务完成首次启用、source 激活、关闭恢复、再次启用和卸载恢复。该用户服务和临时 Shell Integration 已清理。

`service-scopes-e2e.sh --ui-tun-only` 在 120×36 和 80×24 下验证主机 TUN 确认默认取消。120×36 下显式确认后读回已启用的运行状态，通过 CLI 关闭并检查网络资源释放。脚本核对已恢复的 OrbStack 全局 service drop-in 和生成器摘要，并清理专用单元、账号和数据。[真实 TUN 验收日志](../.test-artifacts/network-config-modals/linux/host-tun-acceptance.log)

## 实时流量底部读数与空图提示（2026-11-26）

通栏曲线下方按方向配对显示速率和本次内核的累计量，活跃连接和内存占第三组。Go 用例逐行比较通栏曲线，检查中英文数值起始列、完整单位，以及终端在 23 行与 24 行之间切换时的组内和组间留白。160×45 的前后对比使用相同的零流量数据，80×24 验证分组换行，40×16 可滚动读完六项指标。[底部行距前后对比](../.test-artifacts/traffic-card-spacing/wide-bottom-comparison.png) · [宽屏活动流量](../.test-artifacts/traffic-card-spacing/wide-live.png) · [窄屏活动流量](../.test-artifacts/traffic-card-spacing/narrow-live.png)

隔离的 PTY 模拟流量源可停在首个流量帧之前，此时速率显示 `--`。收到连续有效零值时显示 `0 B/s`，图中出现「暂无流量」。另有数据间断和恢复场景，40×16 下通过滚动读取全部三组指标。[等待采样](../.test-artifacts/traffic-card-bottom/wide-waiting.png) · [暂无流量](../.test-artifacts/traffic-card-bottom/wide-idle.png)

## 实时流量缺测与窄屏刻度（2026-11-25）

使用六组固定流量，在三种图表尺寸、真彩、256 色和无色终端中核验了 54 组输出。同一段零流量与缺测数据在 128 列图上显示两处缺测。40 列图保留时间标签旁的空格，较长缺口显示两格标记，较短缺口的标记让位于刻度文字。单元测试覆盖有效零值、失败采样、3 秒连线边界、不同量程下刻度区宽度，以及各色彩模式下曲线子点的保留。[128 列真彩](../.test-artifacts/traffic-axis-gaps/experiments/zero-gap-128x6-truecolor-original.png) · [40 列无色](../.test-artifacts/traffic-axis-gaps/experiments/zero-gap-40x4-no-color-original.png)

完整概览使用隔离的模拟运行时，在中文真彩终端观测到三次缺测后恢复，出现「┄ 缺测」图例。英文无色终端持续收到零值，仅绘制稀疏参考线。两个场景都经过 160×45、120×32、80×24、60×20、40×16 及恢复尺寸的 PTY 验证。[中文概览](../.test-artifacts/traffic-axis-gaps/live/20261125-103740-b4434b/zh-Hans/truecolor/gap/traffic-wide.png) · [40×16 英文无色概览](../.test-artifacts/traffic-axis-gaps/live/20261125-103740-3daff6/en/no-color/zero/traffic-40x16.png)

## 实时流量双色叠加（2026-11-25）

字符格回归覆盖两方向各自占多数、等点数但位置不同、完全重合及全零。54 组终端预览中，18 组真彩输出的曲线子点仅使用上传橙和下载蓝。`make check build` 及专用 Linux/arm64 虚拟机的全包测试通过。[交叉预览](../.test-artifacts/traffic-two-colors/experiments/crossing-original.png) · [尖峰预览](../.test-artifacts/traffic-two-colors/experiments/spike-original.png)

## 节点卡片文字居中（2026-11-24）

在 Kitty 真彩终端中，用六个示例节点检查了普通和选中卡片。原生截图中卡面高 90 像素，两行文字区域上下各留 15 像素。按可见笔画测量，「香港 01 / VLESS」上下留白为 17 和 20 像素，「日本 02 / Trojan」为 17 和 15 像素。8 像素宽的选中竖条与卡面等高。每排仍占四个终端行，相邻卡面的间隔为一行。[Kitty 原生截图局部](../.test-artifacts/proxy-centered-cards/kitty-selected-normal.png)

## 深色节点卡片（2026-11-24）

170×32 中文真彩终端中，六个示例节点按四加二排列。字符格重绘后，每张卡片约 420×94 像素，上下两排相隔 14 像素。150×46 下展开含 47 个节点的组，首屏完整显示前 36 个节点的名称、延迟和协议。两张预览均使用合成数据。[六节点预览](../.test-artifacts/proxy-card-density-preview/six-final-170x32.png) · [47 节点预览](../.test-artifacts/proxy-card-density-preview/forty-seven-final-150x46.png)

卡片 PTY 在真彩、256 色和无色模式下验证了窗口缩放、选中竖条、延迟配色、点击重测与引用组跳转。模型测试另覆盖卡片边缘的鼠标命中、部分行滚动时的成员计数，以及打开和关闭帮助时卡片的位置。

在相同字号的 170×32 终端预览里，选中竖条宽 6 像素，高 94 像素，逐行核对后与同排卡面上下齐平。[选中卡片前后对比](../.test-artifacts/proxy-flush-rail/compare.png) · [六节点全图](../.test-artifacts/proxy-flush-rail/six-flush-170x32.png)

## 概览当前订阅（2026-11-23）

在 160×45 和 80×24 的真实 PTY 中，点击「当前订阅」的「订阅 ›」打开订阅页，同一条目在两页显示相同的描述或来源、更新时间、剩余量与总量及到期信息。内存夹具覆盖本地文件、未选用订阅、更新未生效、已过期和尚未应用。另在中英文终端验证了缩放到 40×16 后的操作。[宽屏概览](../.test-artifacts/current-subscription/described-overview-160x45.png) · [订阅页对照](../.test-artifacts/current-subscription/described-profiles-160x45.png) · [窄屏状态提示](../.test-artifacts/current-subscription/pending-overview-80x24.png)

## 概览首排卡片（2026-11-23）

150×48 中文终端中，「内核状态」正文的 Mihomo 与右侧配置名称同高。运行时长显示在侧栏，正常配置名称下面依次显示来源和更新时间。缩小到 80×24 后，内核卡在状态下一行显示分钟精度的运行时长。另验证了 114/115 列侧栏断点和 10/11 行高度边界。[宽屏首排](../.test-artifacts/overview-core-status/first-row.png) · [窄屏内核卡](../.test-artifacts/overview-core-status/compact-card.png)

## 侧栏运行状态与计时（2026-11-23）

中英文、真彩和无色 PTY 检查了七个页面、11 次窗口缩放和窄屏菜单。常驻侧栏居中显示秒级时长和「● 运行中」，空间不足时优先保留导航及状态。停止或启动时间未知时隐藏时长。[160×45 中文概览](../.test-artifacts/cfw-sidebar/overview-160x45.png) · [侧栏底部](../.test-artifacts/cfw-sidebar/sidebar-footer.png)

Linux/arm64 上隔离的 Mihomo/systemd 实例验证了静置时秒数递增、概览跨分钟更新、外部重启后两处重新计时，以及停止后清除时长。记录保存在 `.test-artifacts/cfw-sidebar/linux-service/result.json`。

## 概览运行时长（2026-11-23）

中文真彩和英文无色 PTY 检查了 160×45 至 40×16 的窗口与缩放恢复。运行 2 小时 18 分 34 秒的进程在概览显示「已运行 2 小时 18 分钟」。停止或服务状态不可用时隐藏时长。模型测试覆盖整分、整时、满一天和重启后的显示边界。[中文终端卡片](../.test-artifacts/core-uptime-overview/screenshots/core-card.png)

## 概览启动时间与内核管理详情（2026-11-23）

中英文 PTY 在 160×45、120×32、80×24、60×20、40×16 及恢复尺寸下验证了概览的运行、停止、版本不一致与服务不可用状态，包含真彩和无色模式。中文 150×54 终端中，健康内核卡只显示「运行中」和「2 小时前启动」。从设置打开「管理 / 更新」后，同一帧可见安装版本、运行版本和精确运行时长。另有 28 次 PTY 启动检查覆盖其余页面使用的 16 个夹具入口。[内核卡](../.test-artifacts/core-quiet-overview/screenshots/core-card.png) · [管理详情](../.test-artifacts/core-quiet-overview/screenshots/core-management-150x54.png)

专用 Linux/arm64 虚拟机中，真实 Mihomo/systemd 实例从「刚刚启动」跨过第一分钟，外部重启后 PID 变化，概览重新显示「刚刚启动」。真实启停、启动失败回读、终端缩放与临时服务清理均通过。Go 回归另覆盖整小时和整天的边界、过期观测、未知 PID、缺失或未来的启动时间。记录位于 `.test-artifacts/core-quiet-overview/`。

## 代理组测速状态（2026-11-30）

在 PTY 中为七个可测成员发起整组测速，夹具返回一次超时和一次失败。在 160×45 展开组和 80×24 折叠组中，测速结束的首帧都恢复闪电按钮。按 Ctrl+N 查看成功、超时和失败数，按 Esc 返回原组。单节点用例连续测试六项，前四项显示蓝色「测试中」，另外两项在选中和普通卡面上均显示灰色「等待中」。Go 回归覆盖取消、重测计数归零和迟到结果。[宽屏完成状态](../.test-artifacts/proxy-test-quiet/zh/zh-Hans/truecolor/measurement-complete.png) · [展开右上角通知](../.test-artifacts/proxy-test-quiet/zh/zh-Hans/truecolor/measurement-notifications.png) · [窄屏折叠组头](../.test-artifacts/proxy-test-quiet/zh/multi-group/test-complete-80x24.png) · [单节点排队](../.test-artifacts/proxy-delay-states/zh-true/node-delay/individual-tests-queued.png)

中英文 160×45 真彩终端验证了两种完成结果。夹具返回 5 成功、1 超时、1 失败时，节点显示各自结果，组头恢复闪电。另一组 2 超时、1 失败时，右上角提示「未测得延迟」并列出两项计数。提示自动收起后，按 `Ctrl+N` 可以回看完整统计。[整组未测得延迟](../.test-artifacts/proxy-test-no-latency/zh-Hans/truecolor/measurement-no-latency.png) · [回看统计](../.test-artifacts/proxy-test-no-latency/zh-Hans/truecolor/measurement-no-latency-history.png)

## 测速按钮提示（2026-11-30）

中英文 160×45 真彩终端中，鼠标悬停在代理组或网站测试卡的闪电上分别显示「延迟测试」和「测试全部」，Tab 聚焦时立即显示。快捷键提示位于底栏。点击闪电或按 Enter 开始测速后，提示收起。折叠代理组也能通过 Tab 聚焦闪电，按 Enter 会展开该组并开始测速。[代理组悬停](../.test-artifacts/latency-tooltips-short/proxy/zh-Hans/truecolor/group-test-tooltip.png) · [折叠组键盘聚焦](../.test-artifacts/latency-tooltips-short/zh-Hans-proxy-lightning-keyboard.png) · [网站测试卡键盘聚焦](../.test-artifacts/latency-tooltips-short/web/20261130-212614-b94e6c/zh-Hans/truecolor/websites/website-test-tooltip.png)

## 网站测速状态（2026-11-30）

160×45 的「全部站点」PTY 同时测试九个站点，核对排队的灰色、测试中的蓝色，以及完成后「超时」和「失败」的柔红色。中文真彩和英文无色终端均验证了状态文字，概览卡另覆盖 80×24。应用层使用本地 HTTP 夹具核对响应头超时和代理鉴权失败。[网站测试中](../.test-artifacts/latency-status-website/screens/20261130-170152-fa624d/zh-Hans/truecolor/website-list/website-list-testing-160x45.png) · [网站测试结果](../.test-artifacts/latency-status-website/screens/20261130-170152-fa624d/zh-Hans/truecolor/website-list/website-list-160x45.png)

## 直连节点延迟测试（2026-11-30）

Debian/arm64 上使用 Mihomo v1.19.33 验证了内置 `DIRECT`、自定义直连节点、选中 `DIRECT` 的 Selector 和 Inline 集合中的直连节点。通过 `App.TestProxyDelay` 发起请求，在测试环境将目标替换为本地 HTTP 204 服务。四种路径均返回了延迟，当前节点选择保持原值，`REJECT` 未向目标发起请求。

160×45 中文真彩 PTY 使用内存测试后端。点击 `DIRECT` 的「未测试」后显示「测试中」，再显示夹具返回的 23 ms。整组测速包含 `DIRECT`，8 个成员中有 7 项参与测试，`REJECT` 显示 `—`。[整组测速截图](../.test-artifacts/proxy-direct-latency/pty/zh-Hans/truecolor/measurement-complete.png)

## 代理组吸顶与折叠组测速（2026-11-30）

在 120×25 和 160×40 真彩终端中，滚动展开组后，组头各列保留原来的位置。可以在吸顶组头打开排序菜单并按 Esc 返回，搜索框保持在组头上方。Go 测试另核对了新组顶出旧组时的点击范围，以及按 ↑ 时焦点节点在组头下方完整可见。[120×25 吸顶组头](../.test-artifacts/proxy-sticky-heading/directory/multi-group/sticky-scrolled-120x25.png) · [160×40 搜索与吸顶](../.test-artifacts/proxy-sticky-heading/search/zh-Hans/search-pinned-with-sticky-group.png)

使用内存后端的 PTY 点击收起组的闪电按钮，验证 200×50 终端在组头原位展开，80×24 终端进入成员页。手动收起后，组头继续显示进度，可就地取消。Go 测试另覆盖在搜索结果中按 `t` 展开测速，退出搜索后恢复原目录。[200×50 原地展开](../.test-artifacts/proxy-test-expand/pty/multi-group/test-expands-in-place-200x50.png) · [80×24 成员页](../.test-artifacts/proxy-test-expand/pty/multi-group/test-opens-members-80x24.png)

## 展开组头的悬停高亮（2026-11-23）

160×45 终端中的展开组头包含三行。名称行上下各有一行可点击的留白。PTY 检查了整行悬停底色，并分别点击组头下缘和下一行间隔，只有前者会折叠该组。80×24 和 120×18 的终端仍使用紧凑组头。滚动测试覆盖了组头下缘仍可见、只剩间隔以及首排节点文字开始可见时的吸顶和成员范围。

本机 `make check build` 和 Linux/arm64 虚拟机 `lazyclash-e2e` 全套测试通过。中文真彩、英文真彩和英文无色 PTY 验证了组头点击范围。中文流程另在固定坐标完成 24 次模式切换。[160×45 中文悬停截图](../.test-artifacts/proxy-group-highlight/pty/zh-Hans/hover/header-hover-160x45.png)

## 代理组类型与路由模式按钮（2026-11-23）

真实 PTY 使用内存后端，在中文真彩、英文真彩和英文无色终端中检查了 160×45、53×20、40×16 和 20×16 四种尺寸。每种组合记录规则、全局和直连三个按钮的坐标，用原坐标连续切换六次。72 次切换的后端记录与点击顺序一致，按钮的行、列和宽度均保持稳定，每次确认后的焦点都落在刚点击的分段。20 列时直连按钮固定在第二行。另在中英文 160×45 和 40×24 的夹具中模拟模式请求延迟 2.2 秒后返回错误，错误通知可见时仍可点击原位置的直连按钮。

32 列的中英文组目录均能显示五种策略组类型。宽屏验证了类型悬停、纯数字计数、首排卡片前留白的点击边界，以及多组的可见成员范围。终端截图保存在 `.test-artifacts/proxy-group-labels/`，其中 `pty-final-focus/zh-Hans/truecolor/group-header-hover.png` 展示组头，`pty-final-focus/zh-Hans/truecolor/mode-switches/direct-20x16.png` 展示换行后的模式控件。

隔离源码通过 `make check build`、八项 Python 测试，以及专用虚拟机 `lazyclash-e2e` 上的 Linux/arm64 全套测试。

## 连接详情浮窗、历史清理和默认排序（2026-11-22）

中文真彩和英文无色 PTY 用 48 条连接验证了关闭操作。在列表按 `x` 打开详情，随后再按 `x`、`y`，经过两次采样仍有 48 条活跃连接。点击「关闭此连接」后，后端恰好收到一次针对所选 ID 的关闭请求。截图位于 `.test-artifacts/connection-direct-close/pty/20261122-191308-7e7ba7/zh-Hans/truecolor/`，其中 `review-single-connection.png` 展示默认焦点，`direct-close-result.png` 展示关闭结果。

查看详情时列表保持原亮度，选中行保留底色。批量关闭确认时背景变暗，默认聚焦取消。确认过程中将终端缩小到 20×5 后按 `y`，夹具的 48 条连接仍然活跃。

用 48 条内存连接在中文真彩、英文无色 PTY 中验证了 40 到 200 列的布局。点击连接后，宽屏保留左侧原选中行，详情浮窗靠右下角。40×16 时可在居中浮窗内滚动到完整连接 ID，关闭后仍能看到原来的筛选结果。另核对了第三次点击同一表头后两种视图的实际行序、清除全部本地历史以及清除后新结束的连接继续入列。

隔离源码通过 `make check build`、连接与浮窗的定向 race 测试、八项 Python 测试以及专用 Linux/arm64 虚拟机全套测试。中文终端截图位于 `.test-artifacts/connection-inspector/final-pty/20261122-181855-7f74d8/zh-Hans/truecolor/`，其中 `connection-details.png`、`connection-details-40x16.png` 和 `closed-history-cleared.png` 分别展示宽屏详情、窄屏滚动与清除后的空列表。

## 连接表头排序（2026-11-22）

中文真彩和英文无色 PTY 在 40 至 200 列的终端中验证了表头点击、再次点击反转、Tab 和 Enter 排序，以及双行列表的排序入口。用 48 条内存连接核对了按代理链和流量排列的实际行序，输入和清空查询时的搜索框位置，以及历史记录中速度列的点击行为。

隔离源码通过 `make check build`、连接与搜索工具栏的定向 race 测试、八项 Python 测试和专用 Linux/arm64 虚拟机的全套测试。宽屏和窄屏 PTY 截图分别为 `.test-artifacts/connections-header-sort/final-pty/20261122-174420-ca4507/zh-Hans/truecolor/` 下的 `header-chain-ascending.png` 和 `compact-sort-reversed.png`。

## 日志自动换行（2026-11-22）

中英文真彩 PTY 在 40 至 160 列验证了移除视图按钮后的工具栏和 Tab 顺序。在 80×24 终端中，长日志默认展示到末尾，按 `v` 后显示为带省略号的一行，再按一次恢复全文。模型测试另覆盖 24 列下的长错误、切换换行时的阅读位置，以及编辑搜索时输入字母 `v`。

独立源码通过 `make check build` 和专用 Linux/arm64 虚拟机全套测试。终端数据来自内存夹具，截图根据实际 PTY 字符格重绘。中文对照图位于 `.test-artifacts/log-wrap/pty/20261122-172816-33773e/zh-Hans/truecolor/` 下的 `default-wrapped-long-message.png` 和 `single-line-long-message.png`。

## 代理节点交互与卡片留白（2026-11-22）

在中英文真彩 PTY 中验证自动组节点原地聚焦、Selector 改选、引用组进入与返回、单节点重测和搜索退出恢复，终端覆盖 40 至 240 列、16 至 45 行。160×40 的 47 节点夹具首屏显示 18 个节点，底栏显示 `1–18 / 47`。只露出卡片留白时不计入成员范围，滚过组头后仍能看到该组节点文字时显示吸顶组名。

从 `e0e7e10` 导出的独立源码通过 `make check build`、八项 Python 终端解析测试和 `./scripts/verify-linux.sh lazyclash-e2e` 的 Linux/arm64 全量验证。日志和源码清单位于 `.test-artifacts/proxy-card-spacing/`。`pty/main-final/zh-Hans/truecolor/selected-160x45.png` 和 `pty/updated-final/large-group-160x40.png` 由实际 PTY 字符格重绘，数据由内存夹具提供。

## 代理页紧凑节点卡片（2026-11-21）

在 160×40 的真实 PTY 中展开含 47 个成员的测试组，首屏显示 33 个节点名称，其中 30 张卡片的名称和元数据均完整可见。组头在同一行显示排序、取消测速及完成数。两行卡片的选中竖条、延迟与引用入口均按实际字符格核对。多组展开、滚动吸顶、单节点重测、搜索退出恢复和 Direct 往返已在内存夹具中验证。宽度覆盖 40 至 240 列，包含中英文真彩以及英文 ANSI256、无色终端。

从 `3f071ec` 导出的独立源码通过 `make check build`、代理页定向 race 和八项 Python 测试。中英文模型回归另覆盖 32 列组头、测速从 9/47 到 10/47 时的布局，以及对不可测组按 `t` 时保留另一组的进行中测试。首次宿主机全包检查遇到一个临时 UDP 端口占用，最终全套复跑通过。

最终源码已通过 `./scripts/verify-linux.sh lazyclash-e2e`，全部可运行测试包在专用 Linux/arm64 虚拟机中执行。验证记录位于 `.test-artifacts/proxy-compact-cards/`。中文字符格重绘图为 `pty-final/zh-Hans/truecolor/measurement-quiet.png`，长组图为 `large-group/compact-progress-160x40.png`。延迟和状态由测试夹具提供。

## 侧栏状态与概览启停按钮（2026-11-21）

在中英文、真彩及无色 PTY 中验证七页切换、逐级缩放到 120×9、抽屉和底栏快捷键开关。概览只在流量卡显示速率，其他页面的上下行速率位于固定的状态行上方。内核卡在 160×45、120×32、80×24、60×20、40×16 和恢复尺寸后均能通过键盘访问标题旁的单行动作。运行、停止与观察不可用分别验证了动作文字、焦点和只读信息。PTY 字符格重绘示例位于 `.test-artifacts/core-status-redesign/screenshots/`，包含 168×42 与 80×24 的中文界面。

`make check build`、八项 Python 测试及 `./scripts/verify-linux.sh lazyclash-e2e` 通过。另在 Linux/arm64 使用真实 Mihomo 和隔离的 systemd 用户服务执行 `scripts/core-toggle-e2e.py`，验证鼠标启动、空格停止、端口冲突后的状态回读，以及外部启停和重启后的计时。临时服务已清理。记录位于 `.test-artifacts/core-status-redesign/linux-service/result.json`。

## 列表滚动延迟（2026-11-21）

在 Apple M4 Pro、Go 1.27.1、200×45 英文 True Color 的本地 PTY 上，对比 `a9896f3` 和 `92b6192`。两次构建使用相同的页头和概览布局。每轮连续发送 12 次下滚和 12 次上滚，各跑八轮。下表记录从输入到首个发生变化的完整屏幕帧，以及到达目标位置的中位耗时。规则和节点来自内存夹具。

| 列表 | 原首帧 | 优化后首帧 | 原 12 次下滚 | 优化后 12 次下滚 |
| --- | ---: | ---: | ---: | ---: |
| 2,000 条规则 | 34 ms | 17 ms | 268 ms | 85 ms |
| 10,000 条规则 | 68 ms | 17 ms | 719 ms | 84 ms |
| 300 个节点 | 101 ms | 17 ms | 1,408 ms | 84 ms |
| 1,000 个节点 | 800 ms | 17 ms | 6,891 ms | 83 ms |

四组都核对了终点的可见记录、行坐标和焦点，反向滚动后回到起点。1,000 个节点连续按 12 次向下键的完成中位数为 84 ms。PTY 计时涵盖应用和终端协议，图形终端送显及 SSH 传输取决于实际使用环境。

原 TUI Model 在 arm64 上为 135,040 字节。分配剖面和反汇编均显示，滚动时多处按值调用产生整份 Model 的堆副本。内部页面方法改用指针接收者。节点和配置卡只绘制可见的网格行，规则列表复用筛选和行索引，日志复用排好版的内容和 Bubbles viewport。在独立的 160×45 `Update + View` 基准中，103 个配置的方向键操作从约 85 ms 降至 3.7 ms，200 条长日志换行时的滚轮从约 35 ms 降至 4.9 ms。

最终源码通过宿主机 `make check build`、视口与缓存定向 race 测试，以及专用 Linux/arm64 VM 的全套测试。Linux amd64、arm64 压缩包均通过 SHA256 校验。配置页另外使用产品二进制、临时数据目录和回环 HTTP 夹具验证键鼠操作、展开详情、调整尺寸和菜单。

`go test ./internal/tui -run '^$' -bench 'Benchmark(ProxyWheel|RulesMouse)$' -benchmem` 可复测应用内事件。完整 PTY 复跑方法、原始样本及环境记录位于 `.test-artifacts/scroll-performance/README.md`。

## 代理组原地展开与吸顶组名（2026-11-21）

宽屏点击组头或按 Enter 时在原位展开，焦点留在组头，节点紧接其下。若末行的成员范围会盖住组名，视口只滚动一行。「全部收起」位于页标题旁。滚动越过完整组头且仍有本组节点可见时，才在页头下显示吸顶组名；搜索框与正文高度保持稳定。窄屏独立成员页保留组名。

中文 True Color 真实 PTY 验证原地展开、吸顶切换、窄屏组页及多组排序和测速，采集了 120×25 与 80×24 的关键帧；中英文搜索 PTY 验证吸顶时输入框位置不变、Esc 恢复原浏览位置。排序脚本改为定位弹窗内的选项，避免点击同名文字。PNG 按真实 PTY 字符格与颜色重绘，后端为隔离内存夹具。八项 Python 回归通过。

从 `8d5fb0a` 导出独立源码，仅叠加本任务改动。`make check build` 通过（TUI 396.157 秒）。在 `lazyclash-e2e` 的 Linux/arm64 环境实际运行布局、吸顶与搜索定向回归并通过；更广的代理回归达到四分钟时限，未记为通过。日志、源码清单和 PTY 证据位于 `.test-artifacts/proxy-sticky-group/`。

## 连接页搜索匹配选项（2026-11-17）

连接搜索框右侧复用规则、日志页的 Aa、下划线 ab 与 .*，支持区分大小写、Unicode 整词与正则表达式；Alt+C/W/R 在输入和浏览时可用。原有域名、IP/端口、协议、进程/路径、规则、ID 及每个代理链节点独立匹配，正则锚点对应字段边界。活跃、历史与暂停快照共用选项；清空输入保留模式，空态“清除筛选”重置文本及模式。无效正则显示红边与空态诊断，数据源失败仍优先展示；详情、确认、帮助及忙碌状态不接收搜索模式快捷键。

从 `989d0d9` 导出独立源码，仅叠加本任务文件，排除共享工作区的 16 份草稿。连接及共享输入/光标定向回归通过；最终 `make check build` 完整通过，包含全包及 Ultraviolet 测试、vet 和构建（TUI 257.371 秒），八项 Python 回归通过。模型覆盖大小写、字面量标点、Unicode 边界、正则分支、字段锚点、无效输入恢复、历史与暂停、选择与关闭边界、宽窄鼠标及双向 Tab，包含 40×9 矮窗。高度查询直接复用公共布局几何；临时 overlay 探针比较中英文 20–200 列、八种数据状态和四种查询，共 11,584 例，计划与实际高度一致，探针未加入正式源码。

`./scripts/verify-linux.sh lazyclash-e2e` 在已有专用 Linux/arm64 VM 中实际运行全部可运行包与 Ultraviolet 测试，通过并正常清理临时二进制。完整终端布局矩阵超过原有单包 10 分钟预算，验证入口现使用 15 分钟预算；没有减少测试范围，最终记录为 `linux-complete.log`。

最终二进制完成中英文 True Color 真实 controlling PTY 全流程，覆盖 200×45、160×45、120×32、80×24、60×20、40×16 及恢复。验证 Aa 点击、编辑中 Alt 快捷键、Unicode 整词、正则启用/锚点/分支/错误修正，每种尺寸均检查匹配控件、清空按钮及双向 Tab；保留活跃/历史、暂停、六种排序、详情与关闭流程。每组夹具单条关闭及全部关闭各一次、最终活跃零条，服务、模式及节点修改均为零。已目视宽窄与非法正则 PNG；PNG 根据真实 PTY 字符格及颜色重绘，后端是隔离内存夹具，本轮未运行真实 Mihomo/systemd/TUN E2E 或额外 race。

证据位于 `.test-artifacts/connection-search-modes/`：`source-manifest.json`、连接定向日志、`final-geometry-targeted.log`、`rows-probe/`、`check-build-final.log`、`linux-complete.log`、`python.log`、`pty-final.log` 及 `pty-final/`。几何调整前的宿主完整检查与 PTY 同样通过；旧 Linux 运行在切换最终实现时主动停止；随后单包 10 分钟预算在终端主题矩阵中超时，两次均未记为通过。验证脚本将单包预算调为 15 分钟，保留全部测试后完整复跑，最终记录为 `linux-complete.log`。

## 全局列表搜索工具栏顺序（2026-11-17）

连接与日志共用范围、搜索、计数及列表功能的布局：宽屏依次为「范围 → 搜索 → 计数 → 排序或视图」，日志级别移到左侧，Aa / 下划线 ab / .* 继续归搜索输入组件。窄屏先放范围和列表功能，再放完整搜索框，计数必要时独立换行；不强制将功能控件推到终端右缘。计数隐藏仍保留横向宽度，级别、视图与排序按最长标签定宽。Tab / Shift+Tab 按搜索文字行及可见控件的阅读顺序移动。规则没有新增范围按钮；代理模式、组内排序测速、集合运行状态与配置导入表单均保留原职责。

从 `f1e3ab2` 导出独立源码，仅叠加本任务文件，排除共享工作区的概览、侧栏和页头等 16 份草稿。最终 `make check build` 通过，包括全包及 Ultraviolet 测试、vet 与产品构建（TUI 220.633 秒）；共享树定向回归和八项 Python 测试通过。覆盖中英文宽窄顺序、框外计数、全部级别和视图、99→100→200 条缓存增长、双向 Tab、鼠标与 40×9 矮窗。新增测试在独立旧基线上确实失败。高度计算直接复用布局几何，避免反复生成搜索视图与匹配记录。

`./scripts/verify-linux.sh lazyclash-e2e` 在已有专用 Linux/arm64 VM 中实际运行全部可运行包及 Ultraviolet 测试，通过并清理暂存二进制。前一轮触及单包 10 分钟限时，另一轮因切换最终几何实现主动停止，均未记为通过；最终记录为 `linux-final-geometry.log`。最初沙箱拒绝本机测试端口及缓存写入，改用独立缓存并在允许回环测试的环境中完成验证。

连接与日志均完成中英文 True Color 真实 controlling PTY 全流程，覆盖 160×45、120×32、80×24、60×20、40×16 及恢复，连接另含 200×45；核对菜单锚点、搜索和匹配选项、排序、键鼠、滚动、持续采集、暂停快照、清空及重连。最终几何实现的新二进制另完成中英文 12 帧 Tab / Shift+Tab 与布局补测，并目视宽窄 PNG；服务、模式及节点修改均为零。PNG 按实际 PTY 字符格及颜色重绘，后端使用隔离内存夹具，本轮未运行真实 Mihomo/systemd/TUN E2E 或额外 race。

完整记录位于 `.test-artifacts/global-search-toolbar/`：`source-manifest.json`、`baseline-red-test.log`、`final-geometry-targeted.log`、`check-build-final-geometry.log`、`linux-final-geometry.log`、`python-final.log`、`connections-pty.log`、`logs-pty-verified.log` 与 `final-tab-probe-geometry/`。最初完整检查发现旧右侧布局断言，更新后复验；早期 PTY 探针因文字超出输入视口、详细日志尾部没有记录前缀而失败，改用短文本和正文格命中后通过，失败证据保留。

## 日志条件计数与公共级别选择（2026-11-17）

搜索框下移除常驻来源、数量、观察时间和控件说明；无筛选时隐藏计数，非空搜索或非“全部”级别时在框外显示匹配数 / 当前显示记录数。按 200 条缓存上限与最长本地化选项预留宽度，输入、清空和记录数跨位数增长不移动搜索框或控件。窄屏自动换行，必要时计数省略单位；暂停时统计冻结快照。无效正则只使用输入框红边与正文空态，避免额外错误行。

级别从循环切换改为可直接选择的下拉：点击或 l 打开，当前值固定勾选，游标移动不提交；Enter 确认，Esc、Tab 或点击外部取消并恢复控件焦点。改变级别只重置本地阅读位置，保持采集和暂停快照；确认同一个值不重置阅读。窗口缩放更新锚点，菜单优先向下、必要时向上，触发器不可见或进入忙碌、切页、退出时关闭，外部点击不穿透到清空等操作。

本地 Bubbles v2.2.1 没有对应下拉控件，扩展项目既有 actionMenu，提供 showSelection / setAnchor 和独立 Checked 状态，保留原动作菜单行为。菜单输入与选项绘制复用既有 Bubbles key 和裁切滚动；Model 统一按日志、代理排序或配置菜单归属分派结果，解除通用菜单与配置页函数名的绑定。更新帮助、文案和原循环切换断言，删除已无引用的摘要状态及翻译键。

从独立导出源码验证，排除共享工作区原有概览、侧栏与页头草稿；共享 dashboard JSON 仅叠加日志帮助键。`make check build` 完整通过，含全包及仓库内 Ultraviolet 测试、vet 和构建（TUI 220.880 秒）；八项 Python 终端解析回归通过。`./scripts/verify-linux.sh lazyclash-e2e` 在已有专用 Debian/arm64 VM 内实际执行全部可运行包及 Ultraviolet 测试，通过并正常清理暂存二进制。模型覆盖中英文 160/80/60/40/32 列计数与布局、12→99→100→200 缓存增长、冻结计数、40×9 矮窗、菜单确认/取消/键盘隔离、背景采集和缩放；公共菜单另验证至 1×1 的裁切及禁用项，原配置/代理菜单定向回归通过。

真实 controlling PTY 完成中英文 True Color 两组，覆盖 160×45、120×32、80×24、60×20、40×16 及恢复，核对无常驻摘要、条件计数、键鼠选择、取消和各尺寸下拉展开，工具栏与日志视口不被菜单推动。搜索、匹配模式、暂停后突发 230 条、清空、Ctrl+R 和自动断流恢复全流程通过；每组 streams=3、canceled=2、failures=1、burst_events=230，服务、模式与节点修改均为零。已目视中文宽屏、筛选计数和 40 列下拉 PNG；PNG 按实际 PTY 字符格与颜色重绘，后端为隔离内存事件，本轮未执行真实 Mihomo/systemd/TUN E2E 或额外 race。

证据位于忽略目录 `.test-artifacts/log-dropdown/`：`source-manifest.json`、`targeted.log`、`component.log`、`check-build.log`、`linux.log`、`python.log`、`pty.log` 与 `pty/20261117-172128-62bfc3/`。其他会话草稿及其暂存状态保留。

## 日志搜索匹配选项（2026-11-17）

提示简化为“搜索日志” / “Search logs”。搜索框右侧与规则页共用 Aa、下划线 ab 和 .*，分别控制区分大小写、Unicode 整词和正则匹配；Alt+C/W/R 在输入与浏览状态均可使用。级别与视图仍位于框外，窄屏自动换行，匹配选项不改变采集、暂停快照或保留记录。无效正则标红并显示错误，修正后恢复；清空搜索保留模式，空态“清除筛选”重置文本、级别与匹配模式。

规则和日志复用同一匹配器与控件样式，规则仍逐字段匹配、保持顺序；日志按原有级别和正文搜索，与独立级别筛选取交集。模型回归覆盖字面量标点、大小写、Unicode 边界、正则 alternation、无效输入恢复、Tab/鼠标与 Alt 按键归属，包含 40×9 矮窗及持续采集与冻结快照不变。定向回归通过（10.503 秒），八项 Python 终端解析回归通过。初次完整检查只发现旧中文 placeholder 断言未同步，已将该断言改为“搜索日志”。`make check build` 在更新断言后的最终独立源码中完整通过（TUI 207.884 秒），包含全包及仓库内 Ultraviolet 测试、vet 和产品构建。

`./scripts/verify-linux.sh lazyclash-e2e` 已在已有专用 Debian/arm64 VM 内实际执行；TUI 完整运行仅上述旧提示断言失败，未将该次入口记为通过。同步断言后，最终 Linux/arm64 二进制再次实际运行全部日志、规则、共享搜索及对应语言回归，通过并清理私有暂存二进制。最终记录为 `linux-final.log`；修正后未重跑 Linux 全包入口。

真实 controlling PTY 完成中英文 True Color，覆盖 160×45、120×32、80×24、60×20、40×16 及恢复。验证 Aa 鼠标切换、整词前缀排除、正则与字面量区别、错误修正、外置级别/视图、持续采集、暂停快照、清空及重连。每组 streams=3、canceled=2、failures=1、burst_events=230，服务、模式与节点修改均为零。已目视常态宽窄屏及非法正则 PNG；PNG 按实际 PTY 字符格与颜色重绘，后端为隔离内存事件，本轮未运行真实 Mihomo/systemd/TUN E2E 或额外 race。

从独立导出源码验证，未混入共享工作区的概览、侧栏和页头草稿；共享 dashboard JSON 只叠加新增的日志帮助键。源码清单位于忽略目录 `.test-artifacts/log-search-modes/source-manifest.json`，其余证据包括 `targeted.log`、`check-build-initial.log`、`check-build-final.log`、`linux.log`、`linux-final.log`、`python.log`、`pty.log` 与 `pty/20261117-163002-a2f35e/`。

## 日志搜索与独立选项（2026-11-17）

日志搜索框只包含文本输入和清空入口，级别与视图控件移到边框外。宽屏同排、窄屏下移，按各语言最长选项预留宽度，切换级别或视图不推动输入框与按钮；极矮窗口优先保留完整输入框和外置控件，至少留一行日志正文。

从独立导出源码验证，未叠加共享工作区的概览、侧栏与页头草稿。`make check build` 通过，包含全包 Go 测试、仓库内 Ultraviolet 测试、vet 和构建（TUI 185.536 秒）；八项 Python 回归通过。`./scripts/verify-linux.sh lazyclash-e2e` 在已有专用 Debian/arm64 VM 内实际执行全部可运行包及 Ultraviolet 测试，通过并正常清理暂存二进制。新增中英文正文 24～85 列下全部级别与两种视图的尺寸稳定回归；既有鼠标、Tab、长查询光标、滚动锚定与 40×9 / 60×9 矮窗回归通过。

真实 controlling PTY 完成中英文 True Color 两组，覆盖 160×45、120×32、80×24、60×20、40×16 及恢复，核对选项位于框外且滚动前后坐标不变。搜索、级别与视图切换、持续采集、冻结显示、清空和重连全流程通过；每组 streams=3、canceled=2、failures=1、burst_events=230，服务、模式与节点修改均为零。已目视宽窄屏 PNG；它们按实际 PTY 字符格与颜色重绘，后端为隔离内存事件，本轮未运行真实 Mihomo/systemd/TUN E2E 或额外 race。

证据位于忽略目录 `.test-artifacts/log-search-external/`：`source-manifest.json`、`check-build.log`、`linux.log`、`python.log`、`pty-final.log` 与 `pty-final/20261117-160008-52ef2d/`。

## 日志页精简操作与状态文案（2026-11-17）

日志页移除所有可见、可 Tab 到达的重连按钮，手动重连仅保留 Ctrl+R。取消 g 别名并阻止它落入全局刷新；搜索编辑仍由 Bubbles 输入控件持有按键，g 作为普通文本，Ctrl+R 不在输入中重连。页头只保留 Clear / Pause / Resume（清空 / 暂停 / 恢复），去掉常态“实时”标签，暂停状态只显示“已暂停”，后台持续采集的说明留在帮助中，新事件继续以 +N 提示。连接异常与自动重试状态保留。同步底栏、帮助、文档及既有按钮命中区测试。

从独立导出源码验证，排除共享工作区原有的概览、侧栏与页头间距草稿。`make check build` 通过，包含全包 Go 测试、仓库内 Ultraviolet 测试、vet 与构建（TUI 173.327 秒）；八项 Python 回归通过。`./scripts/verify-linux.sh lazyclash-e2e` 在专用 Debian/arm64 VM 内实际执行全部可运行包测试及 Ultraviolet 测试，通过并正常清理临时二进制。模型回归覆盖 Ctrl+R 真正替换连接、g 不再刷新、搜索按键归属，以及各尺寸重连按钮和 Tab 入口均不存在。

真实 controlling PTY 完成中英文 True Color 两组，覆盖 160×45、120×32、80×24、60×20、40×16 及恢复；核对简短按钮、常态页头无实时/重连标签、暂停无后台采集提示、搜索与筛选、冻结后突发 230 条仍保持画面、恢复最近 200 条、清空、Ctrl+R 手动重连及模拟断流自动恢复。每组 streams=3、canceled=2、failures=1、burst_events=230，服务/模式/节点修改均为零。已目视检查中文常态、暂停及窄屏画面。最初“重连按钮缺失”检查误将底栏 Ctrl+R 说明算成按钮，改为只检查页头，并避免短标签误匹配状态文本后完成复验。

证据位于忽略目录 `.test-artifacts/log-controls/`：`targeted.log`、`check-build.log`、`linux.log`、`python.log`、`pty-final.log` 与 `pty/20261117-150613-a81615/`。PNG 按实际 PTY 字符格与样式重绘；PTY 使用隔离内存事件，本轮未运行真实 Mihomo/systemd/TUN E2E 或额外重跑 race。原有其他会话改动及其工作区状态保留。

## 统一内容区空状态（2026-11-17）

规则、连接、日志、代理及配置、集合、通知列表复用居中布局，固定工具栏与底部状态行保留原位；区分暂无数据、筛选无结果、内核停止与读取失败，并保留加载、暂停、未安装等实际状态。已有记录不因停止或断线清空；配置页保留内置卡片。清除筛选、启动、重试使用实际支持的动作，避免重复 Tab 停靠；首次 Snapshot 失败使用专用重试，不恢复代理页普通手动刷新。极矮连接页保留完整工具栏，并允许滚动查看原因与恢复入口。

从 `8f95ee7` 导出独立源码，仅叠加本任务文件，排除共享树原有 16 项草稿。`make check build` 通过（TUI 168.811 秒），八项 Python 解析测试通过；`./scripts/verify-linux.sh lazyclash-e2e` 在已有 Debian/arm64 VM 实际运行全部可运行包及 Ultraviolet 测试通过并清理临时文件。首轮完整回归发现日志筛选空结果丢失恢复通知，保留原断言修复后复跑通过；初次读取失败、恢复按钮及 60×9 / 40×9 滚动边界另有回归。最终日志页头/底部状态补丁通过日志、页头、空态、帮助及矮屏定向测试（18.303 秒）、同范围 Linux 实测、vet 与产品构建。

真实 controlling PTY 使用隔离静态状态夹具，覆盖四主页面四类状态、首次读取失败、配置与集合及通知空态，中英文各完成 80×24、60×18、40×16 与恢复，共 216 帧；最终日志初读失败状态条另复核中英文 8 帧。已目视关键中文窄屏及中英文失败画面。PNG 按真实 PTY 字符格及颜色重绘；夹具不执行页面任务，恢复操作由模型回归验证，读取、服务、模式、节点操作计数均为零，本轮未操作实际 Mihomo/systemd/TUN。首次定向状态条 runner 未及时排空跳过帧的 PTY 缓冲，修正探针后通过，产品无需因此调整。

证据位于 `.test-artifacts/empty-states/`：`source-manifest.json`、`check-build.log`、`linux.log`、`final-state-tests.log`、`final-linux-states.log`、`python.log`，以及 `pty-final/results.json`、`pty-final-log-status/results.json` 和相应文本、ANSI、PNG；早期失败及边界探针也保留在该目录。

## Connections 简洁搜索与页头暂停（2026-11-16）

搜索框复用规则页的圆角边框与 Bubbles 编辑器，框内仅保留输入和清空。活跃/已关闭标签、框外计数与排序在宽屏同排；默认计数为总数，非空查询显示匹配数 / 总数。窄屏将标签与排序移到输入上方，按最大计数比例和最长排序文案预留空间，避免输入或切换排序推动搜索框。正常实时状态省去独立文字行，暂停说明、本次历史范围和不可用状态继续显示。

暂停/继续移至页头“关闭全部”左侧，累计流量继续靠右；窄屏使用动作图标。鼠标、Tab 与 p 共用暂停条件，详情、关闭确认、忙碌和退出期间不允许暂停。原有活跃/历史搜索、六种排序、冻结与恢复、只读详情、单条关闭和关闭全部确认保留。更新搜索后的 Tab 顺序以及框外排序的命中回归。

从 `77a77dc` 导出独立源码，仅叠加本任务文件，排除共享树的概览、侧栏及页头测试草稿。完整 `make check build`、连接/搜索/页头定向 race 和八项 Python 回归通过。首版测试通过后，只读审计发现英文正文 50 列、中文正文 44 列切换长排序文案会换行；新回归先在旧 fallback 中复现，再验证统一最大排序宽度修复。修正后的连接/搜索/页头定向测试、vet 和产品构建通过。源文件清单、初始及临界红测、测试日志保存在 `.test-artifacts/connections-simplify/`。

`./scripts/verify-linux.sh lazyclash-e2e` 在已有 Debian/arm64 专用 VM 实际运行全部可运行包测试并清理临时文件，通过。临界宽度修复后的最终源码另通过连接布局定向 race、Linux 连接/搜索/页头定向回归及产品构建；分别记录于 `final-race.log`、`final-linux.log`、`final-build.log`，首次完整检查为 `check-build.log` 与 `linux.log`。验证未混入其他会话草稿。

真实 controlling PTY 完成中英文 × True Color、ANSI256、NO_COLOR 六组全流程，覆盖 200×45、160×45、120×32、80×24、60×20、40×16 及恢复。最终二进制另完成中英文 True Color 全流程，并在英文 54×20、中文 48×20 的临界尺寸逐一验证六种排序，搜索框四个边界、框外计数和排序位置保持一致。覆盖页头暂停/继续与框外排序点击、标签与清空点击、键盘输入归属、冻结后的历史收集、只读详情及关闭全部取消/确认。每组单条关闭一次、全部关闭一次、最终活跃零条；服务、模式和节点修改均为零。缩放探针先等待新尺寸完整帧再采坐标，避免混用旧帧位置。已目视最终中文宽窄屏；PNG 按真实 PTY 字符格与颜色重绘，后端为隔离内存夹具，本轮未执行真实 Mihomo 生命周期或 TUN 操作。

终端证据为 `pty/20261116-180836-789f07/` 的前四组、`pty/20261116-181454-a1654e/` 的中文两种颜色补测，以及 `final-pty/20261116-181630-6c022c/` 的最终两组与 `sort-boundary.json`；日志为 `pty.log`、`pty-remaining.log` 和 `final-pty.log`。完整源码与日志均位于 `.test-artifacts/connections-simplify/`。


## 概览内核卡片与启停提示（2026-11-16）

内核名称和当前版本合并为同一组信息，真实运行时长放在其下；右侧状态增加方括号控件轮廓，下方明确显示「点击停止」或「点击启动」。状态与提示共用一个两行点击区域和单一键盘焦点，保留 Enter / Space 启停；窄屏分行，长时长及启停过程保持控件位置和卡片高度稳定。忙碌、过渡、未知和不可用状态隐藏操作提示，不提供悬停反馈；键盘仍可聚焦查看状态。

## 当前页帮助与实际按键对齐（2026-11-16）

帮助仅保留当前页操作与通用说明，当前页在前，其他页面只保留数字切页索引。中英文同步核对七页及通用输入路由：区分代理组与节点的 Enter、配置点击与详情、连接列表/历史/关闭确认、规则隐藏内容与搜索选项、日志暂停及重连、概览卡片与 Toggle、设置控件。内核快捷键按页选择，不再用通用刷新描述规则重读和日志重连；移除已删除的自定义规则编辑说明，补充帮助自身操作及静默通知、取消与关闭的区别。

从 `54d6126` 导出独立源码，仅叠加本任务文件，排除共享工作区原有六个页头/侧栏草稿。帮助、导航输入隔离和提示开关定向回归通过（2.707 秒），i18n 全部测试、相关包 vet、产品构建通过；共享工作区同范围回归也通过。新增检查覆盖各页帮助仅包含自身操作和通用说明，以及内核操作、刷新文案按页匹配。

真实 controlling PTY 使用隔离内存后端，英文 True Color、中文 NO_COLOR，七页各覆盖 80×24 与 60×18，共 28 组；验证当前页首屏、Space 翻页、Home/End、Tab+Enter、Ctrl+T、Esc/? 关闭，并目视中文规则窄屏与英文连接页 PNG。服务、模式、节点修改均为零；本轮未操作实际 Mihomo/systemd/TUN。PNG 由真实 PTY 字符格及颜色重绘。证据位于 `.test-artifacts/help-audit/`：源码清单、定向测试/i18n/vet 日志、`pty-results.json` 及两种语言的终端转储与 PNG。

## 规则计数与搜索框同排（2026-11-16）

计数移至搜索框外右侧，与输入文字同排并间隔两格；未筛选显示总数，非空搜索显示「匹配数 / 总数」，不带单位、显示或匹配顺序说明。按最大比例预留宽度，输入及清空不推动边框；计数不再占用框下一行。窄屏沿用匹配控件换行，极窄时优先保留输入，正则错误仍单独显示诊断。规则保持内核原始匹配顺序。

从 `f6b38a6` 导出独立源码，仅叠加本任务文件，排除共享树其他会话的页头和侧栏草稿。`make check build` 通过（含仓库内 Ultraviolet 测试与 vet，TUI 147.438 秒）；共享树规则、搜索、列表密度及计数可用性定向回归通过（TUI 21.192 秒），八项 Python 测试通过。`./scripts/verify-linux.sh lazyclash-e2e` 在专用 Debian/arm64 VM 实际执行全部可运行包测试通过，并清理本轮临时文件。

真实 controlling PTY 完成英文 True Color 和中文 NO_COLOR 两组，覆盖 160×45、120×32、80×24、60×20、40×16 及恢复。检查默认总数、筛选比例、空结果、无效正则、清空恢复、框外对齐、滚动固定和控件无重叠；每组规则读取三次，服务、模式、节点修改均为零。已目视英文宽屏和中文 40 列筛选截图；PNG 由实际 PTY 字符格与颜色重绘，后端为隔离内存夹具，本轮未运行真实 Mihomo/systemd/TUN 流程。证据及源码清单位于 `.test-artifacts/rules-inline-count/`，最终终端证据为 `pty-en-final/20261115-022239-9f0952/`、`pty-zh-final/20261115-022239-022be2/`。首轮 PTY 探针未容纳计数后的选项说明，修正探针后通过，产品无需调整。

## 全页按键提示与实际操作对齐（2026-11-15）

按当前焦点和输入处理顺序生成提示：Connections 区分搜索、详情、关闭确认、历史只读、空列表与暂停状态；Logs 区分搜索、暂停/恢复、级别和视图。Proxies 隐藏当前已选节点的空操作，按实际组与测速状态提示开始或取消，Direct、空结果、只读详情及不可进入的引用不再显示无效动作。集合弹窗区分编辑、更新资格和具体控件。Profiles 区分 URL 输入、卡片、菜单和详情操作；Overview 只读卡及不可用 Toggle 不提示 Enter；Settings 按具体控件说明操作。共同提示另覆盖端口、删除确认和通知按钮；独占按键的菜单/确认框提示关闭后才能打开帮助，极窄屏保留可用的 Esc。连接页帮助不再将 s 排序误写为启动，或提示无效的全局重读。

从独立源码验证，排除原有六个页头/侧栏草稿及验证期间其他会话新增的规则计数布局。TUI 和 i18n 全部测试通过（TUI 153.159 秒），相关包 vet、产品构建与八项 Python 解析测试通过；最终按键提示、规则展开、帮助及返回层级回归在专用 Debian/arm64 VM 实际执行通过并清理临时文件。全量检查发现前一轮短规则不再展开后，两处跨页测试仍使用完整短规则；改为有条目数的 RuleSet，并新增展开成功的前置检查，原层级、后台任务与滚动断言保留，独立提交为 `f6b38a6`。修改前的失败在上一轮独立源码复现，最终全量复跑通过。

真实 controlling PTY 完成 Proxies、Providers、Connections、Logs、Overview、Settings 及 Profiles URL 的中英文 True Color 验证，涵盖 40 列窄屏至宽屏及尺寸恢复。重点目视检查当前节点无选择提示、历史连接详情无关闭或列表操作、暂停日志提示恢复、确认框取消动作、只读概览卡、输入框导入和设置控件。Profiles 详情/菜单另导出 23 份模型文本并核对 PNG；其旧完整 runner 要求生产 CLI，未用测试二进制冒充该流程。后端为隔离内存夹具，本轮未操作实际 Mihomo/systemd/TUN 或真实订阅。

证据位于 `.test-artifacts/page-key-hints/`：`source-manifest.json`、`tests.log`、`final-isolated-hints.log`、`final-linux-hints.log`、`vet.log`、`build.log`、`python.log`，以及 `pty-connections/`、`pty-logs/`、`pty-proxies/`、`pty-providers/`、`pty-overview/`、`pty-settings/`、Profiles 输入和模型转储目录。其他会话的未完成改动及原有草稿未纳入本次提交。

## 规则页按实际隐藏内容提示展开（2026-11-15）

底栏仅在当前规则有被截断的条件、类型、目标或额外条目数时显示「Enter 查看完整内容」，展开后显示「Enter 收起」；完整短规则不显示该提示，Enter 不再切换不可见的展开状态。判断复用当前行的实际渲染，随焦点和窗口宽度更新；已展开后拉宽仍可显式收起，搜索中的 Enter 继续只结束输入并聚焦结果。

独立导出源码排除原有六个页头/侧栏草稿，Rules、规则集合、按键提示、帮助与停止态定向回归通过（15.383 秒），i18n 全部测试及相关包 vet 通过；同一测试范围在专用 Debian/arm64 VM 实际运行通过，最终产品构建通过。新增回归覆盖短规则画面和状态不变、长条件/类型/目标、中文、零条目集合、缩放、焦点转移及搜索输入归属。已有展开测试改用真正可展开的长目标，保留原搜索、身份、焦点和滚动断言。

真实 controlling PTY 完成中英文 True Color，覆盖 160×45、120×32、80×24、60×20、40×16 及恢复，精确核对无提示/查看完整内容/收起三种表现和短规则 Enter 前后画面相同。后端为隔离内存夹具，每组读取三次，服务、模式、节点修改均为零；本轮未运行真实 Mihomo/systemd/TUN 流程。最初脚本遗留短规则 Enter 后的 Esc，按新语义会返回导航，已删除该多余按键再完成全流程。证据位于 `.test-artifacts/rules-expansion-hints/`，包括源码清单、定向测试日志和 `pty/20261115-020418-f2ed75/` 的字符转储与 PNG。

## TUI 密度、响应式布局与交互修正（2026-11-15）

按确认的方向实现侧栏按高度切换单行、Rules 宽屏表格与窄屏双行、Logs 默认单行、代理与订阅紧凑卡片、基于可用宽度的双列和 Connections 表格。搜索框保留三行边框，Settings 保持铺满并缩短标签到控件的距离，内核保留 Toggle。新增代理搜索、当前节点定位和固定组名；修正底栏提示优先级、当前页帮助顺序、停止态入口、页头常驻内核状态、弹窗裁切、全角字符补位、流量值换行和翻页焦点。Overview、Settings 显示已保存的 mixed 代理端口；Toast 保持右上，普通成功与信息反馈静默，错误、警告和重要通知保留，短任务不立即弹进度。

最终源码为 `273f5f6`，从独立导出目录验证，排除共享工作区原有六个页头/侧栏草稿。`make check build` 通过（含本地 Ultraviolet 测试及 vet，TUI 140.882 秒），八项 Python 终端解析测试通过；`./scripts/verify-linux.sh lazyclash-e2e` 在既有 Debian/arm64 VM 实际执行全部可运行包测试通过并清理临时文件。共享树定向布局回归及最终构建也通过。前两轮 Linux 检查触及原整包五分钟上限：先修复固定组名引入的代理正文重复渲染，再复用状态测试夹具，并将脚本上限与 Go 默认十分钟对齐；保留全部 700 种状态组合和断言。72 场渲染/命中区域等价检查通过，代理滚轮基准的两种规模中位耗时分别降低约 39% 和 49%；失败日志与基准原始记录均保留。

192 场渲染覆盖中英文、七页及展开代理/停止态/端口错误，尺寸为 60×18、80×24、99×24、100×24、114×24、115×24、120×18、120×40、160×50、220×60。80×24 首屏完整显示 Rules 7 条、Logs 14 条、代理节点 14 个、Profiles 3 张卡，代理目录显示全部 12 组。114→115 列仍保持双列，120×18 显示全部七个导航入口；120×40 的流量图进入首屏，图下指标仍需滚动。最终矩阵基于 `5a153ce`，后续仅修改空态操作提示和测试；空态提示另有最终版本的本地及 Linux 定向验证。PNG 根据字符格与样式绘制，夹具流量图没有历史采样，因此仅显示网格。

真实 controlling PTY 完成代理搜索、Rules、Logs、Connections、Overview、Settings 的中英文 True Color 交互及缩放；端口弹窗另覆盖 NO_COLOR、长输入和重复端口校验。覆盖搜索输入隔离、定位与滚动、展开、暂停/恢复、断线重连、列布局、完整输入边框及可见错误/按钮。后端使用隔离内存夹具，本轮没有把它宣称为实际 Mihomo、systemd 或 TUN 端到端验证。

源码清单、最终测试日志和截图索引位于 `.test-artifacts/layout-optimization/`：`final-source-manifest.json`、`final-check-build.log`、`final-linux.log`、`final-python.log`、`final/_summary.md`、`final/_manifest.tsv`、`proxy-render-audit/`。终端证据为该目录的 `proxy-search-final/`、`pty-connections-final/`、`mixed-overview/`、`mixed-settings/`，以及 `.test-artifacts/layout-fixes-density/` 和 `.test-artifacts/layout-fixes-modal/`。原有六个未提交草稿保持独立，未纳入本次提交。

## 概览内核状态 Toggle（2026-11-15）

内核卡复用通用 Toggle，将实际运行状态与启停入口合并。标题、右上版本、Mihomo 名称和原主题保留，有效运行时长在左、Toggle 在右，窄屏分行；移除独立启停、重启和重复状态文字。操作先读取实际 Snapshot，保留明确的启动或停止意图，再调用既有 Control；成功与失败均由既有 begin 流程回读状态，沿用任务 ID、状态代次和运行观测时间水位拒绝旧消息。过渡、未知、不可用及忙碌状态拒绝重复输入。概览 r 不再重启；设置页、CLI 和底层重启能力保留。

从 `824c3b6` 导出独立源码，仅叠加本任务文件与 `dashboard_test.go` 中两处卡片断言，排除其他会话的六个顶栏/侧栏草稿。完整 `make check build`、`./scripts/verify-linux.sh lazyclash-e2e`、Toggle/生命周期定向 race 和八项 Python 解析回归通过。Linux 验证实际执行专用 Debian/arm64 VM 中的全部可运行包测试及仓库内 Ultraviolet 测试，并清理临时二进制。单元回归覆盖启停预检、失败回读、外部状态变化、异步旧结果、重复按键、状态与时长展示、单一焦点、窄屏及生命周期布局稳定。长时长回归先复现超过 99 小时在临界宽度换行导致的控件跳动，再验证按完整时长范围预留布局后，中英文、100 小时及最大 Duration 的 on/pending/off 高度与命中区域保持一致。

真实 controlling PTY 完成中英文 × True Color、ANSI256、NO_COLOR 六组，覆盖 160×45、120×32、80×24、60×20、40×16 及恢复；服务、模式、节点和 TUN 修改均为零。长时长布局修正后，重建最终二进制，再完成中英文 True Color 的五尺寸与恢复并目视宽屏、40 列窄屏 PNG；英文 40 列固定分行，中文 40 列同排。PNG 根据真实 PTY 字符格与样式重绘，后端为隔离内存夹具。

`scripts/core-toggle-e2e.py` 使用真实产品、已有 Mihomo 的本地副本及随机隔离 systemd 用户服务，通过鼠标启动、Space 停止、忙碌时重复输入、实际端口冲突启动失败后回读停止状态、外部 CLI 启停同步、CLI 重启后 PID/运行时长重置、概览 r 无效和窄屏恢复。测试只创建并清理自己的服务与临时目录。实际捕获启动中帧；停止操作过快，未捕获完整停止中帧，该过渡显示由模型测试覆盖，不将其宣称为实际截图验证。

证据位于 `.test-artifacts/core-toggle/`：`source-path.txt`、`source-manifest.json`、`final-check-build.log`、`final-linux.log`、`race.log`、`final-python.log`；六组 PTY 为 `overview-final/20261112-205120-80d4b9/`，真实服务结果为 `e2e/result.json`，最终布局截图为 `pty-layout-final/20261115-001024-75d79a/`。

## 通用 Toggle 组件（2026-11-12）

新增包内 `toggleModel`、外部状态同步、只读切换意图和 `renderToggle`，复用 Mariana 主题、Bubbles key 及现有显示格宽度工具。零值为 Unknown，只有 On/Off 可以产生意图；Pending 保留最后确认状态，Unavailable、Unsupported、Unknown 拦截操作。支持六种文案覆盖、固定或自然稳定宽度、左右对齐、主题焦点下划线和弹窗弱化。未接入或修改任何业务页面。API 与父级异步约定见 [TUI Toggle 组件](tui-toggle.md)。

从 `1351190` 导出独立源码，仅叠加 Toggle 源码、测试、PTY 脚本和复用文档，排除共享树另会话的六个顶栏/侧栏草稿文件。`make check build` 通过（全部 Go 和仓库内 Ultraviolet 测试、vet、产品构建，TUI 51.220 秒）；Toggle 定向 race 通过（1.993 秒），八项 Python 回归通过；共享树的 Toggle 定向测试、vet 和产品构建也通过。共享树全测另有 `TestProxiesDefaultSortReturnsToItsGroupAfterHeaderClick/80` 失败，已在未添加 Toggle、仅含原有六个布局草稿的基线中复现相同失败，未修改其他会话的测试或实现。

`./scripts/verify-linux.sh lazyclash-e2e` 在已有专用 Debian/arm64 VM 实际执行全部可运行 Go 和 Ultraviolet 测试通过，并完成临时二进制清理。普通用户 uid 501，systemd 用户 manager running，Linger=yes。

`scripts/toggle-pty.py` 使用真实 controlling PTY 完成中文、英文 × True Color、ANSI256、NO_COLOR 六组，每组覆盖 160×45、120×32、80×24、60×20、40×16 及恢复。检查六种状态和颜色、右对齐、焦点下划线、两个控件的输入归属、Pending 连续按键、不支持/不可用/未知的操作拦截，以及新权威观测使旧结果失效。每组操作计数均为 `[2, 1]`、拒绝旧结果一次、最终两个控件均 Off；未设置终端默认颜色。已目视中文宽屏和 40 列窄屏的 PNG；PNG 由实际 PTY 字符格与样式重绘，后端仅为组件内存夹具，没有操作实际 Mihomo、系统服务、代理或 TUN。

独立源码、清单和日志位于 `.test-artifacts/toggle/`：`source/`、`source-manifest.json`、`check-build.log`、`linux.log`、`python.log`、`shared-baseline.log`、`pty.log`。含截图的六组终端证据位于 `pty-png/20261112-203058-28eb22/`。

## 规则列表按事件读取（2026-11-12）

生效规则列表移除每轮结束后的五秒轮询，改为进入/返回页面读取一次；已应用配置、控制地址、内核进程（含同 PID 不同单调起点）或服务检查可用性变化时取消旧任务并重读。规则集合完成事件即使在弹窗关闭后到达，也会使同来源的规则观测失效。订阅仅下载未应用、名称和待应用元数据变化、运行时长校时、首次版本补齐及独立 API 指标错误不触发整表读取。g / Ctrl+R 保留于帮助及失败重试入口，中英文底栏不再常驻重读提示。相同来源重读期间保留可用列表、筛选、焦点、展开与滚动位置；来源变化或查询失败不将旧数据当作当前规则。

从 `827ac70` 导出独立源码，仅叠加本任务的十四个源码/文案/脚本文件，排除共享工作区其余顶栏和侧栏草稿。最终 `make check build` 通过（含仓库内 Ultraviolet 测试、vet 与产品构建，TUI 51.449 秒），规则事件生命周期定向 race 通过（3.541 秒），八项 Python 回归通过。新回归先在旧轮询实现复现失败，再验证进入/返回、配置与进程来源切换、旧响应与取消、未应用订阅、服务检查失败/恢复、手动重读保留状态，以及弹窗关闭后的集合完成事件。旧结果被来源守卫拒绝时，也不会继续影响共享核心状态。

真实 controlling PTY 完成中英文 × True Color、ANSI256、NO_COLOR 六组，各覆盖 160×45、120×32、80×24、60×20、40×16 及恢复。每组在规则页停留 6.2 秒，整个流程精确 `queries=3`（首次进入、切页返回、手动 g），服务、模式、节点修改均为零；检查底栏无 Ctrl+R、搜索与行内展开保留。最终独立源码另完成中文 True Color 全流程并目视宽屏底栏，证据分别为 `.test-artifacts/rules-events/pty-final/20261112-104005-32887f/` 与 `.test-artifacts/rules-events/isolated-pty/20261112-104346-246d22/`。PNG 根据实际 PTY 字符格与颜色重绘，后端为隔离内存 fixture，没有操作实际 Mihomo 或系统服务。

`./scripts/verify-linux.sh lazyclash-e2e` 在专用 Debian/arm64 VM 实际执行全部可运行包测试及仓库内 Ultraviolet 测试通过，脚本成功清理本轮暂存；日志为 `.test-artifacts/rules-events/isolated-linux.log`。

独立源码、清单及日志位于 `.test-artifacts/rules-events/`：`source/`、`source-manifest.json`、`isolated-check-build.log`、`isolated-race.log`、`isolated-python.log` 和 `isolated-pty.log`；六组 PTY 汇总为 `.test-artifacts/rules-events-pty-final.log`。

## 终端代理 Shell Integration（2026-11-12）

概览「网络设置」新增终端代理，首次经 TUI 确认安装 Linux Bash/Zsh/Fish 初始化脚本和启动引用。移除旧 `init` 与生成的 on/off 函数，保留手动 `env`。pending 以真实 Shell 身份绑定；第一次 source 注册 Hook 后立即同步并迁移会话，之后提示符只读小型变更记录。Shell 内存保存八项原始变量及 export 属性，关闭恢复；状态区分用户请求与实际回执。端口发布与应用观察/提交共用管理锁，防止较旧观测覆盖新端口。卸载先恢复当前 Shell，再由限时清理进程清理；持久票据支持失败后重试，保留其他待激活及已加载终端。

本轮从 `a9b1d7a` 导出本功能独立源码，排除共享工作区另一会话的六个顶栏/侧栏文件。完整 `make check build`（全部 Go 与 Ultraviolet 测试、vet、构建）、终端代理相关 race、8 项 Python 回归通过。`./scripts/verify-linux.sh lazyclash-e2e` 实际运行 Linux/arm64 的全部可运行包测试通过，包含真实 controlling PTY 的三 Shell 身份/祖先验证。共享树较早全测中的既有 80 列代理滚动夹具失败来自另一会话布局草稿；未修改夹具或把草稿纳入本功能。

最终实际 Linux Shell：Bash 5.2.15、Zsh 5.9、Fish 3.6.0。`shell-integration-pty.py` 用同一 Manager API 写入请求，实际生产 CLI 执行 attach/finalize/status，三个 Shell 均验证：首次 source 同一条命令内立即生效、大小写原始值不同、多行/引号/空值/unset/未导出值精确恢复、重复 source、端口同步、A 关闭而 B 保持开启。脚本/Go 回归另覆盖 PROMPT_COMMAND 数组与状态、原有 Zsh Hook、Fish universal 不变、自定义提示符、readonly 拒绝接管、损坏/缺失状态保留环境、退出清理、安装/卸载中断、待激活请求保留及卸载后其他已加载终端继续开关。

`shell-startup-pty.py` 七场通过：Bash 非登录、数组 Prompt、三种实际优先登录文件，Zsh ZDOTDIR 与 Fish conf.d；每场验证自动加载和原提示符继续执行。

`shell-tui-e2e.py` 使用真实产品 TUI、已有 v1.19.33 Mihomo 的本地副本和随机隔离 systemd 用户服务，实际通过 Bash 全流程：点击开启并确认安装、恢复终端后只提示一次 source、首次 source 即生效、`curl -I https://github.com` 经本地代理 CONNECT 隧道取得 HTTP 200、运行端口提交后自动更新、TUI 关闭代理恢复原值、SIGKILL TUI 保留已应用环境、卸载在恢复回执后移除脚本。HOME/cache/data 为临时目录；为使 systemd 发现服务，随机 unit 写入 VM 正常用户 unit 目录，集成脚本仅使用事前确认不存在的专用 shell 子目录。测试后自己的服务、unit、脚本及临时目录清理；未修改真实用户的 Shell 启动文件或现有代理服务。

证据在 `.test-artifacts/shell-integration/`：`source-path.txt`、`source-manifest.json`、`final-check-build.log`、`final-linux.log`、`final-race.log`、`final-python.log`；实际 PTY 为 `hooks-final/`、`startup-final/`；真实 TUI、curl 与网络卡片文本为 `tui-final/`。使用与支持边界见 [Shell Integration](shell-integration.md)。完整 Mihomo/systemd TUI 流程实际覆盖 Bash；Zsh/Fish 的环境同步和启动链由上述真实 Shell PTY 覆盖，没有将它们称为真实服务 TUI 全流程。


## 概览卡片信息层级与网络设置（2026-11-10）

按已确认的预览落实六卡片：第一排内核状态 / 当前配置，第二排网络设置 / 代理模式，下方为通栏实时流量与运行环境。同排等宽等高，窄屏单列；配置、网络、代理入口位于标题右侧，放不下时换行，进入卡片仍只移动焦点。配置名称和状态突出，来源与更新对齐；网络卡显示系统代理与 TUN 的能力、状态及操作，地址移至既有端口详情。系统代理仍不可用，主机 TUN 保留原有确认、状态守卫及异步应用。实际 Direct 隐藏节点，Global 使用 GLOBAL；未知与漂移状态保持明确。流量按上传 / 累计上传、下载 / 累计下载、连接数 / 内存分组，运行环境按平台、服务、自启动排列。

从 `ac72dda` 导出独立源码，只叠加本任务，排除共享树其余顶栏与侧栏草稿。最终 `make check build` 通过（含仓库内 Ultraviolet 测试、vet、产品构建，TUI 52.435 秒）；`./scripts/verify-linux.sh lazyclash-e2e` 在已有 Debian/arm64 专用 VM 实际执行全部可运行包测试，通过并完成清理。八项 Python 解析回归通过。回归覆盖标题按钮命中与缩放、显式进入后才激活、能力与忙碌守卫、实际模式和目标偏好的区别、陈旧节点隐藏、失败来源残留指标不复用，以及查看详情后返回设置页的控制地址脱敏。后者先以含凭据、路径、查询和片段的虚构 URL 复现失败，再修正设置摘要；端口详情取新读取的端口，不把草稿或旧快照当作当前地址。

真实 controlling PTY 完成中英文 × True Color / ANSI256 / NO_COLOR 的运行状态六组，以及中文 True Color 的停止、不可用、漂移、待应用、直连五组，共 11 组。每组覆盖 160×45、120×32、80×24、60×20、40×16 及恢复，核对网络 / 模式顺序、标题动作、无边框与焦点轮廓、Tab 揭示、滚动和跳页；网络详情各读取一次，服务、模式、节点、TUN 和设置写入计数均为零。已目视中文宽屏、40×16 及英文无色窄屏。PNG 由实际 PTY 字符格与颜色重绘，后端为隔离内存夹具，本轮未操作真实 Mihomo 或主机 TUN，也未重跑完整服务生命周期 E2E。

初次全包检查发现鼠标测试仍要求旧入口文字、内置配置夹具缺少启动后的实际模式，均已更新后通过；漂移 PTY 夹具报告 Global 却缺少 GLOBAL，补齐真实组并检查 GLOBAL 后通过，没有放宽产品的实际模式判断。源码、清单和最终完整检查位于 `.test-artifacts/overview-cards-implementation/`，入口为 `source-manifest.json`、`check-build.log`、`linux.log`、`python.log`；终端汇总及原始证据位于 `.test-artifacts/overview-design/final-pty-summary.json`、`final-pty-{en,zh}/`、`final-pty-edges/`、`final-pty-edges-fixed/`。

## 概览内核状态与成对卡片对齐（2026-11-10）

第一排改为「内核状态 / 当前配置」，与第二排各自保持两卡等宽等高、顶底对齐，奇数宽度多出的一格留在卡片外。补齐空间放在正文与底部按钮之间；窄屏保持单列自然高度。所有概览卡片的标题与正文间留一行空白。内核版本常态放在标题右侧，运行状态与真实运行时长放在正文，按钮简化为「启动 / 停止 / 重启」（Start / Stop / Restart）。正常状态移除 PID、期望状态和管理入口；版本不一致、失败、意外退出和监控不可用按需展开，未知服务状态不当作停止。

运行时长从既有 `systemctl show` 读取 `ExecMainStartTimestampMonotonic`，要求活动主进程与 `ExecMainPID` 一致，结合本机单调时钟换算；不新增运行时长轮询。缺失、未来或无效启动时间不显示计时；重新打开 TUI 保留当前进程的真实时长，重启后重置。进程身份同时包含 PID 与原始启动时间，覆盖 PID 重用；单调时钟锚点的微小重算不触发完整配置快照或清空同实例流量历史。

从 `60694d3` 导出独立源码，仅叠加本次内核状态、计时和成对布局改动，共用文件按本任务字段或翻译键合并，排除其他会话的全局布局草稿。最终标题位置和简短按钮版本通过 `make check build`（含应用及仓库内 Ultraviolet 测试、vet、构建，TUI 42.891 秒）；共享工作区的内核状态、概览、本地化与导航定向测试及产品构建通过。此前相同服务和进程身份实现已通过 service/app/TUI 定向 race、八项 Python 解析回归及 `./scripts/verify-linux.sh lazyclash-e2e` 的 Linux/arm64 实际全量测试。另在专用 VM 运行临时 systemd 用户服务，实测重新创建适配器后时长继续增长、重启后 PID 与起点变化、停止后清空计时；服务设置 45 秒运行上限并完成清理，没有操作用户的 Mihomo 实例。

最终真实 controlling PTY 完成中英文 × True Color / NO_COLOR × 运行 / 停止八组，均覆盖 160×45、120×32、80×24、60×20、40×16 及恢复，核对标题版本、简短启停按钮、同排卡片尺寸与操作区对齐、无边框与焦点轮廓、Tab 自动揭示和只读跳页。全部服务、模式、节点及 TUN 修改计数为零，已目视检查中文宽屏与 40 列窄屏。此前还覆盖 ANSI256、服务不可用、版本与模式漂移、配置及 TUN 待应用场景；这些较早截图中的版本尚在正文。PNG 由真实 PTY 字符格与颜色重绘，使用隔离内存后端，没有把 fixture 数据当作真实内核观测。

证据位于 `.test-artifacts/core-status/`：`source-manifest.json`、`final-isolated-check-build.log`、`final-labels-tests.log`、`final-i18n.log`、`final-build.log`、`race.log`、`final-ui-race.log`、`isolated-linux.log`、`real-systemd.log`、`python-final.log`，以及最终 PTY 的 `final-pty/20261110-015146-b33974/`。

## Connections 活跃/已关闭与页头累计量（2026-11-10）

累计下载和累计上传移至页头右侧、“关闭全部”之前，不再显示内存。空间不足时依次使用 ↓/↑ 简写和关闭图标，保持页头动作可用。活跃/已关闭标签位于搜索框左侧，先选范围再筛选；窄屏标签换至搜索框上方。计数不随搜索改变，状态行显示当前标签的匹配数；v 切换标签，搜索编辑中的 v 始终作为文字输入，Tab 按标签、输入和控件的视觉顺序移动。

Mihomo `/connections` 仅返回活跃数组，无已关闭数量或历史查询。参考 Verge Rev 的前后快照差集，本次运行在内存保留最近 500 条观察到结束的连接：保存最后一次采样数据及发现消失的时间，可按原有字段搜索、排序和查看只读详情。暂停冻结活跃/已关闭两个展示集合及页头累计量，后台仍继续记录；错误或断线中断比较，不把整表误归档，旧记录仍可离线查看。PID/版本/安装身份或累计计数器重置时清理旧历史；同 ID 不同开始时间为独立寿命，同寿命重复结束更新原记录。历史及已经结束的原活跃详情保持只读，ID 重现和核心切换都不能重新暴露单条关闭操作。短于采样间隔、断线期间或启动前的连接无法补查，历史流量并非内核最终值，记录不写入磁盘。

从 `60694d3` 导出独立源码，仅叠加连接功能，排除共享树其他布局、服务和内核状态草稿；共用翻译文件只提取三项连接帮助文本。最终独立源码通过 `make check build`（含应用及仓库内 Ultraviolet 的测试、vet、构建）、连接/搜索/页头定向 race、八项 Python 回归。`./scripts/verify-linux.sh lazyclash-e2e` 在已有 Debian/arm64 专用 VM 内实际运行全部可运行包测试并清理临时目录。回归覆盖连续观测、失败间隔、身份与计数重置、深拷贝、500 条上限、稳定次序、ID/寿命重用、离线查询、只读保护、冻结/恢复、筛选和各尺寸导航。

真实 controlling PTY 完成中英文 × True Color、ANSI256、NO_COLOR 六组，活跃和已关闭两种模式均覆盖 200×45、160×45、120×32、80×24、60×20、40×16 及恢复。验证页头累计量位于右侧且无内存、宽屏标签位于搜索左侧与窄屏换行、v 输入归属、暂停时关闭历史仍为 0/恢复后为 1、已关闭记录搜索和详情只读、返回活跃 47 条、关闭全部后本地历史 48 条、原 ID 匹配 1/48 与 flow 匹配 44/48。每组单条关闭一次、关闭全部一次、最终活跃零条，服务/模式/节点修改均为零。最终中文 True Color 另验证历史页底栏只读且不提示 x 关闭。已目视宽、中、窄双模式；PNG 根据真实 PTY 字符格重绘，使用内存后端，未操作真实 Mihomo 或系统服务。

证据在 `.test-artifacts/connections-archive/`：`source-manifest.json`、`final-check-build.log`、`final-race.log`、`final-linux.log`、`python.log`、`final-model.log`、`pty/20261110-012817-f3b260/summary.json`，以及最终中文 `final-pty/20261110-013225-5c5f4c/`。成功通知遵循原遮挡策略，runner 等待通知自然退出后再读取页头；未放宽累计量、历史范围或只读断言。


## Connections 顶部响应汇总（2026-11-10）

按官方 `/connections` 返回字段，顶部改为有明确标签的累计下载、累计上传、内存占用和活动连接数；分别取 `downloadTotal`、`uploadTotal`、`memory` 和 `connections` 数组长度。四项来自同一次连接快照，搜索只改变下方匹配数，暂停同时冻结汇总和列表。独立 `/memory` 来源不参与此统计。不可用显示 `--`，空数组显示活动数 0，仍保留内核累计量与内存；无符号内存避免转为负数。

统计按实际正文宽度及本地化标签长度排成四列、两列或单列，160 列终端四项同排；80/60 列两行，40 列四行；120 列中文可同排、英文分两行。行数纳入固定工具栏的高度，至少保留两行正文，极短窗口沿用正文内滚动退化。页头移除重复 live 活动数，仅保留关闭全部，避免与暂停的快照计数冲突。筛选数在运行/暂停状态之前，优先保留窄窗口中的匹配信息。

从 `a1a06a0` 导出独立源码并只叠加本次改动，保留共享树另会话的全局布局草稿。隔离源码 `make check build` 通过（app 40.933 秒、TUI 46.829 秒，含仓库内 Ultraviolet 测试与 vet），统计/暂停/搜索定向 race 通过（16.436 秒），八项 Python 回归通过。`./scripts/verify-linux.sh lazyclash-e2e` 在已有 Debian/arm64 专用 VM 内实际运行全部可运行应用与 Ultraviolet 测试，通过并清理本轮临时目录。模型回归覆盖数据源区别、搜索范围、暂停恢复、空与不可用、无符号内存、各宽度的占行、极小尺寸恢复及通知不遮挡搜索。

真实 controlling PTY 完成中英文 × True Color、ANSI256、NO_COLOR 六组，覆盖 200×45、160×45、120×32、80×24、60×20、40×16 及恢复。夹具把连接响应内存设为 32 MiB、独立内存来源设为 64 MiB，验证顶部始终读取前者；搜索匹配数为 1/1/24 时活动总数仍为 48，暂停期间全部统计保持且恢复后总量变化，滚轮不移动固定统计。每组单条关闭一次、关闭全部一次、最终剩余零条；累计量和内存保留、活动数归零，服务/模式/节点修改均为零。已目视检查中英文宽屏与 40 列、中文 80 列。PNG 按真实 PTY 字符格和颜色重绘，使用隔离内存后端，未访问实际 Mihomo 或操作系统服务。

证据在 `.test-artifacts/connections-summary/`：`source-manifest.json`、`check-build.log`、`race.log`、`linux.log`、`python.log` 和 `pty/20261110-005400-b6221a/summary.json`。关闭全部的成功通知按现有策略短暂遮挡统计，PTY 等待通知自然消失后再核对保留值；没有放宽统计来源或范围断言。


## Direct 模式居中提示与浏览恢复（2026-11-10）

以内核实际模式决定代理正文：Direct 隐藏策略组、节点、详情及排序、测速、收起和组内返回操作，只显示「所有流量均直接连接。」（英文为「All traffic connects directly.」）。提示使用 Lip Gloss 在正文可用区域水平、垂直居中，窄屏模式按钮与实际模式诊断保留在上方，页脚不再为隐藏节点预留范围行；顶部模式与代理集合入口仍可用。进入 Direct 取消组及单节点测速并拒绝晚到结果，同配置、同内核实例切回原模式时恢复展开、排序、引用历史、焦点与滚动；配置、进程或版本变化时丢弃旧浏览状态。

108 组几何回归覆盖中英文、40/80/160 列、16/24/45 行、页脚显示/隐藏及正常/模式不一致/读取失败状态，检查单句仅出现一次、上下左右留白最多差一格、诊断保留、正文不溢出及实际屏幕坐标。模式操作回归通过真实共享用例改变 Generation，验证 Rule/Global、宽窄布局、目录/成员/引用浏览往返；异步回归验证外部模式切换取消请求及拒绝晚到结果。补充两个先失败再通过的回归：排序菜单被外部 Direct 切换打断后恢复原节点焦点，导航仍持有焦点时恢复原正文滚动。

从 `ad663ea` 导出独立源码并只叠加本任务，排除另会话六个进行中的全局布局改动。最终居中版本 `make check build`、Direct 定向 race 及 `./scripts/verify-linux.sh lazyclash-e2e` 全部通过；Linux 脚本在既有 Debian/arm64 专用 VM 实际运行应用与本地 Ultraviolet 的全部可运行包测试并清理本轮临时目录。八项 Python 解析测试通过。共享树此前定向检查中的 80 列滚动夹具受另会话布局变化影响，无法保留原定滚动量；没有改动该夹具或混入其代码，独立源码完整检查通过。

最终居中版本重新构建测试二进制，完成中文 True Color 的真实 controlling PTY 代理主流程及独立 Direct 代理集合场景。主流程保留选择、排序、测速取消、引用及尺寸回归，Direct 覆盖 160×45、40×16，切回后恢复展开、延迟排序、节点顺序及 HK 01 选择；读取集合、关闭面板后居中状态保持。宽屏水平/垂直中心误差各半格，40×16 均为零。主流程计数为选择 3、模式切换 3、测速 10、取消 4、最大并发 4；Direct 集合场景读取 1、模式切换 2，无更新或服务操作。已目视核对宽窄屏 PNG；图像由实际 PTY 字符格与颜色重绘，后端为内存 fixture，本轮未操作真实 Mihomo、系统服务、远端订阅或 TUN。

源码路径与 SHA-256 清单位于 `.test-artifacts/proxy-direct-empty/{source-path.txt,source-manifest.json}`。最终日志为 `centered-{check-build,linux,race}.log`，Python 为 `isolated-python-final.log`；终端日志与指标为 `pty/{proxies-centered-final.log,providers-centered-final.log,verification-centered-summary.json}`。此前英文真彩、中文无色及完整集合回归的记录保留在同目录，最终居中版的实际 PTY 范围如上。

## 代理页紧凑布局与模式控件对齐（2026-11-09）

规则、全局、直连三个模式按钮与代理集合整组靠右，两组之间固定四格；放不下时整体换到页头下一行，小于 50 列时继续保留正文内的模式控件。空工具栏、遗留搜索栏间距和正文前置空行不再占位；有展开组时，“全部收起”只使用实际按钮行。删除 Direct 普通说明及中英文文案，保留实际模式未知、不一致和读取失败诊断。代理页通用 content 焦点不再单独绘制黄色箭头，具体策略组与节点的键盘焦点标记继续保留。

仅叠加本次文件的隔离源码通过 `make check build`（TUI 40.361 秒），包括全包应用和仓库内 Ultraviolet 测试、vet 与构建；`./scripts/verify-linux.sh lazyclash-e2e` 在既有 Debian/arm64 专用 VM 实际执行全部可运行包测试，通过并清理本轮临时目录。八项 Python 回归通过；首次受限运行无法监听本机 loopback，放行本地测试后通过。新增模型断言覆盖右对齐、精确四格间隔、宽窄正文起点、真实工具栏占行、Direct 说明删除、必要模式诊断及孤立焦点箭头消除。代理集合 PTY 夹具补齐共享 StreamRuntime 接线，避免继承默认 stopped 样本清空测试列表；补齐后定向 TUI/i18n 回归及实际 PTY 通过，产品源码未因此变化。

实际 controlling PTY 完成英文/中文 True Color、中文 NO_COLOR 三组代理主流程和三组代理集合回归。主流程涵盖 240×40 至 40×16 的九种尺寸，核对三模式首组位置一致、模式按钮与集合控件靠右分隔、窄屏 fallback、选择/引用、排序、取消、迟到结果及四列上限；另外通过多组和单节点测速夹具。集合回归覆盖宽窄页头、独立搜索/滚动、HTTP/File 更新及失败重试、只读来源、三并发与关闭取消。每组集合最大并发三、取消一次，服务和模式修改均为零。已目视核对中文 Direct 模式宽屏；PNG 为内存后端实际 PTY 字符格和颜色重绘，不是 Termius 原生截图。本轮未操作真实节点、系统服务或 TUN。

证据位于 `.test-artifacts/proxy-header-tight/`：`source-path.txt`、`source-manifest.json`、`check-build.log`、`linux.log`、`python.log`、`final-targeted.log`；最终 PTY 为 `pty/proxies-final/20261110-000555-1471d9/` 和 `pty/providers-final/20261110-000555-d636c9/`。最初夹具接线及脚本滚动视口假设的失败记录保留，最终未放宽节点或测速行为断言。共享工作区既有的全局页框/侧栏改动保留原状，未纳入本次隔离源码及提交。

## Connections 关闭全部（2026-11-09）

连接页头以危险操作样式的“关闭全部”替换刷新按钮，移除 `conn.retry` 动作和 `g` / `Ctrl+R` 在连接页的刷新行为，并为新按钮提供独立底栏帮助。数据仍由共享实时会话更新。批量操作复用默认取消的确认流程，提示范围包含筛选和暂停画面之外的全部活动连接；取消保留原详情与滚动，确认执行时恢复实时画面并保留搜索。空列表、数据不可用、忙碌或确认期间禁止启动，确认前再次核对 live 状态。

新增应用用例沿用管理锁和服务归属/ready 检查，通过独立的 `Client.CloseAllConnections` 一次发送 `DELETE /connections`，不先列举连接；原有单条关闭继续使用 ID 校验和独立路径。测试覆盖默认取消、重复确认去重、失败重试、暂停/筛选范围、空或失效 live 状态、背景鼠标阻断、原详情恢复、刷新入口退役，以及 HTTP 认证、取消、锁释放、归属拒绝、重定向拒绝及错误脱敏。

最终 `make check build` 通过，包含应用及仓库内 Ultraviolet 的测试、vet 和产品构建；app/mihomo/TUI 相关 race、八项 Python 终端解析回归通过。`./scripts/verify-linux.sh lazyclash-e2e` 在已有 Debian/arm64 专用 VM 实际执行全部可运行应用和 Ultraviolet 测试，通过。首次全包测试遇到错误通知暂时遮挡页头，已让失败重试用例先通过通知关闭按钮恢复页头后重试，未放宽批量操作断言。

真实 controlling PTY 完成中英文 × True Color、ANSI256、NO_COLOR 六组，保留 200×45 至 40×16 六种尺寸的列表截图及原搜索、暂停、排序、详情与滚动回归。每组单条关闭一次后，在仅筛选到一条时先点击“关闭全部”并按 Enter 默认取消，再次进入并按 y 确认，后台剩余 47 条全部关闭；最终 `closes=1`、`close_all=1`、`connections=0`，服务、模式及节点修改均为零。补充中文 True Color 检查最终页头聚焦后的独立帮助文本。PNG 根据真实 PTY 字符格与颜色重绘，使用隔离内存后端；本轮未操作真实 Mihomo、系统服务或 TUN。

记录位于 `.test-artifacts/connections-close-all/`，包括 `check-build.log`、`race.log`、`final-tui-race.log`、`linux.log` 和 `pty/20261109-155114-3ed0cd/`；最终帮助文本检查位于同目录 `final-pty/`。


## Termius 中文页面横向黑条（2026-11-09）

用户录屏显示流量刷新时，静态中文控件所在行短暂出现横向黑条；用户随后在 Termius 中确认英文正常、中文异常。当前 Ultraviolet 的 `paintLine` 对含宽字符的 touched 行直接擦行重写，没有先比较行是否变化；Bubble Tea 每个变更帧都会清空并重画内部 cell buffer，因此未变化的中文行也会反复输出。项目固定版本及当前可用的新版本均保留这一行为。

`third_party/ultraviolet/` 保存原固定版本 `v0.0.0-20261008173134-6b8d4baf91b4` 的完整 Go 源码、原许可证及上游测试，`go.mod` 使用仓库内相对路径。与原版相比只修改 `terminal_renderer.go`：行没有变化且不属于强制重绘或损坏行时，跳过宽字符行重绘；保留中文行实际变化时的擦行、防自动换行及光标重定位。来源及补丁移除条件见目录内 `LAZYCLASH.md`。`make test/check/race` 和 Linux 验证脚本包含该依赖的全部测试。

回归先在原版上失败，再在补丁上通过。覆盖 ASCII、中文、emoji、组合 emoji × 两种宽度模式 × True Color / ANSI256 / NO_COLOR，确认只变更下一行数字时静态宽字符行不输出，完全相同帧没有输出；中文文本、样式、链接、长度及切换为 ASCII 时仍整行重绘并保留自动换行保护。原有滚动、缩放、防宽字符错位等依赖测试全部通过。两行最小复现中，中文场景从 77 字节、一次擦行降至 23 字节、零擦行，与英文场景一致。

真实 controlling PTY 使用隔离内存 Overview 后端，以未启用同步输出的模式分别运行原版和补丁，每组稳定阶段采集约 3.2 秒：

| 模式 | 原版字节数 / 擦行次数 | 补丁字节数 / 擦行次数 | 静态“代理路径”重写次数（原版 → 补丁） |
| --- | ---: | ---: | ---: |
| True Color | 32091 / 75 | 452 / 0 | 3 → 0 |
| ANSI256 | 34232 / 100 | 352 / 0 | 4 → 0 |
| NO_COLOR | 14060 / 100 | 168 / 0 | 4 → 0 |

每组实际接收至少五次运行采样，服务、模式、节点及 TUN 修改计数均为零。另完成中文和英文 × 三种颜色模式的概览 PTY 回归，覆盖 160×45、120×32、80×24、60×20、40×16 及恢复，以及卡片焦点、按钮、Tab、鼠标跳页和滚动。已目视核对中文 160×45 的 PTY 字符格重绘 PNG；该图不是 Termius 原生截图，也未把协议验证当作 Termius 客户端的最终视觉复测。

`make check build`、渲染回归定向 race、八项 Python 解析测试及 `./scripts/verify-linux.sh lazyclash-e2e` 全部通过。Linux 验证在既有 Debian/arm64 专用 VM 实际执行应用和本地 Ultraviolet 各包测试，并完成临时目录清理；本轮未重跑 Mihomo/systemd/TUN 生命周期。日志、补丁前后探针、原版测试二进制和 PTY 原始输出位于 `.test-artifacts/terminal-flicker/`，主要入口为 `check-build.log`、`linux.log`、`race.log`、`regression-{before,after}.log`、`protocol-summary.json` 和 `overview-pty.log`。

## 顶栏恢复紧凑高度（2026-11-09）

根据标题字号与留白比例的反馈，撤回大窗口顶栏增加的两行，终端至少 24 行时统一使用 3 行顶栏，上下各留 1 行；更矮窗口继续使用原紧凑布局。保留近白粗体标题、蓝色 `▎` 标记和通知避让范围。大窗口正文恢复两行可用空间，31 行窗口重新显示侧栏速率。

`make check build` 和 `./scripts/verify-linux.sh lazyclash-e2e` 通过，后者在既有 Linux/arm64 专用 VM 中实际执行全部可运行包测试。中文 True Color、ANSI256、NO_COLOR 各九次真实 controlling PTY 检查通过，覆盖 216×55、160×45、120×32、120×30、120×29、80×24、60×20、40×16 及恢复，确认标题样式保留且高窗口不再扩展顶栏。记录和 160×45 顶部字符格重绘预览位于 `.test-artifacts/page-header-compact/`，使用隔离内存后端。

## 页标题层级与顶栏留白（2026-11-09）

页标题原本已加粗，本轮增加近白色标题和蓝色 `▎` 标记，并补齐 ANSI256/ANSI16 回退；通知避让范围包含新标记。终端至少 30 行时顶栏从 3 行增至 5 行，Logo 与标题在中间行对齐；24–29 行及更矮窗口保留原紧凑布局。31 行窗口优先保留完整菜单并隐藏侧栏速率，空间充足时显示速率。现有布局断言与通知遮挡夹具同步适配新高度，继续实际覆盖卡片边框与通知重叠的情形。

`make check build` 和 `./scripts/verify-linux.sh lazyclash-e2e` 全部通过，后者在既有 Linux/arm64 专用 VM 中实际运行全部可运行包测试。最终测试二进制完成中文 True Color、ANSI256、NO_COLOR 三种模式各九次真实 controlling PTY 检查，尺寸为 216×55、160×45、120×32、120×30、120×29、80×24、60×20、40×16，最后恢复 160×45；检查标题字重/颜色、竖线、分隔线和高度断点。既有概览 PTY 回归另覆盖卡片、按钮、Tab、滚动、鼠标跳页及缩放恢复。使用隔离内存后端，服务、模式、节点和 TUN 修改计数均为零。

日志、最终尺寸/样式汇总和 160×45 顶部预览位于 `.test-artifacts/page-header/`；PNG 由实际 PTY 字符格按 Menlo/PingFang SC 字体重绘，使用粗体属性选择对应字重，不是原生终端截图。

## 共享工作区整体验收（2026-11-09）

本次在最终合并工作树上复验代理/规则集合、共享 WebSocket 实时会话、概览接入信息及自适应流量图，确认各独立会话的最终改动共同工作。`make check build` 全部通过（应用 40.965 秒、TUI 42.911 秒），包括全包测试、`go vet ./...` 和产品构建。针对实时流、WebSocket、运行时生命周期、流量图、概览及集合管理的 app/mihomo/TUI race 分别通过（19.359 / 9.795 / 35.507 秒）。`./scripts/verify-linux.sh lazyclash-e2e` 使用仓库原脚本，在既有 Debian/arm64 专用 VM 实际执行全部九个可运行包测试，通过并清理本轮临时目录。

八项 Python 终端解析测试通过；概览、代理集合、规则管理、流量卡和图表预览脚本语法检查通过。`test.sh` 手动流量生成器仅执行 `bash -n`，本轮未用它请求外部测速站点。各功能真实 PTY、隔离内核及图像证据见下方对应段落；本轮没有重跑服务安装或 TUN 生命周期 E2E。WebSocket 后端还从独立暂存树完成一次全包 `make check build`，确认该提交可单独构建与验证。最终合并日志位于 `.test-artifacts/workspace-commit-20261109/{check-build,race,linux,ws-isolated-check}.log`。

## 代理与规则集合共用管理面板（2026-11-09）

代理页头左侧显示规则、全局、直连模式，右侧进入代理集合；宽度不足时页头换行，低于 50 列时模式保留在正文。主代理页已移除搜索、组总数和手动刷新，包括对应快捷键；集合面板继续提供独立搜索、读取与更新。代理和规则集合复用 Bubbles textinput、viewport 及三并发更新调度，关闭或切页取消未完成任务。HTTP/File 代理来源允许更新，Inline/Compatible/未知来源只读；面板只显示名称、类型、数量及更新时间。代理更新完成后，即使面板已关闭或取消，仍观察并同步主节点列表。

最终功能源码从暂存区导出至独立目录验证，排除共享工作区其他实时会话及图表改动。`make check build`、app/mihomo/TUI 的 Provider 与页头定向 race、八项 Python 解析器测试全部通过。`./scripts/verify-linux.sh lazyclash-e2e` 在既有 Debian/arm64 专用 VM 实际执行全部九个可运行包测试，通过并清理本轮临时目录；未删除此前其他任务遗留的目录。真实 Mihomo Meta v1.19.33 darwin/arm64 使用临时 home、随机 loopback 端口与本地 HTTP fixture 验证代理集合 GET/PUT、成员替换、更新时间及隐私边界，TUN 保持关闭。

中文 True Color 的实际 controlling PTY 完成代理集合、规则集合及原代理页面回归。集合覆盖 160×45、120×32、80×24、60×20、40×16，验证搜索输入归属、固定控件与滚动、HTTP/File 更新、File 失败重试、只读来源、三并发、关闭取消及返回后节点同步。代理集合夹具记录八次尝试、六次成功、一次失败、一次取消，最大并发三；服务及模式修改均为零。规则集合保留搜索与位置恢复，原代理页覆盖主流程、多组及单节点重测。PNG 按实际 PTY 字符格和颜色重绘；PTY 使用内存后端，不表示真实远端节点测试，也未操作系统服务。

独立源码及 SHA-256 清单为 `.test-artifacts/proxy-providers-final/{source-path.txt,source-manifest.json}`；验证日志为 `isolated-{check-build,linux,race,real-core,python}.log`。最终 PTY 日志为 `pty/{provider-isolated-final2,rules-isolated,proxies-isolated}.log`，代理集合图像为 `pty/provider-isolated/20261109-095421-9237ab/zh-Hans/truecolor/`。先前脚本输入状态与视口等待失败的原始证据保留，最终修正未放宽更新、取消或服务边界断言。

## 流量图坐标、零值与量程优化（2026-11-08）

本节的预览与测试记录使用当时的米色重合样式。2026-11-25 起，共享字符格的颜色按两方向各自占用的子点数决定，点数相同取上传橙色。详见[主题说明](theme-mariana.md#lazyclash-语义映射)。

本轮保留单轨道双曲线、2×4 Braille、Bresenham、六行/四行高度及原卡片布局。代码检查确认旧曲线已按完整子点高度线性映射，并非离散点绘图；问题在于标签和 `┄` 网格另外按整字符行选位，与曲线的子点坐标不一致。零流量白线由两方向的有效零线段叠加后使用正文色产生；字体的点距与字符行留白属于终端限制。旧量程每次从窗口最大值重算，没有延迟收缩状态。

统一坐标为 `y = round((1-rate/maximum) × (4h-1))`。曲线与 Braille 网格线在同一子点行，标签取包含该子点的字符行 `y/4`。以六行、上限 2 MiB/s 为例（均为零起始坐标）：

| 刻度 | 旧标签/网格字符行 | 旧曲线子点行 | 新统一子点行 | 新标签字符行 |
| --- | ---: | ---: | ---: | ---: |
| 2 MiB/s | 0 | 0 | 0 | 0 |
| 1 MiB/s | 2 | 11 | 12 | 3 |
| 0 | 5 | 23 | 23 | 5 |

新相邻半量程距离为 12 与 11 个子点，差一个子点；整字符标签仍可能呈现 3/2 行的间距。文字不能在字符格内任意定位，字体子点间距也不保证与行间空隙相同，因此验收以统一数值坐标及真实终端呈现共同评估，不把标签字面居中当成数值映射公式。

正式修复还包括：每方向隐藏零到零水平数据线，保留非零与零之间的过渡和全部历史零样本；低对比度零网格仍可见。上传橙 `#F9AE58`、图表专用下载蓝 `#7BAED0` 和其 sRGB 50:50 平均 `#BAAE94` 统一用于曲线、图例与方向数字，同字符不同子点也混色；其他 `accent` 用途不变。量程为共同窗口峰值加 15% 后取友好刻度，至少 1 KiB/s；立即扩容，仅在较低目标不超过当前 60% 且连续有效 10 秒后收缩，缺测重置计时。横轴在足够宽时增加四分位时间标签，保留原高度和窄屏降级。

自动化回归覆盖端点/中点/等间隔子点误差、不同高度与极端量程、网格标签一致性、全零/单方向零/过渡/缺测、同点及同字符异点配色、真实历史不变、动态扩容/峰值过期/延迟收缩/单位边界、缩放不推进计时，以及中英文极窄画布。Original、Thick、Smooth 的确定性实验分别使用原 Bresenham、同子点列向下扩一子点、分段保形 PCHIP；PCHIP 测试检查通过原点、局部上下界、非负、尖峰和缺口，三个方案只影响测试渲染，不改变产品默认。

`make check build` 已通过，完整日志为 `.test-artifacts/traffic-chart-optimization/check-build.log`。54 组 ANSI/controlling PTY 对比已完成：六类固定数据（稳定、缓变、尖峰、高频、交叉、零与缺测）× 128×6 / 80×4 / 40×4 × True Color / ANSI256 / NO_COLOR，每组内并列三个方案。`manifest.json` 保留每场景相同数据的 SHA-256、共享量程和绘图区参数；`summary.json` 确认正式默认是 Original、替代方案仅在测试二进制、输出经过真实 controlling PTY。每组 `.ansi`、`.txt`、`.pty.raw`、`.screen.txt` 和 PNG 位于 `.test-artifacts/traffic-chart-optimization/experiments/`。PNG 使用既有 ANSI 解析器捕获字符格后按字体排版，非 SVG 示意，也不是原生终端截图。正式卡片的动态 PTY 与最终检查结果见下段。


宿主 `make check build` 通过（TUI 101.738 秒）；最终固定源码快照再次通过 `make check build`（TUI 41.472 秒），均含全包 Go 测试、`go vet ./...` 和产品构建。全部图表相关定向 race 通过（3.960 秒），八项 Python 回归及两个流量预览脚本语法检查通过。补充集成回归确认只有真实流量帧推进量程；流量缺测、服务不可用与会话结束均中断低峰计时，重绘/缩放不推进；新内核首帧缺测后恢复也重新初始化量程，不继承旧峰值。日志为 `.test-artifacts/traffic-chart-optimization/{check-build-final,snapshot-check-build,race-final,python}.log`。

正式卡片完成中英文 × True Color / ANSI256 / NO_COLOR × 正常 / 全零 / 缺测 / 重启共 24 组真实 controlling PTY，均覆盖 160×45、120×32、80×24、60×20、40×16 及恢复。全零只留下低对比参考线，没有亮色数据点；缺测保留三个无效样本，重启清除旧峰值，全部服务/模式/节点/TUN 修改计数为零。已目视核对中文正常和全零卡片。证据与汇总为 `.test-artifacts/traffic-chart-optimization/live-pty/summary.json`，PNG 从隔离内存后端的实际 PTY 字符格重绘，不冒充真实 Mihomo 流量。固定源码快照在专用 Linux/arm64 VM 的全部可运行包测试也已通过，记录为 `linux-snapshot.log`；脚本完成临时目录清理。图表单独的 Linux 回归为 `linux-traffic-final.log`。


共享工作区的其他会话同时调整代理搜索与规则集合，因此最终复验使用 `.test-artifacts/traffic-chart-optimization/source-final/` 的固定源码快照，文件 SHA-256 与路径记录在 `source-snapshot.json`；未覆盖原工作区或暂存区。图表独立文件和共享文件中的流量字段注入保持一致。首次 Linux 全套触发既有脚本的五分钟总时限；一次后续测试二进制还捕获了代理搜索调整中旧用例与新夹具不一致的状态。两份原始失败日志保留为 `linux-final.log`、`linux-tui-final.log`，不算通过记录。最终固定快照的隔离验证脚本只将每包总超时从五分钟放宽至十五分钟，产品源码、测试断言与仓库脚本不变，全包完成并通过。本轮未修改采样接口、安装服务或执行真实主机网络配置。

复验入口：

```sh
./scripts/project-go test ./internal/tui -run 'TestTraffic|TestRuntime|TestOverviewTraffic' -count=1
make check build
python3 scripts/traffic-chart-preview.py \
  --output .test-artifacts/traffic-chart-optimization/experiments --png
./scripts/verify-linux.sh lazyclash-e2e
```

`.ansi` 文件可用 `cat` 直接在用户终端比较字体与行高。当前推荐保留 Original：它直接连接原始采样，尖峰与突变表达明确，零线与重合面积最克制；Thick 更醒目但增加共享色块，Smooth 的保形约束可避免虚假极值，但六行紧凑图上的收益依赖数据形状，暂不作为默认替换。


## Logo 月光渐变（2026-11-08）

Logo 常态采用月光蓝 `#8fc9ef` → 薰衣草紫 `#c4a7e7`，复用 Lip Gloss 的 CIELAB 一维混色，按固定显示字符格分配颜色；原 emoji 占两格，进场和点击切换字符时两侧字标及其颜色保持原位。进场沿用 `z → Z → 💤`，渐变两端同时提亮至 `#c5efff` / `#ead7ff` 再恢复；点击惊醒短暂使用暖金，后续回到渐变。模态背景仍统一弱化，无色模式移除样式，未增加常驻动画。

共享工作区存在其他会话的概览与实时会话改动，本轮从 `817395e` 导出隔离源码，只叠加 logo 渲染与回归后验证；没有覆盖或提交这些未完成改动。隔离源码通过 `make check build`，并通过 `./scripts/verify-linux.sh lazyclash-e2e` 在已有 Linux/arm64 专用 VM 实际运行全部可运行包测试。工作区的 Logo 定向回归与 Python 脚本语法检查通过。

真实 controlling PTY 完成 True Color、ANSI256、NO_COLOR × 160×45、120×24、100×20 共九组，各模式另验证 80×24 启动后扩大。真彩八个 ASCII 字符格保留八种渐变色，256 色保留四级，无色没有 SGR 样式；进场逐格提亮恢复、字标固定、无进场梦泡、切页/缩放/关闭帮助不重播以及点击完整剧情均通过。预览 PNG 从实际 PTY 字符格与颜色重绘；emoji 本体由终端的彩色字体绘制。

记录位于 `.test-artifacts/logo-gradient/`：`validation/` 保存隔离源码的主机与 Linux 测试日志，`pty/run-20261108-213851-dbfecd/` 保存逐尺寸颜色、当前屏幕、原始 ANSI 及局部 PNG，`pty/verification-summary.json` 汇总九组结果。PTY 使用隔离的未安装实例，未安装内核或修改服务；本轮未重跑真实 Mihomo/systemd/TUN 生命周期 E2E。

```sh
make build
python3 scripts/logo-intro-pty.py --binary bin/lazyclash \
  --output .test-artifacts/logo-gradient/pty \
  --profile truecolor --profile ansi256 --profile no-color --png
```

## 共享 WebSocket 实时会话（2026-11-08）

`/logs`、`/traffic`、`/memory`、`/connections` 改为四条独立、应用内共享的 WebSocket。集中异步检查归属、PID 和安装身份；来源独立退避重连，版本按实例缓存，页面切换、临时弹窗和普通操作继续复用会话。流量逐帧写入有界真实时间历史，累计量来自同帧内核计数；连接数和连接页使用同一快照，连接速率使用本来源时间。内存每次连接跳过一次人工首帧零；指标流八秒无帧后报告不可用，安静日志不超时。握手成功与实际数据分别通知，安静的重连也能恢复状态。身份变化、手动和连续重试均先关闭并等待旧读取者退出，旧排队消息被丢弃；整体会话意外结束时清除失效指标、保留历史断点并延迟重试。完整快照与流式服务状态按观察时间合并。

CLI 的有限运行观察保留 HTTP；日志观察同样使用 WS。版本可达但 WS 握手失败时返回不可用，成功握手后安静等待仍允许输出空数组。只有版本认证成功、安装身份和 PID 复查一致后才记录首次运行；服务处于 active 状态本身不触发该记录。归属检查在独立任务中等待前台操作的文件锁；八秒检查超时从取得锁后开始，长操作等待不重建健康会话。九点二秒持锁回归同时保持三个指标流和安静日志，检查持续及时交付及恰好四次握手。

宿主 `make check build` 通过（应用 32.663 秒、TUI 85.547 秒），包括全包 Go 测试、vet 与产品构建；三个改动包的实时相关 race 通过（应用 12.522 秒、Mihomo 9.849 秒、TUI 31.053 秒）。`./scripts/verify-linux.sh lazyclash-e2e` 在专用 Linux/arm64 VM 内实际执行全部可运行包测试通过并完成临时目录清理。最后的长锁等待修复另有普通与 race 回归通过（9.665 / 10.821 秒），并另跑最终应用包、vet/构建及 Linux 实时会话回归。Python 八项回归通过。覆盖来源独立交付、每来源单一连接、版本缓存、归属/PID 切换、暂停显示、错误隔离、取消、旧代拒绝、手动连续重试、迟到完整快照、首帧与安静连接。

真实 Mihomo v1.19.32 darwin/arm64 使用隔离目录、随机 loopback 端口和纯本地 HTTP 代理传输，持续接收六十个真实流量帧。间隔最小/中位/最大为 997.282 / 999.977 / 1002.813 毫秒；四个接口各恰好一次 WS 握手。收到五十九个有效内存帧和六十个连接快照，日志零事件但连接保持，实际速率与累计量非零，取消后四个读取者及时退出。没有预填历史或倍速回放。真实记录经产品绘图函数渲染为 `real-core-chart.png`，标题明确标注为采样记录；这是实际数据的回看，不把隔离 PTY fixture 当作真实内核采样证明。

真实 controlling PTY 完成中文 True Color 的正常、缺测、重启三场景及 NO_COLOR 正常场景，覆盖 160×45、120×32、80×24、60×20、40×16 及恢复；缺测恰好三个点，PID 变化清除旧刻度，累计值来自同帧流量计数。最终累计量修正后再完成中文真彩全尺寸复验，服务、模式、节点和 TUN 修改计数均为零。已目视复核真实曲线、宽屏卡片与无色小窗口。PTY 使用隔离内存后端，不执行实际服务或主机网络配置操作；本轮没有重跑安装/systemd/TUN 生命周期 E2E。

证据位于 `.test-artifacts/shared-ws/`：`check-build-final.log`、`race-final.log`、`linux-final.log`、`app-lock-final.log`、`linux-lock-final.log`、`real-core.log`、`real-core.json`、`real-core-chart.{png,ansi,txt}`；最终 PTY 为 `pty-final/20261108-185507-61524e/`，缺测与重启为 `pty/20261108-185243-02f4b8/`，无色为 `pty/20261108-185254-dbbaea/`。早期未完成迁移的 HTTP 日志 fixture、有限读取测试及取栈记录保留，最终验证已修正。复验真实内核入口：

```sh
LAZYCLASH_TEST_MIHOMO=/absolute/path/to/mihomo \
LAZYCLASH_WS_INTEGRATION_SAMPLES=60 \
LAZYCLASH_WS_INTEGRATION_REPORT=.test-artifacts/shared-ws/real-core.json \
go test ./internal/mihomo -run '^TestMihomoWebSocketIntegration$' -count=1 -v
```

## 统一圆角输入框（2026-11-08）

清除图标最终确定为普通字重的单格小写 `x`，保留清除在前、原间距及点击区域，悬停只提亮文字，不加粗或添加下划线。按用户要求，这次小写字形调整未运行测试或重新构建；下方大写 `X` 的记录与 `.test-artifacts/input-clear-x/` 的二进制和 PNG 仅对应此前方案。

清除图标改为普通字重的单格大写 `X`，与匹配选项的大写字高协调。定向输入/搜索/窄屏回归与构建通过；中文 TrueColor / NO_COLOR 两组真实 PTY 覆盖 160×45、80×24、60×20、40×16，验证清除、匹配选项保留、点击区域及悬停不加粗/不加下划线。记录及字符格重绘 PNG 位于 `.test-artifacts/input-clear-x/`，使用隔离内存后端。

清除图标统一使用单格粗叉号 `✖`，改善原乘号字形过小的问题。定向输入/搜索/窄屏回归、`go vet ./internal/tui` 与 `make build` 通过；规则搜索和配置来源输入的中英文 × TrueColor / NO_COLOR 共八组真实 PTY、三十二次尺寸检查通过，保留清除在前、悬停无下划线及原点击区域。证据位于 `.test-artifacts/input-clear-glyph/`；PTY 为隔离内存后端。

匹配选项间距收紧为一格，`Aa ab .*` 三项共九列；ANSI16 / NO_COLOR 的 `*`（选中）、`›`（焦点）与 `+`（选中且聚焦）共用固定的一格状态槽。定向输入/搜索/窄屏回归、`go vet ./internal/tui` 与 `make build` 通过；真实 controlling PTY 完成中英文 × TrueColor / NO_COLOR 四组、160×45 / 80×24 / 60×20 / 40×16 共十六次尺寸检查，并验证清除、悬停和匹配切换。记录与实际字符格重绘 PNG 位于 `.test-artifacts/search-option-spacing/`；使用隔离内存后端，未执行真实服务操作。

全部输入框改为共享 `input_field.go`，继续复用 Charm Bubbles textinput 的编辑、验证、粘贴、隐藏与补全能力。普通输入和五处搜索最大 60 列，配置来源导入最多 72 列；三行圆角细描边、与所在页面/卡片/弹窗相同内底、统一外部间距，短窗口压缩留白。匹配控件在框内右侧紧凑排列，顺序为文字、`×`、分隔线、`Aa ab .*`；清除是图标组第一项，没有尾部选项时距右边框只留一格，空间不足时选项在下一行居右，清除仍留在框内右侧。选中只用高亮文字及粗体，匹配按键与 `×` 悬停只提亮文字，`ab` 固定下划线；NO_COLOR 保留独立选中和焦点标记。清空只修改当前文本并返回编辑，沿用各表单的校验、补全及计划失效逻辑，不提交或更改匹配选项。配置创建、端口和安装窗口的正文滚动及固定操作区同步适配三行输入，删除确认仍支持 24×7。

所有输入使用真实闪烁竖线光标，编辑区宽度由共享组件随命中区域返回，完整帧才允许硬件光标；中英文水平滚动、居中弹窗、尺寸变化及裁切复用同一坐标。修复 Bubbles 未着色的光标字符继承边框强调色的问题。原本只展开一层命令批次的配置测试辅助函数补充递归展开，防止把未执行操作误判为稳定 ID 回归；端口及配置导航断言覆盖新增清空停靠点。

为保留共享工作区其他会话的概览与流量改动，从 `5eea958` 导出隔离源码，只叠加本次输入框相关文件或代码块后验证。最终隔离源码 `make check build`、输入/搜索/配置创建及端口定向 race、已有专用 `lazyclash-e2e` Linux/arm64 VM 实际全包测试通过；匹配与清除图标的悬停样式和紧凑尾部布局另补宿主与 Linux 搜索控件定向验证及构建。Python 八项回归通过。原始失败日志保留：沙箱拒绝临时本地监听，以及首次完整检查中旧导航断言和极小删除窗口布局的问题均在最终验证前修复。

真实 controlling PTY 覆盖 20 类输入，中英文 × TrueColor / NO_COLOR 共 80 个用例、320 次尺寸检查，尺寸为 160×45、80×24、60×20、40×16。包含中文、长查询、中间编辑、水平滚动、缩放恢复、真实光标协议、密码遮蔽、框内背景、清空和焦点、匹配选项保留；所有后端修改计数为零。光标字符颜色修复后另完成 12 个代表性用例、48 次尺寸检查，最终清除在前的布局另完成全部二十类输入的英文真彩，以及中英文规则/配置来源的真彩与无色代表性复验，共 26 个用例、104 次尺寸检查，所有活动输入完整可见且后端修改次数为零。已目视检查宽屏规则、小窗口配置创建和光标字符颜色。PNG 根据真实终端字符格与样式重绘；PTY 使用隔离内存后端，没有访问真实 Mihomo 或执行安装、systemd、TUN 生命周期操作。

证据位于 `.test-artifacts/input-unification/`：`final-clear-first-check-build.log`、`final-clear-first-race.log`、`final-isolated-linux.log`、`clear-first-tests.log`、`final-clear-first-linux.log`、`python-tests.log`，PTY 为 `final-pty/`、`final-forms-pty/`、`final-glyph-pty/`、`final-hover-pty/`、`final-hover-clean-pty/`、`final-clear-hover-pty/`、`final-clear-first-pty/`。隔离源码及文件归属清单位于 `isolated-source/` 与 `task-files.json`。复验入口：

```sh
python3 scripts/input-fields-pty.py --keep-artifacts \
  --output .test-artifacts/input-unification/pty --png
```

## 通栏细点阵流量双曲线（2026-11-08）

实时流量改为独占一整行的 Braille 细点阵双曲线，上方上传橙色、下载蓝色、共享自适应速率轴与最近 60 秒时间轴，下方整合上传/下载速率、连接数、累计上传/下载和内存。前两排调整为内核与服务 / 当前配置、代理路径 / 本机接入，底部环境为紧凑通栏；原等宽对齐、自然高度、常态无边框与黄色焦点轮廓继续保留。窄/短屏缩减图高与刻度，指标降为两列或单列。本地 Bubbles v2.2.1 没有曲线组件，本轮使用现有 Lip Gloss/ANSI 封装纯绘制函数，没有增加依赖。

历史仅复用现有有界 `Runtime` 结果，在 TUI 内存保留实际 `ObservedAt` 最近 60 秒、最多 128 点；相邻观测的启动时间至少间隔一秒，慢请求完成后立即进入下一轮，不再额外等待一秒。实际频率仍受 `Runtime` 请求耗时限制，不增加独立采样循环，不预填、补零、加速回放或落盘。缺失/失败/非法速率和超过三秒的间隔断线，真实零速率正常绘制。暂停时保留未过期历史；确认停止/卸载、不同 PID 或安装归属变化时清除，未知 PID 时可用累计计数下降识别重启。旧代结果先被原守卫拒绝，同代旧时间/重复/未来数据也不会覆盖历史或运行状态，仍正常调度下一次采样。两项连接暂停夹具的固定未来时间改为当前时间前十秒，原速率与暂停断言不变。

最终 `make check build` 通过（TUI 74.342 秒），包括全包测试、vet 和主机构建；`go test -race ./internal/tui -run 'Test(Traffic|Runtime|ConnectionsPause)' -count=1` 通过（16.695 秒）。`./scripts/verify-linux.sh lazyclash-e2e` 在已有专用 Linux/arm64 VM 实际运行全部可运行包测试通过，脚本完成临时目录清理；另构建 `bin/linux-arm64/lazyclash`。八项 Python 回归及两个变更 PTY 脚本语法检查通过。模型回归覆盖真实时间位置、空白历史/零值/缺测、三秒断线阈值、共享缩放与二进制单位、MaxInt64、宽度 1～160 和高度 1～9 的中英文画布、128 点/60 秒边界、PID/计数/状态变化、旧代与时间异常、暂停及既有连接状态。

真实 controlling PTY 完成中英文 × True Color、ANSI256、NO_COLOR 六组，覆盖 160×45、120×32、80×24、60×20、40×16 及恢复；检查真实等待后形成的点阵、双曲线颜色、通栏宽度、刻度/单位、无边框/焦点与缩放。缺测夹具返回三次无流量观测并恢复，重启夹具从 PID 4242 变为 4243、下降速率/计数，确认旧 MiB 刻度和旧曲线消失。另让测试 TUI 按真实墙钟等待 60 秒，共收到 66 次运行观测，绘出完整窗口；没有预填历史或倍速回放。原概览脚本同步布局后完成中文真彩回归。所有服务、模式、节点、TUN 修改计数均为零。已目视复核完整 60 秒宽屏与 40×16 无色画面。PTY 后端是产生变化观测的隔离内存 fixture，PNG 从实际终端字符格重绘；没有访问实际 Mihomo 或系统服务，也未运行其完整生命周期 E2E。

证据位于 `.test-artifacts/traffic-chart/`：`check-build.log`、`race.log`、`linux.log`、`python.log`；最终六组为 `pty-final/20261108-020005-a3d344/`，缺测/重启为 `pty-edges-final/20261108-020005-43d155/`，原概览为 `overview-final/20261108-020005-66977d/`，真实 60 秒预览为 `pty-60-seconds/20261108-015815-9d7190/`。早期 Esc 解码与测试脚本同步失败记录保留，最终脚本在导航页脚已显示时不重复发送 Esc，否则等待页脚状态转换，避免 Esc+Tab 被解析成组合键。复验入口：

```sh
python3 scripts/traffic-pty.py --keep-artifacts \
  --output .test-artifacts/traffic-chart/pty --png
python3 scripts/traffic-pty.py --keep-artifacts \
  --output .test-artifacts/traffic-chart/edges --png \
  --lang zh-Hans --profile truecolor --scenario gap --scenario restart
python3 scripts/traffic-pty.py --keep-artifacts \
  --output .test-artifacts/traffic-chart/full-minute --png \
  --lang zh-Hans --profile truecolor --samples 60
```

## 六卡片等宽逐行概览（2026-11-08）

参考 Clash Verge 的信息分组，将概览组织为六张卡片：第一排内核与服务 / 实时流量，第二排代理路径 / 当前配置，第三排本机接入 / 运行环境。两卡同排时等宽且顶边对齐，奇数列最多相差一格；各卡保留自然高度，下一排从较高卡片下方一行空白后开始，不补齐短卡片高度。正文不足 90 列或终端不足 20 行时单列。无边框底色、焦点轮廓、内部路由分隔线与稳定语义身份沿用。

配置卡补充应用层已脱敏的来源类型/域名、更新时间、覆写与待应用/待验证状态。本机接入显示已配置的 HTTP/SOCKS5 本机地址及控制 API 地址，新增 `Snapshot.MixedPort` 从现有 manifest 读取真实混合端口，缺失时不使用控制端口或默认值代替；控制地址仅显示 host:port。TUN 和系统代理说明集中到接入卡，系统实例明确分开保存策略与已观测的 TUN，未知/不一致保留提示；运行环境仅展示平台、作用域、管理器与自启动。新增入口打开既有设置页端口弹窗，只读取现有配置，后续变更仍走原审阅和应用流程。没有增加出口 IP、网站测试或历史流量采集。

最终 `make check build` 通过（TUI 72.744 秒），含全部 Go 测试、vet 和产品构建；`./scripts/verify-linux.sh lazyclash-e2e` 在已有 Linux/arm64 专用 VM 实际运行全部可运行包测试通过，临时目录清理成功。八项 Python 回归和变更脚本语法检查通过。模型回归覆盖中英文 × 宽窄/奇数列、自然高度/排起点、卡片和操作归属、焦点与通知遮挡、配置待应用/未验证/来源隐私、真实端口快照、控制地址脱敏、TUN 已保存/已观测/未知，以及端口弹窗读取与取消不应用。初次定向检查暴露的旧断言只允许接入卡零操作，已修正为验证用户服务无 TUN 操作并允许新的端口入口。

真实 controlling PTY 完成中英文 × True Color、ANSI256、NO_COLOR 六组，覆盖 160×45、120×32、80×24、60×20、40×16 及恢复。分别浏览六张卡，核对等宽与每排共同起点、不同自然高度、第三排滚动、无边框/焦点/按钮切换及全部操作可达。另在中文真彩验证停止、不可用、版本/模式漂移、待应用配置和主机 TUN 保存/实际不一致四种场景。所有服务、模式、节点、TUN 修改均为零；已目视复核最终宽屏、无色窄屏和待应用场景。脚本等待 Esc 后的导航页脚再发送下一按键，避免繁忙时将 Esc+Tab 合成为 Alt+Tab。PNG 从实际 PTY 字符格与样式重绘，使用隔离内存后端，没有操作真实 Mihomo/systemd/TUN 或重跑其完整生命周期 E2E；本轮未运行 race。

宿主与 Linux/Python 日志为 `.test-artifacts/overview-equal-rows/{check-build,linux,python}.log`。最终 PTY 证据位于 `.test-artifacts/overview-six-cards/pty-final/20261108-012336-3c8592/` 和 `pty-edges-final/20261108-012336-262073/`，含 PNG/ANSI/TXT、原始输出与操作计数。复验入口：

```sh
python3 scripts/overview-pty.py --keep-artifacts \
  --output .test-artifacts/overview-six-cards/pty --png
python3 scripts/overview-pty.py --keep-artifacts \
  --output .test-artifacts/overview-six-cards/pty-edges --png \
  --lang zh-Hans --profile truecolor --scenario stopped \
  --scenario unavailable --scenario drift --scenario pending
```

## 填色搜索区与真实竖线光标（2026-11-08）

代理、连接、规则、日志及规则集合弹窗统一采用三行填色留白搜索区；默认深底、聚焦稍亮，彩色模式去掉外轮廓，低色与无色终端保留同尺寸边界。移除框内 `/`，页脚优先展示搜索快捷键；清空移至输入尾部，仅非空时参与点击与 Tab，激活后继续编辑。规则匹配选项缩为紧凑组，计数不再被提示覆盖。实现细节见 `docs/theme-mariana.md`。

宿主 `make check build` 通过，包含全包 Go 测试（TUI 68.910 秒）、vet 和构建；搜索、固定栏与日志交互定向 race 通过（24.129 秒）。最后的页脚文案顺序调整通过中英文 × 160×45、80×24、60×20、40×16 的四页回归，以及 i18n、搜索和导航定向测试，并再次完成 vet 和构建。`./scripts/verify-linux.sh lazyclash-e2e` 在已有 Debian/arm64 专用 VM 内实际执行全包测试通过；最终搜索/导航及页脚窄屏用例另在同一 VM 复验通过，本轮临时目录清理成功。八项 Python 回归通过。

真实 controlling PTY 中，规则、连接、日志各完成中英文 × True Color、ANSI256、NO_COLOR 六组，共十八组，覆盖 160×45 至 40×16 及恢复，连接另含 200×45。代理页中文 True Color 主流程及独立组/测速夹具、规则集合弹窗中文 True Color 流程通过。实际终端竖线光标另完成五个搜索输入 × 真彩/无色十组，共一百项位置、可见性、中文跨宽字移动、长查询缩放和内嵌清空校验；二十组主流程原始输出均含竖线光标形状指令。模型测试另覆盖中间编辑、遮挡/裁剪时隐藏、极小尺寸恢复、提示文字完整与无色选中标记。已目视中文宽屏、无色窄屏和含搜索提示的规则页。

证据位于忽略目录 `.test-artifacts/search-filled/`：`resume-check-build.log`、`linux.log`、`resume-linux-final-targeted.log`、`final-shortcut-check.log`、`final-shortcut-linux.log`、`race.log`、`python-tests.log`；页面 PTY 在 `pty/`，真实光标探针在 `cursor-probe/`，汇总为 `cursor-probe-final.log` 和 `bar-sequences.json`。PNG 按实际 PTY 字符格重绘，硬件光标的位置与形状由原始协议验证。全部流程使用隔离内存后端，未访问实际 Mihomo、节点或操作系统服务，未重跑其安装/systemd/TUN 生命周期 E2E。

## 概览常态无边框（2026-11-07）

五张普通概览卡片改为常态无外边框，保留独立底色、内边距、卡间空白及代理路径的内部分隔线。始终预留原来的周边字符格；键盘浏览聚焦某一卡片时显式绘制黄色轮廓，进入按钮或返回导航后移除，内容与命中区不移动。无色终端仍显示焦点轮廓。首次安装引导与其他页面沿用原来的边框。焦点轮廓继续避开通知覆盖的字符格。

共享工作区同时存在另一会话未完成的搜索输入改动。本轮从 `4a8b74f` 导出隔离源码，只叠加本次三个产品文件、布局回归与概览 PTY 脚本后验证；这些文件逐字节与本次工作内容一致，SHA256 清单记录于 `.test-artifacts/overview-borderless/source-manifest.json`。隔离快照通过完整 `make check build`（TUI 65.894 秒），包含全包 Go 测试、vet 和构建；`./scripts/verify-linux.sh lazyclash-e2e` 在现有专用 Linux/arm64 VM 实际执行全部可运行测试包通过，脚本完成临时目录清理。八项 Python 回归及概览 PTY 脚本语法检查通过。没有覆盖、回退或纳入另一会话的改动。

真实 controlling PTY 完成中英文 × True Color、ANSI256、NO_COLOR 六组，覆盖 160×45、120×32、80×24、60×20、40×16 及恢复；断言导航时无卡片外框、卡片焦点只有一个完整轮廓且彩色时为黄色、进入按钮后无轮廓残留、内部分隔线保留，并验证 Tab 揭示全部操作及配置/代理入口。各组服务、模式、节点修改均为零。已目视复核中文宽屏常态与 40×16 焦点画面。模型回归另外覆盖部分滚动后的轮廓裁切、卡片/按钮几何不变和通知内容不被焦点轮廓覆盖。

日志为 `.test-artifacts/overview-borderless/{check-build,linux,python}.log`；最终 PTY 证据为 `.test-artifacts/overview-borderless/pty/20261107-210854-df56d4/`，包含 PNG/ANSI/TXT、原始 PTY 输出与操作计数。PNG 从实际终端字符格和颜色重绘，后端为隔离内存 fixture；没有操作真实 Mihomo/systemd/TUN，也未运行其完整生命周期 E2E 或 race。复验命令：

```sh
python3 scripts/overview-pty.py --keep-artifacts \
  --output .test-artifacts/overview-borderless/pty --png
```

## 共享按钮组件与状态配色（2026-11-07）

所有命令按钮与互斥选择继续由 `internal/tui/button.go` 统一渲染：固定两格 ` ›` 焦点槽，相邻按钮之间不叠加空白，箭头距前一个色块一格、距当前色块零格。新增正文最小字符格宽度，路由与语言组等宽居中，移除勾号占位；ANSI16/NO_COLOR 使用同宽的 `[标签]` 与 `<标签>` 区分选择。按钮专用的普通、主操作、已选和危险悬停色不修改列表的原有颜色；处理中或禁用时保留当前选择。页头、配置表单、引导、端口、TUN、通知及页内按钮同步调整绘制、换行和命中区域，忙碌的规则/日志按钮不再生成可点击目标。代理页的路由选择统一表示保存的目标模式，运行中模式不同或未知时单独说明。

最终宿主 `make check build` 通过（TUI 63.856 秒），含全部 Go 测试、vet 与产品构建；组件、调用、选择组、窄屏规则、终端配色与相关引导定向 race 通过（11.161 秒），八项 Python 回归与 PTY 脚本语法检查通过。回归覆盖十一类真实按钮调用、中英文、颜色能力、等宽与焦点组合、命中区域、不可操作守卫，以及正常/悬停/选中/危险各文字配对在真彩与 256 色下达到 4.5:1。新增 34/40 列规则筛选回归，先复现统一最小宽度挤掉清空按钮，再将六格最小宽度移至路由/语言等调用方，短筛选开关使用自然宽度。首次测试发现的旧勾号断言与状态不完整夹具已修正，失败日志独立保留。

`./scripts/verify-linux.sh lazyclash-e2e` 在已有专用 Linux/arm64 VM 实际执行全部可运行包测试通过。窄屏修复后的最终源码另编译 TUI 测试二进制，在同一 VM 的独立临时目录实际执行共享按钮、选择组、设置及规则回归通过，清理目录成功；没有将交叉编译当作运行验证。

真实 controlling PTY 的专用按钮夹具、概览、设置和代理页各完成中英文 × True Color、ANSI256、NO_COLOR 六组。专用夹具验证全部按钮角色、悬停、焦点与选择分离、处理中/禁用防误触，以及 160×45、120×32、80×24、60×20、40×16 与恢复；概览验证安全进入、Tab 揭示和页面入口，设置覆盖十四种尺寸及语言保存、滚轮与端口弹窗返回。代理另有多组与节点延迟两组，六组主流程各进行三次虚拟节点选择、三次虚拟模式切换和十次虚拟测速。窄屏修复后重建二进制并复验专用按钮六组，以及规则中文 NO_COLOR 常规流程；另在测试进程内将既有规则脚本尺寸改为 34×16 → 40×16 → 160×45，确认四个筛选控件单行可见，滚轮后坐标稳定（脚本固定摘要仍写五尺寸，此补充实测为上述三种）。配置页使用隔离的生产二进制完成英文 NO_COLOR 全流程，覆盖创建、刷新、路径补全、繁忙防重复、重开持久化与删除确认；同步修正了脚本里过期的 Rules 页头名称断言。已目视复核中文真彩概览、选中悬停及无色窄屏等 PNG。

证据位于忽略目录 `.test-artifacts/buttons/`：宿主 `check-build-complete.log`、`race-complete.log`，Linux 全包 `linux-verified.log` 与最终窄屏 `linux-narrow-complete.log`；最终专用按钮 `pty-narrow-final/20261107-000539-668665/`，概览 `overview-pty/20261106-235248-10af52/`，设置 `settings-pty/20261106-235248-67ddef/`，代理 `proxies-pty/`，配置 `profiles-pty/20261106-buttons-final/`，规则 `rules-narrow-final/20261107-000539-b8ff1d/` 与 `rules-34-final/20261107-000714-6eba11/`。PNG 根据实际 PTY 字符格与样式重绘，页面后端为隔离内存 fixture；配置页仅访问 loopback HTTP 并写入临时数据目录。本轮未操作真实 Mihomo/systemd/TUN 服务，也未重跑其完整生命周期 E2E。

```sh
make check build
./scripts/project-go test -race ./internal/tui -run 'Test(Button|SelectableButton|ActionButtonGroups|BusyToolbarButtons|NarrowRulesFilters|SelectionGroups|ProxyModeSelection|BusyModeControls|MarianaTrueColor|MarianaTerminal|WizardFooter|WizardCancelling|HeaderButton)' -count=1
python3 -m unittest discover -s scripts -p 'test_*.py'
# --png requires a Python environment with Pillow and the existing fonts.
python3 scripts/buttons-pty.py --keep-artifacts \
  --output .test-artifacts/buttons/pty --png
```

## 概览信息层次与非对称卡片（2026-11-06）

将原来的七张概览卡片重新组织为五张：内核与服务合并运行控制和版本/PID/期望状态/漂移诊断，代理路径合并模式切换和所选代理组，实时流量突出上传/下载与连接/内存，当前配置突出名称，运行环境集中平台、作用域、自启动、TUN 和系统代理说明。已知版本或模式一致时合并文字，不一致、未知和诊断仍分别保留；缺失指标不展示为零。正文至少 90 列且终端至少 20 行时采用约 3:2 的独立双栏及底部环境通栏，其余尺寸单列；不再补齐卡片高度。卡片语义区域直接由布局返回，替代扫描边框后按顺序分配身份的做法，缩放保留焦点。

最终 `make check build` 通过（TUI 63.834 秒），包含全部 Go 测试、vet 和产品构建；八项 Python 回归及四个变更脚本的语法检查通过。`./scripts/verify-linux.sh lazyclash-e2e` 在现有专用 Linux/arm64 VM 实际运行全部可运行包测试通过，测试临时目录按脚本清理。另构建 `bin/linux-arm64/lazyclash`。模型回归覆盖中英文的五卡片身份、非对称自然尺寸、操作归属与命中区、长名称/诊断、模式和版本的确认/未知语义，以及安全进入卡片与显式管理操作。完整检查发现的旧滚动与通知夹具已改为依据实际布局验证可见操作坐标及焦点边框遮挡，没有放宽原有断言。

真实 controlling PTY 完成中英文 × True Color、ANSI256、NO_COLOR 六组，覆盖 160×45、120×32、80×24、60×20、40×16 及恢复，验证卡片进入不触发操作、Tab 自动揭示全部控件、配置/代理入口鼠标点击及底栏。另在中文 True Color 验证停止、状态不可用、版本与模式不一致三种场景。所有组的服务、模式、节点修改次数均为零，已目视复核最终宽屏与 40×16 无色 PNG。PTY 使用隔离内存后端，PNG 从实际终端字符格与颜色重绘；没有操作真实 Mihomo/systemd/TUN，也未重跑其完整生命周期 E2E。既有引导、主题与服务 PTY 脚本仅同步受影响的概览标题/状态断言，未重跑其完整流程；本轮未运行 race。

最终证据为 `.test-artifacts/overview-check-build-verified.log`、`overview-linux-verified.log`、`overview-python-verified.log`，以及 `.test-artifacts/overview-redesign/pty-final/20261106-222456-8b3868/` 与 `pty-edges-final/20261106-222456-760304/` 中的 PNG/ANSI/TXT、原始 PTY 输出和操作计数。首次沙箱端口限制与旧夹具失败日志保留，不作为最终通过依据。复验入口：

```sh
python3 scripts/overview-pty.py --keep-artifacts \
  --output .test-artifacts/overview-redesign/pty --png
python3 scripts/overview-pty.py --keep-artifacts \
  --output .test-artifacts/overview-redesign/pty-edges --png \
  --lang zh-Hans --profile truecolor \
  --scenario stopped --scenario unavailable --scenario drift
```

## 日志会话级持续采集与暂停显示（2026-11-06）

保留已验证的 HTTP `/logs?level=info` NDJSON 长连接，将采集生命周期从日志页提升到整个 TUI 会话：初始观测到已安装且运行的内核时自动开始，首次打开日志页也可触发不可用诊断。切页、帮助、表单、普通任务及其取消均不停止采集。一个会话任务拥有读流与 1/2/4/8/16/30 秒退避重试，收到日志后重置退避，安静的长连接不会定时重连；每次重试沿用应用层的安装归属、身份和进程校验。退出或父上下文取消会释放读流、等待命令与计时器；手动重连使旧代事件和错误失效。

`f` / Space 与页头按钮改为暂停/恢复显示，暂停期间单独保留最多 200 条显示快照，实时缓存独立接收并保持最近 200 条，避免淘汰时覆盖被冻结的内容。End 恢复到缓存最新内容，不重连。移除合成 GAP 记录及其筛选例外，断流/恢复只在状态区显示，不计入条数；HTTP 流没有独立握手通知，恢复状态在首条重连事件到达后确认。前台任务期间继续缓存日志，但不从后台日志结果启动竞争性的完整状态读取；对应回归修改前失败，修复后通过。

最终 `make check build` 通过（TUI 63.125 秒），包括全包 Go 测试、vet 与产品构建；日志会话、前后台隔离、安静流身份变化、管理锁与超时等定向 race 通过（TUI 18.340 秒、app 2.505 秒、mihomo 1.260 秒）。`./scripts/verify-linux.sh lazyclash-e2e` 在专用 Debian/arm64 VM 内执行全部可运行包测试通过并正常清理临时目录，最终前后台隔离补丁另在同一 VM 完成日志专项复验。八项 Python 解析回归及修改脚本语法检查通过。原有页面测试夹具补齐初始会话所有权，有限页面请求的同步测试不再执行常驻采集任务。

真实 controlling PTY 完成中英文 × True Color、ANSI256、NO_COLOR 六组，覆盖 160×45、120×32、80×24、60×20、40×16 及恢复。每组验证 Overview 初始采集、跨页/帮助/表单/只读刷新不断流、筛选与长中文布局、暂停显示期间突发 230 条后视图保持、恢复最近 200 条、清空不中断、一次手动重连与一次模拟断流后的自动恢复，以及搜索 GAP 无合成记录。每组 `streams=3`、`canceled=2`、`failures=1`、`burst_events=230`，服务/模式/节点变更均为 `0`。已目视检查中文暂停与自动恢复、40×16 窄屏及英文无色画面。

证据位于忽略目录 `.test-artifacts/logs-session/`，包含 `check-build-status-final.log`、`race-status-final.log`、`linux-final.log`、`linux-log-session-final.log`、前后台隔离修复前后的定向日志，以及 `pty/20261106-171835-e7a06f/verification.json` 和 PNG/ANSI/TXT。初次旧夹具阻塞与旧断言失败记录保留在 `first-pass/`；不作为最终通过依据。PNG 按真实 PTY 字符格与颜色重绘，PTY 使用内存实时事件；本轮没有操作真实 Mihomo 或 systemd 服务，也未重跑其完整生命周期 E2E。既有真实内核日志 PTY 脚本已按持续采集、暂停显示和自动恢复语义更新。复验入口：

```sh
python3 scripts/logs-pty.py --keep-artifacts \
  --output .test-artifacts/logs-session/pty \
  --profile truecolor --profile 256 --profile no-color
```

## 缩窄窗口自动收起侧栏（2026-11-06）

修复常驻侧栏折叠后，因为保留 `nav.*` 焦点而自动打开抽屉、遮挡正文的问题。布局沿用共享的 100 列 / 20 行断点：进入紧凑布局时导航焦点转到顶部菜单，正文焦点保持；用户明确打开的抽屉在紧凑尺寸内缩放时保留，恢复宽屏后关闭抽屉并恢复常驻导航焦点。

修改前新增缩放回归在 99×32、80×24、120×19 和 20×7 均复现失败；修改后全部通过，另覆盖重复尺寸消息、普通重绘、正文焦点、明确打开的抽屉和宽屏恢复。宿主 `make check build` 通过（TUI 63.892 秒），侧栏、导航、方向键、缩放和帮助相关定向 race 通过（42.408 秒）。记录位于 `.test-artifacts/sidebar-resize/`。

真实 controlling PTY 完成中英文 × True Color、ANSI256、NO_COLOR 六组，覆盖 160×45 → 99×32 → 80×24 → 60×20、手动打开及关闭抽屉、恢复宽屏，以及 120×20 → 120×19。每组规则查询一次，服务、模式和节点修改均为零。已目视检查中文 80×24 自动收起后的无遮挡规则页及手动打开的菜单；PNG 按实际 PTY 字符格重绘，使用隔离内存后端，没有操作实际 Mihomo 或系统服务。证据及复验说明在 `.test-artifacts/sidebar-resize/pty/`。

最终从 HEAD 与本次修复导出独立源码快照，确认其代码与暂存区一致，再运行 `./scripts/verify-linux.sh lazyclash-e2e`：专用 Linux/arm64 VM 实际执行全部可运行包测试通过，临时目录已清理，日志为 `.test-artifacts/sidebar-resize/linux-isolated.log`。首轮共享树验证混入另一会话尚未完成的日志文案改动，因缺少翻译键失败，原记录保留在 `linux.log`；该会话改动未纳入本次提交。本轮未重跑真实 Mihomo/systemd/TUN 生命周期 E2E。

## 规则集合弹窗（2026-11-06）

参考 Clash Verge 的规则集合窗口，将提供器管理从规则子页面改为覆盖主列表的弹窗。终端至少 110×30 时居中展示，最大 96×34；窄屏使用全屏覆盖，极小尺寸保留关闭入口。标题与更新全部、搜索/状态、底部关闭固定，正文复用 Bubbles viewport 独立滚动。关闭恢复主规则页的筛选、展开与滚动位置；弹窗期间键盘、点击和滚轮不穿透，关闭取消集合请求及更新队列并拒绝迟到响应。

最终 `make check build` 通过（TUI 66.975 秒），八项 Python 脚本回归通过。模型回归覆盖固定头尾、1×1 至 160×45 的画布/命中区裁切、Tab 与更新对象一致、正文限定滚轮、搜索结束后焦点可见、宽窄缩放后的焦点定位，以及主规则页状态恢复。搜索中 q 和数字作为输入，其他状态 Esc/q 关闭。

真实 controlling PTY 完成中英文 × True Color、ANSI256、NO_COLOR 六组，覆盖 160×45、120×32、80×24、60×20、40×16。每组完成单项更新、更新全部的部分失败及独立重试、长列表滚动、背景输入隔离、关闭后恢复主列表与重新打开；服务、模式、节点修改均为零。证据为 `.test-artifacts/provider-modal-pty-final/20261106-163842-600439/`；焦点修复后的最终中文 True Color 流程与 PNG 位于 `.test-artifacts/provider-modal-pty-focus-final/20261106-164044-311f00/`，已目视复核宽屏布局。PNG 按实际 PTY 字符格与颜色重绘，后端使用隔离内存 fixture，没有操作实际 Mihomo 或系统服务。本轮未重跑 race 或真实内核/systemd/TUN 生命周期 E2E。

宿主与脚本日志为 `.test-artifacts/rule-providers-modal-{check-build-final,python}.log`、`.test-artifacts/provider-modal-pty-final.log` 和 `.test-artifacts/provider-modal-pty-focus-final.log`。

最终 `./scripts/verify-linux.sh lazyclash-e2e` 在专用 Debian/arm64 VM 实际执行全部可运行包测试通过，测试临时目录清理检查通过；日志为 `.test-artifacts/rule-providers-modal-linux-final.log`。

## 移除 TUI 自定义规则编辑（2026-11-06）

按当前界面取舍移除自定义规则编辑入口、视图、草稿与保存/应用路由，以及对应 TUI 回归和文案；保留应用层独立覆盖能力、已保存配置和后端诊断。规则集合的 PTY fixture 与脚本改为只验证提供器管理。

Rules、RuleProviders、PageHeaders、KeyHints 和 i18n 定向回归通过（TUI 5.959 秒，i18n 0.174 秒），Python 脚本语法检查通过。真实 controlling PTY 在英文 NO_COLOR 下完成单项更新、更新全部的部分失败与独立重试、筛选，以及 120×32、80×24、60×20、40×16、160×45 五尺寸验证；服务、模式和节点修改均为零。证据为 `.test-artifacts/remove-custom-ui-pty/20261106-162459-0790e2/`，日志为 `.test-artifacts/remove-custom-ui-tests.log` 与 `.test-artifacts/remove-custom-ui-pty.log`。PTY 使用隔离内存后端，没有操作真实 Mihomo 或系统服务。

## Rules 只显示浏览焦点（2026-11-06）

生效规则列表移除常驻蓝色选中竖条及失焦后的选中背景，保留鼠标悬浮与键盘当前焦点的黄色箭头/背景；切页后仍记住浏览位置，进入内容可恢复焦点。中英文操作提示由「选择」改为「浏览」。展开内容移除启用状态及命中/未命中统计，保留完整条件、类型、目标、适用的集合条目数与实际禁用提示。展开与收起共用类型列宽，避免箭头和目标组名向左跳；长类型仍可完整展开。

宿主 `make check build` 通过（TUI 71.025 秒），八项 Python 解析测试通过。调整既有回归，验证切页返回、焦点恢复、展开后失焦、hover、半行裁切和无色显示；规则计数为零仍如实显示，统计变化不关闭当前展开。新增 20/34/60/160 列展开前后列位置回归，以及 12/20/34/60/160 列长类型、中文目标、禁用提示与条目数的换行行高一致性回归。

真实 controlling PTY 完成中英文 × True Color、ANSI256、NO_COLOR 六组，覆盖 160×45、120×32、80×24、60×20、40×16 及恢复。另断言 Enter 展开前后目标组名坐标不变。每组 `queries=4`，服务、模式和节点修改均为零。已目视检查宽屏失焦无标记、40×16 无色布局及长规则展开无统计。证据位于 `.test-artifacts/rules-focus-only/pty-final/20261106-111849-deefa7/`，PTY 日志为同目录上级的 `pty-final.log`；宿主及 Python 日志为 `.test-artifacts/rules-focus-only-{check-build,python}-final.log`。最终中文 True Color PNG 复核证据为 `.test-artifacts/rules-focus-only/pty-preview-final/20261106-131542-a0d24d/`，已目视展开后的列对齐。PNG 根据实际 PTY 字符格和颜色重绘，使用隔离内存后端；本次只调整呈现，未重跑 race 或真实 Mihomo/systemd/TUN 生命周期 E2E。

`./scripts/verify-linux.sh lazyclash-e2e` 在专用 Debian/arm64 VM 内执行全部可运行包测试通过；临时目录清理检查通过。最终日志为 `.test-artifacts/rules-focus-only-linux-final.log`。

## 概览卡片间距恢复（2026-11-06）

根据视觉反馈，恢复概览各组上下卡片之间的一行空白，包括窄屏单列时内核信息与环境卡片之间的间隔。`overviewContent` 与最初 `387f39f` 的实现逐行一致；共享分隔线和页头到正文的间距、状态精简、规则摘要均保持不变。顶部背景已在独立提交 `c7640b4` 恢复。

宿主概览、页头、画布边界及导航相关现有测试通过（4.098 秒），`make build` 通过。已目视检查 160×45 的概览模型字体预览；预览位于 `.test-artifacts/tui-overview-spacing/preview/`，宿主测试、构建与预览日志使用 `.test-artifacts/tui-overview-spacing-{tests,build,preview}.log`。模型预览不代表真实内核或系统服务运行。

`./scripts/verify-linux.sh lazyclash-e2e` 在专用 Debian/arm64 VM 中执行全部可运行测试包通过，临时目录清理检查通过，日志为 `.test-artifacts/tui-overview-spacing-linux.log`。本次未运行真实 Mihomo/systemd/TUN 生命周期 E2E。

## 顶栏恢复正文底色（2026-11-06）

根据视觉反馈，右侧标题区、摘要和操作按钮周围恢复原来的正文 `bg`（`#303841`），窄窗口的 Menu 周围与 Logo 背景同步恢复；常驻侧栏保持独立深色背景。全宽分隔线、正文及卡片间距、概览状态精简和规则摘要均保持上一轮结果。同步移除仅为深色页头加入的按钮底色特例。

宿主页头、按钮、Mariana、概览、安装引导和侧栏相关测试通过（12.802 秒），`make build` 通过。与上一轮 48 份模型视图逐一比较，去除颜色编码后的文本和字符格布局完全一致；已目视检查 160×45 和 80×24 概览的模型字体预览。预览与日志分别位于 `.test-artifacts/tui-header-background/preview/` 和 `.test-artifacts/tui-header-background-{tests,build,preview}.log`。模型预览不代表真实内核或系统服务运行。

`./scripts/verify-linux.sh lazyclash-e2e` 在专用 Debian/arm64 VM 中执行全部可运行测试包通过，临时目录清理检查通过，日志为 `.test-artifacts/tui-header-background-linux.log`。本次未运行真实 Mihomo/systemd/TUN 生命周期 E2E。

## TUI 顶栏、概览与规则摘要（2026-11-06）

共享标题栏统一使用侧栏 `sidebarBackground`，标题文字和操作按钮保留原位置及状态样式。分隔线从侧栏右边界铺至终端右边界，无侧栏时铺满全宽；正文紧接横线下一行，统一释放原来的一行留白。概览上下卡片之间各移除一行额外空白，卡片内部和横向间距不变。实际内核状态保留在操作卡，内核信息不再重复状态，版本、PID、期望状态与漂移诊断保持完整；没有操作卡的安装引导仍保留页头状态。

规则数量只在搜索区显示：默认「670 条规则 · 按匹配顺序」，输入搜索或开启匹配选项后显示「显示 32 / 670 条 · 按匹配顺序」。无效正则、加载失败、原有选项提示及所有操作入口保留，没有修改业务逻辑、快捷键或动作守卫。

真实 controlling PTY 的 Rules 中英文 × True Color、ANSI256、NO_COLOR 六组通过，覆盖 160×45、120×32、80×24、60×20、40×16 及恢复；每组 `queries=4`，服务、模式和节点修改均为零。另用中文 True Color、670 条规则检查七页 × 五种尺寸共 35 组，逐格核对标题底色与横线边界，默认数量和搜索后 `1 / 670` 均仅一处；该探针 `queries=2`，其他修改计数为零。概览运行、停止、未安装状态均已检查；后两种状态复用隔离安装内存 fixture，在 160×45、80×24 完成成功/取消四组，`starts=0`。PNG 由实际 PTY 字符格和颜色重绘，已目视检查宽窄屏概览、默认规则及搜索结果；未操作真实 Mihomo 或系统服务。

首轮全包检查暴露三处测试假设：代理网格 fixture 伪造就绪后残留 Loading 消息，被既有通知同步机制转换为浮层；短日志窗口的固定栏因新增一行而提前可用；侧栏样式断言依赖了多余的结尾 ANSI reset。分别清理 fixture 消息、将 fallback 尺寸从 12 行调整到 11 行、移除无关的 reset 匹配，保留完整卡片可见、输入与选项可点击及前景/背景/粗体断言。没有为这些问题修改产品逻辑。

最终源码通过 `make check build`（TUI 74.224 秒），包含全部 Go 测试、vet 与产品构建；八项 Python 终端解析测试通过。`./scripts/verify-linux.sh lazyclash-e2e` 在已有专用 Debian/arm64 VM 执行全部可运行测试包通过，临时目录清理检查通过；未在 Linux/amd64 运行。最终宿主与 Linux 日志分别为 `.test-artifacts/tui-layout-check-build-final.log`、`.test-artifacts/tui-layout-linux-final.log`。此次只调整绘制和摘要，未重跑 race 或真实 Mihomo/systemd/TUN 生命周期 E2E。

证据位于忽略目录 `.test-artifacts/tui-layout/`：`layout-probe/` 保存七页边界与 670 条规则的截图、ANSI、文字和 `checks.json`；`pty/20261106-100008-c264bc/` 保存六组 Rules 流程；`onboarding/20261106-100132-2d997d/` 保存停止及未安装状态；`before/`、`shared/`、`final/` 是字体渲染的模型预览。首轮宿主和 Linux 失败记录分别保留在 `.test-artifacts/tui-layout-check-build.log`、`.test-artifacts/tui-layout-linux-initial.log`。

实现涉及 `internal/tui/{dashboard,page_header,button,overview_controls,rules_view}.go` 和 `internal/i18n/locales/{en,zh-Hans}.pages.json`。同步调整已有测试 `internal/tui/{dashboard,page_header,button,inline_install,notification_view,rules,proxy_hover,search_field,theme}_test.go`，以及 `docs/{theme-mariana,rules,verification}.md`。

复验入口：

```sh
make check build
python3 -m unittest discover -s scripts -p 'test_*.py'
./scripts/verify-linux.sh lazyclash-e2e
python3 scripts/rules-pty.py --keep-artifacts \
  --output .test-artifacts/tui-layout/recheck --png
```

## Rules 集合管理与独立自定义规则（2026-11-06）

主规则列表取消独立详情页，Enter 原位展开完整条件与可选统计；取消常驻刷新按钮，保留 Ctrl+R / g 和失败重试。页头新增规则集合与自定义规则入口。集合支持搜索、元数据、单项更新、最多三个并发的更新全部，以及逐项失败重试；Inline 不参与更新。当前 Profile 的自定义规则独立保存于 `prepend-rules`，支持增改删排序；保存不应用，应用单独确认，运行中应用会重启服务并中断连接。

模型及应用层回归覆盖：提供器重复调度、部分失败、离页取消、迟到响应、旧计时器及重入身份；自定义规则保存与应用分离、订阅更新保留、完整配方冲突、Profile 绑定、校验失败和回滚、未提交输入丢弃确认、跨页草稿、退出时等待保存/应用与其他持久化完成。生效列表仍只绘制当前可见行，保留滚动响应与全高选择标记。

实际 controlling PTY 使用隔离内存后端完成中英文 × True Color、ANSI256、NO_COLOR 六组，验证增改删排序、长中文、跨页、保存与应用、默认取消、集合单更、批量部分失败及独立重试，以及 160×45、120×32、80×24、60×20、40×16。每组 `loads=4`、`saves=1`、`applies=1`，集合更新尝试四次，成功三次、一次模拟 File 来源失败；无 Inline 更新，服务、模式和节点修改计数均为零。已目视检查宽屏部分失败和窄屏输入/确认。PNG 按实际 PTY 字符格和颜色重绘，不是原生终端截图。

最终源码通过 `make check build`（TUI 73.453 秒）、上述 Rules 管理生命周期定向 race（28.374 秒）和八项 Python 解析测试。管理页六组终端证据在 `.test-artifacts/rule-management/final-pty/20261106-093542-c44e15/`；补充退出边界后，最终源码中文 True Color 复验也通过，位于 `final-source-pty/20261106-094254-972d88/`。宿主、race、Python 和 Linux 日志使用 `.test-artifacts/rules-management-*.log`。PTY 只验证终端交互，持久化及事务由应用层文件/HTTP fixture 验证；本轮未向用户实际提供器发起更新，也未重跑真实 Mihomo/systemd/TUN 生命周期 E2E。

Linux 首次并行运行及随后单独运行均触及原脚本的三分钟整包总时限，仍在执行既有布局测试，无断言失败；原始日志分别保留在 `rules-management-linux-initial.log` 和 `rules-management-linux-3m-serial.log`。验证脚本的整包时限调整为五分钟，测试断言及各项操作超时保持不变。最终 `./scripts/verify-linux.sh lazyclash-e2e` 在已有 Linux/arm64 VM 中执行全部可运行测试包通过，临时目录清理检查通过；未在 Linux/amd64 运行。

复验入口：

```sh
make check build
./scripts/project-go test -race ./internal/tui -run 'TestCustomRules|TestRulesProviders|TestRulesInline|TestRulesSelection' -count=1
python3 -m unittest discover -s scripts -p 'test_*.py'
./scripts/verify-linux.sh lazyclash-e2e
python3 scripts/rules-management-pty.py --keep-artifacts \
  --output .test-artifacts/rule-management/recheck \
  --profile truecolor --profile 256 --profile no-color
```

## Rules 切页后选中标记（2026-11-05）

修复规则在切页返回、焦点仍属于侧栏时只在第一行显示蓝条的问题。选中标记现在覆盖规则的两行内容；恢复规则焦点后只在首行显示黄色箭头，次行留白。Hover 背景与选择标记独立，分隔线不带竖条，视口边缘按实际可见行裁切，无色终端仍能识别选择。

最终 `make check build` 通过（TUI 34.172 秒），包含全包测试、vet 和产品构建；`./scripts/verify-linux.sh lazyclash-e2e` 在已有 Debian/arm64 VM 内执行全部可运行包测试通过。Rules 定向测试通过，新增回归覆盖实际切页返回及焦点恢复、选中/悬浮叠加、160×45、80×24、60×20、40×9 边缘裁切、ASCII 与显式 NO_COLOR。此次只调整绘制，未重跑 race。

真实 controlling PTY 在中英文 × True Color、ANSI256、NO_COLOR 六组全部通过，增加鼠标从 Rules 切至 Connections 再返回时的双行标记与 Enter 恢复焦点检查，并保留筛选、详情及五种尺寸的完整流程。每组 `queries=4`，服务、模式和节点变更均为零。首次中文探针的宽泛文字匹配误点了连接页搜索提示，现将导航点击限制在侧栏区域；原失败记录保留在 `pty/`，最终证据为 `.test-artifacts/rules-selection/pty-final/20261105-233619-ca6139/`，日志为同目录上级的 `check-build.log`、`linux.log`、`pty-final.log`。已目视检查中文切页返回后的完整竖条。PNG 由实际 PTY 字符格与颜色重绘，使用内存后端，未操作实际 Mihomo 或系统服务。

## 四页统一搜索框（2026-11-05）

代理、连接、规则和日志页复用 Bubbles textinput 与三行圆角框；文字左右留白，筛选按钮与文字居中对齐，窄屏移至框下。上下边框均可点击聚焦，悬停、聚焦和正则错误使用不同语义色。固定栏高度、长输入水平滚动和通知避让同步调整，日志极短窗口裁剪后仍保留可见控件命中区。设计参考见 `docs/theme-mariana.md`。

最终 `make check build` 通过（TUI 34.119 秒），含全包测试、vet 和产品构建；`./scripts/verify-linux.sh lazyclash-e2e` 在已有 Debian/arm64 专用 VM 内实际执行全部可运行 Go 测试通过。八项 Python 终端解析回归通过。新增模型回归覆盖四页边框点击、中英文长 Unicode 输入从 160×45 缩至 5×2 再恢复、固定栏滚动和宽窄屏按钮对齐，以及 40×12、60×12 日志搜索框和选项点击。

真实 controlling PTY 使用隔离内存后端：连接、规则和日志各完成中英文 × True Color、ANSI256、NO_COLOR 六组，共十八组；覆盖 160×45、120×32、80×24、60×20、40×16 及恢复，连接另含 200×45。各页原有搜索、清空、筛选、详情返回、暂停和滚动流程通过；代理页中文 True Color 完整 PTY 流程及独立组/延迟 fixture 通过。已目视中文宽屏搜索框及无色窄屏，PNG 按实际 PTY 字符格与颜色重绘。脚本同步移除“搜索文字与正文同一 X 坐标”的旧布局假设，详情返回后等待完整重绘再检查。

证据位于忽略目录 `.test-artifacts/search-redesign/`：`final-check-build.log`、`final-linux.log`、`final-connections-pty/20261105-221216-e7924c/`、`final-rules-pty/20261105-221124-cc69f1/`、`final-logs-pty/20261105-221124-0d9636/` 和 `proxies-pty/`。本轮为布局改动，未重跑 race 或真实 Mihomo/systemd/TUN 生命周期 E2E；PTY 未访问实际内核、节点或操作系统服务。

## Connections 表格与实时检查（2026-11-05）

连接页参考 Clash Verge、CFW 和 FlClash，使用完整正文宽度，固定统计、搜索、暂停及排序栏。正文至少 100 列时复用 Bubbles table，较宽时增加进程、规则及累计流量列；窄屏回退到双行列表。支持六种稳定排序、实时双向速率、时长、代理链、详情，以及默认取消的单条关闭确认。暂停只冻结页面观测，实时监控继续运行；API 失效、内核身份改变或计数器回退会丢弃旧快照。详见 `docs/connections.md`。

最终工作区 `make check build` 通过（TUI 34.310 秒），连接页、运行监控和详情返回相关 race 通过（29.346 秒），八项 Python 终端解析回归通过；独立导出的连接页源码也已验证，未依赖其他会话的未完成草稿。`./scripts/verify-linux.sh lazyclash-e2e` 在已有 Debian/arm64 VM 中实际运行全部可运行测试包通过；普通用户 uid 501、systemd 用户 manager running、Linger=yes。新增回归覆盖速率来源时间戳、首次/空闲采样、计数器与内核重置、快照隔离、关闭目标消失、排序身份、搜索 Tab、Home/End/翻页，以及详情期间插入连接后返回时自动揭示原选中项。

真实 controlling PTY 使用隔离内存后端完成中英文 × True Color、ANSI256、NO_COLOR 六组，每组验证 200×45、160×45、120×32、80×24、60×20、40×16 并回到宽屏。覆盖目标/进程/代理链筛选、六种实际排序、暂停期间至少两次后台采样、固定工具栏滚动、第二行点击、IPv6 详情、无匹配恢复和准确关闭指定 ID。每组仅关闭 `pty-connection-00` 一次，剩余 47 条；服务、模式及节点修改均为 0。已目视检查英文 200×45、中文宽屏与 40×16、英文无色 80×24，最终列宽让常见 RuleSet 载荷及 Duration 表头完整显示。初次详情返回回归使用了仅两条连接却设置八行滚动的无效 fixture，现改为真实可滚动列表并保留原位置断言；另有回归覆盖数据插入后自动揭示原选中 ID。

证据在忽略目录 `.test-artifacts/connections-redesign/`：`final-check.log`、`final-race.log`、`final-linux.log` 和 `final-pty/20261105-214757-7e226f/`。PNG 根据真实 PTY 字符格与颜色重绘；本轮未访问实际 Mihomo 或操作系统服务，也未重跑 Mihomo/systemd/TUN 生命周期 E2E。复验命令见 `docs/connections.md`。


## Logs 固定工具栏与连续采集阅读（2026-11-05）

日志页参考 CFW、Clash Verge、lnav 和 K9s，采用固定搜索、全部/Info/Warn/Error 本地筛选与简洁/详细切换。默认详细布局将时间和级别置于首行，正文换行并用细线分隔；简洁布局每条一行。页头提供清空、暂停/恢复和重连，底部显示采集/阅读状态、期间收到的新事件数与回到最新入口。复用 Bubbles textinput 与 viewport，工具栏随窄屏折行。

滚动只停止跟随，搜索和级别筛选继续使用同一采集请求；按日志身份与条目内行号锚定阅读位置，窗口缩放、视图切换或新事件不跳到其他记录，锚点被 200 条上限淘汰后显示最早保留记录。显式暂停才断开请求，恢复产生的采集间隙不被筛选隐藏。清空只清内存记录，不重连，也不修改筛选设置或内核日志级别。健康空闲、无匹配、暂停与连接失败分别显示。

本次独立暂存源码（排除其他会话正在实现的页面改动）通过 `make check build`，含全部 Go 测试、vet 与产品构建（TUI 33.034 秒）；日志生命周期、采集间隙与页面离开等定向 race 通过（15.327 秒）。`./scripts/verify-linux.sh lazyclash-e2e` 在 Debian/arm64 VM 内执行全部可运行包测试通过，脚本正常清理本轮临时目录。八项 Python 终端解析回归通过；既有真实内核日志 PTY 流程同步移除已移至固定状态栏的重复标题断言。

`scripts/logs-pty.py` 使用真实 controlling PTY 与内存实时事件完成中英文 × True Color、ANSI256、NO_COLOR 六组，每组覆盖 160×45、120×32、80×24、60×20、40×16 及恢复。验证长中文完整换行、简洁截断、级别筛选、大小写搜索、数字与 q 输入隔离、固定栏滚轮、持续流中的锚定、暂停/End 恢复与 Error 筛选下的间隙提示，以及清空不中断采集、主动重连。每组 `streams=3`、`canceled=3`，服务/模式/节点变更均为 `0`。模型测试另覆盖记录淘汰、5×2 极小尺寸恢复、详细锚点重排、Tab 顺序及迟到结果隔离。已目视检查中文宽窄屏和英文无色布局。

证据位于忽略目录 `.test-artifacts/logs-redesign/`，包含 `staged-check-build.log`、`staged-race.log`、`staged-linux.log`、`python-tests.log` 及 `pty/20261105-213219-6ca703/`。PNG 按实际 PTY 字符格与颜色重绘；本轮没有连接真实 Mihomo、操作系统服务或重跑 Mihomo/systemd/TUN 生命周期 E2E。复验入口：

```sh
python3 scripts/logs-pty.py --keep-artifacts \
  --output .test-artifacts/logs-redesign/pty \
  --profile truecolor --profile 256 --profile no-color
```

## Rules 鼠标响应与列表点击（2026-11-05）

规则列表改为只样式化当前可见的行，逻辑总行数与命中区域仍覆盖完整列表；焦点揭示按行位置计算。普通鼠标移动与滚轮跳过数据协调和焦点修复，同一命中区域移动及滚动边界不重绘；滚轮后按事件中的指针坐标重新命中。保留侧栏、菜单、通知和弹窗的事件所有权，通知避让使用逻辑总高度并保护固定搜索框。没有加入应用侧滚动动画、惯性或丢弃输入。

单击规则的主行或次行只选中并定位规则，留在列表；Enter 可主动查看完整长条件与可选统计，返回后恢复筛选、选择和滚动位置。

Apple M4 Pro 本机无通知正常页面的 `Update + View` 量级诊断：160×45、670 条规则的 hover/滚轮从约 63–64ms 降到约 3.7ms，2000 条从约 170–172ms 降到约 3.7ms；200×60 优化后约 5.1ms，同一命中区域约 0.6–0.9ms。基线每项三次、优化后每项二十次，测量不包含 SSH 或真实触摸板。真实 controlling PTY 的 25 条 motion 事件批次，670/2000 条规则由 831/2827ms 降到约 73/73ms；12 条下滚由 403/1253ms 降到 72/86ms，上滚由 400/1448ms 降到 75/78ms。最后 hover、滚动后重新命中、完整可见序号范围以及停止输入后 1.2 秒稳定均通过；终端只提供离散滚轮消息，不能据此声称控制了终端自身的触摸板惯性。

最终 Rules 独立源码快照 `make check build` 通过（TUI 32.362 秒），包含全部 Go 测试、vet 和产品构建；Rules、PageHeader、PageReads、Notification 定向 race 通过（53.285 秒），八项 Python 终端解析回归通过。`./scripts/verify-linux.sh lazyclash-e2e` 在已有 Debian/arm64 VM 内执行全包测试，通过。新增模型测试覆盖七种状态、八种终端尺寸及七个偏移的窗口/完整渲染逐屏等价、半行裁切、筛选与稀疏索引、670/2000 条 hover/连续轮滚/边界、弹层所有权、通知输入避让及点击保留筛选与视口。

最终主流程真实 PTY 在中英文 × True Color、ANSI256、NO_COLOR 六组全部通过，验证 160×45、120×32、80×24、60×20、40×16 再返回宽屏，包含主行/次行单击留在列表、Enter 详情、筛选和返回；每组 `queries=3`，服务、模式与节点变更均为零。证据位于 `.test-artifacts/rules-scroll/`，其中 `before/` 与 `after/` 保留性能对照，`final-main/` 与 `final-scroll/` 保存最终交互，`final-check.log`、`final-linux.log`、`final-race.log` 为最终验证记录；基准与 CPU 诊断位于 `.test-artifacts/rules-performance-review/`。

验证快照只包含本轮 Rules 改动，不包含同时进行的连接、日志和设置页重构；后者的未提交内容及暂存状态保留原状。PTY 使用内存后端，PNG 为实际字符格与颜色重绘，本轮未操作实际 Mihomo/systemd/TUN 服务。滚动探针复验：

```sh
python3 scripts/rules-pty.py --keep-artifacts \
  --output .test-artifacts/rules-scroll/recheck --scenario scroll \
  --count 670 --count 2000 --require-wheel-hover
```

## Rules 双行列表与固定筛选栏（2026-11-05）

规则列表参考 Clash Verge，改为独立对齐的序号、匹配条件主行、类型与目标次行及细分隔线，使用完整可用正文宽度。固定筛选栏复用 Bubbles textinput；窄窗口将选项拆至下一行，极短窗口回退到正文内。支持大小写、Unicode 整词、正则组合筛选及清空，摘要显示匹配数；原始匹配顺序、只读详情、空 MATCH 数据、禁用观察、异步取消和迟到结果隔离保留。

最终源码 `make check build` 通过（TUI 34.037 秒），包含全部 Go 测试、vet 和产品构建；`go test -race ./internal/tui -run 'TestRules|TestPageHeader|TestPageReads' -count=1` 通过（66.853 秒），八项 Python 终端解析回归通过。`./scripts/verify-linux.sh lazyclash-e2e` 在已有 Debian/arm64 VM 内执行全部可运行包测试，通过并确认暂存目录已清理。新增模型回归覆盖 Unicode 边界、整词正则分支 `a|ab`、无效正则恢复、字段独立匹配、固定栏 Tab 顺序与滚动保持、双行点击、空 MATCH 与禁用状态，以及从 160×45 到 5×2 再恢复时的搜索、选择和详情返回。

`scripts/rules-pty.py` 使用真实 controlling PTY 完成中英文 × True Color、ANSI256、NO_COLOR 六组，每组均验证 160×45、120×32、80×24、60×20、40×16 并返回宽屏；覆盖第二行点击、各匹配选项、正则错误恢复、无匹配与清空、详情返回、长禁用规则详情和固定栏滚轮。每组 `queries=3`，服务、模式与节点变更均为 `0`。已目视检查中文宽屏、40×16 及英文无色布局。

证据位于忽略目录 `.test-artifacts/rules-redesign/`，Linux 运行日志为 `linux-tests.log`，最终 PTY 记录为 `pty/20261105-203324-c22e55/`。PNG 按实际 PTY 字符格与颜色重绘；PTY 使用隔离内存后端，未访问实际 Mihomo 或操作系统服务，本轮未重跑 Mihomo/systemd/TUN 生命周期 E2E。复验入口：

```sh
python3 scripts/rules-pty.py --keep-artifacts \
  --output .test-artifacts/rules-redesign/pty \
  --profile truecolor --profile 256 --profile no-color
```

## Proxies 延迟交互去下划线（2026-11-05）

延迟数值与状态统一移除下划线，悬浮或聚焦时只改变固定延迟区域的背景。复用较深的 `inputBackground`，保留成功、失败等原有文字颜色；分隔空白、卡片背景、选中竖条和外侧 padding 不变。测试中与等待中不显示局部背景强调，重复点击继续复用请求。

最终工作区 `make check build` 通过（TUI 29.306 秒），Linux/arm64 VM 内全部可运行包测试通过并确认临时目录已清理。独立导出的本次暂存源码通过延迟重测、交互样式与 Hover 定向测试（1.608 秒），确认不依赖其他会话尚未提交的网格与间距改动。样式回归覆盖中英文、六种延迟状态、普通/选中卡片及悬浮/聚焦，验证状态色、居中、命中区域和留白不变。

中文 True Color、160×45 实际 PTY 探针通过：逐格检查数值与失败/超时状态无下划线、局部背景范围、Testing/Queued 无局部强调、选中引用卡片和 DIRECT/REJECT 的行为，最终 `tests=11`、`canceled=0`、`max_tests=4`、`selections=0`、`modes=0`。已目视检查数值悬浮与测试中画面。证据在 `.test-artifacts/proxies-delay-style/`；PNG 按实际 PTY 字符格和颜色重绘，使用内存后端，未访问远端节点或操作系统服务。本轮为样式修改，未重跑 race 或全部语言/颜色组合。

## Proxies 卡片 A/B 对比与 Timeout 样式（2026-11-05）

正式布局继续为三行，P1 + P2 与自适应列数不变。两行、四行实验只通过 `.test-artifacts/proxies-card-ab/diagnostic/` 内的独立 Go overlay 替换节点垂直行数组和动作行坐标，没有加入产品设置或修改默认卡片高度。三种方案均用相同四组、Auto URLTest 展开、47 节点、Mariana、英文界面及中英文节点名、相同 Selected/Focus/Hover、scroll=0，在 200×40、160×40、120×32、80×24 生成最终 Model.View 的完整 ANSI/TXT 与字符格 PNG。80 列沿用两级成员页，节点为两列。

三行／两行／四行的 47 节点网格实测高度：200 列为 47/35/59 行，160 列为 63/47/79 行，120 与 80 列为 95/71/119 行。200×40 的完整可见节点分别为 24/32/20（包含局部卡片为 28/36/20），完整显示最后节点需滚动 22/10/34 行；同一尺寸实际正文视口为 33 行。全部测量见 `metrics.csv`，明确区分完整／局部可见及最后节点／页面末端滚动。网格高度与 `ceil(47/列数)×(卡片高度+1)−1` 逐项核对一致。

三套独立渲染与交互测试均通过：逐格唯一命中、引用／延迟动作独立、底行及底部 padding 点击、自动组详情与返回、上下左右、PgDn/PgUp、双向滚轮、四尺寸反复 Resize 的节点身份及完整揭示。ANSI 逐格检查 Hover/Selected 背景与选中竖条全高、黄色焦点及状态叠加；组头输出、网格起点和列宽在三种方案间一致。PNG 来自真实页面 ANSI 重绘，不是原生终端截图，未为实验运行远端节点或系统服务。

唯一正式样式修改为 Timeout 在延迟 Hover/Focus 时不加下划线。原因为 `proxyNode` 对所有可测试延迟统一调用 `Underline(true)`，并非超时判定或终端超链接。中英文、正常／Hover／Focus、窄裁切的回归通过，Timeout 保留原文字和红色，成功／Failed 及其他按钮原有交互修饰继续保留。最终 `make check build` 通过（TUI 27.938 秒），Linux/arm64 VM 全部可运行包测试通过；本轮未重跑 race。独立样式补丁、12 张渲染、尺寸切换画廊、测量报告和复现入口均在 `.test-artifacts/proxies-card-ab/`。早期测试和 CJK 字符偏移解析适配记录保留于 `first-pass/`。

## Proxies 节点网格自适应（2026-11-05）

节点网格从 dashboard 已扣除侧栏和外侧留白的正文宽度，再减去原有网格缩进（宽屏 2 列、窄屏 0 列），按最小卡片宽度 36 列、列间隔 1 列计算一至四列。取消窄屏成员页强制单列：96×40、80×24 为两列，60×20、40×16 为单列，160 列三列，200/240 列四列。卡片宽度等分，尾排沿用同一槽位；组头、卡片高度/Padding 和上一阶段 P1 + P2 均保持。没有新增配置字段或依赖。

最终 `make check build` 通过（TUI 27.902 秒），`./scripts/verify-linux.sh lazyclash-e2e` 在已有 Debian/arm64 VM 中执行全部可运行包测试通过，暂存目录清理确认通过。八项 Python 终端解析回归通过。模型测试覆盖列数临界宽度、整除余量、少量及过滤成员的槽位、中英文/全角/Emoji/超长名称、不同列数下的命中区域；48 节点在九个尺寸之间反复发送 WindowSizeMsg，验证节点身份、当前选择、焦点完整可见、滚动边界以及缩放后的上下左右导航。原有默认排序返回测试补充成员以维持实际需要滚动的前提，保留原有焦点与滚动断言。

中文 True Color 实际 PTY 主流程、多组及单节点测速场景全部通过。缩放序列新增 96×40，逐帧检查 96/80 列两列与 60/40 列单列，并保留 160 列三列、200/240 列四列、末排/短组宽度、选中/延迟、引用入口和连续滚动。已目视检查 80×24 两列效果。主流程请求仍为 `selections=3`、`modes=3`、`tests=10`、`canceled=4`、`max_tests=4`。本轮没有改动异步状态，未重跑 race 或完整六种语言/颜色组合。PTY 使用内存后端，PNG 按实际字符格和颜色重绘，不代表真实远端测速。

证据位于忽略目录 `.test-artifacts/proxies-adaptive-grid/`。初次测试中旧四成员排序 fixture 在两列后已不再需要滚动的失败记录保留于 `first-pass/`；修正 fixture 后最终全包、Linux 与 PTY 均通过。

## Proxies 组间距 P1 + P2（2026-11-05）

终端至少 100 列、24 行时，移除相邻代理组之间及展开组头到节点网格之间的额外空行。组头仍为上下各一行留白的三行容器；窄屏或低于 24 行时保留两处原有的一行间隔。节点卡片、网格排间隔及其他操作不变。

以前次审计保存的最终 View 为基线，对相同的 46 组尺寸、语言、展开和底栏条件重新渲染。200×40、四组按 Others / Auto / Domestic / Proxies 排列、Proxies 含八个成员时：全部收起的组列表由 15 行降为 12 行，含一行工具栏及其后一行间隔的正文由 17 行降为 14 行；Proxies 展开时正文由 25 行降为 21 行。每个独立组头、节点网格、节点卡片及其 Hover/Selected 的 ANSI 输出和局部命中区域均与基线一致；所有窄屏、低高度正文及命中区域也与基线一致。对照 PNG 来自最终 View 的字符格和颜色重绘，不是原生终端截图。

`make check build` 通过（TUI 26.205 秒），相关间距、标题 padding 点击、Hover 和滚轮定向测试通过。`./scripts/verify-linux.sh lazyclash-e2e` 在已有 Debian/arm64 VM 内的全部可运行包测试通过，测试暂存目录已清理。中文 True Color 实际 PTY 主流程、多组和单节点重测场景全部通过，覆盖完整组头高亮、点击/键盘选择、展开折叠、连续滚动、引用入口及各尺寸缩放。主流程仍为 `selections=3`、`modes=3`、`tests=10`、`canceled=4`、`max_tests=4`。本轮为纯布局调整，未重跑 race 或六种语言/颜色组合，PTY 使用内存后端。

证据位于忽略目录 `.test-artifacts/proxies-group-spacing-p1p2/`，包含渲染前后 JSON/PNG/逐行文本、逐场景比较、宿主与 Linux 测试和实际 PTY 日志。临时诊断源码及 overlay 已删除。

## Proxies 单节点重测与延迟居中（2026-11-05）

点击节点右侧延迟数值或状态，只为该节点重新测速并更新结果，不改变选择、展开组或排序。延迟使用固定宽度区域居中，悬浮或聚焦时显示下划线；DIRECT、REJECT 等不适用区域不触发测速或选择。重复点击复用等待中或进行中的请求，也可复用本组测速工作；单节点队列最多同时运行四项，与一组测速并行。开始组测速只取消该组的单节点工作。来源、模式、成员或引用路径变化会使旧请求失效，旧结果与旧路径的等待/测试状态均不能遮盖新结果。

本轮实际通过：

- 最终源码宿主 macOS/arm64 `make check build`，含全包 Go 测试、vet 和产品构建（TUI 25.355 秒）；`TestProxies`、`TestProxy` 与 `TestPageNavigation` 定向 race 通过（53.153 秒）。整个 `^TestProxies` 模型回归通过，覆盖独立点击、卡片完整字符格命中、固定区域的中英文居中、禁用行为、焦点身份恢复、去重、队列并发、组测速协作与取消、失效后补队列，以及旧引用路径的结果和标签隔离。
- `./scripts/verify-linux.sh lazyclash-e2e` 对最终源码构建 11 个包，在现有 Debian/arm64 VM 内实际运行九个可运行测试包，通过；普通用户 uid 501，systemd 252，user manager 为 running、Linger=yes，测试前后 `/tmp/lazyclash-linux.*` 均为空。
- 八项 Python 终端解析测试通过。中文 True Color 实际 PTY 主流程及独立多组场景通过，保留各终端尺寸、四列上限、选择、引用、排序与滚动检查；本轮没有重跑六种语言/颜色组合。主流程 `selections=3`、`modes=3`、`tests=10`、`canceled=4`、`max_tests=4`；多组场景 `tests=14`、`canceled=4`、`max_tests=8`，其中取消后旧回调故意晚 80 ms 返回，单轮仍最多四项。
- 新增独立单节点 PTY 场景精确发起 HK 01 两次、US 01 一次、AUTO 两次请求，记录 `tests=5`、`canceled=0`、`max_tests=1`、`selections=0`、`modes=0`。HK 01 从已有的 42 ms 更新至 45 ms，再更新至 46 ms；验证未测试、失败状态可点击重测，引用不误进入，DIRECT/REJECT 不发起请求。已目视检查数值与状态居中、选中竖条和卡片留白。最后增加的旧引用路径标签保护由最终模型、race 和 Linux 测试验证。

证据位于忽略目录 `.test-artifacts/proxies-node-delay/`，包含宿主检查、race、模型、Python、Linux 环境/运行/清理日志，以及 `pty/` 下的逐场景记录和 PNG。PNG 按实际 PTY 字符格与颜色重绘，使用内存测试后端；本轮未测试真实远端节点、下载内核或操作 Mihomo/systemd/TUN 服务。

## Proxies 紧凑节点行距（2026-11-05）

节点卡片由四行缩为三行：顶部留白、名称、元数据，移除底部额外留白。保留一行卡片外部分隔，相邻节点名称行距由五行降为四行。选中竖条与点击区域同步缩为三行；顶部及元数据右侧留白继续选择节点，引用按钮保持独立。

最终 `make check build` 通过（TUI 24.628 秒），并通过 `./scripts/verify-linux.sh lazyclash-e2e` 在现有 Debian/arm64 VM 内的全部可运行包测试，临时目录清理确认通过。中文 True Color 实际 PTY 与独立多组场景通过，逐格检查三行选中竖条、顶部及元信息右侧留白点击、四列网格名称行距四行、少量成员槽位、第四列导航和引用入口；已目视检查 200×40 的紧凑布局。本轮未重跑完整六种语言/颜色组合或 race。

证据位于忽略目录 `.test-artifacts/proxies-compact-rows/`；最初遗漏一处旧四行高度断言的失败记录另存 `before-height-assertion-update/`，修正后完整检查与 Linux 运行重新通过。PTY 使用内存测试后端，PNG 由实际字符格与颜色重绘；不涉及真实节点、内核下载或服务操作。

## Proxies 最多四列（2026-11-05）

节点列数上限由三列调整为四列，继续按可用宽度自适应：160 列终端保持三列，200/240 列展示四列，更宽窗口也最多四列。少量成员和搜索后的单个成员继续保留对应列宽。同步调整既有列数、上下左右导航和部分尾排边界断言。

最终源码通过 `make check build`（TUI 23.629 秒），并通过 `./scripts/verify-linux.sh lazyclash-e2e` 在现有 Debian/arm64 VM 中的全部可运行包测试，临时目录清理确认通过。针对本轮布局变更运行中文 True Color 实际 PTY 场景及独立多组场景，覆盖既有各终端尺寸，明确检查 160 列三列、200/240 列四列、第四列左右键导航、短组/筛选列宽、padding 和独立引用入口，均通过。已目视检查 200×40 的四列画面；本轮未重跑完整六种语言/颜色组合或 race。

日志与实际 PTY 字符格/颜色重绘图片位于忽略目录 `.test-artifacts/proxies-four-columns/`。PTY 使用内存测试后端，不涉及真实节点、内核下载或服务操作；历史三列截图与基准保留其原有验证语境。

## Proxies 组头、多组展开与滚轮（2026-11-05）

组头使用完整正文宽度，包含名称、摘要和操作间的空白都连续绘制悬浮背景，数字徽标保留独立面板底色。名称前只保留键盘焦点，折叠箭头放到右侧数量之后；正常宽窗口的组头上下各留一行，短窗口和窄窗口保持紧凑。数量在不同位数下保持数字末端对齐。

宽屏支持多个组独立展开，并提供「全部收起」；各组分别保留排序，测速和排序按钮显式绑定所属组。引用与详情返回恢复原展开集合、搜索、焦点和滚动，宽窄切换保留展开集合。不同组测速先取消上一轮并隔离迟到结果，折叠不取消本轮测速。后台运行来源或模式变化使旧排序菜单失效；组头操作的上下键从本组继续导航。

普通、无通知的代理页滚轮只改变视口，跳过无关数据协调和焦点修复，最多重绘一次；到达边界且没有其他变化时不重绘。空通知集合不再触发无用的页面构建。侧栏、菜单、弹窗和通知继续保留各自的滚轮处理，没有增加分页、缓存或另一层 viewport。

本轮实际通过：

- 最终源码宿主 macOS/arm64 `make check build`，包含全包 Go 测试、vet 和产品构建，TUI 测试用时 24.309 秒。最终 `TestProxies`、`TestProxy` 和 `TestPageNavigation` 系列定向 race 用时 50.651 秒。此前完整 TUI race 通过（226.231 秒），该记录早于排序菜单失效及组头操作键盘导航两处最终修复，单独保存在 `before-final-state-fixes/`，不视为最终源码的完整 race 重跑。
- `./scripts/verify-linux.sh lazyclash-e2e` 对最终源码构建 11 个包，在已有 Debian 12/arm64、systemd 252 VM 内实际执行九个可运行测试包，通过。普通用户 uid 501，user manager 为 running、Linger=yes；前后 `/tmp/lazyclash-linux.*` 为空。
- 模型回归覆盖独立展开/折叠、全部收起、各组动作归属、分组排序、跨组测速取消和迟到结果、引用/详情展开快照、Global 多级引用、宽窄恢复、来源/模式变化、组删除/重排及按钮身份恢复。滚轮回归覆盖 48/300 节点、宽/窄窗口、离屏焦点、双向滚动、边界、完整布局等价，以及侧栏、导航弹层、通知和排序菜单的事件归属。
- Apple M4 Pro、200×45、每项 20 次、包含 `Update + View` 的滚轮基准：48 个节点 7.740 ms、4.16 MB/次；300 个节点 27.770 ms、12.44 MB/次。上轮同一事件协议的诊断分别为 20.714 ms、9.76 MB 和 98.602 ms、42.71 MB，约减少 63%/72% 耗时。此数据衡量本机事件处理，不包含 SSH 或终端显示延迟；仍会绘制完整正文，不能据此宣称超大列表的开销恒定。
- 八项 Python 终端解析回归通过。
- 最终 `scripts/proxies-pty.py` 使用真实 controlling PTY 完成中英文 × True Color、ANSI256、NO_COLOR 六组，每组 `selections=3`、`modes=3`、`tests=10`、`canceled=4`、`max_tests=4`，最终 `PROXY=HK 01`。覆盖 160×45、200×40、240×40、120×32、80×24、60×20、40×16、120×18；原有卡片 padding、三列与少量成员列宽、选择、引用、搜索、排序、完成提示与滚动范围继续通过。True Color/ANSI256 逐格检查组头三行的连续背景，包括普通空隙、padding 和按钮区域，数字徽标保留面板色；NO_COLOR 验证结构和动作。
- 独立 200×50 多组 PTY 场景验证同时展开、各组排序、跨组测速取消/迟到隔离和全部收起后继续完成测速；记录 `selections=0`、`modes=0`、`tests=14`、`canceled=4`、`max_tests=8`，选择未改变，没有旧代故意返回的 `777 ms`。该场景的内存后端在取消后故意延迟 80 ms 才结束旧回调，故旧代与新代每轮最多四项可短暂重叠，聚合并发上限不是单轮调度上限。
- 独立真实 PTY 滚轮探针使用内存后端、200×45，连续下滚 12 次、再上滚 12 次：48 节点约 127/114 ms 完成，300 节点约 365/349 ms 完成，两者均回到 `1–21` 的起始可见范围，无停滞或焦点拉回。48 节点首次可见变化约 44/31 ms，300 节点约 98/53 ms；终端刷新节奏也影响该值。上轮同尺寸、同事件协议诊断的整批下/上滚分别为 269/284 ms、1469/1398 ms；原始基线保存在 `.test-artifacts/proxies-scroll-diagnosis/`，本轮放在 `wheel/`，没有覆盖基线。
- 已目视检查中文整头高亮、多组独立展开和排序、80×24 窄屏及 120×18 短窗口的实际 PTY 画面。PNG 按实际 PTY 字符格和颜色重绘，用于布局检查，不是原生终端截图；PTY 明确使用内存后端，不代表真实 Mihomo API 或远端节点测速。

证据位于忽略目录 `.test-artifacts/proxies-groups/`，包含 `host-check-build.log`、`host-final-proxies-race.log`、`model-regressions.log`、`scroll-targeted.log`、`scroll-targeted-race.log`、`scroll-benchmark.log`、`python-tests.log`、`linux-tests.log`、`linux-environment.txt`、`linux-cleanup.json`、`pty.log`、`pty/` 和 `wheel/`。脚本适配过程的失败画面与记录单独保存在 `adaptation/`、`adaptation-notices/`，最终六组和多组场景全部通过。本轮未访问真实节点、重跑 Mihomo/systemd/TUN E2E 或尝试下载内核；Linux 实际运行平台为 arm64，未在 amd64 运行。

## Proxies 三列卡片与悬浮响应（2026-11-04）

节点网格按可用宽度分为一至三列，少量成员及搜索后剩余一、两个成员时继续保留列宽，不拉伸到整行。组头与首排卡片空一行；卡片的两行内容上下各加一行，右侧留两格，选中竖条贯穿四行。留白属于卡片的点击区域，引用入口仍独立；方向键按节点身份去重，避免卡片拆分的命中区域被误当成相邻节点。

普通代理页鼠标移动只更新悬浮：同一命中区不重复布局，切换命中区跳过无关的数据协调与焦点修复。弹窗和菜单保留原有事件流程。没有新增缓存或悬浮延时。

本轮实际通过：

- 最终源码宿主 macOS/arm64 `make check build`（全包 Go 测试、vet、产品构建），TUI 测试用时 22.586 秒；整个 `TestProxies` 与 `TestProxyHover` 系列的定向 race 通过，用时 18.789 秒。本轮未重跑全包 race。
- `./scripts/verify-linux.sh lazyclash-e2e` 对最终源码构建 11 个包，在 Debian 12/arm64、systemd 252 VM 内实际执行九个可运行测试包，通过。普通用户 uid 501，user manager 为 running，Linger=yes；`/tmp/lazyclash-linux.*` 前后均为空，没有私有测试目录残留。
- 模型回归覆盖最多三列、少量和筛选后单个成员不拉伸、四行选中竖条与左右内容对齐、卡片全部字符格的独立命中、上下留白的真实鼠标选择、标题间隔不捕获操作，以及部分可见 padding 仍计入成员范围。原有多列导航、引用往返、选择确认与取消、测速和过期结果保护继续通过。
- 悬浮回归确认普通节点、引用入口、侧栏与空白处的屏幕及命中区与完整布局一致，不改变焦点、滚动或选择，不启动后端命令；排序菜单继续响应移动。可复现本地基准包含 `Update` 与 `View`，每项 20 次，Apple M4 Pro：48 个节点由原完整流程的 16.17 ms 降为跨卡 7.23 ms、同卡 1.24 ms；300 个节点分别为 76.39、27.46、2.24 ms。对照保持相同布局与鼠标事件，仅比较事件处理路径，不代表 SSH 或终端显示延迟。
- 八项 Python 终端解析回归通过。
- 最终 `scripts/proxies-pty.py` 在真实 controlling PTY 完成中英文 × True Color、ANSI256、NO_COLOR 六组，各组记录 `selections=3`、`modes=3`、`tests=12`、`canceled=2`、`max_tests=4`，最终 `PROXY=HK 01`。覆盖 160×45、200×40、240×40、120×32、80×24、60×20、40×16、120×18，200 与 240 列均保持三列；验证标题间隔、上下 padding 点击选择与四行竖条、两成员和搜索后单成员保留列宽、引用入口、排序稳定、测速完成提示收起及连续滚动。已目视检查中文 200×40、240×40 的单卡及双卡、80×24 效果。PTY 使用内存后端，PNG 按实际 PTY 字符格与颜色重绘，不是原生终端截图，也不代表真实 Mihomo API 或远端节点测速。

证据保存在忽略目录 `.test-artifacts/proxies-card-spacing/`：`host-check-build.log`、`host-proxies-hover-race.log`、`hover-benchmark.log`、`navigation-fix.log`、`python-tests.log`、`linux-tests.log`、`linux-environment.txt`、`linux-cleanup.json`、`pty.log` 与 `pty/`。修复方向键回归前的完整测试及 Linux 失败记录独立保存在 `first-pass/`，早期 PTY 记录及脚本断言修正记录分别保存在 `pre-horizontal-fix/` 和 `script-*/`，最终源码与脚本已重新通过上述验证。本轮未访问真实节点或重跑 Mihomo/systemd/TUN E2E，也未尝试下载内核；Linux 实际运行平台为 arm64，未在 amd64 运行。

## Proxies 留白分组与展开信息精简（2026-11-04）

策略组之间留一行空白并去掉横向分隔线；组头显示最终节点、必要的「自动」标记和右对齐数量。展开后直接展示两行卡片，不重复当前选择与默认排序；非默认排序留在组头，引用卡片统一显示「策略组 · 最终节点」。测速进度只在实际有测试项时出现，完成或用户取消后保留两秒提示再收起，离页取消不延续提示。节点选择、独立引用入口、宽窄浏览和连续滚动范围沿用已有交互。

本轮实际通过：

- 最终源码的宿主 macOS/arm64 `make check build`（全部 Go 测试、vet 和产品构建），以及八项 Python 终端解析回归通过。最终 TUI 普通测试用时 22.053 秒。
- 本轮全包 `make race` 通过，TUI 用时 208.406 秒。最后一处排序焦点修复后，对最终源码另运行整个 `TestProxies` 系列的定向 race，通过，用时 15.353 秒；全包 race 与最后修复后的定向验证分别保留日志。
- `./scripts/verify-linux.sh lazyclash-e2e` 对最终源码构建 11 个包，在已有专用 Debian 12/arm64、systemd 252 VM 内实际执行全部九个可运行测试包，通过。普通用户 uid 501，user manager 为 running，Linger=yes；运行前后核对 `/tmp/lazyclash-linux.*`，没有本轮私有目录残留。
- 模型回归覆盖 160、80、40 列的组间留白不捕获选择、非默认排序与测速命中区、摘要精简但详情保留完整引用路径，以及完成和取消提示的到期、旧到期消息不影响新测速。最后补充鼠标事件回归：从非首组的排序入口恢复默认后，焦点与滚动位置仍返回该组，不跳到首组。既有多列导航、宽窄引用往返、自动组只读、选择确认、取消与迟到结果回归继续通过。
- 最终 `scripts/proxies-pty.py` 在真实 controlling PTY 完成中英文 × True Color、ANSI256、NO_COLOR 六组，每组记录 `selections=1`、`modes=3`、`tests=10`、`canceled=4`、`max_tests=4`，最终 `PROXY=HK 01`。覆盖 160×45、200×40、240×40、120×32、80×24、60×20、40×16、120×18，其中 200、240 列分别展示四列、五列卡片；继续验证连续滚动范围。新增检查确认测速完成提示自动收起后，卡片延迟结果与当前排序仍保留；已目视检查 200、160、80 列效果。PTY 使用明确的内存后端，PNG 按实际 PTY 字符格与颜色重绘，不是原生终端截图，也不表示真实 Mihomo API 或远端节点测速通过。
- `scripts/pty-smoke.py` 的显示断言同步为选中竖条与内置项 `—`，保留真实 API 回读和刷新 PID 断言。脚本语法、上述六组已捕获 PTY 字符屏幕及 51 个选择正反例的离线检查通过；这一步没有启动子 PTY、网络、Mihomo 或服务，不是重跑真实 E2E。修改脚本后八项 Python 回归再次通过。

本轮证据保存在忽略目录 `.test-artifacts/proxies-whitespace/`：`host-check-build.log`、`host-race.log`、`host-proxies-race-final.log`、`python-tests.log`、`linux-tests.log`、`linux-environment.txt`、`linux-cleanup.json`、`pty.log`、`pty-smoke-display-check.log` 和 `pty/`。最终焦点修复前的 check/build、Linux 与 PTY 记录另保存在 `first-pass/`。本轮未重跑真实 Mihomo/systemd 或 system scope/TUN 专项，也没有重新尝试官方内核下载；之前的真实运行与下载网络失败仍是独立历史记录，不能视为本轮源码的重新验收。Linux 实际运行平台仍为 arm64，未在 amd64 运行。

## Proxies 全宽布局与引用组就地浏览（2026-11-04）

代理页使用全部可用正文宽度，按实际空间和成员数量分配节点列数；卡片之间保留紧凑间隔，选中竖条与键盘焦点独立。宽屏模式与搜索同行，数量徽标右对齐，测速移入展开组标题；引用卡片提供独立入口。多列方向键先访问同排相邻成员，宽屏引用跳转保留组列表并将目标组标题定位到视口上部，返回恢复原搜索、焦点和滚动位置；窄屏继续采用两级浏览。成员连续滚动，可见范围保留在按键提示上方，不使用分页。

本轮实际通过：

- 最终源码的宿主 macOS/arm64 `make check build`（全部 Go 测试、vet 和产品构建）、全包 `make race`，以及八项 Python 终端解析回归。最终 TUI race 用时 209.219 秒，通过。
- `./scripts/verify-linux.sh lazyclash-e2e` 在已有专用 Debian 12/arm64、systemd 252 VM 内实际执行全部九个可运行测试包，通过。随后增加引用跳转锚点与切换等待期间的交互保护，最终源码另在同一 VM 重新执行整个 TUI 测试包，通过。两批日志分别保留，不将修复前的全包运行描述为最终源码的全包重跑。VM 普通用户 uid 501，user manager 为 running，Linger=yes；私有测试暂存目录已清理。
- 最终源码的模型回归覆盖三列、四列与不完整末行导航、少量成员铺满可用行、左右相邻成员优先、引用入口与选择互不混触、远处目标组定位和返回恢复、实时成员重排、模式切换、busy 期间禁用入口、右侧徽标与独立测速命中区，以及裁切到部分卡片时的可见范围和固定底部布局。
- 最终 `scripts/proxies-pty.py` 在真实 controlling PTY 完成中英文 × True Color、ANSI256、NO_COLOR 六组。每组实际记录 `selections=1`、`modes=3`、`tests=10`、`canceled=4`、`max_tests=4`，最终 `PROXY=HK 01`。覆盖独立引用入口与键盘往返、选择确认、自动组只读、排序稳定、取消与迟到结果、空组和负载均衡，以及 160×45、200×40、240×40、120×32、80×24、60×20、40×16、120×18 缩放；80×24 另以 PgDn 验证连续滚动后显示 `4–8 / 8`。该入口明确使用内存后端；PNG 按实际 PTY 字符格和颜色重绘，用于布局检查，不是原生终端截图，也不代表真实 Mihomo API 或远端节点网络测试通过。

真实网络验收未完成，以下三次尝试均保留失败状态：

1. 首次 `./scripts/e2e.sh lazyclash-e2e` 使用 direct 路线，通过 empty PTY 后，真实 download-network PTY 的官方版本查询报 `network connection`，未进入安装阶段。
2. 对同一官方版本地址进行独立 direct HEAD 查询返回 HTTP 200 后，沿同一路线进行一次完整 E2E 重试。此次通过 empty 与 download-network PTY、未安装的只读版本查询和 v1.19.32 pinned dry-run，但实际 release 文件下载在 `0/20809592` 字节时报 `network connection`，尚未部署内核或进入 Proxies。
3. 单独使用生产安装下载器，以明确的 environment 路线尝试获取官方 v1.19.33，供后续隔离的真实 Proxies 专项使用；release 文件连接探测同样报 `network connection`，未完成获取。既有 CONNECT observer 记录 `github=1`、`connected=1`，`rejected_api=0`、`other=0`、`upstream_failures=0`；这只证明经过明确选择的代理隧道，不能证明隧道后的 TLS 和下载已完成。全程保留 TLS 证书校验与生产下载大小限制，没有降低检查或在产品中增加路线回退。此次专项没有运行到真实 Proxies API/PTY。

两次完整尝试和单独获取尝试的清理均为 `resources released=1`、`exit=1`；没有遗留本轮专用服务，默认与 audit TCP/UDP 端口可重新绑定，VM 私有暂存目录已清理。本轮没有真实 Proxies API/PTY 运行通过的记录，也未重跑 system scope/TUN 专项；下方 2026-11-03 的完整 E2E 成功属于前一轮的独立历史证据。实际 Linux 运行平台仍为 arm64，未在 amd64 运行。

本轮脱敏证据位于忽略目录 `.test-artifacts/proxies-adaptive/`：`host-check-build.log`、`host-race.log`、`python-tests.log`、`linux-tests-pre-anchor.log`、`linux-tui-final.log`、`network-diagnostic.txt`，以及 `pty/`。两次完整尝试分别保存在 `first-attempt/`、`second-attempt/`，各自包含 E2E 日志、实际到达阶段的 PTY 记录和清理结果；`targeted-runtime/` 保存单独 environment 获取的生产下载日志、来源类别计数与清理记录。

## Proxies 分组与节点浏览重设计（2026-11-03）

代理页改为折叠组摘要与双列成员；窄屏使用组列表、成员列表两级浏览。选择确认与键盘焦点分别显示，自动策略组只供查看；搜索、排序、引用组往返、延迟测试与取消均保留稳定焦点和过期结果保护。引用组不复用核心的历史延迟，只显示绑定当前解析路径的本轮测试结果；叶子节点仍可使用核心历史。

本轮实际通过：

- 宿主 macOS/arm64 的 `make check`、`make build`、全包 `make race` 与完整 TUI/i18n race。最终引用组历史保护后重新通过 `make check build` 与 Proxies 定向 race；八项 Python 终端解析回归及变更脚本语法检查通过。
- `./scripts/verify-linux.sh lazyclash-e2e` 在已有专用 Debian 12/arm64、systemd 252 VM 内实际执行全部九个可运行测试包。最终产品提交另在 VM 内重跑整个 TUI 测试包，通过，包含引用组路径变化后旧历史失效的回归；私有暂存目录已清理。
- `scripts/proxies-pty.py` 在真实 controlling PTY 完成中英文 × True Color/ANSI256/NO_COLOR 六组，覆盖协议/UDP、双列键盘与鼠标选择、自动策略只读、组引用与搜索往返、排序、测试完成/取消/迟到结果、空组、负载均衡、模式切换，以及 160×45、120×32、80×24、60×20、40×16、120×18 缩放。该入口明确使用内存后端，调用报告与 ANSI/文本/PNG 位于 `.test-artifacts/proxies-redesign/pty/`；PNG 按实际 PTY 字符格与颜色重绘，不是原生终端截图，也不代表远端节点网络测试通过。
- `./scripts/e2e.sh lazyclash-e2e` 以 direct 下载方式完整通过真实 Mihomo/user systemd/PTY 验收。Proxies 使用真实内核的 DIRECT/REJECT，键盘和鼠标切换后均由 API 回读确认，`r` 刷新保持 PID；内置项显示 N/A。整轮还完成官方 v1.19.32 安装与 v1.19.33 升级、配置事务与回滚、规则、日志暂停/恢复、实时连接、端口修改及 SIGHUP/SIGKILL 恢复等既有场景。验证脚本同步新代理页交互与当前页面导航，日志停启状态改由实际服务 JSON 核对，同时保留捕获不可用、重连和新事件断言。

最终脱敏记录位于忽略目录 `.test-artifacts/proxies-redesign/`：`linux-tests.log`、`linux-tui-final.log`、`e2e.log`、`e2e-cleanup.txt` 及相关 `pty-*.txt`。完整 E2E 退出码为 0；随机专用 unit 已移除，默认与动态 TCP/UDP 监听均释放，清理记录为 `resources released=1`、`exit=0`。实际 Linux 运行平台为 arm64，未在 amd64 运行；本轮未重跑 system scope/TUN 专项，也不把内存后端延迟结果当作真实远端节点测速证据。

## systemd 属性查询与作用域诊断（2026-11-03）

管理器预检、服务名冲突检查和 linger 查询统一读取 `属性名=值`，移除旧版 systemctl/loginctl 不支持的 `--value`。可读的 `SystemState=degraded` 与 `running` 均表示管理器可访问；不要求清理全机失败服务。只有明确的 `LoadState=not-found` 才允许发布新 unit，查询失败、缺失属性、已有 vendor unit 或 masked unit 仍阻止安装。用户管理器失败保留会话与 `XDG_RUNTIME_DIR` 提示，系统管理器失败使用独立的中英文诊断。

核对了上游 systemd **v219** 的 [systemctl 属性选项与输出实现](https://github.com/systemd/systemd/blob/v219/src/systemctl/systemctl.c)、[Manager 的 SystemState 属性](https://github.com/systemd/systemd/blob/v219/src/core/dbus-manager.c) 和 [logind 用户的 Linger 属性](https://github.com/systemd/systemd/blob/v219/src/login/logind-user-dbus.c)。该版本支持所需属性及带名称的输出；systemctl 的多属性逗号列表也已存在。此核对不等同于在 v219 系统运行产品，也不代表当前生成的 unit、安全沙箱、capabilities 和完整 Mihomo 生命周期已适配 v219。

本轮实际通过：

- 宿主 `make check build`（全部 Go 测试、vet 和产品构建）、`go test -race ./internal/service ./internal/app ./internal/i18n`。
- 回归 fixture 在修改前复现 `--value` 导致的预检失败及 root 误报用户管理器；修改后覆盖 user/system 查询、running/degraded/starting 状态、带名属性解析、空/错属性、服务冲突、失败时不发布 unit、linger 的明确 yes/no、取消与错误链，以及中英文诊断。
- `./scripts/verify-linux.sh lazyclash-e2e` 在已有专用 Debian 12/arm64、systemd 252 VM 内实际执行全部可运行的 Linux Go 测试，通过。
- 显式启用 `LAZYCLASH_TEST_SYSTEMD=1`，分别以该 VM 的普通用户和 root 执行 `TestSystemdManagerIntegration`。真实 user/system 管理器预检、随机未占用服务名、未安装状态回读和 scope/linger 处理均通过；user 实际为 Linger=yes，system 不查询 linger。没有安装 unit、启停服务或改变 linger，测试二进制的私有暂存目录已清理。

证据保存在忽略目录 `.test-artifacts/systemd-properties/`：`before-fix.log`、`service-i18n.log`、`check-build.log`、`race.log`、`linux-tests.log`、`live-managers.log` 和最终 user/root 定向复验的 `linux-properties-final.log`；`upstream-v219/` 为只读获取的上述上游资源。普通测试默认跳过真实管理器检查；可在专用 Linux 测试机器上显式运行：

```sh
LAZYCLASH_TEST_SYSTEMD=1 go test ./internal/service -run '^TestSystemdManagerIntegration$' -count=1 -v
```

本轮未访问用户的服务器，没有真实 systemd 219 环境，也未重跑 Mihomo 安装/启动或 TUN 完整端到端测试。修复范围是已复现的命令选项、属性解析和作用域诊断，不能据此宣称整体兼容 systemd 219。

## master 合并验证（2026-11-03）

合并 `codex/service-scopes` 的四个提交，同时保留 master 的 API-free 下载实现及下载审计。修正两者的执行边界：安装用例把专用服务身份传入下载阶段，解压后的系统内核保持 root 所有、服务组只读和可执行，再以该非 root 身份运行版本检查；普通用户下载仍为 0700。

合并结果通过 `make check`、`make build`、`go test -race ./internal/app ./internal/mihomo`、八项 Python 回归及 `./scripts/verify-linux.sh lazyclash-e2e`。另在 Linux 以 root 实际执行八项身份、路径和文件权限测试，其中新增下载回归检查真实子进程 UID/GID、空附加组、最小环境、无法改写自身、最终文件归属及临时文件清理。`make package VERSION=dev` 重新生成两种 Linux 架构的归档并校验 SHA256SUMS。

用于重跑真实内核端到端的旧临时 Mihomo 文件已不存在；本轮获取官方 v1.19.33 测试文件时遇到 GitHub HTTPS TLS 连接错误，因此未重跑真实 Mihomo/systemd/TUN 完整端到端。下方两批实现各自的真实运行结果及限制分别保留，不能作为合并后重跑成功的记录。本轮 Linux 实测仍为 arm64，amd64 仅构建和归档验证。

## 双作用域、root TUN 与发行打包（2026-11-03）

本节记录服务 scope 分支的运行时验收结果；后续章节分别保留各批实现及验证范围。

本轮按首发范围实现运行时代码：root 使用独立 system service，普通用户各自使用 user service；`sudo lazyclash` 忽略原用户继承的实例环境。system 内核由专用非 root 账号运行，普通代理无网络 capabilities，明确授权 host TUN 后才授予 `CAP_NET_ADMIN CAP_NET_RAW`。不增加 daemon、提权 helper、普通用户 TUN 或旧安装兼容层。

实际通过的验证：

- macOS/arm64、Go 1.27.1：`make check`、完整 `make race`、`make build`、四项 Python 终端解析回归、Shell/Python 脚本语法及差异空白检查。
- `./scripts/verify-linux.sh lazyclash-e2e`：在已有专用 Debian 12/arm64、systemd 252 VM 内实际执行最终源码的全部可运行 Go 测试。另以 root 实际执行七项独立 scope 默认值、目录/文件归属、sandbox 路径、稳定清理身份和 Mihomo 降权回归；验证子进程 UID/GID 与补充组确实已下降。
- 第一批 scope 提交独立导出暂存源码，完成 `make check`、Linux 全包运行及真实 root/system、普通用户/user 的 proxy-only 验收；第二批 TUN 提交也从独立暂存树通过 check，避免依赖后续工作区文件。
- `make package VERSION=dev` 生成 Linux/amd64、Linux/arm64 归档与 SHA256SUMS，显式使用 amd64 v1 / arm64 v8.0。校验归档摘要和 ELF 架构，解包后的 arm64 产品用于下述完整实测；没有用 `go run` 或内存后端代替。
- root/system 与普通用户/user 实际安装、并发普通代理、TCP/UDP 端口冲突拒绝、独立数据/服务、root 核心非零 UID、普通代理 CapEff=0、`sudo` 继承用户环境不接管用户实例、安装后未自动启动及正常卸载。
- CLI 缺少 host 范围确认时拒绝启用 TUN；普通用户没有提权流程。已有外来 TUN 接口时拒绝启用；另一个 root 实例占用时错误包含占用实例，原服务不被停止。
- TUN 通过受控本地 HTTP CONNECT fixture 实际处理 `203.0.113.77:80` 流量，并将发往 `203.0.113.53:53` 的 DNS 查询劫持至受控 DNS fixture，验证响应与代理请求计数。TUN 期间专用内核只有 NET_ADMIN/NET_RAW，两种规则族、路由表和接口均核对。
- TUN 开启时重新应用 profile 保持策略；SIGKILL 内核后退出钩子清理，systemd 自动重启并再次达到真实 TUN 就绪；当前配置故意损坏时 Stop 报检查错误，但内核、接口、双栈规则/路由及 claim 仍可靠释放。关闭 TUN 后再次启动，网络 capabilities 归零；显式停止后由另一个 root 实例取得管理权。
- root 产品实际 controlling PTY 在 120×36、80×24 显示完整整机流量与 DNS 影响确认；默认 Enter 取消且网络不变。120×36 另实际确认开启 TUN，再经 CLI 关闭并核对资源释放。模型补充中英文 160×45、80×24、60×20、120×18、20×7，极小窗口无法完整阅读时禁止确认。

实测发现并修复了 iproute2 自定义路由表的字符串 JSON、设备消失后的 `iif_detached` 标记，以及 Mihomo 已创建网络设备但 TUN 栈尚未初始化完成的窗口。unit 就绪钩子与 app 就绪均需 API 确认 TUN 实际开启；单凭接口或 `systemd active` 不判定成功。清理使用独立受保护 instance-id，不依赖损坏的 current 配置；不删除无法确认归属的规则、路由或接口。

此 OrbStack VM 为所有 system service 注入会弱化 sandbox 的全局 drop-in，且 LXC generator 会在 daemon-reload 时重建它。测试 fixture 在专用 VM 临时保存这两份文件，结束后按原始 SHA256 恢复并 reload，没有重启其他服务。产品仍拒绝额外 drop-in，没有为测试环境放宽 unit 所有权或权限校验。各轮创建的专用 unit、账号、安装目录、网络 fixture 和 TUN 管理记录已清理。

本轮也显式执行既有 `./scripts/e2e.sh lazyclash-e2e`；默认 9097/7897 端口被该 VM 其他已有 Mihomo 实例占用，脚本按预期在资源创建前退出，没有停止已有进程。完整运行验收由新入口使用独立动态端口完成；本轮不将旧入口报告为通过。Mihomo 使用明确选择的本地 v1.19.33 可执行文件副本，不读取旧安装的订阅或凭据，也不把这次本地安装验收描述为官方下载安装链路验证。

入口：

```sh
make package VERSION=dev
# 解包对应 VM 架构的归档后；第三个参数是 VM 内明确选择的 Mihomo 可执行文件
./scripts/service-scopes-e2e.sh VM /absolute/packaged/lazyclash /absolute/vm/mihomo
./scripts/service-scopes-e2e.sh VM /absolute/packaged/lazyclash /absolute/vm/mihomo --proxy-only
./scripts/service-scopes-e2e.sh VM /absolute/packaged/lazyclash /absolute/vm/mihomo --ui-tun-only
```

脱敏证据位于忽略目录 `.test-artifacts/`：`scopes-check.log`、`scopes-race.log`、`scopes-linux.log`、`scopes-root-tests.log`、`package-verify.log`、`scopes-index-check.log`、`scopes-index-linux.log`、`tun-index-check.log`、`service-scopes-e2e.log`、`service-scopes-proxy-e2e.log`、`service-scopes-ui-e2e.log` 与 `pty-root-tun-{120x36,80x24}.txt`。

实际运行平台为 Linux/arm64；amd64 完成打包构建与归档验证，尚未在 amd64 机器运行。本轮没有重启 VM、注销最后一个真实 SSH 会话、同时运行 Alice/Bob 两个普通 UID，也未完成 IPv6 端到端流量测试；双栈规则/路由核对不等同于这些场景通过。自动交接、UID 流量筛选、普通用户提权与系统 resolver 改写不在首发范围。


普通构建/单元测试不会调用 OrbStack、安装服务或修改系统配置。以下三类运行验证均为显式入口，不由 `go test` 自动触发。

## 移除 GitHub Release API 依赖（2026-11-03）

安装、重装、指定版本、升级和下载方式连接测试共用 API-free 资源解析：最新版本来自既有 `version.txt` 检查，稳定标签与 CPU 能力规则生成固定的官方 Release 文件地址。最多读取 4 KiB 探测候选，只有 HTTP 404/410 会尝试兼容构建；所有请求遵循用户所选的 direct/environment/accelerated 路线。没有访问 `api.github.com` 的生产回退。

当前校验模型为响应状态与长度、64 MiB 压缩包上限、128 MiB 解压文件上限、完整 gzip/CRC、0700 权限与同步、执行 `-v` 精确版本，以及应用层配置验证、事务和回滚。HTTPS 证书验证保持开启；HTTP 加速前缀没有该段 TLS 保护。不存在上游预期摘要或独立签名验证，本地安装记录摘要用于后续变化和恢复身份检测。下方 2026-11-02 及之前的摘要/API 记录描述当时实现，不能视为当前校验承诺。

本轮已实际验证：

- 宿主 macOS/arm64：最终源码的 `make check`（全包测试及 vet）、全包 `make race`、`make build` 通过。独立导出的实现暂存树另通过 `go test -mod=readonly ./...`，不依赖未暂存的验证脚本。
- HTTP fixture 覆盖稳定版本文本与固定标签资源链、amd64 兼容候选、仅 404/410 降级、有限 Range/gzip 头/响应长度、未知总量、完整 gzip 损坏与截断、精确执行版本、取消和失败清理。CLI 实际使用生产 Resolver/下载器，以本地 HTTP 和 gzip 可执行文件 fixture 验证 latest dry-run 不完整下载，指定版本只安装一次且服务保持停止；应用层保留配置、事务和回滚回归。
- `scripts/verify-linux.sh lazyclash-e2e` 在已有专用 Debian 12/arm64 VM 内实际执行全部可运行的 Linux Go 测试，通过；不是仅交叉编译。普通 uid 501，systemd 用户 manager running，Linger=yes。
- `scripts/onboarding-pty.py --test-binary` 在真实 controlling PTY 完成中英文 × 120×32、60×20 × 更多选项/成功共八组，核对新连接测试名称、诚实的校验说明及成功后 `starts=0`。使用明确启用的内存后端；PNG 是实际 PTY 字符格与颜色重绘，不是 Ghostty 原生截图，也不替代真实下载安装验证。
- Python 八项回归、全部 Python 脚本语法、E2E Shell 语法及差异空白检查通过。新增 CONNECT observer 的本地协议测试验证不改写隧道负载、上游认证、API 拒绝、失败无回退、错误脱敏及关闭后的端口释放。

真实网络验收使用同一显式 environment 上游，由仅记录类别的 CONNECT observer 串联，保留端到端 TLS。首次完整 E2E 尝试已通过实际产品 empty/TUI 连接测试、未安装只读检查、指定版本 dry-run、官方 v1.19.32 下载与安装、运行中手动换为 v1.19.33、同版本复用与重装、旧版运行时只读检查；手动换版保持旧 PID、实际 API 版本和配置。所有已执行远程阶段的审计均为 GitHub API 尝试零。

`./scripts/e2e.sh lazyclash-e2e --download-method environment` 三次均未整轮通过：分别在确认升级的版本文本查询、指定版本 dry-run 的文件探测、TUI 连接测试的文件探测遇到网络/TLS 中断。无 observer 的同一路线只读对照也复现 `SSLZeroReturnError`，不能将其归因为 GitHub API 限流或据此声称整套生命周期 E2E 已通过。没有自动重试、切换路线或忽略失败。首轮清理曾因 observer 的 TIME_WAIT 被误判为监听残留而报失败，修正其监听复用设置后，本地协议测试和后两轮清理均通过；首轮已另行核验自有 unit、进程和端口全部释放。

随后沿同一路线定向执行真实安装、启动、只读检查与确认升级。四阶段均首次成功，原始退出码保存在 `targeted-upgrade/attempts.jsonl`。检查保持旧 PID；确认升级由官方 v1.19.32 升至 v1.19.33，实际 PID 改变，安装版本与实际 API 运行版本一致，配置摘要不变，`core-pending.json` 已清除。运行会话中断后恢复检查现有实例并完成清理，没有重新下载或重新执行升级。审计共 12 个官方 CONNECT 隧道，API/其他目标/上游 CONNECT 失败均为零。补验及清理记录明确区分于原始四阶段执行：专用 unit 为 not-found、自有进程归零、默认端口和 observer 端口均可绑定，`resources released=1`、`exit=0`。

证据位于忽略目录 `.test-artifacts/api-free/`：`check.log`、`race.log`、`build.log`、`staged-code-test.log`、`staged-script-test.log`、`linux-tests.log` 和 `pty/20261103-110314-254fab/`；失败整轮保留在 `first-attempt/`、`second-attempt/` 与 `e2e-run.log`，路线对照为 `network-diagnostics.jsonl`，成功定向升级及恢复清理证据在 `targeted-upgrade/`。实测平台仍为 macOS/arm64 与专用 Debian/arm64；没有扩大 Linux/amd64、其他发行版或真实掉电恢复的运行验证范围。

## 轻量卡片与侧栏布局（2026-11-02）

概览保留轻量卡片：内核、路由模式、配置、代理组形成主区域，流量统计继续通栏展示，环境及已安装内核的信息仍为独立卡片。TUN 和系统代理说明收进环境，跳过安装后仅有一个普通安装入口；管理配置直接进入配置页。首次安装正文上限为 96 列并与完整页头左边界对齐。配置卡片减少重复元数据，摘要明确区分自定义数量与内置数量。侧栏宽 20 列，最终按反馈恢复标签本身居中，焦点箭头及低色当前页圆点独立占位，不挤偏文字。

本轮实际验证：

- 宿主 macOS/arm64：概览基线的 `make check`、全包 `make race`、`make build` 通过；删除未引用翻译键后另通过 i18n 测试。最终居中侧栏重新通过 `make check`、`make build` 及 Sidebar/MarianaSidebar/DashboardSidebar 定向 race。Python 四项 VT 解析回归、变更脚本语法及差异空白检查通过。
- 模型覆盖中英文、单列/双列、首次安装/跳过/已安装、按钮命中区与滚动裁切、稳定卡片 ID、环境焦点保持及显式进入/激活内核管理。安装区覆盖 216×55 至 20×7，断言正文限宽不缩短页头分隔线。
- 实际产品安装/概览 PTY 完成中英文 × 216×55、160×45、80×24 六组。首次安装区实际宽度分别为 96、96、76 列；验证稍后设置、唯一普通安装按钮、管理配置直达配置页且无导入框、返回时保留会话跳过，以及窄屏滚动到流量和环境卡片。
- 产品 `profiles-pty.py` 的 loopback HTTP fixture 完整通过创建、刷新、菜单、缩放、删除与退出重开持久化，HTTP 请求计数为 14。`i18n-pty.py` 通过语言切换、重开持久化、中文鼠标命中、帮助、网络草稿及 120×40 ↔ 80×24 缩放。
- `scripts/verify-linux.sh lazyclash-e2e` 在已有专用 Debian/arm64 VM 内实际运行全部可运行的 Go 测试包，通过；最终居中侧栏也重新通过同一入口。Linux 产品 `theme-pty.py` 在 True Color、ANSI256、NO_COLOR 下均通过 160×45、120×32、80×24、60×20、120×18，覆盖焦点、通知、网络草稿及缩放；私有暂存目录已清理。
- 侧栏缩至 20 列后，Logo 点击与进场 PTY 分别通过 160×45、120×24、100×20，保持字标坐标及动画时序；另验证 80×24 启动后扩大不补播。
- 最终居中侧栏的产品 PTY 通过中英文 × True Color/ANSI256/NO_COLOR 六组，每组包含 160×45、100×20、80×24 弹出菜单，逐格核对标签中心及上下切页后的坐标。最终中文 160×45、80×24 另复验安装/跳过/管理配置/返回链路并检查 PNG；模型补充 ANSI16 与窄至 4 列时的装饰裁切及边框保持。

记录在忽略目录 `.test-artifacts/light-cards/`、`.test-artifacts/layout-profiles-pty/`、`.test-artifacts/sidebar-layout/` 及最终居中的 `.test-artifacts/sidebar-centered/`。PNG 为实际 PTY 字符格重绘或 Go View 模型预览，不是原生 Ghostty 截图。PTY 使用隔离的未安装目录；本轮未重跑真实 Mihomo/systemd 生命周期 E2E，需明确核心路径的集成测试仍按条件跳过。

## 紧凑色块按钮（2026-11-02）

普通页面、页头、概览、安装区、向导、配置卡片与表单、帮助及通知共用按钮渲染。主操作、当前选中、焦点、危险确认、禁用和执行中使用独立表现；固定两列焦点位置，颜色能力切换不改变按钮宽度。配置删除默认取消，仍需名称匹配与明确确认。页头的全部更新在最后一个可更新配置消失后会修复焦点，旧动作也不能启动任务。

本轮实际验证：

- 宿主 macOS/arm64：最终 `make check`、`make build` 通过；全包 `make race` 通过，随后页头禁用保护的最终改动另通过 Button/HeaderButton/ProfilesHeader 的定向 race。Python 四项 VT 解析回归、全部 Python 脚本语法与差异空白检查通过。
- 模型回归覆盖中英文、True Color/ANSI256/ANSI16/无色、焦点与悬停的标签和命中区不移动、通知控件不重叠、忙碌防重复与取消清理禁用、配置删除默认取消及名称校验。删除按钮尺寸覆盖 120×32 至 24×7，其他控件保留既有极小窗口回归。
- 安装引导实际 controlling PTY 完成中英文 × True Color/ANSI256/NO_COLOR × 160×45、80×24、60×20、120×18 × 取消、成功、查询重试、更多选项共 96 组；内核更新另完成中英文 × 三种颜色能力共 6 组，每组包含 160×45、120×32、80×24、60×20、120×18、40×16 缩放。明确启用内存后端，核对调用计数、取消清理和成功后未启动，不实际安装内核或服务。
- 另在实际 PTY 完成 24 组中英文按钮外观检查，逐格验证主按钮 `#5c99d6` 底色、`#1d2227` 文字、加粗、橙色 `#f9ae58` 焦点，以及 Tab/Shift+Tab、悬停、256 色与无色边界的固定位置。PNG 按 PTY 字符格重绘，不是 Ghostty 原生截图。
- 产品 `profiles-pty.py` 的 loopback HTTP fixture 完整通过创建、刷新、菜单、持久化、缩放和四种删除确认场景；请求计数为 14。产品 `theme-pty.py` 在宿主和 Linux/arm64 各完成三种颜色能力 × 五种尺寸，覆盖通知、焦点、网络草稿和缩放。
- 产品 `i18n-pty.py` 通过中英文切换、重开后语言持久化、中文鼠标命中、帮助、网络表单及缩放；脚本先显式取消首次只读版本查询，再操作语言按钮，避免在忙碌期间点击禁用按钮。
- `scripts/verify-linux.sh lazyclash-e2e` 在已有专用 Debian/arm64 VM 内实际执行全部可运行的 Linux Go 测试，通过。预检为普通 uid 501、systemd 用户 manager running、Linger=yes；私有 PTY 暂存目录已清理，没有修改 VM 配置。

记录位于忽略目录 `.test-artifacts/buttons/`：宿主检查及 race 日志、`linux-tests.log`、`theme-pty/`、`linux-pty/`、`profiles-pty/` 和 `wizard/`。本轮没有重跑真实 Mihomo/systemd 生命周期 E2E；需显式实际核心路径的集成测试仍按条件跳过，安装进度和成功场景来自内存后端。

## 概览内安装与统一下载方式（2026-11-02）

本节记录当时实现；下载与校验行为已由上方 2026-11-03 的 API-free 实现替代。下方同日的首次安装和单页安装记录保留其当时行为与验证结果。概览直接显示安装区，默认只读检查稳定版本；明确点击下载并安装后才解析资产、预检及安装，不再打开初装弹窗或要求第二次确认。下载方式统一为直连、使用环境代理、GitHub 加速，当时版本文本、发布 API、安装包探测和下载遵循同一设置。该轮没有移除安装阶段对 GitHub API 预期 SHA256 的依赖。

本轮已实际验证：

- 宿主 macOS/arm64 的全包 `make check`、`make race` 与构建通过；包含查询取消与迟到结果、单次安装链、失败重试、预检阻断、取消等待清理、明确启动、输入焦点和极小窗口回归。
- `scripts/verify-linux.sh lazyclash-e2e` 在已有专用 Debian/arm64 VM 中实际执行全部 Linux 测试包，通过。网络 fixture 验证 version.txt → 发布元数据 → Range 探测 → 完整 SHA256 下载的统一加速地址，没有静默直连回退。旧偏好迁移和拒绝不支持配置时保留原文件也有回归。
- `scripts/onboarding-pty.py --test-binary` 在宿主真实 controlling PTY 完成中英文 × 三种颜色能力 × 120×32、80×24、60×20 的 18 组取消场景；成功、查询失败重试、更多选项各完成中英文 × 三种尺寸，共 18 组。每组核对检查、解析、预检、安装调用次数，成功页明确验证 `starts=0`。
- Linux/arm64 实际 controlling PTY 完成取消、成功、更多选项 × 中英文 × 三种尺寸，共 18 组；临时目录已清理。`core-update-pty.py` 另完成中英文 × 三种颜色能力的六组更新场景，包括 120×32、80×24、60×20、40×16 缩放。
- 实际产品 `theme-pty.py` 完成三种颜色能力各五种尺寸；`i18n-pty.py` 完成语言切换、偏好持久化、中文鼠标命中、帮助、下载方式表单及缩放。Python 四项 VT 解析回归、全部 Python 脚本语法、E2E Shell 语法与差异空白检查通过。
- 收尾复核修正失败页展开更多选项的重复焦点，以及后台查询失败后从导航返回正文时恢复到禁用安装按钮的问题；实际 `Update` 按键回归验证可达选项及显式重试。最终源码重新完成全包 check/race、Linux 全包测试与构建，独立导出的实现暂存树通过 `go test -mod=readonly ./...`。日志分别为 `.test-artifacts/inline-check-final.log`、`inline-race-final.log`、`inline-install-linux-final.log` 与 `inline-staged-implementation-test.log`。

最终实际执行 `./scripts/e2e.sh lazyclash-e2e --download-method environment`：冲突预检及真实产品 `empty` PTY 通过，包括安装前导入、下载方式草稿、24×8 缩放、本地长路径输入、Esc/SIGTERM 取消和清理。随后官方固定版本 Release API 返回 HTTP 403，尚未下载内核，本轮真实安装、启动及后续 systemd 生命周期未完成。清理确认 `resources released=1`、`exit=1`。记录为 `.test-artifacts/inline-e2e-after-pty-sync.log` 和 `.test-artifacts/cleanup.txt`。

完整前置操作后的长路径输入暴露了验证脚本读取旧增量帧的问题：脚本连续发 Tab 时仍在消费输入期间积压的画面。`pty-smoke.py` 现在先等完整路径，再等同步渲染帧完成后判断每次焦点，保留准确的安装按钮断言。独立 Linux 实际产品 `empty` 也完整通过，记录为 `.test-artifacts/inline-install-pty/empty-real-final.txt`。

主要证据位于忽略的 `.test-artifacts/inline-install-pty/`：`final-matrix/20261102-170431-f9df1e`、`final-scenarios/20261102-170632-6e2b08`、`linux/evidence/20261102-171358-437da5`、`core-update/`、`theme-final/` 与 `i18n-final/`。稳定展示图为 `.test-artifacts/inline-install-preview-{initial,download,success,network,compact}.png`，已按 Linux 实际 PTY 字符格和颜色重绘并人工查看。

安装与升级 PTY 使用明确启用的内存后端 fixture；它们验证产品状态机和终端交互，不下载或执行真实 Mihomo，也不创建 systemd 服务。PNG 不是原生 Ghostty 截图，不以其代替真实下载安装或服务生命周期验证。

## Mihomo 版本检查与升级（2026-11-02）

本轮实现与边界见 [内核版本管理](core-updates.md)。已实际运行：

- 宿主 macOS/arm64：`make check`（全部 Go 测试与 vet）、`make race`、`make build`、四项 Python 终端解析测试及 `git diff --check` 通过。最终界面紧凑布局及诊断调整后再次运行全包 check/build，并对 app、CLI、TUI、service、store 的更新/恢复/锁相关用例运行 race，通过。
- `./scripts/verify-linux.sh lazyclash-e2e` 在现有专用 Debian 12/arm64 VM 内实际执行全部包测试，两次均通过，最终记录位于忽略的 `.test-artifacts/core-update-linux-run.log`。包括正式版比较、Alpha/未知格式、未安装/不可执行、HTTP/超时/无效响应、损坏下载、配置与版本验证失败、取消、重启/API就绪失败、回滚失败保留材料、中断边界、Stop 优先、systemd start-limit 清理、外部状态变化及并发升级。
- `scripts/core-update-pty.py` 使用 opt-in TUI 测试二进制，在真实 controlling PTY 内验证中英文 Manage 打开不查询、一次手动检查、版本审阅、一次明确确认升级、Esc 等待模拟恢复以及缩放；各自调用报告为 `checks=1, upgrades=1`。测试尺寸 120×32、80×24、60×20、40×16；40×16 初始屏同时可见本地/目标版本、状态和重启提示。记录位于 `.test-artifacts/core-update-20261102/pty-final/`。此 PTY 使用 fake backend，无真实网络、内核文件或系统服务，不能当作真实升级证据。
- 同目录 `previews/` 保存 24 组中英文检查/进度/结果的 ANSI 与 PNG（四种尺寸）；PNG 是模型终端渲染预览，已人工查看，非原生终端截图。
- 构建后的实际 CLI 经显式 environment 代理成功查询 stable `v1.19.33`、Alpha `alpha-69c1631`。两次以不存在的数据目录调用 `install check`，查询后均确认目录不存在；没有创建锁、下载内核或启动服务。

真实完整 E2E **本轮未通过**：显式执行 `./scripts/e2e.sh lazyclash-e2e --proxy-mode environment` 与无代理版本，均在第一个固定版本安装的官方 Releases API 查询返回 HTTP 403（permission denied or rate limit），尚未下载内核。两次均完成冲突预检和 empty PTY；清理确认 `resources released=1`，无专用 unit、进程或监听残留。产品没有绕过摘要验证；同一网络的 `version.txt` 查询可以成功。

E2E 脚本已新增旧版实际运行时只读检查保持 PID、确认升级改变 PID/实际版本且配置不变的断言，但因上述限流尚未执行到该场景。真实新内核启动失败、start-limit 后旧版本恢复尚无本轮 systemd 实测证据，仅有业务及服务 fixture 测试。未验证真实掉电持久性、Linux/amd64 CPU 或其他发行版；不能由 Linux/arm64 单元执行和文件同步顺序推断这些环境已通过。

## 新建配置表单（2026-11-02）

本轮第二个按钮使用 New profile / 新建配置，统一创建远程 URL 或本地文件配置，并接受可选显示名称、描述。已验证：

- 宿主 macOS/arm64：全包 `go test ./...`、`go vet ./...`、构建，以及新增 HTTPS 创建/取消/失败原子性、描述清空业务测试通过。TLS 使用本地 fixture 的受信客户端，不关闭产品证书校验。
- `./scripts/verify-linux.sh lazyclash-e2e` 在现有专用 Debian 12/arm64 VM 内实际运行全部测试二进制通过，包含新增配置创建业务测试和表单模型测试。
- `scripts/profiles-pty.py` 通过真实 controlling PTY 验证本地路径匹配/Tab 补全、已完成路径到创建按钮的焦点切换、远程名称与描述、忙碌期间防重复提交、一次下载、保留来源更新、退出重开元数据持久化，以及现有卡片菜单和命名回归。
- 表单模型覆盖 120×30、80×24、60×20、40×16、40×14，操作按钮命中区与错误保持可见。中英文实际 PTY 屏幕另检查 120×32、80×24、60×20、40×16、40×14，保存屏幕文字及按 VT 单元格重绘的 PNG；PNG 为终端状态预览，不是原生终端应用截图。
- Python 终端屏幕解析测试通过。脱敏结果位于忽略的 `.test-artifacts/profile-create-20261102-final/`，表单预览在 `.test-artifacts/profile-create-20261102/previews/`。

本轮 PTY 使用临时未安装目录和 loopback HTTP fixture，不安装或启动内核；没有重跑真实 Mihomo/systemd 的完整 E2E，也不把测试中的假服务视为真实服务验证。

分批提交复核：每个代码批次均单独导出 Git 暂存树，以 `go test -mod=readonly ./...` 验证其不依赖后续未提交文件；完整代码树另通过 vet 与构建。主题 PTY 已按当前首次引导、导航层级和通知行为更新，并在 Truecolor、256 色、NO_COLOR 的 160×45、120×32、80×24、60×20、120×18 下通过，结果位于 `.test-artifacts/commit-theme-20261102/`。

`scripts/i18n-pty.py` 同时通过实际语言切换、退出重开后的偏好持久化、中文鼠标命中、帮助、网络表单和缩放检查，记录在 `.test-artifacts/commit-i18n-20261102/`；Python 屏幕解析单元测试、全部 Python 脚本语法及 E2E Shell 语法检查通过。

## Mihomo 本机 Unix 控制（2026-12-02）

在 Debian/arm64 上对照 Mihomo v1.19.33。传输测试对同一个内核交替请求 `GET /version`，每种方式预热 300 次并记录 4,000 个样本。产品测试使用同一版本内核与独立 systemd 用户实例，交替运行改前 `f5f63ad` 及改后的 `lazyclash status --json`，每版预热 12 次并记录 120 个样本。

| 测量 | p50 改前 → 改后 | p95 改前 → 改后 |
| --- | ---: | ---: |
| 新建连接请求 `/version` | 50.92 → 41.63 µs，下降 18.2% | 83.08 → 69.21 µs，下降 16.7% |
| 复用连接请求 `/version` | 29.75 → 28.25 µs，下降 5.0% | 36.08 → 34.00 µs，下降 5.8% |
| CLI `status --json` | 39.672 → 38.504 ms，下降 2.9% | 49.340 → 46.616 ms，下降 5.5% |

默认每实例占用的 TCP 控制监听从 1 个降为 0 个，Unix socket 父目录为 `0700`。在相同主机的另一 UID 下，旧 TCP 监听可达并返回 HTTP 401，新 socket 在连接阶段返回 `EACCES`。独立 Mihomo 的流量、内存、连接和日志 WebSocket 各维持一次握手。表中为本机控制调用延迟。[传输测试数据](../.test-artifacts/control-socket-comparison/benchmark.json) · [CLI 测试数据](../.test-artifacts/control-socket-comparison/product-benchmark.json)

Debian/arm64 上的打包版双作用域验收覆盖两个实例同时运行和卸载、外部 TCP 端口占用后的配置与 GeoData 回滚、SIGKILL 后的事务恢复，以及 root TUI 授权、启用、关闭实际 TUN 并清理网络资源。TUI 外部控制弹窗在中英文真实 PTY 的 160×45 和 40×24 下验证了只读路径、停用和重新启用 HTTP。[双作用域验收](../.test-artifacts/control-socket-comparison/scope/service-scopes-e2e.log) · [回滚与恢复](../.test-artifacts/control-socket-comparison/geodata/service-scopes-e2e.log) · [TUN 验收](../.test-artifacts/control-socket-comparison/tun/service-scopes-e2e.log) · [宽屏](../.test-artifacts/ipc-settings-pty/targeted/zh-Hans/external-control-160x45.png) · [窄屏](../.test-artifacts/ipc-settings-pty/targeted/zh-Hans/external-control-40x24.png)

真实 systemd 用户服务验收通过配置热重载、代理切换、规则、连接和日志页面重连、TCP/UDP 冲突检查、外部 HTTP 密钥校验和关停，以及显式重启与内核意外退出后的连接恢复。运行期间换用或关闭外部端口后，CLI/TUI 继续使用同一个 Unix 路径。[用户服务验收](../.test-artifacts/control-socket-comparison/user-local/e2e.log)

### Unix 连接复用与进程重启复核

Clash Verge Rev 在 Unix 上配置 `external-controller-unix`，流量视图使用 Mihomo 的 WebSocket 订阅。FlClash 的桌面端实现了自己的 JSON RPC 客户端和配套 Go 服务端。lazyclash 通过 systemd 直接启动官方 Mihomo，采用它公开的 Unix 控制接口即可同时支持命令和订阅。[Clash Verge Rev 控制配置](https://github.com/clash-verge-rev/clash-verge-rev/blob/c83f7ad529c7c9cb3d2d54a0955ef8c1b22a411b/src-tauri/src/config/clash.rs#L84-L88) · [流量订阅](https://github.com/clash-verge-rev/clash-verge-rev/blob/c83f7ad529c7c9cb3d2d54a0955ef8c1b22a411b/src/hooks/use-traffic-data.ts#L35-L39) · [FlClash RPC 客户端](https://github.com/chen08209/FlClash/blob/7fd417fb9a9a277c6a9339a8ac87f907df7c25f7/lib/core/desktop/rpc_client.dart#L81-L103) · [Go 服务端](https://github.com/chen08209/FlClash/blob/7fd417fb9a9a277c6a9339a8ac87f907df7c25f7/core/server.go#L171-L214)

以已使用 Unix socket 的 `72ada46` 为基线。状态快照现在按操作复用 HTTP 连接。下表第一、二行使用 Apple M4 Pro 上的本机 HTTP fixture，顺序执行四次轻量 GET。耗时取五轮 Go benchmark 各自平均值的中位数，计入建连和关闭，无 systemd 查询及对端 PID 校验。完整 CLI 对照在 Debian/arm64 的同一个 systemd 用户服务、同一个 Mihomo v1.19.33 进程上交替运行，两版各预热 20 次、记录 400 次。[传输基准](../.test-artifacts/astra-ipc-comparison/unix-read-benchmark.txt) · [CLI 对照](../.test-artifacts/astra-ipc-comparison/status-benchmark.json)

| 测量 | 每次重新拨号 | 操作内复用 | 变化 |
| --- | ---: | ---: | ---: |
| 四次连续 GET 的 Unix 拨号数 | 4 | 1 | 减少 75% |
| 四次连续 GET 总耗时 | 218.853 µs | 122.521 µs | 减少 44.0% |
| 完整 `status --json` p50 | 39.918 ms | 39.947 ms | 增加 0.029 ms |
| 完整 `status --json` p95 | 44.830 ms | 44.922 ms | 增加 0.092 ms |

同一对运行中新版减旧版的耗时差中位数为 +0.157 ms。以连续十对为一块重采样，95% 区间为 −0.201 至 +0.446 ms。此次观察能确认拨号次数和轻量读取成本下降，完整 CLI 耗时变化未超出测量波动。

进程重启回归覆盖 PID 复用后丢弃旧指标，以及 provider 发现期间重启后取消发送更新。Linux socket 预检覆盖 systemd 处于 `activating` 且主进程已经监听、对端 PID 不匹配及调用取消三种情况。断线重拨会重新核对对端，快照结束时关闭空闲连接。打包版在独立用户及系统实例上通过私有 socket、外部 UID 拒绝、显式启用与关闭真实 TUN 及资源清理验收。[双作用域](../.test-artifacts/astra-ipc-comparison/scopes-proxy/service-scopes-e2e.log) · [TUN](../.test-artifacts/astra-ipc-comparison/scopes-tun/service-scopes-e2e.log)

`make check build`、Debian/arm64 全包测试以及连接复用、PID 复用与 provider 异步操作的定向竞态测试通过。最终版在普通用户的真实 systemd 服务上验证了配置热重载、规则和日志页面、实时指标、端口切换、显式重启及内核异常退出后的恢复。使用 VM 中已有的 Mihomo v1.19.33 进行离线安装。[Linux 测试](../.test-artifacts/astra-ipc-comparison/verify-linux-summary.json) · [普通用户 PTY 验收](../.test-artifacts/astra-ipc-comparison/user-local/e2e.log) · [清理记录](../.test-artifacts/astra-ipc-comparison/user-local/cleanup.txt)

## 1. 单元、HTTP fixture、模型与静态检查（macOS 或 Linux）

```sh
make check
make race
make build
python3 -m unittest discover -s scripts -p 'test_*.py'
```

覆盖原子写和锁取消、下载校验及失败清理、控制 API HTTP fixture、配置生成、服务归属和命令失败、安装与应用回滚、恢复日志和用户修改保护。TUI 模型测试独立验证异步操作、取消、过期结果与显示状态；模型测试不等于真实终端验证。

## 2. Linux VM 内的测试

先检查已安装的 OrbStack，不创建或启动未知环境：

```sh
orb list
VM=你的专用测试虚拟机
orb -m "$VM" sh -c 'id; uname -m; ps -p 1 -o comm=; systemctl --user is-system-running; loginctl show-user "$(id -un)" -p Linger -p RuntimePath'
./scripts/verify-linux.sh "$VM"
```

要求普通用户、systemd 用户会话、Python 3。脚本根据 VM 实际架构，在宿主编译 Linux 测试二进制，复制至 Linux 的 `mktemp` 目录后**逐包执行**，不依赖 VM 内 Go 的版本。它并非仅交叉编译检查。使用 `CGO_ENABLED=0`，Linux 此入口不声称运行 race；race 单独在宿主运行。

## 3. 真实终端 PTY

`scripts/pty-smoke.py` 使用 Python 标准库 `pty.fork` 创建有 controlling terminal 的进程，发送按键、改变窗口大小并检查渲染和退出。它不调用模型的 `Update` 方法来模拟终端。

```sh
python3 scripts/pty-smoke.py --help
```

`empty` 模式仅操作专用的未安装数据目录，检查订阅页的安装引导、导入快捷键的安装门槛、概览内安装区、下载方式草稿的编辑与放弃、宽窄布局、安装阶段取消和 SIGTERM。`download-network` 模式按明确选择的 direct/environment 方式，在未安装实例中真实查询版本和探测安装包，再放弃草稿，断言没有创建安装或服务。`install-local` 模式通过 TUI 内联安装明确的本地 Mihomo 二进制并确认未启动服务；`installed` 模式使用已启动的专用服务，以鼠标和键盘切换 PROXY 节点，并通过实际 API 回读确认。`runtime` 模式使用专用流量连接，验证实时卡片、按 UUID 搜索/详情/确认关闭、缩放和停止/启动后的自动恢复。`runtime-settings` 模式验证端口输入、取消草稿、占用后的纠正、确认重启、宽窄切换及各控制 API 页面的重新连接。完整的目录、服务、前置检查和清理由下一入口安排，建议通过它执行全部模式。

## 4. 真实 Mihomo + systemd 端到端

```sh
./scripts/e2e.sh "$VM"
# 若明确使用该 VM 已有的标准代理环境变量：
./scripts/e2e.sh "$VM" --download-method environment
```

此脚本显式修改所选 Linux VM 中的**临时资源**：

- 动态检测 CPU 架构、普通用户与用户 systemd，不硬编码用户名或工程目录。
- 使用 `mktemp` 数据目录和随机 `lazyclash-e2e-*` unit。运行前检查同名 unit 与默认 `7897` 代理端口，冲突即失败并保留已有资源。
- 显式 environment 模式将已有 HTTP(S) `HTTPS_PROXY` 作为上游，为本轮进程设置临时本地 CONNECT observer；不解密 TLS，只记录目标类别与隧道计数，并拒绝 `api.github.com`。每个远程阶段断言经过该路线且 API 尝试为零。此验证工具不支持 SOCKS 上游；产品本身的环境代理支持范围不变。direct 模式不产生同等的 observer 审计证据。
- 由产品按明确标签与设备规则下载官方 Mihomo **v1.19.32** 和 **v1.19.33**，验证 HTTP 响应、大小限制、gzip 完整性与精确可执行版本；不查询 GitHub Release API 或校验上游预期摘要。另建独立 unit，经 TUI 本地安装和 CLI `--bin` 验证。
- 未安装时真实执行 TUI 连接测试、`install check` 和指定版本 dry-run，检查无安装或 unit；旧版运行时的只读检查保持 PID，确认升级后核对新 PID、已安装与运行版本、配置不变及 journal 清理。
- 验证真实默认配置、Unix 控制 API 和组、PTY 显示与节点切换、本地 HTTP YAML 保存与应用，以及 start/stop/restart 生命周期。运行旧版时安装新版、同版本复用和显式重装均检查 PID、旧运行版本和配置字节保持一致。
- `trap` 仅清理本次确认所属的 unit、进程和文件，失败也执行；不读取旧代理配置，不修改 macOS 代理、DNS 或路由。

日志保存在忽略的 `.test-artifacts/`，只包含脱敏场景输出、PTY 文本、测试结果与清理状态，不保存 secret、原始配置或未过滤 journal。失败时先查看这些诊断，不直接贴出原始配置。

## 已执行环境

2026-10-28：

- 宿主 macOS/arm64，Go 1.27.1：构建、全项目 `go test`、`go vet`、`go test -race` 通过。
- 复用现有专用 OrbStack Debian 12/arm64 测试 VM（本次选择 `proxyctl-e2e`），普通用户、systemd 252、用户 manager 可用且 Linger=yes。脚本仍要求调用者显式选择 VM，不依赖此名称。
- `verify-linux.sh` 将各包测试二进制放入 VM 后实际执行，包括 TUI 模型与 HTTP fixture。
- `e2e.sh` 实际运行官方下载/校验与本地安装、有效默认配置、HTTP 订阅、API、PTY 和服务生命周期；SIGTERM/按键取消等待清理。
- 清理检查确认专用 unit `LoadState=not-found`，7897/9097 释放，临时文件及测试进程清除；脱敏记录在 `.test-artifacts/`。

该日期使用当时的依赖版本；当前版本验证见下文。未实际验证 Linux/amd64、其他发行版或真实注销/重启后的服务持续运行。没有把交叉编译视为这些环境的运行证明；macOS 服务管理明确不支持。


## 响应式首页、网络设置与向导（2026-10-29）

当前依赖已统一为稳定 Charm v2：Bubble Tea 2.1.1、Bubbles 2.2.1、Lip Gloss 2.0.6、Fang 2.0.1，最低构建声明为 Go 1.26。

测试分类与可重复入口保持独立：

- `make check`：全项目测试与 vet。网络 fixture 包含 official/prefix/mirror、None/环境/自定义代理、来源与代理组合、HTTP/HTTPS CONNECT、认证 SOCKS5/SOCKS5H、API 限流和 HTML、TLS/DNS/超时分类、文件 Range 限量和摘要不匹配。全部使用本地 fixture，不测试开发者真实代理。
- `make race`：在宿主 macOS/arm64、Go 1.27.1 运行全项目 race。
- TUI 模型：默认进入首页、单一 Core/Version/Confirm/Installing/Result 状态机、网络草稿和保存、测试身份、重试、迟到消息、取消清理、键鼠/Paste/KeyRelease、focus及背景隔离。布局覆盖 160×45、120×32、100×28、80×24、60×20、120×18 和极小窗口；长中文/路径不会越界。
- `verify-linux.sh VM`：按 VM 的实际架构构建并在 Debian 12/arm64 内执行所有测试二进制，包含新网络和 TUI 测试。不是只做交叉编译。
- `e2e.sh VM`：真实 controlling PTY 和真实 Mihomo/systemd 生命周期。PTY runner 使用纯 Python 标准库还原当前 VT 屏幕，以适配 v2 按单元格更新的 renderer；不能把删除 ANSI 后拼接的历史输出误当当前屏幕。

模型 View 的 ANSI 渲染另做颜色/宽度图像检查，诊断图保存在忽略的 `.test-artifacts/`。这些是模型渲染检查，与真实 PTY 运行证据分开。

实测平台仍为宿主 macOS/arm64 和专用 OrbStack Debian 12/arm64。尚未在 Linux/amd64、其他发行版或最低 Go 1.26 工具链实跑；没有 macOS 内核安装或服务管理后端。真实网络可能遇到官方 API 限流或文件传输超时，此时记录失败阶段并清理，不切换未知镜像或跳过摘要。


最终本轮结果：以上宿主 check/race/build 与 Linux 全包测试均通过。v2 完整端到端以 `e2e.sh VM --proxy-mode environment` 通过，仍访问官方 API 和官方资产；没有 cache 或镜像 fallback。VM 的 No proxy 直连在文件下载出现超时，产品正确报告并清理；显式环境模式使用测试 VM 已有的标准代理变量，不读取 proxyctl 配置，不修改代理、DNS 或路由。日志只记录所选模式，不输出原始环境地址或凭据。

真实 PTY 包含默认 Overview、网络隐藏输入/草稿放弃、预安装导入、宽窄切换、Core/Version/Confirm/Installing/Result、本地安装、安装阶段 Esc 和 SIGTERM 清理，以及鼠标导航和 PROXY→REJECT 后实际 API 回读。真实更新从已运行 v1.19.32 安装 v1.19.33，断言 PID、API 报告的旧运行版本及配置字节不变；同版本复用与显式重装也保持原进程。最终 `cleanup.txt` 显示 resources released=1、exit=0，unit 为 not-found，7897/9097 释放，专用进程和临时目录不存在。

## 入口与业务边界整理（2026-10-29）

入口已移动到根目录 `main.go`，构建与 E2E 脚本统一使用模块根目录。CLI 在 `internal/cli` 内按命令职责拆文件；应用层在 `internal/app` 内按安装、安装记录、恢复、配置、运行及快照拆文件。首次安装的暂存、发布和服务注册分别执行，继续由同一锁和恢复日志保护。

本轮实际通过：

- macOS/arm64、Go 1.27.1：`make check`（全包测试与 vet）、`go test -race ./...`、`make build` 和根入口 `--help`。
- 新增安装边界测试：暂存不依赖服务，文件和配置验证后才注册最终路径，注册期间 journal 仍存在；暂存/注册失败或取消会清理，已有配置保持不变。
- `scripts/verify-linux.sh proxyctl-e2e`：Debian 12/arm64 内实际执行所有包测试，包含新增测试。
- `scripts/e2e.sh proxyctl-e2e --proxy-mode environment`：真实 PTY 三种模式、官方 Mihomo v1.19.32/v1.19.33、用户 systemd 生命周期、配置应用、节点切换、运行中更新/重装及取消恢复通过。
- 清理返回 `resources released=1`、`exit=0`，专用 unit 为 `not-found`；额外检查确认临时目录、测试进程已清除，7897/9097 可重新绑定。

服务范围仍为 Linux/systemd 用户服务。未新增 unisvc 依赖或其他平台后端，未扩大已实测平台范围。

## 运行监控与 Connections（2026-10-29）

本轮实际通过：

- macOS/arm64、Go 1.27.1：`make check`、`make race`、`make build`。业务测试使用临时目录和本地 HTTP fixture，验证真实累计来源、指标独立失败、取消关闭请求、采样不阻塞停止、停止/PID 变化/归属变化后丢弃旧样本及精确 ID 关闭。TUI 模型覆盖单任务刷新、迟到消息、搜索输入、列表重排和焦点、关闭确认、故障恢复以及既有尺寸矩阵。
- `python3 -m unittest discover -s scripts -p 'test_*.py'`：4 个 VT 协议回归测试，不启动子进程、服务或 VM。
- `scripts/verify-linux.sh lazyclash-e2e`：在本次显式选择的 Debian 12/arm64 专用 VM 内实际执行所有 Go 测试。普通用户、用户 systemd 可用，Linger=yes。
- `scripts/e2e.sh lazyclash-e2e --proxy-mode environment`：官方 Mihomo v1.19.32/v1.19.33 的下载/校验/安装/更新，以及 empty、install-local、installed、runtime 四类真实 PTY 场景通过。仍使用显式所选 VM 的既有标准代理变量，不读取旧代理配置或修改网络设置。
- 专用本地 HTTP fixture 接收经 Mihomo mixed 端口的两条独立连接，每条上传 256 KiB 并持续下载；断言实际正速率、累计增长和 RSS。CLI 关闭第一条时第二条仍存活，TUI 按完整 UUID 搜索、查看和确认关闭第二条，再从真实 API 回读；关闭后累计保留，内核停止后指标不可用，重新启动后累计为零且 TUI 自动恢复。
- 最终 `cleanup.txt` 为 `resources released=1`、`exit=0`，专用 unit 为 `not-found`，测试进程和目录清除，监听端口释放。诊断保存在忽略的 `.test-artifacts/`。

初次回归发现两处测试工具问题并已修复：端口探测使用与 Go 监听一致的 `SO_REUSEADDR`，容许已关闭连接的 TIME_WAIT，另行验证仍拒绝现存 listener；VT 屏幕解析补齐渲染器使用的滚动区域、插入/删除行、滚动和反向制表指令，保留当前屏幕断言。修复后完整端到端复跑通过，没有改用历史输出匹配掩盖显示问题。

本轮未实测 Linux/amd64、其他发行版、真实注销/重启后的持久运行或最低 Go 1.26 工具链。仅支持 Linux/systemd 用户服务，累计流量不跨内核重启持久化。

## 只读规则查看（2026-10-29）

已运行并通过：

- 宿主 macOS/arm64、Go 1.27.1：`make check`、`make race`、`make build`，以及 4 个 Python VT 协议测试和脚本语法检查。
- API fixture：真实规则 schema、原始顺序与不同 index 的重复规则、空 MATCH 条件、`size=-1/0`、可选统计、有效空数组、HTML/无效字段/HTTP 错误/超限/取消和脱敏。
- 应用用例：服务不可用时不访问 API，查询不持锁阻塞停止，跨停止/进程/安装身份/归属变化的旧规则被拒绝；CLI 输出顺序一致，查询不改配置或服务。
- TUI 模型：独立查询/五秒复查、重试及迟到消息、搜索文本、规则详情身份、索引复用、键鼠和窗口尺寸矩阵；额外检查 100×20 时第六导航不会被 Core 摘要覆盖。
- `scripts/verify-linux.sh lazyclash-e2e`：在显式选定的专用 Debian 12/arm64 VM 内实际执行全部 Go 测试。
- `scripts/e2e.sh lazyclash-e2e --proxy-mode environment`：真实官方 Mihomo v1.19.32/v1.19.33、systemd 和全部 PTY 模式通过。新增 rules 模式实际验证规则先后顺序、原 index、空 MATCH、搜索/详情/60×20 缩放/刷新、停止后隐藏旧列表与重启恢复；配置 hash 前后相同，无订阅默认配置的单条 Match 也可读取。

新增脱敏终端记录为 `.test-artifacts/pty-rules.txt`。本轮完整端到端首次执行通过，`cleanup.txt` 为 `resources released=1`、`exit=0`，专用 unit 为 `not-found`；额外检查确认临时目录、测试进程和监听端口已清理。

未扩大平台支持和实测范围。规则编辑、启用/禁用、提供器展开与配置覆盖仍未实现；列表显示内核已加载的规则，匹配顺序仅在 Rule 模式适用。


## Mariana + Adaptive 默认主题（2026-10-29）

来源、计算和颜色回退见 [主题映射](theme-mariana.md)。使用本机 Sublime Text 4 Build 4215 随附的 Mariana 与 Adaptive 资源；没有读取 Sublime 用户偏好。

本轮实际通过：

- macOS/arm64、Go 1.27.1：`make check`、`make race`、`make build`，Python VT 四项协议回归及新增预览/PTY 脚本语法检查。
- 模型：全部向导阶段、两种首页、网络结果、输入错误、禁用/选中/悬停/焦点；True Color、ANSI256、ANSI16、无色，指定尺寸及极小窗口。真实颜色配对检查正文、说明、选区、主按钮、错误和焦点的对比度。
- `scripts/theme-pty.py`：macOS/arm64 与显式选择的 OrbStack `lazyclash-e2e`（Debian 12/arm64，普通用户）的真实 controlling PTY。真彩、256 色、NO_COLOR 三种模式均完成五种尺寸、网络隐藏草稿、Tab 焦点、缩放保持、Esc 放弃与返回。输出检查无 OSC10/11 设置、256 色无 RGB、无色无实际 SGR 样式。
- `scripts/verify-linux.sh lazyclash-e2e`：Linux 全包测试二进制实际执行通过，暂存目录清理完成。
- `scripts/theme-preview.py`：导出真实模型 ANSI View，以 Menlo 实际字体生成独立 PNG，逐页检查首页、宽窄向导、网络结果、输入错误、下载、取消、成功/失败及256色回退。它们是模型排版预览，不能作为真实内核运行或服务验证证据。

证据位于忽略目录 `.test-artifacts/mariana/`；PTY 使用独立临时 home 和随机服务名，没有查询版本、安装内核或创建服务，临时进程/文件已清理。本轮主题修改未重跑真实 Mihomo/systemd 安装生命周期 E2E；此前记录单独保留。未逐一实测 Termius、iTerm2 等原生终端前端，16色仍受终端基础调色板影响。


## 七页导航、紧凑布局与实时日志（2026-10-29）

导航与实际单键快捷键统一为 `1 Overview`、`2 Proxies`、`3 Profiles`、`4 Connections`、`5 Rules`、`6 Logs`、`7 Settings`。侧栏数字为右侧提示，不属于页面名称；输入、搜索和帮助层中的数字按当前控件语义处理。当前页与键盘焦点保持独立，侧栏/列表各自作为焦点组。

本轮实际运行通过：

- `scripts/verify-linux.sh lazyclash-e2e`：在已有专用 OrbStack Debian 12/arm64 VM 中实际执行全部 Linux 测试二进制，普通 uid 501，systemd 252 用户 manager 正常；包含新日志协议、脱敏、取消、身份变化及布局/焦点测试。
- `scripts/e2e.sh lazyclash-e2e --proxy-mode environment`：完整 Mihomo/systemd E2E 通过（包含服务停止及恢复后的顶栏状态断言），仍由产品下载并验证官方 v1.19.32/v1.19.33；保留安装、更新、重装、配置、规则、连接及六种真实 PTY 场景。
- 新 Logs 实测：私有 fixture 配置显式启用 info 事件，经自有 loopback HTTP 流量产生真实 Mihomo TCP 日志；CLI 在条数/时间边界内输出日志，TUI 验证暂停、数字与 q 搜索、帮助层隔离、缩放、重连，以及停止/启动后收集包含新 source port 的真实事件。读取前后配置 SHA256 不变；没有启用系统 journal 或修改产品默认日志级别。
- `scripts/theme-pty.py`：macOS/arm64 和所选 Debian 12/arm64 的真实 controlling PTY，True Color、ANSI256、NO_COLOR 各覆盖 160×45、120×32、80×24、60×20、120×18，确认新布局不破坏网络草稿、焦点和返回。
- 现有 Python VT 协议四项测试、Python 语法检查、Bash 语法检查和差异空白检查通过。

证据单独保存到忽略目录 `.test-artifacts/ui-layout/`，包括 `linux-tests.log`、`e2e.log`、`pty-logs.txt`、`cleanup.txt` 和主机/Linux 颜色 PTY 记录。E2E 清理确认 dedicated unit 为 not-found、两个监听端口释放、`resources released=1`、exit=0；主机/Linux 测试与 PTY 暂存文件、进程已清理。没有读取 proxyctl 运行配置，没有修改 macOS 代理、DNS、路由或 Shell 文件。

日志行为与边界见 [实时日志查看](logs.md)。这些日志仅为当前会话实时观察，暂停或离页期间没有历史补采。未实际验证 Linux/amd64、其他发行版或其他 init 系统；没有把 macOS PTY 或交叉编译当作 macOS 服务支持证明。

## 运行端口设置（2026-10-29）

共享读取、预检查与事务应用用例，以及 TUI/CLI 操作见 [运行端口设置](runtime-settings.md)。普通测试使用临时目录、替代服务和本地 HTTP fixture；真实服务验证仍是显式入口。

本轮实际运行：

- 宿主 macOS/arm64、Go 1.27.1：最终源代码的 `make check`（全包测试与 vet）、`make race`、`make build` 通过。
- `scripts/verify-linux.sh lazyclash-e2e` 在最终源代码上重新构建并实际执行全部 Linux/arm64 测试，通过；包含普通 Start 的 UDP-only 冲突、占用默认端口安装提示、冲突后纠正和迟到消息不能提前退出清理等新增回归。
- `scripts/e2e.sh lazyclash-e2e --proxy-mode environment` 完整通过。在专用 OrbStack Debian 12/arm64、普通 uid 501、systemd 252 用户 manager 中，使用官方下载并校验的 Mihomo v1.19.32/v1.19.33；未读取已有代理配置，也未修改网络环境。
- 安装向导在自有 TCP/UDP fixture 占用默认端口时仍可安装，服务保持停止；明确 Start 因冲突失败，原 fixture 仍存活。
- CLI 分别验证 mixed TCP/UDP 和 controller TCP 冲突不修改文件或停止进程、dry-run、运行态重启确认、无变更不重启、运行态移动与自有端口互换、停止态保持停止。端口动态分配并记录供失败清理，不停止任何外部占用者。
- 端口变更以当前已应用 YAML 为基础：刻意修改已保存但未重新应用的 profile，证明配置其余字节、原始 profile、安装身份、API key 和 unit 保持不变；之后明确 Apply profile 仍保留新端口。实际请求验证新代理端口、新认证 API、`env` 输出和旧端口释放。
- `runtime-settings` 真实 controlling PTY 验证取消草稿、数字/q 输入、端口冲突后纠正、审阅不提前提交、明确 Apply & restart、120×32 / 80×24 / 60×20 / 120×18 / 120×40 缩放保留草稿，并在 Proxies、Rules、Logs、Overview 重新连接新端口；实际 HTTP 流量生成日志，未使用假数据。
- Python 四项 VT 回归、Python/Bash 语法检查通过。首次端口 PTY 运行暴露测试脚本的错误焦点假设：预检查失败已返回首个输入框，脚本仍发送 Shift+Tab；修复后增加新输入可见及错误清除的当前屏幕断言，完整端到端复跑通过。

证据在忽略的 `.test-artifacts/`：`e2e.log`、`pty-runtime-settings.txt`、`cleanup.txt`。最终清理为 `resources released=1`、`exit=0`，专用 unit 为 not-found，默认和动态 TCP/UDP 测试端口释放；额外检查专用测试目录及进程已消失。应用失败、取消、恢复失败和用户修改保护由可控模型/应用测试验证，未声称真实 VM 中注入过全部故障。实测平台未扩大到 Linux/amd64、其他发行版或其他 init。

完整 E2E 的二进制构建早于最后两项小修：将普通 Start 的端口检查统一扩展到 UDP、清除已结束预检查的底栏消息。两项都包含在随后最终源代码的 Linux 全包测试中；未因此重复声称又跑了一轮完整 E2E。

## 持久生命周期与权限边界（2026-10-29）

本轮实现范围为 Linux/systemd 用户服务/Mihomo 的普通本机代理，不包含特权 TUN 或系统级服务。设计和可重复步骤见 [持久运行](runtime-lifecycle.md) 与 [权限方案](permissions.md)。

最终源代码验证：

- 宿主 macOS/arm64：`make check`（全包测试及 vet）、`make race`、`make build` 全部通过；Python 四项 VT 回归、Python/Bash 语法检查与 `git diff --check` 通过。
- 复用已运行的专用 `lazyclash-e2e` Debian 12/arm64 VM：uid 501 普通用户，systemd 252，用户 manager running、Linger=yes。`verify-linux.sh lazyclash-e2e` 重新构建并实际执行全部 Linux 测试二进制，通过。
- `e2e.sh lazyclash-e2e --proxy-mode environment` 完整通过。使用官方 SHA256 校验的 Mihomo v1.19.32/v1.19.33；保留安装、更新、重装、订阅、配置、节点、连接、规则、日志、端口和真实 PTY 场景，增加记住来源后的 Refresh、不改变活动配置的刷新、停止态卸载和保留用户数据。
- 新 `lifecycle-e2e.py` 实测：真实 controlling PTY 发送 SIGHUP 后内核 PID 不变；模式通过动态 API 应用不重启；配置应用和显式重启恢复模式/节点；对已验证自有 PID 发送 SIGKILL 后 systemd 自动恢复，新 PID、恢复计数、模式与节点均实际读回；Enable/Disable 不改变当前 PID；明确 Stop 超过 RestartSec 后仍为 PID=0 和 inactive。
- Linux 文件 capabilities 用例因普通测试用户没有设置 `security.capability` 的权限明确 skip。setuid/setgid 拒绝路径实测通过，不能声称已对带真实 file capabilities 的二进制完成本轮运行验证。

真实 E2E 首轮暴露“API 可达但代理监听尚未准备好”的启动窗口，已在应用就绪检查增加 mixed TCP 监听探测并增加回归，最终端口互换与全套 E2E 通过。Mihomo 恢复时节点缓存加载可能晚于 API 首次可读，恢复验收在 15 秒内等待实际期望节点出现，未将首次快照中的默认选择直接视作持久化成功或缓存丢失。

记录保存在忽略目录 `.test-artifacts/`：`e2e.log`、`linux-lifecycle-tests.log`、各 `pty-*.txt` 和 `cleanup.txt`。最终清理确认专用 unit 为 not-found、默认及动态 TCP/UDP 监听均释放、`resources released=1`、`exit=0`。未修改主机系统代理、DNS、路由、Shell 配置或 VM 的 linger 策略。

未实测最后一个真实 SSH 登录会话退出、机器重启和 Linux/amd64 运行；单元测试、PTY SIGHUP、linger 检查和交叉编译都不能替代这些验收。文档提供专用机器上的 SSH/logout/boot 步骤。TUN、路由/DNS 接管、系统级部署及其停止清理尚未实现，不存在“模拟测试通过所以真实 TUN 已通过”的结论。

## 顶部通知条（2026-10-31）

- 宿主 macOS/arm64：`make check`、`make race`、`make build` 和四项 Python VT 回归通过。模型测试覆盖新旧通知计时隔离、同文案重复反馈、任务取消、弹窗去重、表单校验取消、Esc 优先级与关闭后的焦点恢复。
- `scripts/verify-linux.sh proxyctl-e2e`：先检查已有专用 Debian 12/arm64 VM 的普通用户、systemd 用户 manager 和 Linger 状态，再在 VM 内实际执行全部包测试，通过。
- `scripts/theme-pty.py`：在隔离数据目录和随机服务名下，使用真实 controlling PTY 验证错误超过五秒仍保留、鼠标/Esc 关闭、相同错误再次出现、输入取消提示自动收起，以及既有向导和隐藏输入。真彩、256 色和 NO_COLOR 三种模式均覆盖 160×45、120×32、80×24、60×20、120×18；当前屏幕记录保存在忽略目录 `.test-artifacts/notifications-pty/`。
- 通知模型另覆盖中文长文案、三行裁切及 20×7、10×4、1×1 极小窗口；`scripts/theme-preview.py` 导出的宽窄通知 PNG 用于检查字体排版，属于模型预览。

本轮未重跑真实 Mihomo 安装及 systemd 生命周期 E2E；PTY 使用未安装实例，不创建服务、不查询发布版本或修改系统网络。

## Toast 浮层（2026-10-31）

全局通知改为右上角 Toast，不再挤占正文高度。宿主 `make check`、`make build`、四项 Python VT 回归，以及 `scripts/verify-linux.sh proxyctl-e2e` 的 Linux 全包运行测试通过。新增回归验证正文几何、总行数和滚动位置稳定，覆盖区域不接收底层点击，订阅 URL 和搜索输入的避让，以及输入框部分滚出视口、短页面越界滚动裁切后的反馈。

更新后的 `scripts/theme-pty.py` 在真彩、256 色和 NO_COLOR 三种模式下通过 160×45、120×32、80×24、60×20、120×18 的真实终端验证，覆盖持久错误、键鼠关闭、重复反馈和自动收起；记录保存在 `.test-artifacts/toast-pty/`。宽窄 PNG 仍为模型预览。本次未重跑真实 Mihomo/systemd 生命周期 E2E。

## 多条 Toast 与底部空间回收（2026-11-01）

通知固定从页头右侧展开，宽屏最多两条、紧凑窗口最多一条；溢出进入有边界的列表，详情使用 Charm Bubbles viewport。正文回收原底部状态栏预留的一行，按键提示固定在终端最后一行，侧栏、紧凑导航遮挡区域和滚动边界同步。

本轮最终源代码验证：

- 宿主 macOS/arm64：`make check`（全部 Go 测试与 vet）、`make race`、`make build` 通过；Python 四项 VT 协议回归、脚本语法与 `git diff --check` 通过。
- 模型覆盖独立操作身份、同操作进度/结果/重试、相同错误不合并、按条目关闭、旧定时器隔离、成功 3 秒与信息 4 秒、隐藏/溢出/弹窗暂停计时、错误跨页保留、输入校验留在局部，以及通知列表、完整详情、键盘焦点和鼠标遮挡。受控故障测试覆盖恢复失败、最终状态回读失败时显示未知、弹窗关闭后保留严重错误，以及端口已提交但回读失败时仍保留已应用结果。
- 新底部布局回归覆盖 160×45、120×32、100×20、80×24、60×20、120×18、30×12、20×7，断言正文/滚动指示/鼠标命中到达倒数第二行、末行按键提示独立、侧栏填满正文高度、紧凑导航末行不能点击穿透；另检查 120×25 的侧栏边界。
- `scripts/verify-linux.sh proxyctl-e2e`：复用已有专用 Debian 12/arm64 VM，普通 uid 501、systemd 用户 manager running、Linger=yes；实际执行全部 Linux Go 测试通过，包含最终两项底部布局回归的全部尺寸。最终记录为 `.test-artifacts/notification-stack/footer-linux-tests.log`，此前通知集合验证为同目录 `linux-tests.log`。
- `scripts/theme-pty.py`：真彩、ANSI256、NO_COLOR × 160×45、120×32、80×24、60×20、120×18 的真实 controlling PTY 通过，覆盖独立同文案操作、顺序与溢出、Ctrl+N/鼠标展开、指定关闭、跨页保留、局部校验修改与离页、弹窗后计时及既有焦点和草稿行为。最终布局复跑逐一检查 15 份当前屏幕，确认 `q Quit` 固定末行，滚动标记位于倒数第二行。证据分别为 `.test-artifacts/notification-stack/pty/` 与 `footer-pty/`，隔离暂存资源已清理。
- 以最终实际 `Model.View()` 导出 ANSI，使用 Menlo 重新渲染并检查 120×32 的多条 Toast、局部输入校验和 60×20 的紧凑 Toast PNG。它们是模型排版预览，不作为真实服务运行证据。

本轮未重跑真实 Mihomo/systemd 生命周期 E2E；PTY 使用隔离的未安装实例，不安装内核或创建服务。恢复和状态回读故障来自受控模型测试，没有声称在 VM 内注入所有真实故障。实测平台范围未扩大。

## 侧栏 Logo 首版呼吸与点击彩蛋（2026-11-02）

初始状态、实际终端尺寸与色彩能力就绪约 200ms 后，常驻侧栏 Logo 以青色轻呼吸一次，约 800ms 内渐亮再恢复，不显示梦泡。每次启动仅一次，不因切页、缩放或关闭弹窗而重播；初始紧凑布局、加载失败、遮挡、无色及 16 色模式跳过。点击仍播放约 1.6 秒的原位变化与上方梦泡，字标宽度及菜单位置固定，20～23 行省略梦泡。没有适合此类品牌帧动画的 Bubbles 组件，使用封装的 Bubble Tea 定时消息；播放结束或被打断后不再安排动画消息。

本轮实际通过：

- 宿主 macOS/arm64：`make check`（全包测试与 vet）、`make build`、4 项 Python VT 协议回归及 Logo 验证脚本语法检查。
- 模型回归：首次尺寸、颜色和加载结果的六种到达顺序，200ms 等待与 800ms 呼吸、颜色升降、自然结束及各类跳过/打断后的不补播，等待和呼吸中的点击抢占、过期帧丢弃；另保留点击剧情的固定字标与梦泡坐标、总时长、重复点击重播、宽窄缩放，以及忙碌、退出、帮助、表单、通知列表和操作菜单打断。Logo 可点击但不增加 Tab 停靠点。
- `scripts/verify-linux.sh lazyclash-e2e`：在已有专用 Debian 12/arm64 VM 内实际执行全部可运行的 Go 测试，未启用需显式环境变量的真实 Mihomo 集成测试。
- `scripts/logo-demo.py`：macOS/arm64 与所选 Linux/arm64 的真实 controlling PTY 均验证 160×45、120×24、100×20，分别捕获 14、14、7 帧；检查 `la` 与 `yClash` 的字符格位置不变、没有尾部追加文字、梦泡逐格移动及最终恢复静态。
- `scripts/logo-intro-pty.py`：最终实现分别在 macOS/arm64 与所选 Linux/arm64 真实 controlling PTY 通过 160×45、120×24、100×20；实际采样 SGR 前景色，观察到基色与 20 帧变化，约 213～231ms 首次变亮、约 979～1021ms 恢复基色，峰值为 `#b7e5f7`，字符始终不变且没有进场梦泡。切页、缩放、关闭帮助后不重播，随后点击剧情完整通过；另验证 80×24 启动的静态标题 Logo 扩大到 160×45 后不补播。

可重复的宿主 PTY 入口：

```sh
make build
python3 scripts/logo-demo.py --binary bin/lazyclash \
  --output .test-artifacts/logo-wake-dream-pty \
  --size 160x45 --size 120x24 --size 100x20
python3 scripts/logo-intro-pty.py --binary bin/lazyclash \
  --output .test-artifacts/logo-intro/macos
```

最终进场验证的主机检查与 Linux 全包测试日志保存在 `.test-artifacts/logo-intro/`，其中 `macos/` 与 `linux/` 保存各尺寸的颜色观察、当前屏幕和原始 ANSI；每次脚本运行生成独立目录。此前点击剧情记录保留在 `.test-artifacts/logo-wake-dream/` 与 `.test-artifacts/logo-wake-dream-pty/`。PTY 使用隔离的未安装数据目录，VM 临时目录已清理；本轮未重跑 Mihomo/systemd 安装生命周期 E2E。

## Logo 原位翻身进场（2026-11-02）

进场在界面就绪约 200ms 后播放一次约 800ms 的“翻个身，接着睡”：原 emoji 的两格依次显示 `z `、` Z`、💤，两侧文字固定，同时青色渐亮至 `#c5efff` 再恢复。使用 40ms 帧间隔，总时长保持 800ms；进场不冒梦泡，点击仍播放完整的 1.6 秒惊醒与梦泡剧情。首次显示条件、取消与只播放一次的规则沿用首版。

本轮实际通过：

- 宿主 `make check`、`make build`、4 项 Python VT 协议回归及脚本语法检查。
- 模型验证完整的进场字形序列、中心两格与字标宽度固定、无进场梦泡、青色升降及恢复；保留初始化乱序、首次跳过、取消、点击抢占、旧消息隔离和点击剧情回归。
- `scripts/verify-linux.sh lazyclash-e2e`：在已有专用 Debian/arm64 VM 内实际执行全部可运行的 Go 测试，包含更新后的进场与生命周期回归。
- 更新后的 `scripts/logo-intro-pty.py` 分别在 macOS/arm64 和 Linux/arm64 的真实 controlling PTY 验证 160×45、120×24、100×20。各尺寸均捕获 `💤 → z → Z → 💤`，实际青色峰值为 `#c5efff`，随后恢复 `#85b3e0`；没有进场梦泡或字标偏移。切页、缩放与关闭帮助后不重播，原点击剧情完整通过；80×24 启动后扩大到 160×45 不补播。

记录位于 `.test-artifacts/logo-sleepy-entry/`：主机检查和 Linux 全包测试日志，以及 `macos/`、`linux-pty/` 下逐尺寸的中心字形、颜色、当前屏幕和原始 ANSI。仍可通过上一节的 `scripts/logo-intro-pty.py` 命令复验，使用新的输出目录即可。PTY 使用隔离的未安装实例，VM 暂存目录已清理；本轮未重跑真实 Mihomo/systemd 安装生命周期 E2E。

## 首次安装入口（2026-11-02）

未安装时，首页只突出安装 Mihomo，默认聚焦主按钮，按一次 Enter 打开现有安装向导；启动 TUI 不自动下载或安装。“稍后设置”只跳过当前会话的准备页，不写入永久关闭引导偏好。安装后的内置默认配置属于正常可用状态，可由用户明确启动；订阅和本地 YAML 均为可选能力，不构成必经步骤。

本轮实际验证：

- 宿主 macOS/arm64：最终源代码的 `make check`（全部 Go 测试及 vet）通过；本轮较早版本的 `make race` 通过。新增模型测试覆盖初始化消息乱序、一次 Enter 仅打开向导、迟到结果不抢焦点、会话跳过、无订阅默认配置就绪与明确启动，以及安装完成后保持停止。
- `scripts/verify-linux.sh lazyclash-e2e`：在已有专用 Debian/arm64 VM 内实际执行最终源代码的 Linux 全包测试，通过；不是仅做交叉编译。
- `scripts/onboarding-pty.py`：宿主中英文 × True Color、ANSI256、NO_COLOR × 160×45、120×32、80×24、60×20、120×18 的真实 controlling PTY 通过；Linux 中英文 True Color 也通过上述五种尺寸。最终界面另在中英文 True Color 下复验 160×45、120×32、80×24、60×20，检查首屏、安装向导入口、临时跳过和配置页。PNG 根据实际 PTY 字符格和颜色重绘，用于排版检查，不是原生 Ghostty 截图。
- `scripts/pty-smoke.py` 已同步现有页脚、单来源导入、默认配置名称和导航交互，并修正等待初始快照的竞态；E2E 的预导入检查按配置内部 ID 验证，不再把自动生成的显示名当作 ID。独立 Linux `empty` 模式通过，保留凭据隐藏、预安装导入、缩放、Esc 取消和 SIGTERM 清理场景。

最新完整 `e2e.sh lazyclash-e2e --proxy-mode environment` 尝试通过了 `empty` PTY，但在官方 Mihomo 发布元数据查询阶段因网络连接失败中止；后续只读直连 `curl` 诊断返回 HTTP 403。本轮没有完成该版本的真实安装、启动及后续 systemd 生命周期验证，不把模型测试和入口 PTY 视为这些场景的通过证据。清理记录为 `resources released=1`、`exit=1`，保留了本次 E2E 失败状态。

记录保存在忽略目录 `.test-artifacts/onboarding/`，包括最终宿主与 Linux 检查日志、较早的 race 日志、中英文各颜色/尺寸的当前屏幕与 ANSI、重绘 PNG，以及 E2E 输出和清理记录。验证使用隔离数据目录和随机服务名，临时资源已清理；实测平台范围未扩大。

## 单页安装与设备构建选择（2026-11-02）

首次打开安装窗口时直接显示版本与下载设置，复用 `CheckUpdate` 查询稳定版，不再要求确认唯一的 Mihomo 内核选项。用户明确点击安装后，使用已查到的固定版本依次解析官方资产、预检并安装；取消或修改选项会清除这次安装意图，迟到结果不能触发安装。已有实例通过手动入口重装、降级或更换本地文件时仍保留计划审阅，预检阻止项不能绕过。

设备构建选择继续限定为已有 Linux/arm64 与 Linux/amd64。arm64 使用原生构建；amd64 根据每个可见 CPU 的指令集交集及操作系统 AVX 状态支持，选择可用的最高安全 v3、v2 或 v1，信息不完整时保守选择 v1。旧版无标签 amd64 只在已确认 v3 能力时使用，`compatible` 作为 v1 回退；初装、指定版本和升级共用该解析器。参考 [Mihomo FAQ](https://github.com/MetaCubeX/mihomo/wiki/FAQ) 与 [Go 最低要求](https://go.dev/wiki/MinimumRequirements#amd64)，没有凭 CPU 型号推测能力，也没有扩大其他架构或旧 Linux 内核的支持范围。

本轮实际验证：

- 宿主 macOS/arm64：最终源代码的 `make check`（全部 Go 测试及 vet）通过，记录为 `.test-artifacts/install-flow/check-final.log`。
- `scripts/verify-linux.sh lazyclash-e2e`：在已有专用 Debian/arm64 VM 内实际执行最终源代码的 Linux 全包测试，通过；记录为 `.test-artifacts/install-flow/linux-final.log`。
- Mihomo 及 TUI 的 Install、CoreUpdate、Wizard、Resolve 相关 race 测试通过，记录为 `.test-artifacts/install-flow/race-final.log`；不是本轮全包 race 的结论。设备选择测试覆盖全部 v2/v3 必需位缺失、系统未启用 YMM 状态、多核能力不一致、CPU 信息缺失，以及资产缺少时降级和禁止向上误选；AMD64 测试二进制另通过交叉构建，未声称已在真实 AMD64 设备运行。
- Python 四项 VT 协议回归通过。真实产品二进制使用 environment 连接模式查询官方稳定版本，得到 `v1.19.33`，查询后隔离数据目录仍不存在，未创建安装或服务。
- 最终 `make build`、Python 脚本语法和 Shell 语法检查及差异空白检查通过。
- 更新后的 `scripts/onboarding-pty.py --test-binary` 在宿主完成中英文 × True Color、ANSI256、NO_COLOR × 160×45、120×32、80×24、60×20、120×18 共 30 场景；在专用 Linux/arm64 VM 实际完成中英文 × True Color × 120×32、80×24、60×20 共 6 场景。每场明确记录 `checks=1, resolves=1, prepares=1, installs=1`，验证一次安装操作串联、取消等待，以及返回后的会话跳过与浏览。后端是明确启用的内存 fixture，没有真实下载、执行 Mihomo 或创建服务。主机记录在 `.test-artifacts/install-flow-pty/final/20261102-140846-33c0eb/`，Linux 记录在 `.test-artifacts/install-flow-pty/linux/evidence/20261102-141332-16465f/`；已目视检查 Linux 120×32、60×20 安装页 PNG。VM 私有暂存目录已清理并复查不存在。

最新完整 `e2e.sh lazyclash-e2e --proxy-mode environment` 尝试通过 `empty` PTY 后，在官方固定版本 release API 查询阶段收到 HTTP 403；清理记录为 `resources released=1`、`exit=1`。本轮未完成真实内核下载安装、启动及后续 systemd 生命周期验证，不以版本查询、模型测试或界面预览代替这些证据。

证据保存在忽略目录 `.test-artifacts/install-flow/`。终端 PNG 按实际 PTY 字符格与颜色重绘，安装进度和结果的内存替代后端预览只用于界面检查；两者均不能作为实际下载或服务运行证据。测试使用隔离数据目录和专用资源，实测平台范围未扩大。
