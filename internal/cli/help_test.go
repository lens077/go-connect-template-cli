package cli

import (
	"bytes"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestHelpAliasesEveryCommand(t *testing.T) {
	root := newRootCmd()
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	var paths [][]string
	var visit func(*cobra.Command, []string)
	visit = func(c *cobra.Command, path []string) {
		paths = append(paths, path)
		for _, child := range c.Commands() {
			if !child.Hidden {
				visit(child, append(slices.Clone(path), child.Name()))
			}
		}
	}
	visit(root, nil)
	require.GreaterOrEqual(t, len(paths), 16) // Includes Cobra's public completion shells and help.
	for _, path := range paths {
		t.Run(strings.Join(append([]string{"co"}, path...), " "), func(t *testing.T) {
			var original string
			variants := [][]string{
				append(slices.Clone(path), "-h"), append(slices.Clone(path), "-help"),
				append(slices.Clone(path), "--help"), append([]string{"help"}, path...),
			}
			for i, args := range variants {
				cmd := newRootCmd()
				var out, stderr bytes.Buffer
				cmd.SetOut(&out)
				cmd.SetErr(&stderr)
				cmd.SetArgs(normalizeHelpArgs(cmd, args))
				require.NoError(t, cmd.Execute(), "%v", args)
				require.Empty(t, stderr.String(), "%v", args)
				if i == 0 {
					original = out.String()
					require.Contains(t, original, "Usage:")
					require.Contains(t, original, "https://pkg.go.dev/github.com/lens077/go-connect-template-cli")
					require.Contains(t, original, "go doc github.com/lens077/go-connect-template-cli")
					require.True(t, strings.HasPrefix(original, strings.Join(append([]string{"co"}, path...), " ")+": "))
				} else {
					require.Equal(t, original, out.String(), "%v", args)
				}
			}
		})
	}
}

func TestNormalizeHelpDoesNotRewriteFlagValuesOrPositionals(t *testing.T) {
	for _, tc := range []struct{ args, want []string }{
		{[]string{"new", "cart", "--service-name", "-help"}, []string{"new", "cart", "--service-name", "-help"}},
		{[]string{"new", "cart", "-m", "-help"}, []string{"new", "cart", "-m", "-help"}},
		{[]string{"new", "cart", "-ym", "-help"}, []string{"new", "cart", "-ym", "-help"}},
		{[]string{"new", "cart", "--module=x", "-help"}, []string{"new", "cart", "--module=x", "--help"}},
		{[]string{"new", "cart", "-mvalue", "-help"}, []string{"new", "cart", "-mvalue", "--help"}},
		{[]string{"new", "cart", "-y", "-help"}, []string{"new", "cart", "-y", "--help"}},
		{[]string{"proto", "add", "--", "-help"}, []string{"proto", "add", "--", "-help"}},
		{[]string{"res", "add", "-help"}, []string{"res", "add", "--help"}},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			before := slices.Clone(tc.args)
			require.Equal(t, tc.want, normalizeHelpArgs(newRootCmd(), tc.args))
			require.Equal(t, before, tc.args, "must not mutate original argv")
		})
	}
}

func TestHelpDoesNotReadTemplatesOrCreateOutput(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "never-created")
	for _, args := range [][]string{
		{"new", "cart", "--template-dir", dir, "--dir", dir, "-help"},
		{"resource", "add", "cart", "--template-dir", dir, "--dir", dir, "-help"},
		{"upgrade", dir, "--template-dir", dir, "--write", "-help"},
		{"doctor", "--template-dir", dir, "-help"},
		{"proto", "add", filepath.Join(dir, "order.proto"), "-help"},
	} {
		cmd := newRootCmd()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(normalizeHelpArgs(cmd, args))
		require.NoError(t, cmd.Execute(), "%v", args)
		require.Contains(t, out.String(), "Usage:")
		require.NoDirExists(t, dir)
	}
}
