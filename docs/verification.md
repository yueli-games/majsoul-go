# 验证范围与复查

<!-- BEGIN SDK COUNTS -->
国际服中文 WebGL 包 `4.0.52`，资源 `0.16.306`。按不同的协议方法计数，与[接口索引](api.md)和 [README](../README.md) 同步生成。

目录共 500 项，其中 490 项属于当前协议，10 项已归档。[仅收录签名的 116 项](listed.md)没有调用入口。

离线模拟覆盖全部 374 个可调用方法，包括 25 个手写入口和 349 个生成方法。下表只统计当前版本的真实调用。

| 实测状态 | 查询 | 操作 | 会话 | 合计 |
| --- | ---: | ---: | ---: | ---: |
| `verified` | 0 | 0 | 2 | 2 |
| `rejected` | 0 | 0 | 0 | 0 |
| `pending` | 124 | 243 | 5 | 372 |
<!-- END SDK COUNTS -->

`4.0.51` 的两轮实测共有 31 个成功、2 个被拒，记录仅适用于当时的客户端包和资源版本。可用 `go run ./cmd/majsoul api -history` 或 `catalog.Method.History()` 查看逐版本记录。升级包或资源版本不会自动沿用旧结论。真实验证只覆盖当时的账号、合法参数及服务状态。空列表也是合法响应。成功不代表所有可选字段和历史活动都可用。

## 4.0.52 资源更新

2026-12-26 UTC，网页路由版本 `0.11.252.w`，资源 `0.16.306`。`Route.requestConnection` 和 `Lobby.login` 均实测成功。收到登录回执后直接断开，未调用其他账户接口。旧版账号查询记录保留在各自的资源版本下。

2026-12-16 UTC，在资源 `0.16.304` 上进行了一次只读登录。`login`、`fetchGamingInfo`、`fetchAccountInfo`、`fetchBagInfo`、`fetchReviveCoinInfo` 和 `fetchMonthTicketInfo` 均成功返回。登录回执有 `gold`，同一连接的两次本人资料查询均省略了该字段，仓库也未列出铜币。实测标记只表示接口返回成功。缺字段、显式零值、余额推送与回执的先后顺序另用离线测试验证，未进行真实购买或领取。

2026-12-16 11:34 UTC，网页路由版本 `0.11.252.w`，资源 `0.16.304`。免登录探测确认官方服务器接受 `Route.requestConnection`。本轮未登录或访问账户。旧资源的登录和查询结果仍可在历史记录中查看。

## 4.0.52 开服后实测

2026-12-16 06:07 UTC，网页路由版本 `0.11.252.w`，WebGL 包 `4.0.52`，资源 `0.16.303`。执行一次 `overview` 计划，握手、登录和 9 个查询全部成功。查询结束后直接关闭连接，没有重试或执行写入。仅记录版本、时间、方法和结果。

| 协议方法 | 核对范围 |
| --- | --- |
| `Route.requestConnection` | 官方网关接受本次连接 |
| `Lobby.login` | 登录、身份和初始账户快照 |
| `Lobby.fetchGamingInfo` | 当前对局状态 |
| `Lobby.fetchAnnualReportInfo` | 年度报告起止时间 |
| `Lobby.fetchSeerInfo` | 牌谱分析剩余次数及期限 |
| `Lobby.fetchSeerReportList` | 已有分析报告列表 |
| `Lobby.fetchAccountSettings` | 账号设置 |
| `Lobby.fetchCommentSetting` | 留言设置 |
| `Lobby.fetchModNicknameTime` | 上次改名时间 |
| `Lobby.fetchServerSettings` | 服务器设置 |
| `Lobby.fetchInfo` | 大厅快照成功解码，至少一个分项有效 |

`Lobby.fetchInfo` 只计一个 RPC。35 个可选分项各自的返回状态由 `Sections()` 判断，快照成功不会改变其他接口的实测标签。

## 一条命令做日常检查

```sh
go run ./internal/cmd/verify
```

