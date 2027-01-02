// SPDX-License-Identifier: Apache-2.0

package command

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sineferro/libhootl/cli/exitcode"
	"github.com/sineferro/libhootl/cli/program"
	"github.com/sineferro/libhootl/net/tlscert"

	"github.com/sineferro/updraft/internal/podapi"
	"github.com/sineferro/updraft/plantapi"
	"github.com/sineferro/updraft/plantapi/planttest"
)

func TestServe(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "api")
	token := filepath.Join(t.TempDir(), "token")
	out, in := io.Pipe()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ended := make(chan exitcode.Code, 1)
	go func() {
		ended <- program.Run(ctx, commands(), on("serve", hall, "--listen", "unix:"+socket, "--token-file", token,
			"--driven"), in, io.Discard)
		in.Close()
	}()
	var ready struct{ API, TokenFile string }
	line, err := bufio.NewReader(out).ReadBytes('\n')
	if err != nil || json.Unmarshal(line, &ready) != nil || ready.API != "unix:"+socket || ready.TokenFile != token {
		t.Fatalf("ready line %q: %v", line, err)
	}
	c, err := plantapi.Dial(ready.API, func() string { return readToken(t, token) }, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if st, err := c.Status(t.Context()); err != nil || st.Mode != plantapi.Driven {
		t.Errorf("status %+v: %v", st, err)
	}
	cancel()
	if code := <-ended; code != exitcode.Done {
		t.Errorf("ended with %d", code)
	}
}

func readToken(t testing.TB, path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		t.Error(err)
	}
	return strings.TrimSpace(string(b))
}

func TestServeRefuses(t *testing.T) {
	run(t, exitcode.Usage, on("serve", "no-such-plant")...)
	run(t, exitcode.Usage, "serve", "--roost", "nowhere", hall)
	run(t, exitcode.Usage, "serve", hall)
	run(t, exitcode.Usage, "serve", "--roost", "examples/roost")
	run(t, exitcode.Usage, on("serve", hall, "--parent-timeout", "0s")...)
}

// Without a roost and a plant it serves, says that it has none, and takes one.
func TestServeWaitsForAPlant(t *testing.T) {
	token := filepath.Join(t.TempDir(), "token")
	at := running(t, []string{"serve", "--token-file", token})
	c := dial(t, at, readToken(t, token), nil)
	st, err := c.Status(t.Context())
	if err != nil || st.Valid || !slices.Equal(st.Why, []string{"no-plant"}) {
		t.Fatalf("status %+v: %v", st, err)
	}
	if _, err := c.Load(t.Context(), plantapi.Load{Plant: planttest.Plant(t, "suite")}); err != nil {
		t.Fatal(err)
	}
	if st, err = c.Status(t.Context()); err != nil || !st.Valid {
		t.Errorf("loaded: %+v: %v", st, err)
	}
}

// serving runs `updraft serve` of the example hall until the test ends, and gives the address that it says it serves at.
func serving(t *testing.T, args ...string) string {
	t.Helper()
	return running(t, append(on("serve", hall), args...))
}

// running is serving with all arguments given.
func running(t testing.TB, args []string) string {
	t.Helper()
	out, in := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan exitcode.Code, 1)
	go func() {
		ended <- program.Run(ctx, commands(), args, in, io.Discard)
		in.Close()
	}()
	t.Cleanup(func() {
		cancel()
		if code := <-ended; code != exitcode.Done {
			t.Errorf("ended with %d", code)
		}
	})
	var ready struct{ API string }
	line, err := bufio.NewReader(out).ReadBytes('\n')
	if err != nil || json.Unmarshal(line, &ready) != nil {
		t.Fatalf("ready line %q: %v", line, err)
	}
	return ready.API
}

