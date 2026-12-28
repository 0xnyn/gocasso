package source

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/0xnyn/gocasso/internal/graph"
	"github.com/0xnyn/gocasso/internal/ingest/source/getter"
	"github.com/0xnyn/gocasso/internal/ingest/source/pyhcl2"
)

// Options are the choices for [Read] and what it needs from its surroundings.
type Options struct {
	// WorkDir is where relative paths start, and where a file of [AIFileNames] is
	// looked for. "" is the working directory of the process.
	WorkDir string
	// HomeDir is the user's home folder. A module in .terraform/modules/<call>
	// below it is preferred to all others, as in the reference. "" is none.
	HomeDir string

	// VarFiles are the variable files the user names (--varfile).
	VarFiles []string
	// Annotations is the path of an annotation file, or "" (--annotate).
	Annotations string
	// OwnAnnotations corrects KW-41: only files with exactly the names of
	// [FileNames] and [AIFileNames] count, and only in the sources themselves, not
	// in the modules they call. Without it there are only TerraVision's names.
	OwnAnnotations bool
	// Merge corrects KW-37: it combines the annotations of the source with those
	// of the file in Annotations, which win. nil lets that file replace them. It
	// also joins the two files of [FileNames]. name is that of the second file.
	Merge func(source, file *graph.Dict, name string) (*graph.Dict, error)
	// Accept corrects KW-39: it says whether an annotation file, called name, is
	// used at all. nil uses each.
	Accept func(file *graph.Dict, name string) bool

	// Exact are corrections of how files and modules are found; the zero value has
	// none.
	Exact Exact

	// InitDir is the folder where terraform init ran, if it was not the source
	// itself, and DataDir its TF_DATA_DIR. Both are "" if gocasso did not run
	// it; then modules come from what the user's own init has left.
	InitDir, DataDir string

	// Getter fetches what is not on disk. Without one that is an error. Unless
	// it has a Log and a Warn of its own, its messages go to Progress and to
	// the warnings in the result.
	Getter *getter.Getter
	// YAML decodes annotation files as PyYAML's safe_load does. Without it, an
	// annotation file is an error.
	YAML func([]byte) (graph.Value, error)

	// Progress takes the messages of the reference that are not warnings, one
	// line each. It may be nil.
	Progress func(string)
}

// FileNames are the names of annotation files, TerraVision's first. If a folder has
// both, what the last says wins.
func FileNames() []string { return []string{"terravision.yml", ownFile} }

// AIFileNames are the names of files with the suggestions of a model. The first
// that exists counts, as in package ai.
func AIFileNames() []string { return []string{"gocasso.ai.yml", "terravision.ai.yml"} }

const ownFile = "gocasso.yml"

// Exact selects corrections of the reader, by the entries of DEVIATIONS.md.
type Exact struct {
	// VarFileOrder (KW-69): variable files of the user win over terraform.tfvars
	// and *.auto.tfvars, and only those in the sources themselves count.
	VarFileOrder bool
	// AllSources (KW-188): with several sources, each has its modules recorded.
	AllSources bool
	// NoVarBlocks (KW-189): code with variable blocks is no variable file.
	NoVarBlocks bool
	// AllFiles (KW-190): .tf.json and .tofu files are read, and the blocks of
	// override files are merged into those that they override.
	AllFiles bool
	// Tofu says that the engine is OpenTofu, which prefers x.tofu to x.tf. Another
	// only sees x.tf; if there is no such file, x.tofu is read whatever the engine.
	Tofu bool
	// ModulePaths (KW-191): modules.json is searched for the whole path of a call,
	// and ~/.terraform is not looked at.
	ModulePaths bool
}

// Result is what [Read] found.
type Result struct {
	// TFData has the keys that the reference's read_tfsource adds to tfdata, in
	// its order: module_source_dict, all_module, all_output, all_variable,
	// all_locals, all_resource, all_data and all_provider as far as there are
	// such blocks, varfile_list, varfile_values, annotations, ai_annotations,
	// tf_comments and tf_unattached_comments. An empty annotation file makes
	// annotations None.
	TFData *graph.Dict
	// Files are the files that were read, the variable files of folders
	// included, in the order they were read.
	Files []string
	// OtherAnnotations is set if OwnAnnotations left a file out, and Merged if
	// Merge had something to combine.
	OtherAnnotations, Merged bool
	// Corrected has the numbers of the entries of DEVIATIONS.md whose corrections
	// read something else than the reference.
	Corrected []int
	// Warnings say what was left out, such as files that are not HCL for the
	// reference's parser.
	Warnings []string
}

