// SPDX-License-Identifier: Apache-2.0

package manage

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/netip"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/sineferro/libhootl/files/secret"
	"github.com/sineferro/libhootl/files/yamlfile"
	"github.com/sineferro/libhootl/net/snmp"
	"github.com/sineferro/libhootl/redfish/service"
	"go.yaml.in/yaml/v3"

	"github.com/sineferro/updraft/plant"
)

const (
	mostBytes      = 256 << 10
	mostThings     = 1024
	mostLogins     = 16 // communities, and users
	defaultSNMP    = 1161
	defaultRedfish = 8443
)

var errForm = errors.New("is not a file of what is managed")

// Config is what is managed, where, and who may. Each face that has no file of who may ask is not served.
type Config struct {
	Things      []Thing // in the order of their names
	Communities []snmp.Community
	Users       []snmp.User
	Accounts    []service.Account // of Redfish
	// Cert and Key are the files of the certificate of Redfish. Without them one is made for each address.
	Cert, Key string
}

// Thing is a PDU at its addresses. A face that is not served has the zero address.
type Thing struct {
	Name          string
	SNMP, Redfish netip.AddrPort // a port of 0 takes a free one
}

type (
	fileForm struct {
		Ports    portsForm            `yaml:"ports"`
		SNMP     string               `yaml:"snmp"`
		Accounts string               `yaml:"accounts"`
		Cert     *certForm            `yaml:"cert"`
		Public   bool                 `yaml:"public"`
		Things   map[string]thingForm `yaml:"things"`
	}
	certForm struct {
		File string `yaml:"file"`
		Key  string `yaml:"key"`
	}
	portsForm struct {
		Redfish *int `yaml:"redfish"`
		SNMP    *int `yaml:"snmp"`
	}
	thingForm struct {
		Address string    `yaml:"address"`
		Ports   portsForm `yaml:"ports"`
	}
	secretsForm struct {
		Communities []struct {
			Name  string `yaml:"name"`
			Write bool   `yaml:"write"`
		} `yaml:"communities"`
		Users []struct {
			Name            string `yaml:"name"`
			Auth            string `yaml:"auth"`
			AuthPassword    string `yaml:"authPassword"`
			Privacy         string `yaml:"privacy"`
			PrivacyPassword string `yaml:"privacyPassword"`
			Write           bool   `yaml:"write"`
		} `yaml:"users"`
	}
)

var (
	auths    = map[string]snmp.AuthProtocol{"": snmp.NoAuth, "SHA-1": snmp.SHA1, "SHA-256": snmp.SHA256, "SHA-512": snmp.SHA512}
	privates = map[string]snmp.PrivacyProtocol{"": snmp.NoPrivacy, "AES-128": snmp.AES128}
)

