package tfexec

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// ErrBusy means that another run works in the same folder.
var ErrBusy = errors.New("another run is working in this folder")

// guard protects a folder of the user in which the engine runs. It holds a lock,
// and it notes each change in a journal before making it, so that the next run
// repairs what a killed one leaves. Lock and journal are not in that folder.
//
// It undoes what gocasso and the engine write. What a provider writes during the
// plan, such as an archive, stays.
type guard struct {
	journalFile string
	lock        *os.File
	journal     journal
}

type journal struct {
	Root    string
	Created []string          // to be removed
	Backups map[string]string // file: the copy to restore
}

// acquire locks root, repairs it if needed, and writes the override. The state
// of the plan goes to workDir.
func acquire(root, stateDir, workDir string) (g *guard, override string, err error) {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, "", err
	}
	id := folderID(root)
	lock, err := lockFile(filepath.Join(stateDir, id+".lock"))
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", root, err)
	}
	g = &guard{journalFile: filepath.Join(stateDir, id+".json"), lock: lock}
	defer func() {
		if err != nil {
			_ = g.lock.Close()
			g = nil
		}
	}()
	if err := g.repair(); err != nil {
		return g, "", err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return g, "", err
	}
	override = filepath.Join(root, overrideName(entries))
	g.journal = journal{Root: root, Created: []string{override}, Backups: map[string]string{}}
	lockHCL := filepath.Join(root, lockFileName)
	switch info, err := os.Lstat(lockHCL); {
	case errors.Is(err, fs.ErrNotExist):
		g.journal.Created = append(g.journal.Created, lockHCL)
	case err != nil:
		return g, "", err
	case info.Mode().IsRegular():
		backup := g.journalFile + ".lock.hcl"
		if err := os.Remove(backup); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return g, "", err
		}
		if err := copyFile(lockHCL, backup, info.Mode().Perm()); err != nil {
			return g, "", err
		}
		if err := os.Chtimes(backup, info.ModTime(), info.ModTime()); err != nil {
			return g, "", err
		}
		g.journal.Backups[lockHCL] = backup
	}
	if err := g.save(); err != nil { // before touching the folder
		return g, "", err
	}
	if err := os.WriteFile(override, []byte(overrideBody(workDir)), 0o600); err != nil {
		return g, "", errors.Join(err, g.undo())
	}
	return g, override, nil
}

func folderID(path string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(path)))[:16] }

// release undoes the changes and gives up the lock.
func (g *guard) release() error { return errors.Join(g.undo(), g.lock.Close()) }

func (g *guard) save() error {
	data, err := json.Marshal(g.journal)
	if err != nil {
		return err
	}
	return writeAtomic(g.journalFile, data)
}

// writeAtomic replaces a file by a complete one or not at all.
func writeAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".new-*") // mode 0600
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	err = errors.Join(err, f.Sync(), f.Close())
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// repair undoes what a run that was killed has left.
func (g *guard) repair() error {
	data, err := os.ReadFile(g.journalFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &g.journal); err != nil {
		return fmt.Errorf("journal %s: %w", g.journalFile, err)
	}
	return g.undo()
}

func (g *guard) undo() error {
	var errs []error
	for _, path := range g.journal.Created {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	for path, backup := range g.journal.Backups {
		errs = append(errs, restore(path, backup))
	}
	if err := errors.Join(errs...); err != nil {
		return err // the journal stays, for the next try
	}
	for _, backup := range g.journal.Backups {
		_ = os.Remove(backup)
	}
	return os.Remove(g.journalFile)
}

// restore puts a copy back if the file has changed, and else leaves it alone,
// its time included.
func restore(path, backup string) error {
	saved, err := os.ReadFile(backup) //nolint:gosec // our copy
	if err != nil {
		return err
	}
	if now, err := os.ReadFile(path); err == nil && string(now) == string(saved) { //nolint:gosec // from our journal
		return nil
	}
	info, err := os.Stat(backup)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, saved, info.Mode().Perm()); err != nil {
		return err
	}
	return os.Chtimes(path, info.ModTime(), info.ModTime())
}
