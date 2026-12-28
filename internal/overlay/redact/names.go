package redact

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// secretName matches the names of attributes that hold secrets whether or not
// the provider marks them, as state_reader.py does in the reference, and some
// it does not list. Names are compared in snake_case.
var secretName = regexp.MustCompile(`password|passwd|passphrase|(^|_)pwd($|_)|secret|token` +
	`|private_?key|api_?key|access_?key|account_?key|auth_?key|master_?key|shared_?key|signing_?key|storage_?key` +
	`|(^|_)(primary|secondary|client|license|encryption)_key($|_raw$|_value$)|key_raw$` +
	`|credential|connection_?string|auth_string|kube_?config|kube_admin_config|htpasswd|(^|_)sas($|_)`)

// scriptNames are the attributes with start-up scripts. They are full of
// secrets, nobody marks them, and they come encoded.
func isScript(name string) bool {
	return slices.Contains([]string{
		"user_data", "user_data_base64", "custom_data", "custom_data_base64", "startup_script",
		"metadata_startup_script", "shutdown_script", "cloud_init", "cloud_config",
	}, name)
}

// snake turns apiKey, API-Key and api.key into api_key.
func snake(name string) string {
	var b strings.Builder
	last := rune('_')
	for _, r := range name {
		switch {
		case unicode.IsUpper(r):
			if unicode.IsLower(last) || unicode.IsDigit(last) {
				b.WriteByte('_')
			}
			b.WriteRune(unicode.ToLower(r))
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
		last = r
	}
	return b.String()
}

// merelyName matches names made only of the words that such names are made of. They
// say what a value is and are never a secret themselves, not even if someone has
// "password" as a password.
var merelyName = regexp.MustCompile(`^(?:(?:db|database|user|username|admin|administrator|master|root|app|client|service|account|auth|login` +
	`|access|private|public|shared|primary|secondary|signing|encryption|storage|license|api|ssh|tls|ssl|aws|azure|google|github|gitlab|slack` +
	`|password|passwd|passphrase|pwd|secret|secrets|token|tokens|key|keys|credential|credentials|connection|string|kube|config|sas` +
	`|id|name|value|data|type|file|path|url|uri|arn|version)(?:_|$))+$`)

func isMerelyName(key string) bool {
	return merelyName.MatchString(strings.Trim(snake(key), "_"))
}

// freeForm matches the names of maps whose keys the user makes up. In others the
// keys are names of attributes.
var freeForm = regexp.MustCompile(`(^|_)(tags|tags_all|labels|annotations|variables|environment|metadata|parameters|app_settings|constant_value)$`)

// attributeName is the form of names in a provider's schema.
var attributeName = regexp.MustCompile(`^[a-z][a-z_]*$`)

// aboutSecret matches names that say something about a secret but hold none:
// password_policy, token_ttl, secret_string_wo_version.
var aboutSecret = regexp.MustCompile(`_(policy|policies|rotation|length|days|hours|minutes|seconds|ttl|validity|validity_units|count|versions?|type|enabled|expiration|expiry)$`)

// SecretName reports whether an attribute of this name is hidden whatever its
// value is marked as.
func SecretName(name string) bool {
	s := snake(name)
	return isScript(s) || secretName.MatchString(s) && !aboutSecret.MatchString(s)
}
