package getter

import (
	"net/url"
	"strings"
)

// locate is the function of that name, or with ExactAddresses corrects KW-185: the
// parameters of an address are read one by one, wherever ref is among them, an
// address that starts with git:: is one of git whatever it ends in, and an
// archive keeps the parameters that it was signed with.
func (g *Getter) locate(source string) (kind, location) {
	if !g.ExactAddresses {
		return locate(source)
	}
	address, query, hasQuery := strings.Cut(source, "?")
	forced := strings.HasPrefix(source, "git::")
	if !hasQuery && !forced {
		return locate(source)
	}
	kind, at := locate(address)
	if forced && kind != kindGit {
		kind, at = kindGit, locateGit(address)
	}
	parameters, err := url.ParseQuery(query)
	if err != nil {
		return locate(source) // not the parameters of a URL
	}
	switch kind {
	case kindGit:
		at.ref = parameters.Get("ref")
	case kindArchive:
		// What Terraform itself reads is not for the server.
		for _, own := range []string{"archive", "checksum"} {
			query = withoutParameter(query, own)
		}
		if query != "" {
			at.url += "?" + query
		}
	case kindRegistry:
	}
	return kind, at
}

// withoutParameter takes a parameter out of a query and leaves the rest as it is:
// a signature may be over its exact text.
func withoutParameter(query, name string) string {
	var kept []string
	for part := range strings.SplitSeq(query, "&") {
		if key, _, _ := strings.Cut(part, "="); key != name {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, "&")
}
