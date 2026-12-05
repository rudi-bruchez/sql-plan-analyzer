package server

import (
	"bytes"
	"encoding/json"
	"runtime"
	"strings"
	"testing"
)

func TestSettingsFallback(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("os.UserConfigDir reads %AppData% on Windows, not HOME")
	}
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	var warn bytes.Buffer
	s := LoadSettings(&warn)
	if w := warn.String(); w == "" || strings.Count(w, "\n") != 1 {
		t.Errorf("warning %q, want one line", w)
	}
	in := json.RawMessage(`{"panel":{"left":320},"metric":"elapsed"}`)
	if err := s.Put(in); err != nil {
		t.Fatal(err)
	}
	if got := s.Get(); !bytes.Equal(got, in) {
		t.Errorf("Get %s, want %s", got, in)
	}
}

func TestSettingsRejectsNonObject(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var warn bytes.Buffer
	s := LoadSettings(&warn)
	if warn.Len() != 0 {
		t.Errorf("unexpected warning %q", warn.String())
	}
	if err := s.Put(json.RawMessage("[1]")); err == nil {
		t.Error("Put([1]) succeeded")
	}
	big := json.RawMessage(`{"x":"` + strings.Repeat("a", 65<<10) + `"}`)
	if err := s.Put(big); err == nil {
		t.Error("Put of 65 KiB succeeded")
	}
	if got := string(s.Get()); got != "{}" {
		t.Errorf("after the refusals Get %s, want {}", got)
	}
	// An accepted object is saved and read back by a new LoadSettings.
	if err := s.Put(json.RawMessage(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if got := string(LoadSettings(&warn).Get()); got != `{"a":1}` {
		t.Errorf("reloaded settings %s", got)
	}
}