// NoFilesError means that a folder has no Terraform files, which ends a run,
// also if it is the folder of a module.
type NoFilesError struct{ Dir string }

func (e *NoFilesError) Error() string {
	return fmt.Sprintf("no Terraform .tf files found in %s", e.Dir)
}

// Read is read_tfsource: it parses the Terraform files in the sources, which
// are folders or URLs, and in all modules they call.
//
// Files of a folder are read in the order of their names. The reference takes
// the order of the file system, which differs between machines.
//
// Upstream quirk (KW-188): with several sources, module_source_dict only has the modules
// of the last, and only its folders are searched for variable files.
//
// Differs from upstream: annotations do not stay for the next run.
func Read(ctx context.Context, sources []string, opt Options) (*Result, error) {
	if len(sources) == 0 {
		return nil, errors.New("no source")
	}
	sources = slices.Clone(sources)
	for i, s := range sources {
		sources[i] = graph.SlashPath(s)
	}
	r := &reader{
		ctx: ctx, opt: opt,
		result:      &Result{TFData: &graph.Dict{}},
		annotations: &graph.Dict{}, aiAnnotations: &graph.Dict{},
		comments: &graph.Dict{}, unattached: graph.NewList(),
		paths: map[string]string{},
	}
	if opt.Getter != nil {
		g := *opt.Getter
		if g.Log == nil {
			g.Log = opt.Progress
		}
		if g.Warn == nil {
			g.Warn = func(message string) { r.warn("%s", message) }
		}
		r.opt.Getter = &g
	}
	if err := r.readWorkDirAnnotations(); err != nil {
		return nil, err
	}
	var files, all []string
	own := map[string]bool{} // the files of the sources themselves
	for _, source := range sources {
		found, err := r.findFiles(source, getter.Request{Source: source, Call: "main"})
		if err != nil {
			return nil, err
		}
		if opt.Annotations != "" {
			// Upstream quirk (KW-41): a terravision.yml in a module that is read later
			// replaces this one.
			r.progress("  Will use architecture annotation file : %s", opt.Annotations)
			if err = r.useAnnotations(opt.Annotations); err != nil {
				return nil, err
			}
		}
		if !r.isDir(source) {
			source = dirName(found[0])
		}
		for _, file := range found {
			own[file] = true
		}
		if files, err = r.parse(found, source); err != nil {
			return nil, err
		}
		all = append(all, files...)
	}
	if opt.Exact.AllSources {
		if len(all) > len(files) {
			r.corrected(188)
		}
		files = all
	}
	if opt.Exact.AllFiles {
		r.mergeOverrides()
	}
	varFiles := append([]string(nil), opt.VarFiles...)
	if opt.Exact.VarFileOrder {
		varFiles = r.varFilesInOrder(files, own)
		files = nil
	}
	for _, file := range files {
		// Upstream quirk (KW-69): these come after the files the user names, and so win
		// over them. In Terraform it is the other way round. Files in module
		// folders count as well, and any path with such a name in it.
		if strings.Contains(file, "auto.tfvars") || strings.Contains(file, "terraform.tfvars") {
			r.progress("  Will use auto variables from file : %s", file)
			varFiles = append(varFiles, file)
		}
	}
	d := r.result.TFData
	if len(varFiles) == 0 && opt.Exact.NoVarBlocks {
		if d.GetDict("all_variable").Len() > 0 {
			r.corrected(189)
		}
	} else if len(varFiles) == 0 {
		// Upstream quirk (KW-189): the .tf files with variable blocks then count as
		// variable files, which yields values called "variable" and so on.
		varFiles = d.GetDict("all_variable").Keys()
	}
	values, err := r.varFileValues(varFiles)
	if err != nil {
		return nil, err
	}
	d.Set("varfile_list", graph.NewStrList(varFiles...))
	d.Set("varfile_values", values)
	d.Set("annotations", r.annotations)
	d.Set("ai_annotations", r.aiAnnotations)
	d.Set("tf_comments", r.comments)
	d.Set("tf_unattached_comments", r.unattached)
	return r.result, nil
}

