package tfexec

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/source/pyhcl2"
)

// notCovered are providers that sign in when they are first used and for which
// there are no placeholder credentials.
func notCovered() []string { return []string{"azuread", "azapi", "azurestack"} }

// withoutPlaceholders returns those of the module's providers that placeholder
// credentials do not help, from the lock file.
func withoutPlaceholders(dir string) []string {
	inUse := providersInLock(dir)
	return slices.DeleteFunc(notCovered(), func(name string) bool { return !inUse[name] })
}

// notCoveredText is what to do about them.
func notCoveredText(providers []string) string {
	verb := "signs"
	if len(providers) > 1 {
		verb = "sign"
	}
	return "The provider " + strings.Join(providers, " and ") + " " + verb + " in to Microsoft Entra ID itself, and there are no " +
		"placeholder credentials for it. Sign in with `az login` (read-only access is enough), or plan elsewhere and " +
		"draw with --planfile and --graphfile."
}

// credentialErrors are the messages of the AWS, Google and Azure providers when
// there are no usable credentials, or invalid or expired ones. Those of azurerm
// are from its versions 3 to 5; without a subscription it says so before it
// looks for a login.
var credentialErrors = regexp.MustCompile(`(?i)` + strings.Join([]string{
	`No valid credential sources found`,
	`failed to refresh cached credentials`,
	`NoCredentialProviders`,
	`InvalidClientTokenId`,
	`UnrecognizedClientException`,
	`ExpiredToken`,
	`security token included in the request is (invalid|expired)`,
	`failed to get shared config profile`,
	`SSO session.*(expired|invalid)`,
	`error configuring Terraform AWS Provider`,
	`could not find default credentials`,
	`google: could not find default credentials`,
	`Attempted to load application default credentials`,
	`oauth2: cannot fetch token`,
	`could not configure AzureCli Authorizer`,
	`no Authorizer could be configured`,
	`unable to build authorizer for`,
	`could not acquire access token`,
	`obtaining subscription ID`,
	`subscription ID could not be determined`,
	`.subscription_id.? is a required provider property`,
	`Please run 'az login'`,
	`AADSTS\d+`,
}, "|"))

func isCredentialError(output string) bool { return credentialErrors.MatchString(output) }

var dataSourceInError = regexp.MustCompile(
	`with ((?:module\.[\w-]+(?:\[[^\]]*\])?\.)*data\.[\w-]+\.[\w-]+(?:\[[^\]]*\])?)`)

// dataSourcesInError returns the data sources that a failed plan names, sorted.
func dataSourcesInError(output string) []string {
	var found []string
	for _, m := range dataSourceInError.FindAllStringSubmatch(output, -1) {
		found = append(found, m[1])
	}
	slices.Sort(found)
	return slices.Compact(found)
}

// dataSourceHint says which data sources a plan with placeholder credentials
// failed at, or "".
func dataSourceHint(output string) string {
	lookups := dataSourcesInError(output)
	if len(lookups) == 0 {
		return ""
	}
	return "With placeholder credentials, these data sources cannot look up existing resources: " +
		strings.Join(lookups, ", ") + ". Use real credentials (read-only is enough), or plan elsewhere " +
		"and draw with --planfile and --graphfile."
}

const lockFileName = ".terraform.lock.hcl"

var lockedProvider = regexp.MustCompile(`provider\s+"[^"]*/([\w-]+)"`)

// providersInLock returns the short names of the providers in the lock file that
// init has written.
func providersInLock(dir string) map[string]bool {
	found := map[string]bool{}
	data, err := os.ReadFile(filepath.Join(dir, lockFileName)) //nolint:gosec // a file of the module
	if err != nil {
		return found
	}
	for _, m := range lockedProvider.FindAllSubmatch(data, -1) {
		found[string(m[1])] = true
	}
	return found
}

