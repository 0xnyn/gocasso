package getter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/0xnyn/gocasso/internal/graph"
)

const (
	publicRegistry  = "https://registry.terraform.io/v1/modules/"
	registryTimeout = 10 * time.Second
	// maxResponse is far above any answer of a registry.
	maxResponse = 64 << 20
)

// registry is a server that speaks the module registry protocol.
type registry struct {
	getter *Getter
	base   string // URL of modules.v1, with a slash at the end
	host   string // that the token is for
	token  string
}

// response is an answer without its body, and the body if it was JSON.
type response struct {
	status string
	code   int
	header http.Header
	json   map[string]any
}

// lookUp is _handle_registry_url: where the registry says the module is.
//
// Upstream quirk (KW-186): without a version constraint the result is the default branch
// of the repository and not the latest release. So it is, without a word, for
// constraints that no version meets.
func (g *Getter) lookUp(ctx context.Context, at location, constraint string) (location, error) {
	r := &registry{getter: g, base: publicRegistry}
	address := at.url
	private := graph.CheckForDomain(address)
	if g.ByGrammar {
		private = strings.Count(address, "/") == 3 // host, namespace, name, provider
	}
	if private {
		// Differs from upstream: it forgets to take the host off if the source has
		// a subfolder, and asks for a module that cannot exist.
		host, rest, _ := strings.Cut(address, "/")
		address = strings.TrimLeft(rest, "/")
		if err := r.discover(ctx, host); err != nil {
			return location{}, err
		}
	}
	info, err := r.get(ctx, http.MethodGet, address, true)
	var versions []string
	source := ""
	if err == nil && info.json != nil {
		source, _ = info.json["source"].(string)
		versions = registryVersions(info.json)
	}
	if source == "" {
		found, privateErr := r.download(ctx, address, constraint)
		if privateErr != nil {
			g.warn("Private registry version lookup failed: %v", privateErr)
		}
		if found != "" {
			return found.locate(at.subfolder), nil
		}
		status := "no answer"
		if err != nil {
			status = err.Error()
		} else if info != nil {
			status = info.status
		}
		return location{}, fmt.Errorf("cannot find module %s in the registry %s: %s; check the address, the network and TF_TOKEN_*",
			address, r.base, status)
	}
	at.url = source
	resolved := resolveVersion(constraint, versions)
	if g.Releases {
		resolved = g.release(address, constraint, versions)
	} else if constraint == "" {
		return at, nil
	}
	if resolved != "" {
		info, err := r.get(ctx, http.MethodGet, address+"/"+resolved, true)
		if err != nil || info.json == nil {
			g.warn("Could not resolve version %s, using latest", resolved)
			return at, ctx.Err()
		}
		if tag, _ := info.json["tag"].(string); tag != "" {
			at.ref = tag
			g.log("  Resolved version constraint '%s' to %s (tag: %s)", constraint, resolved, tag)
		}
	}
	return at, nil
}

// discover asks a host where its registry is, and finds the token for it.
//
// The token belongs to the host. Discovery may name another one, and the token
// must not go there, nor over a connection that is not encrypted.
func (r *registry) discover(ctx context.Context, host string) error {
	at := "https://" + host + "/.well-known/terraform.json"
	info, err := r.fetch(ctx, http.MethodGet, at, true)
	if err != nil {
		return fmt.Errorf("find the registry of %s: %w", host, err)
	}
	if info.code >= http.StatusBadRequest || info.json == nil {
		return fmt.Errorf("find the registry of %s: %s: %s, or not JSON", host, at, info.status)
	}
	modules, _ := info.json["modules.v1"].(string)
	if modules == "" {
		return fmt.Errorf("find the registry of %s: %s does not name modules.v1", host, at)
	}
	if strings.HasPrefix(modules, "/") {
		modules = "https://" + host + modules
	}
	r.base = strings.TrimSuffix(modules, "/") + "/"
	r.getter.log("    Registry URL (service discovery): %s", r.base)

	variable := "TF_TOKEN_" + strings.NewReplacer(".", "_", "-", "_").Replace(host)
	token := ""
	if r.getter.Getenv != nil {
		token = r.getter.Getenv(variable)
	}
	target, err := url.Parse(r.base)
	switch {
	case err != nil:
		return fmt.Errorf("find the registry of %s: %w", host, err)
	case token == "":
		r.getter.warn("%s not set; trying anonymous registry access", variable)
	case target.Scheme == "https" && target.Host == host:
		r.host, r.token = host, token
	default:
		r.getter.warn("%s names %s for modules; %s is only sent to https://%s, trying anonymous access",
			host, target.Host, variable, host)
	}
	return nil
}

