// Command ar-v6 is a deprecated compatibility shim delegating to internal/cli.
package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"autoresearcher/internal/cli"
)

const deprecationNotice = "warning: ar-v6 is deprecated; use autoresearcher instead"

func main() {
	cli.Main(os.Args[1:], deprecationNotice)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if stderr != nil {
		fmt.Fprintln(stderr, deprecationNotice)
	}
	return cli.Run(ctx, args, stdout, stderr)
}
