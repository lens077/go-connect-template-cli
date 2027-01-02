// Command co 从 go-connect-template 生成和维护 ConnectRPC 微服务骨架。
//
// # 使用与获取帮助
//
// 安装：go install github.com/lens077/go-connect-template-cli@latest。
// 安装产物名称为 go-connect-template-cli，本文以 co 作为命令名。
// co -h、co -help、co --help 与 co help 提供相同的摘要。
// 子命令可使用 co <command> -help 或 co help <command>；支持多层命令路径。
// 显式帮助返回 0、写标准输出，不读取模板、不联网、不生成文件。
// 参数错误或执行失败返回非零；取消返回 130。
// 在已检出的本模块根目录执行 go doc github.com/lens077/go-connect-template-cli 阅读本文；线上包文档见
// https://pkg.go.dev/github.com/lens077/go-connect-template-cli。
// 每个命令的实际参数、默认值与运行示例由 Cobra 命令定义提供，不在此复制 flags 表。
//
// # 生成与检查
//
// 先执行 doctor 检查模板要求的外部工具。new 从可编译的参考模板裁剪 feature、
// 生成代码及配置，支持独立仓库和 monorepo；使用 --yes 时必须提供 --module。
// 独立服务为默认布局，模板的 .co/manifest.yaml 决定 feature 的成员、约束及默认值。
// 写入前可以 new --dry-run 预览清单；真正生成要求目标服务目录不存在或为空。
// 钩子缺失或失败可能仅告警，不能以退出 0 代替后续 buf/sqlc 生成及 Go 构建。
// 模板来源可用 --template-dir 指定本地副本，避免远端下载与本地缓存刷新。
// 模板引用、版本与渲染参数会记录到服务的 .co-origin.yaml（模板有 Git commit 时）。
//
// # 已有服务
//
// resource add 解析已有服务的 feature 并生成资源、migration、接线；重复执行可能遇到同名文件，
// 默认拒绝覆盖，force 需要明确授权。proto add 创建符合路径约定的 proto；proto gen 根据已有
// proto 生成 service/biz/data 示例；proto server 仅生成无依赖 Handler 骨架，--stdout 不写文件。
// 各命令是否支持预览、目标目录及依赖详见其 -help，不假定所有写命令都有 --dry-run。
//
// upgrade 默认只报告差异，--diff 显示细节。有 origin 时用三方合并保留用户改动；旧服务可指定 base，
// 否则按锚点进行两方比较。先审阅再使用写入选项；冲突、blocked 与不安全的同包变更不会强行覆盖。
// 原有业务资源和模板已删除源文件不自动改动。成功写入可能推进 origin，建议重新只读比对。
// 只读比对不代表零磁盘副作用：模板获取等仍可能使用缓存及临时目录。
//
// # 实施约定
//
// 项目 README 的“命令帮助设计契约”说明帮助输出与验证的维护规则；其余设计章节解释 manifest、
// 生成和升级算法，不是另一份 flag 参数定义。新增或修改命令时同步 Cobra Short、Usage、Example、
// Flag 注册说明和 Notes，并用真实命令测试帮助别名、副作用及退出码。不要静态复制 flag 表或发明未实现的能力。
package main
