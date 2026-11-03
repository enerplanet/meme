// Copyright (c) 2026 BigGeoData & Spatial AI, Technische Hochschule Deggendorf
// SPDX-License-Identifier: MIT

// Package cli defines the server's command-line interface and resolves its
// configuration. It layers three sources, highest priority first:
//
//  1. CLI flags        (-addr, -work, -exec, -api-key, -cors-origins,
//     -solver-timeout)
//  2. .env file        (ADDR, WORK, EXEC, API_KEY, CORS_ORIGINS,
//     SOLVER_TIMEOUT), optional, via internal/env
//  3. built-in default (:8080, OS temp, dry-run, no auth, no CORS, 10m)
//
// Go's flag package only overwrites a default when a flag is actually passed,
// so seeding each default from the .env value gives exactly that precedence.
//
// -version is not configuration: it asks the caller to print the build
// version and exit, which main does before anything else starts.
package cli

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/enerplanet/meme/internal/env"
)

// Config is the fully-resolved server configuration.
type Config struct {
	Addr          string        // listen address
	Exec          bool          // run real solvers vs. dry-run
	WorkRoot      string        // root dir for emitted files ("" -> OS temp)
	APIKey        string        // required payload api_key ("" -> auth disabled)
	CORSOrigins   []string      // browser origins allowed via CORS (nil -> CORS disabled)
	SolverTimeout time.Duration // per-run solver budget
	EnvFile       string        // .env path that was consulted
	EnvLoaded     bool          // whether that file existed and was read
	ShowVersion   bool          // -version: print the build version and exit
}

// Parse resolves configuration from os.Args, exiting the process on a flag
// error (the conventional flag.ExitOnError behavior).
func Parse() Config {
	cfg, err := ParseArgs(os.Args[1:])
	if err != nil {
		// ParseArgs already wrote the error/usage to stderr.
		os.Exit(2)
	}
	return cfg
}

// ParseArgs resolves configuration from an explicit argument slice. It uses a
// private FlagSet (ContinueOnError) so it's safe to call from tests without
// touching global flag state or exiting the process.
func ParseArgs(args []string) (Config, error) {
	envPath := env.ResolvePath(args)
	vars, loaded := env.Load(envPath)
	get := func(key, fallback string) string {
		if v, ok := vars[key]; ok {
			return v
		}
		return fallback
	}

	// Listen address: an explicit ADDR wins (supports host:port); otherwise a
	// bare PORT is promoted to ":PORT"; otherwise the built-in default. PORT is
	// the unified key shared with docker-compose / the .env files.
	addrDefault := get("ADDR", "")
	if addrDefault == "" {
		if p := get("PORT", ""); p != "" {
			addrDefault = ":" + p
		} else {
			addrDefault = ":8080"
		}
	}

	fs := flag.NewFlagSet("meme", flag.ContinueOnError)
	timeoutDefault := defaultSolverTimeout
	if v := get("SOLVER_TIMEOUT", ""); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return Config{}, report(fs, fmt.Errorf("SOLVER_TIMEOUT %q: not a Go duration such as 30m", v))
		}
		timeoutDefault = d
	}
	envFile := fs.String("env-file", envPath, "optional KEY=VALUE env file (PORT/ADDR, WORK, EXEC); CLI flags override it")
	addr := fs.String("addr", addrDefault, "listen address")
	exec := fs.Bool("exec", env.Bool(get("EXEC", ""), false), "actually run simulators (needs pypsa/calliope/adopt on PATH); default is dry-run")
	workRoot := fs.String("work", get("WORK", ""), "root dir for emitted files (default: OS temp)")
	apiKey := fs.String("api-key", get("API_KEY", ""), "require this api_key in every request payload (default: no authentication)")
	corsOrigins := fs.String("cors-origins", get("CORS_ORIGINS", ""), `comma-separated browser origins allowed via CORS: exact origins, "*", or subdomain wildcards like https://*.example.com (default: CORS disabled)`)
	solverTimeout := fs.Duration("solver-timeout", timeoutDefault, "budget for each solver run, a Go duration such as 30m")
	showVersion := fs.Bool("version", false, "print the build version and exit")

	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}
	if *solverTimeout <= 0 {
		return Config{}, report(fs, fmt.Errorf("solver timeout %s: must be positive", *solverTimeout))
	}
	return Config{
		Addr:          *addr,
		Exec:          *exec,
		WorkRoot:      *workRoot,
		APIKey:        *apiKey,
		CORSOrigins:   splitList(*corsOrigins),
		SolverTimeout: *solverTimeout,
		EnvFile:       *envFile,
		EnvLoaded:     loaded,
		ShowVersion:   *showVersion,
	}, nil
}

// defaultSolverTimeout is the per-run solver budget when neither
// SOLVER_TIMEOUT nor -solver-timeout is set.
const defaultSolverTimeout = 10 * time.Minute

// report writes err to the flag set's output, keeping the contract that
// ParseArgs has already printed any error it returns, and returns err.
func report(fs *flag.FlagSet, err error) error {
	fmt.Fprintln(fs.Output(), err)
	return err
}

// splitList turns a comma-separated value into its trimmed, non-empty
// elements; "" yields nil.
func splitList(s string) []string {
	var out []string
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}
