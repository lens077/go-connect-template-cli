package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/lens077/go-connect-template-cli/internal/protogen"
	"github.com/lens077/go-connect-template-cli/internal/scaffold"
	"github.com/lens077/go-connect-template-cli/internal/ui"
)

func newProtoCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "proto <command>",
		Short: "手写 proto 的辅助命令",
		Long:  `完整 CRUD（含 SQL）使用 co resource add；本组处理手写 proto。各子命令非交互。`,
		Example: `  co proto add api/order/v1/order.proto
  co proto gen api/order/v1/order.proto -t . --dry-run
  co proto server api/order/v1/order.proto --stdout`,
	}
	cmd.AddCommand(newProtoAddCmd(), newProtoGenCmd(), newProtoServerCmd())
	return cmd
}

func newProtoAddCmd() *cobra.Command {
	var force bool

	cmd := &cobra.Command{
		Use:   "add <path>",
		Short: "新建一个带 CRUD 骨架的 proto",
		Long: `必需 <path> 遵循 <dir>/<name>/<version>/<name>.proto，package 和 go_package 由路径及最近的 go.mod 推出。
非交互；创建目录及文件，同名文件默认拒绝覆盖，--force 会覆盖。没有 --dry-run。
成功后运行 buf generate 或 make api，再按需 co proto gen。`,
		Args:    cobra.ExactArgs(1),
		Example: `  co proto add api/order/v1/order.proto`,
		RunE: func(cmd *cobra.Command, args []string) error {
			p := ui.New()

			spec, err := protogen.NewSkeletonSpec(args[0])
			if err != nil {
				return err
			}
			out, err := protogen.RenderSkeleton(spec)
			if err != nil {
				return err
			}
			if err := writeFile(spec.Path, out, force); err != nil {
				return err
			}

			p.Step("wrote %s", spec.Path)
			p.Dim("  package     %s", spec.Package)
			p.Dim("  go_package  %s", spec.GoPackage)
			p.Dim("\n下一步:")
			p.Command("buf generate            # 或 make api")
			p.Command("co proto gen " + spec.Path + " -t .")
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "覆盖已存在的文件")
	return cmd
}

func newProtoGenCmd() *cobra.Command {
	var (
		target  string
		svcName string
		force   bool
		dryRun  bool
		noWire  bool
	)

	cmd := &cobra.Command{
		Use:   "gen <path>",
		Short: "按 proto 的 rpc 生成 service/biz/data 三层示例",
		Long: `必需 <path> 指向已有 proto；--target/-t 指向含 internal/ 的服务目录，默认当前目录。若多个 service，必须按名称使用 --service。
生成 service/biz/data 三层示例（流式 rpc 只生成 Unimplemented handler，data 是占位）；需先 buf generate / make api 生成 proto 依赖。
非交互；--dry-run 列出文件和接线，不写入。真正执行默认拒绝同名文件，--force 会覆盖；默认尝试插入 fx 锚点，缺锚点则告警并需手工补齐。--no-wire 不接线。`,
		Args: cobra.ExactArgs(1),
		Example: `  co proto gen api/merchant/v1/merchant.proto -t services/merchant/
  co proto gen api/cart/v1/cart.proto -t . --dry-run
  co proto gen api/order/v1/order.proto -t services/order --service OrderAdminService`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProtoGen(cmd, args[0], target, svcName, force, dryRun, noWire)
		},
	}

	f := cmd.Flags()
	f.StringVarP(&target, "target", "t", ".", "服务目录(含 internal/)")
	f.StringVar(&svcName, "service", "", "proto 里有多个 service 时指定用哪个")
	f.BoolVar(&force, "force", false, "覆盖已存在的文件")
	f.BoolVar(&dryRun, "dry-run", false, "只打印将要写入的文件,不落盘")
	f.BoolVar(&noWire, "no-wire", false, "不往 fx.Module 锚点插 provider")
	return cmd
}

