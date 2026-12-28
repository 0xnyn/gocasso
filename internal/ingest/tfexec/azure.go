package tfexec

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/source/pyhcl2"
)

// AzureSignIn is a sign-in for the azurerm provider that gives out placeholder
// tokens, so that Azure code can be planned without an account. The reference
// has none (upstream's issue #307).
//
// The provider asks for one token when it starts, to read its own identity from
// it. It can take that from a managed identity, whose address is a setting and
// may be plain HTTP. So this server is one on the loopback interface, at a
// random port and path, for the time of a run. project/spikes/S10-azure-mock-signin.md
// has what the provider calls, and why the setting metadata_host is not used.
//
// Its tokens are not signed and hold only zeros: no service accepts them.
type AzureSignIn struct {
	server *http.Server
	url    string
	done   chan error
}

// azureID stands for the tenant, the subscription and the identity.
const azureID = "00000000-0000-0000-0000-000000000000"

// StartAzureSignIn starts the server. Close it after the plan.
func StartAzureSignIn() (*AzureSignIn, error) {
	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("start a sign-in for placeholder credentials: %w", err)
	}
	path := "/" + hex.EncodeToString(secret) + "/token"
	host := listener.Addr().String()
	a := &AzureSignIn{url: "http://" + host + path, done: make(chan error, 1)}
	a.server = &http.Server{Handler: azureTokens(host, path), ReadHeaderTimeout: 5 * time.Second}
	go func() { a.done <- a.server.Serve(listener) }()
	return a, nil
}

// Close stops the server.
func (a *AzureSignIn) Close() error {
	err := a.server.Close()
	if served := <-a.done; !errors.Is(served, http.ErrServerClosed) {
		err = errors.Join(err, served)
	}
	return err
}

// mockProviders returns the provider blocks with placeholder credentials for the
// code in a folder in which init has run, and the sign-in that those for Azure
// name; it is nil if the code does not use azurerm. The caller closes it.
func mockProviders(dir string, warn func(string)) (string, *AzureSignIn, error) {
	blocks, err := mockBlocks(dir, warn)
	if err != nil || azureVersion(dir) == 0 {
		return blocks, nil, err
	}
	a, err := StartAzureSignIn()
	if err != nil {
		return "", nil, err
	}
	azure, err := a.Blocks(dir, warn)
	if err != nil {
		return "", nil, errors.Join(err, a.Close())
	}
	if blocks != "" {
		blocks += "\n"
	}
	return blocks + azure, a, nil
}

// azureTokens answers like the token endpoint of a managed identity. A web page
// in the user's browser cannot ask it: it does not know the path, and cannot set
// the header or another host.
func azureTokens(host, path string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Host != host || r.Header.Get("Metadata") != "true" ||
			subtle.ConstantTimeCompare([]byte(r.URL.Path), []byte(path)) != 1 {
			http.NotFound(w, r)
			return
		}
		body, err := json.Marshal(map[string]string{
			"access_token": azureToken(), "token_type": "Bearer", "expires_in": "86400",
			"client_id": azureID, "resource": r.URL.Query().Get("resource"),
		})
		if err != nil {
			http.Error(w, "", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	})
}

// azureToken returns a token with what the provider reads: without the object ID
// it would ask Microsoft Graph for it.
func azureToken() string {
	part := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	return part(`{"alg":"none","typ":"JWT"}`) + "." +
		part(`{"oid":"`+azureID+`","tid":"`+azureID+`","appid":"`+azureID+`"}`) + "." + part("placeholder")
}

// azureLogin are the settings of the provider's other ways to sign in, and those
// that make it call Azure when it starts. They are cleared where the code has
// them. Not every version has all of them, so they cannot be set always.
func azureLogin() []string {
	return []string{
		"ado_pipeline_service_connection_id", "auxiliary_tenant_ids", "client_certificate", "client_certificate_password",
		"client_certificate_path", "client_id", "client_id_file_path", "client_secret", "client_secret_file_path",
		"environment", "metadata_host", "msi_api_version", "oidc_request_token", "oidc_request_url", "oidc_token",
		"oidc_token_file_path", "resource_providers_to_register", "skip_provider_registration",
		"use_aks_workload_identity", "use_oidc",
	}
}

// Blocks returns the provider blocks for an override file in a folder in which
// init has run: one for each configuration of azurerm in the root module. It is
// empty if the module does not use the provider. warn must not be nil.
func (a *AzureSignIn) Blocks(dir string, warn func(string)) (string, error) {
	major := azureVersion(dir)
	if major == 0 {
		return "", nil
	}
	if major < 3 {
		return "", fmt.Errorf("placeholder credentials need version 3 or later of the azurerm provider, and the code uses %d: "+
			"sign in with `az login`, or plan elsewhere and draw with --planfile and --graphfile", major)
	}
	configs, lookups, err := azureConfigs(dir, warn)
	if err != nil {
		return "", err
	}
	if len(lookups) > 0 {
		warn(strings.Join(lookups, ", ") + ": this looks up something in Azure, which fails with placeholder credentials, and the " +
			"provider can go on trying until the time limit (--timeout)")
	}
	if configs[""] == nil {
		configs[""] = map[string]bool{}
	}
	var blocks []string
	for _, alias := range slices.Sorted(maps.Keys(configs)) {
		blocks = append(blocks, a.block(alias, major, configs[alias]))
	}
	return strings.Join(blocks, "\n\n") + "\n", nil
}

