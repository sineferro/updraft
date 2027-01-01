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
	"testing"
	"time"

	"github.com/sineferro/libhootl/cli/exitcode"
	"github.com/sineferro/libhootl/cli/program"
	"github.com/sineferro/libhootl/net/tlscert"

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

func readToken(t *testing.T, path string) string {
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
func running(t *testing.T, args []string) string {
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