// Read reads the file that says what is managed, and the files that it names, which are beside it if their paths are
// relative. "snmp" has those who may ask by SNMP, and "accounts" those of Redfish.
func Read(path string, files secret.Files) (*Config, error) {
	var f fileForm
	if err := yamlfile.ReadFile(path, mostBytes, yamlfile.Head{}, errForm, &f); err != nil {
		return nil, err
	}
	beside := func(other *string) {
		if *other != "" && !filepath.IsAbs(*other) {
			*other = filepath.Join(filepath.Dir(path), *other)
		}
	}
	beside(&f.SNMP)
	beside(&f.Accounts)
	c := &Config{}
	if f.Cert != nil {
		if f.Accounts == "" || f.Cert.File == "" || f.Cert.Key == "" {
			return nil, fmt.Errorf("%s: cert: has file and key, and is for Redfish, which accounts: turns on", path)
		}
		beside(&f.Cert.File)
		beside(&f.Cert.Key)
		c.Cert, c.Key = f.Cert.File, f.Cert.Key
	}
	if f.SNMP == "" && f.Accounts == "" {
		return nil, fmt.Errorf("%s: it has neither snmp: nor accounts:, so nothing would be served", path)
	}
	if err := c.things(f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if f.Accounts != "" {
		if err := c.accounts(f.Accounts, files); err != nil {
			return nil, err
		}
	}
	if f.SNMP != "" {
		return c, c.secrets(f.SNMP, files)
	}
	return c, nil
}

// face is one way of asking, as the file has it.
type face struct {
	on    bool
	port  uint16 // unless an entry says another
	taken map[netip.AddrPort]string
}

// faceOf is the face that the file turns on by what it gives, with the port that ports has for all.
func faceOf(on bool, ports *int, or uint16, name, turns string) (face, error) {
	f := face{on: on, taken: map[netip.AddrPort]string{}}
	var err error
	f.port, err = port(on, ports, or, name, turns)
	return f, err
}

// at is where a thing is asked this way, the zero address for a face that is off.
func (f face) at(name string, ip netip.Addr, ports *int, key, turns string) (netip.AddrPort, error) {
	number, err := port(f.on, ports, f.port, key, turns)
	if err != nil || !f.on {
		return netip.AddrPort{}, err
	}
	a := netip.AddrPortFrom(ip, number)
	if other, taken := f.taken[a]; taken && number != 0 {
		return a, fmt.Errorf("%s and %s are both at %s", other, name, a)
	}
	f.taken[a] = name
	return a, nil
}

func (c *Config) things(f fileForm) error {
	byName := map[string]Thing{}
	redfish, err := faceOf(f.Accounts != "", f.Ports.Redfish, defaultRedfish, "redfish", "accounts")
	if err != nil {
		return err
	}
	bySNMP, err := faceOf(f.SNMP != "", f.Ports.SNMP, defaultSNMP, "snmp", "snmp")
	if err != nil {
		return err
	}
	for _, key := range slices.Sorted(maps.Keys(f.Things)) {
		entry := f.Things[key]
		names, err := plant.Expand(key)
		if err != nil {
			return fmt.Errorf("things: %s: %w", key, err)
		}
		addresses, err := plant.Expand(entry.Address)
		if err != nil {
			return fmt.Errorf("things: %s: address: %w", key, err)
		}
		if len(addresses) != len(names) {
			return fmt.Errorf("things: %s: address: has %d addresses for %d names", key, len(addresses), len(names))
		}
		if len(byName)+len(names) > mostThings {
			return fmt.Errorf("things: there are more than %d", mostThings)
		}
		for i, name := range names {
			ip, err := netip.ParseAddr(addresses[i])
			if err != nil {
				return fmt.Errorf("things: %s: address: %q is no IP address", key, addresses[i])
			}
			if !f.Public && !ip.IsLoopback() {
				plain := ""
				if bySNMP.on {
					plain = " and SNMP 2c is plain text:"
				}
				return fmt.Errorf("things: %s: address: others can reach %s,%s public: true allows it", key, ip, plain)
			}
			if _, twice := byName[name]; twice {
				return fmt.Errorf("things: %s is there twice", name)
			}
			thing := Thing{Name: name}
			if thing.Redfish, err = redfish.at(name, ip, entry.Ports.Redfish, "redfish", "accounts"); err == nil {
				thing.SNMP, err = bySNMP.at(name, ip, entry.Ports.SNMP, "snmp", "snmp")
			}
			if err != nil {
				return fmt.Errorf("things: %s: %w", key, err)
			}
			byName[name] = thing
		}
	}
	if len(byName) == 0 {
		return errors.New("things: there are none")
	}
	c.Things = slices.SortedFunc(maps.Values(byName), func(a, b Thing) int { return cmp.Compare(a.Name, b.Name) })
	return nil
}

// port is the port that a file gives for a face, or or. A port of a face that is off is a mistake.
func port(on bool, given *int, or uint16, name, turns string) (uint16, error) {
	switch {
	case given == nil:
		return or, nil
	case !on:
		return 0, fmt.Errorf("ports: %s: is given, but without %s: nothing is served by it", name, turns)
	case *given < 0 || *given > 65535:
		return 0, fmt.Errorf("ports: %s: is from 0 to 65535", name)
	}
	return uint16(*given), nil //nolint:gosec // just seen
}

// A line that yaml names. Its other words may quote what is in the file.
var yamlLine = regexp.MustCompile(`^yaml: (?:unmarshal errors:\s+)?line (\d+):`)

// secrets reads communities and users. No error of it quotes the file.
func (c *Config) secrets(path string, files secret.Files) error {
	b, err := files.Read(path, mostBytes)
	if err != nil {
		return err
	}
	var f secretsForm
	d := yaml.NewDecoder(bytes.NewReader(b))
	d.KnownFields(true)
	if err := d.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		where := ""
		if line := yamlLine.FindStringSubmatch(err.Error()); line != nil {
			where = ": line " + line[1]
		}
		return fmt.Errorf("%s is not a file of communities and users%s", path, where)
	}
	switch {
	case len(f.Communities) > mostLogins || len(f.Users) > mostLogins:
		return fmt.Errorf("%s: there are more than %d communities or users", path, mostLogins)
	case len(f.Communities)+len(f.Users) == 0:
		return fmt.Errorf("%s: there is no community and no user", path)
	}
	for _, of := range f.Communities {
		c.Communities = append(c.Communities, snmp.Community{Name: of.Name, Write: of.Write})
	}
	for i, u := range f.Users {
		auth, known := auths[u.Auth]
		if !known {
			return fmt.Errorf("%s: user %d: auth is SHA-1, SHA-256 or SHA-512", path, i+1)
		}
		privacy, known := privates[u.Privacy]
		if !known {
			return fmt.Errorf("%s: user %d: privacy is AES-128", path, i+1)
		}
		c.Users = append(c.Users, snmp.User{Name: u.Name, Auth: auth, AuthSecret: u.AuthPassword, Privacy: privacy,
			PrivacySecret: u.PrivacyPassword, Write: u.Write})
	}
	return nil
}
