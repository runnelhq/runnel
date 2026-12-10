package cli

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/xlsx"
)

// TestLibreOffice (W36, W38, W39, W43, W64) opens the files of the example pipelines in
// LibreOffice Calc as a spreadsheet program would and compares what it reads: the CSV files
// with the separator and the language of the file (en-US for ",", de-DE for ";"), the
// workbook of excel.output, a workbook made in LibreOffice and read by Runnel, and a
// workbook whose sheet excel.output replaces with ifExists: sheet. LibreOffice saves each
// file as .xlsx; the golden file lists its cells with their types. It replaces Excel only in
// part: what Excel itself shows stays in the TESTPLAN.
//
// RUNNEL_TEST_LIBREOFFICE is the program (e.g. soffice); the test job of
// .github/workflows/ci.yml installs LibreOffice on Linux and sets
// RUNNEL_TEST_LIBREOFFICE_REQUIRED=1, so there a missing program fails the test.
func TestLibreOffice(t *testing.T) {
	soffice := os.Getenv("RUNNEL_TEST_LIBREOFFICE")
	if soffice == "" {
		if os.Getenv("RUNNEL_TEST_LIBREOFFICE_REQUIRED") != "" {
			t.Fatal("RUNNEL_TEST_LIBREOFFICE is missing in the CI")
		}
		t.Skip("RUNNEL_TEST_LIBREOFFICE is not set (the program of LibreOffice, e.g. soffice)")
	}
	golden, err := filepath.Abs(filepath.Join("testdata", "libreoffice.golden"))
	if err != nil {
		t.Fatal(err)
	}
	fods, err := filepath.Abs(filepath.Join("testdata", "libreoffice"))
	if err != nil {
		t.Fatal(err)
	}
	chdirRepoRoot(t)
	project := filepath.Join(t.TempDir(), "pipelines")
	if err := os.CopyFS(project, os.DirFS(filepath.Join("examples", "pipelines"))); err != nil {
		t.Fatal(err)
	}
	// The cover workbook, made in LibreOffice, and a pipeline that replaces its sheet
	// Bestellungen with the orders of sales/orders.xlsx.
	lo := newLibreOffice(t, soffice)
	lo.convert("xlsx", "", project, filepath.Join(fods, "cover.fods"))
	writeFile(t, filepath.Join(project, "pipelines", "cover.pipeline.yaml"), coverPipeline)

	for _, args := range [][]string{
		{"pipelines/orders.pipeline.yaml"},
		{"--param", "BATCH=42", "pipelines/customers.pipeline.yaml"},
		{"pipelines/daily.pipeline.yaml"},
		{"pipelines/excel-orders.pipeline.yaml"},
		{"pipelines/cover.pipeline.yaml"},
	} {
		args[len(args)-1] = filepath.Join(project, args[len(args)-1])
		if code, out, errOut := run(t, append([]string{"run"}, args...)...); code != 0 {
			t.Fatalf("%v: exit code %d:\n%s%s", args, code, out, errOut)
		}
	}

	out := filepath.Join(t.TempDir(), "calc")
	in := func(name string) string { return filepath.Join(project, "out", name) }
	// Comma, decimal point: as Excel with English settings; semicolon, decimal comma and
	// dd.MM.yyyy: as Excel with German settings. 76: UTF-8, 1: from the first line.
	lo.convert("xlsx", "CSV:44,34,76,1,,1033", out, in("orders-export.csv"), in("customers-crm.csv"))
	lo.convert("xlsx", "CSV:59,34,76,1,,1031", out, in("customers-rejected.csv"), in("orders-per-day.csv"), in("excel-orders.csv"))
	lo.convert("xlsx", "", out, in("excel-orders.xlsx"), filepath.Join(project, "cover.xlsx"), filepath.Join(fods, "own.fods"))

	var b strings.Builder
	for _, name := range []string{"orders-export", "customers-crm", "customers-rejected", "orders-per-day", "excel-orders", "cover", "own"} {
		dumpWorkbook(t, &b, filepath.Join(out, name+".xlsx"))
	}
	compareGoldenFile(t, golden, b.String())
}

