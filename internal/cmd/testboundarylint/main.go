// Command testboundarylint checks the declared levels of repository Go tests.
package main

import (
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

type diagnostic struct {
	path    string
	line    int
	message string
}

func main() {
	if err := checkTree(".", os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func checkTree(root string, output io.Writer) error {
	directory, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer directory.Close()

	violations := 0
	err = fs.WalkDir(directory.FS(), ".", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path != "." && ignoredDirectory(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		source, readErr := directory.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		for _, problem := range checkFile(filepath.Join(root, path), source) {
			if _, writeErr := fmt.Fprintf(
				output,
				"%s:%d: %s\n",
				problem.path,
				problem.line,
				problem.message,
			); writeErr != nil {
				return writeErr
			}
			violations++
		}
		return nil
	})
	if err != nil {
		return err
	}
	if violations != 0 {
		return fmt.Errorf("test boundary lint: %d violations", violations)
	}
	return nil
}

func ignoredDirectory(name string) bool {
	return strings.HasPrefix(name, ".") || name == "vendor" || name == "node_modules" || name == "testdata"
}

func checkFile(path string, source []byte) []diagnostic {
	positions := token.NewFileSet()
	file, err := parser.ParseFile(positions, path, source, parser.ParseComments)
	if err != nil {
		return []diagnostic{{path: path, line: 1, message: "parse Go source: " + err.Error()}}
	}
	tagged, problems := checkConstraints(path, positions, file)
	if len(problems) != 0 || ast.IsGenerated(file) {
		return problems
	}
	hasSuffix := strings.HasSuffix(path, "_integration_test.go") || strings.HasSuffix(path, "_e2e_test.go")
	if tagged == hasSuffix {
		return nil
	}
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if ok && function.Recv == nil && isBehavior(function.Name.Name) {
			message := "non-unit behavior requires //go:build integration and an _integration_test.go or _e2e_test.go suffix"
			return []diagnostic{{path: path, line: 1, message: message}}
		}
	}
	return nil
}

func checkConstraints(path string, positions *token.FileSet, file *ast.File) (bool, []diagnostic) {
	var problems []diagnostic
	report := func(line int, message string) {
		problems = append(problems, diagnostic{path: path, line: line, message: message})
	}
	constraintCount := 0
	for _, comment := range buildComments(file) {
		line := positions.Position(comment.Pos()).Line
		expression, err := constraint.Parse(comment.Text)
		if err != nil {
			report(line, "invalid build constraint: "+err.Error())
			continue
		}
		if comment.Pos() > file.Package {
			report(line, "build constraint must precede package declaration")
		}
		tag, ok := expression.(*constraint.TagExpr)
		if !ok || tag.Tag != "integration" {
			report(line, "expected integration as the only build tag")
		}
		if constraint.IsGoBuild(comment.Text) {
			constraintCount++
		} else if constraintCount == 0 {
			report(line, "legacy build constraint must follow //go:build integration")
		}
	}
	if constraintCount > 1 {
		report(1, "expected at most one //go:build constraint")
	}
	return constraintCount == 1, problems
}

func buildComments(file *ast.File) []*ast.Comment {
	var comments []*ast.Comment
	for _, group := range file.Comments {
		for _, comment := range group.List {
			if constraint.IsGoBuild(comment.Text) || constraint.IsPlusBuild(comment.Text) {
				comments = append(comments, comment)
			}
		}
	}
	return comments
}

func isBehavior(name string) bool {
	if name == "TestMain" {
		return false
	}
	for _, prefix := range []string{"Test", "Benchmark", "Example", "Fuzz"} {
		rest, found := strings.CutPrefix(name, prefix)
		if found && (rest == "" || !unicode.IsLower([]rune(rest)[0])) {
			return true
		}
	}
	return false
}
