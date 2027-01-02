// SPDX-License-Identifier: Apache-2.0

package manage

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/sineferro/libhootl/files/secret"
	"github.com/sineferro/libhootl/redfish/service"
)

const (
	mostAccounts   = 64
	mostCredential = 256
)

var roles = []service.Role{service.Administrator, service.Operator, service.ReadOnly}

// accounts reads one user:password:role per line, the user before the first colon and the role after the last. Empty lines and
// those that begin with # are passed over. An error names the line and never quotes it.
func (c *Config) accounts(path string, files secret.Files) error {
	b, err := files.Read(path, mostBytes)
	if err != nil {
		return err
	}
	var line int
	for text := range bytes.SplitSeq(b, []byte("\n")) {
		line++
		if len(text) == 0 || text[0] == '#' {
			continue
		}
		name, rest, _ := strings.Cut(string(text), ":")
		i := max(strings.LastIndexByte(rest, ':'), 0)
		a := service.Account{Name: name, Password: rest[:i], Role: service.Role(strings.TrimPrefix(rest[i:], ":"))}
		twice := slices.ContainsFunc(c.Accounts, func(o service.Account) bool { return o.Name == a.Name })
		if !credential(a.Name) || !credential(a.Password) || !slices.Contains(roles, a.Role) || twice {
			return fmt.Errorf("%s: line %d: is not a user of its own as user:password:role, the role "+
				"Administrator, Operator or ReadOnly, with lines that end in LF", path, line)
		}
		if c.Accounts = append(c.Accounts, a); len(c.Accounts) > mostAccounts {
			return fmt.Errorf("%s: there are more than %d accounts", path, mostAccounts)
		}
	}
	if len(c.Accounts) == 0 {
		return fmt.Errorf("%s: there is no account", path)
	}
	return nil
}

func credential(s string) bool {
	return s != "" && len(s) <= mostCredential && utf8.ValidString(s) &&
		!strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
}