func dial(t *testing.T, address, token string, config *tls.Config) *plantapi.Client {
	t.Helper()
	c, err := plantapi.Dial(address, func() string { return token }, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func TestServeReadToken(t *testing.T) {
	dir := t.TempDir()
	admin, reader := filepath.Join(dir, "token"), filepath.Join(dir, "readers")
	if err := os.WriteFile(reader, []byte("only-reads-0123456789abcdef\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	at := serving(t, "--token-file", admin, "--read-token-file", reader)
	c := dial(t, at, "only-reads-0123456789abcdef", nil)
	if _, err := c.Status(t.Context()); err != nil {
		t.Errorf("a reader reads: %v", err)
	}
	_, err := c.Do(t.Context(), plantapi.Act{Do: "feed/off", Of: "a"})
	if no, is := errors.AsType[*plantapi.Refusal](err); !is || no.Status != http.StatusForbidden {
		t.Errorf("a reader acts: %v", err)
	}
	if p, err := c.Plant(t.Context()); err != nil || p.Plant.Feeds["a"].Off {
		t.Errorf("the feed is off: %v", err)
	}
}

// certificate writes one for 127.0.0.1 and its key.
func certificate(t *testing.T) (cert *x509.Certificate, certFile, keyFile string) {
	t.Helper()
	made, err := tlscert.SelfSigned(x509.Certificate{IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}})
	if err != nil {
		t.Fatal(err)
	}
	key, err := x509.MarshalPKCS8PrivateKey(made.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	certFile, keyFile = filepath.Join(dir, "cert"), filepath.Join(dir, "key")
	for path, block := range map[string]*pem.Block{certFile: {Type: "CERTIFICATE", Bytes: made.Certificate[0]},
		keyFile: {Type: "PRIVATE KEY", Bytes: key}} {
		if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if cert, err = x509.ParseCertificate(made.Certificate[0]); err != nil {
		t.Fatal(err)
	}
	return cert, certFile, keyFile
}

func TestServeTLS(t *testing.T) {
	leaf, certFile, keyFile := certificate(t)
	token := filepath.Join(t.TempDir(), "token")
	at := serving(t, "--cert", certFile, "--key", keyFile, "--token-file", token)
	if !strings.HasPrefix(at, "https://127.0.0.1:") {
		t.Fatalf("serves at %s", at)
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	trusting := &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	if _, err := dial(t, at, readToken(t, token), trusting).Status(t.Context()); err != nil {
		t.Errorf("over TLS: %v", err)
	}
	if _, err := dial(t, at, readToken(t, token), nil).Status(t.Context()); err == nil {
		t.Error("a client that does not know the certificate got an answer")
	}
}

// A hall that finds its pod taken waits until the other lets go, or is missed.
func TestServeWaitsForAPodThatIsTaken(t *testing.T) {
	token := filepath.Join(t.TempDir(), "token")
	pod := running(t, []string{"serve", "--as-pod", "--token-file", token})
	args := on("serve", "chain", "--pod", "p1="+pod, "--pod-token-file", token, "--token-file", token)
	type serve struct {
		out, log io.Reader
		end      func()
	}
	serves := func() serve {
		out, in := io.Pipe()
		said, log := io.Pipe()
		ctx, cancel := context.WithCancel(context.Background())
		ended := make(chan exitcode.Code, 1)
		go func() {
			ended <- program.Run(ctx, commands(), args, in, log)
			in.Close()
			log.Close()
		}()
		end := sync.OnceFunc(func() {
			go io.Copy(io.Discard, said) //nolint:errcheck // so that it is not held up
			cancel()
			if code := <-ended; code != exitcode.Done {
				t.Errorf("ended with %d", code)
			}
		})
		t.Cleanup(end)
		return serve{out, said, end}
	}
	ready := func(s serve) {
		t.Helper()
		go io.Copy(io.Discard, s.log) //nolint:errcheck // the same
		if line, err := bufio.NewReader(s.out).ReadString('\n'); err != nil || !strings.Contains(line, "{") {
			t.Fatalf("ready line %q: %v", line, err)
		}
	}
	first := serves()
	ready(first)
	second := serves()
	if line, err := bufio.NewReader(second.log).ReadString('\n'); err != nil || !strings.Contains(line, "another hall") {
		t.Fatalf("it says %q: %v", line, err)
	}
	first.end()
	ready(second)
}

// Each is a process of its own in earnest. Here they are the same program side by side, that speak by their sockets: one pod over
// TCP with TLS, one over TCP in plain text, and one over a unix socket.
func TestServeAHallWithAPod(t *testing.T) {
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("a-token-for-all-of-them\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	serves := func(args ...string) (address string) {
		out, in := io.Pipe()
		ctx, cancel := context.WithCancel(context.Background())
		ended := make(chan exitcode.Code, 1)
		go func() {
			ended <- program.Run(ctx, commands(), append([]string{"serve", "--token-file", token}, args...), in, io.Discard)
			in.Close()
		}()
		t.Cleanup(func() {
			cancel()
			if code := <-ended; code != exitcode.Done {
				t.Errorf("%v ended with %d", args, code)
			}
		})
		var ready struct{ API string }
		if err := json.NewDecoder(out).Decode(&ready); err != nil {
			t.Fatal(err)
		}
		return ready.API
	}
	_, certFile, keyFile := certificate(t)
	const p1 = "small/p1" // rows a and b of the small hall, at their cold aisle
	pod := serves("--as-pod", "--cert", certFile, "--key", keyFile)
	all := []string{"--roost", roost, "chain", "--pod", "p1=" + pod, "--pod-token-file", token}
	top := serves(append(all, "--driven", "--pod-ca", certFile)...)
	c, err := plantapi.Dial(top, func() string { return "a-token-for-all-of-them" }, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Step(t.Context(), plantapi.Step{Number: 1, Seconds: 1}); err != nil {
		t.Fatal(err)
	}
	if p, err := c.Plant(t.Context()); err != nil || !(p.Plant.Devices["r1/n1"].Watts > 100) {
		t.Errorf("%+v: %v", p.Plant.Devices["r1/n1"], err)
	}
	if !strings.HasPrefix(pod, "https://") {
		t.Errorf("the pod is at %s", pod)
	}
	trusted, err := podCA(serveConfig{podCA: certFile, pods: map[string]string{p1: pod}})
	if err != nil {
		t.Fatal(err)
	}
	of, err := podapi.Dial(pod, func() string { return "a-token-for-all-of-them" }, trusted)
	if err != nil {
		t.Fatal(err)
	}
	defer of.Close()
	if p, err := of.Pod(t.Context()); err != nil || p.Pod != p1 || p.Seconds != 1 {
		t.Errorf("the pod is %q at %v s: %v", p.Pod, p.Seconds, err)
	}
	run(t, exitcode.Usage, on("serve", "chain", "--pod", "hall/p2="+pod, "--pod-token-file", token)...)
	run(t, exitcode.Usage, on("serve", "chain", "--pod", p1+"="+pod)...)
	run(t, exitcode.Usage, append([]string{"serve"}, all...)...) // nobody has signed the certificate of the pod
	run(t, exitcode.Usage, append([]string{"serve", "--pod-ca", token}, all...)...)
	run(t, exitcode.Usage, on("serve", "chain", "--pod", p1+"=http://127.0.0.1:1", "--pod-token-file", token,
		"--pod-ca", certFile)...)
	run(t, exitcode.Usage, on("serve", "chain", "--as-pod")...)
	run(t, exitcode.Usage, on("serve", "levels", "--pod", "p1="+pod, "--pod", "wet="+pod, "--pod-token-file", token,
		"--pod-ca", certFile)...)
	run(t, exitcode.Usage, "serve", "--as-pod", "--roost", roost)
}
