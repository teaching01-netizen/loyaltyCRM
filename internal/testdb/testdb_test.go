package testdb

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The skip/fail paths cannot be asserted against the running test's own
// *testing.T (Skip would skip this test, Fatalf would fail it), so each
// test re-executes the test binary as a probe child with the env var
// unset. The child calls Open/Require, which records its outcome in the
// child's exit status and verbose output; the parent asserts on that.
// No database is needed (or contacted) for either path.

const probeEnv = "TESTDB_TEST_PROBE"

func TestOpenSkipsWithoutEnv(t *testing.T) {
	if os.Getenv(probeEnv) == "open" {
		Open(t)
		t.Fatal("Open returned a pool with the test database URL unset")
	}
	out, err := runProbe(t, "open", "TestOpenSkipsWithoutEnv")
	if err != nil {
		t.Fatalf("probe child: %v\n%s", err, out)
	}
	if !strings.Contains(out, "--- SKIP") || !strings.Contains(out, "TEST_DATABASE_URL not set") {
		t.Fatalf("probe child did not report a skip:\n%s", out)
	}
}

// The MaxConns value itself is only reachable with a real database;
// without TEST_DATABASE_URL this pins the skip semantics OpenWithMaxConns
// shares with Open.
func TestOpenWithMaxConnsSkipsWithoutEnv(t *testing.T) {
	if os.Getenv(probeEnv) == "openmax" {
		OpenWithMaxConns(t, 24)
		t.Fatal("OpenWithMaxConns returned a pool with the test database URL unset")
	}
	out, err := runProbe(t, "openmax", "TestOpenWithMaxConnsSkipsWithoutEnv")
	if err != nil {
		t.Fatalf("probe child: %v\n%s", err, out)
	}
	if !strings.Contains(out, "--- SKIP") || !strings.Contains(out, "TEST_DATABASE_URL not set") {
		t.Fatalf("probe child did not report a skip:\n%s", out)
	}
}

func TestRequireFailsWithoutEnv(t *testing.T) {
	if os.Getenv(probeEnv) == "require" {
		Require(t)
		t.Fatal("Require returned a pool with the test database URL unset")
	}
	out, err := runProbe(t, "require", "TestRequireFailsWithoutEnv")
	if err == nil {
		t.Fatalf("probe child passed, want Require to fail:\n%s", out)
	}
	if !strings.Contains(out, "--- FAIL") || !strings.Contains(out, "TEST_DATABASE_URL not set") {
		t.Fatalf("probe child failed for an unexpected reason:\n%s", out)
	}
}

// runProbe re-executes this test binary running only name, with
// TEST_DATABASE_URL removed from the environment and the probe env set.
func runProbe(t *testing.T, probe, name string) (string, error) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run", "^"+name+"$", "-test.v", "-test.count=1")
	var env []string
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "TEST_DATABASE_URL=") || strings.HasPrefix(e, probeEnv+"=") {
			continue
		}
		env = append(env, e)
	}
	cmd.Env = append(env, probeEnv+"="+probe)
	out, err := cmd.CombinedOutput()
	return string(out), err
}
