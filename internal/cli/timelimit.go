package cli

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"time"
)

// timeLimit is the value of a flag for a length of time. A number alone is in
// minutes, as in GOCASSO_TIMEOUT_MINUTES.
type timeLimit time.Duration

func (t *timeLimit) String() string {
	if *t == 0 {
		return "" // so that the help does not say that the default is 0
	}
	return time.Duration(*t).String()
}

// Type is what the help and the documentation call the kind of value.
func (t *timeLimit) Type() string { return "duration" }

// Set reads the value. pflag puts the flag and the value before the error.
func (t *timeLimit) Set(text string) error {
	text = strings.TrimSpace(text)
	if minutes, err := strconv.ParseFloat(text, 64); err == nil && math.Abs(minutes) < 1e9 {
		*t = timeLimit(minutes * float64(time.Minute))
		return nil
	}
	d, err := time.ParseDuration(text)
	if err != nil {
		return errors.New("not a length of time; write 45m, 90s or 1h30m, or a number of minutes")
	}
	*t = timeLimit(d)
	return nil
}
