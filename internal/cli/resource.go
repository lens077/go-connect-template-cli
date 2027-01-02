package cli

import (
	"os"

	"github.com/spf13/cobra"

	"github.com/lens077/go-connect-template-cli/internal/scaffold"
	"github.com/lens077/go-connect-template-cli/internal/ui"
)

func newResourceCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "resource <command>",
		Short:   "在已有服务里新增资源",
		Aliases: []string{"res"},
	}
	cmd.AddCommand(newResourceAddCmd())
	return cmd
}

func newResourceAddCmd() *cobra.Command {
	var (
		tmpl     templateFlags
		dir      string
		features []string
		force    bool
		dryRun   bool
	)

	cmd := &cobra.Command{
		Use:   "add <name>",
		Short: "生成一套资源(proto + SQL + biz/data/service)",
		Long: `必需 <name> 为小写 snake_case，不能是 Go 关键字；--dir 默认为当前服务目录。
依赖已有服务结构与模板 manifest，自动反推 feature，可用 --feature 覆盖。非交互。
--dry-run 不写服务目录；远端模板仍可能下载并写缓存。写入会生成 proto、SQL、三层代码与接线；同名文件默认拒绝覆盖，--force 有覆盖风险。
随后运行 make api && make conf（monorepo）或 buf generate（独立仓库）、按需生成 SQL，再 go build ./...。`,
		Args: cobra.ExactArgs(1),
		Example: `  co resource add order --dir backend/services/cart --dry-run
  co resource add order --dir backend/services/cart`,
		RunE: func(cmd *cobra.Command, args []string) error {
			p := ui.New()

			src, m, err := tmpl.fetch(cmd.Context())
			if err != nil {
				return err
			}

			plan, err := scaffold.NewAddPlan(src, m, scaffold.AddOptions{
				Dir: dir, Name: args[0], Features: features, Force: force,
			})
			if err != nil {
				return err
			}

			if dryRun {
				plan.Describe(os.Stdout)
				return nil
			}
			if err := plan.Apply(cmd.Context(), m, p); err != nil {
				return err
			}

			p.Title("\ndone")
			p.Dim("\n下一步:")
			p.Command("make api && make conf   # 或 buf generate")
			p.Command("go build ./...")
			return nil
		},
	}

	tmpl.register(cmd)
	f := cmd.Flags()
	f.StringVarP(&dir, "dir", "d", ".", "服务目录")
	f.StringSliceVar(&features, "feature", nil, "覆盖自动探测到的 feature,可重复")
	f.BoolVar(&force, "force", false, "覆盖已存在的同名文件")
	f.BoolVar(&dryRun, "dry-run", false, "预览，不写服务目录（远端模板仍可能写缓存）")

	return cmd
}