// useAnnotations reads the file the user names, over what the source has.
func (r *reader) useAnnotations(file string) error {
	v, err := r.readYAML(file)
	if err != nil {
		return err
	}
	mine, isDict := v.(*graph.Dict)
	if !r.accepts(v, "--annotate file") {
		return nil
	}
	source, _ := r.annotations.(*graph.Dict)
	if r.opt.Merge != nil && isDict && source.Len() > 0 {
		if v, err = r.opt.Merge(source, mine, "--annotate file"); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		r.result.Merged = true
	}
	r.annotations = v
	return nil
}

// addOwnFile reads a gocasso.yml over the terravision.yml in the same folder, if
// that is there.
func (r *reader) addOwnFile(dir string, both bool) error {
	file := joinPath(dir, ownFile)
	r.progress("  Detected architecture annotation file : %s", file)
	v, err := r.readYAML(file)
	if err != nil {
		return err
	}
	mine, isDict := v.(*graph.Dict)
	if isDict {
		mine.Delete("stack")  // the section for package stack is no annotation
		mine.Delete("redact") // and this is a setting, which the engine reads
	}
	if v == nil || isDict && mine.Len() == 0 || !r.accepts(v, ownFile) {
		return nil
	}
	if other, _ := r.annotations.(*graph.Dict); both && other.Len() > 0 {
		if r.opt.Merge == nil || !isDict {
			r.warn("%s has a terravision.yml and a gocasso.yml; only gocasso.yml is used", dir)
		} else {
			r.warn("%s has a terravision.yml and a gocasso.yml; both are used, and where they differ gocasso.yml wins", dir)
			if v, err = r.opt.Merge(other, mine, ownFile); err != nil {
				return fmt.Errorf("%s: %w", file, err)
			}
		}
	}
	r.annotations = v
	return nil
}

// accepts asks [Options].Accept about the content of an annotation file.
func (r *reader) accepts(v graph.Value, name string) bool {
	d, isDict := v.(*graph.Dict)
	return !isDict || r.opt.Accept == nil || r.opt.Accept(d, name)
}

// ownAnnotations reports whether an annotation file with this name counts for
// the call that a folder was read for.
func (r *reader) ownAnnotations(name, call string) bool {
	if !r.opt.OwnAnnotations || call == "main" && (slices.Contains(FileNames(), name) || slices.Contains(AIFileNames(), name)) {
		return true
	}
	r.result.OtherAnnotations = true
	r.progress("  Not used, as it is of a module or has another name : %s", name)
	return false
}

type reader struct {
	ctx    context.Context //nolint:containedctx // lives as long as one call of Read
	opt    Options
	result *Result

	annotations, aiAnnotations graph.Value
	comments                   *graph.Dict
	unattached                 *graph.List

	// paths has the path of the module call that a file was read for, as
	// modules.json has it: "outer.inner", and "" for a source.
	paths map[string]string
}

func (r *reader) progress(format string, args ...any) {
	if r.opt.Progress != nil {
		r.opt.Progress(fmt.Sprintf(format, args...))
	}
}

func (r *reader) warn(format string, args ...any) {
	r.result.Warnings = append(r.result.Warnings, fmt.Sprintf(format, args...))
}

// path makes a path usable that is relative to the working directory.
func (r *reader) path(p string) string {
	if p == "" || filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(r.opt.WorkDir, p)
}

func (r *reader) isDir(p string) bool {
	if p == "" {
		return false
	}
	info, err := os.Stat(r.path(p))
	return err == nil && info.IsDir()
}

func (r *reader) isFile(p string) bool {
	info, err := os.Stat(r.path(p))
	return err == nil && info.Mode().IsRegular()
}

