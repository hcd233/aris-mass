package lintconv

import (
	"cmp"
	"go/ast"
	"go/types"
	"path"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
)

func (c *checker) checkArchitecture() {
	for _, file := range c.files {
		c.checkArchitectureImports(file)
		c.checkArchitectureCalls(file)
		c.checkPassthroughWrappers(file)
		c.checkDTODependency(file)
	}
	c.checkPassthroughFuncs()
}

func (c *checker) checkArchitectureImports(file SourceFile) {
	for _, imp := range file.File.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		c.checkArchDatabaseModel(file, imp, path)
		c.checkArchDomainImports(file, imp, path)
		c.checkArchApplicationImports(file, imp, path)
		c.checkArchHandlerImports(file, imp, path)
	}
}

func (c *checker) checkArchDatabaseModel(file SourceFile, imp *ast.ImportSpec, path string) {
	if path == constant.ConvCheckImportDatabaseModel && !isDatabaseModelAllowedPath(file.Path) {
		c.report(file, imp, enum.SeverityError, constant.RuleDatabaseModelDependency, constant.ConvCheckMsgDatabaseModelDirect)
	}
}

func (c *checker) checkArchDomainImports(file SourceFile, imp *ast.ImportSpec, path string) {
	if !isUnder(file.Path, constant.ConvCheckPathDomain) {
		return
	}
	if strings.HasPrefix(path, constant.ConvCheckImportInfra) {
		c.report(file, imp, enum.SeverityError, constant.RuleDomainDependency, constant.ConvCheckMsgDomainInfra)
	}
	if path == constant.ConvCheckImportDTO {
		c.report(file, imp, enum.SeverityError, constant.RuleDomainDependency, constant.ConvCheckMsgDomainDTO)
	}
	if path == constant.ConvCheckImportUtil {
		c.report(file, imp, enum.SeverityError, constant.RuleDomainDependency, constant.ConvCheckMsgDomainUtil)
	}
}

func (c *checker) checkArchApplicationImports(file SourceFile, imp *ast.ImportSpec, path string) {
	if !isUnder(file.Path, constant.ConvCheckPathApp) {
		return
	}
	if isInfrastructureCacheImport(path) {
		c.report(file, imp, enum.SeverityError, constant.RuleApplicationDependency, constant.ConvCheckMsgAppInfraCache)
	}
	if isDeprecatedApplicationImport(path) {
		c.report(file, imp, enum.SeverityError, constant.RuleDeprecatedApplicationImport, constant.ConvCheckMsgDeprecatedAppImport)
	}
}

func (c *checker) checkArchHandlerImports(file SourceFile, imp *ast.ImportSpec, path string) {
	if !isUnder(file.Path, constant.ConvCheckPathHandler) {
		return
	}
	if strings.HasPrefix(path, constant.ConvCheckImportPathDomain) {
		c.report(file, imp, enum.SeverityWarning, constant.RuleHandlerDomainDirect, constant.ConvCheckMsgHandlerDomainDirect)
	}
	if strings.HasPrefix(path, constant.ConvCheckImportPathApp) && !isHandlerAllowedAppImport(path) {
		c.report(file, imp, enum.SeverityWarning, constant.RuleHandlerAppDirect, constant.ConvCheckMsgHandlerAppDirect)
	}
}

func (c *checker) checkArchitectureCalls(file SourceFile) {
	inspectFile(file, func(node ast.Node) {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return
		}
		receiver, method, ok := selectorName(call.Fun)
		if !ok {
			return
		}
		if isUnder(file.Path, constant.ConvCheckPathHandler) && isHandlerDBCall(receiver, method) {
			c.report(file, call, enum.SeverityError, constant.RuleHandlerDB, constant.ConvCheckMsgHandlerDB)
		}
		if isInterfaceLayerPath(file.Path) && receiver == constant.ConvCheckRecvContext && (method == constant.ConvCheckMethodBackground || method == constant.ConvCheckMethodTODO) {
			c.report(file, call, enum.SeverityError, constant.RuleRootContext, constant.ConvCheckMsgRootContext)
		}
		if receiver == constant.ConvCheckRecvDB && method == constant.ConvCheckMethodGetDBInstance && hasRootContextArg(call) {
			c.report(file, call, enum.SeverityError, constant.RuleDBRootContext, constant.ConvCheckMsgDBRootContext)
		}
	})
}

