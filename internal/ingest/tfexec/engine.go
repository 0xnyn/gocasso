package tfexec

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Engine is a Terraform-compatible program.
type Engine struct {
	Name string // "terraform" or "tofu", for messages
	Path string // absolute path of the program
}

// EngineError means that there is no usable engine.
type EngineError struct {
	Message string
	Err     error
}

func (e *EngineError) Error() string { return e.Message }
func (e *EngineError) Unwrap() error { return e.Err }

// ErrEngineNotFound means that the engine is not in the PATH.
var ErrEngineNotFound = errors.New("not found in PATH")

// Select is set_tf_binary and the part of check_dependencies about the engine.
// choice is the value of --engine: auto, terraform or tofu, in any case. If it
// is empty, GOCASSO_ENGINE counts, and then TERRAVISION_ENGINE. With auto,
// terraform is preferred to tofu.
//
// environ is the environment, as from os.Environ; its PATH is searched.
func Select(choice string, environ []string) (Engine, error) {
	env := newEnvironment(environ)
	for _, name := range []string{"GOCASSO_ENGINE", "TERRAVISION_ENGINE"} {
		if choice == "" {
			choice = env.get(name)
		}
	}
	names := []string{}
	switch choice = strings.ToLower(choice); choice {
	case "", "auto":
		names = append(names, "terraform", "tofu")
	case "terraform", "tofu":
		names = append(names, choice)
	default:
		return Engine{}, &EngineError{fmt.Sprintf("engine %q is not one of auto, terraform, tofu", choice), nil}
	}
	for _, name := range names {
		if path := lookPath(name, env); path != "" {
			return Engine{name, path}, nil
		}
	}
	return Engine{}, missingEngine(names[0])
}

// SelectFor is [Select] for the root module in a folder. With auto, one that has
// .tofu files is planned with OpenTofu, because Terraform does not read them; that
// OpenTofu is not there is then an error, as is a choice of Terraform for a folder
// in which it would find no code at all.
func SelectFor(dir, choice string, environ []string) (Engine, error) {
	engine, err := Select(choice, environ)
	tofu, other := tofuFiles(dir)
	if tofu == "" {
		return engine, err
	}
	env := newEnvironment(environ)
	if choice = cmp.Or(choice, env.get("GOCASSO_ENGINE"), env.get("TERRAVISION_ENGINE"), "auto"); !strings.EqualFold(choice, "auto") {
		if err == nil && engine.Name == "terraform" && !other {
			return Engine{}, &EngineError{fmt.Sprintf("%s has only .tofu files, such as %s, which Terraform cannot read; "+
				"use --engine tofu", dir, tofu), nil}
		}
		return engine, err
	}
	path := lookPath("tofu", env)
	if path == "" {
		return Engine{}, &EngineError{fmt.Sprintf("%s has .tofu files, such as %s, which Terraform cannot read, and 'tofu' is %v. "+
			"Install OpenTofu: https://opentofu.org/docs/intro/install/", dir, tofu, ErrEngineNotFound) +
			map[bool]string{true: ". To plan only the other files, use --engine terraform", false: ""}[other], ErrEngineNotFound}
	}
	return Engine{"tofu", path}, nil
}

// tofuFiles returns the first file of OpenTofu's own in a folder, or "", and
// whether there are files that Terraform reads too.
func tofuFiles(dir string) (tofu string, other bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false // whoever reads the code will say so
	}
	for _, e := range entries {
		name := e.Name()
		switch {
		case strings.HasPrefix(name, "."), e.IsDir():
		case strings.HasSuffix(name, ".tofu"), strings.HasSuffix(name, ".tofu.json"):
			tofu = cmp.Or(tofu, name)
		case strings.HasSuffix(name, ".tf"), strings.HasSuffix(name, ".tf.json"):
			other = true
		}
	}
	return tofu, other
}

func missingEngine(name string) error {
	install := "# Install Terraform: https://developer.hashicorp.com/terraform/install"
	if name == "tofu" {
		install = "# Install OpenTofu: https://opentofu.org/docs/intro/install/"
	} else if runtime.GOOS == "darwin" {
		install = "brew tap hashicorp/tap\n    brew install hashicorp/terraform"
	}
	return &EngineError{fmt.Sprintf("'%s' %v.\n  Terraform is required but not installed.\n\n"+
		"  Install the missing dependency:\n\n    %s", name, ErrEngineNotFound, install), ErrEngineNotFound}
}

// lookPath is exec.LookPath for the PATH of an environment. A relative entry is
// skipped, so that no program in the user's source can take the engine's place.
func lookPath(name string, env *environment) string {
	windows := runtime.GOOS == "windows"
	names := []string{name}
	if windows {
		names = windowsPrograms(name, env.get("PATHEXT"))
	}
	return lookIn(filepath.SplitList(env.get("PATH")), names, windows)
}

// lookIn returns the first program that has one of the names, in the order of
// the folders and then of the names. Windows has no permission to run a file:
// there the name says that it is a program.
func lookIn(dirs, names []string, windows bool) string {
	for _, dir := range dirs {
		if !filepath.IsAbs(dir) {
			continue
		}
		for _, name := range names {
			file := filepath.Join(dir, name)
			info, err := os.Stat(file)
			if err == nil && info.Mode().IsRegular() && (windows || info.Mode()&0o111 != 0) {
				return file
			}
		}
	}
	return ""
}

// windowsPrograms returns the file names under which Windows finds a program, in
// the order of PATHEXT: version managers and Scoop can install a .cmd in place of
// an .exe. PATHEXT also has kinds that only a shell can start, such as .JS; those
// are left out.
func windowsPrograms(name, pathext string) []string {
	var names []string
	for ext := range strings.SplitSeq(cmp.Or(pathext, ".COM;.EXE;.BAT;.CMD"), ";") {
		switch ext = strings.ToLower(strings.TrimSpace(ext)); ext {
		case ".com", ".exe", ".bat", ".cmd":
			names = append(names, name+ext)
		}
	}
	return names
}

// Version is what an engine says about itself.
type Version struct {
	Product string // "Terraform" or "OpenTofu"
	Number  string // "1.17.3"
}

// CheckVersion is check_terraform_version: the major version must be 1.
//
// It runs "-version" with a single dash, which both engines take. The first line
// is "Terraform v1.x.y" or "OpenTofu v1.x.y"; "version -json" is of no use, since
// OpenTofu gives its number there as "terraform_version".
func CheckVersion(ctx context.Context, engine Engine, environ []string) (Version, error) {
	fail := func(err error) (Version, error) {
		return Version{}, &EngineError{fmt.Sprintf("Failed to check %s version: %v", engine.Name, err), err}
	}
	r := runner{engine: engine, env: newEnvironment(environ)}
	out, err := r.output(ctx, "-version")
	if err != nil {
		return fail(err)
	}
	line, _, _ := strings.Cut(string(out), "\n")
	words := strings.Split(strings.TrimSpace(line), " ")
	if len(words) < 2 {
		return fail(fmt.Errorf("unexpected output %.80q", line))
	}
	v := Version{words[0], strings.ReplaceAll(words[1], "v", "")}
	if major, _, _ := strings.Cut(v.Number, "."); major != "1" {
		return v, &EngineError{fmt.Sprintf("%s version '%s' is not supported. Please upgrade to >= v1.0.0", engine.Name, v.Number), nil}
	}
	return v, nil
}
