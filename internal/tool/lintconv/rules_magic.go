package lintconv

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"

	"github.com/hcd233/aris-mass/internal/common/enum"
)

func (c *checker) checkMagicValues() {
	for _, file := range c.files {
		if !isMagicScanPath(file.Path) || isMagicExcludedPath(file.Path) {
			continue
		}
		c.checkMagicLiterals(file)
		c.checkAnonymousStructs(file)
	}
}

func (c *checker) checkMagicLiterals(file SourceFile) {
	isClient := isClientPath(file.Path) && !strings.HasSuffix(file.Path, convCheckSuffixTestGo)
	ast.PreorderStack(file.File, nil, func(node ast.Node, stack []ast.Node) bool {
		switch current := node.(type) {
		case *ast.GenDecl:
			return current.Tok != token.CONST && current.Tok != token.IMPORT
		case *ast.BasicLit:
			if field, ok := stack[len(stack)-1].(*ast.Field); !ok || field.Tag != current {
				c.checkMagicBasicLit(file, current, isClient)
			}
		case *ast.BinaryExpr:
			c.checkMagicDuration(file, current)
		}
		return true
	})
}

func (c *checker) checkMagicBasicLit(file SourceFile, lit *ast.BasicLit, isClient bool) {
	if isClient {
		switch lit.Kind {
		case token.STRING:
			c.report(file, lit, enum.SeverityError, ruleMagicString, convCheckMsgMagicString)
		case token.INT, token.FLOAT, token.IMAG:
			c.report(file, lit, enum.SeverityError, ruleMagicNumber, convCheckMsgMagicNumber)
		}
		return
	}
	if isLoggerMessageLiteral(file, lit) {
		return
	}
	if lit.Kind == token.INT {
		value, err := strconv.Atoi(lit.Value)
		if err == nil && value >= convCheckMagicNumberThreshold {
			c.report(file, lit, enum.SeverityError, ruleMagicNumber, convCheckMsgMagicNumber)
		}
		return
	}
	if lit.Kind != token.STRING || !isUnder(file.Path, convCheckPathInternal) || strings.HasPrefix(lit.Value, convCheckBacktickPrefix) {
		return
	}
	value, err := strconv.Unquote(lit.Value)
	if err != nil || value == convCheckEmptyString || len(value) < 2 || strings.HasPrefix(value, convCheckPrefixBracket) || !isMagicStringContext(file, lit) {
		return
	}
	c.report(file, lit, enum.SeverityError, ruleMagicString, convCheckMsgMagicString)
}

func (c *checker) checkMagicDuration(file SourceFile, expr *ast.BinaryExpr) {
	if expr.Op != token.MUL {
		return
	}
	if _, ok := expr.X.(*ast.BasicLit); !ok {
		return
	}
	receiver, _, ok := selectorName(expr.Y)
	if ok && receiver == convCheckRecvTime {
		c.report(file, expr, enum.SeverityError, ruleMagicDuration, convCheckMsgMagicDuration)
	}
}

func (c *checker) checkAnonymousStructs(file SourceFile) {
	if !isUnder(file.Path, convCheckPathInternal) && !isUnder(file.Path, convCheckPathCMD) || strings.HasSuffix(file.Path, convCheckSuffixTestGo) {
		return
	}
	ast.Inspect(file.File, func(node ast.Node) bool {
		switch current := node.(type) {
		case *ast.TypeSpec:
			return false
		case *ast.StructType:
			if current.Fields == nil || len(current.Fields.List) == 0 {
				return true
			}
			c.report(file, current, enum.SeverityError, ruleAnonymousStruct, convCheckMsgAnonymousStruct)
		}
		return true
	})
}

func isClientPath(path string) bool {
	return isUnder(path, convCheckPathCMDClient) || isUnder(path, convCheckPathInternalClient)
}

func isMagicScanPath(path string) bool {
	return isUnder(path, convCheckPathInternal) || isUnder(path, convCheckPathCMD)
}