func (c *checker) checkPassthroughWrappers(file SourceFile) {
	if !isUnder(file.Path, constant.ConvCheckPathInternal) || isUnder(file.Path, constant.ConvCheckPathHandler) {
		return
	}
	for _, decl := range file.File.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Body == nil || fn.Name.Name == constant.ConvCheckFuncInit || len(fn.Body.List) != 1 {
			continue
		}
		ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
		if !ok || len(ret.Results) != 1 {
			continue
		}
		call, ok := ret.Results[0].(*ast.CallExpr)
		if !ok {
			continue
		}
		receiverName := receiverIdentName(fn)
		callReceiver, callMethod, ok := selectorName(call.Fun)
		if ok && receiverName != "" && callReceiver == receiverName && callMethod != "" {
			c.report(file, fn, enum.SeverityWarning, constant.RulePassthrough, constant.ConvCheckMsgPassthrough)
		}
	}
}

// checkPassthroughFuncs 报告只把形参原样转发给其他包函数、且签名与被调函数完全一致的普通函数。
//
// 签名按「导入路径.标识符」归一化后比较：参数或返回类型不同的适配函数
// （如 bootstrap 把具体类型转成 fx 依赖的接口）不会被报告。同包转发（导出名包一层未导出实现）
// 通常是有意的 API 命名，不在此列；被调函数不在本次扫描范围内时跳过。
func (c *checker) checkPassthroughFuncs() {
	signatures := map[string]string{}
	for _, file := range c.files {
		scope := newTypeScope(file)
		for _, decl := range file.File.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil {
				signatures[scope.qualify(fn.Name.Name)] = scope.signature(fn.Type)
			}
		}
	}
	for _, file := range c.files {
		if !isUnder(file.Path, constant.ConvCheckPathInternal) || isUnder(file.Path, constant.ConvCheckPathHandler) {
			continue
		}
		scope := newTypeScope(file)
		for _, decl := range file.File.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Body == nil {
				continue
			}
			callee, ok := scope.forwardedCallee(fn)
			if !ok {
				continue
			}
			if want, found := signatures[callee]; found && want == scope.signature(fn.Type) {
				c.report(file, fn, enum.SeverityWarning, constant.RulePassthrough, constant.ConvCheckMsgPassthrough)
			}
		}
	}
}

// typeScope 把单个文件里的标识符解析成带导入路径的全名。
type typeScope struct {
	pkg     string
	imports map[string]string
}

func newTypeScope(file SourceFile) typeScope {
	imports := map[string]string{}
	for _, imp := range file.File.Imports {
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		name := path.Base(importPath)
		if imp.Name != nil {
			name = imp.Name.Name
		}
		imports[name] = importPath
	}
	pkg := constant.ConvCheckModulePath + constant.ConvCheckSeparatorSlash + path.Dir(slashPath(file.Path))
	return typeScope{pkg: pkg, imports: imports}
}

func (s typeScope) qualify(name string) string {
	return s.pkg + constant.ConvCheckSeparatorDot + name
}

// forwardedCallee 识别 `return pkg.F(a, b)` 且实参与形参逐一相同的函数体，返回被调函数全名。
func (s typeScope) forwardedCallee(fn *ast.FuncDecl) (string, bool) {
	if len(fn.Body.List) != 1 {
		return "", false
	}
	ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return "", false
	}
	call, ok := ret.Results[0].(*ast.CallExpr)
	if !ok || !forwardsParams(fn.Type.Params, call) {
		return "", false
	}
	fun, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	x, ok := fun.X.(*ast.Ident)
	if !ok {
		return "", false
	}
	importPath, imported := s.imports[x.Name]
	return importPath + constant.ConvCheckSeparatorDot + fun.Sel.Name, imported
}

func forwardsParams(params *ast.FieldList, call *ast.CallExpr) bool {
	var names []string
	for _, field := range params.List {
		if len(field.Names) == 0 {
			return false
		}
		for _, name := range field.Names {
			names = append(names, name.Name)
		}
	}
	if len(names) != len(call.Args) {
		return false
	}
	for i, arg := range call.Args {
		ident, ok := arg.(*ast.Ident)
		if !ok || ident.Name != names[i] || ident.Name == constant.ConvCheckBlankIdent {
			return false
		}
	}
	return true
}

// signature 返回函数类型的归一化签名；形参名不参与比较。
func (s typeScope) signature(fn *ast.FuncType) string {
	parts := s.fieldTypes(fn.Params)
	parts = append(parts, constant.ConvCheckSignatureArrow)
	parts = append(parts, s.fieldTypes(fn.Results)...)
	return strings.Join(parts, constant.ConvCheckSeparatorComma)
}

func (s typeScope) fieldTypes(fields *ast.FieldList) []string {
	if fields == nil {
		return nil
	}
	var names []string
	for _, field := range fields.List {
		name := s.typeName(field.Type)
		for range max(len(field.Names), 1) {
			names = append(names, name)
		}
	}
	return names
}

