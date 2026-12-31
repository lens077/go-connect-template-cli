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

	"github.com/lens077/go-connect-template-cli/internal/manifest"
	"github.com/lens077/go-connect-template-cli/internal/resource"
)

// templateSource 找到本地模板仓库。
//
// 不走 Fetch 的 clone 分支:测试要验的是引擎,不是网络。CI 里把模板 checkout
// 到任意位置,用 CO_TEMPLATE_DIR 指过来即可。
func templateSource(t *testing.T) (Source, *manifest.Manifest) {
	t.Helper()

	dir := os.Getenv("CO_TEMPLATE_DIR")
	if dir == "" {
		// 默认按并排 checkout 猜:co-cli 与 go-connect-template 同级
		dir = filepath.Join("..", "..", "..", "go-connect-template")
	}
	abs, err := filepath.Abs(dir)
	require.NoError(t, err)

	if _, err := os.Stat(filepath.Join(abs, manifest.Path)); err != nil {
		t.Skipf("模板不在 %s;设置 CO_TEMPLATE_DIR 后重跑", abs)
	}

	src, err := Fetch(context.Background(), FetchOptions{Dir: abs})
	require.NoError(t, err)
	m, err := manifest.Load(src.Root)
	require.NoError(t, err)
	return src, m
}

// combo 是矩阵里的一格。
type combo struct {
	name     string
	features []string
	opts     func(*Options)
}

// 矩阵刻意不含 database 轴:manifest 目前只有 postgres 一个成员,
// mysql/sqlite 按用户要求延后。加进来时在这里补一格即可。
var matrix = []combo{
	{
		name:     "full",
		features: []string{"postgres", "redis", "elasticsearch", "casdoor", "minio", "consul", "config-configcenter", "config-file"},
	},
	{
		name:     "minimal",
		features: []string{"postgres"},
	},
	{
		name:     "no-cache",
		features: []string{"postgres", "elasticsearch", "casdoor", "minio", "consul", "config-configcenter"},
	},
	{
		name:     "no-search",
		features: []string{"postgres", "redis", "casdoor", "minio", "consul", "config-configcenter"},
	},
	{
		name:     "meilisearch",
		features: []string{"postgres", "redis", "meilisearch", "casdoor", "minio", "consul", "config-configcenter"},
	},
	{
		name:     "no-iam",
		features: []string{"postgres", "redis", "elasticsearch", "minio", "consul", "config-configcenter"},
	},
	{
		name:     "no-store",
		features: []string{"postgres", "redis", "elasticsearch", "casdoor", "consul", "config-configcenter"},
	},
	{
		name:     "keep-example",
		features: []string{"postgres", "redis", "meilisearch", "casdoor", "minio", "consul", "config-configcenter"},
		opts: func(o *Options) {
			o.KeepExample = true
			o.NoResource = true
		},
	},
	{
		// 一个 handler 都不注册的骨架。这一格专门守着 server.go 里那个
		// handlerOptions:写成局部变量的话,未使用的局部变量会让它编译不过。
		name:     "no-resource",
		features: []string{"postgres", "redis", "consul", "config-configcenter"},
		opts:     func(o *Options) { o.NoResource = true },
	},
}

