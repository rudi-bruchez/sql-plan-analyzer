package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

// MaxSettingsBytes is the largest settings document accepted (spec 9.2).
const MaxSettingsBytes = 64 << 10

// Settings holds the interface settings of the page as an opaque JSON
// object, saved in <UserConfigDir>/sql-plan-analyzer/settings.json. With no
// path (os.UserConfigDir failed), they last for the session only.
type Settings struct {
	mu   sync.Mutex
	path string
	data json.RawMessage
}

// LoadSettings reads the settings file. When os.UserConfigDir fails it
// writes a one-line warning to warn and keeps the settings in memory; a file
// that cannot be read or is not a JSON object is warned about and ignored.
func LoadSettings(warn io.Writer) *Settings {
	s := &Settings{data: json.RawMessage("{}")}
	dir, err := os.UserConfigDir()
	if err != nil {
		fmt.Fprintf(warn, "settings kept for this session only: %v\n", err)
		return s
	}
	s.path = filepath.Join(dir, "sql-plan-analyzer", "settings.json")
	data, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		fmt.Fprintf(warn, "settings not read: %v\n", err)
	case validSettings(data) != nil:
		fmt.Fprintf(warn, "settings not read: %s: %v\n", s.path, validSettings(data))
	default:
		s.data = json.RawMessage(bytes.TrimSpace(data))
	}
	return s
}

// Get returns the settings, "{}" when none were saved.
func (s *Settings) Get() json.RawMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append(json.RawMessage(nil), s.data...)
}

// Put replaces the settings with data, a JSON object of at most
// MaxSettingsBytes, and saves them when there is a file to save to.
func (s *Settings) Put(data json.RawMessage) error {
	if err := validSettings(data); err != nil {
		return err
	}
	data = append(json.RawMessage(nil), bytes.TrimSpace(data)...)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path != "" {
		if err := writeFileAtomic(s.path, data); err != nil {
			return err
		}
	}
	s.data = data
	return nil
}

// validSettings accepts a JSON object of at most MaxSettingsBytes.
func validSettings(data []byte) error {
	if len(data) > MaxSettingsBytes {
		return fmt.Errorf("settings over %d KiB, refused", MaxSettingsBytes>>10)
	}
	t := bytes.TrimSpace(data)
	if len(t) == 0 || t[0] != '{' {
		return errors.New("settings must be a JSON object")
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(t, &m); err != nil {
		return fmt.Errorf("settings must be a JSON object: %w", err)
	}
	return nil
}

// writeFileAtomic writes data to a temporary file beside path and renames
// it, so a crash never leaves half a settings file.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".settings-*.json")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}
