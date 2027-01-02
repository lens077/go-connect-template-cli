package cli

import (
	"fmt"
	"os/exec"

	"github.com/spf13/cobra"

	"github.com/lens077/go-connect-template-cli/internal/manifest"
	"github.com/lens077/go-connect-template-cli/internal/ui"
)

func newDoctorCmd() *cobra.Command {
	var tmpl templateFlags

	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "检查生成后要用到的外部工具",
		Long: `非交互；检查所选模板 manifest 中工具的 PATH 位置并给出安装提示，不安装工具、不生成服务。
远端模板仍可能下载并写缓存；指定 --template-dir 复用本地模板。必需工具缺失返回非零，可选工具缺失只告警。
co new 的生成 hook 缺失或失败可能仍返回成功；请根据提示补齐并实际构建。`,
		Example: `  co doctor
  co doctor --template-dir ./go-connect-template`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			p := ui.New()

			_, m, err := tmpl.fetch(cmd.Context())
			if err != nil {
				return err
			}

			var missingRequired []string
			for _, t := range m.Tools {
				path, lerr := exec.LookPath(t.Name)
				switch {
				case lerr == nil:
					p.Step("%-24s %s", t.Name, path)
				case t.Required:
					missingRequired = append(missingRequired, t.Name)
					p.Error("%-24s 未找到(必需)", t.Name)
					printHint(p, t)
				default:
					p.Warn("%-24s 未找到(可选)", t.Name)
					printHint(p, t)
				}
			}

			if len(missingRequired) > 0 {
				return fmt.Errorf("missing required tool(s): %v", missingRequired)
			}
			return nil
		},
	}

	tmpl.register(cmd)
	return cmd
}

func printHint(p *ui.Printer, t manifest.Tool) {
	if t.Hint != "" {
		p.Command(t.Hint)
	}
}