// TestPlanMatrix 只算 plan,不落盘也不联网,永远跑。
func TestPlanMatrix(t *testing.T) {
	src, m := templateSource(t)

	for _, c := range matrix {
		t.Run(c.name, func(t *testing.T) {
			opts := Options{
				Name:     "cart",
				Module:   "github.com/acme/shop",
				Dest:     t.TempDir(),
				Layout:   "standalone",
				Features: c.features,
			}
			if c.opts != nil {
				c.opts(&opts)
			}

			p, err := NewPlan(src, m, opts)
			require.NoError(t, err)

			assert.Equal(t, "github.com/acme/shop", p.ServiceModule)
			assert.Equal(t, "cart", p.Names.Name)
			assert.IsIncreasing(t, p.Deletes, "Deletes 必须有序且去重,否则 --dry-run 的输出不可复现")

			// 顶层 exclude 无条件进删除清单,不受 feature 选择和 keep-example 影响
			for _, ex := range m.Exclude {
				assert.Contains(t, p.Deletes, ex, "exclude 项 %s 必须在删除清单里", ex)
			}

			// 关掉的 feature,其文件必须出现在删除清单里
			for _, f := range m.SortedFeatures() {
				if p.Features.Has(f.Name) {
					for _, file := range f.Files {
						assert.NotContains(t, p.Deletes, file, "%s 开着,%s 不该被删", f.Name, file)
					}
				}
			}

			if opts.NoResource {
				assert.Nil(t, p.Resource)
				assert.Empty(t, p.Inserts)
			} else {
				require.NotNil(t, p.Resource)
				assert.Equal(t, "cart", p.Resource.Name)
				assert.NotEmpty(t, p.Inserts)

				// schema 的序号要按「删除执行完之后」的目录算:示例资源被删掉时
				// 0001 空了出来,新资源就该占它,而不是跳到 0002 留个洞
				wantSeq := "00001"
				if opts.KeepExample {
					var preserved []string
					for _, path := range m.Example.Files {
						if filepath.Dir(path) == filepath.Join("internal", "data", "migrations") {
							preserved = append(preserved, filepath.Base(path))
						}
					}
					wantSeq = resource.NextSchemaSeqFrom(preserved)
				}
				assert.Equal(t, wantSeq, p.Resource.SchemaSeq)
				assert.Contains(t, resource.Targets(*p.Resource),
					filepath.Join("internal", "data", "migrations", wantSeq+"_carts.sql"))
			}

			// 示例资源在不 --keep-example 时必须整套删掉
			exampleDeleted := containsAll(p.Deletes, m.Example.Files)
			assert.Equal(t, !opts.KeepExample, exampleDeleted)
		})
	}
}

// TestPlanLayoutForcedFeatures 盯住 layouts.<name>.features:
// 用户没选 config-configcenter,monorepo 也必须替他打开 —— 否则
// CONFIG_SOURCE_FILE 的配置与 control-tower SDK 依赖会被裁掉。
func TestPlanLayoutForcedFeatures(t *testing.T) {
	src, m := templateSource(t)

	forced := m.Layouts["monorepo"].Features
	require.NotEmpty(t, forced, "monorepo 应当声明强制启用的 feature")

	opts := Options{
		Name:     "cart",
		Module:   "github.com/acme/shop",
		Dest:     t.TempDir(),
		Layout:   "monorepo",
		Features: []string{"postgres", "config-file"}, // 刻意不选强制项
	}
	p, err := NewPlan(src, m, opts)
	require.NoError(t, err)

	for _, f := range forced {
		assert.True(t, p.Features.Has(f), "布局强制的 %s 没被启用", f)
		for _, file := range m.Features[f].Files {
			assert.NotContains(t, p.Deletes, file, "%s 被强制启用,%s 不该删", f, file)
		}
	}

	// standalone 不强制,同样的选择下这些 feature 的文件该删就删
	opts.Dest, opts.Layout = t.TempDir(), "standalone"
	sp, err := NewPlan(src, m, opts)
	require.NoError(t, err)
	for _, f := range forced {
		assert.False(t, sp.Features.Has(f), "standalone 不该替用户打开 %s", f)
	}

	require.NoError(t, Apply(context.Background(), sp, nil))
	standalone := filepath.Join(sp.Dest, sp.ServiceDir)
	for _, path := range []string{
		"configs/source.dev.yaml.example",
	} {
		_, err := os.Stat(filepath.Join(standalone, path))
		assert.True(t, os.IsNotExist(err), "%s 应随 config-configcenter 一起裁掉", path)
	}
	for _, path := range []string{"Makefile", "compose.yaml", "deploy/deployment.yaml"} {
		data, err := os.ReadFile(filepath.Join(standalone, path))
		require.NoError(t, err)
		assert.NotContains(t, string(data), "CONFIG_SOURCE_FILE", "%s 残留 Config Center selector 接线", path)
		assert.NotContains(t, string(data), "config-source", "%s 残留 Config Center selector 挂载", path)
	}
}

