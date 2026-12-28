package awshandlers

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/enrich/steps/handlers"
	"github.com/0xnyn/gocasso/internal/graph"
)

// addSuffix is _add_suffix: a name that ends in a letter gets the letter's place
// in the alphabet as its copy number.
func addSuffix(s string) string {
	last, _ := utf8.DecodeLastRuneInString(s)
	if s == "" || !unicode.IsLetter(last) {
		return s
	}
	return fmt.Sprintf("%s~%d", s, unicode.ToLower(last)-'a'+1)
}

// generateAZNodeName names the zone box of a subnet: by its zone's id, else its
// zone's name, else, if neither is known, its own copy number, else its region.
//
// Upstream quirk (KW-135): a zone id gives no copy number and a zone name does, and a
// region that ends in a letter gets one as if it were a zone.
func generateAZNodeName(subnet string, meta *graph.Dict) string {
	known := func(key string) (string, bool) {
		v := meta.Get(key)
		text := graph.PyStr(v)
		return text, graph.Truthy(v) && text != "True"
	}
	name := func(zone string) string {
		return strings.ReplaceAll("aws_az.availability_zone_"+zone, "-", "_")
	}
	if id, ok := known("availability_zone_id"); ok {
		return name(id)
	}
	if zone, ok := known("availability_zone"); ok {
		return addSuffix(name(zone))
	}
	if n := subnetCopyNumber(subnet); n != 0 {
		return fmt.Sprintf("aws_az.availability_zone_%d~%d", n, n)
	}
	region := meta.Get("region")
	if !graph.Truthy(region) {
		return "aws_az.availability_zone_unknown"
	}
	return addSuffix(name(graph.PyStr(region)))
}

var (
	copyAtEnd  = regexp.MustCompile(`~(\p{Nd}+)\n?\z`)
	indexAtEnd = regexp.MustCompile(`\[(\p{Nd}+)\]\n?\z`)
)

// subnetCopyNumber is _subnet_copy_number: the number of a copy ~N, or one more
// than a count index, or 0.
func subnetCopyNumber(subnet string) int {
	number := func(m []string) int {
		n, ok := handlers.ParseDigits(m[1])
		if !ok {
			handlers.Raise("copy number of %s is out of range", subnet)
		}
		return n
	}
	if m := copyAtEnd.FindStringSubmatch(subnet); m != nil {
		return number(m)
	}
	if m := indexAtEnd.FindStringSubmatch(subnet); m != nil {
		return number(m) + 1
	}
	return 0
}
