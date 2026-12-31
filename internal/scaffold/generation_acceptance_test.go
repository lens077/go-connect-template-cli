package scaffold

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/mod/modfile"
	"golang.org/x/mod/semver"
)

// TestGeneratedGoVersionContract checks the standalone module directive and both
// Docker build layouts without fetching generator tools or published modules.
func TestGeneratedGoVersionContract(t *testing.T) {
	src, manifest := templateSource(t)
	templateGoMod, err := os.ReadFile(filepath.Join(src.Root, "go.mod"))
	require.NoError(t, err)
	templateMod, err := modfile.Parse("go.mod", templateGoMod, nil)
	require.NoError(t, err)
	require.NotNil(t, templateMod.Go)
	version := templateMod.Go.Version

	for _, layout := range []string{"standalone", "monorepo"} {
		t.Run(layout, func(t *testing.T) {
			plan, err := NewPlan(src, manifest, Options{
				Name: "cart", Module: "github.com/acme/cart", Dest: t.TempDir(),
				Layout: layout, Features: []string{"postgres", "config-file"}, NoResource: true,
			})
			require.NoError(t, err)
			plan.Hooks = nil
			require.NoError(t, Apply(context.Background(), plan, nil))
			root := filepath.Join(plan.Dest, plan.ServiceDir)
			if layout == "standalone" {
				raw, err := os.ReadFile(filepath.Join(root, "go.mod"))
				require.NoError(t, err)
				parsed, err := modfile.Parse("go.mod", raw, nil)
				require.NoError(t, err)
				require.NotNil(t, parsed.Go)
				assert.Equal(t, version, parsed.Go.Version)
			}
			dockerfile, err := os.ReadFile(filepath.Join(root, "Dockerfile"))
			require.NoError(t, err)
			makefile, err := os.ReadFile(filepath.Join(root, "Makefile"))
			require.NoError(t, err)
			assert.Contains(t, string(dockerfile), "golang:"+version+"-")
			assert.Contains(t, string(makefile), "golang:"+version+"-")
		})
	}
}

func TestGeneratedServiceUsesPublishedSharedKit(t *testing.T) {
	requireTools(t, "go")

	src, manifest := templateSource(t)
	plan, err := NewPlan(src, manifest, Options{
		Name:       "cart",
		Module:     "github.com/acme/cart",
		Dest:       t.TempDir(),
		Layout:     "standalone",
		Features:   []string{"postgres"},
		NoResource: true,
	})
	require.NoError(t, err)
	require.NoError(t, Apply(context.Background(), plan, nil))
	root := filepath.Join(plan.Dest, plan.ServiceDir)

	for _, rel := range []string{
		"internal/pkg/env",
		"internal/pkg/meta",
		"internal/pkg/dbutil",
		"internal/pkg/healthcheck",
	} {
		_, statErr := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
		assert.True(t, os.IsNotExist(statErr), "生成物不应包含本地共享实现 %s", rel)
	}

	goModPath := filepath.Join(root, "go.mod")
	goMod, err := os.ReadFile(goModPath)
	require.NoError(t, err)
	parsed, err := modfile.Parse(goModPath, goMod, nil)
	require.NoError(t, err)

	const kitModule = "github.com/lens077/go-connect-kit"
	var kitVersion string
	for _, dependency := range parsed.Require {
		if dependency.Mod.Path == kitModule {
			kitVersion = dependency.Mod.Version
			assert.False(t, dependency.Indirect, "go-connect-kit 必须是直接依赖")
			break
		}
	}
	require.NotEmpty(t, kitVersion, "生成物必须固定 go-connect-kit 版本")
	require.True(t, semver.IsValid(kitVersion), "go-connect-kit 版本不是有效 semver: %q", kitVersion)
	for _, replacement := range parsed.Replace {
		assert.NotEqual(t, kitModule, replacement.Old.Path, "生成物不能用 replace 伪造 go-connect-kit 发布")
	}

	dockerfile, err := os.ReadFile(filepath.Join(root, "Dockerfile"))
	require.NoError(t, err)
	assert.Contains(t, string(dockerfile), "-X github.com/lens077/go-connect-kit/meta.Version=$VERSION")
	assert.NotContains(t, string(dockerfile), "-X main.Version=$VERSION")

	for _, rel := range []string{"configs/dev.yml", "configs/config.yaml.example"} {
		contents, readErr := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		require.NoError(t, readErr)
		assert.NotContains(t, string(contents), "\nauth:", "未启用 casdoor 时 %s 不应保留 auth 配置", rel)
	}

	// 验收目标是「已发布」的 kit:本地 replace(CO_USE_LOCAL_MODULES)代替不了
	// 代理上的真实拉取。kit 发新版本时 tag push 之前代理上没有可验证的对象,
	// 跳过并说明;push 后 go list 能看到该版本,验收自动恢复执行。
	listCmd := exec.Command("go", "list", "-m", "-versions", kitModule)
	listCmd.Dir = root
	listOut, listErr := listCmd.Output()
	if listErr != nil || !strings.Contains(" "+string(listOut)+" ", " "+kitVersion+" ") {
		t.Skipf("go-connect-kit %s 尚未发布到模块代理(push tag 后此验收自动生效);go list: %s (%v)",
			kitVersion, strings.TrimSpace(string(listOut)), listErr)
	}

	for _, command := range [][]string{
		{"go", "build", "./..."},
		{"go", "test", "-count=1", "./..."},
	} {
		cmd := exec.Command(command[0], command[1:]...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GOWORK=off", "CO_USE_LOCAL_MODULES=")
		output, commandErr := cmd.CombinedOutput()
		require.NoErrorf(t, commandErr, "生成物命令 %v 无法使用已发布的 %s@%s 完成:\n%s", command, kitModule, kitVersion, output)
	}
}