// coverPipeline writes the orders of the example into the sheet Bestellungen of the cover
// workbook made in LibreOffice; the cover sheet with its formulas stays.
const coverPipeline = `kind: Pipeline
apiVersion: runnel/v1
transforms:
  - id: read
    type: excel.input
    with:
      path: sales/orders.xlsx
      sheet: Bestellungen
      range: A3
      emptyRows: stop
      fields:
        - { name: Nr, type: int }
        - { name: Kunde }
        - { name: Betrag, type: decimal }
  - id: write
    type: excel.output
    with:
      path: cover.xlsx
      sheet: Bestellungen
      ifExists: sheet
  - id: rejected
    type: csv.output
    with:
      path: out/cover-rejected.csv
links:
  - { from: read, to: write }
  - { from: read, to: rejected, type: error }
`

// libreOffice runs LibreOffice without a window, with its own profile, so that it does not
// depend on (or change) the settings of the user.
type libreOffice struct {
	t       *testing.T
	program string
	profile string
}

// newLibreOffice prepares a profile in which LibreOffice calculates the formulas of every
// workbook it opens. Excel calculates them because excel.output sets fullCalcOnLoad
// (TestOutputIfExists in internal/transforms/excel); LibreOffice by default shows the values
// stored in the file.
func newLibreOffice(t *testing.T, program string) *libreOffice {
	t.Helper()
	profile := t.TempDir()
	settings := `<?xml version="1.0" encoding="UTF-8"?>
<oor:items xmlns:oor="http://openoffice.org/2001/registry" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
<item oor:path="/org.openoffice.Office.Calc/Formula/Load"><prop oor:name="OOXMLRecalcMode" oor:op="fuse"><value>0</value></prop></item>
<item oor:path="/org.openoffice.Office.Calc/Formula/Load"><prop oor:name="ODFRecalcMode" oor:op="fuse"><value>0</value></prop></item>
</oor:items>
`
	if err := os.MkdirAll(filepath.Join(profile, "user"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(profile, "user", "registrymodifications.xcu"), settings)
	return &libreOffice{t: t, program: program, profile: profile}
}

// convert saves files in the format to (e.g. xlsx) into dir; filter is the import filter
// with its options, empty for the default of the file type.
func (lo *libreOffice) convert(to, filter, dir string, files ...string) {
	lo.t.Helper()
	args := []string{"-env:UserInstallation=" + (&url.URL{Scheme: "file", Path: filepath.ToSlash(lo.profile)}).String(),
		"--headless", "--norestore", "--convert-to", to, "--outdir", dir}
	if filter != "" {
		args = append(args, "--infilter="+filter)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, lo.program, append(args, files...)...).CombinedOutput()
	if err != nil {
		lo.t.Fatalf("LibreOffice: %v\n%s", err, out)
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), filepath.Ext(f)) + "." + to
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			lo.t.Fatalf("LibreOffice did not save %s:\n%s", name, out)
		}
	}
}

// dumpWorkbook writes the cells of all sheets of a workbook with their types, one line each.
func dumpWorkbook(t *testing.T, w *strings.Builder, path string) {
	t.Helper()
	book, err := xlsx.Open(path)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	defer func() { _ = book.Close() }()
	fmt.Fprintf(w, "== %s\n", filepath.Base(path))
	for _, sheet := range book.Sheets() {
		rows, err := book.Rows(sheet)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			num, cells := rows.Row()
			for _, c := range cells {
				fmt.Fprintf(w, "%s!%s%d %s\n", sheet.Name, xlsx.ColumnName(c.Col), num, cellText(c))
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		_ = rows.Close()
	}
}

// cellText names the type and the value of a cell.
func cellText(c xlsx.Cell) string {
	switch v := c.Value.(type) {
	case nil:
		if c.Error != "" {
			return "error " + c.Error
		}
		return "formula without value"
	case string:
		return fmt.Sprintf("string %q", v)
	case int64:
		return fmt.Sprintf("int %d", v)
	case decimal.Decimal:
		return "decimal " + v.String()
	case bool:
		return fmt.Sprintf("bool %t", v)
	case record.Date:
		return "date " + v.String()
	case time.Time:
		return "datetime " + v.Format(time.DateTime)
	}
	return fmt.Sprintf("%T %v", c.Value, c.Value)
}
