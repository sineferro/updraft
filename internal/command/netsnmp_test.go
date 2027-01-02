// SPDX-License-Identifier: Apache-2.0

package command

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"github.com/sineferro/updraft/plantapi"
)

// The programs of net-snmp are a second opinion on what updraft serves. Their tests are skipped without them, unless
// UPDRAFT_E2E is "required".
func netsnmp(t *testing.T, name string) string {
	t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		why := "there is no " + name + " of net-snmp in the PATH"
		if os.Getenv("UPDRAFT_E2E") == "required" {
			t.Fatal(why)
		}
		t.Skip(why)
	}
	return path
}

// An outlet that snmpset switches off is dark in the plant, as the guide says it.
func TestNetSNMPDarkensAnOutlet(t *testing.T) {
	get, set, walk := netsnmp(t, "snmpget"), netsnmp(t, "snmpset"), netsnmp(t, "snmpwalk")
	path, _ := manageFile(t, "r1-a")
	token := t.TempDir() + "/token"
	api, log := logged(t, on("serve", "pdus", "--manage", path, "--driven", "--token-file", token)...)
	at := regexp.MustCompile(`address=(\S+)`).FindStringSubmatch(log)[1]
	c := dial(t, api, readToken(t, token), nil)

	// ask runs a program, and gives what it prints to its output. Some print more to the other one at their first run.
	state := t.TempDir()
	ask := func(program string, args ...string) (string, error) {
		cmd := exec.CommandContext(t.Context(), program, args...)
		cmd.Env = append(os.Environ(), "SNMP_PERSISTENT_DIR="+state, "SNMPCONFPATH="+state, "MIBS=")
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	v2 := []string{"-v2c", "-c", community, "-Oqv", "udp:" + at}
	v3 := []string{"-v3", "-u", "admin", "-l", "authPriv", "-a", "SHA-256", "-A", community, "-x", "AES", "-X", community,
		"-Oqv", "udp:" + at}
	const (
		power   = ".1.3.6.1.4.1.32473.1.1.3.1.3"
		command = ".1.3.6.1.4.1.32473.1.1.3.1.6"
	)
	outlet := func(n int) (on, live bool) {
		t.Helper()
		p, err := c.Plant(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		o := p.Plant.PDUs["r1-a"].Outlets[n-1]
		return o.On, o.Live
	}
	step := uint64(0)
	pass := func(seconds float64) {
		t.Helper()
		step++
		if _, err := c.Step(t.Context(), plantapi.Step{Number: step, Seconds: seconds}); err != nil {
			t.Fatal(err)
		}
	}
	pass(1)
	if out, err := ask(get, append(v2, power+".5")...); err != nil || out != "1" {
		t.Fatalf("outlet 5: %q %v", out, err)
	}
	// One value of two that is none leaves both outlets as they are.
	if out, err := ask(set, append(v2, command+".5", "i", "2", command+".6", "i", "9")...); err == nil {
		t.Errorf("set: %q", out)
	}
	if on, _ := outlet(5); !on {
		t.Error("switched by half")
	}
	if out, err := ask(set, append(v2, command+".5", "i", "2")...); err != nil || out != "2" {
		t.Fatalf("set: %q %v", out, err)
	}
	pass(1)
	if on, live := outlet(5); on || live {
		t.Errorf("outlet 5: on %v, live %v", on, live)
	}
	if out, err := ask(get, append(v3, power+".5")...); err != nil || out != "2" {
		t.Errorf("by version 3: %q %v", out, err)
	}
	if out, err := ask(walk, append(v2, power)...); err != nil || strings.Count(out, "\n") != 23 || strings.Count(out, "2") != 1 {
		t.Errorf("walk: %q %v", out, err)
	}
}
