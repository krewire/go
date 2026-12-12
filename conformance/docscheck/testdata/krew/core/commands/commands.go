package commands

import "flag"

const NameBuild = "build"

const flagOut = "output"

func RegisterCommon(fs *flag.FlagSet) { fs.Bool("debug", false, "") }

func RegisterBuild(fs *flag.FlagSet) {
	var v string
	fs.StringVar(&v, flagOut, "", "")
	fs.Bool("minify", false, "")
	RegisterCommon(fs)
}
