// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/sineferro/libhootl/api/ended"
	"github.com/sineferro/libhootl/api/endpoint"
	"github.com/sineferro/libhootl/testing/isolate"
)

// limit is longer than anything that a test waits for takes, on a busy machine too.
const limit = time.Minute

// The test binary is updraft, and its watcher, where it is not go test that started it.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-test.") {
		main()
	}
	os.Exit(m.Run())
}

// started is updraft serving with no plant, once it has said where.
func started(t *testing.T, env []string, args ...string) (*exec.Cmd, endpoint.Ready) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], append([]string{"serve"}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var ready endpoint.Ready
	if err := json.UnmarshalDecode(jsontext.NewDecoder(stdout), &ready); err != nil {
		t.Fatal("never ready: ", err)
	}
	return cmd, ready
}

// An updraft that crashes is told to the URL of the switch.
func TestACrashIsTold(t *testing.T) {
	got := make(chan ended.Ended, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var e ended.Ended
		if r.URL.Path == "/v0/ended" && json.UnmarshalRead(r.Body, &e) == nil {
			select {
			case got <- e:
			default:
			}
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer server.Close()
	cmd, _ := started(t, []string{"UPDRAFT_TELL=" + server.URL + "/v0/ended", "UPDRAFT_TELL_TOKEN=a-token-of-a-test"})
	if err := cmd.Process.Signal(syscall.SIGQUIT); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); cmd.ProcessState.ExitCode() != 2 {
		t.Fatal("updraft did not crash: ", err)
	}
	deadline, cancel := context.WithTimeout(t.Context(), limit)
	defer cancel()
	select {
	case e := <-got:
		if e.Program != "updraft" || e.Reason != "crashed" || !strings.HasPrefix(e.Stack, "SIGQUIT") {
			t.Errorf("told %s %s: %s", e.Program, e.Reason, e.Error)
		}
	case <-deadline.Done():
		t.Fatal("nothing was told")
	}
}

// UPDRAFT_PROFILES=yes serves Go's profiles to the operator, and without it there is no such page.
func TestProfilesAreServedOnlyWithTheSwitch(t *testing.T) {
	dir := isolate.SocketDir(t)
	for value, want := range map[string]int{"": http.StatusNotFound, "yes": http.StatusOK} {
		token := filepath.Join(dir, "token"+value)
		cmd, ready := started(t, []string{"UPDRAFT_PROFILES=" + value}, "--token-file", token)
		text, err := os.ReadFile(token)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ready.API+"/debug/pprof/", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(text)))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("UPDRAFT_PROFILES=%q: %d", value, resp.StatusCode)
		}
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
	}
}
