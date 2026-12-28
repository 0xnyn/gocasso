package tfexec

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestAzureSignIn asks for a token as the azurerm provider does (go-azure-sdk,
// ManagedIdentityAuthorizer.Token and claims.ParseClaims), and as others might.
func TestAzureSignIn(t *testing.T) {
	a, err := StartAzureSignIn()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(a.url, "http://127.0.0.1:") {
		t.Fatal(a.url)
	}
	ask := func(method, url string, change func(*http.Request)) (int, string) {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), method, url+"?api-version=2018-02-01&resource=https%3A%2F%2Fgraph.microsoft.com", nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Metadata", "true")
		if change != nil {
			change(r)
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, string(body)
	}
	status, body := ask(http.MethodGet, a.url, nil)
	var answer struct {
		Token   string `json:"access_token"`
		Expires string `json:"expires_in"`
	}
	if err := json.Unmarshal([]byte(body), &answer); err != nil || status != http.StatusOK || answer.Expires != "86400" {
		t.Fatal(status, body, err)
	}
	parts := strings.Split(answer.Token, ".")
	if len(parts) != 3 {
		t.Fatal(answer.Token)
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	var claims map[string]string
	if err == nil {
		err = json.Unmarshal(payload, &claims)
	}
	if err != nil || claims["oid"] != azureID || claims["tid"] != azureID {
		t.Fatal(claims, err)
	}
	other, _, _ := strings.Cut(strings.TrimPrefix(a.url, "http://"), "/")
	for name, status := range map[string]int{
		"no header": first(ask(http.MethodGet, a.url, func(r *http.Request) { r.Header.Del("Metadata") })),
		"post":      first(ask(http.MethodPost, a.url, nil)),
		"rebinding": first(ask(http.MethodGet, a.url, func(r *http.Request) { r.Host = "example.com" })),
		"no secret": first(ask(http.MethodGet, "http://"+other+"/metadata/identity/oauth2/token", nil)),
	} {
		if status != http.StatusNotFound {
			t.Errorf("%s: %d", name, status)
		}
	}
	if err := a.Close(); err != nil {
		t.Error(err)
	}
	if res, err := http.Get(a.url); err == nil { //nolint:noctx // expected to fail
		_ = res.Body.Close()
		t.Error("still there after Close")
	}
}

func first(status int, _ string) int { return status }

func TestAzureBlocks(t *testing.T) {
	a := &AzureSignIn{url: "http://127.0.0.1:1/x/token"}
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	none := func(m string) { t.Error(m) }
	if blocks, err := a.Blocks(dir, none); blocks != "" || err != nil {
		t.Error(blocks, err)
	}
	write("main.tf", `provider "azurerm" {
  features {}
  client_secret = "s"
  skip_provider_registration = false
}
provider "azurerm" {
  alias = "b"
  features {}
}
`)
	lock := func(version string) {
		write(lockFileName, "provider \"registry.terraform.io/hashicorp/aws\" {\n  version = \"6.1.0\"\n}\n\n"+
			"provider \"registry.terraform.io/hashicorp/azurerm\" {\n  version     = \""+version+"\"\n  constraints = \"1.0.0\"\n}\n")
	}
	environ := []string{"PATH=/bin", "ARM_CLIENT_SECRET=x", "AZURE_CONFIG_DIR=y", "TF_VAR_a=ARM_b"}
	for version, want := range map[string]struct {
		has, hasNot []string
		env         []string
	}{
		"5.16.0": {
			[]string{"client_secret = null", "skip_provider_registration = null", `resource_provider_registrations = "none"`, `alias = "b"`},
			[]string{"features", "client_id ="},
			[]string{"PATH=/bin", "TF_VAR_a=ARM_b", "ARM_USE_CLI=false"},
		},
		"4.81.0": {
			[]string{`resource_provider_registrations = "none"`},
			nil,
			[]string{"PATH=/bin", "TF_VAR_a=ARM_b", "ARM_USE_CLI=false", "ARM_PROVIDER_ENHANCED_VALIDATION=false"},
		},
		"3.117.1": {
			[]string{"skip_provider_registration = true"},
			[]string{"resource_provider_registrations", "registration = null"},
			[]string{"PATH=/bin", "TF_VAR_a=ARM_b", "ARM_USE_CLI=false", "ARM_PROVIDER_ENHANCED_VALIDATION=false"},
		},
	} {
		lock(version)
		blocks, err := a.Blocks(dir, none)
		if err != nil || strings.Count(blocks, "provider \"azurerm\"") != 2 {
			t.Errorf("%s: %v\n%s", version, err, blocks)
		}
		for _, s := range want.has {
			if !strings.Contains(blocks, s) {
				t.Errorf("%s: no %q in\n%s", version, s, blocks)
			}
		}
		for _, s := range want.hasNot {
			if strings.Contains(blocks, s) {
				t.Errorf("%s: %q in\n%s", version, s, blocks)
			}
		}
		if env := a.Env(environ, dir); !slices.Equal(env, want.env) {
			t.Errorf("%s: %q", version, env)
		}
	}
	lock("2.99.0")
	if _, err := a.Blocks(dir, none); err == nil {
		t.Error("no error for version 2")
	}
	write("main.tf", "data \"azurerm_client_config\" \"me\" {}\ndata \"azurerm_key_vault\" \"v\" {\n  name = \"x\"\n}\n")
	lock("5.0.0")
	var warnings []string
	blocks, err := a.Blocks(dir, func(m string) { warnings = append(warnings, m) })
	if err != nil || !strings.Contains(blocks, "features {}") {
		t.Error(blocks, err)
	}
	if len(warnings) != 1 || !strings.HasPrefix(warnings[0], "data.azurerm_key_vault.v: this looks up") {
		t.Error(warnings)
	}
}
