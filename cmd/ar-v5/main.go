// Command ar-v5 is the offline entry point for a single research card.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"autoresearcher/internal/v5"
)

func main() {
	if len(os.Args) == 2 && (os.Args[1] == "--help" || os.Args[1] == "help") {
		fmt.Println(v5.Usage)
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	result, err := v5.Execute(ctx, os.Args[1:])
	stop()
	if writeErr := json.NewEncoder(os.Stdout).Encode(result); writeErr != nil || err != nil {
		os.Exit(1)
	}
	if strings.HasPrefix(result.Status, "HOLD") || result.Status == "SCOOPED" || (os.Args[1] == "gate" && !result.PublicationEligible) {
		os.Exit(2)
	}
}