从模块根目录运行。首次使用可先执行 `go mod download` 准备依赖。验证器依次检查依赖、重新计算方法文件和接口文档并与现有文件比对、执行 `go vet` 和乱序集成测试，任何检查失败均返回非零退出码。子进程关闭模块代理下载，测试通过 Go 的 `net.Pipe` 在内存中完成 TLS 握手和 HTTPS、WSS 收发，无需监听端口或访问 DNS，全部请求使用虚构账号和虚构响应，验证器不调用实测工具。

```sh
# 加上数据竞争和 protobuf 字节复查
go run ./internal/cmd/verify -race -protobuf

# 加上公开协议来源及两个外部客户端版本的交叉核对
go run ./internal/cmd/verify -race -protobuf -protocol-dir "$src" -references-dir "$src"

# 分开查看覆盖率与多轮竞态检查
go test -count=1 -coverpkg=.,./catalog,./lobby .
go test -race -shuffle=on -count=10 -timeout=150s .
```

`-protobuf` 要求本机安装指定版本的生成器。`-protocol-dir` 和 `-references-dir` 只读取本地文件，准备方式见[协议维护说明](protocol.md)。

### 自动化检查实际做了什么

1. 对照签名表、模块清单与未实现清单，检查重复、缺项、错误分类和访问权限。确认注册的方法集与测试服务器实际收到的方法集严格相同，并防止可调用数量低于 200。
2. 从 protobuf 描述符生成非空测试值，通过真实 Go 方法和本机 WebSocket 传输。覆盖嵌套消息、重复数值、负分、超过 32 位范围的有符号赛季分数、浮点、字节和多种错误字段位置。
3. 对 348 个带错误字段的生成方法和 5 个新增会话方法逐个模拟服务端拒绝，检查 `RPCError.Method` 和 `RPCError.Code`。唯一没有错误字段的维护查询使用畸形响应测试。其他手写入口另测登录拒绝、身份校验、牌谱结算、月卡切日、隐私裁剪和余额通知。
4. 对 243 个操作逐一验证越权调用会在本机被拒绝。对于只读、会话、未实现及归档方法，逐一检查其无法获取写入授权。另测空授权、未知方法、重复授权、请求为空及不同授权对象间的隔离。检查 4 种含访问令牌的回执在格式化和 JSON 编码时隐藏内容，显式取出后仍与预期一致。
5. 验证网关可信范围、维护、版本不兼容、错误帧、错序、断开、异地登录、排队超时和请求取消。完成回执后立即断开也不会覆盖已交付的结果。
6. 用公开配置缓存验证握手和登录边界。不支持的包、非官方域名、维护和限流都不能触发登录。模拟入口退役、首条线路超时或断开、其他线路可用、握手明确被拒与主动取消，检查切换仅发生在登录前，最终最多提交一次登录。验证定时开关可以在握手后中止提交、登录记录往返和脱敏、错误的资源指纹格式、重复商品及仓库数据缺失。
7. 混合模拟大厅快照中成功、缺失、分项被拒和没有错误字段的结果。验证对局查询丢弃连接令牌，登出失败可继续查询，成功登出会阻止排队的请求。

macOS arm64 上通过 Go 1.24.9、1.25.1、1.27.3 集成测试和 10 轮竞态检测。主包、`catalog` 和 `lobby` 合并的语句覆盖率为 88.1%，未把 `lq`、内部 protobuf 类型和开发命令计入。独立调用方也用三个版本编译并运行了 README 的离线示例。Windows 和 Linux amd64 做了交叉编译，未在目标系统上运行。

## 2026-12-16 接口扩充

本轮从原有的 205 个 `listed` 条目中完成 89 项，另接入 `4.0.52` 的全部 7 个新方法。合计增加 96 项，含 23 项查询、68 项操作和 5 项会话方法。新增牌谱分析与年度报告、问卷、匹配、寻觅、客户端诊断 5 个模块。旧目录中已实现的 278 项沿用原有入口。96 项中有 88 项也出现在网页对照里，签名全部一致。

