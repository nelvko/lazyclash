# 代码结构与职责

Linux 提供两种独立实例：普通用户使用 user scope，root 使用 system scope。`sudo lazyclash` 选择 root 实例，不复制或切换原用户配置。两者支持普通代理，root 的系统实例经明确确认可开启整台主机的 host TUN；同一网络命名空间内管理权独占。范围与权限见 [服务 scope](service-scopes.md)。项目未发行，不增加旧 unit、manifest、目录布局或命令的兼容层。

lazyclash 的可执行程序入口位于根目录。`make build` 构建程序，`make package VERSION=dev` 生成 Linux amd64/arm64 归档和 SHA256SUMS。每个归档包含程序、当前用户安装脚本 `install.sh` 和 README。Cobra 子命令集中在 `internal/cli`。

```text
main.go                  程序入口与退出码
internal/
  cli/                   Cobra 命令、参数、标准输出与 Shell 入口
  tui/                   单一 Bubble Tea Program、导航、焦点、通知和全局任务
    pages/
      overview/          状态卡、出口 IP、站点探测和流量图
      proxies/           代理组、搜索、节点网格、浏览栈和测速会话
      profiles/          订阅网格、导入控件和拖拽
      connections/       连接采样、速率、历史、暂停、筛选、排序和列表
      rules/             规则读取、搜索、选中项和展开内容
      logs/              日志缓存、搜索、暂停、滚动锚点和正文
      settings/          设置卡片、页签、导航和行内编辑
    components/          按钮、开关、页签、选择菜单、搜索栏和空态
    layout/              终端单元格、命中区域、裁剪和组合
    theme/               色彩语义、ANSI 样式和终端调色板
  app/                   共享用例、安装归属、配置代际、事务和恢复
  preferences/           每实例偏好、默认值、站点校验和列表原子编辑
  profile/               Profile 名称和稳定 ID、元数据索引、订阅 YAML 文件及来源读取
  mihomo/                Mihomo 配置、内核执行身份与校验
    controller/          REST、WebSocket、代理和运行数据协议
    release/             发行版本、设备变体、续传和可执行版本核验
    geodata/             官方数据库、校验和、下载与格式核验
  service/               systemd 服务和 Linux 内置托管
    tun/                 Linux 网络命名空间、TUN 资源认领和生命周期钩子
  download/              下载路由、URL 脱敏和传输进度
  netprobe/              出口 IP 解码与站点响应探测
  procfs/                Linux 进程状态、命名空间和监听套接字
  store/                 实例数据路径、私有目录、原子替换和进程锁
  shellintegration/      Shell 启动文件、每会话请求和环境恢复
  desktopproxy/          桌面会话核验、代理配置接管和恢复
  localproxy/            本地代理地址与绕过规则
  i18n/                  语言选择和中英文展示资源
  diagnostic/            稳定诊断标识、安全参数和原始错误链
  termtext/              终端文本、URI 分行和字节单位
  editor/                外部编辑器命令解析与执行
  buildinfo/             发行版本
  testfixture/           测试夹具
scripts/                 Linux、PTY、打包和端到端验证
```

`main` 进入 `cli`，无子命令且具备终端时进入 TUI。两种入口直接调用 `app` 的共享用例。配置校验和实例归属由应用用例统一执行。终端框架和翻译资源由表现层使用。各包的导入方向由 `internal/architecture_test.go` 检查。

`app` 调用 `profile`、`preferences`、`mihomo`、`service`、`netprobe`、`shellintegration` 和 `desktopproxy` 等模块。Profile、偏好和服务使用 `store` 提供原子文件更新及实例锁。控制器使用 Mihomo 配置端的监听类型，发行解析使用内核版本语义和受限执行身份，配置构建使用 GeoData 默认目录。发行下载与 GeoData 下载共用 `download` 的路由和传输进度。取 IP 和站点响应之前，`app` 先验证内核归属、已确认的代理端口、凭据和本地源地址，再把 HTTP 客户端交给 `netprobe`。Linux 后端与 TUN 钩子共用固定系统目录中的管理程序查找。

TUI 的居中模态对话框共用底板和坐标转换，各页面保留自己的输入与操作逻辑。[模态对话框与预览入口](tui-modals.md)