// providerAliases returns the aliases of each provider configured in the root
// module, "" for the default, and whether that configuration assumes a role with
// a web identity.
//
// A file that python-hcl2 cannot read is left out with a warning; if its
// providers matter, the plan says so.
func providerAliases(dir string, warn func(string)) (map[string]map[string]bool, error) {
	files, err := filepath.Glob(filepath.Join(escapeGlob(dir), "*.tf"))
	if err != nil {
		return nil, err
	}
	slices.Sort(files)
	found := map[string]map[string]bool{}
	for _, file := range files {
		// Like glob in Python, which leaves out hidden files.
		if name := filepath.Base(file); strings.HasSuffix(name, "_override.tf") || strings.HasPrefix(name, ".") {
			continue
		}
		data, err := os.ReadFile(file) //nolint:gosec // a file of the module
		if err != nil {
			if !errors.Is(err, fs.ErrPermission) {
				return nil, err
			}
			warn(fmt.Sprintf("cannot read %s for provider blocks: %v", file, err))
			continue
		}
		text := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(string(data))
		parsed, err := pyhcl2.Parse(text)
		if err != nil {
			reason, _, _ := strings.Cut(err.Error(), "\n")
			warn(fmt.Sprintf("cannot read %s for provider blocks: %s", file, reason))
			continue
		}
		blocks := parsed.GetList("provider")
		if blocks == nil {
			continue
		}
		for _, v := range blocks.Items {
			block, _ := v.(*graph.Dict)
			for name, config := range block.All() {
				alias := ""
				c, _ := config.(*graph.Dict)
				if graph.Truthy(c.Get("alias")) {
					alias = graph.PyStr(c.Get("alias"))
				}
				if found[name] == nil {
					found[name] = map[string]bool{}
				}
				found[name][alias] = found[name][alias] || c.Has("assume_role_with_web_identity")
			}
		}
	}
	return found, nil
}

// awsBlock is _aws_block.
//
// Differs from upstream, which overrides the user's roles with blocks whose
// role_arn is null. The AWS provider warns of such an assume_role, saying that
// later versions will refuse it, and version 5 refuses such an
// assume_role_with_web_identity for the lack of a token, so that placeholder
// credentials do not work there at all. A dynamic block for nothing replaces the
// user's as well, and leaves none.
func awsBlock(alias string, webIdentity bool) string {
	lines := []string{`provider "aws" {`}
	if alias != "" {
		lines = append(lines, `  alias                       = "`+alias+`"`)
	}
	lines = append(lines,
		`  access_key                  = "mock"`,
		`  secret_key                  = "mock"`,
		`  profile                     = null`,
		`  shared_config_files         = []`,
		`  shared_credentials_files    = []`,
		`  skip_credentials_validation = true`,
		`  skip_requesting_account_id  = true`,
		`  skip_metadata_api_check     = true`,
		`  skip_region_validation      = true`,
		// Replaces any role in the user's block: assuming one calls AWS STS.
		noBlock("assume_role"))
	if webIdentity {
		// Only here: version 3 of the provider does not know the block.
		lines = append(lines, noBlock("assume_role_with_web_identity"))
	}
	return strings.Join(append(lines, `}`), "\n")
}

// noBlock overrides all blocks of a kind by none.
func noBlock(kind string) string {
	return `  dynamic "` + kind + "\" {\n    for_each = []\n    content {}\n  }"
}

func googleBlock(name, alias string) string {
	lines := []string{`provider "` + name + `" {`}
	if alias != "" {
		lines = append(lines, `  alias        = "`+alias+`"`)
	}
	return strings.Join(append(lines,
		`  credentials  = null`,
		`  access_token = "mock"`,
		`}`), "\n")
}

// mockBlocks is mock_blocks: a provider block with placeholder credentials for
// each configuration of the AWS and Google providers in the root module, for an
// override file.
func mockBlocks(dir string, warn func(string)) (string, error) {
	inUse := providersInLock(dir)
	aliases, err := providerAliases(dir, warn)
	if err != nil {
		return "", err
	}
	var blocks []string
	for _, name := range []string{"aws", "google", "google-beta"} {
		if !inUse[name] && aliases[name] == nil {
			continue
		}
		all := map[string]bool{"": false}
		maps.Copy(all, aliases[name])
		for _, alias := range slices.Sorted(maps.Keys(all)) {
			if name == "aws" {
				blocks = append(blocks, awsBlock(alias, all[alias]))
			} else {
				blocks = append(blocks, googleBlock(name, alias))
			}
		}
	}
	if blocks == nil {
		return "", nil
	}
	return strings.Join(blocks, "\n\n") + "\n", nil
}
