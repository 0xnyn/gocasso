package getter

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"strings"
	"time"
)

// Limits for an archive. Modules are small; these stop an archive that is made
// to fill the disk.
const (
	maxEntries     = 10_000
	maxBytes       = 1 << 30
	archiveTimeout = 120 * time.Second // for the answer to begin
)

// download is _download_and_extract_archive: it gets an archive over HTTP and
// extracts it into dir, which must exist.
//
// Upstream quirk (KW-185): the query is taken off, so signed URLs do not work.
func (g *Getter) download(ctx context.Context, at, dir string) error {
	signed := trimBucketPrefix(at)
	at = beforeQuery(signed)
	if !g.ExactAddresses {
		signed = at
	}
	g.log("  Downloading archive: %s", at) // without a signature, which is a secret
	file, err := os.CreateTemp(dir, ".download-*")
	if err != nil {
		return err
	}
	defer func() {
		_ = file.Close()
		_ = os.Remove(file.Name())
	}()
	if err := g.save(ctx, signed, file); err != nil {
		if signed != at {
			err = errors.New(strings.ReplaceAll(err.Error(), signed, at))
		}
		return fmt.Errorf("download %s: %w", at, err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	x := &extractor{root: root}
	if strings.HasSuffix(at, ".zip") {
		err = x.zip(file)
	} else {
		err = x.tar(ctx, file)
	}
	if err != nil {
		return fmt.Errorf("extract %s: %w", at, err)
	}
	return nil
}

func (g *Getter) save(ctx context.Context, at string, file *os.File) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	timer := time.AfterFunc(archiveTimeout, cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, at, nil)
	if err != nil {
		return err
	}
	resp, err := g.httpClient().Do(req)
	timer.Stop()
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return errors.New(resp.Status)
	}
	n, err := io.Copy(file, io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return err
	}
	if n > maxBytes {
		return errTooLarge
	}
	_, err = file.Seek(0, io.SeekStart)
	return err
}

var (
	errTooLarge = fmt.Errorf("more than %d bytes", maxBytes)
	errTooMany  = fmt.Errorf("more than %d entries", maxEntries)
)

// extractor writes the entries of an archive. The root refuses paths and links
// that lead out of it.
type extractor struct {
	root    *os.Root
	entries int
	bytes   int64
}

// add checks an entry before it is written.
func (x *extractor) add(name string, size int64) error {
	if x.entries++; x.entries > maxEntries {
		return errTooMany
	}
	if size < 0 || size > maxBytes-x.bytes {
		return errTooLarge
	}
	x.bytes += size
	if cleaned := path.Clean(name); path.IsAbs(name) || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return fmt.Errorf("entry %q is outside the destination", name)
	}
	return nil
}

func (x *extractor) folder(name string) error {
	return x.root.MkdirAll(path.Clean(name), 0o750)
}

func (x *extractor) file(name string, size int64, content io.Reader) error {
	if err := x.folder(path.Dir(path.Clean(name))); err != nil {
		return err
	}
	f, err := x.root.OpenFile(path.Clean(name), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	// No more than was declared, whatever the archive then holds.
	_, err = io.Copy(f, io.LimitReader(content, size))
	return errors.Join(err, f.Close())
}

func (x *extractor) zip(file *os.File) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	r, err := zip.NewReader(file, info.Size())
	if err != nil {
		return err
	}
	for _, entry := range r.File {
		if entry.UncompressedSize64 > maxBytes {
			return errTooLarge
		}
		size := int64(entry.UncompressedSize64)
		if err := x.add(entry.Name, size); err != nil {
			return err
		}
		if strings.HasSuffix(entry.Name, "/") {
			if err := x.folder(entry.Name); err != nil {
				return err
			}
			continue
		}
		content, err := entry.Open()
		if err != nil {
			return err
		}
		err = errors.Join(x.file(entry.Name, size, content), content.Close())
		if err != nil {
			return err
		}
	}
	return nil
}

// tar extracts a tar file. As in Python, how it is compressed shows in the
// content and not in the name.
func (x *extractor) tar(ctx context.Context, file io.Reader) error {
	content, done, err := decompress(ctx, file)
	if err != nil {
		return err
	}
	r := tar.NewReader(content)
	for {
		entry, err := r.Next()
		if errors.Is(err, io.EOF) {
			return done()
		}
		if err != nil {
			return errors.Join(err, done())
		}
		if err := x.tarEntry(entry, r); err != nil {
			return errors.Join(err, done())
		}
	}
}

func (x *extractor) tarEntry(entry *tar.Header, content io.Reader) error {
	if entry.Typeflag == tar.TypeXGlobalHeader { // git archive writes one
		return nil
	}
	if err := x.add(entry.Name, entry.Size); err != nil {
		return err
	}
	name := path.Clean(entry.Name)
	switch entry.Typeflag {
	case tar.TypeDir:
		return x.folder(name)
	case tar.TypeReg:
		return x.file(name, entry.Size, content)
	case tar.TypeSymlink:
		target := path.Join(path.Dir(name), entry.Linkname) //nolint:gosec // G305: this is the check
		if path.IsAbs(entry.Linkname) || target == ".." || strings.HasPrefix(target, "../") {
			return fmt.Errorf("entry %q is a link out of the destination", entry.Name)
		}
		if err := x.folder(path.Dir(name)); err != nil {
			return err
		}
		return x.root.Symlink(entry.Linkname, name)
	case tar.TypeLink:
		if err := x.folder(path.Dir(name)); err != nil {
			return err
		}
		return x.root.Link(path.Clean(entry.Linkname), name)
	default:
		return fmt.Errorf("entry %q is neither a file nor a folder", entry.Name)
	}
}

// decompress returns the plain content of a file and a function to call at the
// end. For xz, which Go has no reader for, it runs the xz program.
func decompress(ctx context.Context, file io.Reader) (io.Reader, func() error, error) {
	buffered := bufio.NewReader(file)
	start, _ := buffered.Peek(6)
	nothing := func() error { return nil }
	switch {
	case bytes.HasPrefix(start, []byte("\x1f\x8b")):
		z, err := gzip.NewReader(buffered)
		return z, nothing, err
	case bytes.HasPrefix(start, []byte("BZh")):
		return bzip2.NewReader(buffered), nothing, nil
	case bytes.Equal(start, []byte("\xfd7zXZ\x00")):
		ctx, cancel := context.WithCancel(ctx)
		cmd := exec.CommandContext(ctx, "xz", "--decompress", "--stdout")
		cmd.Stdin = buffered
		out, err := cmd.StdoutPipe()
		if err == nil {
			err = cmd.Start()
		}
		if err != nil {
			cancel()
			return nil, nil, fmt.Errorf("an .xz archive needs the xz program: %w", err)
		}
		return out, func() error {
			// What follows the end of the tar file does not matter, nor how xz
			// ends when nobody reads it.
			cancel()
			_ = cmd.Wait()
			return nil
		}, nil
	default:
		return buffered, nothing, nil
	}
}
