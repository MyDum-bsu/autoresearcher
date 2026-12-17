// Command autoresearcher is the unified formal verification, novelty screening,
// evolutionary discovery, telemetry, and publication CLI.
package main

import (
	"context"
	"io"
	"net/http"
	"os"

	"autoresearcher/internal/cli"
)

var sweepTransport http.RoundTripper

func main() {
	cli.Main(os.Args[1:], "")
}

func run(ctx context.Context, args []string, out io.Writer) (int, error) {
	return cli.RunResult(ctx, args, out, io.Discard, sweepTransport)
}