func isMagicExcludedPath(path string) bool {
	excluded := []string{
		convCheckPathConstant,
		convCheckPathCommonEnum,
		convCheckPathIerr,
		convCheckPathEnum,
		convCheckPathConfig,
		convCheckPathRouter,
	}
	for _, prefix := range excluded {
		if isUnder(path, prefix) {
			return true
		}
	}
	return false
}

func isConstLiteral(file SourceFile, lit *ast.BasicLit) bool {
	return hasAncestor(file, lit, func(node ast.Node) bool {
		decl, ok := node.(*ast.GenDecl)
		return ok && decl.Tok == token.CONST
	})
}

func isImportLiteral(file SourceFile, lit *ast.BasicLit) bool {
	return hasAncestor(file, lit, func(node ast.Node) bool {
		_, ok := node.(*ast.ImportSpec)
		return ok
	})
}

func isStructTagLiteral(file SourceFile, lit *ast.BasicLit) bool {
	return hasAncestor(file, lit, func(node ast.Node) bool {
		field, ok := node.(*ast.Field)
		return ok && field.Tag == lit
	})
}

func isLoggerMessageLiteral(file SourceFile, lit *ast.BasicLit) bool {
	return hasAncestor(file, lit, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 || call.Args[0] != lit {
			return false
		}
		_, method, ok := selectorName(call.Fun)
		return ok && isLoggerMethod(method)
	})
}

func hasAncestor(file SourceFile, target ast.Node, match func(ast.Node) bool) bool {
	found := false
	var stack []ast.Node
	ast.Inspect(file.File, func(node ast.Node) bool {
		if node == nil {
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			return true
		}
		for _, ancestor := range stack {
			if node == target && match(ancestor) {
				found = true
				return false
			}
		}
		stack = append(stack, node)
		return !found
	})
	return found
}

func parentOf(file SourceFile, target ast.Node) ast.Node {
	var parent ast.Node
	var stack []ast.Node
	ast.Inspect(file.File, func(node ast.Node) bool {
		if node == nil {
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			return true
		}
		if node == target {
			if len(stack) > 0 {
				parent = stack[len(stack)-1]
			}
			return false
		}
		stack = append(stack, node)
		return true
	})
	return parent
}

func isMagicStringContext(file SourceFile, lit *ast.BasicLit) bool {
	if isIgnoredMagicStringLiteral(file, lit) {
		return false
	}
	parent := parentOf(file, lit)
	switch current := parent.(type) {
	case *ast.AssignStmt:
		return true
	case *ast.ReturnStmt:
		return true
	case *ast.CaseClause:
		return true
	case *ast.BinaryExpr:
		return current.Op == token.EQL || current.Op == token.NEQ
	case *ast.CompositeLit:
		return true
	case *ast.KeyValueExpr:
		return true
	case *ast.CallExpr:
		return true
	default:
		return false
	}
}

func isIgnoredMagicStringLiteral(file SourceFile, lit *ast.BasicLit) bool {
	return hasAncestor(file, lit, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return false
		}
		return isIgnoredMagicStringCall(call) || isHumaSchemaNameArg(call, lit)
	})
}

func isIgnoredMagicStringCall(call *ast.CallExpr) bool {
	receiver, method, ok := selectorName(call.Fun)
	if !ok {
		method, ok = selectorMethodName(call.Fun)
		return ok && isLoggerMethod(method)
	}
	if receiver == convCheckRecvIerr && (method == convCheckIerrWrap || method == convCheckIerrWrapf) {
		return true
	}
	if receiver == convCheckRecvIerr && (method == convCheckIerrNew || method == convCheckIerrNewf) {
		return true
	}
	if (receiver == convCheckRecvLogger || receiver == convCheckRecvLog) && isLoggerMethod(method) {
		return true
	}
	if receiver == convCheckRecvZap {
		return true
	}
	if receiver == convCheckRecvReflect && method == convCheckMethodTypeFor {
		return true
	}
	return false
}

func isHumaSchemaNameArg(call *ast.CallExpr, lit *ast.BasicLit) bool {
	method, ok := selectorMethodName(call.Fun)
	if !ok || method != convCheckMethodSchema || len(call.Args) < 3 {
		return false
	}
	return call.Args[2] == lit
}