| 4.0.52 新增接口 | 用途 | 权限 |
| --- | --- | --- |
| `Rankings.FetchPeakSeasonData` | 巅峰赛季进度与邀请状态 | 查询 |
| `Rankings.FetchSeasonInfo` | 赛季列表、起止时间、状态 | 查询 |
| `Rankings.FetchSeasonLeaderboard` | 赛季排行榜和本人排名 | 查询 |
| `Draws.FetchChestInfo` | 寻觅绑定、活动和折扣 | 查询 |
| `Rankings.ConfirmPeakSeason` | 确认赛季邀请 | 需授权 |
| `Rankings.SetRankDisplayPreference` | 修改段位展示偏好 | 需授权 |
| `Draws.ChestNewActivitySelect` | 选择活动奖池 | 需授权 |

[协议维护说明](protocol.md)记录了两个开源客户端快照的签名差异及版本复查流程。用相同输入重新生成声明、Go 类型、服务和手册，结果逐字节一致。差异工具检查了同版、正向升级、反向比较以及重复字段号等输入。控制台的未知状态和冲突参数、未知实测计划和不配对的授权参数也会在访问游戏之前被拒绝。

## 4.0.51 第二轮实测

2026-12-15 10:33 UTC，通过一次握手、一次登录和 17 次只读查询，共 19 个 RPC。成功的 15 项均为此前未实测的查询。握手和登录已经在第一轮计数。两项被拒的接口没有重试。

| 方法 | 结果 | 解释 |
| --- | --- | --- |
| `Lobby.fetchDailySignInInfo` | rejected · 2 | 固定快照将 2 命名为 `ERR_SYSTEM_ERROR`。通用系统错误无法确定具体原因。 |
| `Lobby.fetchAccountCharacterInfo` | rejected · 6 | 固定快照没有给出 6 的定义。实际原因未确认。 |

两项在目标快照、网页对照及两个外部客户端里都使用 `ReqCommon`，错误字段分别是 1 和 2。拒绝说明本次没有拿到可用业务结果，不能据此断言已下线。`Client.Characters` 是另一项已实测成功的雀士查询。

| Go 入口 | 成功的协议方法 | 用途 |
| --- | --- | --- |
| `Client.Titles` | `Lobby.fetchTitleList` | 已持有称号 |
| `Client.RandomCharacters` | `Lobby.fetchRandomCharacter` | 随机雀士与装扮池 |
| `Client.VIPRewards` | `Lobby.fetchVipReward` | 已领 VIP 奖励等级 |
| `Queries.Characters.FetchCommonView` | `Lobby.fetchCommonView` | 当前通用装扮 |
| `Queries.Characters.FetchAllCommonViews` | `Lobby.fetchAllCommonViews` | 全部装扮方案 |
| `Queries.Activity.FetchActivityList` | `Lobby.fetchActivityList` | 活动列表 |
| `Queries.Activity.FetchActivityInterval` | `Lobby.fetchActivityInterval` | 活动开放时段 |
| `Queries.Activity.FetchActivityBuff` | `Lobby.fetchActivityBuff` | 活动增益 |
| `Queries.Activity.FetchAccountActivityData` | `Lobby.fetchAccountActivityData` | 本人活动进度 |
| `Queries.Challenge.FetchChallengeInfo` | `Lobby.fetchChallengeInfo` | 挑战进度 |
| `Queries.Challenge.FetchChallengeSeason` | `Lobby.fetchChallengeSeason` | 挑战赛季 |
| `Queries.Rankings.FetchAchievementRate` | `Lobby.fetchAchievementRate` | 成就达成率 |
| `Queries.Inventory.FetchShopInterval` | `Lobby.fetchShopInterval` | 商店开放时段 |
| `Queries.Mailbox.FetchMaintainNotice` | `Lobby.fetchMaintainNotice` | 维护公告 |
| `Queries.Server.FetchServerMaintenanceInfo` | `Lobby.fetchServerMaintenanceInfo` | 功能和活动维护信息 |