// typeName 把类型表达式拍平成节点序列，标识符替换为带导入路径的全名，预声明标识符保持原样。
func (s typeScope) typeName(expr ast.Expr) string {
	var b strings.Builder
	ast.Inspect(expr, func(node ast.Node) bool {
		switch n := node.(type) {
		case nil:
			return false
		case *ast.SelectorExpr:
			if x, ok := n.X.(*ast.Ident); ok {
				b.WriteString(cmp.Or(s.imports[x.Name], x.Name) + constant.ConvCheckSeparatorDot + n.Sel.Name)
				return false
			}
		case *ast.Ident:
			if types.Universe.Lookup(n.Name) == nil {
				b.WriteString(s.qualify(n.Name))
			} else {
				b.WriteString(n.Name)
			}
			return false
		case *ast.BasicLit:
			b.WriteString(n.Value)
			return false
		}
		b.WriteString(reflect.TypeOf(node).String())
		return true
	})
	return b.String()
}

// checkDTODependency 校验 DTO 层不依赖 infrastructure / application / domain / handler。
//
// DTO 是传输层数据结构，应只依赖 stdlib + internal/common + 其他 DTO。
func (c *checker) checkDTODependency(file SourceFile) {
	if !isUnder(file.Path, constant.ConvCheckPathDTO) {
		return
	}
	for _, imp := range file.File.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if strings.HasPrefix(path, constant.ConvCheckImportInfra) ||
			strings.HasPrefix(path, constant.ConvCheckImportPathApp) ||
			strings.HasPrefix(path, constant.ConvCheckImportPathDomain) ||
			strings.HasPrefix(path, constant.ConvCheckImportHandler) {
			c.report(file, imp, enum.SeverityWarning, constant.RuleDTODependency, constant.ConvCheckMsgDTODependency)
		}
	}
}

func isHandlerAllowedAppImport(path string) bool {
	return strings.Contains(path, constant.ConvCheckImportPathPort)
}

func isDatabaseModelAllowedPath(path string) bool {
	if isUnder(path, constant.ConvCheckPathInfrastructure) || strings.HasSuffix(path, constant.ConvCheckSuffixTestGo) {
		return true
	}
	legacyPaths := []string{
		constant.ConvCheckLegacyCronSessionDedup,
		constant.ConvCheckLegacyMiddlewareAPIKey,
		constant.ConvCheckLegacyMiddlewareJWT,
	}
	return slices.Contains(legacyPaths, path)
}

func hasRootContextArg(call *ast.CallExpr) bool {
	if len(call.Args) == 0 {
		return false
	}
	argCall, ok := call.Args[0].(*ast.CallExpr)
	if !ok {
		return false
	}
	receiver, method, ok := selectorName(argCall.Fun)
	return ok && receiver == constant.ConvCheckRecvContext && (method == constant.ConvCheckMethodBackground || method == constant.ConvCheckMethodTODO)
}

func isInfrastructureCacheImport(path string) bool {
	return path == constant.ConvCheckImportInfraCache || strings.HasPrefix(path, constant.ConvCheckImportInfraCache+"/")
}

func isDeprecatedApplicationImport(path string) bool {
	deprecated := []string{
		constant.ConvCheckDeprecatedImportService,
		constant.ConvCheckDeprecatedImportConverter,
		constant.ConvCheckDeprecatedImportProxy,
		constant.ConvCheckDeprecatedImportAgent,
		constant.ConvCheckDeprecatedImportJWT,
		constant.ConvCheckDeprecatedImportOAuth2,
	}
	for _, item := range deprecated {
		if strings.HasSuffix(item, "/") {
			if strings.HasPrefix(path, item) {
				return true
			}
			continue
		}
		if path == item || strings.HasPrefix(path, item+"/") {
			return true
		}
	}
	return false
}

func isHandlerDBCall(receiver, method string) bool {
	if receiver == constant.ConvCheckRecvDAO || receiver == constant.ConvCheckRecvDB {
		return true
	}
	switch method {
	case constant.ConvCheckMethodWhere, constant.ConvCheckMethodFind, constant.ConvCheckMethodCreate, constant.ConvCheckMethodSave:
		return true
	default:
		return false
	}
}

func isInterfaceLayerPath(path string) bool {
	return isUnder(path, constant.ConvCheckPathHandler) || isUnder(path, constant.ConvCheckPathMiddleware) || isUnder(path, constant.ConvCheckPathRouter) || isUnder(path, constant.ConvCheckPathDTO) || isUnder(path, constant.ConvCheckPathApp)
}

func receiverIdentName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 || len(fn.Recv.List[0].Names) == 0 {
		return ""
	}
	return fn.Recv.List[0].Names[0].Name
}
