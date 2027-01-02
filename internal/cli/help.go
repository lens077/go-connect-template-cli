package cli

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

// Keep Cobra's usage, flag defaults, aliases and command list as the runtime
// source of truth; only the surrounding document structure is customized.
const commandHelpTemplate = `{{.CommandPath}}: {{.Short}}

{{.UsageString}}{{if .Long}}
Notes:
{{.Long | trimTrailingWhitespaces}}
{{end}}
Documentation:
  https://pkg.go.dev/github.com/lens077/go-connect-template-cli
  go doc github.com/lens077/go-connect-template-cli   (从已检出的 CLI 模块根目录运行)
  帮助别名：co <command> -h / -help / --help；co help <command>
`

// normalizeHelpArgs adds the Go-style exact -help spelling without changing
// Cobra/pflag execution semantics, quoted flag values or arguments after --.
// Flags with a separate value (including short-flag groups) consume that value
// even if it happens to be the literal string "-help".
func normalizeHelpArgs(root *cobra.Command, args []string) []string {
	if !slices.Contains(args, "-help") {
		return args
	}
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	cmd, _, _ := root.Find(args)
	cmd.InitDefaultHelpFlag()
	flags := cmd.Flags()
	out := slices.Clone(args)
	for i := 0; i < len(out); i++ {
		arg := out[i]
		switch {
		case arg == "--":
			return out
		case arg == "-help":
			out[i] = "--help"
		case strings.HasPrefix(arg, "--"):
			if !strings.Contains(arg, "=") {
				if f := flags.Lookup(arg[2:]); f != nil && f.NoOptDefVal == "" {
					i++
				}
			}
		case strings.HasPrefix(arg, "-") && len(arg) > 1:
			for j := 1; j < len(arg) && arg[j] != '='; j++ {
				f := flags.ShorthandLookup(arg[j : j+1])
				if f == nil {
					break
				}
				if f.NoOptDefVal == "" {
					if j == len(arg)-1 {
						i++
					}
					break
				}
			}
		}
	}
	return out
}
