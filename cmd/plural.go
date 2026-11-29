package cmd

import "fmt"

// Every count that is printed with a noun goes through these, so that one
// of something is never "1 updates".

// plural picks the wording that goes with count: singular for exactly
// one, pluralForm otherwise (zero included).
func plural[N int | int64](count N, singular, pluralForm string) string {
	if count == 1 {
		return singular
	}
	return pluralForm
}

// quantity renders a count with its noun, given in the singular and
// pluralized with "s": "1 update", "3 updates", "0 updates".
func quantity[N int | int64](count N, singular string) string {
	return fmt.Sprintf("%d %s", count, plural(count, singular, singular+"s"))
}
