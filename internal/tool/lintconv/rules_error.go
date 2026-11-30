package lintconv

import (
	"go/ast"
	"strings"

	"github.com/hcd233/aris-mass/internal/common/enum"
)

func (c *checker) checkErrorHandling() {
	for _, file := range c.files {
		c.checkDeprecatedConstantErrors(file)
		c.checkForwardingConstants(file)
	}
}

func (c *checker) checkDeprecatedConstantErrors(file SourceFile) {
	if !isUnder(file.Path, convCheckPathInternal) || file.Path == convCheckPathErrorGo {
		return
	}
	inspectFile(file, func(node ast.Node) {
		selector, ok := node.(*ast.SelectorExpr)
		if !ok {
			return
		}
		ident, ok := selector.X.(*ast.Ident)
		if !ok || ident.Name != convCheckIdentConstant || !strings.HasPrefix(selector.Sel.Name, convCheckPrefixErr) || strings.HasPrefix(selector.Sel.Name, convCheckErrorPrefix) {
			return
		}
		c.report(file, selector, enum.SeverityError, ruleErrorDeprecatedConstant, convCheckMsgDeprecatedConstErr)
	})
}

func (c *checker) checkForwardingConstants(file SourceFile) {
	if !isConstantOrEnumPath(file.Path) || strings.HasSuffix(file.Path, convCheckSuffixTestGo) {
		return
	}
	for _, decl := range file.File.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok.String() != convCheckTokConst {
			continue
		}
		for _, spec := range gen.Specs {
			valueSpec, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for _, value := range valueSpec.Values {
				selector, ok := value.(*ast.SelectorExpr)
				if !ok {
					continue
				}
				if _, ok := selector.X.(*ast.Ident); ok {
					c.report(file, valueSpec, enum.SeverityError, ruleConstantForwarding, convCheckMsgForwardingConst)
				}
			}
		}
	}
}

func isConstantOrEnumPath(path string) bool {
	return isUnder(path, convCheckPathConstant) || isUnder(path, convCheckPathCommonEnum) || isUnder(path, convCheckPathEnum)
}
