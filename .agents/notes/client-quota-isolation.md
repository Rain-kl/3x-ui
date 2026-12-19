# 单入站超额断流诊断记录

2026-12-19 在面板 `774ee8a2` 和本地缓存的 Xray `26.11.9-feat.4` 上检查。使用临时 SQLite、进程内替代远端 Runtime 和只监听回环地址的独立真实核心，未连接生产面板。以下记录复现的是现有代码行为，验收目标见[隔离规格](../../docs/specs/client-quota-isolation.md)。

## 复现和证据

1. 既有 `TestClientInboundTraffic_AccountingAndDepletion`、`TestClientInboundTraffic_MasterSubNodeSyncAndModify` 和 `TestRestartToDropClients` 全通过。第一个检查入站 JSON 和全局用户，第二个甚至要求返回待重启的节点 ID。它们没有验证旁路用户长连接。
2. 用 Go 临时 overlay 构造 A、B 两名用户，账户总额各 1000 字节。仅 A 在一个远端入站达到 100 字节的单条额度，调用 `InboundService.AddTraffic(nil, nil)`。替代远端收到一次 `UpdateInbound`，还收到 `RestartXray`，`clientsDisabled=true`。默认 `restartXrayOnClientDisable=true`。
3. 对本地两个入站执行相同判定，入站仍启用，受限入站中 A 的 JSON 开关为假、B 为真。调用 `GetXrayConfig` 重新生成时两个入站却都包含 A 和 B。全局用户和统计开关仍为真，组装配置时没有取单入站限额判定。
4. 将超额后入站的 settings 作为主控下发内容交给另有两条本地入站的 `InboundService{FromNodeSync:true}.UpdateInbound`。在独立构造的子节点入站上，A 的账户和统计全局开关都变为假，重建的两条入站都只剩 B。该检查复用了测试数据库，覆盖服务方法，不覆盖主子节点之间的 HTTP 传输。
5. 本机真实 VLESS 核心同时建立 A-X、B-X、A-Y 三条回环 TCP 回显连接。按入站认证身份移除 A-X 后三条旧连接都能收发，新 A-X 失败，新 B-X 成功。以去掉 A-X 的配置重启进程后，B-X 和 A-Y 旧连接都断开，新 B-X 成功。此结果能解释同时掉线，不能据此推断生产环境持续不能重连的原因。

## 维护位置

- `internal/web/service/inbound_disable.go` 中 `singleNodeByInbound` 同时填充待推送节点和 `disabledNodeIDs`。后者通过 `inbound_traffic.go` → `inbound_node.go` → `internal/web/runtime/remote.go` → 子节点 `server.go` 进入 `RestartXray(true)`。
- `internal/web/job/{xray_traffic_job,node_traffic_sync_job}.go` 跟随 `clientsDisabled` 做本地非强制对账。它是否会重启取决于配置差异、待重启标记和 `restartToDropClients`。不可把每次本地调用都算作整机重启。
- `internal/web/service/xray.go` 通过 `client_link.go:ListForInbound` 读取全局记录和 flow。客户端状态由 `inbound_clients.go:enrichClientStats` 叠加原始用量，未给出单入站授权。主控下发到子节点时，`inbound.go:updateClientTraffics` 和 `client_link.go:SyncInbound` 会写共享开关。
- `internal/xray/api.go:RemoveUser` 使用入站作用域身份。定制核心的 `app/proxyman/command/command.go` 将请求交给协议的 `RemoveUser`，VLESS 的 `proxy/vless/inbound/inbound.go` 删除认证记录。

若现场表现为持续无法重连，按故障时刻核对节点实际版本、重启配置、PID 和启动日志、端口监听、入站自身总额与到期、两名用户的新握手结果。恢复前保留计数和配置证据。

## 修复与验证

主控把单条授权变更保存在成员的 quotaBlocked 标志中，保留 enable=false 供运行时剔除。归一化账户和共享统计识别此标志，重新生成配置时按入站读取。单入站计数不再进入账户重启事件，远端仍标脏并合并同一入站的最终快照。核心仓库提交 97a915e2 使用认证实例的生命周期关闭指定会话。

修复前三项服务回归分别捕获配置重建回放、错误的远端重启目标及错误的全局停用事件。修复后验证主控到子节点服务方法以及两个入站的最终配置。使用新编译的 26.11.9-feat.6 运行回环 VLESS，移除 A-X 后 A-X 旧连接及新认证失败，B-X、A-Y 既有连接仍能传输，新 B-X 成功。旧核心只阻断新认证，升级主控、子面板和核心后才完整生效。没有修改发布渠道，也没有对生产机执行升级。
