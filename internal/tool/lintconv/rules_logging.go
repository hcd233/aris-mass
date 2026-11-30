package lintconv

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"
	"unicode"

	"github.com/hcd233/aris-mass/internal/common/enum"
)

func (c *checker) checkLogging() {
	for _, file := range c.files {
		zapAliases := zapImportAliases(file)
		inspectFile(file, func(node ast.Node) {
			switch current := node.(type) {
			case *ast.FuncType:
				c.checkZapLoggerParams(file, current.Params, zapAliases)
			case *ast.StructType:
				c.checkZapLoggerFields(file, current.Fields, zapAliases)
			case *ast.CallExpr:
				if !isUnder(file.Path, convCheckPathInternal) {
					return
				}
				c.checkLoggerPrefix(file, current)
				c.checkLogMessageFormat(file, current)
				c.checkLogMessageChinese(file, current)
				c.checkSensitiveZapString(file, current)
			}
		})
	}
}

func (c *checker) checkZapLoggerParams(file SourceFile, fields *ast.FieldList, zapAliases map[string]bool) {
	if fields == nil || len(zapAliases) == 0 {
		return
	}
	for _, field := range fields.List {
		if isZapLoggerType(field.Type, zapAliases) {
			c.report(file, field, enum.SeverityError, ruleLoggingZapLoggerParam, convCheckMsgZapLoggerParam)
		}
	}
}

func (c *checker) checkZapLoggerFields(file SourceFile, fields *ast.FieldList, zapAliases map[string]bool) {
	if fields == nil || len(zapAliases) == 0 {
		return
	}
	for _, field := range fields.List {
		if isZapLoggerType(field.Type, zapAliases) {
			c.report(file, field, enum.SeverityError, ruleLoggingZapLoggerField, convCheckMsgZapLoggerField)
		}
	}
}

func zapImportAliases(file SourceFile) map[string]bool {
	aliases := make(map[string]bool)
	for _, imp := range file.File.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil || path != convCheckImportZap {
			continue
		}
		name := convCheckRecvZap
		if imp.Name != nil {
			name = imp.Name.Name
		}
		if name == "_" || name == "." {
			continue
		}
		aliases[name] = true
	}
	return aliases
}

func isZapLoggerType(expr ast.Expr, zapAliases map[string]bool) bool {
	if variadic, ok := expr.(*ast.Ellipsis); ok {
		expr = variadic.Elt
	}
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	selector, ok := expr.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != convCheckTypeLogger {
		return false
	}
	ident, ok := selector.X.(*ast.Ident)
	return ok && zapAliases[ident.Name]
}

