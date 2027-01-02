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
	"strconv"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/api/eventlog"
	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/libhootl/files/secret"
	"github.com/sineferro/libhootl/net/snmp"
)

var itoa = strconv.Itoa

func eventQuery() eventlog.Query { return eventlog.Query{} }

const (
	password = "a-secret-password"
	users    = "communities:\n  - {name: public}\n  - {name: hush-hush, write: true}\nusers:\n" +
		"  - {name: admin, auth: SHA-256, authPassword: " + password + ", privacy: AES-128, privacyPassword: " + password +
		", write: true}\n  - {name: eye, auth: SHA-1, authPassword: " + password + "}\n  - {name: anyone}\n"
	good = "snmp: snmp.yaml\nthings:\n  \"a{1..2}\": {address: \"127.8.0.{1..2}\"}\n"
)

// files writes the file of --manage and that of the secrets beside it.
func files(t *testing.T, manage, secrets string) string {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "manage.yaml"), manage)
	write(t, filepath.Join(dir, "snmp.yaml"), secrets)
	return filepath.Join(dir, "manage.yaml")
}

func TestRead(t *testing.T) {
	c, err := Read(files(t, good+"  b: {address: 127.0.0.1, ports: {snmp: 2000}}\n  c: {address: \"::1\"}\n", users),
		secret.Files{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, thing := range c.Things {
		got = append(got, thing.Name+" "+thing.SNMP.String())
	}
	if want := []string{"a1 127.8.0.1:1161", "a2 127.8.0.2:1161", "b 127.0.0.1:2000", "c [::1]:1161"}; !slices.Equal(got, want) {
		t.Errorf("things %v", got)
	}
	want := []snmp.User{
		{Name: "admin", Auth: snmp.SHA256, AuthSecret: password, Privacy: snmp.AES128, PrivacySecret: password, Write: true},
		{Name: "eye", Auth: snmp.SHA1, AuthSecret: password}, {Name: "anyone"}}
	if !slices.Equal(c.Users, want) ||
		!slices.Equal(c.Communities, []snmp.Community{{Name: "public"}, {Name: "hush-hush", Write: true}}) {
		t.Errorf("%v and %d communities", c.Users, len(c.Communities))
	}
	c, err = Read(files(t, "ports: {snmp: 3000}\npublic: true\n"+strings.Replace(good, "127.8.0.{1..2}", "10.0.0.{1..2}", 1),
		users), secret.Files{})
	if err != nil || c.Things[0].SNMP != netip.MustParseAddrPort("10.0.0.1:3000") {
		t.Errorf("%+v %v", c, err)
	}
}

func TestReadRefuses(t *testing.T) {
	thing := func(entry string) string { return "snmp: snmp.yaml\nthings:\n  " + entry + "\n" }
	for _, c := range []struct{ name, manage, secrets, says string }{
		{"not YAML", "things: [", users, "is not YAML"},
		{"an unknown field", good + "redfish: x\n", users, "unknown field"},
		{"no file of secrets named", "things: {a1: {address: 127.0.0.1}}\n", users, "neither snmp: nor accounts:"},
		{"a file of secrets that is not there", strings.Replace(good, "snmp.yaml", "none.yaml", 1), users, "none.yaml"},
		{"no things", "snmp: snmp.yaml\n", users, "things: there are none"},
		{"a bad range", thing(`"a{2..1}": {address: 127.0.0.1}`), users, "things: a{2..1}:"},
		{"a bad range of addresses", thing(`a: {address: "127.0.0.{2..1}"}`), users, "things: a: address:"},
		{"ranges of two lengths", thing(`"a{1..3}": {address: "127.0.0.{1..2}"}`), users, "has 2 addresses for 3 names"},
		{"no address", thing(`a: {ports: {snmp: 1}}`), users, "things: a: address:"},
		{"no IP address", thing(`a: {address: localhost}`), users, "is no IP address"},
		{"a thing twice", thing("\"a{1..2}\": {address: \"127.0.0.{1..2}\"}\n  a2: {address: 127.0.0.3}"), users,
			"a2 is there twice"},
		{"two at one address", thing("a1: {address: 127.0.0.1}\n  a2: {address: 127.0.0.1}"), users,
			"a1 and a2 are both at 127.0.0.1:1161"},
		{"too many", thing(`"a{1..1025}": {address: "127.{0..4}.0.{1..205}"}`), users, "more than 1024"},
		{"an address that others reach", thing("a: {address: 10.0.0.1}"), users, "public: true"},
		{"every address", thing("a: {address: 0.0.0.0}"), users, "public: true"},
		{"a port out of range", "ports: {snmp: 65536}\n" + good, users, "ports: snmp:"},
		{"a port of one out of range", thing("a: {address: 127.0.0.1, ports: {snmp: -1}}"), users, "things: a: ports: snmp:"},
		{"nobody", good, "communities: []\n", "no community and no user"},
		{"secrets that are no YAML", good, "communities: *" + password + "\n", "not a file of communities"},
		{"a secret where another type is read", good, "communities:\n  - {name: x, write: " + password + "}\n", "line 2"},
		{"an unknown key of secrets", good, "communities:\n  - {" + password + ": x}\n", "line 2"},
		{"an unknown protocol", good, "users:\n  - {name: u, auth: " + password + "}\n", "user 1: auth"},
		{"an unknown privacy", good, "users:\n  - {name: u, privacy: " + password + "}\n", "user 1: privacy"},
		{"too many communities", good, "communities:\n" + strings.Repeat("  - {name: x}\n", 17), "16"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := Read(files(t, c.manage, c.secrets), secret.Files{})
			if err == nil || !strings.Contains(err.Error(), c.says) || strings.Contains(err.Error(), password) {
				t.Errorf("%v, want %s", err, c.says)
			}
		})
	}
	if _, err := Read("nowhere.yaml", secret.Files{}); !errors.Is(err, os.ErrNotExist) {
		t.Error(err)
	}
}

func TestReadTakesNoSecretsThatAreOpen(t *testing.T) {
	path := files(t, good, users)
	if err := os.Chmod(filepath.Join(filepath.Dir(path), "snmp.yaml"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(path, secret.Files{}); !errors.Is(err, secret.ErrOpen) {
		t.Errorf("%v", err)
	}
	if _, err := Read(path, secret.Files{TakeOpen: true}); err != nil {
		t.Error(err)
	}
}

func TestOpenRefuses(t *testing.T) {
	taken, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	short := config("a1")
	short.Users = []snmp.User{{Name: "u", Auth: snmp.SHA256, AuthSecret: "hushed"}}
	twice := config("a1")
	twice.Communities = []snmp.Community{{Name: "hushed"}, {Name: "hushed"}}
	at := config("a1")
	at.Things[0].SNMP = netip.MustParseAddrPort(taken.LocalAddr().String())
	replaced := func(old, by string) func(string) string {
		return func(s string) string { return strings.Replace(s, old, by, 1) }
	}
	for _, c := range []struct {
		name  string
		c     *Config
		table func(string) string
		says  string
	}{
		{"no such PDU", config("z"), nil, "z is no PDU of the plant"},
		{"an outlet", config("a1/1"), nil, "a1/1 is no PDU of the plant"},
		{"a PDU without a table", config("bare"), nil, "bare names no SNMP table"},
		{"an act that there is none of", config("a1"), replaced("do: feed-on,", "do: feed-up,"), `no act "feed-up"`},
		{"a number where none is taken", config("a1"), replaced(`body: {of: "{name}/{index}"}`, `body: {of: x, to: 1}`),
			"feed-on takes no such body"},
		{"a short password", short, nil, "8"},
		{"a community twice", twice, nil, "there twice"},
		{"an address that is taken", at, nil, "a1: listen udp " + taken.LocalAddr().String()},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, err := Open(c.c, hosted(t, roost(t, c.table)), secret.Files{}, slog.New(slog.DiscardHandler), clock.Real())
			if err == nil {
				m.Close()
			}
			if err == nil || !strings.Contains(err.Error(), c.says) || strings.Contains(err.Error(), "hushed") {
				t.Errorf("%v, want %s", err, c.says)
			}
		})
	}
}
