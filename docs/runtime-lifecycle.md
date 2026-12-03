# 持久运行与首发交付范围

Linux 支持普通用户的 user 代理和 root 的独立 system 实例。system Mihomo 使用专用非 root 账号；明确确认后可开启整台主机的 host TUN。`sudo lazyclash` 选择 root 实例，不复制原用户配置、不切换原服务。路径与权限见 [服务 scope](service-scopes.md) 和 [权限边界](permissions.md)。

systemd 主机使用独立的服务单元，无 systemd 的主机在启动内核时运行每实例监护进程 `lazyclash-watch`。监护进程与 TUI 分离。停止内核时监护进程也退出。桌面代理由本地图形登录中的客户端管理。退出、停机及恢复行为见[桌面代理](desktop-proxy.md)。主机 TUN 使用 root 的独立系统实例。项目未发行，不读取或迁移旧 unit、manifest 和部署布局。

## 安装、启动与自启动

```sh
# 普通用户，在真实 Linux 登录会话中执行
lazyclash install --core-version latest
loginctl enable-linger "$(id -un)"  # 仅 systemd 用户服务需要
lazyclash start
lazyclash status

# 管理员已安装到受保护路径：独立的 root system 实例
sudo /usr/local/bin/lazyclash install --core-version latest
sudo /usr/local/bin/lazyclash start
sudo /usr/local/bin/lazyclash status
```

安装只发布内核、默认配置与托管定义，保持停止，不 enable、不修改 linger。systemd 普通用户的 Start/Restart/Enable 要求 user manager 可用且 linger 已明确启用；root 通过系统 manager 操作，不依赖用户 bus 或 linger。内置托管从停止状态手动启动。systemd 设置页的开机自启开关只改变当前 unit 的自启动，不启动或停止现有进程。

