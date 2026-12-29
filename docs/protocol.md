# 协议来源与维护

## 模块边界

| 位置 | 职责 |
| --- | --- |
| [主包](../client.go) | 会话、登录快照和高层查询，不依赖桌面 UI |
| [lifecycle.go](../lifecycle.go) | 显式登录确认、心跳和登出，不定时发包 |
| [services.go](../services.go) | 绑定查询及写入服务，写入授权只对本次返回的操作对象有效 |
| [lobby](../lobby) | 每个业务模块一个生成文件，按 Queries、Actions 分开方法集 |
| [lq](../lq/messages.proto) | 生成服务用到的请求、响应与传递依赖，共 1,001 个消息、3,313 个字段 |
| [lq/info.go](../lq/info.go) | 读取综合回执中各分项的存在状态和错误码 |
| [internal/wire](../internal/wire/majsoul.proto) | 握手、登录、心跳、登出、通知和常用查询的最小字段集，共 71 个消息、184 个字段 |
| [catalog](../catalog/catalog.go) | 可调用状态、业务模块、中文用途、读写权限和真实验证证据 |
| [internal/spec/modules.txt](../internal/spec/modules.txt) | 人工审查的方法清单，新签名不会自动变成可调用方法 |
| [internal/spec/listed.txt](../internal/spec/listed.txt) | 未实现条目的中文用途和主要原因，与可调用清单互斥 |
| [internal/cmd](../internal/cmd) | 生成协议、生成方法、生成手册、离线验证和独立只读实测 |

两个 protobuf 包使用不同的描述符命名空间，避免 Go 全局注册冲突。真实方法名仍为 `.lq.Service.method`，字段编号保持协议值。解析器会丢弃范围外字段，拒绝已知字段的错误编码、重复单值以及回执编号或方法不匹配。服务端错误按描述符查找，按各消息自己的编号读取错误码。错误参数和诊断文本不进入 `RPCError`。

公开的 `GameConnectInfo` 只保留对局编号和位置，不暴露对局连接令牌。另有 4 个操作会专门申请观战、报告或聊天室访问令牌。生成器要求这些操作显式授权，并返回 [`lobby.Protected[T]`](../lobby/call.go)。常规打印和 JSON 编码隐藏整个回执，包括可能带有令牌的链接。使用 `Reveal()` 取出的协议值须按敏感数据处理。令牌续期请求同样不应记录。

## 开源实现参考

