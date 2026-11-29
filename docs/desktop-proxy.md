# Linux 桌面系统代理

在概览的「网络设置」中选择「系统代理」，即可为遵循 GNOME 桌面代理的应用设置代理。选择「配置」进入设置页，可查看桌面、状态和已接管的端口，Esc 返回原入口。系统代理、终端代理和虚拟网卡各自独立。关掉系统代理后，只要当前会话仍有管理能力，开关就会保留。

## 会话和范围

GNOME 配置归桌面登录账号所有，同一账号的其他 GNOME 会话也可能读到该设置。普通用户管理自己的桌面。root 本人登录图形桌面时可管理 root 的桌面。直接 sudo、sudo 登录 Shell 和 SSH 都隐藏系统代理；同一 UID 同时有 SSH 和桌面登录时，也只接受本地图形会话发起的操作。

lazyclash 使用调用进程在 logind 中的会话，核对账号、seat、登录类型和活动状态。用户级 systemd 可由多个登录共用；位于登录 scope 以外的终端会隐藏开关，即使它继承了某个桌面的环境。用户总线必须位于该 UID 的运行目录。SSH 转发、无法归属的终端复用器、后台服务、只读设置以及自定义 dconf 数据库均不提供开关。服务 scope 只决定可管理的内核和 TUN。

GNOME 需要系统 Python 3 的 PyGObject/GIO、桌面代理 schema 及可写的 dconf 后端。程序仅支持账号默认的 HOME、配置目录和用户总线。桌面应用是否采用代理由应用决定。KDE 的 KConfig 工具支持读写 `kioslaverc`；KF5 KIO 的重载和 KF6 Qt/libproxy 的消费路径有各自的条件，当前版本在 Plasma 中隐藏开关。[GNOME 代理 schema](https://github.com/GNOME/gsettings-desktop-schemas/blob/master/schemas/org.gnome.system.proxy.gschema.xml.in) · [KDE 代理架构](https://github.com/KDE/kio-extras/blob/master/kcms/proxy/README.md)

## 开启、还原与外部修改

开启要求当前桌面代理模式为关闭，Mihomo 服务归本实例所有，并通过控制 API 确认混合端口。lazyclash 检查本机绑定和访问规则，还会在 127.0.0.1 上协商一次免认证 SOCKS5 连接。HTTP、HTTPS 和 SOCKS 使用同一混合端口，FTP 通过 SOCKS 回退。桌面已有的绕过项保留，并补齐 localhost、127.0.0.1 和 ::1。Shell 的环境和 TUN 策略仍由各自的开关管理。

接管前会将受管键的原值、是否有用户覆盖、实例归属和接管端口写入账号私有的 `~/.config/lazyclash/desktop-proxy/gnome.json`。写命令通过 GSettings 批量提交并在新进程读回。界面显示「已应用」需要桌面读回和运行端口都匹配。关闭时恢复原来的用户覆盖，原本继承默认值的键恢复为继承。记录只在接管和恢复期间保留。

原来已启用的手动代理或 PAC、其他实例的接管，以及已经被外部修改的受管键都会阻止自动覆盖。若接管期间用户编辑了桌面设置，详情可解除本实例的接管并保留整套当前配置。写入前会再次比较受管值；GSettings 的外部写入者不共享 lazyclash 的锁，同时提交时仍存在最后一次比较与提交之间的竞争窗口。端口切换或还原中断后，下一次本地图形操作会依据日志和实际值判断可继续的操作。

## 内核生命周期

| 事件 | 桌面行为 |
| --- | --- |
| 从本地图形会话明确停止 | 确认内核停止后，恢复仍由本实例接管的桌面设置。再次启动需要手动打开已关闭的系统代理。 |
| 重启、修改混合端口或重新加载设置 | 本地重启及端口设置提交后核对端点。TUI 和 `status --json` 读取快照时，也会用实际端口校正仍匹配的接管记录。新监听暂时无法确认时显示不可用，仍可手动关闭。 |
| 从 SSH 停止、卸载或改端口 | 操作只影响内核。回到可管理的桌面读取状态后，确认停止或卸载就还原，确认新端口就更新。 |
| lazyclash 退出、崩溃，或内核异常退出 | 桌面配置会保留。内核由 systemd 负责重启；它恢复同一监听后，桌面应用可以继续连接。下一次桌面快照会处理已确认的停止、失败或端口变化。 |
| 系统重启 | 桌面数据库和归属记录都持久保存。登录后若内核已自启且端口相同，可继续使用；否则下一次可管理的桌面快照按实际状态还原或更新。 |

在没有本地 lazyclash 客户端观察的时段，旧代理可能继续指向尚未启动或已经停止的内核。桌面与内核分别提交；若内核变更已成功而桌面同步失败，界面保留内核的实际结果并显示桌面错误。

## 验证

在一次性 Debian 12 arm64 虚拟机的 GNOME Flashback 3.46、Metacity、Xvfb 和 xterm 中，独立 GIO 客户端验证了 HTTP、HTTPS、FTP 和 SSH 的代理解析，切换端口后读到新地址。localhost、127.0.0.1 和 ::1 均直连，关闭后恢复原配置。在真实用户 unit 和 Mihomo v1.19.33 上验证了启动、重启、混合端口变更、订阅重载与停止。

同一 UID 的本地图形登录与 sshd 登录同时存在时，从 SSH 复制桌面环境并清除 SSH 标志仍无法接管。真实 sudo、sudo -i 和 root 本人图形登录按各自归属处理。经共享 systemd 用户管理器启动、无法证明登录归属的 xterm 隐藏开关。Wayland 会话条件有回归用例，尚未在实际 Wayland 合成器中验收。

在内核未设自启的情况下重启专用虚拟机，重新登录后确认桌面仍使用持久化的手动代理。首次本地快照观察到内核停止，删除归属记录，恢复后的 dconf 配置与开启前逐字节相同。

KDE KConfig5 的隔离配置能由命令行写入和读回；独立的 libproxy 0.4.18 工厂能识别手动代理、本机绕过和关闭。同一秒内更改端口时，已经运行的工厂仍返回旧端口，新工厂返回新端口。完整 Plasma、KF6 和 Qt 应用的重载尚未验收。[KDE 解析器实现](https://github.com/libproxy/libproxy/blob/0.4.18/libproxy/modules/config_kde.cpp)

两个显式验收入口仅供专用测试账号使用，会临时修改该账号的桌面代理。后者还会创建和清理独立命名的用户服务。

```sh
LAZYCLASH_TEST_DESKTOP_PROXY=session go test ./internal/desktopproxy -run '^TestGnomeSessionIntegration$' -v
LAZYCLASH_TEST_DESKTOP_MIHOMO=/absolute/path/to/mihomo go test ./internal/app -run '^TestLiveGNOMESystemProxy$' -v
```
