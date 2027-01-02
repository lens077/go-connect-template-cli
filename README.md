# co

从 [`go-connect-template`](https://github.com/lens077/go-connect-template) 生成 ConnectRPC 微服务骨架的脚手架。

## 它是怎么工作的

模板本身是一份**所有能力都打开、能直接 `go build ./...` 通过**的参考实现。
`co` 不改写模板,只做减法:

1. `git clone` 模板(浅克隆,带本地缓存)
2. 按选择删掉未启用 feature 的文件、`+co:` 标记行、`go.mod` 里的直接依赖
3. 生成一套以资源名命名的资源代码(proto + SQL + biz/data/service)
4. 把新 provider 插进各 `fx.Module` 的锚点
5. 跑 `sqlc generate` / `buf generate` / `go mod tidy`

减法比改写可靠:模板编译得过,裁剪后的结果就编译得过。模板会被它自己的 CI 编译,
所以「生成的代码引用了不存在的 conf 字段」这类问题在源头就不成立。

模板与 CLI 之间唯一的契约是模板仓库里的 `.co/manifest.yaml`。
`co` 里不写死任何文件路径 —— 模板挪一个文件,改 manifest 即可,不必跟着发一版 CLI。

manifest 有版本号。字段解析是严格的(拼错即报错),所以**新增顶层字段必须升版本**,
旧 CLI 遇到新版本会提示「升级 co 或钉住兼容的模板 ref」而不是报一个莫名的未知字段。
当前支持 1–3:v2 加了 `example.needs_any` 与 `|` 或标记;v3 加了顶层 `exclude`
(模板自身的元数据如 `TODO.md`,无条件不进生成物;精确路径,不支持 glob,与 feature files / keep 重叠即报错)。

### `+co:` 标记

标记是各语言里合法的注释,所以模板照常编译。三种形式:

```go
var Module = fx.Provide(
    NewData,
    NewRedisClient,   // +co:redis
    NewSearchCatalog, // +co:elasticsearch|meilisearch
    // +co:anchor data-providers
)

// +co:begin minio
func NewMinioClient(...) { ... }
// +co:end
```

- **行标记** `// +co:<feature-expression>` —— feature 表达式成立时只摘掉标记本身，
  否则整行删掉。逗号是「与」，竖线是「或」；例如 `elasticsearch|meilisearch` 表示任一项启用。
  标记必须是行尾最后一个 token，前面的说明文字会保留。
- **块标记** `// +co:begin <feature-expression>` … `// +co:end` —— 可嵌套，`begin`/`end` 两行都会消失。
- **锚点** `// +co:anchor <name>` —— 插入点,裁剪后**保留**,留给后续 `co resource add`。

YAML（含 `.yaml.example` / `.yml.example`）/ Makefile / Dockerfile / `.gitignore` 用 `#`，SQL 用 `--`，语义完全相同。
`.proto` 刻意不参与裁剪:protoc 会把注释搬进生成的 Go 文件,标记的配对关系在那儿会断掉。

## 安装

```shell
go install github.com/lens077/go-connect-template-cli@latest
```

`go install` 产出的二进制按 module 末段命名为 `go-connect-template-cli`；文档里的 `co ...` 是命令名，
想直接敲 `co` 就在 `$GOBIN` 里加一个软链：

```shell
ln -s "$(go env GOPATH)/bin/go-connect-template-cli" "$(go env GOPATH)/bin/co"
```

版本号可以用 ldflags 注入,不注入时退回 `debug.ReadBuildInfo()`:

```shell
go build -ldflags "-X github.com/lens077/go-connect-template-cli/internal/cli.Version=v1.2.3" .
```

### 生成项目的本地热重载

新版模板提供 `make air`（独立仓库根目录，或 monorepo 的生成服务目录）。
Air 配置由模板仓库统一提供，CLI 不内嵌或重复维护；旧模板 ref 不受影响。
先按 `co new` 的提示完成生成与本地依赖准备，再运行 `make air`；`make dev` 保持不变。
如果生成时提示 buf、protoc 插件、sqlc 或 Go module 整理缺失/失败，该目录只是已生成骨架，
不要把它当作可启动服务。尤其 `internal/conf` 必须用模板对应的 proto 生成工具重新生成，
否则更换 module 后旧 descriptor 可能在启动时失败。
`--no-resource` 的空 API / SQL 目录不需要生成资源；配置 proto 仍然必须生成。

## 命令帮助设计契约

参考 Go 官方 [Issue #63659](https://github.com/golang/go/issues/63659) 已接受的工具帮助提案。这里采用其帮助结构，而非声称第三方 CLI 被 Go 1.28 强制约束。

- 首行 `co <command>: 用途`，随后是由 Cobra 生成的 `Usage`、可运行的 `Examples`、当前真实 Flags/默认值及必要的 `Notes`；根命令和分组直接展示真实子命令。缺省值如果取决于模板或工作目录，应说明条件而不是伪造静态默认。
- 统一 `-h`、`-help`、`--help` 与 `co help [command]`（含嵌套命令），沿用已有显式帮助 stdout/0，错误 stderr/非零，不照搬 Go 自身的 stderr 约定。不访问模板、不联网、不修改目标；`--` 后的位置参数与 flag 的字面值不得被改写。
- Agents 和用户拿到帮助就应知道必需参数、合法值、如何预览和执行、是否会写入、重复运行限制、所需外部工具与如何验证结果。仅在实际实现时说明 `--dry-run`、`--stdout`、`--yes` 等能力，尤其区分目标目录未改动与远端模板缓存更新；禁止用退出 0 代替生成物可编译。
- **参数事实源**为 `internal/cli/` 的 Cobra 命令树、flag 注册及现有实现，帮助直接从它渲染；**完整包文档**由根目录 [`doc.go`](doc.go) 提供，在已检出的模块根执行 `go doc github.com/lens077/go-connect-template-cli`，线上为 [pkg.go.dev](https://pkg.go.dev/github.com/lens077/go-connect-template-cli)。本 README 是设计约定和典型工作流，不维护另一份全量 flag 表。改变帮助时验证所有现有命令（含内置 completion/help），以及真实可复制的预览/拒绝覆盖场景。

## 命令

| 命令 | 作用 |
|---|---|
| `co new <name>` | 生成一个新服务 |
| `co resource add <name>` | 在已有服务里再加一套资源 |
| `co upgrade [dir]` | 比对已生成的服务与模板新版,可选写回 |
| `co proto add <path>` | 按约定布局新建一个 `.proto` |
| `co proto gen <path> -t <dir>` | 按已有 proto 生成 service/biz/data 三层示例 |
| `co proto server <path>` | 由已有 service 生成 Handler 骨架 |
| `co doctor` | 检查 git / buf / sqlc / protoc 插件 |
| `co version` | 打印版本 |

### `co new`

```shell
# 交互式:未指定的选项会弹表单
co new cart

# 全命令行
co new cart --module github.com/acme/shop --yes

# 先看清楚会发生什么,再真跑
co new cart --module github.com/acme/cart --yes --cache none --search none --dry-run

# monorepo:服务落在 backend/services/cart,proto 抽到 backend/api/cart
co new cart --layout monorepo --dir ~/src/ecommerce --module github.com/acme/ecommerce/backend --yes
```

可选能力按组暴露成 flag，可选组可以传 `none`；数据库是必选组。实际成员和默认值由指定模板 manifest 决定，以下为当前官方模板:

| flag | 可选值 |
|---|---|
| `--database` | `postgres`(必选一个) |
| `--cache` | `redis` |
| `--search` | `elasticsearch`、`meilisearch`（二选一） |
| `--iam` | `casdoor` |
| `--store` | `minio` |
| `--discovery` | `consul` |
| `--config-source` | `config-file`、`config-configcenter`(可逗号分隔多选) |

> mysql / sqlite 暂未提供。补充方式见模板 `.co/manifest.yaml` 里 `groups.database` 的注释。

检索 adapter 在**生成期**选择，不是运行时开关。`--search elasticsearch` 会删除 Meilisearch 的
adapter 文件、本地 compose 和 Go 依赖；`--search meilisearch` 反向删除 Elasticsearch 的对应内容。
生成物只保留一个实现，但业务仓储统一依赖项目自有的 `SearchCatalog` interface，不接触厂商 SDK 类型。

其它常用 flag:

- `--keep-example` 保留模板自带的示例资源(默认整套删掉)
- `--no-resource` 只出骨架,不生成资源代码
- `--template-dir <path>` 用本地模板目录,完全跳过 clone —— 开发模板本身时用它
- `--template-ref <branch|tag>` 钉住模板版本
- `--no-cache` 忽略本地缓存重新 clone。升级 CLI 不会自动刷新已有模板缓存；需要最新模板时，首次生成加这个选项

### `co resource add`

在一个已经生成好的服务里再加一套资源。服务里没有 manifest(`.co/` 是模板的输入不是产物),
所以「这个服务启用了哪些 feature」由 `co` 从文件与 `go.mod` 反推;判断不准时用 `--feature` 覆盖。

```shell
cd cart
co resource add order
buf generate            # 独立仓库
# make api && make conf # monorepo:buf 必须在仓库根跑
go build ./...
```

`--no-resource` 的骨架若没有 `api/`，当前 resource add 需要先存在可识别的 API 目录；直接运行会报 `cannot locate api/`。这不是可重复成功的保证，待后续修复（见 TODO）。

生成的 Goose migration 落在 `internal/data/migrations/000NN_<表名>.sql`，序号接着服务里已有的
migration 往下排（`00001_carts.sql` → `00002_orders.sql`）。sqlc 按文件名排序读整个目录，
序号同时决定迁移与建表顺序。新表引用老表时，排在前面会让外键建不起来。不带前缀的旧文件
不参与计数。`queries/` 不加前缀：sqlc 读查询没有顺序语义。

### `co upgrade`

`co new` 是一次性的：生成完之后模板继续演进，已生成的服务不会跟着动，同一份基础设施
代码在各个服务里各自漂移。`upgrade` 用同样的身份（name / module / layout）和反推出来的
feature 重新生成一份干净副本，和服务比对。

```shell
cd cart
co upgrade                    # 只报告,并标出 --write 会怎么处理每个文件
co upgrade --diff             # 连具体改了哪几行一起看
co upgrade --write            # 只写 added(模板新增、服务里没有的文件)
co upgrade --write-modified   # 连 modified 一起写;先 --diff 看过再开
co upgrade --only Makefile --only internal/server/server.go   # 只写点名的文件
co upgrade --base-ref v0.1.0  # 旧服务没有 .co-origin.yaml 时,手工指定 base
```

**三方合并**。`co new` 在服务里写一个 `.co-origin.yaml`，只记历史事实：模板仓库、生成时的
commit、当时的 co 版本和渲染参数（`--docker-registry` 之类）。不记 feature 列表、不记「哪些文件
是模板的」——那些描述的是代码现状，用户一改代码就成了假的；而「从哪个 commit 生成」怎么改
代码都不会变。upgrade 拿这个 commit 再生成一份 base，对每个文件做 `git merge-file`：

| base | 服务 | 模板新版 | 结果 |
|---|---|---|---|
| A | A | B | 模板改了 → 取 B |
| A | B | A | 你改了 → 保留，**不报差异** |
| — | X | — | 你加的行（接线、手写 provider）→ 保留 |
| A | B | C | 两边改同一处 → `conflict`，不写；`--diff` 里带 `<<<<<<<` 标记 |

全部差异写完后 origin 推进到模板新 commit；有跳过或冲突时不推。推进 origin 也属于写操作，
默认要求服务工作区干净，`--allow-dirty` 只跳过这项检查。origin 记录的模板来源会用于获取
base；来源不可用时直接报错，不会从当前传入的另一个模板仓库猜 base。没有 origin 的旧服务退回两方
比对（下面的锚点搬运），或用 `--base-ref` 给一个近似 base——模板自那之后没改过的文件不再报
差异，改过的地方要么干净合并要么显式冲突；`--base-ref` 会被记进 origin，下次不必再传。

比对规则：

- 只比骨架与基础设施。业务资源（proto / biz / data / service）生成之后就归你了，不参与。
- 没有 base 时，`+co:anchor` 段里模板没有的行（`NewXxx,`、`mux.Handle(...)`、手写的 provider）视为
  服务自己的内容，比对前先搬进参考副本。模板删掉某个锚点时告警而不是静默丢掉接线。
- 只增改不删。模板删掉的文件不会跟着删。
- `go.mod` / `go.sum` / `*.pb.go` / `*.connect.go` / `internal/data/models/` 是 hook
  产物，不参与比对；写了 `.proto` / `.sql` 之后「下一步」会提示重新生成。
- 渲染参数从 origin 读；显式传了 flag 的以 flag 为准。没有 origin 时按默认值渲染。

写回按风险分层。「git 工作区干净」只保证写坏了能撤销，保证不了「这个文件完全属于模板」：

| 层 | 什么 | `--write` | `--write-modified` | `--only` 点名 |
|---|---|---|---|---|
| added | 模板新增、服务里没有 | 写 | 写 | 写 |
| modified | 两边都有但不同（有 base 时是干净合并的结果） | 不写 | 写 | 写 |
| conflict | 三方合并冲突 | 不写 | 不写 | 不写 |
| blocked | 没有 base，且模板带 `+co:anchor` 而服务里没有（legacy 文件） | 不写 | 不写 | 不写 |

- blocked 的文件盖上去会抹掉接线且 `go build` 不报错。出路是给一个 base（`--base-ref`），或
  手工补上锚点行再重跑。
- 同一个 Go 包是一个编译单元：模板把 `data.go` 拆成 `data.go + cache_redis.go` 时，只写
  added 的 `cache_redis.go` 会 `redeclared`。所以同包里有 blocked / conflict 的 Go 文件跟着不写，
  added 的 Go 文件同包有未选中的 modified 时跟着跳过；列表里会标出原因。
- 写入全部成功或全部不写：先落到服务目录下的暂存目录，再逐个 rename，失败即回滚。
- `--allow-dirty` 只跳过 git 检查，不解锁任何一层。


### `co proto`

`proto add` 按 `<dir>/<name>/<version>/<name>.proto` 的布局新建文件,
`package` 与 `go_package` 由路径和最近的 `go.mod` 推出。

`proto gen` 解析已有 service 与同文件 message,在 `-t` 指定的服务目录写出三层示例:

- `internal/service/<name>.go` — Connect handler,把 proto 译成 biz 再调 UseCase
- `internal/biz/<name>.go` — 领域结构体、Repo 接口、UseCase(方法与 rpc 一一对应)
- `internal/data/<name>.go` — Repo 占位实现,返回 `not implemented`,留给 sqlc

形状对齐 `ecommerce/backend/services/cart`:service 只做翻译,biz 不认 protobuf。
流式 rpc 只在 service 层生成 `Unimplemented`,不进 biz/data。普通 `oneof`、导入的业务
message 与尚未映射的 WKT 会快速失败,不会生成一套看似完成但编译不过的代码。
默认把 `NewXxx` 插进各 `fx.Module` 的 `+co:anchor`(与 `co new` 产物一致);
目标目录没有锚点时跳过接线并警告,三个文件照样写。

`proto server` 只生成 Handler 骨架,每个方法返回 `CodeUnimplemented`
(不是 `panic` —— panic 会带走整个服务进程)。一元 / 客户端流 / 服务端流 / 双向流
四种签名都会正确生成。

```shell
co proto add api/invoice/v1/invoice.proto
buf generate --path api/invoice
co proto gen api/invoice/v1/invoice.proto -t .
# 或只出 handler:
co proto server api/invoice/v1/invoice.proto
```

monorepo 下 `-t` 指向服务目录:

```shell
co proto gen api/merchant/v1/merchant.proto -t services/merchant/
```

## 布局

| | `standalone` | `monorepo` |
|---|---|---|
| 服务目录 | 目标目录本身 | `backend/services/<name>/` |
| proto | `api/<name>/v1/` | `backend/api/<name>/v1/` |
| `go.mod` | 生成 | 不生成,用根仓库的 |
| buf | `co` 代跑 | 需自己在仓库根 `make api && make conf` |
| 配置数据源 | 按 `--config-source` | 同左,且强制带上 `config-configcenter` |
| `internal/` 的导入前缀 | `<Module>` | `<Module>/services/<name>` |
| `api/` 的导入前缀 | `<Module>/api` | `<Module>/api`(**不是** `<ServiceModule>/api`) |

最后一行是 monorepo 唯一容易搞错的地方:proto 被搬出了服务目录,导入前缀就得跟着仓库根走。
资源模板里的 `go_package` 也是这么拼的(`{{.Module}}/{{.APIDir}}`),两边必须一致 ——
不一致的症状是模板自带的 proto(`--keep-example` 下的 `api/search`)导入
`<ServiceModule>/api/...`,而文件实际在 `<Module>/api/...`,`go build` 报
`no required module provides package`。`TestGenerateMonorepo` 会真编译一次来守住它。

`config-configcenter` 源经 `github.com/lens077/control-tower` SDK 连接配置中心。
monorepo 布局把该 feature 强制打开（与用户的 `--config-source` 取并集）。独立仓库默认也带上，
本地仍可用 `CONFIG_SOURCE=file`；生产挂 `CONFIG_SOURCE_FILE` 指向 `type: config_center` 的 selector。

契约 proto 由 SDK 携带,生成物不再复制 `api/config/`。

## 生成出来的服务长什么样

```
cart/
├── api/cart/v1/            # proto 与 buf 生成物
├── cmd/server/             # 入口
├── configs/                # dev.yml / pre.yml
├── internal/
│   ├── biz/                # 领域逻辑
│   ├── conf/               # 配置结构(由 conf.proto 生成)
│   ├── data/               # 仓储实现 + migrations/ + queries/ + models/(sqlc)
│   ├── pkg/                # kit 的 config / log / otel / registry adapter，以及 money / minio
│   ├── server/             # HTTP + Connect handler 注册
│   └── service/            # Connect handler
├── constants/
├── deploy/
├── Makefile
└── go.mod
```

`make dev` 用 `CONFIG_SOURCE=file` 起服务,不依赖 Consul 等外部组件。

## 目录结构

```
go-connect-template-cli/
├── main.go                 # 只调 cli.Execute()
└── internal/
    ├── cli/                # cobra 命令,只做参数绑定,无业务逻辑
    ├── ui/                 # huh 表单 + lipgloss 输出
    ├── manifest/           # 解析 .co/manifest.yaml、feature 选择与校验
    ├── protogen/           # proto 解析(go-protoparser)、骨架、handler、三层示例生成
    ├── resource/           # 命名推导 + 从 .co/scaffold/resource 渲染资源
    └── scaffold/           # 引擎
        ├── fetch.go        # go-git 浅克隆 + 缓存
        ├── plan.go         # feature 集合 -> 有序操作清单(可 --dry-run 打印)
        ├── apply.go        # 执行:拷贝 / 删除 / overlay / 裁剪 / 锚点插入 / hook
        ├── addresource.go  # co resource add 的清单与执行
        ├── marker.go       # +co: 行与块的裁剪
        ├── gomod.go        # x/mod/modfile 改 module 与 DropRequire
        ├── detect.go       # 从已生成的服务反推 feature
        └── rewrite.go      # 模块路径替换
```

「算清单」与「执行清单」是分开的:生成结果不对时,先看 `--dry-run` 就能判断
是选型算错了还是执行环节出了问题。

## 开发

```shell
# 单元测试:不联网、不落盘
go test -short ./...

# 完整测试：生成矩阵会真的生成项目并跑 go build ./...
# go test 会把包目录作为工作目录，因此这里传绝对路径。
CO_TEMPLATE_DIR="$(cd ../go-connect-template && pwd)" go test ./...
```

`CO_TEMPLATE_DIR` 不设时默认按并排 checkout 猜(`../../../go-connect-template`),
找不到就跳过相关测试。

两种布局各有一格真生成 + 真编译的测试:

- `TestGenerateMatrix` —— standalone，把 feature 组合矩阵跑一遍；Elasticsearch、Meilisearch 与无检索三种产物都会检查 adapter 隔离并执行 `go build ./...`
- `TestGenerateMonorepo` —— 生成 `cart` + `order` 两个服务,补出仓库根(`go.mod` / `buf.*` /
  `third_party`)后在根上跑 buf 再整体编译。**monorepo 必须真编译**,因为它和 standalone
  唯一实质不同的地方是导入路径,而路径错只有编译才看得出来

改完模板不必先 push:

```shell
co new demo --template-dir ../go-connect-template --module github.com/acme/demo --yes
```

改造记录、已知问题与未做项见 [`TODO.md`](TODO.md)。

## 用到的库

| 用途 | 库 |
|---|---|
| 命令 | `spf13/cobra` |
| 交互表单 | `charmbracelet/huh` |
| 终端输出 | `charmbracelet/lipgloss` |
| clone | `go-git/go-git/v5` |
| `go.mod` | `golang.org/x/mod/modfile` |
| manifest | `gopkg.in/yaml.v3` |
| proto 解析 | `yoheimuta/go-protoparser/v4` |
| 复数推导 | `gertd/go-pluralize` |
| 测试 | `stretchr/testify` |
