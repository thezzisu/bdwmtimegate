package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/thezzisu/bdwmtimegate/internal/selfupdate"
)

func runUpgrade(args []string) int {
	fs := flag.NewFlagSet("upgrade", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var (
		checkOnly     bool
		force         bool
		jsonOut       bool
		targetVersion string
		baseURL       string
	)
	fs.BoolVar(&checkOnly, "check", false, "Check whether a newer release is available without installing")
	fs.StringVar(&targetVersion, "version", "", "Install a specific release version (e.g. v1.0.0)")
	fs.BoolVar(&force, "force", false, "Reinstall even if the current version already matches")
	fs.BoolVar(&jsonOut, "json", false, "Output result as JSON")
	fs.StringVar(&baseURL, "base-url", envOr("BDWMTIMEGATE_UPDATE_BASE_URL", ""), "Override release repository base URL")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: bdwmtimegate upgrade [flags]")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Upgrade bdwmtimegate in place from GitHub Releases (alias: update).")
		fmt.Fprintln(os.Stderr, "")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "error: unexpected arguments: %v\n", fs.Args())
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	token := os.Getenv("GH_TOKEN")
	if token == "" {
		token = os.Getenv("GITHUB_TOKEN")
	}

	res, err := selfupdate.Run(ctx, selfupdate.Options{
		CurrentVersion: version,
		TargetVersion:  targetVersion,
		CheckOnly:      checkOnly,
		Force:          force,
		BaseURL:        baseURL,
		Token:          token,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(res); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		return 0
	}

	switch {
	case res.Updated:
		fmt.Fprintf(os.Stdout, "Updated bdwmtimegate: %s -> %s (%s)\n", res.CurrentVersion, res.TargetVersion, res.Executable)
	case checkOnly && res.UpdateAvailable:
		fmt.Fprintf(os.Stdout, "Update available: %s -> %s\n", res.CurrentVersion, res.TargetVersion)
	case checkOnly:
		fmt.Fprintf(os.Stdout, "bdwmtimegate is up to date (%s)\n", res.CurrentVersion)
	default:
		fmt.Fprintf(os.Stdout, "bdwmtimegate is already up to date (%s)\n", res.CurrentVersion)
	}
	return 0
}
