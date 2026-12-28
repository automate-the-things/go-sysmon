// Copyright (c) 2026 Jeremy Hahn
// Copyright (c) 2026 Automate The Things, LLC
//
// This file is part of go-sysmon.
//
// go-sysmon is dual-licensed:
//
// 1. GNU Affero General Public License v3.0 (AGPL-3.0)
//    See LICENSE file or visit https://www.gnu.org/licenses/agpl-3.0.html
//
// 2. Commercial License
//    Contact licensing@automatethethings.com for commercial licensing options.

package main

import (
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/jeremyhahn/go-sysmon/pkg/config"
)

// loadServeConfig builds the configuration manager for the serve command.
//
// Flags outrank every other source, but only when actually supplied: a flag
// left at its default must not silently override a value from the config file,
// so only flags the user changed are passed through.
// serveFlagValues are the values of the flags that feed the configuration's
// flag layer. serve has all of them; healthcheck has the listener's.
type serveFlagValues struct {
	addr           string
	intervalMs     int
	tlsCert        string
	tlsKey         string
	trustedProxies []string
}

// serveLoader builds the loader serve reads its configuration through: the
// file at path, the SYSMON_* environment, and the flags cmd was given, in
// that rising order of precedence. healthcheck calls it too, so the address
// it probes is the one serve binds, by construction rather than by copy.
func serveLoader(cmd *cobra.Command, path string, f serveFlagValues) *config.Loader {
	loader := config.NewLoader(path)
	d := config.Defaults()

	// supplied reports whether a flag was actually given. With a cobra command
	// that is exactly what Changed says. Without one -- the serve loop driven
	// directly rather than from the CLI -- there is no flag state to consult, so
	// a value counts as supplied when it differs from the defaults-layer value
	// the flag was registered with.
	//
	// Treating the no-command case as "everything was supplied", which is what
	// it used to do, put the flag defaults into the flag layer: the ONE layer
	// that outranks the config file and the environment. A host whose
	// sysmon.yaml said `addr: ":8081"` would have been bound to the built-in
	// ":8080" instead, with the settings view reporting it as a flag.
	supplied := func(name string, differs bool) bool {
		if cmd == nil {
			return differs
		}
		return cmd.Flags().Changed(name)
	}

	// The second condition is the empty flag: `--addr ""` names no address and
	// `--interval 0` is not a cadence, so neither is worth carrying into the
	// flag layer to be repaired back to the default afterwards.
	//
	// A flag the command does not register is never Changed, so healthcheck,
	// which has no --interval, leaves the interval to the lower layers.
	if supplied("addr", f.addr != d.Server.Addr) && f.addr != "" {
		loader.SetFlag("server.addr", f.addr)
	}
	if supplied("interval", f.intervalMs != d.Server.IntervalMs) && f.intervalMs > 0 {
		loader.SetFlag("server.interval_ms", strconv.Itoa(f.intervalMs))
	}
	if supplied("tls-cert", f.tlsCert != d.Server.TLSCert) && f.tlsCert != "" {
		loader.SetFlag("server.tls_cert", f.tlsCert)
	}
	if supplied("tls-key", f.tlsKey != d.Server.TLSKey) && f.tlsKey != "" {
		loader.SetFlag("server.tls_key", f.tlsKey)
	}
	if supplied("trusted-proxies", len(f.trustedProxies) > 0) && len(f.trustedProxies) > 0 {
		loader.SetFlag("server.trusted_proxies", strings.Join(f.trustedProxies, ","))
	}

	return loader
}

func loadServeConfig(cmd *cobra.Command) (*config.Manager, error) {
	loader := serveLoader(cmd, serveConfigPath, serveFlagValues{
		addr:           serveAddr,
		intervalMs:     serveIntervalMs,
		tlsCert:        serveTLSCert,
		tlsKey:         serveTLSKey,
		trustedProxies: serveTrustedProxies,
	})

	mgr, err := config.NewManager(loader)
	if err != nil {
		return nil, err
	}

	// The local name -- its shape (#37) and its collision with a peer -- is
	// checked here rather than during parsing,
	// because the name depends on this machine (it falls back to the hostname)
	// and configuration loading must not -- the same file has to load the same
	// way wherever it runs. Registered as a validator so a reload that
	// introduces a collision is refused before it is published, leaving the
	// running configuration in place rather than going live and being reported
	// afterwards.
	//
	// The name is taken from the configuration being validated, not from the
	// manager: fleet.local_name is itself reloadable, and during a reload the
	// manager still holds the previous generation, so consulting it would check
	// the incoming peers against the outgoing name.
	mgr.OnValidate(func(c *config.Config) error {
		return c.ValidateLocalName(c.LocalName())
	})
	if err := mgr.Validate(mgr.Current()); err != nil {
		return nil, err
	}

	return mgr, nil
}

// watchReloadSignals reloads the configuration on SIGHUP, the conventional way
// to tell a daemon to re-read its settings. It is the primary reload path
// precisely because it adds no HTTP surface to a service that has no
// authentication of its own.
//
// Settings consumed when the listener bound cannot change in place; they are
// logged as needing a restart rather than being applied silently.
func watchReloadSignals(mgr *config.Manager, done <-chan struct{}, logger *slog.Logger) {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGHUP)

	go func() {
		defer signal.Stop(sigs)
		for {
			select {
			case <-done:
				return
			case <-sigs:
				deferred, err := mgr.Reload()
				// A rejected setting is not a rejected reload: the new
				// configuration is already live for every component that
				// accepted it. Reporting "kept the previous settings" here
				// would send an operator hunting for a change that did happen.
				var applyErr *config.ApplyError
				if err != nil && !errors.As(err, &applyErr) {
					logger.Warn("config: SIGHUP reload failed, keeping previous settings", "error", err)
					continue
				}
				logger.Info("config: reloaded on SIGHUP", "path", mgr.Path())
				if applyErr != nil {
					logger.Warn("config: reload applied, but some settings were rejected",
						"error", applyErr)
				}
				if len(deferred) > 0 {
					logger.Warn("config: these settings need a restart to take effect",
						"settings", deferred)
				}
			}
		}
	}()
}