对照过 [majsoulgo 的 Go 类型](https://pkg.go.dev/github.com/oscarfzs/majsoulgo/lq)、[MahjongRepository 的 Python 客户端](https://github.com/MahjongRepository/mahjong_soul_api)和 [mjsoul 的事件接口](https://github.com/takayama-lily/mjsoul)。现有[雀魂助手的查询约定](https://github.com/yueli-games/majsoul-assistant/blob/main/docs/tools.md)用于核对个人查询的范围和数据含义。SDK 自行实现会话、绑定和类型转换，不依赖上述项目运行。

对外接口遵循 Go 的 [context 参数约定](https://go.dev/wiki/CodeReviewComments#contexts)。使用独立的 `catalog.Status` 字符串类型及常量描述验证状态。Go 的 [`Deprecated:` 文档段落](https://go.dev/doc/comment#deprecation)会使工具把导出标识符标记为已弃用，留给确实需要停止使用的已发布 API。仅在旧快照出现的签名不生成可调用方法。

## 运行时版本识别

从官方网页读取同一主版本的 `productVersion`。网页路由使用 `/1/version.json` 的 `.w` 版本，登录则使用 DXT 清单中 `MyAssets/docs_version/version.json` 的 WebGL 资源版本。解析前后核对指纹，限制文件名、大小、解压输出和索引。版本缺失、格式变化或发布中途切换时返回错误，不猜版本，也不重发登录。

缓存的公开配置不能授权写入。对新的 DXT 指纹，第一次写入前按 `resources.go` 中的顺序核对 8 份声明。对每份原始数据先写入小端 32 位长度，再写入内容，计算整体 SHA-256。任一文件缺失或内容不同都会暂停写入，直至复核。杂货屋另算 `zhp_goods.lua` 内容的 SHA-256，供应用检查。整个过程不执行下载的脚本。协议和商品表的比对结果只缓存在进程内。

更新审核基准时先复核对应协议和商品表的差异，再同步 `reviewedDXT`、`reviewedProtocol` 和应用内的商品表摘要。运行时识别到新版本不会修改生成代码或实测记录。

## 可复现的输入

当前目标为国际中文服 [WebGL 客户端](https://game.maj-soul.com/1/index.html) `4.0.52` 和[资源版本](https://github.com/4n3u/MajsoulData/blob/6fd3db7c667eed336aa8572f29d4ce6e3c43b37c/data/client/docs_version/version.json) `0.16.306`。2026-12-26 核对的 [ASTC 指纹](https://game.maj-soul.com/assetbundles/ASTC/bundle_hash.txt)为 `5282a112b86f273fcdd494898bc74ee40344838d`，[DXT 指纹](https://game.maj-soul.com/assetbundles/DXT/bundle_hash.txt)为 `32f82016b60670b09a3235b659b09626d396858b`。两套公开清单指向相同的 WebGL 版本文件，分别比对了 `ProtoDeclare.lua` 和 `zhp_goods.lua` 的数据，两项在两个平台上逐字节一致。

生成输入来自[匹配 ASTC 指纹的固定快照](https://github.com/4n3u/MajsoulData/tree/6fd3db7c667eed336aa8572f29d4ce6e3c43b37c/data/protocol)。历史对照仍采用[网页公开的 liqi.json](https://game.maj-soul.com/1/v0.11.243.w/res/proto/liqi.json)。生成器对输入做 SHA-256 校验。日常编译和测试不下载协议文件。

| 文件 | SHA-256 |
| --- | --- |
| `schema.json` | `d35924399baaa3337457f2dddc715474166ed961321af7db1eb9bce72f47bdf1` |
| `services.json` | `0b084c56e717f200f31766d7b770465ee753705ec91225452f208926cf66928a` |
| `liqi.json` | `f2955c3d10cf2d42bee9309f672c062540941ea0cffe1bd62e3f436c7afc404c` |

在模块根目录执行以下命令，`src` 指向新的临时目录。原始快照只供离线复核，不进入发布包。

```sh
mkdir -p .task
src=$(mktemp -d "$PWD/.task/protocol.XXXXXXXX")
base=https://raw.githubusercontent.com/4n3u/MajsoulData
mkdir "$src/previous"
for file in schema.json services.json; do
  curl -fsS "$base/f7d800bbbad6787b231932a5b9df5f019b0d9471/data/protocol/$file" -o "$src/previous/$file"
  curl -fsS "$base/6fd3db7c667eed336aa8572f29d4ce6e3c43b37c/data/protocol/$file" -o "$src/$file"
done
curl -fsS https://game.maj-soul.com/1/v0.11.243.w/res/proto/liqi.json -o "$src/liqi.json"

go run ./internal/cmd/protocol \
  -schema "$src/schema.json" -services "$src/services.json" -web "$src/liqi.json"
```

当前工具同时核对手写消息的字段名、编号、类型和重复性，并逐字节比较签名表和生成的 [lq/messages.proto](../lq/messages.proto)。仅在有意更新协议时加 `-write`。

- 目标服务清单有 490 个接口，其中 Lobby 有 470 个，FastTest 有 17 个，Route 有 3 个。
- 网页对照有 439 项。两者有 429 个同名且请求、响应类型名称一致的接口，另有 10 个仅在对照快照出现。归档只说明两个快照的差异，不能据此断言服务端已经下线。
- 目标清单中有 28 项缺少请求或响应类型定义。所有 374 个已绑定方法都有这两类定义，其中 372 个来自 Lobby、2 个来自 Route。与网页对照重合的 342 个已绑定接口均匹配。
- 当前不提供支付下单、账号改密、销号、管理调试命令或 FastTest 对局控制的调用入口。任务奖励、换装、杂货屋等操作在写入服务中须按项授权。

## 查看两次更新之间的变化

```sh
go run ./internal/cmd/protocol diff "$src/previous" "$src"
```

`diff` 只读两个目录中的 `schema.json` 和 `services.json`，输出带两侧散列的 JSON。它接受待审查的新输入，不能写回生成文件或变更实测标签。报告按 RPC 名、消息名和字段号比较。字段变化包括名称、类型和单值或重复标记。反向遍历消息依赖得到 `affected_existing_rpcs`，包含未被 SDK 使用的字段，供人工判断影响范围。不会比较服务端业务规则、枚举取值或字段实际出现频率。

从 `0.16.304` 到 `0.16.306`，RPC 签名不变。`RecordPlayerResult` 的字段 19 和 `ResFetchAccountInfoExtra.AccountInfoGameRecord.AccountGameResult` 的字段 14 均新增 `uint32 rank_display_preference`，影响 `fetchAccountInfoExtra`、`fetchGameRecordsDetailV2`、`fetchNextGameRecordList`。登录请求的 `client_version.resource` 与 `client_version_string` 同步使用新资源版本。

此前从 `4.0.51` 升至 `4.0.52` 的[协议差异](../internal/spec/webgl-4.0.52.patch)增加 7 个 RPC 和 23 个消息，移除 1 个消息。19 个已有消息新增 36 个字段、移除 5 个字段，直接或间接关联 32 个已有 RPC。旧的 `ResMisc.faiths` 已移除，当前可读取 `Profile.Faith`。寻觅商店请求增加 `price`，购买回执改为折扣信息。寻觅回执改用 `chest_info`。大厅综合回执新增 `peak_season_data`、`chest_info`，共 35 个分项。

## 交叉核对

可额外使用 [majsoulgo v0.3.2 的协议定义](https://proxy.golang.org/github.com/oscarfzs/majsoulgo/@v/v0.3.2.zip)和 [mahjong_soul_api 固定提交](https://github.com/MahjongRepository/mahjong_soul_api/blob/1099a35b8079b67f9fa583d4c772177fbacdae74/ms/protocol.proto) 比对 374 个方法。下例沿用上一步的 `src`，只提取两个公开声明文件，不执行外部客户端代码。

```sh
curl -fsS https://proxy.golang.org/github.com/oscarfzs/majsoulgo/@v/v0.3.2.zip -o "$src/go-module.zip"
unzip -p "$src/go-module.zip" 'github.com/oscarfzs/majsoulgo@v0.3.2/lqproto/liqi.proto' > "$src/reference-go.proto"
curl -fsS https://raw.githubusercontent.com/MahjongRepository/mahjong_soul_api/1099a35b8079b67f9fa583d4c772177fbacdae74/ms/protocol.proto -o "$src/reference-python.proto"

go run ./internal/cmd/verify -race -protobuf -protocol-dir "$src" -references-dir "$src"
```

工具核验两份声明文件的 [SHA-256](../internal/cmd/verify/protobuf.go)，再通过 protoc 读描述符。比较键是服务名、方法名、请求类型、响应类型。旧快照缺失的方法不影响实际调用。若出现未经审查的签名冲突，检查失败。

| 对照源 | 匹配 | 对照未收录 | 签名变化 |
| --- | ---: | ---: | ---: |
| Go v0.3.2 | 184 | 187 | 3 |
| Python 固定提交 | 315 | 58 | 1 |

旧 Go 客户端的 `fetchRollingNotice` 使用了另一对输入输出类型，`payMonthTicket` 也使用不同请求类型。`stopCustomizedContest` 在旧 Go 客户端中接收空请求，当前类型为包含赛事编号的 `ReqStopCustomizedContest`。这三项均以目标快照、网页和 Python 一致的定义为准。Python 快照把 `selectChestChooseUpActivity` 响应写成了空的 `ReqCommon`，目标快照与网页均使用包含错误字段的 `ResCommon`。验证器逐条比对差异两端的完整类型，未知变动会报错。签名匹配是结构验证，不能证明活动仍开放或账号有资格调用。

## 增加一个接口

1. 每个当前签名须在两个清单中恰好出现一次。实现已有条目时，将它从[未实现清单](../internal/spec/listed.txt)移入[模块清单](../internal/spec/modules.txt)，填写业务模块、访问类型、完整 RPC 和中文用途。示例为 `Activity read Lobby.fetchActivityList | 活动列表`。修改状态、扣除资源、标记已读或签发访问令牌的方法都列为 `write`。只有手写方法再额外注明 Go 入口。已有的会话入口保持独立。
2. 如改动协议版本，固定新快照并审查摘要和签名差异。在 [catalog/bindings.go](../catalog/bindings.go) 更新目标版本。实测按包版本和资源版本分别记录，历史记录保留在原版本下。核对握手和登录协议。
3. 使用下列命令重建声明、Go 绑定和手册。生成器只处理已登记方法的传递依赖。使用 `protoc 34.0` 和 `protoc-gen-go v1.36.11`。日常编译不需要 protoc。
4. 复查 [自动验证](verification.md) 结果。新绑定默认 `pending`。只有明确授权且收到真实回执后才更新观测记录，再次运行 `go generate ./...` 刷新手册。真实验证计划是独立的有限清单，不能用目录遍历代替。

```sh
go run ./internal/cmd/protocol -schema "$src/schema.json" -services "$src/services.json" -web "$src/liqi.json" -write
go generate ./...
go run ./internal/cmd/verify -race -protobuf -protocol-dir "$src"
```

单独运行 `go generate ./...` 可依据已保存的消息声明、模块清单和版本记录重新生成 Go 文件、接口索引、未实现清单、README 数量表和验证页顶部的汇总。验证页中按日期记录的实测范围由人工核对并保留。用户私有凭据和登录回执不属于生成输入。
