// SPDX-License-Identifier: Apache-2.0

package command

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/sineferro/libhootl/api/endpoint"
	"github.com/sineferro/libhootl/cli/exitcode"
	"github.com/sineferro/libhootl/cli/program"
	libclock "github.com/sineferro/libhootl/clock"
	"github.com/sineferro/libhootl/files/secret"
	"github.com/sineferro/libhootl/net/tlscert"
	"github.com/sineferro/libhootl/process/watch"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/sineferro/updraft/internal/api"
	"github.com/sineferro/updraft/internal/host"
	"github.com/sineferro/updraft/internal/link"
	"github.com/sineferro/updraft/internal/podapi"
)

type serveConfig struct {
	from          source
	endpoint      endpoint.Config
	driven        bool
	graphql       bool
	parentTimeout time.Duration
	asPod         bool
	pods          map[string]string // addresses by name
	podToken      string            // file
	podCA         string            // file
	podTimeout    time.Duration
	links         []string // NAMES=ADDRESSES
	linkToken     string   // file
	linkCA        string   // file
	linksFile     string
	linkTimeout   time.Duration
	manage        string // file
	inventory     string // file
}

func serveCommand() *cobra.Command {
	var c serveConfig
	cmd := &cobra.Command{Use: "serve [--roost DIR PLANT]", Short: "Run a plant, with an API that drives it",
		Args: cobra.MaximumNArgs(1),
		Long: `Run a plant of a roost, and serve an operator API that tells what goes on in it and does what can be done to it,
until SIGINT, SIGTERM or SIGHUP. The plant begins at rest. By default it is free and goes by the computer's clock. With
--driven a parent says the time: by its steps, or by a line that it goes by until the next step.

Without --roost and a plant it waits for one, which the call plant/load brings, and its status has the reason no-plant
until then. The call takes the JSON that "roost plant NAME --json" prints.

A plant that names pods can be worked out by several processes. Start one with --as-pod and no file for each pod, and then the
hall, with the plant and --pod NAME=ADDRESS for each. Without --pod the plant is worked out here, whole.

A device of the plant may be worked out by another program, a machine of tyto or "updraft device", which --link or
--links names. A stepped plant waits for its linked devices at each step, and a free one never waits. "GET plant" says of
each whether it is linked.

It prints one line of JSON on stdout once it serves: api is the URL of the API, and tokenFile the file of its token, or
token the token that was made for this run.`}
	e, fl := &c.endpoint, cmd.Flags()
	c.from.flag(cmd)
	endpointFlags(fl, e)
	fl.BoolVar(&c.driven, "driven", false, "move only by the steps and lines of a parent")
	fl.DurationVar(&c.parentTimeout, "parent-timeout", 10*time.Second,
		"how long a driven plant hears nothing before it says that it has no parent")
	fl.BoolVar(&c.asPod, "as-pod", false, "be a pod, empty until a hall says which. It takes no plant")
	fl.StringToStringVar(&c.pods, "pod", nil,
		"where a pod or hall of the plant is worked out, as `NAME=ADDRESS`, with the address that the pod prints as api. "+
			"It may be given again")
	fl.StringVar(&c.podToken, "pod-token-file", "", "the file of the token that all pods take, mode 0600")
	fl.StringVar(&c.podCA, "pod-ca", "", "the file of the CA that signs the certificates of pods at https addresses, PEM. "+
		"Without it those are trusted that the system trusts")
	fl.DurationVar(&c.podTimeout, "pod-timeout", 5*time.Second, "how long a pod may take to answer before it counts as lost")
	fl.StringArrayVar(&c.links, "link", nil, "a device of the plant that another program has, as `NAMES=ADDRESSES`, "+
		"as 'r1/n{1..8}=http://127.0.0.1:{9443..9450}'. It may be given again")
	fl.StringVar(&c.linkToken, "link-token-file", "", "the file of the token that the devices of --link take, mode 0600")
	fl.StringVar(&c.linkCA, "link-ca", "", "the file of the CA that signs the certificates of the devices of --link at https "+
		"addresses, PEM. Without it those are trusted that the system trusts")
	fl.StringVar(&c.linksFile, "links", "", "a file of links, each with its address, tokenFile and ca")
	fl.DurationVar(&c.linkTimeout, "link-timeout", link.DefaultTimeout,
		"how long a linked device may give no good answer before it counts as lost")
	fl.StringVar(&c.manage, "manage", "", "a file that says which PDUs of the plant answer by Redfish or SNMP, at which "+
		"addresses and to whom")
	fl.StringVar(&c.inventory, "manage-inventory", "", "a file of mode 0600 to write the addresses, certificates and logins "+
		"of the PDUs of --manage to")
	fl.BoolVar(&c.graphql, "graphql", true, "answer questions in GraphQL about what hangs on what")
	cmd.MarkFlagsRequiredTogether("cert", "key")
	cmd.MarkFlagsRequiredTogether("pod", "pod-token-file")
	for _, other := range []string{"pod", "pod-ca", "driven", "link", "links"} {
		cmd.MarkFlagsMutuallyExclusive("as-pod", other)
	}
	cmd.MarkFlagsMutuallyExclusive("as-pod", "roost")
	cmd.MarkFlagsMutuallyExclusive("as-pod", "manage")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if c.asPod && len(args) == 1 || len(args) == 0 && c.from.roost != "" {
			return exitcode.Usagef("it takes --roost and a plant, or neither, and --as-pod takes neither")
		}
		if c.inventory != "" && c.manage == "" {
			return exitcode.Usagef("--manage-inventory is of the PDUs of --manage")
		}
		return serve(cmd.Context(), c, args, cmd.OutOrStdout(), cmd.ErrOrStderr())
	}
	return cmd
}