// joinPath is os.path.join, which does not clean: "." and "x" make "./x".
func joinPath(dir, name string) string {
	switch {
	case strings.HasPrefix(name, "/") || graph.IsWindowsPath(name) || dir == "":
		return name
	case strings.HasSuffix(dir, "/"):
		return dir + name
	default:
		return dir + "/" + name
	}
}

// dirName is os.path.dirname.
func dirName(p string) string {
	dir := p[:strings.LastIndexByte(p, '/')+1]
	if trimmed := strings.TrimRight(dir, "/"); trimmed != "" {
		return trimmed
	}
	return dir
}

// errNotUTF8 ends the reference with a traceback.
var errNotUTF8 = errors.New("not valid UTF-8")

// readText reads a file as Python does in text mode: all kinds of line ends
// become \n.
func (r *reader) readText(name string) (string, error) {
	data, err := os.ReadFile(r.path(name))
	if err != nil {
		return "", err
	}
	return pythonText(name, data)
}

func pythonText(name string, data []byte) (string, error) {
	if !utf8.Valid(data) {
		return "", fmt.Errorf("%s: %w", name, errNotUTF8)
	}
	return strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(string(data)), nil
}

func (r *reader) readYAML(name string) (graph.Value, error) {
	data, err := os.ReadFile(r.path(name))
	if err != nil {
		return nil, fmt.Errorf("read annotations: %w", err)
	}
	// Unlike code, which Terraform wants in UTF-8, this may come from PowerShell.
	text, err := pythonText(name, graph.UTF8(data))
	if err != nil {
		return nil, fmt.Errorf("read annotations: %w", err)
	}
	if r.opt.YAML == nil {
		return nil, fmt.Errorf("read annotations: %s: no YAML decoder given", name)
	}
	v, err := r.opt.YAML([]byte(text))
	if err != nil {
		return nil, fmt.Errorf("read annotations: %s: %w", name, err)
	}
	return v, nil
}

// orDict is "v or dict()".
func orDict(v graph.Value) graph.Value {
	if graph.Truthy(v) {
		return v
	}
	return &graph.Dict{}
}

// readWorkDirAnnotations reads the saved suggestions next to where the diagram
// goes. Those in the source come later and replace them.
func (r *reader) readWorkDirAnnotations() error {
	names := AIFileNames()
	if !r.opt.OwnAnnotations {
		names = names[1:]
	}
	i := slices.IndexFunc(names, r.isFile)
	if i < 0 {
		return nil
	}
	name := names[i]
	v, err := r.readYAML(name)
	if errors.Is(err, errNotUTF8) {
		return err
	}
	if err != nil {
		r.warn("%v", err)
		return nil
	}
	r.aiAnnotations = orDict(v)
	return nil
}

// findFiles is find_tf_files: it returns the Terraform and variable files of a
// folder, which it fetches if it is not one, and reads its annotation files.
//
// Upstream quirk (KW-41): names are compared by their end, so old-terravision.yml is an
// annotation file. Those of modules replace those of the source.
//
// Upstream quirk (KW-190): .tf.json and .tofu files are not read, and override files are
// files like any other.
func (r *reader) findFiles(source string, req getter.Request) ([]string, error) {
	dir := graph.PyStrip(source)
	if !r.isDir(source) {
		if r.opt.Getter == nil {
			return nil, fmt.Errorf("%s is not a folder, and fetching is off", source)
		}
		var err error
		if dir, err = r.opt.Getter.Get(r.ctx, req); err != nil {
			return nil, fmt.Errorf("fetch %s: %w", source, err)
		}
		dir = graph.SlashPath(dir)
	}
	entries, err := os.ReadDir(r.path(dir)) // in the order of names
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", source, err)
	}
	r.progress("  Added Source Location: %s", source)

	var files []string
	found, foundOwn, foundAI := false, false, false
	for _, entry := range entries { // so gocasso.ai.yml comes before terravision.ai.yml
		name := entry.Name()
		lower := strings.ToLower(name)
		file := joinPath(dir, name)
		if r.opt.Exact.AllFiles && r.isCode(dir, name) {
			files = append(files, file)
			continue
		}
		if strings.HasSuffix(lower, ".tf") && !r.opt.Exact.AllFiles || strings.HasSuffix(lower, "auto.tfvars") || strings.Contains(name, "terraform.tfvars") {
			files = append(files, file)
		}
		switch {
		case r.opt.OwnAnnotations && req.Call == "main" && name == ownFile:
			foundOwn = true
		case strings.HasSuffix(lower, "terravision.ai.yml") || r.opt.OwnAnnotations && req.Call == "main" && name == AIFileNames()[0]:
			if foundAI && r.opt.OwnAnnotations || !r.ownAnnotations(lower, req.Call) {
				continue
			}
			foundAI = true
			r.progress("  Detected AI annotation file : %s", file)
			v, err := r.readYAML(file)
			if err != nil {
				return nil, err
			}
			r.aiAnnotations = orDict(v)
		case strings.HasSuffix(lower, "terravision.yml") && !found:
			if !r.ownAnnotations(lower, req.Call) {
				continue
			}
			r.progress("  Detected architecture annotation file : %s", file)
			found = true
			v, err := r.readYAML(file)
			if err != nil {
				return nil, err
			}
			if r.accepts(v, name) {
				r.annotations = v
			}
		}
	}
	if len(files) == 0 {
		return nil, &NoFilesError{Dir: source}
	}
	if foundOwn {
		if err := r.addOwnFile(dir, found); err != nil {
			return nil, err
		}
	}
	return files, nil
}

