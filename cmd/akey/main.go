package main

import (
	"os"
	"regexp"
	"runtime/debug"
	"strings"
)

const fallbackVersion = "1.3.0"

var pseudoVersionPattern = regexp.MustCompile(`\.\d{14}-[0-9a-f]+`)

var (
	version   = ""
	commit    = "unknown"
	buildDate = "unknown"
)

func init() {
	if version != "" {
		return
	}
	info, ok := debug.ReadBuildInfo()
	if ok && info.Main.Version != "" && info.Main.Version != "(devel)" &&
		!pseudoVersionPattern.MatchString(info.Main.Version) {
		version = strings.TrimPrefix(info.Main.Version, "v")
		return
	}
	version = fallbackVersion
}

func main() {
	os.Exit(execute(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
