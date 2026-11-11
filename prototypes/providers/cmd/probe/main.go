package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/grejojoby/mindmax/prototypes/providers"
)

func run(args []string, getenv func(string) string, output io.Writer) int {
	flags := flag.NewFlagSet("provider-probe", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var options providers.Options
	flags.StringVar(&options.Provider, "provider", "", "openrouter, fastrouter, or anthropic")
	flags.StringVar(&options.Model, "model", "", "explicit model ID; auto routing is disabled")
	flags.StringVar(&options.Route, "route", "", "one documented provider routing slug, required for routers")
	flags.StringVar(&options.Version, "anthropic-version", "", "explicit documented API version for Anthropic")
	flags.StringVar(&options.Workspace, "workspace", "", "Anthropic workspace ID when required by the API key")
	flags.BoolVar(&options.Live, "live", false, "send the fixed synthetic prompt; may incur charges")
	flags.BoolVar(&options.Policy.ExternalText, "allow-external-text", false, "explicitly allow sending synthetic text to this connection")
	help := flags.Bool("help", false, "show usage")
	failed := func(err error) int {
		_ = json.NewEncoder(output).Encode(map[string]string{"status": "error", "error": err.Error()})
		return 1
	}
	if flags.Parse(args) != nil || flags.NArg() != 0 {
		return failed(providers.ErrConfig)
	}
	if *help {
		fmt.Fprintln(output, "Provider probe: no network or credential lookup by default. Supply -provider and -model; routers also require -route. Anthropic requires -anthropic-version (2023-06-01 or 2026-10-21); multi-workspace keys also require -workspace. Live execution requires BOTH -live and -allow-external-text. It sends only a fixed synthetic prompt and may incur provider charges. Supported API credential environment variables: MINDMAX_OPENROUTER_API_KEY, MINDMAX_FASTROUTER_API_KEY, MINDMAX_ANTHROPIC_API_KEY. Consumer subscription tokens are unsupported.")
		return 0
	}
	// Validate before looking up secrets. A dry run never consults the environment.
	preflight := options
	preflight.Live = false
	report, err := providers.Probe(context.Background(), preflight)
	if err != nil {
		return failed(err)
	}
	if options.Live {
		if err := options.Policy.Check(providers.Text); err != nil {
			return failed(err)
		}
		keyName := map[string]string{"openrouter": "MINDMAX_OPENROUTER_API_KEY", "fastrouter": "MINDMAX_FASTROUTER_API_KEY", "anthropic": "MINDMAX_ANTHROPIC_API_KEY"}[options.Provider]
		options.APIKey = getenv(keyName)
		report, err = providers.Probe(context.Background(), options)
		if err != nil {
			return failed(err)
		}
	}
	if json.NewEncoder(output).Encode(report) != nil {
		return 1
	}
	return 0
}

func main() { os.Exit(run(os.Args[1:], os.Getenv, os.Stdout)) }