// sections are the blocks that are kept, in the order they get their keys.
func sections() []string {
	return []string{"module", "output", "variable", "locals", "resource", "data", "provider"}
}

// parse is iterative_parse: it reads the files, and those of all modules they
// call, which it adds to the end of the list. It returns the whole list.
//
// Upstream quirk (KW-188): a second module of the same name replaces the first in
// module_source_dict, wherever it is called.
func (r *reader) parse(files []string, sourceDir string) ([]string, error) {
	moduleSources := r.result.TFData.GetDict("module_source_dict")
	if moduleSources == nil || !r.opt.Exact.AllSources {
		moduleSources = &graph.Dict{}
	}
	r.result.TFData.Set("module_source_dict", moduleSources)
	var local map[string]string
	if r.opt.InitDir != "" {
		local = r.terraformModules(r.opt.InitDir)
	}
	if len(local) == 0 && sourceDir != "" {
		local = r.terraformModules(sourceDir)
	}
	if len(local) > 0 {
		r.progress("  Found .terraform/modules/modules.json with %d module(s)", len(local))
	}

	known := map[string]bool{}
	for _, file := range files {
		known[file] = true
	}
	for i := 0; i < len(files); i++ { // grows
		if err := r.ctx.Err(); err != nil {
			return nil, err
		}
		blocks, err := r.parseFile(files[i])
		if err != nil {
			return nil, err
		}
		for _, section := range sections() {
			v, ok := blocks.Lookup(section)
			if !ok {
				continue
			}
			byFile := r.result.TFData.GetDict("all_" + section)
			if byFile == nil {
				byFile = &graph.Dict{}
				r.result.TFData.Set("all_"+section, byFile)
			}
			byFile.Set(files[i], v)
			if section != "module" {
				continue
			}
			calls, err := moduleCalls(v)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", files[i], err)
			}
			for _, call := range calls {
				found, folder, err := r.module(call, files[i], local)
				if err != nil {
					return nil, fmt.Errorf("%s: module %q: %w", files[i], call.name, err)
				}
				for _, file := range found {
					if !known[file] {
						known[file] = true
						r.paths[file] = callPath(r.paths[files[i]], call.name)
						files = append(files, file)
					}
				}
				moduleSources.Set(call.name, graph.Str(folder))
			}
		}
	}
	return files, nil
}

