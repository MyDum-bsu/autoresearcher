// Command ar-observer serves private, read-only proof telemetry and archives.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	observerui "autoresearcher/apps/observer"
	"autoresearcher/internal/observer"
)

type options struct {
	ar, papers, manifest, dbRoot, owner, token, socket, addr string
	dbs                                                      []string
	index, dev                                               bool
}

func parse(home string, args []string) (options, error) {
	return parseFrom(home, args, systemdUnit())
}

func parseFrom(home string, args []string, inUnit bool) (options, error) {
	var o options
	flags := flag.NewFlagSet("ar-observer", flag.ContinueOnError)
	state := filepath.Join(home, ".local/state/ar-observer")
	flags.StringVar(&o.ar, "ar-root", filepath.Join(home, "projects/autoresearcher"), "archive checkout (empty disables)")
	flags.StringVar(&o.papers, "papers-root", filepath.Join(home, "projects/formal-math-papers"), "formal papers checkout (empty disables)")
	flags.StringVar(&o.manifest, "manifest", filepath.Join(state, "explorers-manifest.json"), "owner-indexed Explorer manifest (0600)")
	flags.BoolVar(&o.index, "index-explorers", false, "create a new trusted manifest and exit")
	flags.StringVar(&o.dbRoot, "db-root", "", "trusted directory for the configured databases (defaults to AR state)")
	flags.Func("db", "database path under --db-root, repeatable", func(name string) error {
		o.dbs = append(o.dbs, name)
		return nil
	})
	flags.StringVar(&o.owner, "owner-login", "", "exact Tailscale Serve login, Unix socket only")
	flags.StringVar(&o.token, "token-file", filepath.Join(home, ".config/autoresearcher/observer.token"), "private 0600 bearer token")
	flags.StringVar(&o.socket, "socket", filepath.Join(state, "serve.sock"), "owner-only production Unix socket")
	flags.BoolVar(&o.dev, "dev-loopback-only", false, "serve authenticated HTTP over loopback outside systemd")
	flags.StringVar(&o.addr, "addr", "", "literal development loopback address (default 127.0.0.1:0)")
	if err := flags.Parse(args); err != nil {
		return o, err
	}
	if flags.NArg() != 0 {
		return o, errors.New("unexpected arguments")
	}
	if o.dbRoot == "" && o.ar != "" {
		o.dbRoot = filepath.Join(o.ar, "state")
	}
	if len(o.dbs) > 0 && o.dbRoot == "" {
		return o, errors.New("--db-root required")
	}
	if o.index {
		if o.manifest == "" {
			return o, errors.New("manifest path required")
		}
		o.token = ""
	} else {
		// A missing default token is allowed only for an owner-login-only UDS.
		explicit := map[string]bool{}
		flags.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
		flags.VisitAll(func(f *flag.Flag) {
			if explicit[f.Name] {
				return
			}
			if f.Name == "token-file" {
				if _, err := os.Lstat(f.DefValue); errors.Is(err, os.ErrNotExist) && o.token == f.DefValue && o.owner != "" && !o.dev {
					o.token = ""
				}
			}
			if f.Name == "manifest" {
				if _, err := os.Lstat(f.DefValue); errors.Is(err, os.ErrNotExist) && o.manifest == f.DefValue {
					o.manifest = ""
				}
			}
		})
	}
	return o, validateTransport(o, inUnit)
}

func systemdUnit() bool {
	data, err := os.ReadFile("/proc/self/cgroup")
	return err != nil || systemdUnitFrom(os.LookupEnv, string(data))
}

func systemdUnitFrom(lookupEnv func(string) (string, bool), cgroup string) bool {
	for _, key := range []string{"INVOCATION_ID", "NOTIFY_SOCKET", "JOURNAL_STREAM", "SYSTEMD_EXEC_PID", "LISTEN_PID", "LISTEN_FDS"} {
		if _, ok := lookupEnv(key); ok {
			return true
		}
	}
	return inSystemdCgroup(cgroup)
}

