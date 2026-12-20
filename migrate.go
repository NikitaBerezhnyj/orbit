package orbit

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

func (a *App) openStore() error {
	s, err := store.Open(a.cfg.DBURL)
	if err != nil {
		return err
	}
	a.store = s
	return nil
}

func (a *App) migrate(args []string, in *os.File, out io.Writer) error {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	allow := fs.Bool("allow-destructive", false, "apply destructive changes without asking")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := a.installPlugins(); err != nil {
		return err
	}
	if err := a.openStore(); err != nil {
		return err
	}
	defer a.store.Close()

	opts := schema.Options{AllowDestructive: *allow}
	if isTerminal(in) {
		reader := bufio.NewReader(in)
		opts.Confirm = func(steps []schema.Step) (bool, error) {
			fmt.Fprintf(out, "These changes are destructive:\n%s\nApply them? [y/N] ", schema.FormatSteps(steps))
			answer, err := reader.ReadString('\n')
			if err != nil && answer == "" {
				return false, err
			}
			answer = strings.ToLower(strings.TrimSpace(answer))
			return answer == "y" || answer == "yes", nil
		}
	}
	held, err := a.sync(context.Background())
	if err != nil {
		return err
	}
	if err := schema.Resolve(context.Background(), a.store, held, opts); err != nil {
		return err
	}
	fmt.Fprintln(out, "orbit: database is up to date")
	return nil
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
