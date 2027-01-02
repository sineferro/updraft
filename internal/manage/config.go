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
	"go.yaml.in/yaml/v3"

	"github.com/sineferro/updraft/plant"
)

const (
	mostBytes   = 256 << 10
	mostThings  = 1024
	mostLogins  = 16 // communities, and users
	defaultSNMP = 1161
)

var errForm = errors.New("is not a file of what is managed")

// Config is what is managed, where, and who may.
type Config struct {
	Things      []Thing // in the order of their names
	Communities []snmp.Community
	Users       []snmp.User
}

// Thing is a PDU at its addresses.
type Thing struct {
	Name string
	SNMP netip.AddrPort // a port of 0 takes a free one
}

type (
	fileForm struct {
		Ports  portsForm            `yaml:"ports"`
		SNMP   string               `yaml:"snmp"`
		Public bool                 `yaml:"public"`
		Things map[string]thingForm `yaml:"things"`
	}
	portsForm struct {
		SNMP *int `yaml:"snmp"`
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

// Read reads the file that says what is managed, and the files of secrets that it names, which are beside it if their paths
// are relative.
func Read(path string, files secret.Files) (*Config, error) {
	var f fileForm
	if err := yamlfile.ReadFile(path, mostBytes, yamlfile.Head{}, errForm, &f); err != nil {
		return nil, err
	}
	c := &Config{}
	if err := c.things(f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if f.SNMP == "" {
		return nil, fmt.Errorf("%s: snmp: names the file of communities and users", path)
	}
	if !filepath.IsAbs(f.SNMP) {
		f.SNMP = filepath.Join(filepath.Dir(path), f.SNMP)
	}
	return c, c.secrets(f.SNMP, files)
}

func (c *Config) things(f fileForm) error {
	byName, at := map[string]Thing{}, map[netip.AddrPort]string{}
	all, err := port(f.Ports, defaultSNMP)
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
		number, err := port(entry.Ports, all)
		if err != nil {
			return fmt.Errorf("things: %s: %w", key, err)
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
				return fmt.Errorf("things: %s: address: others can reach %s, "+
					"and SNMP 2c is plain text: public: true allows it", key, ip)
			}
			thing := Thing{Name: name, SNMP: netip.AddrPortFrom(ip, number)}
			if _, twice := byName[name]; twice {
				return fmt.Errorf("things: %s is there twice", name)
			}
			if other, taken := at[thing.SNMP]; taken && number != 0 {
				return fmt.Errorf("things: %s and %s are both at %s", other, name, thing.SNMP)
			}
			byName[name], at[thing.SNMP] = thing, name
		}
	}
	if len(byName) == 0 {
		return errors.New("things: there are none")
	}
	c.Things = slices.SortedFunc(maps.Values(byName), func(a, b Thing) int { return cmp.Compare(a.Name, b.Name) })
	return nil
}

// port is the port that a file gives, or or.
func port(p portsForm, or uint16) (uint16, error) {
	switch {
	case p.SNMP == nil:
		return or, nil
	case *p.SNMP < 0 || *p.SNMP > 65535:
		return 0, errors.New("ports: snmp: is from 0 to 65535")
	}
	return uint16(*p.SNMP), nil //nolint:gosec // just seen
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