var userManager = regexp.MustCompile(`^user@[0-9]+\.service$`)

func inSystemdCgroup(data string) bool {
	for line := range strings.SplitSeq(data, "\n") {
		// Look through delegated subdirectories to the innermost unit.
		// Interactive scopes can be nested below the user manager.
		parts := strings.Split(line, "/")
		for i := len(parts) - 1; i > 0; i-- {
			unit := parts[i]
			if strings.HasSuffix(unit, ".scope") || userManager.MatchString(unit) {
				break
			}
			if strings.HasSuffix(unit, ".service") {
				return true
			}
		}
	}
	return false
}

func validateTransport(o options, inUnit bool) error {
	if !o.dev {
		if o.addr != "" {
			return errors.New("--addr requires --dev-loopback-only")
		}
		return nil
	}
	if inUnit {
		return errors.New("development TCP is forbidden under systemd")
	}
	if o.token == "" {
		return errors.New("development TCP requires a bearer file")
	}
	if o.addr != "" {
		a, err := netip.ParseAddrPort(o.addr)
		if err != nil || !a.Addr().IsLoopback() || a.Addr().Zone() != "" {
			return errors.New("literal loopback host and numeric port required")
		}
	}
	return nil
}

func listen(o options) (net.Listener, error) {
	if err := validateTransport(o, systemdUnit()); err != nil {
		return nil, err
	}
	if o.dev {
		if o.addr == "" {
			o.addr = "127.0.0.1:0"
		}
		return net.Listen("tcp", o.addr)
	}
	// Linux abstract sockets bypass filesystem ownership and mode bits.
	if o.socket == "" || strings.HasPrefix(o.socket, "@") || strings.ContainsRune(o.socket, 0) {
		return nil, errors.New("a filesystem Unix socket is required")
	}
	dir := filepath.Dir(o.socket)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() || st.Mode().Perm() != 0700 || int(st.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
		return nil, errors.New("Unix socket requires an owner-only 0700 directory")
	}
	// Never replace an existing listener or unlink an operator's file.
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: o.socket, Net: "unix"})
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(o.socket, 0600); err != nil {
		l.Close()
		return nil, err
	}
	return l, nil
}

func run(ctx context.Context, home string, o options) error {
	if o.index {
		catalog, err := observer.OpenCatalog(o.ar, o.papers, "")
		if err != nil {
			return err
		}
		defer catalog.Close()
		n, err := catalog.Index(o.manifest)
		if err == nil {
			fmt.Printf("Indexed %d Explorers\n", n)
		}
		return err
	}
	auth, err := observer.NewAuth(o.owner, o.token)
	if err != nil {
		return err
	}
	readers, err := observer.OpenReaders(o.dbRoot, o.dbs)
	if err != nil {
		return err
	}
	defer readers.Close()
	catalog, err := observer.OpenCatalog(o.ar, o.papers, o.manifest)
	if err != nil {
		return err
	}
	defer catalog.Close()
	l, err := listen(o)
	if err != nil {
		return err
	}
	defer l.Close()
	ctx, cancel := context.WithCancel(ctx)
	service := observer.NewServer(auth, observerui.Assets(), catalog, observer.NewHerdr(home))
	server := service.HTTP(ctx)
	done := make(chan struct{})
	go func() { defer close(done); service.Sample(ctx, readers) }()
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-ctx.Done()
		shutdown, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if server.Shutdown(shutdown) != nil {
			_ = server.Close()
		}
	}()
	fmt.Printf("Observer listening on %s\n", l.Addr())
	err = server.Serve(l)
	cancel()
	<-shutdownDone
	<-done
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func main() {
	home, err := os.UserHomeDir()
	if err == nil {
		var o options
		o, err = parse(home, os.Args[1:])
		if err == nil {
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			err = run(ctx, home, o)
			stop()
		}
	}
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "ar-observer:", err)
		os.Exit(1)
	}
}