// endpointFlags are the flags of where and to whom an API answers.
func endpointFlags(fl *pflag.FlagSet, e *endpoint.Config) {
	fl.StringVar(&e.Address, "listen", "127.0.0.1:0", "the address of the API: IP:PORT, or unix:/path for a socket of "+
		"mode 0600. "+
		"Without a certificate IP is of loopback, as the API is in plain text then")
	fl.StringVar(&e.TokenFile, "token-file", "", "the file of the token, mode 0600, which is made if it is not there. "+
		"Without it a token is made for this run")
	fl.StringVar(&e.ReadTokenFile, "read-token-file", "", "a file of tokens that may only read")
	fl.StringVar(&e.Cert, "cert", "", "the file of the certificate of the API, PEM, with those that lead to its root")
	fl.StringVar(&e.Key, "key", "", "the file of the certificate's key, PEM")
	fl.StringVar(&e.ClientCA, "client-ca", "", "the file of the CA that signs the clients' certificates, PEM")
	fl.BoolVar(&e.InsecureFiles, "insecure-files", false,
		"take the files of tokens and keys even if their group or others can read or write them")
}

// open opens the endpoint of an API.
func open(e endpoint.Config) (*endpoint.Server, error) {
	e.Profiles = watch.Profiles()
	server, err := endpoint.Open(e)
	if errors.Is(err, secret.ErrOpen) {
		return nil, fmt.Errorf("%w, or give --insecure-files", err)
	}
	return server, err
}

