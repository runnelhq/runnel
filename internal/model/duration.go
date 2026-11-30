package model

import (
	"fmt"
	"strings"
	"time"
)

// Duration is a time span as written in a file, e.g. "30s", "5m", "2h" or "1h30m".
// It keeps the original text; Value parses it. In workflows it may hold ${…} (K2), by
// the rule of the number fields (R5b2): runnel validate checks a fixed value, the start
// of the run one with a variable (see Deferred).
type Duration string

// Deferred reports whether the duration is resolved only when the run starts: it holds
// ${…}. Value does not accept such a text; the workflow engine resolves it first.
func (d Duration) Deferred() bool { return strings.Contains(string(d), "${") }

// Value returns the parsed duration. An empty Duration is 0.
func (d Duration) Value() (time.Duration, error) {
	if d == "" {
		return 0, nil
	}
	v, err := time.ParseDuration(string(d))
	if err != nil {
		return 0, fmt.Errorf("invalid duration %q (examples: 30s, 5m, 2h, 1h30m)", string(d))
	}
	if v < 0 {
		return 0, fmt.Errorf("duration %q must not be negative", string(d))
	}
	return v, nil
}