// TestPlanDevDependencies 盯住生成后打给用户的那份「先起这些容器」清单。
//
// 两件事必须成立:清单里的 compose 文件在生成物里真的存在(不能指着一个
// 被裁掉的路径),以及硬依赖排在可选依赖前面 —— 用户会照着从上往下敲。
func TestPlanDevDependencies(t *testing.T) {
	src, m := templateSource(t)

	newPlan := func(features ...string) *Plan {
		p, err := NewPlan(src, m, Options{
			Name:     "cart",
			Module:   "github.com/acme/shop",
			Dest:     t.TempDir(),
			Layout:   "standalone",
			Features: features,
		})
		require.NoError(t, err)
		return p
	}

	t.Run("只列启用了的 feature", func(t *testing.T) {
		deps := newPlan("postgres", "redis").DevDependencies()
		require.NotEmpty(t, deps, "postgres 至少要声明一个 dev_compose")

		var required, optional int
		for _, d := range deps {
			assert.True(t, m.Features[d.Feature].DevCompose != "", "%s 没声明 dev_compose", d.Feature)
			assert.NotEqual(t, "elasticsearch", d.Feature, "没启用的 feature 不该出现在清单里")
			if d.Required {
				required++
				assert.Zero(t, optional, "硬依赖必须排在可选依赖前面")
			} else {
				optional++
			}
		}
		assert.NotZero(t, required, "postgres/redis 是启动硬依赖")
	})

	t.Run("compose 文件不能被裁掉", func(t *testing.T) {
		p := newPlan("postgres", "redis", "elasticsearch", "consul")
		for _, d := range p.DevDependencies() {
			assert.NotContains(t, p.Deletes, d.Compose, "%s 的 compose 被删了却还在清单里", d.Feature)
			_, err := os.Stat(filepath.Join(src.Root, filepath.FromSlash(d.Compose)))
			assert.NoError(t, err, "%s 的 dev_compose 在模板里不存在", d.Feature)
		}
	})
}

func TestPlanSearchAdapterChoice(t *testing.T) {
	src, m := templateSource(t)
	newPlan := func(features ...string) *Plan {
		p, err := NewPlan(src, m, Options{
			Name: "cart", Module: "github.com/acme/shop", Dest: t.TempDir(),
			Layout: "standalone", Features: features, NoResource: true,
		})
		require.NoError(t, err)
		return p
	}

	t.Run("Elasticsearch 不携带 Meilisearch 实现", func(t *testing.T) {
		p := newPlan("postgres", "elasticsearch")
		assert.Contains(t, p.Deletes, "internal/data/search_meilisearch.go")
		assert.Contains(t, p.Deletes, "infrastructure/meilisearch/compose.yaml")
		assert.Contains(t, p.DropRequires, "github.com/meilisearch/meilisearch-go")
		assert.NotContains(t, p.Deletes, "internal/data/search_catalog.go")
		assert.NotContains(t, p.Deletes, "internal/data/search_elasticsearch.go")
	})

	t.Run("Meilisearch 不携带 Elasticsearch 实现", func(t *testing.T) {
		p := newPlan("postgres", "meilisearch")
		assert.Contains(t, p.Deletes, "internal/data/search_elasticsearch.go")
		assert.Contains(t, p.Deletes, "internal/data/search_elasticsearch_log.go")
		assert.Contains(t, p.Deletes, "infrastructure/elasticsearch/compose.yaml")
		assert.Contains(t, p.DropRequires, "github.com/elastic/go-elasticsearch/v9")
		assert.Contains(t, p.DropRequires, "github.com/elastic/elastic-transport-go/v8")
		assert.NotContains(t, p.Deletes, "internal/data/search_catalog.go")
		assert.NotContains(t, p.Deletes, "internal/data/search_meilisearch.go")
	})
}

func TestDetectFeaturesIgnoresSharedSearchFiles(t *testing.T) {
	_, m := templateSource(t)

	for _, tc := range []struct {
		name, selected, other, adapter, requirement string
	}{
		{"elasticsearch", "elasticsearch", "meilisearch", "search_elasticsearch.go", "github.com/elastic/go-elasticsearch/v9 v9.0.0"},
		{"meilisearch", "meilisearch", "elasticsearch", "search_meilisearch.go", "github.com/meilisearch/meilisearch-go v0.36.3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dataDir := filepath.Join(root, "internal", "data")
			require.NoError(t, os.MkdirAll(dataDir, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(dataDir, "search_catalog.go"), []byte("package data\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(dataDir, tc.adapter), []byte("package data\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "go.mod"), []byte(
				"module github.com/acme/shop\n\ngo 1.26\n\nrequire "+tc.requirement+"\n"), 0o644))

			features, err := DetectFeatures(root, m)
			require.NoError(t, err)
			assert.True(t, features.Has(tc.selected))
			assert.False(t, features.Has(tc.other), "共享的 search_catalog.go 不能证明另一个 adapter 已启用")
		})
	}
}

