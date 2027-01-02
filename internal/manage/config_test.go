// SPDX-License-Identifier: Apache-2.0

package manage

import (
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/libhootl/files/secret"
	"github.com/sineferro/libhootl/redfish/service"
)

const (
	logins = "# who may log in\nadmin:pass:word:Administrator\n\nlooks:" + password + ":ReadOnly\n"
	both   = "accounts: accounts\nsnmp: snmp.yaml\nthings:\n  a1: {address: 127.0.0.1}\n"
	only   = "accounts: accounts\nthings:\n  a1: {address: 127.0.0.1}\n"
)

// redfishFiles writes the files of --manage, of the communities and of the accounts.
func redfishFiles(t *testing.T, manage, accounts string) string {
	t.Helper()
	path := files(t, manage, users)
	write(t, filepath.Join(filepath.Dir(path), "accounts"), accounts)
	return path
}

func TestReadRedfish(t *testing.T) {
	c, err := Read(redfishFiles(t, both+"cert: {file: c.pem, key: /k.pem}\n", logins), secret.Files{})
	if err != nil {
		t.Fatal(err)
	}
	want := []service.Account{{Name: "admin", Password: "pass:word", Role: service.Administrator},
		{Name: "looks", Password: password, Role: service.ReadOnly}}
	if !slices.Equal(c.Accounts, want) || filepath.Base(c.Cert) != "c.pem" || !filepath.IsAbs(c.Cert) || c.Key != "/k.pem" {
		t.Errorf("%d accounts, cert %s, key %s", len(c.Accounts), c.Cert, c.Key)
	}
	at := netip.MustParseAddrPort
	if c.Things[0].Redfish != at("127.0.0.1:8443") || c.Things[0].SNMP != at("127.0.0.1:1161") {
		t.Errorf("%+v", c.Things[0])
	}
	c, err = Read(redfishFiles(t, "ports: {redfish: 9000}\n"+only+"  a2: {address: 127.0.0.1, ports: {redfish: 9001}}\n",
		logins), secret.Files{})
	if err != nil || c.Things[0].Redfish.Port() != 9000 || c.Things[1].Redfish.Port() != 9001 || c.Things[0].SNMP.IsValid() ||
		len(c.Communities) != 0 {
		t.Errorf("Redfish alone: %+v %v", c, err)
	}
	c, err = Read(files(t, good, users), secret.Files{})
	if err != nil || c.Things[0].Redfish.IsValid() || c.Accounts != nil {
		t.Errorf("SNMP alone: %+v %v", c, err)
	}
}

func TestReadRefusesRedfish(t *testing.T) {
	line := func(text string) string { return "admin:" + password + ":Administrator\n" + text + "\n" }
	var many strings.Builder
	for i := range mostAccounts + 1 {
		many.WriteString("u" + strings.Repeat("x", i) + ":p:Operator\n")
	}
	for _, c := range []struct{ name, manage, accounts, says string }{
		{"a port of Redfish without it", "ports: {redfish: 1}\n" + good, logins, "without accounts:"},
		{"a port of one without Redfish", "snmp: snmp.yaml\nthings:\n  a1: {address: 127.0.0.1, ports: {redfish: 1}}\n",
			logins, "things: a1: ports: redfish:"},
		{"a port of SNMP without it", "ports: {snmp: 1}\n" + only, logins, "without snmp:"},
		{"a port out of range", "ports: {redfish: 65536}\n" + only, logins, "ports: redfish: is from"},
		{"two at one address", only + "  a2: {address: 127.0.0.1}\n", logins, "a1 and a2 are both at 127.0.0.1:8443"},
		{"an address that others reach", strings.Replace(only, "127.0.0.1", "10.0.0.1", 1), logins, "10.0.0.1, public: true"},
		{"a certificate without Redfish", good + "cert: {file: a, key: b}\n", logins, "cert:"},
		{"a certificate without a key", only + "cert: {file: a}\n", logins, "cert:"},
		{"a key without a certificate", only + "cert: {key: a}\n", logins, "cert:"},
		{"no file of accounts", strings.Replace(only, "accounts: accounts", "accounts: none", 1), logins, "none"},
		{"no account", only, "# none\n", "no account"},
		{"a line without a role", only, line("u:" + password), "line 2"},
		{"a line without a password", only, line(password), "line 2"},
		{"an unknown role", only, line("u:p:" + password), "line 2"},
		{"no user", only, line(":p:Operator"), "line 2"},
		{"a user twice", only, line("admin:p:Operator"), "line 2"},
		{"lines that end in CR LF", only, "admin:p:Operator\r\n", "line 1"},
		{"a long password", only, "u:" + strings.Repeat("p", 257) + ":Operator\n", "line 1"},
		{"too many accounts", only, many.String(), "more than 64"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := Read(redfishFiles(t, c.manage, c.accounts), secret.Files{})
			if err == nil || !strings.Contains(err.Error(), c.says) || strings.Contains(err.Error(), password) {
				t.Errorf("%v, want %s", err, c.says)
			}
		})
	}
	path := redfishFiles(t, only, logins)
	if err := os.Chmod(filepath.Join(filepath.Dir(path), "accounts"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(path, secret.Files{}); !errors.Is(err, secret.ErrOpen) {
		t.Error("accounts that others read:", err)
	}
	if _, err := Read(path, secret.Files{TakeOpen: true}); err != nil {
		t.Error(err)
	}
}

func TestOpenRefusesRedfish(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "no.pem"), "nothing\n")
	at := func(address string) *Config {
		c := config("a1")
		c.Accounts = []service.Account{{Name: "admin", Password: password, Role: service.Administrator}}
		c.Things[0].Redfish = netip.MustParseAddrPort(address)
		return c
	}
	certified := at("127.0.0.1:0")
	certified.Cert, certified.Key = filepath.Join(dir, "no.pem"), filepath.Join(dir, "no.pem")
	for _, c := range []struct {
		c    *Config
		says string
	}{
		{at(taken.Addr().String()), "a1: listen tcp " + taken.Addr().String()},
		{certified, "cert: "},
	} {
		m, err := Open(c.c, hosted(t, roost(t, nil)), secret.Files{}, slog.New(slog.DiscardHandler), clock.Real())
		if err == nil {
			m.Close()
		}
		if err == nil || !strings.Contains(err.Error(), c.says) || strings.Contains(err.Error(), password) {
			t.Errorf("%v, want %s", err, c.says)
		}
	}
	// A kind that names no table is shown by Redfish alone.
	c := at("127.0.0.1:0")
	c.Things[0].Name, c.Things[0].SNMP = "bare", netip.AddrPort{}
	m, err := Open(c, hosted(t, roost(t, nil)), secret.Files{}, slog.New(slog.DiscardHandler), clock.Real())
	if err != nil {
		t.Fatal(err)
	}
	m.Close()
}

func TestWriteInventory(t *testing.T) {
	s := faces(t, "a1", "b")
	path := filepath.Join(t.TempDir(), "inventory.json")
	write(t, path, "old")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteInventory(path, s.m.Inventory()); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	for _, want := range []string{`"thing": "a1"`, `"thing": "b"`, `"redfish": "https://127.0.0.1:`, `"snmp": "127.0.0.1:`,
		"BEGIN CERTIFICATE", `"user": "admin"`, passphrase} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %s in the inventory", want)
		}
	}
	if info.Mode().Perm() != 0o600 || strings.Contains(string(b), "PRIVATE") {
		t.Errorf("mode %v", info.Mode())
	}
	if err := WriteInventory(filepath.Dir(path), nil); err == nil {
		t.Error("wrote over a directory")
	}
}
