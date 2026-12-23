// Command sonica sets up and controls an OPPO Sonica speaker without the original app.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
)

// version is set by packaging/build.sh.
var version = "dev"

// errUsage means the problem has already been explained to the user.
var errUsage = errors.New("usage")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	stop()
	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
	case errors.Is(err, errUsage):
		os.Exit(2)
	case errors.Is(err, context.Canceled):
		fmt.Fprintln(os.Stderr, "Interrupted.")
		os.Exit(130)
	default:
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		printUsage(os.Stderr)
		return errUsage
	}
	switch args[0] {
	case "setup":
		return runSetup(ctx, args[1:])
	case "finish-setup":
		return runFinish(ctx, args[1:])
	case "discover":
		return runDiscover(ctx, args[1:])
	case "scan":
		return runScan(ctx, args[1:])
	case "-version", "--version":
		fmt.Println("sonica", version)
		return nil
	case "help", "-h", "--help":
		printUsage(os.Stdout)
		return nil
	}
	for _, c := range commands {
		if c.name == args[0] {
			return c.execute(ctx, args[1:])
		}
	}
	return usageError("unknown command %q, run \"sonica help\"", args[0])
}

func usageError(format string, a ...any) error {
	fmt.Fprintf(os.Stderr, format+"\n", a...)
	return errUsage
}

// parseArgs allows options before and after positional arguments, which the
// flag package does not.
func parseArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	fs.SetOutput(io.Discard)
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				fs.SetOutput(os.Stdout)
				fmt.Printf("Options of %s:\n", fs.Name())
				fs.PrintDefaults()
				return nil, err
			}
			return nil, usageError("%v", err)
		}
		if fs.NArg() == 0 {
			return positional, nil
		}
		positional = append(positional, fs.Arg(0))
		args = fs.Args()[1:]
	}
}