func isLoggerCall(call *ast.CallExpr) (string, bool) {
	// Direct: logger.Info(...)
	receiver, method, ok := selectorName(call.Fun)
	if ok && receiver == convCheckRecvLogger && isLoggerMethod(method) && len(call.Args) > 0 {
		literal, ok := call.Args[0].(*ast.BasicLit)
		if !ok || literal.Kind != token.STRING {
			return "", false
		}
		message, err := strconv.Unquote(literal.Value)
		if err != nil {
			return "", false
		}
		return message, true
	}
	// Chained: logger.WithCtx(...).Info(...) or logger.WithFCtx(...).Info(...)
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || !isLoggerMethod(sel.Sel.Name) || len(call.Args) == 0 {
		return "", false
	}
	inner, ok := sel.X.(*ast.CallExpr)
	if !ok {
		return "", false
	}
	innerRecv, innerMethod, ok := selectorName(inner.Fun)
	if !ok || innerRecv != convCheckRecvLogger || (innerMethod != convCheckLogWithCtx && innerMethod != convCheckLogWithFCtx) {
		return "", false
	}
	literal, ok := call.Args[0].(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING {
		return "", false
	}
	message, err := strconv.Unquote(literal.Value)
	if err != nil {
		return "", false
	}
	return message, true
}

func (c *checker) checkLoggerPrefix(file SourceFile, call *ast.CallExpr) {
	message, ok := isLoggerCall(call)
	if !ok {
		return
	}
	if !strings.HasPrefix(message, convCheckPrefixBracket) {
		c.report(file, call.Args[0].(*ast.BasicLit), enum.SeverityWarning, ruleLoggingPrefix, convCheckMsgShouldPrefix)
	}
}

func (c *checker) checkLogMessageFormat(file SourceFile, call *ast.CallExpr) {
	message, ok := isLoggerCall(call)
	if !ok {
		return
	}
	if !strings.HasPrefix(message, convCheckPrefixBracket) {
		return
	}
	_, after, found := strings.Cut(message, "]")
	if !found {
		return
	}
	if after == "" {
		c.report(file, call.Args[0].(*ast.BasicLit), enum.SeverityWarning, ruleLoggingFormat, convCheckMsgAfterModuleName)
		return
	}
	if after[0] != ' ' {
		c.report(file, call.Args[0].(*ast.BasicLit), enum.SeverityWarning, ruleLoggingFormat, convCheckMsgAfterModuleSpace)
		return
	}
	rest := strings.TrimLeft(after, " ")
	if rest == "" {
		c.report(file, call.Args[0].(*ast.BasicLit), enum.SeverityWarning, ruleLoggingFormat, convCheckMsgAfterModuleName)
		return
	}
	if !unicode.IsUpper(rune(rest[0])) {
		c.report(file, call.Args[0].(*ast.BasicLit), enum.SeverityWarning, ruleLoggingFormat, convCheckMsgMustStartUppercase)
	}
}

func (c *checker) checkLogMessageChinese(file SourceFile, call *ast.CallExpr) {
	message, ok := isLoggerCall(call)
	if !ok {
		return
	}
	if containsChinese(message) {
		c.report(file, call.Args[0].(*ast.BasicLit), enum.SeverityWarning, ruleLoggingChinese, convCheckMsgMustNotChinese)
	}
}

func containsChinese(s string) bool {
	for _, r := range s {
		if (r >= 0x4E00 && r <= 0x9FFF) ||
			(r >= 0x3400 && r <= 0x4DBF) ||
			(r >= 0xF900 && r <= 0xFAFF) ||
			(r >= 0x2E80 && r <= 0x2FDF) ||
			(r >= 0x3000 && r <= 0x303F) ||
			(r >= 0xFF00 && r <= 0xFFEF) {
			return true
		}
	}
	return false
}

func (c *checker) checkSensitiveZapString(file SourceFile, call *ast.CallExpr) {
	receiver, method, ok := selectorName(call.Fun)
	if !ok || receiver != convCheckRecvZap || method != convCheckMethodString || len(call.Args) < 2 {
		return
	}
	name := stringLiteral(call.Args[0])
	if !isSensitiveFieldName(name) || isAllowedSensitiveFieldName(name) {
		return
	}
	if containsMaskSecret(call.Args[1]) {
		return
	}
	c.report(file, call, enum.SeverityWarning, ruleLoggingSensitive, convCheckMsgUseMaskSecret)
}

func isLoggerMethod(method string) bool {
	switch method {
	case convCheckLogInfo, convCheckLogError, convCheckLogWarn, convCheckLogDebug:
		return true
	default:
		return false
	}
}

func stringLiteral(expr ast.Expr) string {
	literal, ok := expr.(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING {
		return ""
	}
	value, err := strconv.Unquote(literal.Value)
	if err != nil {
		return ""
	}
	return value
}

func isSensitiveFieldName(name string) bool {
	lower := strings.ToLower(name)
	return strings.Contains(lower, convCheckSensitiveAPIKey) ||
		strings.Contains(lower, convCheckSensitiveToken) ||
		strings.Contains(lower, convCheckSensitiveSecret) ||
		strings.Contains(lower, convCheckSensitivePassword)
}

func isAllowedSensitiveFieldName(name string) bool {
	lower := strings.ToLower(name)
	for _, item := range []string{convCheckAllowedAPIKeyName, convCheckAllowedTokenType, convCheckAllowedTokenExpir, convCheckAllowedSessionAPIKeyName} {
		if strings.Contains(lower, item) {
			return true
		}
	}
	return false
}

func containsMaskSecret(expr ast.Expr) bool {
	found := false
	ast.Inspect(expr, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		_, method, ok := selectorName(call.Fun)
		if ok && method == convCheckMethodMaskSecret {
			found = true
			return false
		}
		return true
	})
	return found
}
