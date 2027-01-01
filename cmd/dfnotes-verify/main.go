// dfnotes-verify checks a dfnotes-go case export against an examiner's
// public key file. It is a separate program from dfnotes-go so that someone
// who was handed an export can check it without installing the app, and
// without trusting anything inside the export.
//
// Started with no arguments (a double-click) it asks for the export folder
// and the key file with the system's file pickers. Started with arguments it
// is a command line tool. Either way it only reads: it never changes the
// export, runs anything from it, or uses the network.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dfnotes-go/internal/exportcheck"
	"dfnotes-go/internal/keyfile"
	"dfnotes-go/internal/receipt"
	"dfnotes-go/internal/version"
)

// Exit codes.
const (
	exitVerified    = 0
	exitFailed      = 1
	exitNotVerified = 2
	exitUsage       = 3
)

const usage = `dfnotes-verify %s
Checks a dfnotes-go case export against the examiner's public key file.

Usage:
  dfnotes-verify -key KEYFILE [-key ...] [-receipt FILE ...] [-report FILE] EXPORT_FOLDER
  dfnotes-verify                (no arguments: asks with file pickers)

  EXPORT_FOLDER  the folder the export archive (.7z) was extracted into
  -key FILE      the examiner's public key file (dfnotes-public-key-....json),
                 received separately from the export. Without it nothing can
                 be verified. May be given more than once.
  -receipt FILE  a chain receipt the examiner saved earlier and gave you
                 separately (dfnotes-chain-receipt-....json). The note it names
                 must still be in the export at the same position. May be
                 given more than once.
  -report FILE   also save the report as a text file (not inside the export)
  -version       print the version and stop

Exit status: 0 VERIFIED, 1 FAILED, 2 NOT VERIFIED, 3 could not run.
`

type keyList []string

func (k *keyList) String() string     { return strings.Join(*k, ", ") }
func (k *keyList) Set(v string) error { *k = append(*k, v); return nil }

func main() {
	if len(os.Args) == 1 {
		os.Exit(interactive(os.Stdout, os.Stderr))
	}
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("dfnotes-verify", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var keys keyList
	fs.Var(&keys, "key", "")
	var receipts keyList
	fs.Var(&receipts, "receipt", "")
	reportPath := fs.String("report", "", "")
	showVersion := fs.Bool("version", false, "")
	if err := fs.Parse(args); err != nil {
		fmt.Fprintf(stderr, usage, version.AppVersion)
		if errors.Is(err, flag.ErrHelp) {
			return exitVerified
		}
		return exitUsage
	}
	if *showVersion {
		fmt.Fprintf(stdout, "dfnotes-verify %s\n", version.AppVersion)
		return exitVerified
	}
	if fs.NArg() != 1 {
		fmt.Fprintf(stderr, usage, version.AppVersion)
		return exitUsage
	}
	rep, code, err := check(fs.Arg(0), keys, receipts, *reportPath)
	if err != nil {
		fmt.Fprintf(stderr, "dfnotes-verify: %s\n", err)
		return exitUsage
	}
	fmt.Fprint(stdout, rep.Text())
	return code
}

// check runs the verification and, when asked, saves the report.
func check(exportDir string, keys, receipts []string, reportPath string) (*exportcheck.Report, int, error) {
	if reportPath != "" {
		if err := outsideExport(reportPath, exportDir); err != nil {
			return nil, 0, err
		}
	}
	rep, err := exportcheck.Check(exportcheck.Options{
		ExportDir:    exportDir,
		KeyFiles:     keys,
		ReceiptFiles: receipts,
		Version:      "dfnotes-verify " + version.AppVersion,
		Now:          time.Now(),
	})
	if err != nil {
		return nil, 0, err
	}
	if reportPath != "" {
		if err := os.WriteFile(reportPath, []byte(rep.Text()), 0o644); err != nil {
			return nil, 0, fmt.Errorf("could not save the report: %w", err)
		}
	}
	code := exitFailed
	switch rep.Verdict {
	case exportcheck.Verified:
		code = exitVerified
	case exportcheck.NotVerified:
		code = exitNotVerified
	}
	return rep, code, nil
}

// splitPicked sorts the files chosen in the file picker into key files and
// chain receipts by the format each file names. A file that is neither is
// passed on as a key file, so the report says why it could not be used.
func splitPicked(paths []string) (keys, receipts []string) {
	for _, p := range paths {
		var probe struct {
			Format string `json:"format"`
		}
		if f, err := os.Open(p); err == nil {
			data, _ := io.ReadAll(io.LimitReader(f, receipt.MaxSize))
			f.Close()
			_ = json.Unmarshal(data, &probe)
		}
		if probe.Format == receipt.Format {
			receipts = append(receipts, p)
		} else {
			keys = append(keys, p)
		}
	}
	return keys, receipts
}

// outsideExport refuses a report path inside the export folder. The checker
// never writes into what it is checking.
func outsideExport(reportPath, exportDir string) error {
	report, err := filepath.Abs(reportPath)
	if err != nil {
		return err
	}
	export, err := filepath.Abs(exportDir)
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(export); err == nil {
		export = resolved
	}
	if resolved, err := filepath.EvalSymlinks(filepath.Dir(report)); err == nil {
		report = filepath.Join(resolved, filepath.Base(report))
	}
	rel, err := filepath.Rel(export, report)
	if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("the report cannot be saved inside the export folder; choose another place")
	}
	return nil
}

// summary is the short text for the result dialog.
func summary(rep *exportcheck.Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n%s\n", rep.Verdict, rep.Summary)
	if rep.UsedKey != nil {
		fmt.Fprintf(&b, "\nKey file fingerprint:\n%s\n", keyfile.Display(rep.UsedKey.Fingerprint))
	}
	if rep.ExportKeyFingerprint != "" && (rep.UsedKey == nil || rep.UsedKey.Fingerprint != rep.ExportKeyFingerprint) {
		fmt.Fprintf(&b, "\nKey inside the export:\n%s\n", keyfile.Display(rep.ExportKeyFingerprint))
	}
	if len(rep.MismatchNotes) > 0 {
		b.WriteString("\nCHAIN RECEIPT MISMATCH RECORDED\n")
		for i, n := range rep.MismatchNotes {
			if i == 3 {
				fmt.Fprintf(&b, "(%d more in the full report)\n", len(rep.MismatchNotes)-3)
				break
			}
			fmt.Fprintf(&b, "- %s\n", n)
		}
		b.WriteString("Notes may have been removed before it. See the full report.\n")
	}
	const show = 4
	for i, p := range rep.Problems {
		if i == show {
			fmt.Fprintf(&b, "\n(%d more in the full report)\n", len(rep.Problems)-show)
			break
		}
		if len(p) > 300 {
			p = p[:300] + "..."
		}
		fmt.Fprintf(&b, "\n- %s\n", p)
	}
	if rep.Verdict == exportcheck.Verified {
		b.WriteString("\nA pass has limits. The full report lists what it does not show.\n")
	}
	return b.String()
}
