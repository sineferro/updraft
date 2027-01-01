// SPDX-License-Identifier: Apache-2.0

package command

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/sineferro/libhootl/api/endpoint"
	"github.com/sineferro/libhootl/cli/exitcode"
	"github.com/sineferro/libhootl/cli/program"
	libclock "github.com/sineferro/libhootl/clock"
	"github.com/sineferro/libhootl/files/secret"
	"github.com/spf13/cobra"

	"github.com/sineferro/updraft/internal/api"
	"github.com/sineferro/updraft/internal/host"
)

type serveConfig struct {
	from          source
	endpoint      endpoint.Config
	driven        bool
	graphql       bool
	parentTimeout time.Duration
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

It prints one line of JSON on stdout once it serves: api is the URL of the API, and tokenFile the file of its token, or
token the token that was made for this run.`}
	e, fl := &c.endpoint, cmd.Flags()
	c.from.flag(cmd)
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
	fl.BoolVar(&c.driven, "driven", false, "move only by the steps and lines of a parent")
	fl.DurationVar(&c.parentTimeout, "parent-timeout", 10*time.Second,
		"how long a driven plant hears nothing before it says that it has no parent")
	fl.BoolVar(&c.graphql, "graphql", true, "answer questions in GraphQL about what hangs on what")
	cmd.MarkFlagsRequiredTogether("cert", "key")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 && c.from.roost != "" {
			return exitcode.Usagef("it takes --roost and a plant, or neither")
		}
		return serve(cmd.Context(), c, args, cmd.OutOrStdout(), cmd.ErrOrStderr())
	}
	return cmd
}

func serve(ctx context.Context, c serveConfig, names []string, stdout, stderr io.Writer) error {
	program.OutliveReaders()
	if c.parentTimeout <= 0 {
		return exitcode.Usagef("--parent-timeout is more than 0")
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))
	of := host.Config{Base: libclock.Real(), Driven: c.driven, ParentTimeout: c.parentTimeout, Log: log}
	h, err := plantOf(c, of, names)
	if err != nil {
		return err
	}
	c.endpoint.Log = log
	server, err := endpoint.Open(c.endpoint)
	if errors.Is(err, secret.ErrOpen) {
		return fmt.Errorf("%w, or give --insecure-files", err)
	} else if err != nil {
		return err
	}
	defer server.Close()
	ctx, cancel := context.WithCancel(ctx)
	stepped := make(chan struct{})
	defer func() { cancel(); <-stepped }()
	go func() {
		defer close(stepped)
		h.Run(ctx)
	}()
	json.NewEncoder(stdout).Encode(server.Ready()) //nolint:errcheck,gosec // it serves on without a reader
	return api.Serve(ctx, server, h, log, c.graphql)
}

// plantOf is a host of the plant that names has, or of none.
func plantOf(c serveConfig, of host.Config, names []string) (*host.Host, error) {
	name := "no plant"
	if len(names) == 1 {
		name = names[0]
		l, err := c.from.read(name, nil)
		if err != nil {
			return nil, err
		}
		of.Plant = &l.built.Plant
		of.Filled = l.filled
	}
	h, err := host.New(of)
	if err != nil {
		return nil, exitcode.Usage.Of(fmt.Errorf("%s: %w", name, err))
	}
	return h, nil
}