func TestPlanRejects(t *testing.T) {
	src, m := templateSource(t)
	base := Options{Name: "cart", Module: "github.com/acme/shop", Layout: "standalone", Features: []string{"postgres"}}

	t.Run("布局名不存在", func(t *testing.T) {
		o := base
		o.Dest, o.Layout = t.TempDir(), "nope"
		_, err := NewPlan(src, m, o)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unknown layout")
	})

	t.Run("module 路径非法", func(t *testing.T) {
		o := base
		o.Dest, o.Module = t.TempDir(), "not a module"
		_, err := NewPlan(src, m, o)
		require.Error(t, err)
	})

	t.Run("资源名非法", func(t *testing.T) {
		o := base
		o.Dest, o.Name = t.TempDir(), "Cart"
		_, err := NewPlan(src, m, o)
		require.Error(t, err)
	})

	t.Run("必选组一个都没选", func(t *testing.T) {
		o := base
		o.Dest, o.Features = t.TempDir(), []string{"redis"}
		_, err := NewPlan(src, m, o)
		require.Error(t, err)
	})

	t.Run("检索 adapter 不能同时选择", func(t *testing.T) {
		o := base
		o.Dest = t.TempDir()
		o.Features = []string{"postgres", "elasticsearch", "meilisearch"}
		_, err := NewPlan(src, m, o)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "exclusive")
	})

	t.Run("保留搜索示例时必须选择一个 adapter", func(t *testing.T) {
		o := base
		o.Dest, o.KeepExample, o.NoResource = t.TempDir(), true, true
		_, err := NewPlan(src, m, o)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "requires one of")
	})
}

func TestApplyRefusesNonEmptyDest(t *testing.T) {
	src, m := templateSource(t)

	dest := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dest, "README.md"), []byte("x"), 0o644))

	p, err := NewPlan(src, m, Options{
		Name: "cart", Module: "github.com/acme/shop", Dest: dest,
		Layout: "standalone", Features: []string{"postgres"},
	})
	require.NoError(t, err)

	// 往非空目录里生成会把两边的文件混在一起,且无法回滚
	err = Apply(context.Background(), p, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not empty")
}

// TestGenerateMatrix 真生成并编译。
//
// 这是整套东西唯一的端到端保障:标记裁剪删错一行、锚点插错位置、go.mod 少删
// 一条依赖,都只在这里暴露。代价是每一格都要跑 buf/sqlc/go mod tidy,
// 联网且以分钟计,所以 -short 直接跳过。
func TestGenerateMatrix(t *testing.T) {
	if testing.Short() {
		t.Skip("生成矩阵要联网并调用 buf/sqlc,-short 下跳过")
	}
	requireTools(t, "go", "buf", "sqlc")

	src, m := templateSource(t)

	for _, c := range matrix {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			opts := Options{
				Name:     "cart",
				Module:   "github.com/acme/shop",
				Dest:     t.TempDir(),
				Layout:   "standalone",
				Features: c.features,
			}
			if c.opts != nil {
				c.opts(&opts)
			}

			p, err := NewPlan(src, m, opts)
			require.NoError(t, err)
			require.NoError(t, Apply(context.Background(), p, nil))

			root := filepath.Join(p.Dest, p.ServiceDir)
			assertSearchAdapterIsolation(t, root, p.Features)
			assertFeatureTestFiles(t, root, m, p.Features)
			assertExcluded(t, root, m)
			goBuild(t, root, src.Root)
			// 生成物自带的测试必须能跑:fx 依赖图校验(cmd/server)和各 adapter 的契约测试
			// 都随 feature 走。go build 看不见 fx 图是否闭合,只有这里能抓到。
			goTest(t, root)
		})
	}
}

