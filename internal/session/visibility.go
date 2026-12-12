package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Visibility persists which session ids are shown on the phone roster.
// A missing file hides every session. A terminal reaches the phone only after
// the user shows it. New sessions stay hidden.
// Default path: $HOME/.gbr/roster-visibility.json
type Visibility struct {
	path string

	mu    sync.RWMutex
	shown map[string]hiddenMeta
}

type hiddenMeta struct {
	Title string `json:"title,omitempty"`
	Shell string `json:"shell,omitempty"`
}

type visibilityFile struct {
	Shown map[string]hiddenMeta `json:"shown"`
}

// HiddenSession is one session the user has shown to the phone, including sessions that are not open right now.
type HiddenSession struct {
	SessionID string
	Title     string
	Shell     string
}

// DefaultVisibilityPath returns the roster-visibility file under the user home.
func DefaultVisibilityPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.Getenv("USERPROFILE")
	}
	if home == "" {
		home = os.Getenv("HOME")
	}
	if home == "" {
		home = "."
	}
	return filepath.Join(home, ".gbr", "roster-visibility.json")
}

// EmptyVisibility is an in-memory all-hidden store.
func EmptyVisibility() *Visibility {
	return &Visibility{shown: map[string]hiddenMeta{}}
}

// OpenVisibility loads path. An empty path uses DefaultVisibilityPath.
// A missing file hides every session from the phone.
func OpenVisibility(path string) (*Visibility, error) {
	if path == "" {
		path = DefaultVisibilityPath()
	}
	v := &Visibility{
		path:  path,
		shown: map[string]hiddenMeta{},
	}
	if err := v.Load(); err != nil {
		return nil, err
	}
	return v, nil
}

// Path returns the on-disk file, or empty for a memory-only store.
func (v *Visibility) Path() string {
	if v == nil {
		return ""
	}
	return v.path
}

// Load reads the file. A missing file leaves every session hidden.
func (v *Visibility) Load() error {
	if v == nil {
		return errors.New("session: nil visibility")
	}
	if v.path == "" {
		v.mu.Lock()
		if v.shown == nil {
			v.shown = map[string]hiddenMeta{}
		}
		v.mu.Unlock()
		return nil
	}
	data, err := os.ReadFile(v.path)
	if err != nil {
		if os.IsNotExist(err) {
			v.mu.Lock()
			v.shown = map[string]hiddenMeta{}
			v.mu.Unlock()
			return nil
		}
		return err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		v.mu.Lock()
		v.shown = map[string]hiddenMeta{}
		v.mu.Unlock()
		return nil
	}
	var f visibilityFile
	if err := json.Unmarshal(data, &f); err != nil {
		return fmt.Errorf("session: parse %s: %w", v.path, err)
	}
	m := make(map[string]hiddenMeta, len(f.Shown))
	for id, meta := range f.Shown {
		id = strings.TrimSpace(id)
		if !ValidSessionID(id) {
			continue
		}
		meta.Title = strings.TrimSpace(meta.Title)
		meta.Shell = strings.TrimSpace(meta.Shell)
		m[id] = meta
	}
	v.mu.Lock()
	v.shown = m
	v.mu.Unlock()
	return nil
}

// Hidden reports whether id is hidden from the phone. Unknown ids are hidden.
func (v *Visibility) Hidden(id string) bool {
	if v == nil {
		return true
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return true
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	_, ok := v.shown[id]
	return !ok
}

// Set records or clears a hide and writes the file.
// hidden=false shows the session on the phone. That choice survives restart.
func (v *Visibility) Set(id string, hidden bool, title, shell string) error {
	if v == nil {
		return errors.New("session: nil visibility")
	}
	id = strings.TrimSpace(id)
	if !ValidSessionID(id) {
		return fmt.Errorf("session: invalid session_id %q", id)
	}
	v.mu.Lock()
	if v.shown == nil {
		v.shown = map[string]hiddenMeta{}
	}
	if hidden {
		delete(v.shown, id)
	} else {
		meta := v.shown[id]
		if strings.TrimSpace(title) != "" {
			meta.Title = strings.TrimSpace(title)
		}
		if strings.TrimSpace(shell) != "" {
			meta.Shell = strings.TrimSpace(shell)
		}
		v.shown[id] = meta
	}
	v.mu.Unlock()
	return v.Save()
}

// List returns sessions shown to the phone. Order is not significant.
func (v *Visibility) List() []HiddenSession {
	if v == nil {
		return nil
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]HiddenSession, 0, len(v.shown))
	for id, meta := range v.shown {
		out = append(out, HiddenSession{SessionID: id, Title: meta.Title, Shell: meta.Shell})
	}
	return out
}

// Save writes the file atomically. A memory-only store succeeds without a file.
func (v *Visibility) Save() error {
	if v == nil {
		return errors.New("session: nil visibility")
	}
	if v.path == "" {
		return nil
	}
	v.mu.RLock()
	f := visibilityFile{Shown: make(map[string]hiddenMeta, len(v.shown))}
	for id, meta := range v.shown {
		f.Shown[id] = meta
	}
	path := v.path
	v.mu.RUnlock()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("session: mkdir %s: %w", filepath.Dir(path), err)
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("session: write %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(path)
		if err2 := os.Rename(tmp, path); err2 != nil {
			_ = os.Remove(tmp)
			return fmt.Errorf("session: rename visibility: %w", err2)
		}
	}
	return nil
}