## 4.0.51 第一轮实测

2026-12-15 04:26 UTC，先完成免登录握手，再经一次授权登录读取本人资料和助手的 12 项工具。按不同 RPC 计 16 项成功，含 14 个查询。前两轮的网页路由版本为 `0.11.252.w`，资源版本为 `0.16.299`。未执行真实写操作，没有保存账号资料、凭据、邮件、好友、牌谱或完整响应。

| Go 入口 | 协议方法 | 标签 | 检查范围 |
| --- | --- | --- | --- |
| `Probe` | `Route.requestConnection` | verified | 官方配置、WSS 握手、路由接受 |
| `Login` | `Lobby.login` | verified | 一次登录，校验本人身份和初始快照 |
| `Client.Profile` | `Lobby.fetchAccountInfo` | verified | 查询本人资料，核对登录身份 |
| `Client.Records` | `Lobby.fetchGameRecordList` | verified | `start=0, count=30`，仅本人结算 |
| `Client.RankStats` | `Lobby.fetchAccountStatisticInfo` | verified | 本人段位统计的累计和月度表 |
| `Client.Favorites` | `Lobby.fetchCollectedGameRecordList` | verified | 收藏上限、牌谱编号和时间 |
| `Client.DailyTasks` | `Lobby.fetchDailyTask` | verified | 每日任务进度和状态 |
| `Client.Bag` | `Lobby.fetchBagInfo` | verified | 仓库物品堆叠 |
| `Client.Shop` | `Lobby.fetchShopInfo` | verified | 杂货屋货架和购买记录 |
| `Client.Characters` | `Lobby.fetchCharacterInfo` | verified | 雀士、装扮和送礼计数 |
| `Client.Achievements` | `Lobby.fetchAchievement` | verified | 成就进度和分组记录 |
| `Client.Mailbox` | `Lobby.fetchMailInfo` | verified | 邮件数和未领取附件摘要 |
| `Client.Friends` | `Lobby.fetchFriendList` | verified | 友人状态统计 |
| `Client.ReviveCoin` | `Lobby.fetchReviveCoinInfo` | verified | 今日是否已领取 |
| `Client.MonthTicket` | `Lobby.fetchMonthTicketInfo` | verified | 月卡查询回执 |
| `Client.ServerTime` | `Lobby.fetchServerTime` | verified | 非零服务器时间 |

## 显式真实验证

```sh
# 默认仅预览，不读取凭据
go run ./internal/cmd/livecheck
go run ./internal/cmd/livecheck -plan overview

# 仅在本人明确授权、已离开对局且其他客户端没有任务运行时执行
go run ./internal/cmd/livecheck -plan overview -confirm-one-login -login-file "$MAJSOUL_LOGIN_FILE"
```

登录可能使其他设备下线。传入的是本机私有文件路径，文件首行为登录邮箱，第二行为 64 位十六进制登录摘要。请勿把凭据放进源码、项目目录、命令参数或测试数据。工具没有默认凭据路径，也不会自行登录。

[固定计划](../internal/cmd/livecheck/plan.go)每次只选一组。默认的 `standard` 包含第二轮的 17 项查询。`overview` 包含 9 项查询，依次检查当前对局、年度报告时间、牌谱分析额度与列表、账号设置、留言设置、改名时间、服务器设置和大厅综合快照。快照可能包含私人邮件、好友及充值相关数据，验证仅检查是否至少有一个有效分项。此项成功不代表所有分项都有返回。

新增 SDK 方法不会自动扩大任一计划。程序只登录一次，间隔约半秒逐项检查，不重试、不消费、不领取。发现活动对局、断线、协议损坏或身份失效时停止。输出限定为时间、公开版本、方法、状态和数字错误码的 JSON。任何项目失败或跳过均返回非零退出码，保留各项独立结果。

实测结果需人工核实再更新 [catalog/bindings.go](../catalog/bindings.go) 的观测记录。模拟测试、协议相符、命令退出成功或程序生成了方法，都不会自动升级为真实验证成功。