// assertFeatureTestFiles 按 manifest 数据驱动地核对 _test.go 的去留:
// 选中 feature 的测试文件必须在,未选 feature 的必须不在。以后给 adapter 补测试
// 只需在 manifest 里登记,这条断言自动覆盖。
func assertFeatureTestFiles(t *testing.T, root string, m *manifest.Manifest, set manifest.FeatureSet) {
	t.Helper()
	// 同一个测试文件可能被多个 feature 共有(如 search_catalog_test.go):任一 owner 启用即应保留
	owners := map[string][]string{}
	for name, f := range m.Features {
		for _, file := range f.Files {
			if strings.HasSuffix(file, "_test.go") {
				owners[file] = append(owners[file], name)
			}
		}
	}
	require.NotEmpty(t, owners, "manifest 里没有任何 _test.go:adapter 测试没登记")
	for file, names := range owners {
		_, err := os.Stat(filepath.Join(root, file))
		if set.HasAny(names) {
			assert.NoErrorf(t, err, "%s 归属 %v,已选中却不在生成物里", file, names)
		} else {
			assert.Truef(t, os.IsNotExist(err), "%s 归属 %v,未选中却留在生成物里", file, names)
		}
	}
}

// assertExcluded 核对 manifest 顶层 exclude 的每一项都不在生成物里。
// 数据驱动:模板往 exclude 里加东西,这条断言自动跟上。
func assertExcluded(t *testing.T, root string, m *manifest.Manifest) {
	t.Helper()
	require.NotEmpty(t, m.Exclude, "模板 manifest 应至少排除 TODO.md 这类自身元数据")
	for _, ex := range m.Exclude {
		_, err := os.Stat(filepath.Join(root, ex))
		assert.Truef(t, os.IsNotExist(err), "exclude 项 %s 不该进入生成物", ex)
	}
}

func goTest(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoErrorf(t, err, "go test ./... 在 %s 失败:\n%s", dir, out)
}

// TestGenerateMonorepo 单独一格:monorepo 的 proto 落在仓库根,
// buf 也只能在根上跑,和 standalone 完全不是一条路径。
func TestGenerateMonorepo(t *testing.T) {
	if testing.Short() {
		t.Skip("生成矩阵要联网并调用 buf/sqlc,-short 下跳过")
	}
	requireTools(t, "go")

	src, m := templateSource(t)

	dest := t.TempDir()
	p, err := NewPlan(src, m, Options{
		Name:     "cart",
		Module:   "github.com/acme/ecommerce/backend",
		Dest:     dest,
		Layout:   "monorepo",
		Features: []string{"postgres", "redis", "consul"},
	})
	require.NoError(t, err)
	require.NoError(t, Apply(context.Background(), p, nil))

	root := filepath.Join(dest, p.ServiceDir)

	// monorepo 不生成 go.mod —— 用根仓库那个
	_, err = os.Stat(filepath.Join(root, "go.mod"))
	assert.True(t, os.IsNotExist(err), "monorepo 下服务目录不该有 go.mod")

	// proto 搬到了仓库根的 api/ 下,服务目录里不该留空壳
	_, err = os.Stat(filepath.Join(dest, p.ProtoDir, "cart", "v1", "cart.proto"))
	assert.NoError(t, err)
	_, err = os.Stat(filepath.Join(root, "api"))
	assert.True(t, os.IsNotExist(err), "api/ 应当整棵搬走,不留空目录")

	// config-configcenter 由 layouts.monorepo.features 强制启用(上面的 Features
	// 里没选它),而且必须通过 control-tower 的 adapter 接入 go-connect-kit。
	cfgFile := filepath.Join(root, "internal", "pkg", "config", "config.go")
	assertFileContains(t, cfgFile, "controlsource.NewKitSource")
	assertFileContains(t, cfgFile, "kitconfig.FromEnvironment")

	// root_packages 在 monorepo 里由仓库根提供:服务内不能留副本,导入必须指向根。
	// 曾经的表现:每个服务各带一份 constants 影子副本,与根上那份漂移;upgrade 对
	// 已清掉副本的服务又把它报成 added 带回来。
	require.NotEmpty(t, p.Layout.RootPackages, "monorepo 应当声明 root_packages(至少 constants)")
	for _, pkg := range p.Layout.RootPackages {
		_, err = os.Stat(filepath.Join(root, pkg))
		assert.True(t, os.IsNotExist(err), "monorepo 下服务目录不该有 %s/ 副本", pkg)
		assert.Contains(t, p.Deletes, pkg)
		assertTreeNotContains(t, root, p.ServiceModule+"/"+pkg)
	}
	assertFileContains(t, filepath.Join(root, "cmd", "server", "main.go"), p.Opts.Module+"/constants")

	// 往同一个 monorepo 里再生成一个服务。这是常态 —— 谁都不会只生成一个服务。
	p2, err := NewPlan(src, m, Options{
		Name:     "order",
		Module:   "github.com/acme/ecommerce/backend",
		Dest:     dest,
		Layout:   "monorepo",
		Features: []string{"postgres", "redis", "consul"},
	})
	require.NoError(t, err)
	require.NoError(t, Apply(context.Background(), p2, nil), "第二个服务不该被挡住")

	_, err = os.Stat(filepath.Join(dest, p2.ProtoDir, "order", "v1", "order.proto"))
	assert.NoError(t, err)

	// 到这里为止都只是在断言字符串和路径 —— 而 monorepo 真正会错的地方是导入路径:
	// proto 被搬出了服务目录,导入前缀就得跟着仓库根走(<Module>/api),不能再用
	// <ServiceModule>/api。只有编译才验得出来,所以这里必须真编一次。
	requireTools(t, "buf")
	buildMonorepo(t, src, dest, p, []string{"cart", "order"})
}

