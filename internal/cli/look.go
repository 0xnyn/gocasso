package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/0xnyn/gocasso/internal/engine"
	"github.com/0xnyn/gocasso/internal/version"
)

// lookFlags are the flags that draw and html share: how the picture looks and
// where it goes.
type lookFlags struct {
	outfile, title, layout   string
	detail                   string
	fontSize, iconSize       int
	addresses, resourceNames bool
	show, noTimestamp        bool
}

const nameHelp = `The name of a diagram made from Terraform ends in the provider, as in
architecture-aws.png. If --outfile ends in the extension of a format, such as
docs/shop.svg, the name is used without the provider: exactly for that format,
and with the other extension for others, so docs/shop.png. Any other ending is
part of the name: a.xyz becomes a.xyz.png.`

func (l *lookFlags) add(cmd *cobra.Command) {
	f := cmd.Flags()
	f.StringVar(&l.outfile, "outfile", "architecture", "`name` of the output, without extension, or with that of a format to leave out the provider")
	f.BoolVar(&l.show, "show", false, "open the result")
	f.StringVar(&l.title, "title", "", "`title` of the diagram; wins over the annotation file")
	f.BoolVar(&l.noTimestamp, "no-timestamp", false, "leave the time of drawing out of the footer")
	f.IntVar(&l.fontSize, "fontsize", 0, "size of labels in `points`, 6 to 400 (default 28)")
	f.IntVar(&l.iconSize, "iconsize", 0, "size of icons in `points`, 6 to 400 (default 128 for AWS, 104 for Azure, 92 for Google Cloud)")
	f.BoolVar(&l.addresses, "use-tf-names", false, "label resources with their Terraform address")
	f.BoolVar(&l.resourceNames, "use-resource-names", false, "label resources with their service and their name in the code")
	f.StringVar(&l.detail, "detail", "", "how much to show, one `level` of: "+strings.Join(engine.DetailLevels(), ", ")+" (default full; standard is --simplified)")
	f.StringVar(&l.layout, "layout", engine.DefaultLayout, "layout `engine`: "+strings.Join(engine.Layouts(), ", ")+" (dot needs Graphviz installed)")
}

// check finds mistakes before any work is done; planning can take minutes.
func (l *lookFlags) check(cmd *cobra.Command, formats []string) error {
	if err := engine.CheckChoices(formats, l.layout); err != nil {
		return &usageError{err}
	}
	for _, size := range []struct {
		flag  string
		value int
	}{{"fontsize", l.fontSize}, {"iconsize", l.iconSize}} {
		if cmd.Flags().Changed(size.flag) && (size.value < engine.MinSize || size.value > engine.MaxSize) {
			return &usageError{fmt.Errorf("--%s must be from %d to %d, not %d", size.flag, engine.MinSize, engine.MaxSize, size.value)}
		}
	}
	if err := engine.CheckDetail(l.detail); err != nil {
		return &usageError{err}
	}
	return checkOutfile(l.outfile)
}

// chooseDetail makes one of --detail and --simplified, which means the level
// standard. The two must not contradict each other.
func (l *lookFlags) chooseDetail(s *sourceFlags) error {
	const standard = "standard"
	if s.simplified && l.detail != "" && l.detail != standard {
		return &usageError{fmt.Errorf("--simplified is --detail %s, not %s", standard, l.detail)}
	}
	s.simplified = s.simplified || l.detail == standard
	return nil
}

// view leaves out of the diagram what --detail says. For the level standard,
// compile has done it.
func (l *lookFlags) view(c *compiled) error {
	if l.detail == "" || l.detail == "standard" {
		return nil
	}
	st, err := engine.View(c.state, l.detail)
	if err != nil {
		return err
	}
	c.state = st
	return nil
}

// checkOutfile returns an error if there is no folder for a file.
func checkOutfile(name string) error {
	if name == "" || strings.HasSuffix(filepath.ToSlash(name), "/") {
		return &usageError{errors.New("--outfile must be the name of a file")}
	}
	dir := filepath.Dir(name)
	info, err := os.Stat(dir)
	if err == nil && !info.IsDir() {
		err = errors.New("not a folder")
	}
	if err != nil {
		return fmt.Errorf("the folder for the output, %s, cannot be used; make it first: %w", dir, err)
	}
	return nil
}