手动 Stop 保持当前服务停止，直到显式 Start 或已启用的服务在下次 manager/机器启动时运行；希望开机后也停止时同时 Disable。用户实例使用 `$XDG_DATA_HOME/lazyclash` 或 `~/.local/share/lazyclash`，root 默认 `/var/lib/lazyclash/<service-name>`。自定义实例需同时隔离数据、unit 与端口，不能通过同名或 sudo 推断其他实例归属。[loginctl](https://www.freedesktop.org/software/systemd/man/latest/loginctl.html)

systemd unit 使用 `Restart=on-failure`、两秒重试、60 秒内最多五次启动、15 秒停止超时和私有 umask。明确 Stop 不触发自动重启；达到限速后显示 failed，修复后可对所属 manager 的 unit 执行 reset-failed 再 Start。归属检查拒绝路径、精确内容或 drop-in 与受管定义不符的 unit，不接管外部服务。[systemd.service](https://www.freedesktop.org/software/systemd/man/latest/systemd.service.html)

## 状态与管理事务

- **期望状态**：`runtime-state.json` 绑定安装 ID 与服务名，记录运行意图、自启动偏好及最近操作状态。缺少可信记录时为 unknown，不从一次观察伪造意图。
- **实际状态**：托管后端提供 ActiveState/SubState/PID、退出结果和重启次数。内置后端另外报告监护 PID，systemd 提供自启动状态；认证 Mihomo API 提供运行版本、模式、TUN 和代理组。保存的配置与当前运行值分开显示，差异报告为 Drift 或 TUN 状态异常。
- **操作结果**：启动先检查归属、配置、端口和当前作用域条件，保存意图并提交 job，再等待进程、API 与代理监听就绪。job 被接受不代表业务成功；观察被取消不撤回已托管进程。

配置、内核与 TUN 变更在应用锁和持久 journal 下执行。普通错误或取消尽力恢复旧配置、权限与先前运行状态，失败保留记录并明确报告。进程强制终止后，下次应用调用才核对并恢复遗留 journal；没有脱离客户端的事务执行器承诺立即完成未结束的管理操作。两种后端对已启动内核的监督和退出钩子均可独立运行。

重新打开 TUI 不自动 Start 或覆盖配置。独立 `stop-intent.json` 保存紧急停止意图，即使配置或其他状态损坏也优先尝试停止经验证的自有实例；只有通过预检查的明确 Start/Restart 才清除。恢复不得重启已明确停止的服务。

## TUN 的启动与退出

在受保护的系统安装上运行 `sudo /usr/local/bin/lazyclash`，在概览的网络设置中开关主机 TUN。

开启前明确确认整台主机的路由、DNS 以及其他用户和服务影响。停止时只保存下次启动策略，保持停止且不提前修改网络；运行时先停旧进程，再发布 unit 能力和配置并重启。普通系统代理无额外 capabilities；TUN 才授予专用服务账号 `CAP_NET_ADMIN CAP_NET_RAW`，停用后移除。

system unit 的 `ExecStartPre`、`ExecStartPost`、`ExecStopPost` 调用受保护 `installation/lazyclash` 的有限内部命令，分别检查/登记 TUN 管理权、等待并记录就绪、清理本次资源。直接 systemctl、自动重启和开机启动也经过这些钩子。同一 namespace 的其他管理者、已有 TUN 设备或保留路由区间阻止启动；不会自动抢占。明确停止原实例并确认清理后，再为目标实例开启；自启动也须相应明确调整。

退出钩子覆盖正常 Stop、异常退出和部分启动失败，只清理归属一致的设备、IPv4/IPv6 规则及路由。外部改动、无法确认的归属或清理失败保留记录供管理员处理。DNS 劫持发生在 TUN 内，不修改系统 resolver 或 `/etc/resolv.conf`；不承诺关闭 TUN 能撤销用户或其他 VPN 的网络变更。

## 模式、Profile 与缓存

代理页的路由模式切换在运行时 PATCH 并读回，配置代际同时保存；停止时仅保存。显式模式和 TUN 策略在 Profile 应用后保留。

选择节点后，lazyclash 从控制 API 确认当前运行值。订阅或用户覆写中的 `profile.store-selected` 决定 Mihomo 是否在重启或重新加载配置时恢复所选节点。省略该字段时沿用内核默认行为。显式设为 `false` 时仍可切换当前节点。

同一实例的所有订阅共用 Mihomo 的运行目录 `installation/runtime`。启用选择缓存时，如果另一份订阅中有同名策略组，而且组内仍有已保存的节点，Mihomo 可能恢复这个选择。[Mihomo 缓存配置](https://wiki.metacubex.one/en/config/general/#cache)

在订阅页导入、更新或选用 Profile。首次导入自动选用，随后导入保留当前选择。切换配置优先热加载，需更换 GEO 来源或活动库时受控重启。内核原本停止时保持停止。更新当前订阅时，有效配置发生变化会自动重载，失败会保留原有内容和运行配置。卸载前在内核管理中关闭开机自启，再运行 `lazyclash stop` 和 `lazyclash uninstall`。卸载会保留用户订阅和偏好。

通过 `shell env` 手动导出的变量由父 Shell 管理。如需在停止内核后清理，可执行 `eval "$(lazyclash shell env --unset)"`。

## 可重复验收

```sh
make check
make race
make package VERSION=dev
./scripts/verify-linux.sh YOUR_DEDICATED_VM
./scripts/e2e.sh YOUR_DEDICATED_VM --download-method environment
./scripts/service-scopes-e2e.sh YOUR_DEDICATED_VM /absolute/packaged/lazyclash /absolute/vm/mihomo
```

普通用户代理、root 系统部署与 host TUN 使用各自的真实测试入口，隔离数据目录、服务名和端口，检查并清理自有资源。双作用域完整验收仍需真实 Mihomo、设备、IPv4/IPv6 路由、DNS、失败恢复与 Stop 清理，当前运行进度和已通过范围见 [验证记录](verification.md)。SSH 最后会话注销、机器重启和其他平台分别验证；PTY SIGHUP、linger 检查、单元测试或交叉编译均不能代替这些结论。
