package cli

import (
	"context"
	"io"
	"os"
	"strings"

	"charm.land/fang/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/term"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/spf13/cobra"
)

func renderHelp(cmd *cobra.Command, locale i18n.Localizer) error {
	localizeCommandTree(cmd.Root(), locale)
	for _, group := range cmd.Root().Groups() {
		key := "cli.help.group." + group.ID
		if title := locale.T(key); title != key {
			group.Title = title
		}
	}

	// Give Fang the selected command's real tree, flags, context and writer.
	// Customize only this display copy, not the command that Cobra executes.
	view := *cmd
	if cmd == cmd.Root() {
		view.Long = strings.TrimSpace(view.Long)
		if view.Long == "" {
			view.Long = view.Short
		}
		view.Long += "\n\n" + locale.T("cli.help.tui")
	}
	out := cmd.OutOrStdout()
	if tty, ok := out.(term.File); !ok || !term.IsTerminal(tty.Fd()) || os.Getenv("NO_COLOR") != "" {
		// Fang's profile may retain bold with NO_COLOR or honor CLICOLOR_FORCE
		// on a pipe. Strip help styling for either of our plain-output paths.
		view.SetOut(&colorprofile.Writer{Forward: out, Profile: colorprofile.NoTTY})
	}

	// Fang exposes its renderer through Execute, which would replace our
	// root's help/error policies. Execute an argument-free display command
	// with no app hooks and call the installed renderer on the display copy.
	presentation := &cobra.Command{
		Use: "help",
		Run: func(shim *cobra.Command, _ []string) {
			shim.HelpFunc()(&view, nil)
		},
	}
	presentation.SetArgs([]string{})
	presentation.SetOut(view.OutOrStdout())
	presentation.SetErr(cmd.ErrOrStderr())
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	return fang.Execute(ctx, presentation, fang.WithoutVersion(), fang.WithoutCompletions(), fang.WithoutManpage(),
		fang.WithErrorHandler(func(_ io.Writer, _ fang.Styles, _ error) {}))
}
