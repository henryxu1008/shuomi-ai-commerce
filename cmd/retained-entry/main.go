// Wait for the configured private dependencies, then replace this process
// with the service's original entrypoint. Docker owns the restart policy.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgproto3"
)

var probeClient = &http.Client{
	Timeout:       3 * time.Second,
	Transport:     &http.Transport{DialContext: dialPrivate},
	CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
}

func dialPrivate(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, errors.New("invalid local readiness address")
	}
	var ips []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		ips = []netip.Addr{ip}
	} else {
		ips, err = net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, errors.New("local readiness name lookup failed")
		}
	}
	// Refuse mixed public/private answers, then dial a verified address
	// directly. TLS still authenticates the configured hostname.
	for _, ip := range ips {
		ip = ip.Unmap()
		if !(ip.IsLoopback() || ip.IsPrivate()) {
			return nil, errors.New("readiness probes require a private or loopback address")
		}
	}
	d := net.Dialer{Timeout: 2 * time.Second}
	for _, ip := range ips {
		conn, err := d.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
		if err == nil {
			return conn, nil
		}
	}
	return nil, errors.New("local readiness endpoint is unavailable")
}

func wait(ctx context.Context, interval time.Duration, run func(context.Context) error) error {
	var last error
	nextLog := time.Time{}
	for ctx.Err() == nil {
		last = run(ctx)
		if ctx.Err() != nil {
			break
		}
		if last == nil {
			return nil
		}
		if time.Now().After(nextLog) {
			log.Printf("Waiting for %v", last)
			nextLog = time.Now().Add(15 * time.Second)
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
		timer.Stop()
	}
	return fmt.Errorf("readiness deadline: %w (last check: %v)", ctx.Err(), last)
}

func healthResponse(ctx context.Context, addr string, want int) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return nil, errors.New("invalid readiness endpoint")
	}
	resp, err := probeClient.Do(req)
	if err != nil {
		return nil, errors.New("health endpoint unavailable")
	}
	if resp.StatusCode != want {
		resp.Body.Close()
		return nil, fmt.Errorf("health returned HTTP %d, expected %d", resp.StatusCode, want)
	}
	return resp, nil
}

func checkHTTP(ctx context.Context, addr string, want int) error {
	resp, err := healthResponse(ctx, addr, want)
	if err == nil {
		resp.Body.Close()
	}
	return err
}

func verifyOIDC(ctx context.Context, issuer string) error {
	resp, err := healthResponse(ctx, issuer+"/.well-known/openid-configuration", 200)
	if err != nil {
		return fmt.Errorf("OIDC discovery: %w", err)
	}
	defer resp.Body.Close()
	var metadata struct {
		Issuer string `json:"issuer"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&metadata); err != nil || metadata.Issuer != issuer {
		return errors.New("OIDC issuer does not match the startup policy")
	}
	return nil
}

func postgresReady(ctx context.Context, address, database string) error {
	conn, err := dialPrivate(ctx, "tcp", address)
	if err != nil {
		return errors.New("PostgreSQL is not accepting sessions")
	}
	defer conn.Close()
	deadline := time.Now().Add(3 * time.Second)
	if limit, ok := ctx.Deadline(); ok && limit.Before(deadline) {
		deadline = limit
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return errors.New("PostgreSQL startup deadline is unavailable")
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	fr := pgproto3.NewFrontend(conn, conn)
	fr.Send(&pgproto3.StartupMessage{ProtocolVersion: 196608, Parameters: map[string]string{
		"user": "postgres", "database": database, "application_name": "retained-readiness",
	}})
	if fr.Flush() != nil {
		return errors.New("PostgreSQL startup exchange failed")
	}
	message, err := fr.Receive()
	if err == nil {
		switch message.(type) {
		case *pgproto3.AuthenticationOk, *pgproto3.AuthenticationSASL, *pgproto3.AuthenticationMD5Password, *pgproto3.AuthenticationCleartextPassword:
			return nil
		}
	}
	return errors.New("PostgreSQL did not accept the startup exchange")
}

func checkProfile(ctx context.Context, p *policy, profileName string) error {
	if p.PauseFile != "" {
		if _, err := os.Lstat(p.PauseFile); !os.IsNotExist(err) {
			return errors.New("instance startup is paused")
		}
	}
	for i, c := range p.Profiles[profileName].Checks {
		var err error
		switch c.Kind {
		case "http":
			err = checkHTTP(ctx, c.URL, c.Status)
		case "postgres":
			err = postgresReady(ctx, c.Address, c.Database)
		case "oidc":
			err = verifyOIDC(ctx, p.Application.IdentityIssuer)
		case "idle":
			err = p.Application.checkWorkload(ctx)
		}
		if err != nil {
			return fmt.Errorf("%s check %d (%s): %w", profileName, i+1, c.Kind, err)
		}
	}
	return nil
}

// Non-nil only for a separately built read-only, non-serving isolation probe.
var isolatedColdPrerequisites func([]string) error

func main() {
	if isolatedColdPrerequisites != nil {
		if err := isolatedColdPrerequisites(os.Args[1:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	config := flag.String("config", "", "read-only instance startup policy")
	profileName := flag.String("profile", "", "profile in the policy")
	verify := flag.Bool("check", false, "check without starting the application")
	flag.Parse()
	p, err := readPolicy(*config)
	if err != nil {
		log.Fatal(err)
	}
	if _, ok := p.Profiles[*profileName]; !ok {
		log.Fatal("unknown startup profile")
	}
	command := flag.Args()
	if *verify && len(command) > 0 || !*verify && len(command) == 0 {
		log.Fatal("supply the original command, or use -check without a command")
	}
	var bin string
	if !*verify {
		bin, err = exec.LookPath(command[0])
		if err != nil || !filepath.IsAbs(bin) {
			log.Fatal("original service executable is unavailable")
		}
		resolved, err := filepath.EvalSymlinks(bin)
		if err != nil {
			log.Fatal("cannot resolve the original service executable")
		}
		if err := p.validateCommand(*profileName, resolved, command); err != nil {
			log.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	err = wait(ctx, 3*time.Second, func(ctx context.Context) error {
		attempt, end := context.WithTimeout(ctx, 30*time.Second)
		defer end()
		if err := checkProfile(attempt, p, *profileName); err != nil {
			return err
		}
		return attempt.Err()
	})
	cancel()
	if err != nil {
		log.Fatal(err)
	}
	if *verify {
		return
	}
	if err := syscall.Exec(bin, command, os.Environ()); err != nil {
		log.Fatal("cannot execute the original service process")
	}
}
