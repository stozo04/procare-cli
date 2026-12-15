package auth

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSaveLoadClearAndPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "token.json")

	in := Token{
		Token:   "tok-123",
		UserID:  "u-1",
		Role:    "carer",
		BaseURL: "https://api-school.procareconnect.com",
	}
	if err := Save(path, in); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("expected mode 0600, got %o", mode)
		}
	}

	got, ok, err := Load(path)
	if err != nil || !ok {
		t.Fatalf("Load: ok=%v err=%v", ok, err)
	}
	if got.Token != in.Token || got.BaseURL != in.BaseURL || got.Owner != ownerTag {
		t.Fatalf("unexpected token loaded: %+v", got)
	}

	if err := Clear(path); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected token file removed")
	}
}

func TestRefusesOverwriteForeignFileOrSymlink(t *testing.T) {
	dir := t.TempDir()

	foreign := filepath.Join(dir, "foreign.json")
	if err := os.WriteFile(foreign, []byte(`{"owner":"other-app","token":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Save(foreign, Token{Token: "new", BaseURL: "https://api-school.procareconnect.com"}); err == nil {
		t.Fatalf("expected Save to refuse overwriting foreign-owned token file")
	}
	if err := Clear(foreign); err == nil {
		t.Fatalf("expected Clear to refuse removing foreign-owned token file")
	}

	if runtime.GOOS != "windows" {
		target := filepath.Join(dir, "target.txt")
		_ = os.WriteFile(target, []byte("keep"), 0o600)
		link := filepath.Join(dir, "link.json")
		if err := os.Symlink(target, link); err == nil {
			if err := Save(link, Token{Token: "new", BaseURL: "https://api-school.procareconnect.com"}); err == nil {
				t.Fatalf("expected Save to refuse symlink path")
			}
		}
	}
}
