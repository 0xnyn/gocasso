package getter

import (
	"math/big"
	"slices"
	"strings"
)

type version []*big.Int

// parseVersion reads numbers with dots, and returns nil for anything else, such
// as a pre-release.
func parseVersion(s string) version {
	var v version
	for part := range strings.SplitSeq(s, ".") {
		n, ok := new(big.Int).SetString(strings.TrimSpace(part), 10)
		if !ok {
			return nil
		}
		v = append(v, n)
	}
	return v
}

// compare orders as Python orders tuples: 1.0 comes before 1.0.0.
func (v version) compare(w version) int {
	return slices.CompareFunc(v, w, (*big.Int).Cmp)
}

// resolveVersion is _resolve_version_constraint: the latest of the versions that
// meets all constraints, or "".
//
// Upstream quirk (KW-186): 5.48 is not 5.48.0, and != is unknown, so nothing meets it.
func resolveVersion(constraint string, versions []string) string {
	constraint = strings.TrimSpace(constraint)
	if constraint == "" {
		return ""
	}
	return latest(versions, func(v version) bool {
		for c := range strings.SplitSeq(constraint, ",") {
			if !meets(v, strings.TrimSpace(c)) {
				return false
			}
		}
		return true
	})
}

// latest returns the last of the highest versions that are acceptable.
func latest(versions []string, accept func(version) bool) string {
	best, bestVersion := "", version(nil)
	for _, s := range versions {
		v := parseVersion(s)
		if v != nil && accept(v) && (bestVersion == nil || v.compare(bestVersion) >= 0) {
			best, bestVersion = s, v
		}
	}
	return best
}

func meets(v version, constraint string) bool {
	operator := ""
	for _, o := range []string{"~>", ">=", "<=", ">", "<", "="} {
		if strings.HasPrefix(constraint, o) {
			operator = o
			break
		}
	}
	bound := parseVersion(strings.TrimSpace(constraint[len(operator):]))
	if bound == nil {
		return false
	}
	order := v.compare(bound)
	switch operator {
	case "~>":
		// ~> 1.2 is below 2, ~> 1.2.3 is below 1.3.
		one, zero := big.NewInt(1), new(big.Int)
		limit := version{new(big.Int).Add(bound[0], one), zero, zero}
		if len(bound) > 2 {
			limit = version{bound[0], new(big.Int).Add(bound[1], one), zero}
		}
		return order >= 0 && v.compare(limit) < 0
	case ">=":
		return order >= 0
	case "<=":
		return order <= 0
	case ">":
		return order > 0
	case "<":
		return order < 0
	default:
		return order == 0
	}
}

// release chooses the version of a registry module and corrects KW-186: without a
// constraint the latest release, as Terraform does, and if nothing meets the
// constraint that too, but with a warning.
func (g *Getter) release(module, constraint string, versions []string) string {
	newest := latest(versions, func(version) bool { return true })
	constraint = strings.TrimSpace(constraint)
	if constraint == "" {
		return newest
	}
	found := latest(versions, func(v version) bool {
		for c := range strings.SplitSeq(constraint, ",") {
			if !meetsExactly(v, strings.TrimSpace(c)) {
				return false
			}
		}
		return true
	})
	if found != "" || newest == "" {
		return found
	}
	g.warn("no version of module %s is %s; its code is read from the latest, %s", module, constraint, newest)
	return newest
}

// meetsExactly is meets for versions of any length, where 5.48 is 5.48.0, and
// knows !=.
func meetsExactly(v version, constraint string) bool {
	if other, ok := strings.CutPrefix(constraint, "!="); ok {
		bound := parseVersion(strings.TrimSpace(other))
		return bound != nil && padded(v).compare(padded(bound)) != 0
	}
	operator := strings.TrimRight(constraint[:len(constraint)-len(strings.TrimLeft(constraint, "~<>= "))], " ")
	bound := parseVersion(strings.TrimSpace(strings.TrimLeft(constraint, "~<>= ")))
	if bound == nil {
		return false
	}
	if operator == "~>" {
		return meets(padded(v), constraint)
	}
	texts := make([]string, 0, 3)
	for _, n := range padded(bound) {
		texts = append(texts, n.String())
	}
	return meets(padded(v), operator+strings.Join(texts, "."))
}

// padded adds zeros up to three numbers.
func padded(v version) version {
	v = slices.Clone(v)
	for len(v) < 3 {
		v = append(v, new(big.Int))
	}
	return v
}
