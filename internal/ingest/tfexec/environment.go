package tfexec

import (
	"runtime"
	"slices"
	"strings"
)

// environment is an environment for a child process, in order. The keys are spelled
// as they came, also on Windows: Terraform takes the name of a variable from
// TF_VAR_name. The values are under the folded key.
type environment struct {
	keys   []string
	values map[string]string
}

func newEnvironment(environ []string) *environment {
	e := &environment{values: map[string]string{}}
	for _, entry := range environ {
		// Windows has entries like "=C:=C:\dir".
		if i := strings.IndexByte(entry[min(1, len(entry)):], '='); i >= 0 {
			e.set(entry[:i+1], entry[i+2:])
		}
	}
	return e
}

func fold(key string) string { return foldOn(runtime.GOOS, key) }

// foldOn returns the form in which names of variables are compared: those of
// Windows, such as Path, are the same in any case.
func foldOn(system, key string) string {
	if system == "windows" {
		return strings.ToUpper(key)
	}
	return key
}

func (e *environment) get(key string) string { return e.values[fold(key)] }

func (e *environment) has(key string) bool {
	_, ok := e.values[fold(key)]
	return ok
}

func (e *environment) set(key, value string) {
	if !e.has(key) {
		e.keys = append(e.keys, key)
	}
	e.values[fold(key)] = value
}

// removeFunc removes the variables whose folded name matches.
func (e *environment) removeFunc(match func(key string) bool) {
	e.keys = slices.DeleteFunc(e.keys, func(key string) bool {
		if key = fold(key); match(key) {
			delete(e.values, key)
			return true
		}
		return false
	})
}

func (e *environment) clone() *environment {
	c := &environment{keys: slices.Clone(e.keys), values: map[string]string{}}
	for k, v := range e.values {
		c.values[k] = v
	}
	return c
}

func (e *environment) list() []string {
	out := make([]string, 0, len(e.keys))
	for _, k := range e.keys {
		out = append(out, k+"="+e.values[fold(k)])
	}
	return out
}

// forEngine is _tf_env: the user's environment, TF_VAR_ and TF_CLI_ARGS_
// variables included, changed so that the engine asks nothing.
//
// Differs from upstream: a TF_WORKSPACE of the user is dropped, since with it
// "workspace select" fails and --workspace decides anyway; and so is TF_LOG,
// whose output would hide the errors, unless keepLog is set.
func (e *environment) forEngine(dataDir string, keepLog bool) *environment {
	c := e.clone()
	c.removeFunc(func(key string) bool {
		return key == "TF_WORKSPACE" || key == "TF_DATA_DIR" || !keepLog && strings.HasPrefix(key, "TF_LOG")
	})
	c.set("TF_INPUT", "false")
	c.set("TF_IN_AUTOMATION", "1")
	c.set("CHECKPOINT_DISABLE", "1")
	if dataDir != "" {
		c.set("TF_DATA_DIR", dataDir)
	}
	return c
}

// withMockCredentials is mock_env: without the user's credentials, so that they
// cannot be used, and with a region for code that names none.
func (e *environment) withMockCredentials() *environment {
	c := e.clone()
	c.removeFunc(func(key string) bool {
		for _, prefix := range []string{"AWS_PROFILE", "AWS_ACCESS_KEY", "AWS_SECRET", "AWS_SESSION"} {
			if strings.HasPrefix(key, prefix) {
				return true
			}
		}
		return key == "GOOGLE_APPLICATION_CREDENTIALS" || key == "GOOGLE_CREDENTIALS"
	})
	if !c.has("AWS_REGION") {
		region := "us-east-1"
		if c.has("AWS_DEFAULT_REGION") {
			region = c.get("AWS_DEFAULT_REGION")
		}
		c.set("AWS_REGION", region)
	}
	return c
}
