package ime

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// 只在测试进程模拟加载器退出码，不执行终末地或改动真实用户配置。
func TestIMEDeployerInitFailure(t *testing.T) {
	testSchemeRollback(t, loaderFailure(t), 1)
}

func loaderFailure(t *testing.T) error {
	if os.Getenv("TOOLNEST_IME_TEST_INIT_FAILURE") == "1" {
		windows.ExitProcess(uint32(windows.STATUS_DLL_INIT_FAILED))
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestIMEDeployerInitFailure$")
	cmd.Env = append(os.Environ(), "TOOLNEST_IME_TEST_INIT_FAILURE=1")
	failure := cmd.Run()
	var exit *exec.ExitError
	if !errors.As(failure, &exit) || uint32(exit.ExitCode()) != uint32(windows.STATUS_DLL_INIT_FAILED) {
		t.Fatal("failed to simulate 0xc0000142", failure)
	}
	return failure
}

func TestIMEDeployerRollbackOrder(t *testing.T) {
	testSchemeRollback(t, errors.New("build failed"), 2)
}

func TestIMEDeployerIncompleteRollback(t *testing.T) {
	broken := errors.New("restore blocked")
	err := deploymentFailure("backup", errBusy, broken, true, func() error {
		t.Fatal("must not deploy a mixed configuration")
		return nil
	})
	if errors.Is(err, errBusy) || !strings.Contains(err.Error(), "恢复未完成") || !strings.Contains(err.Error(), broken.Error()) {
		t.Fatal("rollback error hidden", err)
	}
}
func testSchemeRollback(t *testing.T, failure error, wantCalls int) {
	t.Helper()
	profile, work := t.TempDir(), t.TempDir()
	stage := filepath.Join(work, "stage")
	if err := os.Mkdir(stage, 0700); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(profile, "default.custom.yaml")
	old := []byte("patch:\n  schema_list:\n    - {schema: rime_ice}\n")
	patch, err := defaultPatch(old)
	if err != nil || string(patch) != `patch:
  "menu/page_size": 6
  schema_list:
    - {schema: wanxiang}
    - {schema: rime_ice}
` {
		t.Fatal("unexpected generated patch", string(patch), err)
	}
	if err = os.WriteFile(cfg, old, 0600); err != nil {
		t.Fatal(err)
	}
	const name = "wanxiang.schema.yaml"
	if err = os.WriteFile(filepath.Join(stage, name), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	err = applyFiles(profile, work, stage, old, patch, true, func() error {
		calls++
		if calls == 1 {
			return failure
		}
		if _, e := os.Stat(filepath.Join(profile, name)); !os.IsNotExist(e) {
			t.Error("redeployed before removing new scheme")
		}
		return nil
	})
	if !errors.Is(err, failure) || calls != wantCalls {
		t.Fatalf("deploy calls=%d want %d; %v", calls, wantCalls, err)
	}
	if wantCalls == 1 && (!strings.Contains(err.Error(), "WeaselDeployer.exe") || strings.Count(err.Error(), "0xc0000142") != 1) {
		t.Fatal(err)
	}
	for path, want := range map[string]string{cfg: string(old), filepath.Join(work, "failed.yaml"): string(patch), filepath.Join(stage, name): "new"} {
		if got, e := os.ReadFile(path); e != nil || string(got) != want {
			t.Fatal("lost file", path, e)
		}
	}
}
