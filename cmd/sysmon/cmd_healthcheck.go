package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/spf13/cobra"

	"github.com/jeremyhahn/go-sysmon/pkg/config"
)

// defaultHealthcheckTimeout bounds one probe. Short against the image's 5s
// HEALTHCHECK timeout, so the probe reports its own reason before Docker
// kills it and reports none.
const defaultHealthcheckTimeout = 3 * time.Second

func init() {
	rootCmd.AddCommand(newHealthcheckCmd())
}

// newHealthcheckCmd builds the healthcheck command. A constructor rather than
// a package variable, so each test runs a command with fresh flag state.
func newHealthcheckCmd() *cobra.Command {
	d := config.Defaults()
	var (
		path    string
		flags   serveFlagValues
		timeout time.Duration
	)
	cmd := &cobra.Command{
		Use:   "healthcheck",
		Short: "Probe /readyz where serve listens; exit 0 only when it answers 200",
		Long: "Resolve the listen address the way serve does -- flags, SYSMON_SERVER_* " +
			"environment, config file, defaults -- and request /readyz there. A wildcard " +
			"or empty host is probed on loopback; with a TLS certificate configured the " +
			"probe uses https without verifying it. Exits non-zero, with one line naming " +
			"the URL and the reason, on anything but a 200.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return healthcheck(cmd.Context(), serveLoader(cmd, path, flags), timeout)
		},
	}
	// The same names and defaults as serve's, so a HEALTHCHECK override can
	// repeat serve's --addr word for word.
	cmd.Flags().StringVar(&flags.addr, "addr", d.Server.Addr, "HTTP listen address serve was given")
	cmd.Flags().StringVar(&flags.tlsCert, "tls-cert", d.Server.TLSCert, "Certificate serve was given; probes over HTTPS")
	cmd.Flags().StringVar(&flags.tlsKey, "tls-key", d.Server.TLSKey, "Private key serve was given")
	cmd.Flags().StringVar(&path, "config", config.DefaultPath,
		"Path to the YAML configuration file; missing is not an error")
	cmd.Flags().DurationVar(&timeout, "timeout", defaultHealthcheckTimeout, "Give up on the probe after this long")
	return cmd
}

// healthcheck loads the configuration through loader and probes /readyz at
// its listen address. It only loads: no validation beyond the loader's own,
// no local-name check, nothing started.
func healthcheck(ctx context.Context, loader *config.Loader, timeout time.Duration) error {
	cfg, _, err := loader.Load()
	if err != nil {
		return fmt.Errorf("healthcheck: %w", err)
	}
	useTLS := serveTLSConfig(cfg) != nil
	target, err := probeURL(cfg.Server.Addr, useTLS)
	if err != nil {
		return fmt.Errorf("healthcheck: listen address %q: %w", cfg.Server.Addr, err)
	}
	if err := probeReady(ctx, target, timeout); err != nil {
		return fmt.Errorf("healthcheck %s: %w", target, err)
	}
	return nil
}

// probeURL is the /readyz URL for a listen address. A listener bound to every
// interface -- an empty host, 0.0.0.0, :: -- is reached on the loopback
// address of the same family.
func probeURL(addr string, useTLS bool) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", err
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
		if ip != nil && ip.To4() == nil {
			host = "::1"
		}
	}
	scheme := "http"
	if useTLS {
		scheme = "https"
	}
	return scheme + "://" + net.JoinHostPort(host, port) + "/readyz", nil
}

// probeReady requests target once and succeeds only on a 200 whose body arrived.
func probeReady(ctx context.Context, target string, timeout time.Duration) error {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	client := &http.Client{
		Transport: &http.Transport{
			// The probe dials the address this host's own server is bound to,
			// as selfRequest does: the question is whether it answers, not who
			// it is, and the deployed certificate is routinely self-signed or
			// issued for a name that is not the bind address.
			// #nosec G402 -- probe of our own listener; identity is not the question
			TLSClientConfig:   &tls.Config{InsecureSkipVerify: true},
			DisableKeepAlives: true,
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		// The caller names the URL; the client's error would name it again.
		var ue *url.Error
		if errors.As(err, &ue) {
			return ue.Err
		}
		return err
	}
	_, readErr := io.Copy(io.Discard, resp.Body)
	if err := errors.Join(readErr, resp.Body.Close()); err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	return nil
}
