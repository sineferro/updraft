// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// certificate makes a certificate for loopback and its key, in PEM.
func certificate(t *testing.T) (cert, key []byte) {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "updraft"},
		NotBefore: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), NotAfter: time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &private.PublicKey, private)
	if err != nil {
		t.Fatal(err)
	}
	marshaled, err := x509.MarshalECPrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: marshaled})
}

// The image serves a plant as the guide of the container says: read-only, and without rights. scripts/test-image.sh runs this.
func TestImage(t *testing.T) {
	image, containers := os.Getenv("UPDRAFT_IMAGE"), os.Getenv("UPDRAFT_CONTAINERS")
	if image == "" {
		t.Skip("UPDRAFT_IMAGE names no image: scripts/test-image.sh does")
	}
	dir := t.TempDir()
	// The container has a user of its own, which has to read what is mounted.
	if err := os.Chmod(dir, 0o755); err != nil { //nolint:gosec // it holds nothing of anybody
		t.Fatal(err)
	}
	cert, key := certificate(t)
	const token = "a-token-of-this-test-alone"
	// The hall of the examples, as the plant that the image looks for.
	if err := os.CopyFS(filepath.Join(dir, "roost"), os.DirFS("examples/roost")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "roost/plants/hall.yaml"), filepath.Join(dir, "roost/plants/site.yaml")); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"token": token,
		"tls.crt": string(cert), "tls.key": string(key)} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil { //nolint:gosec // as above
			t.Fatal(err)
		}
	}
	// serve starts the image, and returns the API of the line that it prints once it serves.
	serve := func(t *testing.T, options []string, args ...string) (name, api string) {
		t.Helper()
		name = "updraft-test-" + strconv.Itoa(os.Getpid()) + "-" + strconv.Itoa(len(args))
		all := append([]string{"run", "--rm", "--name", name, "--read-only", "--volume", dir + ":/etc/updraft:ro"}, options...)
		// The test's context ends before its clean-up, which stops the container itself.
		alive := context.WithoutCancel(t.Context())
		cmd := exec.CommandContext(alive, containers, append(append(all, image), args...)...)
		cmd.Stderr = t.Output()
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if out, err := exec.CommandContext(alive, containers, "stop", name).CombinedOutput(); err != nil {
				t.Errorf("stop: %v\n%s", err, out)
			}
			if err := cmd.Wait(); err != nil {
				t.Errorf("SIGTERM ends it with %v", err)
			}
		})
		var line struct{ API string }
		if err := json.NewDecoder(out).Decode(&line); err != nil {
			t.Fatal("it printed no line: ", err)
		}
		return name, line.API
	}

	t.Run("by its own command", func(t *testing.T) {
		if _, api := serve(t, nil); api != "http://127.0.0.1:8080" {
			t.Errorf("it serves at %q", api)
		}
	})
	t.Run("for others", func(t *testing.T) {
		// Rootless nerdctl picks no port by itself, so take one that is free now.
		free, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		at := free.Addr().String()
		free.Close()
		serve(t, []string{"--publish", at + ":8443"}, "serve", "--roost", "/etc/updraft/roost", "site",
			"--listen", "0.0.0.0:8443", "--token-file", "/etc/updraft/token", "--cert", "/etc/updraft/tls.crt",
			"--key", "/etc/updraft/tls.key", "--insecure-files")
		roots := x509.NewCertPool()
		roots.AppendCertsFromPEM(cert)
		transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
		client := &http.Client{Transport: transport}
		defer client.CloseIdleConnections()
		for bearer, want := range map[string]int{token: http.StatusOK, "": http.StatusUnauthorized} {
			request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+at+"/v0/status", nil)
			if err != nil {
				t.Fatal(err)
			}
			if bearer != "" {
				request.Header.Set("Authorization", "Bearer "+bearer)
			}
			answer, err := client.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			answer.Body.Close()
			if answer.StatusCode != want {
				t.Errorf("with the token %q the status is %d, want %d", bearer, answer.StatusCode, want)
			}
		}
	})
}