// buildMonorepo 把生成结果补成一个能编译的仓库再 go build。
//
// monorepo 布局刻意不生成 go.mod / buf.yaml / third_party(layout.drop 里列着),
// 因为真实仓库里这些由根统一提供。测试得把这份「根」补出来 —— 直接拿模板的那几份,
// 改掉 module 行即可,这也正是从零起一个 monorepo 时要做的事。
func buildMonorepo(t *testing.T, src Source, dest string, p *Plan, services []string) {
	t.Helper()

	// p.ServiceDir 是 backend/services/<name>,module 根在 backend/ ——
	// 也就是服务目录往上两级。不写死 "backend",布局改了这里跟着变。
	modRoot := filepath.Dir(filepath.Dir(filepath.Join(dest, p.ServiceDir)))

	// root_packages(如 constants)在 monorepo 里由根仓库提供,服务内副本已删、
	// 导入已改写到 <Module>/<pkg>;真实仓库里根上有一份,这里从模板搬一份充当
	rootFiles := append([]string{"go.mod", "go.sum", "buf.yaml", "buf.lock", "buf.gen.yaml", "third_party"},
		p.Layout.RootPackages...)
	for _, f := range rootFiles {
		from, to := filepath.Join(src.Root, f), filepath.Join(modRoot, f)
		info, err := os.Stat(from)
		require.NoErrorf(t, err, "模板里没有 %s", f)
		if info.IsDir() {
			require.NoError(t, copyTree(from, to, nil))
		} else {
			require.NoError(t, copyFile(from, to, info.Mode().Perm()))
		}
	}

	goMod := filepath.Join(modRoot, "go.mod")
	require.NoError(t, RewriteGoMod(goMod, p.Opts.Module, nil))

	// buf 必须在仓库根跑,--path 不可省:third_party 下那份 WKT 副本与 buf 内置的
	// 同名,整模块构建会报 name conflict over google.protobuf.Any
	paths := []string{}
	for _, s := range services {
		paths = append(paths,
			filepath.Join("api", s),
			filepath.Join("services", s, "internal", "conf"))
	}
	for _, rel := range paths {
		cmd := exec.Command("buf", "generate", "--template", "buf.gen.yaml", "--path", filepath.ToSlash(rel))
		cmd.Dir = modRoot
		out, err := cmd.CombinedOutput()
		require.NoErrorf(t, err, "buf generate --path %s 失败:\n%s", rel, out)
	}

	goBuild(t, modRoot, src.Root)
}

