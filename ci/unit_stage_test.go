// Package ci tests logr's .ci-cd.json. F-218 review round 1: the unit stage
// fails when go test exits non-zero, also when go-junit-report exits 0
// because the output names no failed test (go dies, or go.mod is stale). It
// also removes the .cover file of an earlier run. A stub go on PATH stands in
// for go test and the module tools.
package ci

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

// go … test … prints STUB_TEST_OUT, writes the -coverprofile file when it
// passes, and exits STUB_TEST_EXIT; the reporter exits STUB_REPORT_EXIT;
// gocover-cobertura exits 0.
const stubGo = `#!/bin/sh
case " $* " in
  *" test "*)
    printf '%s' "$STUB_TEST_OUT"
    [ "$STUB_TEST_EXIT" -ne 0 ] && exit "$STUB_TEST_EXIT"
    for a; do case $a in -coverprofile=*) echo 'mode: set' > "${a#-coverprofile=}" ;; esac; done
    exit 0 ;;
  *" go-junit-report "*) exit "$STUB_REPORT_EXIT" ;;
  *" gocover-cobertura "*) exit 0 ;;
esac
exit 2
`

func unitCommands(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile("../.ci-cd.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Stages struct {
			Unit struct {
				Commands []string `json:"commands"`
			} `json:"unit"`
		} `json:"stages"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg.Stages.Unit.Commands
}

func TestGoTestFailureFailsTheUnitStage(t *testing.T) {
	commands := unitCommands(t)
	cases := []struct {
		name              string
		testExit, repExit int
		out               string
		fails             bool
	}{
		{"go test passes", 0, 0, "ok\n", false},
		{"go test dies with no output", 1, 0, "", true},
		{"stale go.mod", 1, 0, "go: updates to go.mod needed\n", true},
		{"a test fails", 1, 1, "--- FAIL: TestX\nFAIL\n", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, sub := range []string{"bin", "reports"} {
				if err := os.Mkdir(filepath.Join(dir, sub), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(dir, "bin", "go"), []byte(stubGo), 0o755); err != nil {
				t.Fatal(err)
			}
			cover := filepath.Join(dir, "reports", "unit.cover")
			if err := os.WriteFile(cover, []byte("stale\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			env := append(os.Environ(),
				"PATH="+filepath.Join(dir, "bin")+":"+os.Getenv("PATH"),
				"STUB_TEST_EXIT="+strconv.Itoa(c.testExit),
				"STUB_REPORT_EXIT="+strconv.Itoa(c.repExit),
				"STUB_TEST_OUT="+c.out,
			)
			// ci runs the commands in order and stops at the first failure.
			failed := false
			for _, command := range commands {
				cmd := exec.Command("sh", "-c", command)
				cmd.Dir = dir
				cmd.Env = env
				if err := cmd.Run(); err != nil {
					failed = true
					break
				}
			}
			if failed != c.fails {
				t.Errorf("stage failed = %v, want %v", failed, c.fails)
			}
			if data, err := os.ReadFile(cover); err == nil && string(data) == "stale\n" {
				t.Error("the earlier run's .cover file is still there")
			}
		})
	}
}