func runProtoGen(cmd *cobra.Command, protoPath, target, svcName string, force, dryRun, noWire bool) error {
	p := ui.New()

	f, err := protogen.ParseFile(protoPath)
	if err != nil {
		return err
	}
	svc, err := f.Service(svcName)
	if err != nil {
		return err
	}

	info, err := scaffold.InspectTarget(target)
	if err != nil {
		return err
	}

	spec, err := protogen.NewLayerSpec(f, svc, info.ServiceModule)
	if err != nil {
		return err
	}
	files, err := protogen.RenderLayers(spec)
	if err != nil {
		return err
	}

	if dryRun {
		fmt.Fprintf(cmd.OutOrStdout(), "service    %s\n", info.Root)
		fmt.Fprintf(cmd.OutOrStdout(), "module     %s\n", info.ServiceModule)
		fmt.Fprintf(cmd.OutOrStdout(), "proto      %s (%s)\n", protoPath, svc.Name)
		fmt.Fprintf(cmd.OutOrStdout(), "\ncreate (%d)\n", len(files))
		for _, file := range files {
			fmt.Fprintf(cmd.OutOrStdout(), "  + %s\n", filepath.ToSlash(file.Rel))
		}
		if !noWire {
			fmt.Fprintf(cmd.OutOrStdout(), "\ninsert at anchor (%d)\n", len(spec.WireItems()))
			for _, w := range spec.WireItems() {
				fmt.Fprintf(cmd.OutOrStdout(), "  @ %-24s %s\n", w.Anchor, w.Text)
			}
		}
		return nil
	}

	for _, file := range files {
		dest := filepath.Join(info.Root, file.Rel)
		if !force {
			if _, err := os.Stat(dest); err == nil {
				return fmt.Errorf("%s already exists (use --force to overwrite)", dest)
			} else if !os.IsNotExist(err) {
				return err
			}
		}
	}

	for _, file := range files {
		dest := filepath.Join(info.Root, file.Rel)
		if err := writeFile(dest, file.Content, true); err != nil {
			return err
		}
		p.Step("wrote %s", dest)
	}

	if !noWire {
		wired, skipped := 0, 0
		for _, w := range spec.WireItems() {
			dest := filepath.Join(info.Root, filepath.FromSlash(w.File))
			data, rerr := os.ReadFile(dest)
			if rerr != nil {
				p.Warn("skip %s: %v", w.File, rerr)
				skipped++
				continue
			}
			next, inserted, ierr := scaffold.InsertAtAnchorOnce(w.File, string(data), w.Anchor, w.Text)
			if ierr != nil {
				p.Warn("skip @%s in %s: %v", w.Anchor, w.File, ierr)
				skipped++
				continue
			}
			if !inserted {
				continue
			}
			if err := os.WriteFile(dest, []byte(next), 0o644); err != nil {
				return err
			}
			wired++
		}
		if wired > 0 {
			p.Step("wired %d provider(s) at anchors", wired)
		}
		if skipped > 0 {
			p.Warn("%d anchor(s) skipped; wire New%s / New%sUseCase / New%sRepo by hand",
				skipped, spec.Service.Name, spec.Domain, spec.Domain)
		}
	}

	p.Dim("\n下一步:")
	p.Command("buf generate --path " + filepath.ToSlash(filepath.Dir(protoPath)) + "   # 或 make api")
	p.Command("go build ./...")
	return nil
}

func newProtoServerCmd() *cobra.Command {
	var (
		target  string
		svcName string
		pkgName string
		force   bool
		stdout  bool
	)

	cmd := &cobra.Command{
		Use:   "server <path>",
		Short: "按 proto 里的 service 生成 handler 骨架",
		Long: `必需 <path> 指向已有 proto；若多个 service，使用 --service 指定名称。生成无依赖的 ConnectRPC Handler 骨架，各方法返回 Unimplemented。
默认输出到 internal/service，Go 包名取目标目录名；--stdout 只输出生成代码，不写文件。非交互；直接写入默认拒绝同名文件，--force 会覆盖。
编译前须有 buf generate 产物；完整 CRUD 使用 co resource add。`,
		Args: cobra.ExactArgs(1),
		Example: `  co proto server api/order/v1/order.proto
  co proto server api/order/v1/order.proto --service OrderAdminService
  co proto server api/order/v1/order.proto --stdout`,
		RunE: func(cmd *cobra.Command, args []string) error {
			p := ui.New()

			f, err := protogen.ParseFile(args[0])
			if err != nil {
				return err
			}
			svc, err := f.Service(svcName)
			if err != nil {
				return err
			}
			if pkgName == "" {
				pkgName = filepath.Base(target)
			}

			spec, err := protogen.NewServerSpec(f, svc, pkgName)
			if err != nil {
				return err
			}
			out, err := protogen.RenderServer(spec)
			if err != nil {
				return err
			}

			if stdout {
				_, werr := cmd.OutOrStdout().Write(out)
				return werr
			}

			dest := filepath.Join(target, snakeFile(svc.Name)+".go")
			if err := writeFile(dest, out, force); err != nil {
				return err
			}
			p.Step("wrote %s (%d method(s))", dest, len(svc.Methods))
			return nil
		},
	}

	f := cmd.Flags()
	f.StringVarP(&target, "target", "t", "internal/service", "输出目录")
	f.StringVar(&svcName, "service", "", "proto 里有多个 service 时指定用哪个")
	f.StringVar(&pkgName, "package", "", "输出文件的 Go 包名,默认取 --target 的目录名")
	f.BoolVar(&force, "force", false, "覆盖已存在的文件")
	f.BoolVar(&stdout, "stdout", false, "打到标准输出,不写文件")
	return cmd
}

func writeFile(path string, data []byte, force bool) error {
	if !force {
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("%s already exists (use --force to overwrite)", path)
		}
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(path, data, 0o644)
}

// snakeFile 把 OrderService 变成 order_service。
func snakeFile(s string) string {
	var out []rune
	for i, r := range s {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				out = append(out, '_')
			}
			r += 'a' - 'A'
		}
		out = append(out, r)
	}
	return string(out)
}
