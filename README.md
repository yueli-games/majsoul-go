# majsoul-go

面向雀魂国际服中文 WebGL 的非官方 Go SDK。需要 Go 1.24 或更新版本。模块为 `github.com/yueli-games/majsoul-go`，主包为 `majsoul`。

[中文接口索引](docs/api.md) · [未实现清单及原因](docs/listed.md) · [验证记录和复查命令](docs/verification.md) · [协议来源和生成流程](docs/protocol.md)

<!-- BEGIN SDK COUNTS -->
**374 个不同的 RPC 已有可调用的 Go 方法**，分布在 31 个模块中。包括 124 个查询、243 个需要单独授权的操作和 7 个会话接口。

目录共 500 项。实测状态只统计客户端包 `4.0.52` 和资源 `0.16.306`。旧版本结果可用 `api -history` 查看。

| 标签 | Go 常量 | 数量 | 调用情况 |
| --- | --- | ---: | --- |
| `verified` | `catalog.StatusVerified` | 2 | 真实服务成功返回，SDK 已解析 |
| `pending` | `catalog.StatusPending` | 372 | 已有实现，124 个查询、243 个操作和 5 个会话接口待当前版本实测 |
| `rejected` | `catalog.StatusRejected` | 0 | 已发起真实调用，服务器拒绝，保留日期和错误码 |
| `listed` | `catalog.StatusListed` | 116 | 有签名，没有调用入口，`Method.Reason` 标明原因 |
| `archived` | `catalog.StatusArchived` | 10 | 只在历史对照快照出现，没有调用入口 |
<!-- END SDK COUNTS -->

`Method.Implemented()` 说明有 Go 绑定。`Method.Status` 说明验证结果。`HasSchema` 只说明目标协议里同时有请求和响应消息定义。**写入操作全部只在本地模拟环境验证过**。使用者需根据实际服务、账号、活动时间、权限和所需道具判断是否适用。

## 从接口目录开始

在项目目录运行以下命令。`api` 离线查目录，首次编译可能需要下载 Go 依赖。

```sh
go run ./cmd/majsoul api -summary
go run ./cmd/majsoul api -modules
go run ./cmd/majsoul api -history -status rejected
go run ./cmd/majsoul api -history fetchInfo
go run ./cmd/majsoul api -reasons
go run ./cmd/majsoul api -reason game
go run ./cmd/majsoul api -module Reports
go run ./cmd/majsoul api 牌谱
go run ./cmd/majsoul api -module Rewards -access write
go run ./cmd/majsoul api -access read -status verified
go run ./cmd/majsoul api -status rejected -json
go run ./cmd/majsoul api -status archived
```

`go run ./cmd/majsoul probe` 单独检查公开配置和网关握手，不登录。`api` 和 `probe` 都不读取账号凭据。

## 接入另一个 Go 模块

在调用方的 Go 模块目录安装 SDK。Go 会把选定提交对应的版本和校验和记入模块文件。

```sh
go get github.com/yueli-games/majsoul-go@main
```

把以下程序保存为 `main.go`，再执行 `go mod tidy` 和 `go run .`。`main` 只读目录，其他函数展示了实际查询的签名。

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/yueli-games/majsoul-go"
	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/lq"
)

func main() {
	m, ok := catalog.Lookup(catalog.FetchActivityList)
	if !ok || !m.Implemented() {
		log.Fatal("未提供活动列表查询")
	}
	fmt.Println(m.GoName, m.Summary, m.Access, m.Status, m.VerifiedOn)
	counts := catalog.Summarize(catalog.List())
	fmt.Println("可调用", counts.Implemented, "已实测通过", counts.Verified)
}

// 由应用传入已登录的客户端。示例 main 只查目录。
func activities(ctx context.Context, c *majsoul.Client) (*lq.ResActivityList, error) {
	return c.Queries().Activity.FetchActivityList(ctx)
}

func record(ctx context.Context, c *majsoul.Client, uuid string) (*lq.ResGameRecord, error) {
	return c.Queries().Records.FetchGameRecord(ctx, &lq.ReqGameRecord{
		GameUuid:            uuid,
		ClientVersionString: c.Version().ClientString(),
	})
}

