# 代码结构与职责

Linux 提供两种独立实例：普通用户使用 user scope，root 使用 system scope。`sudo lazyclash` 选择 root 实例，不复制或切换原用户配置。两者支持普通代理，root 的系统实例经明确确认可开启整台主机的 host TUN；同一网络命名空间内管理权独占。范围与权限见 [服务 scope](service-scopes.md)。项目未发行，不增加旧 unit、manifest、目录布局或命令的兼容层。

lazyclash 的可执行程序入口位于根目录。`make build` 构建程序，`make package VERSION=dev` 生成 Linux amd64/arm64 归档和 SHA256SUMS。每个归档包含程序、当前用户安装脚本 `install.sh` 和 README。Cobra 子命令集中在 `internal/cli`。

```text
main.go                 调用 CLI 并返回进程退出码
internal/
  cli/                  Cobra 命令、参数、输出与 Shell 集成入口
  tui/                  页面、布局、焦点与异步任务消息
  i18n/                 内嵌中英文资源、语言选择与展示格式化
  diagnostic/           稳定消息标识、安全参数与原始错误链
  app/                  CLI/TUI 共享用例、安装事务和失败恢复
  profile/              Profile 元数据、私有快照与原子索引
  mihomo/               Mihomo 配置、内核执行身份与校验
    controller/         REST、WebSocket、代理与运行状态协议
    release/            发行版本解析、设备变体、续传和可执行版本核验
    geodata/            默认数据库、校验和下载及数据格式验证
  service/              systemd 服务、Linux 内置托管、TUN 协调与生命周期钩子
  download/             下载路由、URL 脱敏及传输进度
  netprobe/             出口 IP 与站点响应探测
  store/                作用域数据路径、私有目录、原子写入与可取消进程锁
  shellintegration/     Shell 启动文件、每会话请求与环境恢复
  desktopproxy/         桌面会话核验、代理配置接管与恢复
scripts/                显式运行的 Linux、PTY 和端到端验证
```

依赖方向为 `main → cli → app`，默认无子命令时由 CLI 进入 TUI，TUI 也直接调用 `app`。业务用例不依赖 Cobra 或 Bubble Tea，不通过启动自身 CLI 完成工作。

TUI 的居中模态对话框共用底板和坐标转换，各页面保留自己的输入与操作逻辑。[模态对话框与预览入口](tui-modals.md)

