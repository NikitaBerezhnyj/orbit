package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
)

var version = "dev"

func resolveVersion(v string, info *debug.BuildInfo) string {
	if v == "dev" && info != nil && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return v
}

const usage = `usage: orbit <command>

  init <module> [dir]  scaffold a new project
  dev                  rebuild and restart the project on change
  start                build and run the project
  migrate [flags]      build the project and run its migrations
  transfer --to <DB_URL>  copy the data to another, empty database
  version              print the orbit version`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		var exit *exitError
		if errors.As(err, &exit) {
			os.Exit(exit.code)
		}
		fmt.Fprintln(os.Stderr, "orbit:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "init":
		if len(args) < 2 || len(args) > 3 {
			return errors.New("usage: orbit init <module> [dir]")
		}
		dir := "."
		if len(args) == 3 {
			dir = args[2]
		}
		if err := scaffold(dir, args[1], true); err != nil {
			return err
		}
		fmt.Println("orbit: project created, run `orbit start`")
		return nil
	case "start":
		return runProject(ctx, ".", []string{"serve"})
	case "dev":
		return devProject(ctx, ".")
	case "migrate":
		return runProject(ctx, ".", append([]string{"migrate"}, args[1:]...))
	case "transfer":
		return runProject(ctx, ".", append([]string{"transfer"}, args[1:]...))
	case "version":
		info, _ := debug.ReadBuildInfo()
		fmt.Println(resolveVersion(version, info))
		return nil
	default:
		return fmt.Errorf("unknown command %q\n%s", args[0], usage)
	}
}
