package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// golangci-lint reports scores in the diagnostic text in v2.14.
var scorePatterns = map[string]*regexp.Regexp{
	"cyclop":   regexp.MustCompile(`^calculated cyclomatic complexity for function .+ is ([0-9]+), max is [0-9]+$`),
	"gocognit": regexp.MustCompile("^cognitive complexity ([0-9]+) of func `.+` is high \\(> [0-9]+\\)$"),
}

type issue struct {
	FromLinter string
	Text       string
	Pos        token.Position
}

type functionMetric struct {
	linter   string
	path     string
	function string
}

type finding struct {
	metric functionMetric
	score  int
	issue  issue
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: go run ./scripts/go-complexity <base-commit>")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	passed, err := check(ctx, os.Args[1])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if !passed {
		os.Exit(1)
	}
	fmt.Println("Go complexity ratchet passed.")
}

func check(ctx context.Context, ref string) (bool, error) {
	root, err := os.Getwd()
	if err != nil {
		return false, err
	}
	base, cleanup, err := snapshot(ctx, root, ref)
	if err != nil {
		return false, err
	}
	defer cleanup()

	config := filepath.Join(root, ".golangci.yml")
	previous, err := analyze(ctx, base, config)
	if err != nil {
		return false, fmt.Errorf("analyze base %s: %w", ref, err)
	}
	current, err := analyze(ctx, root, config)
	if err != nil {
		return false, fmt.Errorf("analyze working tree: %w", err)
	}

	// Multiple init or blank declarations can share a name. Spend the
	// smallest sufficient allowance once, regardless of declaration order.
	allowed := make(map[functionMetric][]int, len(previous))
	for _, entry := range previous {
		allowed[entry.metric] = append(allowed[entry.metric], entry.score)
	}
	for _, scores := range allowed {
		slices.Sort(scores)
	}
	passed := true
	for _, entry := range current {
		scores := allowed[entry.metric]
		if i, _ := slices.BinarySearch(scores, entry.score); i < len(scores) {
			allowed[entry.metric] = slices.Delete(scores, i, i+1)
			continue
		}
		passed = false
		fmt.Printf("%s:%d: %s: %s", entry.metric.path, entry.issue.Pos.Line, entry.metric.linter, entry.issue.Text)
		if len(scores) > 0 {
			fmt.Printf(" (base score: %d)", scores[len(scores)-1])
		}
		fmt.Println()
	}
	return passed, nil
}

func snapshot(ctx context.Context, root, ref string) (string, func(), error) {
	tree, err := command(ctx, root, "git", "rev-parse", "--verify", "--end-of-options", ref+"^{tree}")
	if err != nil {
		return "", nil, err
	}
	dir, err := os.MkdirTemp("", "goldfin-complexity-")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	base := filepath.Join(dir, "tree")
	if err := os.Mkdir(base, 0o700); err != nil {
		cleanup()
		return "", nil, err
	}
	archive := filepath.Join(dir, "base.tar")
	if _, err := command(ctx, root, "git", "archive", "--output", archive, strings.TrimSpace(string(tree))); err != nil {
		cleanup()
		return "", nil, err
	}
	if _, err := command(ctx, base, "tar", "-xf", archive); err != nil {
		cleanup()
		return "", nil, err
	}
	return base, cleanup, nil
}

func command(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // Fixed Git and tar commands use local paths and a verified tree ID.
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("%s: %w: %s", name, err, output)
	}
	return output, nil
}

func analyze(ctx context.Context, dir, config string) ([]finding, error) {
	const issuesExit = 10
	//nolint:gosec // The config path is built from the working directory.
	cmd := exec.CommandContext(ctx, "golangci-lint", "run", "--config", config, "--enable-only=cyclop,gocognit",
		"--tests=false", "--path-mode=abs", "--max-issues-per-linter=0", "--max-same-issues=0",
		"--uniq-by-line=false", "--output.text.path=", "--output.json.path=stdout",
		"--show-stats=false", "--issues-exit-code="+strconv.Itoa(issuesExit), "--allow-serial-runners")
	cmd.Dir = dir
	cmd.Stderr = os.Stderr
	output, err := cmd.Output()
	var exitErr *exec.ExitError
	if err != nil && (!errors.As(err, &exitErr) || exitErr.ExitCode() != issuesExit) {
		return nil, fmt.Errorf("golangci-lint: %w", err)
	}
	var report struct{ Issues []issue }
	if err := json.Unmarshal(output, &report); err != nil {
		return nil, fmt.Errorf("read golangci-lint JSON: %w", err)
	}
	findings := make([]finding, 0, len(report.Issues))
	for _, diagnostic := range report.Issues {
		entry, err := readFinding(dir, diagnostic)
		if err != nil {
			return nil, err
		}
		findings = append(findings, entry)
	}
	return findings, nil
}

func readFinding(dir string, diagnostic issue) (finding, error) {
	pattern := scorePatterns[diagnostic.FromLinter]
	if pattern == nil {
		return finding{}, fmt.Errorf("%s: %s: %s", diagnostic.Pos, diagnostic.FromLinter, diagnostic.Text)
	}
	match := pattern.FindStringSubmatch(diagnostic.Text)
	if match == nil {
		return finding{}, fmt.Errorf("unrecognized %s diagnostic: %s", diagnostic.FromLinter, diagnostic.Text)
	}
	score, err := strconv.Atoi(match[1])
	if err != nil {
		return finding{}, err
	}
	path, err := filepath.Rel(dir, diagnostic.Pos.Filename)
	if err != nil {
		return finding{}, err
	}
	name, err := functionName(diagnostic.Pos)
	if err != nil {
		return finding{}, err
	}
	return finding{functionMetric{diagnostic.FromLinter, path, name}, score, diagnostic}, nil
}

func functionName(pos token.Position) (string, error) {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, pos.Filename, nil, parser.SkipObjectResolution)
	if err != nil {
		return "", err
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && files.PositionFor(fn.Pos(), false).Offset == pos.Offset {
			return declarationName(files, fn)
		}
	}
	return "", fmt.Errorf("%s: expected a function declaration", pos)
}

func declarationName(files *token.FileSet, fn *ast.FuncDecl) (string, error) {
	var printed bytes.Buffer
	if fn.Recv != nil {
		err := format.Node(&printed, files, fn.Recv.List[0].Type)
		return printed.String() + "." + fn.Name.Name, err
	}
	return fn.Name.Name, nil
}
