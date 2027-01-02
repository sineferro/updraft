// SPDX-License-Identifier: Apache-2.0

package command

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	libclock "github.com/sineferro/libhootl/clock"
	"github.com/sineferro/libhootl/files/secret"
	"github.com/sineferro/libhootl/files/yamlfile"
	"github.com/sineferro/libhootl/net/tlscert"

	"github.com/sineferro/updraft/edgeapi"
	"github.com/sineferro/updraft/internal/link"
	"github.com/sineferro/updraft/plant"
)

const (
	mostLinks     = 4096
	mostLinkBytes = 1 << 20
)

// linkAt is where one linked device listens, and the files of its token and of what is trusted of it.
type linkAt struct{ name, address, tokenFile, ca string }

// ranged is the links of names and an address, each with its ranges, which go together in their order.
func ranged(names, address, tokenFile, ca string) ([]linkAt, error) {
	of, err := plant.Expand(names)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", names, err)
	}
	at, err := plant.Expand(address)
	if err != nil {
		return nil, fmt.Errorf("%s: its address: %w", names, err)
	}
	if len(of) != len(at) {
		return nil, fmt.Errorf("%s: it stands for %d devices and %d addresses", names, len(of), len(at))
	}
	all := make([]linkAt, len(of))
	for i := range of {
		all[i] = linkAt{of[i], at[i], tokenFile, ca}
	}
	return all, nil
}

// linksFile reads a file of links, whose own files are found from where it is.
func linksFile(path string) ([]linkAt, error) {
	var file struct {
		Links map[string]struct {
			Address   string `yaml:"address"`
			TokenFile string `yaml:"tokenFile"`
			CA        string `yaml:"ca"`
		} `yaml:"links"`
	}
	if err := yamlfile.ReadFile(path, mostLinkBytes, yamlfile.Head{}, nil, &file); err != nil {
		return nil, err
	}
	beside := func(name string) string {
		if name == "" || filepath.IsAbs(name) {
			return name
		}
		return filepath.Join(filepath.Dir(path), name)
	}
	var all []linkAt
	for _, names := range slices.Sorted(maps.Keys(file.Links)) {
		one := file.Links[names]
		if one.Address == "" || one.TokenFile == "" {
			return nil, fmt.Errorf("%s: %s: it has to say its address and its tokenFile", path, names)
		}
		links, err := ranged(names, one.Address, beside(one.TokenFile), beside(one.CA))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		all = append(all, links...)
	}
	return all, nil
}

// linksOf is all links that the options name.
func linksOf(c serveConfig) ([]linkAt, error) {
	if len(c.links) > 0 && c.linkToken == "" {
		return nil, errors.New("--link needs --link-token-file")
	}
	if len(c.links) == 0 && (c.linkToken != "" || c.linkCA != "") {
		return nil, errors.New("--link-token-file and --link-ca are of --link, and there is none")
	}
	var all []linkAt
	for _, text := range c.links {
		names, address, is := strings.Cut(text, "=")
		if !is || names == "" || address == "" {
			return nil, fmt.Errorf("--link %s: expected NAMES=ADDRESSES", text)
		}
		ca := ""
		if strings.HasPrefix(address, "https:") {
			ca = c.linkCA
		}
		links, err := ranged(names, address, c.linkToken, ca)
		if err != nil {
			return nil, fmt.Errorf("--link %w", err)
		}
		all = append(all, links...)
	}
	if c.linkCA != "" && !slices.ContainsFunc(all, func(l linkAt) bool { return l.ca != "" }) {
		return nil, errors.New("--link-ca: no link of --link has an https address")
	}
	if c.linksFile != "" {
		links, err := linksFile(c.linksFile)
		if err != nil {
			return nil, err
		}
		all = append(all, links...)
	}
	if len(all) > mostLinks {
		return nil, fmt.Errorf("more than %d links", mostLinks)
	}
	names, addresses := map[string]bool{}, map[string]string{}
	for _, l := range all {
		if names[l.name] {
			return nil, fmt.Errorf("%s is linked twice", l.name)
		}
		if other, is := addresses[l.address]; is {
			return nil, fmt.Errorf("%s and %s have the same address, and a process is one device", other, l.name)
		}
		if l.ca != "" && !strings.HasPrefix(l.address, "https:") {
			return nil, fmt.Errorf("%s: a CA is for an https address", l.name)
		}
		names[l.name], addresses[l.address] = true, l.name
	}
	return all, nil
}

// dialLinks makes a client for each link. A token is read anew at each request, so that it can be changed while it runs.
func dialLinks(c serveConfig) (map[string]link.Device, error) {
	all, err := linksOf(c)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	files := secret.Files{TakeOpen: c.endpoint.InsecureFiles}
	trusted, devices := map[string]*tls.Config{}, map[string]link.Device{}
	for _, l := range all {
		if _, err := files.Token(l.tokenFile); err != nil {
			return nil, err
		}
		if u, err := url.Parse(l.address); err == nil && u.Scheme == "http" && !loopback(u.Hostname()) {
			return nil, fmt.Errorf("%s: its token would go in plain text, as http is for loopback alone", l.name)
		}
		if l.ca != "" && trusted[l.ca] == nil {
			if trusted[l.ca], err = trusting(l.ca); err != nil {
				return nil, err
			}
		}
		token := func() string {
			t, err := files.Token(l.tokenFile)
			if err != nil {
				return "" // which the device refuses, and so the link says
			}
			return t
		}
		if devices[l.name], err = edgeapi.Dial(l.address, token, trusted[l.ca]); err != nil {
			return nil, fmt.Errorf("%s: %w", l.name, err)
		}
	}
	return devices, nil
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// trusting trusts the certificates that those of a file sign.
func trusting(ca string) (*tls.Config, error) {
	_, signers, err := tlscert.Read(ca, libclock.Real().Now())
	if err != nil {
		return nil, err
	}
	config := &tls.Config{RootCAs: x509.NewCertPool(), MinVersion: tls.VersionTLS12}
	for _, signer := range signers {
		config.RootCAs.AddCert(signer)
	}
	return config, nil
}
