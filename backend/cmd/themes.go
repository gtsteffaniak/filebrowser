package cmd

import (
	"fmt"

	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
)

type ThemesCmd struct {
	Import ThemesImportCmd `cmd:"" name:"import" help:"Import frontend.styling.customThemes from config into SQLite"`
}

type ThemesImportCmd struct {
	DryRun bool `name:"dry-run" help:"Validate and report without writing"`
}

func (c *ThemesImportCmd) Run() error {
	report, err := state.ImportConfiguredThemes(c.DryRun)
	if err != nil {
		return err
	}
	fmt.Printf("theme import dryRun=%v\n", report.DryRun)
	for _, s := range report.Imported {
		fmt.Println("imported:", s)
	}
	for _, s := range report.Skipped {
		fmt.Println("skipped:", s)
	}
	for _, s := range report.Errors {
		fmt.Println("error:", s)
	}
	if len(report.Errors) > 0 {
		return fmt.Errorf("theme import completed with %d error(s)", len(report.Errors))
	}
	return nil
}
