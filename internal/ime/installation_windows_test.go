package ime

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestIMEIceDeployment(t *testing.T) {
	d := rime{profile: t.TempDir()}
	build := filepath.Join(d.profile, "build")
	if err := os.Mkdir(build, 0700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"rime_ice.schema.yaml", "rime_ice.table.bin", "wanxiang.schema.yaml"} {
		if err := os.WriteFile(filepath.Join(build, file), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	dicts, err := d.dictionaries()
	if err != nil || len(dicts) != 1 || dicts[0].dictionaryName() != dictRimeIce {
		t.Fatal("ice-only installation must not require wanxiang", err)
	}
	if _, err := dicts[0].backup(); !errors.Is(err, errNewDevice) {
		t.Fatal("unexpected backup on empty profile", err)
	}
	if err := os.WriteFile(filepath.Join(build, "wanxiang.table.bin"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if dicts, err = d.dictionaries(); err != nil || len(dicts) != 2 || dicts[0].dictionaryName() != dictWanxiang || dicts[1].dictionaryName() != dictRimeIce {
		t.Fatal("both schemes should be available", err)
	}
}

func TestIMEInstallation(t *testing.T) {
	stale, valid := t.TempDir(), t.TempDir()
	partial, invalid := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(partial, "WeaselDeployer.exe"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(invalid, "WeaselDeployer.exe"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"WeaselDeployer.exe", "EndfieldIMEServer.exe"} {
		if err := os.WriteFile(filepath.Join(valid, name), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := resolveInstallation(func(uint32) (string, error) { return invalid, nil }); err == nil || errors.Is(err, registry.ErrNotExist) {
		t.Fatal("abnormal file must not trigger reinstall", err)
	}
	for _, tc := range []struct {
		name          string
		first, second string
		readErr       error
		want          string
		wantErr       error
	}{
		{"uninstalled", stale, "", nil, "", registry.ErrNotExist},
		{"missingServer", partial, "", nil, "", registry.ErrNotExist},
		{"missingFolder", filepath.Join(stale, "old"), "", nil, "", registry.ErrNotExist},
		{"stale32", stale, valid, nil, valid, nil},
		{"valid32", valid, stale, nil, valid, nil},
		{"denied", "", valid, os.ErrPermission, "", os.ErrPermission},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveInstallation(func(view uint32) (string, error) {
				if view == registry.WOW64_32KEY {
					return tc.first, tc.readErr
				}
				if tc.second == "" {
					return "", registry.ErrNotExist
				}
				return tc.second, nil
			})
			if got != tc.want || !errors.Is(err, tc.wantErr) {
				t.Fatalf("got %q, %v; want %q, %v", got, err, tc.want, tc.wantErr)
			}
		})
	}
}