// parseFile reads and parses a file and harvests its comments. A file that
// cannot be read or parsed yields nil and a warning.
func (r *reader) parseFile(name string) (*graph.Dict, error) {
	r.progress("  Parsing %s", name)
	text, err := r.readText(name)
	if errors.Is(err, errNotUTF8) {
		return nil, err
	}
	if err != nil {
		r.warn("could not read Terraform file: %v", err)
		return nil, nil //nolint:nilnil // no blocks and no error is what there is
	}
	r.result.Files = append(r.result.Files, name)
	if r.opt.Exact.AllFiles && strings.HasSuffix(strings.ToLower(name), ".json") {
		blocks, err := jsonBlocks(text)
		if err != nil {
			r.warn("could not read %s (%v); resources declared in this file will be skipped", name, err)
		}
		return blocks, nil
	}
	attached, unattached := findComments(text)
	for key, comment := range attached.All() {
		r.comments.SetDefault(key, comment)
	}
	r.unattached.Append(unattached...)

	blocks, err := pyhcl2.Parse(text)
	if err != nil {
		blocks, err = pyhcl2.Parse(joinOperatorLines(text))
	}
	if err != nil {
		r.warn("HCL parsing error in %s (%v); resources declared in this file will be skipped", name, err)
		return nil, nil //nolint:nilnil // as above
	}
	return blocks, nil
}

type moduleCall struct{ name, source, version string }

func moduleCalls(blocks graph.Value) ([]moduleCall, error) {
	list, ok := blocks.(*graph.List)
	if !ok {
		return nil, errors.New("module is an attribute here, not a block")
	}
	var calls []moduleCall
	for _, item := range list.Items {
		block, _ := item.(*graph.Dict)
		for name, v := range block.All() {
			arguments, _ := v.(*graph.Dict)
			source, ok := arguments.GetStr("source")
			if !ok {
				return nil, fmt.Errorf("module %q has no source", name)
			}
			call := moduleCall{name: name, source: source}
			if version, ok := arguments.Lookup("version"); ok {
				call.version = graph.PyStr(version)
			}
			calls = append(calls, call)
			break // the first key is the name
		}
	}
	return calls, nil
}

// localModule is the folder of a module that is called from another folder.
func localModule(dir, source string) string {
	return graph.NormPath(joinPath(graph.SlashPath(dir), source))
}

// module finds the files of a module that is called in a file, and what
// module_source_dict says about it: the folder of a local module, but the
// source as written of any other.
//
// Upstream quirk (KW-191): ~/.terraform/modules/<call> comes first, which is no place
// where Terraform puts modules.
//
// Upstream quirk (KW-191): modules.json is searched for the bare name of the call. A
// module in a module is listed there as outer.inner; it is not found, or taken
// for another one of the root module.
func (r *reader) module(call moduleCall, file string, local map[string]string) (files []string, folder string, err error) {
	isLocal := strings.HasPrefix(call.source, ".")
	switch {
	case isLocal:
		// The reference changes into the folder, which resolves its links.
		dir, err := filepath.EvalSymlinks(r.path(dirName(file)))
		if err != nil {
			return nil, "", err
		}
		if dir, err = filepath.Abs(dir); err != nil {
			return nil, "", err
		}
		folder = localModule(dir, call.source)
	case r.opt.HomeDir != "" && !r.opt.Exact.ModulePaths:
		folder = joinPath(joinPath(r.opt.HomeDir, ".terraform/modules"), call.name)
	}
	if !r.isDir(folder) {
		folder = call.source
	}
	installed := local[call.name]
	if r.opt.Exact.ModulePaths {
		if exact := local[callPath(r.paths[file], call.name)]; exact != installed {
			installed = exact
			r.corrected(191)
		}
	}
	files, err = r.findFiles(folder, getter.Request{
		Source: folder, Call: call.name, Version: call.version, Local: r.path(installed),
	})
	if !isLocal {
		folder = call.source
	}
	return files, folder, err
}

// varFileValues is load_varfile_values: the values in the files by name in lower
// case, later files over earlier ones. Files that cannot be read are left out
// with a warning.
func (r *reader) varFileValues(files []string) (*graph.Dict, error) {
	values := &graph.Dict{}
	for _, file := range files {
		if err := r.ctx.Err(); err != nil {
			return nil, err
		}
		text, err := r.readText(file)
		var parsed *graph.Dict
		if err == nil {
			parsed, err = pyhcl2.Parse(text)
		}
		if err != nil {
			r.warn("could not read variable file %s: %v", file, err)
			continue
		}
		for name, value := range parsed.All() {
			values.Set(strings.ToLower(name), value) // names are ASCII
		}
	}
	return values, nil
}