// draw draws a source in some formats.
func (l *lookFlags) draw(ctx context.Context, c *compiled, source string, opt engine.RenderOptions) (engine.Result, error) {
	epoch := os.Getenv("SOURCE_DATE_EPOCH")
	timestamp, err := engine.Timestamp(epoch, time.Now())
	if err != nil {
		return engine.Result{}, err
	}
	if l.noTimestamp {
		timestamp = ""
	}
	opt.FixedTime = strings.TrimSpace(epoch) != ""
	opt.Layout, opt.Title, opt.FontSize, opt.IconSize = l.layout, l.title, l.fontSize, l.iconSize
	opt.Reference, opt.Units, opt.Timeout = c.reference, c.report.Units, c.timeout
	opt.Names = namesFor(l.addresses, l.resourceNames)
	opt.Footer = engine.Footer{
		Generator: "Machine generated using gocasso " + version.Get().Version, Timestamp: timestamp, Source: engine.SourceLabel(source),
	}
	opt.Warn = c.out.warn
	start := time.Now()
	result, err := engine.Render(ctx, c.state, opt)
	c.out.debugf("drew %s with %s in %s", strings.Join(opt.Formats, ", "), l.layout, time.Since(start).Round(time.Millisecond))
	return result, err
}

// namedFormat is the format that the extension of --outfile stands for, or "".
func (l *lookFlags) namedFormat() string {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(l.outfile), "."))
	if slices.Contains(engine.Formats(), ext) {
		return ext
	}
	return ""
}

// file is the name of the output in a format.
func (l *lookFlags) file(c *compiled, format string) string {
	name := filepath.Clean(l.outfile)
	switch named := l.namedFormat(); named {
	case "":
	case format:
		return name
	default:
		return strings.TrimSuffix(name, filepath.Ext(name)) + "." + format
	}
	return engine.OutputName(name, c.report.Kind, c.state) + "." + format
}

// dropAnnotations removes the annotation file that an earlier run, such as one of
// the MCP server, saved with an output that this run has written anew: file, which
// ends in ending. used is the annotation file of this run, or "".
func dropAnnotations(out *console, file, ending, used string) {
	dir, err := os.OpenRoot(filepath.Dir(file))
	if err != nil {
		out.debugf("no look for annotations of an earlier run: %v", err)
		return
	}
	defer func() { _ = dir.Close() }()
	name := filepath.Base(file)
	name = name[:len(name)-len(ending)]
	removed, warning := engine.DropAnnotations(engine.Redrawn{Dir: dir, Name: name, Graph: ending == engine.GraphEnding, Used: used})
	if removed {
		out.note("removed " + filepath.Join(filepath.Dir(file), name+engine.AnnotationsEnding) + ", which gocasso wrote for the diagram that was here before")
	}
	if warning != "" {
		out.warn(warning)
	}
}

// finish says what was written, gives advice and opens the first file. One of the
// files, or "", is current: it did not have to be written.
func (l *lookFlags) finish(ctx context.Context, c *compiled, simplified bool, open opener, files []string, current string) error {
	for _, file := range files {
		if file == current {
			c.out.say(file + " is up to date")
			continue
		}
		c.out.say("Wrote " + file)
	}
	if tip := engine.SimplifyTip(c.state); tip != "" && !simplified && l.detail != "services" {
		c.out.line("Tip: ", tip)
	}
	if !l.show {
		return nil
	}
	full, err := filepath.Abs(files[0])
	if err != nil {
		return fmt.Errorf("open %s: %w", files[0], err)
	}
	if err := open.Open(ctx, full); err != nil {
		return fmt.Errorf("%s was written, but could not be opened: %w", files[0], err)
	}
	return nil
}

// namesFor says which names to draw. As in TerraVision, addresses win if both
// are asked for.
func namesFor(addresses, resourceNames bool) engine.Names {
	switch {
	case addresses:
		return engine.AddressNames
	case resourceNames:
		return engine.ResourceNames
	}
	return engine.PrettyNames
}
