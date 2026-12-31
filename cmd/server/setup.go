package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	apihttp "portlyn/internal/http"
	"portlyn/internal/setup"
)

func runSetupSubcommand(command string, args []string) error {
	ctx := context.Background()
	switch command {
	case "export":
		return runExport(ctx, args)
	case "apply":
		return runApply(ctx, args)
	default:
		return runImport(ctx, args)
	}
}

// parseMixed also accepts flags behind the names of files.
func parseMixed(flags *flag.FlagSet, args []string) ([]string, error) {
	var names []string
	for {
		if err := flags.Parse(args); err != nil {
			return nil, err
		}
		if flags.NArg() == 0 {
			return names, nil
		}
		names, args = append(names, flags.Arg(0)), flags.Args()[1:]
	}
}

func remoteFlags(flags *flag.FlagSet) (address, token *string) {
	return flags.String("url", os.Getenv("PORTLYN_URL"), "address of the dashboard of another hub"),
		flags.String("token", os.Getenv("PORTLYN_TOKEN"), "API token with the role admin")
}

func runExport(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("export", flag.ContinueOnError)
	output := flags.String("output", "", "file to write instead of the screen")
	address, token := remoteFlags(flags)
	names, err := parseMixed(flags, args)
	if err != nil {
		return err
	}
	if len(names) > 0 {
		return errors.New("usage: portlyn export [--output FILE] [--url URL --token TOKEN]")
	}
	hub, done, err := openHub(ctx, *address, *token)
	if err != nil {
		return err
	}
	data, err := hub.export(ctx)
	done()
	if err != nil {
		return err
	}
	return writeSetup(*output, data)
}

func runApply(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("apply", flag.ContinueOnError)
	dryRun := flags.Bool("dry-run", false, "only show what would change")
	prune := flags.Bool("prune", false, "delete what is missing in the sections of the file")
	address, token := remoteFlags(flags)
	names, err := parseMixed(flags, args)
	if err != nil {
		return err
	}
	if len(names) != 1 {
		return errors.New("usage: portlyn apply [--dry-run] [--prune] [--url URL --token TOKEN] FILE_OR_FOLDER")
	}
	file, err := readSetup(names[0])
	if err != nil {
		return err
	}
	if err := file.Resolve(); err != nil {
		return err
	}
	hub, done, err := openHub(ctx, *address, *token)
	if err != nil {
		return err
	}
	result, err := hub.apply(ctx, file, apihttp.SetupOptions{DryRun: *dryRun, Prune: *prune})
	done()
	if err != nil {
		return fmt.Errorf("nothing was changed\n  %s", strings.ReplaceAll(err.Error(), "\n", "\n  "))
	}
	printSetupResult(os.Stdout, result, *dryRun)
	return nil
}

func readSetup(name string) (*setup.File, error) {
	if name != "-" {
		return setup.Load(name)
	}
	data, err := io.ReadAll(io.LimitReader(os.Stdin, setup.MaxBytes+1))
	if err != nil {
		return nil, err
	}
	return setup.Parse(data)
}

func printSetupResult(w io.Writer, result *apihttp.SetupResult, dryRun bool) {
	settings := false
	for _, change := range result.Changes {
		words := change.Words()
		if change.Section == setup.Settings && settings {
			_, words, _ = strings.Cut(words, "\n")
		}
		settings = change.Section == setup.Settings
		fmt.Fprint(w, words)
	}
	for _, note := range result.Notes {
		fmt.Fprintln(w, "note:", note)
	}
	count := "1 change"
	if len(result.Changes) != 1 {
		count = fmt.Sprintf("%d changes", len(result.Changes))
	}
	switch {
	case len(result.Changes) == 0:
		fmt.Fprintln(w, "nothing to change")
	case dryRun:
		fmt.Fprintln(w, count+", not applied")
	default:
		fmt.Fprintln(w, count+" applied")
	}
}

func runImport(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("import", flag.ContinueOnError)
	output := flags.String("output", "", "file to write instead of the screen")
	names, err := parseMixed(flags, args)
	if err != nil {
		return err
	}
	if len(names) != 2 || (names[0] != "pangolin" && names[0] != "npm") {
		return errors.New("usage: portlyn import pangolin BLUEPRINT.yaml | npm database.sqlite [--output FILE]")
	}
	var result *setup.Import
	if names[0] == "npm" {
		result, err = setup.FromNginxProxyManager(ctx, names[1])
	} else {
		var data []byte
		if data, err = os.ReadFile(names[1]); err == nil {
			result, err = setup.FromPangolin(data)
		}
	}
	if err != nil {
		return err
	}
	data, err := result.File.Encode(apihttp.SetupFieldOrder)
	if err != nil {
		return err
	}
	if err := writeSetup(*output, data); err != nil {
		return err
	}
	if len(result.LeftOut) > 0 {
		fmt.Fprintln(os.Stderr, "not taken over:")
		for _, line := range result.LeftOut {
			fmt.Fprintln(os.Stderr, "  "+line)
		}
	}
	return nil
}

func writeSetup(output string, data []byte) error {
	if output == "" {
		_, err := os.Stdout.Write(data)
		return err
	}
	return os.WriteFile(output, data, 0o600)
}

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

func decodeResult(data []byte) (*apihttp.SetupResult, error) {
	var out apihttp.SetupResult
	return &out, json.Unmarshal(data, &out)
}
