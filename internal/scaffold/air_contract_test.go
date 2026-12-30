package scaffold

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGeneratedAirContract(t *testing.T) {
	src, m := templateSource(t)
	// CLI is compatible with older template revisions; this contract is
	// mandatory once the template declares the new Air cache exclusion.
	found := false
	for _, path := range m.Exclude {
		if path == ".air" {
			found = true
		}
	}
	if !found {
		t.Skip("template revision predates make air")
	}
	// Check a local developer checkout can contain Air state without copying it.
	copied := filepath.Join(t.TempDir(), "template")
	require.NoError(t, copyTree(src.Root, copied, PathSkipper(".git", ".air")))
	require.NoError(t, os.Mkdir(filepath.Join(copied, ".air"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(copied, ".air", "synthetic-cache"), []byte("not generated source"), 0o600))
	src.Root = copied
	for _, layout := range []string{"standalone", "monorepo"} {
		t.Run(layout, func(t *testing.T) {
			p, err := NewPlan(src, m, Options{Name: "air_smoke", Module: "example.invalid/air-smoke", Dest: t.TempDir(), Layout: layout, Features: []string{"postgres", "config-file"}, NoResource: true})
			require.NoError(t, err)
			// No generator hook is needed to prove copying/overlay. CI must not install Air.
			p.Hooks = nil
			require.NoError(t, Apply(context.Background(), p, nil))
			root := filepath.Join(p.Dest, p.ServiceDir)
			makefile, err := os.ReadFile(filepath.Join(root, "Makefile"))
			require.NoError(t, err)
			require.Contains(t, string(makefile), "air:\n\tbash tools/air/dev.sh")
			for _, name := range []string{"air.toml", "dev.sh", "run-service.sh", "portcheck.go"} {
				want, err := os.ReadFile(filepath.Join(src.Root, "tools", "air", name))
				require.NoError(t, err)
				got, err := os.ReadFile(filepath.Join(root, "tools", "air", name))
				require.NoError(t, err)
				require.True(t, bytes.Equal(want, got), "Air source drift: %s", name)
			}
			require.NoDirExists(t, filepath.Join(root, ".air"))
		})
	}
}

// Safety does not depend on which template revision CI checks out.
func TestAirCacheNeverCopied(t *testing.T) {
	src := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(src, ".air"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(src, ".air", "private-cache"), []byte("synthetic"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(src, "Makefile"), []byte("air:\n"), 0o600))
	dst := filepath.Join(t.TempDir(), "output")
	require.NoError(t, copyTree(src, dst, PathSkipper(skipFromTemplate...)))
	require.NoDirExists(t, filepath.Join(dst, ".air"))
	require.FileExists(t, filepath.Join(dst, "Makefile"))
}