func serve(ctx context.Context, c serveConfig, names []string, stdout, stderr io.Writer) error {
	program.OutliveReaders()
	if c.parentTimeout <= 0 || c.podTimeout <= 0 || c.linkTimeout <= 0 {
		return exitcode.Usagef("--parent-timeout, --pod-timeout and --link-timeout are more than 0")
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))
	of := host.Config{Base: libclock.Real(), Driven: c.driven, ParentTimeout: c.parentTimeout, PodTimeout: c.podTimeout, Log: log,
		Managed: c.manage != ""}
	run, answer := (func(context.Context))(nil), (func(context.Context, *endpoint.Server) error)(nil)
	var faces *host.Host // whose PDUs --manage serves
	if c.asPod {
		p := host.NewPod(of)
		run, answer = p.Run, func(ctx context.Context, at *endpoint.Server) error { return api.ServePod(ctx, at, p, log) }
	} else {
		h, err := plantOf(ctx, c, of, names)
		if err != nil {
			return err
		}
		faces, run, answer = h, h.Run, func(ctx context.Context, at *endpoint.Server) error {
			return api.Serve(ctx, at, h, log, c.graphql)
		}
	}
	c.endpoint.Log = log
	server, err := open(c.endpoint)
	if err != nil {
		return err
	}
	defer server.Close()
	ctx, cancel := context.WithCancel(ctx)
	if c.manage != "" {
		served, err := managed(ctx, c, faces, log)
		if err != nil {
			cancel()
			return err
		}
		defer func() { cancel(); served() }()
	}
	stepped := make(chan struct{})
	defer func() { cancel(); <-stepped }()
	go func() {
		defer close(stepped)
		run(ctx)
	}()
	json.NewEncoder(stdout).Encode(server.Ready()) //nolint:errcheck,gosec // it serves on without a reader
	return answer(ctx, server)
}

// podCA is what to trust of pods, or nil for what the system trusts.
func podCA(c serveConfig) (*tls.Config, error) {
	if c.podCA == "" {
		return nil, nil
	}
	_, signers, err := tlscert.Read(c.podCA, libclock.Real().Now())
	if err != nil {
		return nil, fmt.Errorf("--pod-ca: %w", err)
	}
	config := &tls.Config{RootCAs: x509.NewCertPool(), MinVersion: tls.VersionTLS12}
	for _, signer := range signers {
		config.RootCAs.AddCert(signer)
	}
	for _, address := range c.pods {
		if strings.HasPrefix(address, "https:") {
			return config, nil
		}
	}
	return nil, errors.New("--pod-ca: no pod has an https address")
}

// plantOf is a host of the plant that names has, or of none.
func plantOf(ctx context.Context, c serveConfig, of host.Config, names []string) (*host.Host, error) {
	links, err := dialLinks(c)
	if err != nil {
		return nil, exitcode.Usage.Of(err)
	}
	of.Links, of.LinkTimeout = links, c.linkTimeout
	name := "no plant"
	if len(names) == 1 {
		name = names[0]
		l, err := c.from.read(name, nil, slices.Sorted(maps.Keys(links))...)
		if err != nil {
			return nil, err
		}
		of.Plant = &l.built.Plant
		of.Filled, of.From = l.filled, l.resolved
	}
	if len(c.pods) > 0 {
		of.Pods = map[string]host.PodServer{}
		token, err := secret.Files{TakeOpen: c.endpoint.InsecureFiles}.Token(c.podToken)
		if err != nil {
			return nil, err
		}
		trusted, err := podCA(c)
		if err != nil {
			return nil, exitcode.Usage.Of(err)
		}
		at := map[string]string{}
		for name, address := range c.pods {
			if other, is := at[address]; is {
				return nil, exitcode.Usagef("--pod: %s and %s have the same address, and a process is one pod", min(name, other),
					max(name, other))
			}
			at[address] = name
			var config *tls.Config
			if strings.HasPrefix(address, "https:") {
				config = trusted
			}
			if of.Pods[name], err = podapi.Dial(address, func() string { return token }, config); err != nil {
				return nil, exitcode.Usage.Of(fmt.Errorf("--pod %s: %w", name, err))
			}
		}
	}
	h, err := host.New(of)
	// A hall that was killed has its pods until they miss it. It may have been this one.
	until := of.Base.Now().Add(c.parentTimeout + 2*time.Second)
	for errors.Is(err, host.ErrTaken) && of.Base.Now().Before(until) {
		of.Log.Warn("waits for a pod", "error", err)
		select {
		case <-of.Base.After(time.Second):
			h, err = host.New(of)
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err != nil {
		return nil, exitcode.Usage.Of(fmt.Errorf("%s: %w", name, err))
	}
	return h, nil
}
