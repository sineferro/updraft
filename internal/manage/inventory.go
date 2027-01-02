// SPDX-License-Identifier: Apache-2.0

package manage

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"slices"

	"github.com/sineferro/libhootl/files/wholefile"
	"github.com/sineferro/libhootl/redfish/service"
)

// Record is what the inventory says of a PDU: enough to set up a tool that manages it.
type Record struct {
	Thing   string `json:"thing"`
	Redfish string `json:"redfish,omitempty"` // the URL
	SNMP    string `json:"snmp,omitempty"`    // host:port
	// Certificate is what a client of redfish has to trust, in PEM. User and Password are those of an account of Redfish, of
	// an administrator where there is one.
	Certificate string `json:"certificate,omitempty"`
	User        string `json:"user,omitempty"`
	Password    string `json:"password,omitempty"`
}

// Inventory has a record for each thing, in the order of their names.
func (m *Manager) Inventory() []Record {
	var who service.Account
	if all := m.config.Accounts; len(all) > 0 {
		who = all[max(0, slices.IndexFunc(all, func(a service.Account) bool { return a.Role == service.Administrator }))]
	}
	snmpAt, redfishAt := m.Addresses(), m.RedfishAddresses()
	records := []Record{}
	for _, t := range m.things {
		r := Record{Thing: t.Name}
		if at, is := snmpAt[t.Name]; is {
			r.SNMP = at.String()
		}
		if at, is := redfishAt[t.Name]; is {
			r.Redfish, r.Certificate = "https://"+at.String(), t.web.cert.pem
			r.User, r.Password = who.Name, who.Password
		}
		records = append(records, r)
	}
	return records
}

// WriteInventory writes the records to path, readable by its owner alone and never there in part. What is there and is no
// regular file is refused, so that the logins go nowhere but to the file that is named.
func WriteInventory(path string, records []Record) error {
	b, err := json.MarshalIndent(records, "", "  ") //nolint:gosec // the records are for logging in: their file is 0600
	if err != nil {
		return err
	}
	if fi, err := os.Lstat(path); err == nil && !fi.Mode().IsRegular() {
		return errors.New(path + " is no regular file")
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return wholefile.Replace(path, func(f *os.File) error {
		_, err := f.Write(append(b, '\n'))
		return err
	})
}
