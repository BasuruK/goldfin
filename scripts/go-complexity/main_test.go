package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRejectsWorsenedComplexityAfterLineMove(t *testing.T) {
	repo := fixture(t, flatFunction("legacy", 10))
	writeFile(t, repo.dir, "fixture.go", "\n\n"+flatFunction("legacy", 11))
	got, err := repo.check(t)
	if err == nil || !strings.Contains(got, "legacy is 12, max is 10") ||
		!strings.Contains(got, "base score: 11") {
		t.Fatalf("expected cyclop to reject the increase from 11 to 12, got %v\n%s", err, got)
	}
	t.Log(strings.TrimSpace(got))
}

func TestNewFunctionCannotInheritDebtAtOldLine(t *testing.T) {
	repo := fixture(t, flatFunction("legacy", 10))
	legacy := strings.TrimPrefix(flatFunction("legacy", 10), "package fixture\n\n")
	writeFile(t, repo.dir, "fixture.go", flatFunction("newFunction", 10)+"\n"+legacy)
	got, err := repo.check(t)
	if err == nil || !strings.Contains(got, "newFunction is 11, max is 10") ||
		strings.Contains(got, "legacy is 11") || strings.Contains(got, "base score") {
		t.Fatalf("expected only the new function to exceed the allowance, got %v\n%s", err, got)
	}
	t.Log(strings.TrimSpace(got))
}

func TestReportsBothMetricsOnTheSameDeclaration(t *testing.T) {
	repo := fixture(t, "package fixture\n")
	writeFile(t, repo.dir, "fixture.go", nestedFunction(6, 4))
	got, err := repo.check(t)
	if err == nil || !strings.Contains(got, "cyclop: calculated cyclomatic complexity for function nested is 11, max is 10") ||
		!strings.Contains(got, "gocognit: cognitive complexity 25 of func") {
		t.Fatalf("expected both metrics for the nested function, got %v\n%s", err, got)
	}
	t.Log(strings.TrimSpace(got))
}

func TestAcceptsLowerDebtExactLimitsAndComplexTests(t *testing.T) {
	repo := fixture(t, flatFunction("legacy", 12))
	writeFile(t, repo.dir, "fixture.go", "\n\n"+flatFunction("legacy", 11)+
		strings.TrimPrefix(nestedFunction(5, 0), "package fixture\n\n")+
		strings.TrimPrefix(flatFunction("atLimit", 9), "package fixture\n\n"))
	writeFile(t, repo.dir, "fixture_test.go", nestedFunction(10, 0))
	if got, err := repo.check(t); err != nil {
		t.Fatalf("expected lower debt, scores at the limits and _test.go to pass, got %v\n%s", err, got)
	}
}

func TestRepeatedInitAllowances(t *testing.T) {
	initFunc := func(n int) string {
		return "func init() {\n" + strings.Repeat("if true { return }\n", n) + "}\n"
	}
	const header = "package fixture\n"
	repo := fixture(t, header+initFunc(12))
	writeFile(t, repo.dir, "fixture.go", header+initFunc(12)+initFunc(12))
	if got, err := repo.check(t); err == nil || strings.Count(got, "init is 13") != 1 {
		t.Errorf("expected only the extra init to fail, got %v\n%s", err, got)
	}
	writeFile(t, repo.dir, "fixture.go", header+initFunc(11))
	if got, err := repo.check(t); err != nil {
		t.Errorf("expected an improved init to pass, got %v\n%s", err, got)
	}
}

type fixtureRepo struct {
	dir  string
	base string
}

func fixture(t *testing.T, source string) fixtureRepo {
	t.Helper()
	if _, err := exec.LookPath("golangci-lint"); err != nil {
		t.Skip("golangci-lint is required for the complexity fixture")
	}
	dir := t.TempDir()
	writeFile(t, dir, "go.mod", "module example.com/fixture\n\ngo 1.23\n")
	writeFile(t, dir, "fixture.go", source)
	config, err := os.ReadFile("../../.golangci.yml")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, ".golangci.yml", string(config))
	git(t, dir, "init", "--quiet")
	git(t, dir, "add", ".")
	return fixtureRepo{dir: dir, base: git(t, dir, "write-tree")}
}

func (repo fixtureRepo) check(t *testing.T) (string, error) {
	t.Helper()
	helper, err := filepath.Abs("main.go")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "go", "run", helper, repo.base) //nolint:gosec // Both arguments come from the test fixture.
	cmd.Dir = repo.dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func flatFunction(name string, branches int) string {
	return "package fixture\n\n" + fmt.Sprintf("func %s(ok bool) {\n", name) +
		strings.Repeat("\tif ok {\n\t\treturn\n\t}\n", branches) + "}\n"
}

func nestedFunction(depth, extraBranches int) string {
	return "package fixture\n\nfunc nested(ok bool) {\n" +
		strings.Repeat("if ok {\n}\n", extraBranches) +
		strings.Repeat("if ok {\n", depth) + strings.Repeat("}\n", depth) + "}\n"
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...) //nolint:gosec // The test supplies fixed Git arguments.
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil { //nolint:gosec // Fixture file names are literals.
		t.Fatal(err)
	}
}
