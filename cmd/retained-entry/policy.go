package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type policy struct {
	Profiles    map[string]profile `json:"profiles"`
	Application *appPolicy         `json:"application,omitempty"`
	PauseFile   string             `json:"pauseFile,omitempty"`
}

type profile struct {
	Checks []check `json:"checks"`
}

type check struct {
	Kind     string `json:"kind"`
	URL      string `json:"url,omitempty"`
	Status   int    `json:"status,omitempty"`
	Address  string `json:"address,omitempty"`
	Database string `json:"database,omitempty"`
}

type databaseNames struct {
	Acquisition  string `json:"acquisition"`
	ProductAgent string `json:"productAgent"`
	ImageAgent   string `json:"imageAgent"`
	Commercial   string `json:"commercial"`
}

type appPolicy struct {
	Databases                 databaseNames `json:"databases"`
	ConfigFile                string        `json:"configFile"`
	DatabasePort              int           `json:"databasePort"`
	IdentityIssuer            string        `json:"identityIssuer"`
	TemporalAddress           string        `json:"temporalAddress"`
	TemporalNamespace         string        `json:"temporalNamespace"`
	FXNamespace               string        `json:"fxNamespace"`
	RetainedInvocationsSHA256 string        `json:"retainedInvocationsSHA256,omitempty"`
}

var label = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

func decodePolicy(input io.Reader) (*policy, error) {
	data, err := io.ReadAll(io.LimitReader(input, 128*1024+1))
	if err != nil || len(data) > 128*1024 {
		return nil, errors.New("startup policy cannot be read or exceeds its size limit")
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	var p policy
	if err := decoder.Decode(&p); err != nil {
		return nil, errors.New("startup policy JSON is invalid")
	}
	if decoder.Decode(new(any)) != io.EOF {
		return nil, errors.New("startup policy must contain one JSON object")
	}
	if err := p.validate(); err != nil {
		return nil, err
	}
	return &p, nil
}

func readPolicy(path string) (*policy, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("startup policy is not a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("cannot open the startup policy")
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("startup policy is not a regular file")
	}
	return decodePolicy(f)
}

func (p policy) validate() error {
	if len(p.Profiles) == 0 || len(p.Profiles) > 32 ||
		(p.PauseFile != "" && (!filepath.IsAbs(p.PauseFile) || filepath.Clean(p.PauseFile) != p.PauseFile)) {
		return errors.New("startup policy needs bounded profiles and an absolute pause path")
	}
	if p.Application != nil {
		a := p.Application
		if !filepath.IsAbs(a.ConfigFile) || filepath.Clean(a.ConfigFile) != a.ConfigFile ||
			a.DatabasePort < 1 || a.DatabasePort > 65535 || !localSocket(a.TemporalAddress) ||
			!label.MatchString(a.TemporalNamespace) || !label.MatchString(a.FXNamespace) ||
			a.TemporalNamespace == a.FXNamespace ||
			(a.RetainedInvocationsSHA256 != "" && !sha256Hex.MatchString(a.RetainedInvocationsSHA256)) {
			return errors.New("invalid application database, Temporal namespace, or retained invocation proof")
		}
		for _, database := range []string{a.Databases.Acquisition, a.Databases.ProductAgent, a.Databases.ImageAgent, a.Databases.Commercial} {
			if !label.MatchString(database) {
				return errors.New("application guard requires explicit database names")
			}
		}
		if !validIssuer(a.IdentityIssuer) {
			return errors.New("application guard requires an HTTPS OIDC issuer")
		}
	}

	hasIdle := false
	for name, profile := range p.Profiles {
		if !label.MatchString(name) || len(profile.Checks) == 0 || len(profile.Checks) > 32 {
			return errors.New("every profile needs a valid name and at least one bounded readiness check")
		}
		hasOIDC := false
		for i, c := range profile.Checks {
			switch c.Kind {
			case "http":
				if !validHealthURL(c.URL) || !validHealthStatus(c.Status) || c.Address != "" || c.Database != "" {
					return fmt.Errorf("%s has an invalid HTTP readiness check", name)
				}
			case "postgres":
				if !localSocket(c.Address) || !label.MatchString(c.Database) || c.URL != "" || c.Status != 0 {
					return fmt.Errorf("%s has an invalid PostgreSQL readiness check", name)
				}
			case "oidc":
				if p.Application == nil || c.URL != "" || c.Status != 0 || c.Address != "" || c.Database != "" {
					return fmt.Errorf("%s requires the configured HTTPS issuer for OIDC readiness", name)
				}
				hasOIDC = true
			case "idle":
				if !hasOIDC || p.Application == nil || i != len(profile.Checks)-1 || c.URL != "" || c.Status != 0 || c.Address != "" || c.Database != "" {
					return fmt.Errorf("%s must check the configured HTTPS issuer before the final read-only workload check", name)
				}
				hasIdle = true
			default:
				return fmt.Errorf("%s has an unknown readiness check kind", name)
			}
		}
	}
	if p.Application != nil && !hasIdle {
		return errors.New("application operator policy must include a read-only workload check")
	}
	return nil
}

const backendExecutable = "/usr/local/bin/current-application"

func (p policy) validateCommand(profileName, executable string, command []string) error {
	checks := p.Profiles[profileName].Checks
	guarded := checks[len(checks)-1].Kind == "idle"
	if !guarded && filepath.Base(executable) != "current-application" && filepath.Base(command[0]) != "current-application" {
		return nil
	}
	if !guarded || p.Application == nil || executable != backendExecutable ||
		len(command) != 3 || command[0] != backendExecutable ||
		command[1] != "-config" || command[2] != p.Application.ConfigFile {
		return errors.New("current-application requires its guarded profile and the exact checked -config")
	}
	return nil
}

func validHealthURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") &&
		u.Hostname() != "" && u.User == nil && u.Fragment == "" && !u.ForceQuery && u.RawQuery == ""
}

func validIssuer(raw string) bool {
	if !validHealthURL(raw) || strings.HasSuffix(raw, "/") {
		return false
	}
	u, _ := url.Parse(raw)
	return u.Scheme == "https"
}

func validHealthStatus(code int) bool {
	return code >= 200 && code < 300 || code == 401 || code == 403
}

func localSocket(addr string) bool {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.IsLoopback() {
		return false
	}
	n, err := strconv.Atoi(port)
	return err == nil && n > 0 && n <= 65535
}