func TestGeneratePrunesMarkers(t *testing.T) {
	src, m := templateSource(t)

	dest := t.TempDir()
	p, err := NewPlan(src, m, Options{
		Name:     "cart",
		Module:   "github.com/acme/shop",
		Dest:     dest,
		Layout:   "standalone",
		Features: []string{"postgres", "consul", "config-configcenter"},
	})
	require.NoError(t, err)
	require.NoError(t, Apply(context.Background(), p, nil))

	root := filepath.Join(dest, p.ServiceDir)

	// 生成物里不该残留任何裁剪标记(锚点除外 —— 它要留给 resource add 用)
	require.NoError(t, filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if commentPrefixFor(relTo(root, path)) == "" {
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		for _, bad := range []string{beginToken, endToken, markerPrefix + "redis"} {
			assert.NotContains(t, string(data), bad, "%s 里残留了标记", relTo(root, path))
		}
		return nil
	}))

	// 关掉的 feature:源码与 provider 行必须消失；tidy 可因 kit 的模块图
	// 保留 transitive require，但它不能再是生成物的直接依赖。
	_, err = os.Stat(filepath.Join(root, "internal", "data", "cache_redis.go"))
	assert.True(t, os.IsNotExist(err))

	gomod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	require.NoError(t, err)
	parsed, err := modfile.Parse("go.mod", gomod, nil)
	require.NoError(t, err)
	for _, dependency := range parsed.Require {
		if dependency.Mod.Path == "github.com/redis/go-redis/v9" ||
			dependency.Mod.Path == "github.com/redis/go-redis/extra/redisotel-native/v9" {
			assert.True(t, dependency.Indirect, "%s must not remain a direct dependency when redis is disabled", dependency.Mod.Path)
		}
	}
	assert.Contains(t, string(gomod), "module github.com/acme/shop")
	assert.Contains(t, string(gomod), "github.com/lens077/go-connect-kit")

	for _, rel := range []string{
		"internal/pkg/dbutil",
		"internal/pkg/env",
		"internal/pkg/meta",
		"internal/pkg/config/live.go",
		"internal/pkg/config/source.go",
		"internal/pkg/log/es.go",
		"internal/pkg/healthcheck/consul.go",
	} {
		_, statErr := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
		assert.True(t, os.IsNotExist(statErr), "生成物不应带回 kit 实现副本 %s", rel)
	}
	assertFileContains(t, filepath.Join(root, "internal", "data", "data.go"), "go-connect-kit/dbutil")

	// 留下的东西也要真的留下
	assertFileContains(t, filepath.Join(root, "internal", "data", "data.go"), "NewPostgres")

	// schema 落盘时必须带 000NN_ 前缀:sqlc 按文件名排序读整个 migrations 目录,
	// 不带前缀的文件在字典序里排到所有 000NN_ 之后,后续资源引用它就建不起外键
	assertFileContains(t, filepath.Join(root, "internal", "data", "migrations", "00001_carts.sql"),
		"CREATE TABLE IF NOT EXISTS carts")
}

func TestAddResource(t *testing.T) {
	if testing.Short() {
		t.Skip("要先完整生成一个服务,-short 下跳过")
	}
	src, m := templateSource(t)

	dest := t.TempDir()
	p, err := NewPlan(src, m, Options{
		Name:     "cart",
		Module:   "github.com/acme/shop",
		Dest:     dest,
		Layout:   "standalone",
		Features: []string{"postgres", "redis", "consul"},
	})
	require.NoError(t, err)
	require.NoError(t, Apply(context.Background(), p, nil))

	root := filepath.Join(dest, p.ServiceDir)

	add, err := NewAddPlan(src, m, AddOptions{Dir: root, Name: "order"})
	require.NoError(t, err)

	// feature 从已生成的服务里探测出来,不该冒出 elasticsearch
	assert.True(t, add.Features.Has("postgres"))
	assert.False(t, add.Features.Has("elasticsearch"))

	require.NoError(t, add.Apply(context.Background(), m, nil))

	assertFileContains(t, filepath.Join(root, "internal", "biz", "order.go"), "OrderUseCase")
	// 序号要接着服务里已有的 schema 往下走(cart 占了 0001),
	// 否则两套资源都叫 00001_,谁先建表就成了字典序的巧合
	assert.Equal(t, "00002", add.Spec.SchemaSeq)
	assertFileContains(t, filepath.Join(root, "internal", "data", "migrations", "00002_orders.sql"),
		"CREATE TABLE IF NOT EXISTS orders")
	assertFileContains(t, filepath.Join(root, "api", "order", "v1", "order.proto"), "service OrderService")
	// 新资源要被接到锚点上,否则生成了却没人用
	assertFileContains(t, filepath.Join(root, "internal", "server", "server.go"), "orderv1connect")

	t.Run("重复添加时报错而不是悄悄覆盖", func(t *testing.T) {
		_, err := NewAddPlan(src, m, AddOptions{Dir: root, Name: "order"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "--force")
	})
}

func assertSearchAdapterIsolation(t *testing.T, root string, features manifest.FeatureSet) {
	t.Helper()

	forbidden := []string{}
	switch {
	case features.Has("elasticsearch"):
		forbidden = []string{"meilisearch"}
		_, err := os.Stat(filepath.Join(root, "internal", "data", "search_meilisearch.go"))
		assert.True(t, os.IsNotExist(err), "ES 产物不应包含 Meilisearch adapter 文件")
	case features.Has("meilisearch"):
		forbidden = []string{"elasticsearch", "github.com/elastic/"}
		_, err := os.Stat(filepath.Join(root, "internal", "data", "search_elasticsearch.go"))
		assert.True(t, os.IsNotExist(err), "Meilisearch 产物不应包含 ES adapter 文件")
	default:
		forbidden = []string{"elasticsearch", "meilisearch", "github.com/elastic/"}
	}

	require.NoError(t, filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		ext := filepath.Ext(path)
		base := filepath.Base(path)
		isYAMLExample := strings.HasSuffix(path, ".yaml.example") || strings.HasSuffix(path, ".yml.example")
		// go.sum 只是下载校验记录,不代表生成物直接依赖或包含对应实现。
		// .md 也检查:模板 README 用 <!-- +co:x --> 标记按 adapter 裁剪,文档不该再提另一个。
		if ext != ".go" && ext != ".proto" && ext != ".yaml" && ext != ".yml" && ext != ".md" && !isYAMLExample && base != "go.mod" && base != "Makefile" {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		content := strings.ToLower(string(data))
		for _, needle := range forbidden {
			assert.NotContains(t, content, needle, "%s 泄漏了未选择的检索 adapter", relTo(root, path))
		}
		return nil
	}))
}

