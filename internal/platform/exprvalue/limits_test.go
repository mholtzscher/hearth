package exprvalue_test

import (
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/internal/platform/exprvalue"
)

func TestSourceAndASTBounds(t *testing.T) {
	t.Parallel()
	for _, count := range []int{4096, 4097} {
		_, err := exprvalue.CompileJSON("1" + strings.Repeat(" ", count-1))
		if count == 4096 {
			if err != nil {
				t.Fatal(err)
			}
		} else {
			failureCode(t, err, "expression_limit")
		}
	}
	// A balanced sum has 2*n-1 nodes. The array adds one and +1 adds two.
	var balanced func(int) string
	balanced = func(leaves int) string {
		if leaves == 1 {
			return "1"
		}
		return "(" + balanced(leaves/2) + "+" + balanced(leaves-leaves/2) + ")"
	}
	if _, err := exprvalue.CompileJSON("[" + balanced(127) + ",+1]"); err != nil {
		t.Fatalf("256 nodes rejected: %v", err)
	}
	if _, err := exprvalue.CompileJSON("[" + balanced(128) + ",1]"); err == nil {
		t.Fatal("257 nodes accepted")
	} else {
		failureCode(t, err, "expression_limit")
	}
}
