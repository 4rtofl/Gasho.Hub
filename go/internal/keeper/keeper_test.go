// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package keeper_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/keeper"
	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

// What keeps gasho-hub running on Windows (cmd/gasho-hub-service). The gasho-hub of these tests is this test binary: it
// writes how it was started in the file ranEnv, and ends with the codes of endEnv in turn, or once told ("told").
const (
	ranEnv = "GASHO_TEST_RAN"
	endEnv = "GASHO_TEST_END"
)

func TestMain(m *testing.M) {
	if file := os.Getenv(ranEnv); file != "" {
		os.Exit(gashoHub(file))
	}
	os.Exit(m.Run())
}

func gashoHub(file string) int {
	said, _ := os.ReadFile(file)
	n := strings.Count(string(said), "\n")
	cwd, _ := os.Getwd()
	line, _ := json.Marshal(map[string]any{
		"args": os.Args[1:], "cwd": cwd, "launcher": os.Getenv("GASHO_HUB_LAUNCHER"), "home": os.Getenv("GASHO_HUB_HOME"), "service": os.Getenv("GASHO_HUB_SERVICE"),
	})
	told := make(chan struct{})
	if err := sys.OnTold(func() { close(told) }); err != nil {
		return 99
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return 98
	}
	_, _ = f.Write(append(line, '\n'))
	f.Close()
	fmt.Println("gasho-hub says", n)
	ends := strings.Split(os.Getenv(endEnv), ",")
	end := ends[min(n, len(ends)-1)]
	if end == "told" {
		select {
		case <-told:
			return 0
		case <-time.After(30 * time.Second):
			return 97
		}
	}
	code, _ := strconv.Atoi(end)
	return code
}

func setup(t *testing.T, ends string) (o keeper.Options, ran func() []map[string]any) {
	t.Helper()
	root := t.TempDir()
	file := filepath.Join(root, "ran")
	t.Setenv(ranEnv, file)
	t.Setenv(endEnv, ends)
	text, err := json.Marshal(keeper.Service{Argv: []string{os.Args[0], "start"}, Cwd: root})
	if err != nil {
		t.Fatal(err)
	}
	service := filepath.Join(root, keeper.ServiceFile)
	if err := os.WriteFile(service, text, 0o644); err != nil {
		t.Fatal(err)
	}
	return keeper.Options{File: service, Again: 10 * time.Millisecond, Stopping: 10 * time.Second}, func() []map[string]any {
		data, _ := os.ReadFile(file)
		var out []map[string]any
		for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			var m map[string]any
			if json.Unmarshal([]byte(l), &m) == nil {
				out = append(out, m)
			}
		}
		return out
	}
}

// Gasho.Hub#469 1, 2, 3: it starts gasho-hub as the service, again when it ends with a failure or to be updated (75),
// and ends when gasho-hub ends by itself (0).
func TestItStartsGashoHubAgainUntilItEndsWell(t *testing.T) {
	o, ran := setup(t, "75,1,0")
	if err := keeper.Run(o, nil); err != nil {
		t.Fatal(err)
	}
	got := ran()
	if len(got) != 3 {
		t.Fatalf("gasho-hub was started %d times, not 3", len(got))
	}
	root := filepath.Dir(o.File)
	for _, r := range got {
		args := []string{}
		for _, a := range r["args"].([]any) {
			args = append(args, a.(string))
		}
		if !slices.Equal(args, []string{"start"}) || r["launcher"] != "1" || r["home"] != root || r["service"] != strconv.Itoa(os.Getpid()) {
			t.Errorf("started as %v", r)
		}
	}
	log, err := os.ReadFile(filepath.Join(root, keeper.LogFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"gasho-hub says 0\n", "gasho-hub says 1\n", "gasho-hub says 2\n"} {
		if !strings.Contains(string(log), want) {
			t.Errorf("the log has no %q: %s", want, log)
		}
	}
	if keeper.Running(root) {
		t.Error("it says it runs, once ended")
	}
}

// One at a time; told to end, it has gasho-hub end and ends.
func TestItIsOneAndEndsWithGashoHubWhenTold(t *testing.T) {
	o, ran := setup(t, "told")
	root := filepath.Dir(o.File)
	stop, ended := make(chan struct{}), make(chan error, 1)
	go func() { ended <- keeper.Run(o, stop) }()
	until := time.Now().Add(20 * time.Second)
	for len(ran()) == 0 && time.Now().Before(until) {
		time.Sleep(20 * time.Millisecond)
	}
	if !keeper.Running(root) {
		t.Error("it does not say it runs")
	}
	if pid, ok := keeper.Pid(root); !ok || pid != os.Getpid() {
		t.Errorf("its process is %d, %v", pid, ok)
	}
	if err := keeper.Run(o, nil); err != keeper.ErrRunning {
		t.Errorf("a second one: %v", err)
	}
	close(stop)
	select {
	case err := <-ended:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("it did not end")
	}
	if n := len(ran()); n != 1 {
		t.Errorf("gasho-hub was started %d times, not once", n)
	}
	if keeper.Running(root) {
		t.Error("it says it runs, once ended")
	}
}

// The log does not grow without end.
func TestTheLogIsPutAsideWhenItIsLong(t *testing.T) {
	file := filepath.Join(t.TempDir(), keeper.LogFile)
	l := keeper.NewLog(file, 10)
	defer l.Close()
	for _, s := range []string{"12345678", "abcdefgh", "ABCDEFGH"} {
		if _, err := l.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	now, _ := os.ReadFile(file)
	before, _ := os.ReadFile(file + ".1")
	if string(now) != "ABCDEFGH" || string(before) != "abcdefgh" {
		t.Errorf("the log is %q, the one before %q", now, before)
	}
}
