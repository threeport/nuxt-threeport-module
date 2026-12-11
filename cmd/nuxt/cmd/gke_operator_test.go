package cmd

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// The plugin is run by a person, who acts on a GKE cluster with their own
// gcloud login. Threeport holds a process that does not say so to the
// controllers' policy, which never uses a gcloud login, so every command that
// reaches the GKE cluster of a genesis control plane, whose GCP provider stores
// no credentials, fails. `tptctl nuxt install` failed this way against
// threeport v0.7.0-rc.10 (#9). tptctl starts each plugin as a separate process,
// so its own declaration does not reach the plugin.
//
// The install job a control plane runs from the plugin image is a control plane
// component, not a person, so it must keep the controller policy. The job
// announces itself with the ModuleInstallJobEnv environment variable.
//
// Threeport does not expose which kind of caller a process declared, so this
// checks the structure of Execute in root.go, as tptctl's own test checks its
// source. Execute must have, as one of its top-level statements and before the
// statement that runs rootCmd:
//
//	if os.Getenv(<pkg>.ModuleInstallJobEnv) == "" {
//		kube.AuthenticateToGkeAsOperator()
//	}
//
// and no other call to kube.AuthenticateToGkeAsOperator. The condition and the
// call's place inside it are checked, so inverting the condition, moving the
// call out of the if, putting it in an else, or adding a second call that is
// not guarded all fail.
func TestPluginAuthenticatesToGkeAsAnOperator(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "root.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}

	var execute *ast.FuncDecl
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == "Execute" {
			execute = fn
		}
	}
	if execute == nil || execute.Body == nil {
		t.Fatal("Execute not found in root.go")
	}

	// the one place a call may be: inside the guard, which runs for a person
	// and not for the install job
	guardAt, runAt := -1, -1
	for i, stmt := range execute.Body.List {
		if guardAt < 0 && isOperatorGuard(stmt) {
			guardAt = i
		}
		if runAt < 0 && callsIn(stmt, "rootCmd", "Execute") > 0 {
			runAt = i
		}
	}

	if got := callsIn(execute.Body, "kube", "AuthenticateToGkeAsOperator"); got == 0 {
		t.Fatal("Execute does not call kube.AuthenticateToGkeAsOperator(), so the plugin runs as a controller")
	} else if got > 1 {
		t.Errorf("Execute calls kube.AuthenticateToGkeAsOperator() %d times, want one, inside the guard", got)
	}
	if runAt < 0 {
		t.Fatal("Execute does not run rootCmd")
	}
	if guardAt < 0 {
		t.Fatal(`Execute does not have a top-level statement of the form
	if os.Getenv(<pkg>.ModuleInstallJobEnv) == "" {
		kube.AuthenticateToGkeAsOperator()
	}
so it either does not declare an operator, or declares one for the in-cluster install job too`)
	}
	if guardAt > runAt {
		t.Error("Execute declares an operator after running a command, which is too late")
	}
}

// isOperatorGuard reports whether a statement is
//
//	if os.Getenv(<pkg>.ModuleInstallJobEnv) == "" {
//		kube.AuthenticateToGkeAsOperator()
//	}
//
// with no init statement and no else branch, and a body that calls
// AuthenticateToGkeAsOperator.
func isOperatorGuard(stmt ast.Stmt) bool {
	ifStmt, ok := stmt.(*ast.IfStmt)
	if !ok || ifStmt.Init != nil || ifStmt.Else != nil {
		return false
	}

	// os.Getenv(<pkg>.ModuleInstallJobEnv) == ""
	cond, ok := ifStmt.Cond.(*ast.BinaryExpr)
	if !ok || cond.Op != token.EQL {
		return false
	}
	empty, ok := cond.Y.(*ast.BasicLit)
	if !ok || empty.Kind != token.STRING || empty.Value != `""` {
		return false
	}
	getenv, ok := cond.X.(*ast.CallExpr)
	if !ok || !isSelector(getenv.Fun, "os", "Getenv") || len(getenv.Args) != 1 {
		return false
	}
	env, ok := getenv.Args[0].(*ast.SelectorExpr)
	if !ok || env.Sel.Name != "ModuleInstallJobEnv" {
		return false
	}

	return callsIn(ifStmt.Body, "kube", "AuthenticateToGkeAsOperator") == 1
}

// callsIn counts the calls to <pkg>.<name> anywhere inside a node.
func callsIn(node ast.Node, pkg, name string) int {
	count := 0
	ast.Inspect(node, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && isSelector(call.Fun, pkg, name) {
			count++
		}
		return true
	})
	return count
}

// isSelector reports whether an expression is <pkg>.<name>.
func isSelector(expr ast.Expr, pkg, name string) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	ident, ok := sel.X.(*ast.Ident)
	return ok && ident.Name == pkg
}