func (a *AzureSignIn) block(alias string, major int, has map[string]bool) string {
	lines := []string{`provider "azurerm" {`}
	set := func(name, value string) { lines = append(lines, "  "+name+" = "+value) }
	if alias != "" {
		set("alias", quoteHCL(alias))
	}
	if !has["features"] { // required; in an override it would replace the user's
		lines = append(lines, "  features {}")
	}
	set("subscription_id", quoteHCL(azureID))
	set("tenant_id", quoteHCL(azureID))
	set("use_cli", "false")
	set("use_msi", "true")
	set("msi_endpoint", quoteHCL(a.url))
	for _, name := range azureLogin() {
		if has[name] && (name != "skip_provider_registration" || major > 3) {
			set(name, "null")
		}
	}
	if major == 3 {
		set("skip_provider_registration", "true")
	} else {
		set("resource_provider_registrations", `"none"`)
	}
	return strings.Join(append(lines, "}"), "\n")
}

// Env returns the environment for the plan: without the user's settings for
// Azure, which the provider reads as well. Other providers for Azure must not
// use the login of the Azure CLI either.
func (a *AzureSignIn) Env(environ []string, dir string) []string {
	env := newEnvironment(environ)
	env.removeFunc(func(key string) bool { return strings.HasPrefix(key, "ARM_") || strings.HasPrefix(key, "AZURE_") })
	env.set("ARM_USE_CLI", "false")
	if major := azureVersion(dir); major == 3 || major == 4 {
		// Else these list all resource providers of the subscription. Version 5
		// does not by itself, and refuses the variable.
		env.set("ARM_PROVIDER_ENHANCED_VALIDATION", "false")
	}
	return env.list()
}

var lockedAzure = regexp.MustCompile(`(?s)provider\s+"[^"]*/hashicorp/azurerm"\s*\{[^}]*?\bversion\s*=\s*"(\d+)\.`)

// azureVersion returns the major version of azurerm in the lock file, or 0.
func azureVersion(dir string) int {
	data, err := os.ReadFile(filepath.Join(dir, lockFileName)) //nolint:gosec // a file of the module
	if err != nil {
		return 0
	}
	m := lockedAzure.FindSubmatch(data)
	if m == nil {
		return 0
	}
	major, err := strconv.Atoi(string(m[1]))
	if err != nil {
		return 0
	}
	return major
}

// azureConfigs returns the names of the settings in each azurerm block of the
// root module, by alias, and the data sources there that ask Azure. Like [providerAliases], it leaves out files that cannot
// be read, with a warning.
func azureConfigs(dir string, warn func(string)) (found map[string]map[string]bool, lookups []string, err error) {
	files, err := filepath.Glob(filepath.Join(escapeGlob(dir), "*.tf"))
	if err != nil {
		return nil, nil, err
	}
	found = map[string]map[string]bool{}
	for _, file := range files {
		if strings.HasSuffix(file, "_override.tf") {
			continue
		}
		data, err := os.ReadFile(file) //nolint:gosec // a file of the module
		if err != nil {
			return nil, nil, err
		}
		parsed, err := pyhcl2.Parse(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(string(data)))
		if err != nil {
			reason, _, _ := strings.Cut(err.Error(), "\n")
			warn(fmt.Sprintf("cannot read %s for provider blocks: %s", file, reason))
			continue
		}
		if data := parsed.GetList("data"); data != nil {
			for _, v := range data.Items {
				block, _ := v.(*graph.Dict)
				for kind := range block.All() {
					// azurerm_client_config only repeats what the token says.
					if !strings.HasPrefix(kind, "azurerm_") || kind == "azurerm_client_config" {
						continue
					}
					for name := range block.GetDict(kind).All() {
						lookups = append(lookups, "data."+kind+"."+name)
					}
				}
			}
		}
		blocks := parsed.GetList("provider")
		if blocks == nil {
			continue
		}
		for _, v := range blocks.Items {
			block, _ := v.(*graph.Dict)
			config := block.GetDict("azurerm")
			if config == nil {
				continue
			}
			alias, _ := config.GetStr("alias")
			if found[alias] == nil {
				found[alias] = map[string]bool{}
			}
			for name := range config.All() {
				found[alias][name] = true
			}
		}
	}
	return found, lookups, nil
}
