package purifier

import (
	"os/exec"
	"strings"
	"testing"
)

func TestRootPackageIsFrameworkFree(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	for path := range strings.SplitSeq(string(out), "\n") {
		if path == "go.laravel.com" || strings.HasPrefix(path, "go.laravel.com/") {
			t.Errorf("root package depends on %s", path)
		}
	}
}
