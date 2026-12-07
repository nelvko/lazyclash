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

首次安装发布内核、默认配置和托管定义，内核保持停止。systemd 用户服务启动、重启和启用自启前需明确配置 linger。root 的系统服务通过系统 manager 操作，内置托管从停止状态手动启动。systemd 设置页的开机自启开关只改变当前 unit 的自启设置。

手动 Stop 保持当前服务停止，直到显式 Start 或已启用的服务在下次 manager/机器启动时运行；希望开机后也停止时同时 Disable。用户实例使用 `$XDG_DATA_HOME/lazyclash` 或 `~/.local/share/lazyclash`，root 固定使用 `/var/lib/lazyclash/lazyclash-mihomo`。测试夹具显式隔离数据、unit 与端口。[loginctl](https://www.freedesktop.org/software/systemd/man/latest/loginctl.html)

systemd unit 使用 `Restart=on-failure`、两秒重试、60 秒内最多五次启动、15 秒停止超时和私有 umask。明确 Stop 不触发自动重启；达到限速后显示 failed，修复后可对所属 manager 的 unit 执行 reset-failed 再 Start。归属检查拒绝路径、精确内容或 drop-in 与受管定义不符的 unit，不接管外部服务。[systemd.service](https://www.freedesktop.org/software/systemd/man/latest/systemd.service.html)

## 状态与管理事务

- **期望状态**：`runtime-state.json` 绑定安装 ID 与服务名，记录运行意图、自启动偏好及最近操作状态。缺少可信记录时为 unknown，不从一次观察伪造意图。
- **实际状态**来自托管后端的进程状态、PID、退出结果和重启次数。内置后端另外报告监护 PID，systemd 报告自启状态。应用通过实例私有 Unix socket 核对内核 PID 后，读取运行版本、模式、TUN 和代理组。保存的策略和实际值不同时，界面显示对应差异。
- **操作结果**：启动先检查归属、配置、端口和当前作用域条件，保存意图并提交 job，再等待进程、API 与代理监听就绪。job 被接受不代表业务成功；观察被取消不撤回已托管进程。

配置、内核与 TUN 变更在应用锁和持久 journal 下执行。普通错误或取消尽力恢复旧配置、权限与先前运行状态，失败保留记录并明确报告。进程强制终止后，下次应用调用才核对并恢复遗留 journal；没有脱离客户端的事务执行器承诺立即完成未结束的管理操作。两种后端对已启动内核的监督和退出钩子均可独立运行。

重新打开 TUI 不自动 Start 或覆盖配置。独立 `stop-intent.json` 保存紧急停止意图，即使配置或其他状态损坏也优先尝试停止经验证的自有实例；只有通过预检查的明确 Start/Restart 才清除。恢复不得重启已明确停止的服务。

## TUN 的启动与退出

在受保护的系统安装上运行 `sudo /usr/local/bin/lazyclash`，在概览的网络设置中开关主机 TUN。

开启前明确确认整台主机的路由、DNS 以及其他用户和服务影响。停止时只保存下次启动策略，保持停止且不提前修改网络；运行时先停旧进程，再发布 unit 能力和配置并重启。普通系统代理无额外 capabilities；TUN 才授予专用服务账号 `CAP_NET_ADMIN CAP_NET_RAW`，停用后移除。

system unit 的 `ExecStartPre`、`ExecStartPost`、`ExecStopPost` 调用受保护 `installation/lazyclash` 的有限内部命令，分别检查/登记 TUN 管理权、等待并记录就绪、清理本次资源。直接 systemctl、自动重启和开机启动也经过这些钩子。同一 namespace 的其他管理者、已有 TUN 设备或保留路由区间阻止启动；不会自动抢占。明确停止原实例并确认清理后，再为目标实例开启；自启动也须相应明确调整。

TUN 就绪始终要求 IPv4 策略规则和路由。Mihomo 为 TUN 网卡分配全局 IPv6 地址时，IPv6 策略规则和路由也须就绪。

TUN 启动后，lazyclash 在本机通过 TUN 发起一次 TCP 握手。探测失败时，若系统日志记录了 UFW 拦截发往本次 Mihomo 监听端口的流量，通知会指出 UFW 和网卡名称。缺少匹配的日志时只报告探测失败。提示显示在操作通知、TUN 设置及 `status` 和 `doctor` 中。探测结果不影响服务启动，也不会修改防火墙规则。

退出钩子覆盖正常 Stop、异常退出和部分启动失败，只清理归属一致的设备、IPv4/IPv6 规则及路由。外部改动、无法确认的归属或清理失败保留记录供管理员处理。DNS 劫持发生在 TUN 内，不修改系统 resolver 或 `/etc/resolv.conf`；不承诺关闭 TUN 能撤销用户或其他 VPN 的网络变更。

## 模式、Profile 与缓存

在概览或代理页切换路由模式时，系统会保存配置，再通过 PATCH 应用到运行中的内核并回读确认。内核停止时可在概览预设下次启动的模式。内核运行但模式读取失败时，点击概览「路由策略」里高亮的模式即可重新应用当前保存值。如果请求失联且原进程仍可能应用旧请求，恢复流程会按已保存的配置受控重启。显式模式和 TUN 策略在 Profile 应用后保留。

选择节点后，lazyclash 从控制 API 确认当前运行值。订阅或用户覆写中的 `profile.store-selected` 决定 Mihomo 是否在重启或重新加载配置时恢复所选节点。省略该字段时沿用内核默认行为。显式设为 `false` 时仍可切换当前节点。

同一实例的所有订阅共用 Mihomo 的运行目录 `installation/runtime`。启用选择缓存时，如果另一份订阅中有同名策略组，而且组内仍有已保存的节点，Mihomo 可能恢复这个选择。[Mihomo 缓存配置](https://wiki.metacubex.one/en/config/general/#cache)

首次导入会自动选用，内核已停止时保持停止。后续导入和刷新其他订阅只更新资料库。切换订阅优先在原进程热加载，需要更换 GEO 来源或数据库时受控重启。刷新当前订阅时，下载或校验失败会保留旧记录。校验成功后先保存新内容，再更新运行配置。有效配置变化时，运行中的实例热加载，替换活动 GeoData 时受控重启。运行更新失败会尝试恢复上一运行代，资料库保留新版，再次刷新可重试。已停止的实例准备下次启动配置。[订阅设计](subscription-design.md)

卸载前，已启用 systemd 自启的实例需先在内核管理中关闭自启。运行 `lazyclash stop` 和 `lazyclash uninstall` 可以卸载内核并保留订阅及偏好。

在 Dash 或 Nushell 中使用手动终端代理后，可从概览复制恢复命令，在同一终端恢复原值。内核停止后仍可恢复。

## 运行验证

Linux 全包、systemd 用户服务、双作用域 host TUN 和内置托管分别使用隔离的实例验证。具体入口、参数和 Mihomo 依赖见[验证说明](verification.md)。