TUI 和 Bubble Tea 通过 `go.mod` 共用固定提交的 Ultraviolet fork。宽字符行有变化时，渲染器先写新内容，再清理行尾。滚动将露出带背景色或反显的单元格时，渲染器在原位重绘，避免短暂露出终端底色。fork 也保留了跳过未变化宽字符行和恢复默认滚动边界的修复。`make test/check/race` 与 Linux 验证入口同时执行该依赖的测试。上游发布包含这些修复的版本后，可移除模块替换并运行中文滚动、右边界和缩放回归。[依赖源码](https://github.com/nelvko/ultraviolet/tree/9e1ad5955d41f8f226e974b02352f6478803e047) · [上游滚动修复 PR](https://github.com/charmbracelet/ultraviolet/pull/243)

语言属于展示层。CLI 在帮助与参数解析前选择语言，TUI 保存偏好成功后原地重绘，不重新构造输入框或重启内核。`i18n.Localizer` 按实例传入，零值保持英文，不使用可变全局语言。资源放在 `internal/i18n/locales/` 的成对 JSON 文件中，以稳定词条 ID 查找，缺失译文回退英文。新增词条需同步两种语言，`make i18n-check` 检查键、格式参数和代码引用。

TUI 卡片的固定英文标题使用 Title Case，例如 `Core Status`。状态和说明使用句式大小写，订阅和节点名称按原样显示。

业务错误可通过 `diagnostic.Error` 保留消息 ID、参数和 `errors.Is/As` 错误链，在 CLI/TUI 显示时格式化；下载错误仅提供已有脱敏分类。快照中的英文诊断字段供机器输出使用，`json:"-"` 的错误旁路保留动态参数的消息身份。固定诊断由展示层精确映射，未知外部诊断和内核日志保留原文。CLI 自行管理帮助渲染，覆盖根帮助、参数解析失败和设置偏好。

## 应用用例

`app` 按职责拆文件，保留同一个包，避免文件移动演变成多层框架：

- `app.go`：应用依赖、构造与共用锁入口。
- `core.go`：安装计划、共享暂存/校验/原子发布与内核事务恢复。
- `core_update.go`：独立只读版本检查、固定正式版升级目标、重启验证与回滚编排；版本文本和比较规则位于 `mihomo/release/update.go`、`mihomo/version.go`。
- `install.go`：首次安装的文件准备、发布、服务注册及提交编排。
- `installation.go`：安装记录、配置代际、文件树和所属关系。
- `system_data.go`：系统部署的 root 路径/文件权限、专用服务身份和 Mihomo 降权执行上下文。
- `recovery.go`：首次安装和配置应用的恢复日志与回滚。
- `profiles.go`、`profile_generation.go` 负责显式选用、发布配置代际、热加载及失败恢复。
- `profile_config.go`：固定构建配方、组合订阅源与覆写、调用内核校验。资料库查询和选用位于 `profiles.go`。
- `source.go`：有界订阅下载和与实际 core home 一致的内核校验上下文。
- `runtime.go`：端口检查、启动/停止/重启、API 就绪及节点选择。
- `monitor.go`：有超时的运行采样、活动连接列表与按 ID 关闭；网络采样期间不持有应用锁。
- `rules.go`：读取当前内核的规则，保留匹配顺序，查询前后校验服务及安装身份；不把规则加入高频监控快照。
- `providers.go`：规则与代理集合共用内核归属、generation、PID 检查和锁外 HTTP 事务。`rule_providers.go` / `proxy_providers.go` 分别提供类型化元数据与更新用例；TUI 的 `provider_panel.go` / `provider_panel_view.go` 共用读取、三并发队列、取消、搜索与滚动，代理更新完成后自动观察主列表。
- `custom_rules.go`：以 Profile 稳定 ID 和完整配置配方指纹绑定独立 `prepend-rules` 草稿，原子保存及显式应用复用现有配置构建、校验和回滚事务；订阅源规则与自定义规则分开存储。
- `logs.go` 核对内核身份并订阅私有 Unix socket 上的实时日志。`runtime_stream.go` 给 TUI 的共享监控会话提供日志、流量、内存和连接数据。
- `snapshot.go`：供界面和 CLI 使用的运行及安装状态。
- `preferences.go`：引导历史和非敏感偏好。
- `state.go`：绑定安装的运行意图、自启动偏好、操作状态与差异；Stop 优先于配置恢复。
- `mode.go`、`capabilities.go`：模式持久化/动态应用和 user/system 能力边界。
- `tun.go`：显式 host TUN 配置与 unit 权限事务、就绪/回滚及有限服务生命周期入口。
- `profile_import.go` 负责导入，`profile_refresh.go` 负责刷新与来源变更，`profile_edit.go` 协调当前项编辑。首次导入先保存资料库，再发布已校验的配置。后续导入和非当前项更新只写资料库。手动选用与首次自动选用共用热加载和恢复流程。
- `removal.go`：验证停止、禁用与所属关系后移除内核，保留用户数据。

## 内核文件与服务注册

`library.json` 按稳定 ID 保存 Profile 的名称、私密来源、内容 revision 和覆写。YAML 原文按内容摘要寻址，每个运行代固定自己的构建输入。刷新选中的 Profile 时先提交已校验的资料库记录，再发布候选运行代。运行中的实例按配置或 GeoData 变化热加载或重启，已停止的实例使用新代准备下次启动。[配置设计](subscription-design.md) · [验证说明](verification.md)

安装与升级共用内核暂存和版本校验。首次安装继续准备文件、发布目录并注册服务。文件准备生成默认配置并完成 Mihomo 验证；系统实例先准备专用非 root 身份，将版本探测和校验降权执行，发布目录和程序仍由 root 持有，只有独立 runtime 缓存可写。应用用例在同一个进程锁和恢复日志保护下发布文件，再注册指向已发布路径的服务，最后提交安装记录。注册失败或取消时执行所属关系检查与恢复，不删除后来出现的外来文件。普通安装/重装继续原子发布并保持旧运行进程；独立升级用例则在原服务运行时重启，通过就绪和运行版本验证后才提交，否则恢复旧文件和运行状态。检查更新保持只读，详见 [内核更新](core-updates.md)。

服务适配层负责服务管理器的操作与定义验证。端口冲突、Mihomo 配置验证、API 就绪、引导历史及跨步骤回滚保留在应用层。服务处于 active 状态不能代替控制 API 就绪。

CLI 和 TUI 通过应用用例访问 `mihomo/controller`。应用层确定可信实例与 socket 对端身份，控制器封装 REST 和 WebSocket 协议并使用 `mihomo` 的监听和访问规则类型。状态快照在一次操作内复用 HTTP 连接，依次读取版本、代理、按需读取的 provider 信息以及运行配置。每次新建连接都核对 socket 对端的 PID，快照结束时关闭空闲连接。写操作和实时订阅单独拨号。Mihomo 的 Unix 监听使用 HTTP 服务处理 REST 和 WebSocket 两种调用。[Mihomo v1.19.33 控制器实现](https://github.com/MetaCubeX/mihomo/blob/v1.19.33/hub/route/server.go#L251-L295)

实时监控由 `app.StreamRuntime` 提供一个共享会话，分别保持 `/traffic`、`/memory`、`/connections`、`/logs` 四条独立 WebSocket；每个接口在应用内只有一个读取者，概览、连接页和日志页读取各自所需的最新数据。四类数据独立接收、记录时间并发布，不等待其他来源返回。每次内存连接只跳过一次 Mihomo 的人工首帧零；累计值直接取流量帧中的内核计数，不积分速率。流量、内存及连接源超过八秒无帧视为不可用，日志可无限静默；每个失败来源独立退避重连，成功握手单独通知，不伪造数据。版本在独立任务中按内核实例缓存；配置、代理和规则仍按需或必要低频刷新。

所有 WS 共用一个应用层归属/PID/安装身份检查器。检查在独立任务中执行，等待前台操作的文件锁不阻塞实时数据交付；检查结果独立发布，实例变化时先取消并等待旧读取者退出，再发布新身份并建立新连接。网络读取不持有应用锁。旧实例与旧会话的排队消息均被拒绝；来源失败只清除本来源的实时值。完整配置快照带服务观察时间，避免较迟返回的旧快照覆盖更晚的实时服务状态。连接关闭仍在应用锁内验证归属和精确 ID，仅关闭指定连接。

systemd 从同一次 `systemctl show` 读取 `MainPID`、`ExecMainPID` 和 `ExecMainStartTimestampMonotonic`。内置后端核对监护进程和内核身份，从本次启动记录取得单调时钟时间。TUI 用这两种后端提供的 `StartedAt` 在本地更新概览及内核管理页的运行时长。

## 页面与共享状态

TUI 只有一个 Bubble Tea Program。根 Model 持有应用快照、运行监控、导航、焦点、尺寸和前台任务生命周期。`update.go` 分发消息，`keys.go`、`pointer.go` 和 `input_routing.go` 保持模态窗口、快捷键和编辑器的输入优先级，`view.go` 组装统一页面外框。概览、设置、订阅、代理、连接、规则、日志各自持有页面状态，在相应文件中实现快捷键、控件动作和渲染。输入框、表格、视口、进度条继续使用 Bubbles，项目内共用菜单、页签、开关、搜索栏与对话框布局。

概览、日志和连接页共享实时会话。`tui/internal/connections` 根据已接收的快照维护连接历史和速率，连接页持有搜索、排序、暂停与详情交互。流量历史在内存中保留最近 60 秒、最多 128 点，按真实收帧时间绘图。日志保留最近 200 条脱敏记录，暂停时冻结显示快照。切页或打开弹窗后继续接收事件，实例身份变化时清理上一进程的数据。[日志](logs.md) · [连接](connections.md)

概览的网络卡按当前会话和实例能力显示系统代理、终端代理和主机 TUN。开关调用各自的应用用例，卡头「配置」进入设置页，再选具体项目打开弹窗。概览的订阅、路由、站点测速和出口 IP 各有独立的数据和焦点。导航切页保留各页的有效选择和滚动位置。[设置](settings.md) · [订阅](subscription-design.md) · [代理组](proxies.md)

全局通知按操作和资源记录进度及结果，在右上角按可用高度排列；新错误优先，正在查看的卡片保持原位。局部输入错误留在对应控件或弹窗内。[通知](notifications.md) · [模态对话框](tui-modals.md)

## 托管与安装

在 systemd 主机上，每个 Mihomo 由独立 user/system unit 直接启动，systemd 负责 cgroup、异常重启、停止超时与自启动。system unit 另调用安装时复制到受保护路径的同一个 lazyclash 程序，以有限内部命令执行启动检查、TUN 就绪和退出清理；不另发 helper，不在钩子中启动后台进程。普通系统代理不授予额外 capabilities，明确开启 TUN 后才加入 `CAP_NET_ADMIN CAP_NET_RAW`；网络归属记录按 namespace、实例及 invocation 绑定，冲突与外部变更拒绝自动接管。具体边界见 [内核托管与管理事务](service-scopes.md#内核托管与管理事务)。

安装、更新、配置与 TUN 事务仍由调用进程执行，持久 journal 支持即时回滚及下一次调用恢复。托管后端独立监督已启动的内核并调用退出钩子。管理事务的恢复由下一次应用调用执行。安装不自动 Start/Enable，用户实例不自动修改 linger，普通用户界面不请求提权。root 数据固定为 `/var/lib/lazyclash/lazyclash-mihomo`，用户使用 XDG 数据目录，两者不共享安装记录。

无 systemd 的 Linux 使用同一发行程序的内部命令运行每实例监护进程。稳定的 `installation/instance.json` 保存安装 ID 和托管方式，当前配置损坏时仍可核对归属。监护进程运行状态、进程身份和本次启动标识保存在 `builtin-service` 目录。系统实例的该目录由 root 管理。

平台服务适配器负责作用域、权限、启动和退出钩子，`app` 负责持久化运行意图和中断恢复。Linux 的 `/proc` 监听归属和网卡探测分别位于 `listener_proc_linux.go` 和 `bind_addresses_linux.go`。端口冲突及设置事务复用探测结果。文件锁的 Unix 实现在 `store/lock_unix.go`。[持久运行](runtime-lifecycle.md) · [权限边界](permissions.md)

未安装时，`tui/inline_install.go` 在 Overview 只呈现一张整行内核状态卡，复用 wizard 的检查、解析、预检与安装状态机。`wizard.inline` 与管理弹窗互斥，页面导航、焦点、滚动仍由概览管理；后台结果不会抢夺其他页面焦点。首屏只读查询最新稳定版，明确点击安装后才继续下载。摘要与编辑视图共享安装参数，平台和服务管理由当前实例确定。卡内按文件记录传输进度、活动时间与终态。安装包的可续传前缀按实例保存，重试时用 Range 和强 ETag 的 If-Range 校验响应。安装完成后保留结果。「查看概览」收起结果卡。「启动内核」复用概览的服务启动操作，仅在该次操作成功且最新快照确认内核运行后收起结果卡。设置页和安装向导共用下载弹窗。`download.Config` 将直连、GitHub 加速、指定代理或环境代理应用到版本查询、安装包探测及下载。弹窗单独维护草稿，后端成功保存之后才更新使用中的方式。

latest 安装和升级检查从官方 `version.txt` 固定稳定标签，指定版本安装直接固定用户输入的标签；再由 `release.Resolver` 按设备能力构造资源 URL，并以有限 Range 请求探测兼容候选。不存在 GitHub Release API 生产路径。下载器检查响应、大小、gzip 完整性和精确可执行版本，应用层继续负责配置验证、事务发布与回滚；不提供上游预期摘要或签名验证。本地安装记录中的摘要用于文件变化和恢复身份检测，不能冒充上游真实性证明。

## 终端代理集成

`internal/shellintegration` 独立管理用户的 Shell 安装、Linux 进程身份、pending 请求、正式会话、请求/回执和卸载日志；它不依赖内核 manifest 或服务恢复。`internal/app/terminal_proxy.go` 负责验证可信的运行内核、读取实际 Mixed Port 并保存当前 Shell 的意图，TUI 直接调用共享用例。已提交端口设置和可信运行时观测按 Home/Service namespace 发布端口，不使用全局代理 enabled 标志。

Shell 私有 Hook 保存原始变量并在提示符同步小型状态记录；source 阶段主动 attach/sync/finalize，普通提示符只读取状态文件。新会话等待默认启用时会调用有限时的内部端点检查，就绪后结束等待。CLI 仅在 Bubble Tea 返回后尝试打印一次激活命令。卸载采用恢复请求、Shell 回执、限时独立清理进程和持久待完成票据，不能在 Go 子进程中直接恢复父进程变量。协议、安装边界和支持限制见 [Shell Integration](shell-integration.md)。