func requireTools(t *testing.T, names ...string) {
	t.Helper()
	for _, n := range names {
		if _, err := exec.LookPath(n); err != nil {
			t.Skipf("PATH 里没有 %s", n)
		}
	}
}

func goBuild(t *testing.T, dir, templateRoot string) {
	t.Helper()
	addLocalModuleReplacements(t, dir, templateRoot)

	tidy := exec.Command("go", "mod", "tidy")
	tidy.Dir = dir
	out, err := tidy.CombinedOutput()
	require.NoErrorf(t, err, "go mod tidy 在 %s 失败:\n%s", dir, out)

	cmd := exec.Command("go", "build", "./...")
	cmd.Dir = dir
	out, err = cmd.CombinedOutput()
	require.NoErrorf(t, err, "go build ./... 在 %s 失败:\n%s", dir, out)
}

// CO_USE_LOCAL_MODULES=1 lets the pre-release generation matrix validate local
// sibling modules. The default path resolves published versions and must fail
// when a declared release is unavailable.
func addLocalModuleReplacements(t *testing.T, dir, templateRoot string) {
	t.Helper()
	if os.Getenv("CO_USE_LOCAL_MODULES") != "1" {
		return
	}
	parent := filepath.Dir(templateRoot)
	for module, sibling := range map[string]string{
		"github.com/lens077/go-connect-kit": "go-connect-kit",
		"github.com/lens077/control-tower":  "control-tower",
	} {
		root := filepath.Join(parent, sibling)
		if _, err := os.Stat(filepath.Join(root, "go.mod")); os.IsNotExist(err) {
			continue
		} else {
			require.NoError(t, err)
		}
		cmd := exec.Command("go", "mod", "edit", "-replace="+module+"="+root)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoErrorf(t, err, "为生成物添加临时本地依赖 %s 失败:\n%s", module, out)
	}
}

func assertFileContains(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), want, path)
}

// assertTreeNotContains 断言整棵树的文本文件里都没有某个字符串。
func assertTreeNotContains(t *testing.T, root, needle string) {
	t.Helper()
	require.NoError(t, filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		if isText(data) {
			assert.NotContains(t, string(data), needle, relTo(root, p))
		}
		return nil
	}))
}

func relTo(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(rel)
}

func containsAll(hay, needles []string) bool {
	if len(needles) == 0 {
		return false
	}
	set := map[string]bool{}
	for _, h := range hay {
		set[h] = true
	}
	for _, n := range needles {
		if !set[n] {
			return false
		}
	}
	return true
}
