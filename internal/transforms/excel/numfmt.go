package excel

import (
	"fmt"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/format"
)

// excelCode translates a Runnel pattern (ADR 0025) into the number format code of
// Excel: a number pattern like #.##0,00 becomes #,##0.00, a date pattern like
// dd.MM.yyyy HH:mm becomes dd.mm.yyyy hh:mm. Excel shows the separators and the names
// of months and days in the language of the user. What Excel cannot show is an error.
func excelCode(pattern string) (string, error) {
	if format.IsNumberPattern(pattern) {
		grouped, decimals, err := format.NumberPattern(pattern)
		if err != nil {
			return "", err
		}
		code := "0"
		if grouped {
			code = "#,##0"
		}
		if decimals > 0 {
			code += "." + strings.Repeat("0", decimals)
		}
		return code, nil
	}
	parts, err := expr.DateParts(pattern)
	if err != nil {
		return "", fmt.Errorf("%w; for a number format of Excel like 0.0%% use excelFormat", err)
	}
	return dateCode(pattern, parts)
}

// dateLetters are the Excel codes of the date pattern letters; minutes and months are
// both m in Excel, see dateCode.
var dateLetters = map[string]string{
	"yyyy": "yyyy", "yy": "yy",
	"MMMM": "mmmm", "MMM": "mmm", "MM": "mm", "M": "m",
	"dd": "dd", "d": "d", "EEEE": "dddd", "EEE": "ddd",
	"HH": "hh", "hh": "hh", "h": "h",
	"mm": "mm", "m": "m", "ss": "ss", "s": "s",
	"SSS": "000", "a": "AM/PM",
}

// dateCode returns the Excel code of a date pattern, or why Excel cannot show it.
func dateCode(pattern string, parts []expr.DatePart) (string, error) {
	why := clockConflict(parts)
	var b strings.Builder
	prev := "" // letters of the previous part with letters
	for i, p := range parts {
		if why != "" {
			break
		}
		if p.Letters == "" {
			writeLiteral(&b, p.Text)
			continue
		}
		why = partConflict(parts, i, prev)
		b.WriteString(dateLetters[p.Letters])
		prev = p.Letters
	}
	if why != "" {
		return "", fmt.Errorf("date pattern %q: %s; set excelFormat with a number format of Excel instead", pattern, why)
	}
	return b.String(), nil
}

// clockConflict says why Excel cannot show the time zone or the hours of a pattern.
func clockConflict(parts []expr.DatePart) string {
	has := func(letters ...string) bool {
		return slices.ContainsFunc(parts, func(p expr.DatePart) bool { return slices.Contains(letters, p.Letters) })
	}
	switch {
	case has("XXX", "Z"):
		return "Excel has no time zones"
	case has("HH") && has("a"):
		return "Excel shows HH with a as 12-hour time; use hh with a"
	case has("hh", "h") && !has("a"):
		return "Excel shows hh without a as 24-hour time; use HH, or add a"
	}
	return ""
}

// partConflict says why Excel would show part i as something else; prev are the letters
// of the previous part with letters.
func partConflict(parts []expr.DatePart, i int, prev string) string {
	// Excel reads m and mm as minutes after hours or before seconds, else as months.
	minutes := strings.HasPrefix(prev, "h") || strings.HasPrefix(prev, "H") || strings.HasPrefix(next(parts, i), "s")
	switch letters := parts[i].Letters; {
	case (letters == "mm" || letters == "m") && !minutes:
		return "Excel shows minutes only after hours or before seconds"
	case (letters == "MM" || letters == "M") && minutes:
		return "Excel shows a month after hours or before seconds as minutes"
	case letters == "SSS" && (prev != "ss" || i == 0 || parts[i-1].Text != "."):
		return "Excel shows milliseconds only as ss.SSS"
	}
	return ""
}

// writeLiteral writes text between the letters of a pattern as itself.
func writeLiteral(b *strings.Builder, text string) {
	for _, r := range text {
		if !strings.ContainsRune(" .,:/-", r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
}

// next returns the letters of the next part with letters after i.
func next(parts []expr.DatePart, i int) string {
	for _, p := range parts[i+1:] {
		if p.Letters != "" {
			return p.Letters
		}
	}
	return ""
}