TUI 和 Bubble Tea 通过 `go.mod` 共用固定提交的 Ultraviolet fork。宽字符行有变化时，渲染器先写新内容，再清理行尾。滚动将露出带背景色或反显的单元格时，渲染器在原位重绘，避免短暂露出终端底色。fork 也保留了跳过未变化宽字符行和恢复默认滚动边界的修复。`make test/check/race` 与 Linux 验证入口同时执行该依赖的测试。上游发布包含这些修复的版本后，可移除模块替换并运行中文滚动、右边界和缩放回归。[依赖源码](https://github.com/nelvko/ultraviolet/tree/9e1ad5955d41f8f226e974b02352f6478803e047) · [上游滚动修复 PR](https://github.com/charmbracelet/ultraviolet/pull/243)

语言属于展示层。CLI 在帮助与参数解析前选择语言，TUI 保存偏好成功后原地重绘，不重新构造输入框或重启内核。`i18n.Localizer` 按实例传入，零值保持英文，不使用可变全局语言。资源放在 `internal/i18n/locales/` 的成对 JSON 文件中，以稳定词条 ID 查找，缺失译文回退英文。新增词条需同步两种语言，`make i18n-check` 检查键、格式参数和代码引用。

TUI 卡片的固定英文标题使用 Title Case，例如 `Core Status`。状态和说明使用句式大小写，订阅和节点名称按原样显示。

业务错误可通过 `diagnostic.Error` 保留消息 ID、参数和 `errors.Is/As` 错误链，在 CLI/TUI 显示时格式化；下载错误仅提供已有脱敏分类。快照中的英文诊断字段供机器输出使用，`json:"-"` 的错误旁路保留动态参数的消息身份。固定诊断由展示层精确映射，未知外部诊断和内核日志保留原文。CLI 自行管理帮助渲染，覆盖根帮助、参数解析失败和设置偏好。

## 应用用例

应用包中的操作共享安装身份、进程锁和配置代际。以下文件分别处理事务中有明确变化原因的步骤。

- `app.go`：应用依赖、构造与共用锁入口。
- `core.go`：安装计划、共享暂存/校验/原子发布与内核事务恢复。
- `core_update.go`：独立只读版本检查、固定正式版升级目标、重启验证与回滚编排；版本文本和比较规则位于 `mihomo/release/update.go`、`mihomo/version.go`。
- `install.go`：首次安装的文件准备、发布、服务注册及提交编排。
- `installation.go`：安装记录、配置代际、文件树和所属关系。
- `system_data.go`：系统部署的 root 路径/文件权限、专用服务身份和 Mihomo 降权执行上下文。
- `recovery.go`：首次安装和配置应用的恢复日志与回滚。
- `profiles.go`、`profile_generation.go` 负责显式选用、发布配置代际、热加载及失败恢复。
- `profile_config.go`：固定构建配方、组合订阅源、全局及专属覆写与结构化编辑、调用内核校验。资料库查询和选用位于 `profiles.go`。
- `profile_import.go` 调用 `profile.ReadSource` 读取远程订阅或本地文件，再执行格式归一化与验证。来源包负责请求头、重定向策略和响应大小限制。
- `runtime.go`：端口检查、启动/停止/重启、API 就绪及节点选择。
- `monitor.go`：有超时的运行采样、活动连接列表与按 ID 关闭；网络采样期间不持有应用锁。
- `rules.go`：读取当前内核的规则，保留匹配顺序，查询前后校验服务及安装身份；不把规则加入高频监控快照。
- 应用层的 `providers.go` 核验规则与代理集合的内核归属、配置代际和 PID，并在锁外执行 HTTP 请求。`rule_providers.go`、`proxy_providers.go` 提供类型化元数据与更新用例。
- `profile_customization.go` 提供统一的订阅规则、节点和策略组草稿与候选预览。草稿按稳定 ID 和构建指纹校验，并复用配置应用和恢复事务。YAML 编辑通过 `profile_document.go` 处理。
- `internal/mihomo` 中的 `yaml_merge.go` 提供与业务字段无关的深度合并。`overrides.go` 处理 YAML 作用域和受管字段诊断。`config_edits*.go` 按规则文本或出站名称解析编辑意图，Builder 在汇合所有输入后检查引用。
- `logs.go` 核对内核身份并订阅私有 Unix socket 上的实时日志。`runtime_stream.go` 给 TUI 的共享监控会话提供日志、流量、内存和连接数据。
- `snapshot.go`：供界面和 CLI 使用的运行及安装状态。
- `preferences.go` 提供 CLI/TUI 的偏好读取和保存用例。`preferences` 包维护 `settings.json` 的数据、校验和原子更新。CLI、TUI 和终端代理读取同一设置文件；概览编辑站点列表时通过 `preferences.WebsiteList` 写入该文件，站点探测仍由应用用例核验运行中的代理。
- `settings.go` 定义运行设置和审阅结果。`settings_plan.go` 准备并验证修改。`settings_apply.go` 管理热更新或重启、发布与回滚。
- `listeners.go` 决定哪些监听地址可由当前操作复用。`procfs` 读取实际监听及进程归属，`installation.go` 核对配置代际和所有权。
- `state.go`：绑定安装的运行意图、自启动偏好、操作状态与差异；Stop 优先于配置恢复。
- `mode.go`、`capabilities.go`：模式持久化/动态应用和 user/system 能力边界。
- `tun.go`：显式 host TUN 配置与 unit 权限事务、就绪/回滚及有限服务生命周期入口。
- `profile_import.go` 负责导入，`profile_refresh.go` 负责刷新与来源变更，`profile_edit.go` 协调当前项编辑。首次导入先保存资料库，再发布已校验的配置。后续导入和非当前项更新只写资料库。手动选用与首次自动选用共用热加载和恢复流程。
- `removal.go`：验证停止、禁用与所属关系后移除内核，保留用户数据。

## 内核文件与服务注册

`profile.Repository` 分配稳定的随机 ID，`profile.Library` 查询名称并消解重名。`profiles.json` 仅保存订阅索引和元数据；原文、三类增量及覆写用独立 YAML 文件保存。运行代固定自己的已应用输入，不依赖之后下载的新版。刷新选中的 Profile 时先校验候选并协调提交新原文和运行代，应用失败保留之前接受的原文与运行代。运行中的实例按配置或 GeoData 变化热加载或重启，已停止的实例使用新代准备下次启动。[配置设计](subscription-design.md) · [验证说明](verification.md)

安装与升级共用内核暂存和版本校验。首次安装继续准备文件、发布目录并注册服务。文件准备生成默认配置并完成 Mihomo 验证；系统实例先准备专用非 root 身份，将版本探测和校验降权执行，发布目录和程序仍由 root 持有，只有独立 runtime 缓存可写。应用用例在同一个进程锁和恢复日志保护下发布文件，再注册指向已发布路径的服务，最后提交安装记录。注册失败或取消时执行所属关系检查与恢复，不删除后来出现的外来文件。普通安装/重装继续原子发布并保持旧运行进程；独立升级用例则在原服务运行时重启，通过就绪和运行版本验证后才提交，否则恢复旧文件和运行状态。检查更新保持只读，详见 [内核更新](core-updates.md)。

服务适配层负责服务管理器的操作与定义验证。端口冲突、Mihomo 配置验证、API 就绪、引导历史及跨步骤回滚保留在应用层。服务处于 active 状态不能代替控制 API 就绪。

CLI 和 TUI 通过应用用例访问 `mihomo/controller`。应用层确定可信实例与 socket 对端身份，控制器封装 REST 和 WebSocket 协议并使用 `mihomo` 的监听和访问规则类型。状态快照在一次操作内复用 HTTP 连接，依次读取版本、代理、按需读取的 provider 信息以及运行配置。每次新建连接都核对 socket 对端的 PID，快照结束时关闭空闲连接。写操作和实时订阅单独拨号。Mihomo 的 Unix 监听使用 HTTP 服务处理 REST 和 WebSocket 两种调用。[Mihomo v1.19.33 控制器实现](https://github.com/MetaCubeX/mihomo/blob/v1.19.33/hub/route/server.go#L251-L295)

实时监控由 `app.StreamRuntime` 提供一个共享会话，分别保持 `/traffic`、`/memory`、`/connections`、`/logs` 四条独立 WebSocket；每个接口在应用内只有一个读取者，概览、连接页和日志页读取各自所需的最新数据。四类数据独立接收、记录时间并发布，不等待其他来源返回。每次内存连接只跳过一次 Mihomo 的人工首帧零；累计值直接取流量帧中的内核计数，不积分速率。流量、内存及连接源超过八秒无帧视为不可用，日志可无限静默；每个失败来源独立退避重连，成功握手单独通知，不伪造数据。版本在独立任务中按内核实例缓存；配置、代理和规则仍按需或必要低频刷新。

所有 WS 共用一个应用层归属/PID/安装身份检查器。检查在独立任务中执行，等待前台操作的文件锁不阻塞实时数据交付；检查结果独立发布，实例变化时先取消并等待旧读取者退出，再发布新身份并建立新连接。网络读取不持有应用锁。旧实例与旧会话的排队消息均被拒绝；来源失败只清除本来源的实时值。完整配置快照带服务观察时间，避免较迟返回的旧快照覆盖更晚的实时服务状态。连接关闭仍在应用锁内验证归属和精确 ID，仅关闭指定连接。

systemd 从同一次 `systemctl show` 读取 `MainPID`、`ExecMainPID` 和 `ExecMainStartTimestampMonotonic`。内置后端核对监护进程和内核身份，从本次启动记录取得单调时钟时间。TUI 用这两种后端提供的 `StartedAt` 在本地更新概览的运行时长。

## 页面与共享状态

TUI 根 Model 持有应用快照、运行监控、导航、焦点、尺寸和前台任务生命周期。`update.go` 分发消息，`keys.go`、`pointer.go` 和 `input_routing.go` 定义模态窗口、快捷键和编辑器的输入优先级。`view.go` 组装页面外框。`pages/` 按功能收纳 Go 子包，每个子包可单独测试。

- `pages/logs` 持有最多 200 条脱敏记录、冻结快照、搜索输入和滚动锚点。页面处理局部按键和视口，向根 Model 请求移动焦点、打开级别菜单或重试共享数据流。
- `pages/connections` 持有采样、速率和最多 500 条会话历史，分离当前采集与暂停快照。它按字段筛选和排序，并为表格及窄屏列表生成可见行和命中区域。根 Model 协调连接详情、共享模态焦点和关闭请求，应用层在提交关闭前核验实际连接身份。
- `pages/overview` 持有概览卡片、路由展示选择、出口 IP 请求、站点探测与排序手势，以及流量图量程。根 Model 将内核与路由观测交给页面，并处理内联安装、站点编辑弹窗和跨页链接。
- `pages/proxies` 持有代理组展开和返回位置、搜索、排序、节点网格及测速会话。它根据视口返回固定表头、可见内容、焦点变化和操作请求。根 Model 打开提供者弹窗、发布通知并调用节点切换用例。
- `pages/profiles` 持有订阅网格、导入输入框、剪贴板请求和拖拽预览。根 Model 协调订阅编辑弹窗、前台写入及变更后的快照。
- `pages/rules` 持有异步查询、搜索、展开项和当前选择。跳转代理组时由根 Model 传递组名，再由代理页定位。
- `pages/settings` 持有页签、卡片导航、开关显示和行内数字编辑。根 Model 处理共享弹窗、应用审阅及保存。
- `tui/internal/providers` 为规则和代理页共用的 Provider 弹窗提供内容渲染、搜索、滚动、轮询与三并发更新队列。根 Model 协调弹窗开关和焦点。若在途请求晚于弹窗关闭返回，根 Model 仍按配置代际和进程刷新当前内核的规则或代理列表。
- `components` 负责实际复用的控件外观、可见区域和局部交互。输入框、表格、视口与进度条直接使用 Bubbles。`layout` 计算宽字符、裁剪和鼠标区域。`theme` 处理终端调色板与退化后的样式，页面保留自己的渲染和排版逻辑。

`components.Input` 包装 Bubbles 的单行输入框；`components.Segmented` 用于一组互斥选项，`components.Tabs` 用于内容页签，`components.SearchBar` 组合搜索输入、筛选控件与计数，不承担搜索逻辑。`components.Select` 表示单值选择框，`components.Menu` 表示操作菜单并提供两者共用的弹层布局和键鼠输入。TUI 根包中的 `Notification` 表示单条通知，队列和面板仍由根 Model 管理。

概览、日志和连接页共享同一实时会话。流量历史按真实收帧时间保留最近 60 秒、最多 128 点。切页或打开弹窗后数据继续接收，实例身份变化时拒绝上一进程的迟到结果。[日志](logs.md) · [连接](connections.md)

概览的网络卡按当前会话和实例能力显示系统代理、终端代理和主机 TUN。开关调用各自的应用用例，卡头「配置」进入设置页，再选具体项目打开弹窗。概览的订阅、路由、站点测速和出口 IP 各有独立的数据和焦点。导航切页保留各页的有效选择和滚动位置。[设置](settings.md) · [订阅](subscription-design.md) · [代理组](proxies.md)

全局通知按操作和资源记录进度及结果，在右上角按可用高度排列；新错误优先，正在查看的卡片保持原位。局部输入错误留在对应控件或弹窗内。[通知](notifications.md) · [模态对话框](tui-modals.md)

## 托管与安装

在 systemd 主机上，每个 Mihomo 由独立 user/system unit 直接启动，systemd 负责 cgroup、异常重启、停止超时与自启动。system unit 另调用安装时复制到受保护路径的同一个 lazyclash 程序，以有限内部命令执行启动检查、TUN 就绪和退出清理；不另发 helper，不在钩子中启动后台进程。普通系统代理不授予额外 capabilities，明确开启 TUN 后才加入 `CAP_NET_ADMIN CAP_NET_RAW`；网络归属记录按 namespace、实例及 invocation 绑定，冲突与外部变更拒绝自动接管。具体边界见 [内核托管与管理事务](service-scopes.md#内核托管与管理事务)。

安装、更新、配置与 TUN 事务仍由调用进程执行，持久 journal 支持即时回滚及下一次调用恢复。托管后端独立监督已启动的内核并调用退出钩子。管理事务的恢复由下一次应用调用执行。安装不自动 Start/Enable，用户实例不自动修改 linger，普通用户界面不请求提权。root 数据固定为 `/var/lib/lazyclash/lazyclash-mihomo`，用户使用 XDG 数据目录，两者不共享安装记录。

无 systemd 的 Linux 使用同一发行程序的内部命令运行每实例监护进程。稳定的 `installation/instance.json` 保存安装 ID 和托管方式，当前配置损坏时仍可核对归属。监护进程运行状态、进程身份和本次启动标识保存在 `builtin-service` 目录。系统实例的该目录由 root 管理。

平台服务适配器负责作用域、权限和启动退出钩子。`app` 负责持久化运行意图和中断恢复。`service/tun` 保存网络资源的认领记录并清理已核验的接口、路由和规则。内置监护和 Shell 集成共用 `procfs` 的进程状态、启动标识和命名空间读取，并分别校验进程归属和交互会话。TUN 与监听检查共用 `procfs` 提供的命名空间与套接字信息。网卡枚举位于 `app/bind_addresses_linux.go`。发行设备探测使用 `device_linux_amd64.go`，进程锁使用 `store/lock_unix.go`。[持久运行](runtime-lifecycle.md) · [权限边界](permissions.md)

未安装时，`tui/inline_install.go` 在 Overview 只呈现一张整行内核状态卡，复用 wizard 的检查、解析、预检与安装状态机。`wizard.inline` 与管理弹窗互斥，页面导航、焦点、滚动仍由概览管理；后台结果不会抢夺其他页面焦点。首屏只读查询最新稳定版，明确点击安装后才继续下载。摘要与编辑视图共享安装参数，平台和服务管理由当前实例确定。卡内按文件记录传输进度、活动时间与终态。安装包的可续传前缀按实例保存，重试时用 Range 和强 ETag 的 If-Range 校验响应。安装完成后保留结果。「查看概览」收起结果卡。「启动内核」复用概览的服务启动操作，仅在该次操作成功且最新快照确认内核运行后收起结果卡。设置页和安装向导共用下载弹窗。`download.Config` 将直连、GitHub 加速、指定代理或环境代理应用到版本查询、安装包探测及下载。弹窗单独维护草稿，后端成功保存之后才更新使用中的方式。

latest 安装和升级检查从官方 `version.txt` 固定稳定标签，指定版本安装直接固定用户输入的标签；再由 `release.Resolver` 按设备能力构造资源 URL，并以有限 Range 请求探测兼容候选。Mihomo 的安装和升级不请求 GitHub Release API；独立的 [lazyclash 客户端更新检查](settings.md#lazyclash-客户端更新与发布) 只在手动触发后查询自身的公开发行信息。下载器检查响应、大小、gzip 完整性和精确可执行版本，应用层继续负责配置验证、事务发布与回滚；不提供上游预期摘要或签名验证。本地安装记录中的摘要用于文件变化和恢复身份检测，不能冒充上游真实性证明。

## 终端代理集成

`internal/shellintegration` 独立管理用户的 Shell 安装、Linux 进程身份、pending 请求、正式会话、请求/回执和卸载日志；它不依赖内核 manifest 或服务恢复。`internal/app/terminal_proxy.go` 负责验证可信的运行内核、读取实际 Mixed Port 并保存当前 Shell 的意图，TUI 直接调用共享用例。已提交端口设置和可信运行时观测按 Home/Service namespace 发布端口，不使用全局代理 enabled 标志。

Shell 私有 Hook 保存原始变量并在提示符同步小型状态记录；source 阶段主动 attach/sync/finalize，普通提示符只读取状态文件。新会话等待默认启用时会调用有限时的内部端点检查，就绪后结束等待。CLI 在 Bubble Tea 返回后尝试打印一次激活命令。卸载时，CLI 按需启动独立进程以便父 Shell 先返回提示符，`shellintegration` 负责恢复请求、回执等待和清理。协议、安装边界和支持限制见 [Shell Integration](shell-integration.md)。
