package cli

import (
	"flag"

	"example.com/krew/core/commands"
	tui "example.com/tui"
)

func registerChat(fs *flag.FlagSet) {
	fs.String("model", "", "model")
	commands.RegisterCommon(fs)
}

func BuildApp() *tui.App {
	return tui.NewApp("krew", "v").
		Command(tui.NewCommand("chat", "chat", registerChat, nil).WithGroup("agent").WithCore()).
		Command(tui.NewCommand(commands.NameBuild, "build", commands.RegisterBuild, nil).WithGroup("build")).
		Command(tui.NewCommand("info", "info", nil, nil).WithGroup("inspect")).
		Command(tui.NewCommand("dashboard", "alias", commands.RegisterBuild, nil).WithGroup("develop").WithHidden(true))
}
