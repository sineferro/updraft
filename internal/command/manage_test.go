// SPDX-License-Identifier: Apache-2.0

package command

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/cli/exitcode"
	"github.com/sineferro/libhootl/cli/program"
)

const community = "hush-hush-community"

// manageFile is a file of --manage for one PDU of the examples at a free port, with its secrets beside it.
func manageFile(t *testing.T, thing string) (path, secrets string) {
	t.Helper()
	dir := t.TempDir()
	path, secrets = filepath.Join(dir, "manage.yaml"), filepath.Join(dir, "snmp.yaml")
	for file, text := range map[string]string{
		path: "snmp: snmp.yaml\nthings:\n  " + thing + ": {address: 127.0.0.1, ports: {snmp: 0}}\n",
		secrets: "communities:\n  - {name: " + community + ", write: true}\nusers:\n" +
			"  - {name: admin, auth: SHA-256, authPassword: " + community +
			", privacy: AES-128, privacyPassword: " + community + "}\n",
	} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return path, secrets
}

// logged is a serve with its token, and all that it had logged once it served.
func logged(t *testing.T, args ...string) (api, log string) {
	t.Helper()
	var errs bytes.Buffer // written to before the ready line, and not read after it is written to again
	out, in := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan exitcode.Code, 1)
	go func() {
		ended <- program.Run(ctx, commands(), args, in, &errs)
		in.Close()
	}()
	t.Cleanup(func() {
		cancel()
		if code := <-ended; code != exitcode.Done {
			t.Errorf("ended with %d: %s", code, errs.String())
		}
	})
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("ready line %q: %v", line, err)
	}
	log = errs.String()
	return regexp.MustCompile(`"api":"([^"]*)"`).FindStringSubmatch(line)[1], log
}

func TestServeManage(t *testing.T) {
	path, _ := manageFile(t, "r1-a")
	_, log := logged(t, on("serve", "pdus", "--manage", path)...)
	if !regexp.MustCompile(`thing=r1-a address=127\.0\.0\.1:[1-9]`).MatchString(log) || strings.Contains(log, community) {
		t.Errorf("logged %s", log)
	}
}

func TestServeManageRefuses(t *testing.T) {
	path, secrets := manageFile(t, "r1-a")
	other, _ := manageFile(t, "r9-a")
	refuses := func(code exitcode.Code, says string, args ...string) {
		t.Helper()
		_, errs := run(t, code, args...)
		if !strings.Contains(errs, says) || strings.Contains(errs, community) {
			t.Errorf("%v says %s", args, errs)
		}
	}
	refuses(exitcode.Usage, "--manage: ", on("serve", "pdus", "--manage", "nowhere.yaml")...)
	refuses(exitcode.Usage, "r9-a is no PDU", on("serve", "pdus", "--manage", other)...)
	refuses(exitcode.Usage, "none of the others can be", "serve", "--as-pod", "--manage", path)
	refuses(exitcode.Usage, "--manage", on("serve", "pdus", "--manage", "")...)
	if err := os.Chmod(secrets, 0o644); err != nil {
		t.Fatal(err)
	}
	refuses(exitcode.Refused, "--insecure-files", on("serve", "pdus", "--manage", path)...)
	logged(t, on("serve", "pdus", "--manage", path, "--insecure-files")...)
}

// redfishFile is a file of --manage that serves one PDU by Redfish, and by SNMP too where snmp says so.
func redfishFile(t *testing.T, snmp bool) (path, accounts string) {
	t.Helper()
	path, _ = manageFile(t, "r1-a")
	accounts = filepath.Join(filepath.Dir(path), "accounts")
	text := "accounts: accounts\nthings:\n  r1-a: {address: 127.0.0.1, ports: {redfish: 0}}\n"
	if snmp {
		text = "accounts: accounts\nsnmp: snmp.yaml\nthings:\n  r1-a: {address: 127.0.0.1, ports: {redfish: 0, snmp: 0}}\n"
	}
	for file, text := range map[string]string{path: text, accounts: "admin:" + community + ":Administrator\n"} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return path, accounts
}

func TestServeManageRedfish(t *testing.T) {
	for _, snmp := range []bool{false, true} {
		path, _ := redfishFile(t, snmp)
		inventory := filepath.Join(filepath.Dir(path), "inventory.json")
		_, log := logged(t, on("serve", "pdus", "--manage", path, "--manage-inventory", inventory)...)
		if !regexp.MustCompile(`msg=Redfish thing=r1-a address=127\.0\.0\.1:[1-9]`).MatchString(log) ||
			strings.Contains(log, "by SNMP") != snmp || strings.Contains(log, community) {
			t.Errorf("logged %s", log)
		}
		b, err := os.ReadFile(inventory)
		if err != nil {
			t.Fatal(err)
		}
		var records []struct{ Redfish, SNMP, Certificate, Password string }
		if err := json.Unmarshal(b, &records); err != nil || len(records) != 1 || (records[0].SNMP != "") != snmp ||
			records[0].Password != community {
			t.Fatal("inventory", err)
		}
		roots := x509.NewCertPool()
		roots.AppendCertsFromPEM([]byte(records[0].Certificate))
		client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true,
			TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}}
		answer, err := client.Get(records[0].Redfish + "/redfish/v1")
		if err != nil {
			t.Fatal(err)
		}
		answer.Body.Close()
		if answer.StatusCode != http.StatusOK {
			t.Error(answer.Status)
		}
	}
}

func TestServeManageRedfishRefuses(t *testing.T) {
	path, accounts := redfishFile(t, false)
	refuses := func(code exitcode.Code, says string, args ...string) {
		t.Helper()
		_, errs := run(t, code, args...)
		if !strings.Contains(errs, says) || strings.Contains(errs, community) {
			t.Errorf("%v says %s", args, errs)
		}
	}
	refuses(exitcode.Usage, "of --manage", on("serve", "pdus", "--manage-inventory", "inventory.json")...)
	refuses(exitcode.Usage, "--manage-inventory: ",
		on("serve", "pdus", "--manage", path, "--manage-inventory", filepath.Dir(path))...)
	if err := os.Chmod(accounts, 0o644); err != nil {
		t.Fatal(err)
	}
	refuses(exitcode.Refused, "--insecure-files", on("serve", "pdus", "--manage", path)...)
}
