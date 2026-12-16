# 协议来源与维护

## 模块边界

| 位置 | 职责 |
| --- | --- |
| [主包](../client.go) | 会话、登录快照和高层查询，不依赖桌面 UI |
| [lifecycle.go](../lifecycle.go) | 显式登录确认、心跳和登出，不定时发包 |
| [services.go](../services.go) | 绑定查询及写入服务，写入授权只对本次返回的操作对象有效 |
| [lobby](../lobby) | 每个业务模块一个生成文件，按 Queries、Actions 分开方法集 |
| [lq](../lq/messages.proto) | 生成服务用到的请求、响应与传递依赖，共 1,001 个消息、3,311 个字段 |
| [lq/info.go](../lq/info.go) | 读取综合回执中各分项的存在状态和错误码 |
| [internal/wire](../internal/wire/majsoul.proto) | 握手、登录、心跳、登出、通知和常用查询的最小字段集，共 71 个消息、183 个字段 |
| [catalog](../catalog/catalog.go) | 可调用状态、业务模块、中文用途、读写权限和真实验证证据 |
| [internal/spec/modules.txt](../internal/spec/modules.txt) | 人工审查的方法清单，新签名不会自动变成可调用方法 |
| [internal/spec/listed.txt](../internal/spec/listed.txt) | 未实现条目的中文用途和主要原因，与可调用清单互斥 |
| [internal/cmd](../internal/cmd) | 生成协议、生成方法、生成手册、离线验证和独立只读实测 |

两个 protobuf 包使用不同的描述符命名空间，避免 Go 全局注册冲突。真实方法名仍为 `.lq.Service.method`，字段编号保持协议值。解析器会丢弃范围外字段，拒绝已知字段的错误编码、重复单值以及回执编号或方法不匹配。服务端错误按描述符查找，按各消息自己的编号读取错误码。错误参数和诊断文本不进入 `RPCError`。

公开的 `GameConnectInfo` 只保留对局编号和位置，不暴露对局连接令牌。另有 4 个操作会专门申请观战、报告或聊天室访问令牌。生成器要求这些操作显式授权，并返回 [`lobby.Protected[T]`](../lobby/call.go)。常规打印和 JSON 编码隐藏整个回执，包括可能带有令牌的链接。使用 `Reveal()` 取出的协议值须按敏感数据处理。令牌续期请求同样不应记录。

## 开源实现参考

对照过 [majsoulgo 的 Go 类型](https://pkg.go.dev/github.com/oscarfzs/majsoulgo/lq)、[MahjongRepository 的 Python 客户端](https://github.com/MahjongRepository/mahjong_soul_api)和 [mjsoul 的事件接口](https://github.com/takayama-lily/mjsoul)。现有[雀魂助手的查询约定](https://github.com/yueli-games/majsoul-assistant/blob/main/docs/tools.md)用于核对个人查询的范围和数据含义。SDK 自行实现会话、绑定和类型转换，不依赖上述项目运行。

对外接口遵循 Go 的 [context 参数约定](https://go.dev/wiki/CodeReviewComments#contexts)。使用独立的 `catalog.Status` 字符串类型及常量描述验证状态。Go 的 [`Deprecated:` 文档段落](https://go.dev/doc/comment#deprecation)会使工具把导出标识符标记为已弃用，留给确实需要停止使用的已发布 API。仅在旧快照出现的签名不生成可调用方法。

## 可复现的输入

当前目标是 2026-12-16 的[官方 WebGL 客户端](https://game.maj-soul.com/1/index.html) `4.0.52`，配套资源 `0.16.304`。当日 [ASTC 资源清单](https://game.maj-soul.com/assetbundles/ASTC/bundle_hash.txt)的指纹为 `0960fd3a4c1c7525bbf31a41c1ff76545b872b6c`，[DXT 资源清单](https://game.maj-soul.com/assetbundles/DXT/bundle_hash.txt)的指纹为 `1c01a20b59d7a8585ccbf0455ed344804c80dd19`。两个资源配置的 11 组协议声明和杂货屋表逐字节一致。根据 `0.16.304` 重新生成的消息定义与服务签名和 `0.16.303` 的文件散列完全相同。用[开源协议解析器](https://github.com/4n3u/MajsoulData/blob/95c6efe53511baea8d2dbabcc2a7781759c7f45e/src/protocol.py)的格式整理出新协议。SDK 内不保存客户端代码或游戏素材。

以 [4.0.51 的固定公开快照](https://github.com/4n3u/MajsoulData/tree/95c6efe53511baea8d2dbabcc2a7781759c7f45e/data/protocol)和[本次审查的声明差异](../internal/spec/webgl-4.0.52.patch)复原目标版本。补丁只在准备生成输入时使用，运行时只支持上面的目标版本。历史对照采用[网页公开的 liqi.json](https://game.maj-soul.com/1/v0.11.243.w/res/proto/liqi.json)。生成器对最终文件做 SHA-256 校验。日常编译和测试不下载协议文件。

| 文件 | SHA-256 |
| --- | --- |
| `schema.json` | `d8bb735355449c1afc6dbf4a0db687ff3b03d9be4eab12f6eb3ed0b9c1d9a7a4` |
| `services.json` | `0b084c56e717f200f31766d7b770465ee753705ec91225452f208926cf66928a` |
| `liqi.json` | `f2955c3d10cf2d42bee9309f672c062540941ea0cffe1bd62e3f436c7afc404c` |

在模块根目录执行以下命令，`src` 指向新的临时目录。原始快照只供离线复核，不进入发布包。

```sh
mkdir -p .task
src=$(mktemp -d "$PWD/.task/protocol.XXXXXXXX")
base=https://raw.githubusercontent.com/4n3u/MajsoulData/95c6efe53511baea8d2dbabcc2a7781759c7f45e/data/protocol
mkdir "$src/previous"
curl -fsS "$base/schema.json" -o "$src/previous/schema.json"
curl -fsS "$base/services.json" -o "$src/previous/services.json"
cp "$src/previous/schema.json" "$src/previous/services.json" "$src/"
patch -d "$src" -p1 < internal/spec/webgl-4.0.52.patch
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

本轮增加 7 个 RPC 和 23 个消息，移除 1 个消息。19 个已有消息新增 36 个字段、移除 5 个字段，直接或间接关联 32 个已有 RPC。旧的 `ResMisc.faiths` 已移除，当前可读取 `Profile.Faith`。寻觅商店请求增加 `price`，购买回执改为折扣信息。寻觅回执改用 `chest_info`。大厅综合回执新增 `peak_season_data`、`chest_info`，共 35 个分项。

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