// downloadURL is what a registry names as the place of a module.
type downloadURL string

// locate turns it into a location.
//
// Differs from upstream: it hands git::https://... to git as it is, which fails.
func (d downloadURL) locate(subfolder string) location {
	if strings.HasPrefix(string(d), "git::") {
		at := locateGit(string(d))
		if subfolder != "" {
			at.subfolder = subfolder
		}
		return at
	}
	return location{url: string(d), subfolder: subfolder}
}

// download finds the URL of a module in registries that have only versions and
// downloads, such as Artifactory. It returns "" if there is none.
func (r *registry) download(ctx context.Context, address, constraint string) (downloadURL, error) {
	info, err := r.get(ctx, http.MethodGet, address+"/versions", true)
	if err != nil {
		return "", err
	}
	if info.code >= http.StatusBadRequest || info.json == nil {
		return "", errors.New(info.status)
	}
	versions := registryVersions(info.json)
	resolved := resolveVersion(constraint, versions)
	if r.getter.Releases {
		resolved = r.getter.release(address, constraint, versions)
	} else if constraint == "" {
		resolved = latest(versions, func(version) bool { return true })
	}
	if resolved == "" {
		return "", nil
	}
	path := address + "/" + resolved + "/download"
	info, err = r.get(ctx, http.MethodHead, path, false)
	if err != nil {
		if info, err = r.get(ctx, http.MethodGet, path, false); err != nil {
			return "", err
		}
	}
	found := info.header.Get("X-Terraform-Get")
	if found == "" {
		found = info.header.Get("Location")
	}
	for _, key := range []string{"download_url", "download"} {
		if found == "" {
			found, _ = info.json[key].(string)
		}
	}
	if found == "" {
		return "", nil
	}
	// Differs from upstream: the URL may be relative, as the protocol allows.
	if strings.HasPrefix(found, "/") || strings.HasPrefix(found, ".") {
		base, err := url.Parse(r.base + path)
		if err != nil {
			return "", err
		}
		relative, err := base.Parse(found)
		if err != nil {
			return "", err
		}
		found = relative.String()
	}
	r.getter.log("  Resolved private registry module '%s' to %s", address, resolved)
	return downloadURL(found), nil
}

// registryVersions finds the versions in an answer: a list of texts or objects,
// or one level down in "modules".
func registryVersions(answer map[string]any) []string {
	list, _ := answer["versions"].([]any)
	if len(list) == 0 {
		modules, _ := answer["modules"].([]any)
		if len(modules) == 0 {
			return nil
		}
		first, _ := modules[0].(map[string]any)
		list, _ = first["versions"].([]any)
	}
	var versions []string
	for _, item := range list {
		if object, ok := item.(map[string]any); ok {
			item = object["version"]
		}
		if v, ok := item.(string); ok && v != "" {
			versions = append(versions, v)
		}
	}
	return versions
}

func (r *registry) get(ctx context.Context, method, path string, redirects bool) (*response, error) {
	return r.fetch(ctx, method, r.base+path, redirects)
}

func (r *registry) fetch(ctx context.Context, method, at string, redirects bool) (*response, error) {
	ctx, cancel := context.WithTimeout(ctx, registryTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, at, nil)
	if err != nil {
		return nil, err
	}
	if r.token != "" && req.URL.Scheme == "https" && req.URL.Host == r.host {
		req.Header.Set("Authorization", "Bearer "+r.token)
	}
	client := *r.getter.httpClient()
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if !redirects {
			return http.ErrUseLastResponse
		}
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if next.URL.Host != via[0].URL.Host || next.URL.Scheme != "https" {
			next.Header.Del("Authorization")
		}
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	result := &response{status: resp.Status, code: resp.StatusCode, header: resp.Header}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(body, &result.json) != nil {
		result.json = nil // not every answer is JSON; callers check
	}
	return result, nil
}
