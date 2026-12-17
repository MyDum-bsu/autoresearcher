package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRejectUnsafeDevelopment(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:8123", "[::]:8123", "192.168.1.1:80", "localhost:3000", "proxy:9000", ":1337", "127.0.0.1:http"} {
		if validateTransport(options{addr: addr, dev: true, token: "private"}, false) == nil {
			t.Error("accepted", addr)
		}
	}
	for _, addr := range []string{"127.0.0.1:0", "[::1]:8465"} {
		o := options{addr: addr, dev: true, token: "private"}
		if validateTransport(o, false) != nil || validateTransport(o, true) == nil {
			t.Error("systemd boundary", addr)
		}
	}
	if _, err := parseFrom(t.TempDir(), []string{"--dev-loopback-only", "--token-file", ""}, false); err == nil || err.Error() != "development TCP requires a bearer file" {
		t.Fatalf("missing development credential: %v", err)
	}
	if _, err := parse(t.TempDir(), []string{"--addr", "127.0.0.1:0"}); err == nil {
		t.Fatal("production TCP enabled")
	}
}

func TestUnixSocketPermissionsAndNoClobber(t *testing.T) {
	home := t.TempDir()
	o, err := parse(home, []string{"--owner-login", "test-owner", "--db", "first.db", "--db", "second.db"})
	if err != nil || len(o.dbs) != 2 || o.socket != filepath.Join(home, ".local/state/ar-observer/serve.sock") {
		t.Fatal(err, o)
	}
	dir := filepath.Dir(o.socket)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if unsafe, err := listen(o); err == nil {
		unsafe.Close()
		t.Fatal("accepted non-private socket directory")
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	l, err := listen(o)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	st, err := os.Lstat(o.socket)
	if err != nil || st.Mode()&os.ModeSocket == 0 || st.Mode().Perm() != 0600 {
		t.Fatal("unsafe socket")
	}
	if second, err := listen(o); err == nil {
		second.Close()
		t.Fatal("stole active socket")
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(o.socket, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if another, err := listen(o); err == nil {
		another.Close()
		t.Fatal("replaced existing file")
	}
	if b, err := os.ReadFile(o.socket); err != nil || string(b) != "existing" {
		t.Fatal("file lost")
	}
}

func TestSystemdUnitFrom(t *testing.T) {
	noEnv := func(string) (string, bool) { return "", false }
	userUnit := func(instance string) string { return "user@" + instance + ".service" }
	manager := "0::/user.slice/" + userUnit("1000")
	for _, group := range []string{
		"0::/", "0::/user.slice/session-7.scope", manager,
		manager + "/app.slice/terminal.scope/nested",
	} {
		if systemdUnitFrom(noEnv, group) {
			t.Errorf("interactive cgroup rejected: %q", group)
		}
	}
	for _, group := range []string{
		"0::/system.slice/api.service", "0::/user.slice/observer.service/tasks",
		manager + "/app.slice/observer.service",
		"0::/session-1.scope\n1:name=systemd:/" + userUnit("not-a-uid"),
	} {
		if !systemdUnitFrom(noEnv, group) {
			t.Errorf("missed managed cgroup %q", group)
		}
	}
	for _, key := range []string{"INVOCATION_ID", "NOTIFY_SOCKET", "JOURNAL_STREAM", "SYSTEMD_EXEC_PID", "LISTEN_PID", "LISTEN_FDS"} {
		lookup := func(name string) (string, bool) { return "present", name == key }
		inUnit := systemdUnitFrom(lookup, "0::/")
		if _, err := parseFrom(t.TempDir(), []string{"--dev-loopback-only", "--token-file", "private"}, inUnit); err == nil || err.Error() != "development TCP is forbidden under systemd" {
			t.Errorf("%s: %v", key, err)
		}
	}
}

func TestAbstractSocketsAndExplicitPaths(t *testing.T) {
	for _, name := range []string{"", "@abstract", "\x00abstract"} {
		if l, err := listen(options{socket: name}); err == nil {
			l.Close()
			t.Fatal("accepted non-filesystem socket")
		}
	}
	home := t.TempDir()
	token := filepath.Join(home, ".config/autoresearcher/observer.token")
	manifest := filepath.Join(home, ".local/state/ar-observer/explorers-manifest.json")
	o, err := parse(home, []string{"--owner-login", "owner", "--token-file", token, "--manifest", manifest})
	if err != nil || o.token != token || o.manifest != manifest {
		t.Fatal("silently ignored an explicitly requested private file")
	}
}