// 一次请求，保留每个分项的返回状态。不要打印原始快照。
func overview(ctx context.Context, c *majsoul.Client) ([]lq.InfoSection, error) {
	info, err := c.Queries().Account.FetchInfo(ctx)
	if err != nil {
		return nil, err
	}
	return info.Sections(), nil
}
```

- **常用查询**直接调用 `client.Profile(ctx)`、`client.DailyTasks(ctx)` 或 `client.Records(ctx, 0, 30)`，返回整理过的业务类型。
- **模块查询**通过 `client.Queries()` 访问，例如 `q.Activity.FetchActivityList(ctx)`。请求类型为 `ReqCommon` 时无需传请求对象，其他方法接收对应的 `*lq.Req…`，返回 `*lq.Res…` 和 `error`。
- **状态筛选**使用 `catalog.List(catalog.StatusPending, catalog.StatusRejected)`。`catalog.Lookup` 按精确的 `Service.method` 名称查找。`catalog.Summarize` 可以汇总筛选结果。
- **版本记录**调用 `m.History()` 查看不同客户端包和资源版本的回执日期与错误码。`obs.Current()` 判断记录是否对应当前版本。不会沿用旧版的实测标签。
- **未实现原因**使用 `m.Reason.Description()` 查看中文说明。程序可用 `m.Reason == catalog.ReasonSchema` 等条件筛选。

## 大厅综合查询和牌谱分析

`client.Queries().Account.FetchInfo(ctx)` 只发一次请求。协议定义了 35 个可选分项，包括仓库、商店、活动、月卡、雀士、巅峰赛、寻觅和收藏牌谱。先处理整个请求的错误，再检查 `info.Sections()` 中各项的 `OK()`。例如 `bag_info` 成功时用 `info.GetBagInfo()` 取仓库数据。`Present == false` 表示服务未返回这一项，`Code != 0` 表示该分项被拒。可以保留未更新分项的原值。SDK 不补发请求。个人铜币和每日任务仍分别用 `Profile` 和 `DailyTasks` 查询。

`client.Queries().Reports` 提供年度报告时间、牌谱分析额度、报告列表和指定牌谱的报告。创建分析报告可能消耗次数，须单独授权 `catalog.CreateSeerReport`。

## 赛季和寻觅

`client.Queries().Rankings.FetchPeakSeasonData(ctx)` 可查巅峰赛季 MR、场次、排名和邀请状态。`FetchSeasonInfo` 接收赛季类型，`FetchSeasonLeaderboard` 接收类型、赛季编号和统计维度。分数使用 `int64`。`client.Records` 中的 `PeakSeasonID`、`PeakCategory`、`OriginMR` 和 `FinalMR` 来自本人的对局。

`client.Queries().Draws.FetchChestInfo(ctx)` 查询寻觅绑定、活动和折扣。确认巅峰赛季邀请、修改段位展示偏好和选择寻觅奖池都是独立的写操作。

## 会话与写入权限

**登录可能让其他设备下线。请先结束对局。** 由应用取得凭据并明确发起一次登录。

```go
cred, err := majsoul.NewCredentials(email, password) // password 为 []byte
clear(password) // 由拥有这块缓冲区的调用方清理
if err != nil {
    return err
}
client, err := majsoul.Login(ctx, cred)
if err != nil {
    return err
}
defer client.Close()
```

已有登录摘要时使用 `majsoul.NewCredentialsFromDigest`，其输入为 64 个十六进制字符。摘要等同于登录密码，应按凭据保护。SDK 不主动读取助手的登录文件，客户端不会持有登录凭据。

`Client.Close()` 只关闭连接。`Client.Logout(ctx)` 明确请求登出，收到成功回执后会在放行排队请求前关闭会话。服务端拒绝登出时，调用方仍可继续使用有效连接。`ConfirmLogin`、`RouteHeartbeat`、`LobbyHeartbeat` 和 `LoginBeat` 均需显式调用，SDK 不自动发送心跳或后续确认。

### 客户端集成

- `DiscoverGateway(ctx)` 从官方站点读取网页路由、客户端包和 WebGL 登录资源版本。可缓存 `Gateway`，读回后用 `Validate()` 做本地检查，再用 `gateway.RefreshPackage(ctx)` 检查独立的包更新。`gateway.Probe(ctx)` 和登录都会核对实时资源指纹，变化时重新解析版本。探测只做握手，不登录。
- 登录后用 `client.Gateway()` 更新公开缓存，用 `client.Version()` 查看实际版本。目录中的版本只表示[协议核对基准](docs/protocol.md)，新版不会继承旧版的实测标签。
- `LoginWithOptions(ctx, cred, majsoul.LoginOptions{Gateway: &gateway, BeforeLogin: check})` 每次都先查询维护和线路状态。`check` 的类型为 `func() error`，握手成功后执行一次。它返回错误时，SDK 立即断开，不发送登录请求。可用于在定时任务提交登录前复查开关与时间。
- 线路查询返回 HTTP 404 或 410 时可用 `errors.Is(err, majsoul.ErrRouteRetired)` 识别。此时尚未提交登录。登录被服务器拒绝会返回 `*majsoul.RPCError`，SDK 不会重试。
- 如需保存登录摘要，显式调用 `cred.ExportLoginRecord()`，用完清空返回的字节。该记录包含邮箱和等同密码的摘要，须由应用负责私密存储。读回后用 `majsoul.ParseLoginRecord(record)` 还原，禁止输出记录。
- `DXTBundleHash(ctx)` 返回整套资源指纹。`DXTShopHash(ctx)` 单独计算杂货屋商品表的 SHA-256。应用应在购买前与已核对的商品表比对，并查询账户实际库存。`SameGameDay(a, b)` 可判断缓存是否跨游戏日。
- 在预留预算等本地操作前调用 `client.CheckWriteVersion(ctx)` 复查当前连接。资源已切换时该连接关闭。对新资源，`Actions` 会先核对相关协议声明，有变化时返回 `ErrWriteVersion`。这些检查不会代替具体操作的授权。

### 独立网络配置与免登录检测

`majsoul.NewNetwork(majsoul.NetworkOptions{})` 使用独立连接池，默认直连。传入 `Proxy: http.ProxyFromEnvironment` 时使用环境变量，也可以传入 `http.ProxyURL(u)` 指定 HTTP 或 SOCKS5 代理。包级入口沿用原本的环境代理行为。应用负责读取操作系统的代理设置。

```go
network := majsoul.NewNetwork(majsoul.NetworkOptions{
    Proxy: http.ProxyFromEnvironment,
    Observe: func(e majsoul.NetworkEvent) {
        log.Printf("%s #%d %s %s %d", e.Stage, e.Attempt, e.Duration, e.Problem, e.HTTPStatus)
    },
})
defer network.CloseIdleConnections()
ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
defer cancel()
gateway, err := network.Probe(ctx, nil)
if err != nil {
    var failure *majsoul.NetworkError
    if errors.As(err, &failure) {
        log.Print(failure.Stage, failure.Problem, failure.HTTPStatus)
    }
    return
}
log.Print(gateway.Package, gateway.Web, gateway.Resource)
```

- `network.RefreshGateway(ctx, cached)` 并行核对客户端包、网页版本与资源指纹。网页版本或资源指纹未变时分别复用对应的配置。传入 `nil` 重新读取公开路由。
- `network.Probe(ctx, &gateway)` 复核资源并握手，成功后立即断开。登录用 `network.Login(ctx, cred, opts)`，后续 `client.CheckWriteVersion(ctx)` 和 `client.DXTShopHash(ctx)` 沿用该连接的网络配置。
- 每份配置最多使用三个经过域名校验的官方入口，最多尝试三个不同的 WebSocket 主机。只在登录前处理连接中断、超时、无可用线路、已失效入口及 HTTP 502、503、504。维护、限流、证书校验失败或握手被拒不会触发切换。已经建立的会话绝不自动重连。
- `Observe` 只接收公开连接阶段的状态、公开版本和耗时，不含完整网址、原始错误或响应。并行检查会同时调用它，写入共享状态时请同步。错误仍支持 `errors.Is`，也可以用 `errors.As` 提取具体阶段。

### 写入授权

登录本身不会开放写入权限。`client.Actions` 必须列明允许的写入方法，它只在内存里创建一组授权，不发送请求。下例展示怎样取到一个只允许每日签到的操作对象。

```go
actions, err := client.Actions(catalog.DoDailySignIn)
if err != nil {
    return err
}
// 只有确认要执行签到时才主动调用以下方法。
// _, err = actions.Rewards.DoDailySignIn(ctx)
```

没有授权的操作会在发包前返回 `majsoul.ErrActionDenied`。不同授权对象互相独立，不能通过查询服务发起写入。SDK 没有公开可以向真实服务发送任意方法名的通道。请勿批量授予全部权限。真实写入可能消耗物品或永久改变账号状态，**超时后应先核对结果，避免重复提交**。

申请访问令牌也需要操作授权，包括观战、年度报告和赛事聊天室。`Method.ProtectedResponse` 为真时，回执类型为 `*lobby.Protected[T]`。常规格式化隐藏内容，`encoding/json` 仅输出 `{}`。仅在使用令牌时调用 `reply.Reveal()`，不要打印或持久化原始消息、令牌及访问链接。客户端统计与消息上报在 `Actions.Diagnostics` 中，只有调用方传入参数并执行时才发送。

## 读取和错误处理

- 多个 goroutine 可以共享同一个客户端，WebSocket 按顺序发送请求。等待期间取消只影响当前调用。发出后取消、回执错序、账号身份不符或异地登录会终止连接。SDK 不会自动重连、重登或重发。单次交换最多等 15 秒，可通过 `context` 缩短期限。
- `InitialProfile()` 返回固定的登录快照。`Profile(ctx)` 查询本人资料，铜币取自本连接的登录回执、明确返回的 `gold` 或铜币变动通知中的最新值。资料缺少 `gold` 时保留该值，明确返回 0 时清零。`BalanceChanges()` 合并提醒，余额仍逐次更新。SDK 不在后台轮询。
- 用 `CopperKnown` 区分缺失值和明确的零，用 `FourPlayerPresent`、`ThreePlayerPresent` 判断两种段位是否返回。`GameAtLogin()` 和 `GameStateOf(reply.GetGameInfo())` 分别解释登录和对局查询结果。仅 `GameIdle` 表示确认空闲。
- 制定消费计划时保存 `w := client.Wallet()`，确认 `w.Known` 后再计算金额。把 `majsoul.WithExpectedWallet(ctx, w)` 传给单次写入。即使通知后金额又变回原值，只要同一连接的版本已变化，SDK 也会在发送前返回 `ErrWalletChanged`。这只能核对本机已收到的变化。已发出的请求仍要核对回执，不能自动重发。复活币领取被拒绝且错误码为 2002 时，旧余额失效，需等待明确的新余额。
- `Mailbox(ctx)` 只查邮箱。用 `box.PendingByExpiry()` 取得按到期时间排序的副本，用 `letter.ClaimableAt(now)` 配合 `ServerTime(ctx)` 筛选。真正领取需要显式授权 `catalog.TakeAttachmentFromMail`，只向 `actions.Mailbox.TakeAttachmentFromMail` 传入 `&lq.ReqTakeAttachment{MailId: letter.ID}`。逐封复查新邮箱的 `AttachmentTaken(letter.ID)`，邮件消失不能证明领取成功。回执不确定时不要重发。邮件编号不进入摘要 JSON。
- `Records` 一次最多请求 30 局。按 `len(page.Results) + page.Excluded` 推进游标，零条时停止。常用接口只保留本人的结算和好友、邮件摘要。生成的底层接口会返回更多详情，可能含私人信息，请勿记录完整回执。
- `MonthTicket(ctx)` 和 `ServerTime(ctx)` 各请求一次。将服务器时间传给 `ticket.ActiveAt(now)` 和 `ticket.ClaimedOn(now)` 判断有效期和领取状态。游戏日按北京时间 05:00 切换。
- 使用 `errors.As(err, &rpc)` 提取 `var rpc *majsoul.RPCError` 的方法名和错误码。用 `errors.Is` 判断 `ErrSignedOut`、`ErrDisconnected`、`ErrActionDenied` 等错误。`Done()` 在会话结束时关闭，`Err()` 给出终止原因。

## 自动验证

```sh
go run ./internal/cmd/verify
go run ./internal/cmd/verify -race -protobuf
go run ./internal/cmd/livecheck
go run ./internal/cmd/livecheck -plan overview
```

前两条执行离线检查，用内存连接运行模拟 HTTPS 和 WSS 服务，无需监听端口。`-protobuf` 需要对应版本的协议生成工具。后两条只打印各自的实测计划，不读取凭据。完整说明见[验证流程](docs/verification.md)。

代码采用 [MIT 许可](LICENSE)。本项目独立开发，与雀魂官方没有隶属关系。请遵守所在服务的使用规则。
