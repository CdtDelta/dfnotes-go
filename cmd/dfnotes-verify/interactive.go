package main

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/ncruces/zenity"

	"dfnotes-go/internal/version"
)

const windowTitle = "dfnotes-verify"

// interactive is the double-click path: file pickers in, a result dialog
// out. The full report is also printed, for anyone who started the program
// from a terminal.
func interactive(stdout, stderr io.Writer) int {
	if !zenity.IsAvailable() {
		fmt.Fprintf(stderr, usage, version.AppVersion)
		fmt.Fprintln(stderr, "\nThe file pickers need the zenity program, which is not installed here. Use the command line form above.")
		return exitUsage
	}

	err := zenity.Question(
		"This program checks a dfnotes-go case export against the examiner's public key file.\n\n"+
			"You will be asked for two things:\n"+
			"1. The folder you extracted the export archive into.\n"+
			"2. The examiner's public key file, which you should have received separately from the export. "+
			"If the examiner also gave you a chain receipt file, select it together with the key file.\n\n"+
			"Nothing is changed and nothing is sent anywhere.",
		zenity.Title(windowTitle), zenity.OKLabel("Continue"), zenity.CancelLabel("Quit"), zenity.Width(460))
	if err != nil {
		return dialogExit(err, stderr)
	}

	exportDir, err := zenity.SelectFile(zenity.Title("Choose the extracted export folder"), zenity.Directory())
	if err != nil {
		return dialogExit(err, stderr)
	}

	picked, err := zenity.SelectFileMultiple(
		zenity.Title("Choose the examiner's public key file, and any chain receipt (Cancel if you have none)"),
		zenity.FileFilters{{Name: "dfnotes public key or chain receipt (*.json)", Patterns: []string{"*.json"}}},
	)
	if err != nil && !errors.Is(err, zenity.ErrCanceled) {
		return dialogExit(err, stderr)
	}

	keys, receipts := splitPicked(picked)

	rep, code, err := check(exportDir, keys, receipts, "")
	if err != nil {
		zenity.Error(err.Error(), zenity.Title(windowTitle), zenity.Width(460))
		fmt.Fprintf(stderr, "dfnotes-verify: %s\n", err)
		return exitUsage
	}
	fmt.Fprint(stdout, rep.Text())

	// No icon is set on any dialog: zenity 4 refuses the icon option that
	// zenity 3 takes, and the verdict is the first word of the text and in
	// the title.
	err = zenity.Question(summary(rep),
		zenity.Title(windowTitle+": "+rep.Verdict), zenity.OKLabel("Save full report..."), zenity.CancelLabel("Close"),
		zenity.Width(520))
	if err != nil {
		return code
	}
	for {
		name := "dfnotes-verify-report-" + time.Now().UTC().Format("20060102T150405Z") + ".txt"
		path, err := zenity.SelectFileSave(zenity.Title("Save the report"), zenity.Filename(name), zenity.ConfirmOverwrite())
		if err != nil {
			return code
		}
		if _, _, err := check(exportDir, keys, receipts, path); err != nil {
			zenity.Error(err.Error(), zenity.Title(windowTitle), zenity.Width(460))
			continue
		}
		zenity.Info("Report saved to:\n"+path, zenity.Title(windowTitle), zenity.Width(460))
		return code
	}
}

func dialogExit(err error, stderr io.Writer) int {
	if !errors.Is(err, zenity.ErrCanceled) {
		fmt.Fprintf(stderr, "dfnotes-verify: %s\n", err)
	}
	return exitUsage
}
