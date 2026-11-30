package lintconv

import (
	"go/ast"
	"go/token"
	"regexp"
	"slices"
	"strings"

	"github.com/hcd233/aris-mass/internal/common/enum"
)

var (
	codePrefixes = []string{convCheckPrefixFunc, convCheckPrefixIf, convCheckPrefixFor, convCheckPrefixVar, convCheckPrefixTypeKw, convCheckPrefixConstKw, convCheckPrefixSwitch, convCheckPrefixCase, convCheckPrefixReturn, convCheckPrefixErrAssign, convCheckPrefixErrEq, convCheckPrefixCtxDot, convCheckPrefixReqDot, convCheckPrefixRspDot}

	docTagPrefixes = []string{convCheckPrefixAtSign, convCheckPrefixAuthor, convCheckPrefixUpdate, convCheckPrefixReceiver, convCheckPrefixParam, convCheckPrefixReturnDoc}

	allowedImplNames = []string{convCheckNameStateMap, convCheckNameChoiceMap, convCheckNameToolCallMap, convCheckNameBlockMap, convCheckNameBlackList, convCheckNameWhiteList, convCheckNameAllowList, convCheckNameDenyList, convCheckNameBodyMap, convCheckNameDataMap, convCheckNameMsgMap, convCheckNameMessageMap, convCheckNameToolMap, convCheckNameExistingMap, convCheckNameSchemaMap, convCheckNameSpecialNameBlackList, convCheckNameSpecialNameWhiteList}
)

var (
	implementationNamePattern = regexp.MustCompile(`[a-z](List|Map|Slice|Array)$`)
	importAliasPattern        = regexp.MustCompile(`^[a-z]+$`)
)

func (c *checker) checkStyle() {
	for _, file := range c.files {
		c.checkCommentedCode(file)
		c.checkDocTags(file)
		c.checkImplementationDetailNames(file)
		c.checkLocalConst(file)
		c.checkTypeAlias(file)
		c.checkImportAliasUnderscore(file)
	}
}

func (c *checker) checkImportAliasUnderscore(file SourceFile) {
	inspectFile(file, func(node ast.Node) {
		spec, ok := node.(*ast.ImportSpec)
		if !ok {
			return
		}
		if spec.Name == nil {
			return
		}
		name := spec.Name.Name
		if name == "_" || name == "." {
			return
		}
		if !importAliasPattern.MatchString(name) {
			c.report(file, spec, enum.SeverityError, ruleImportAliasUnderscore, convCheckMsgImportAliasUnderscore)
		}
	})
}

// checkDocTags 拒绝 @author/@update/@param 等注释模板：作者与时间由 git 记录，行为写进文档首句。
func (c *checker) checkDocTags(file SourceFile) {
	for _, group := range file.File.Comments {
		for _, comment := range group.List {
			text := strings.TrimSpace(strings.TrimPrefix(comment.Text, convCheckPrefixComment))
			if tag, ok := strings.CutPrefix(text, convCheckPrefixAtSign); ok && isDocTag(tag) {
				c.report(file, comment, enum.SeverityError, ruleDocTag, convCheckMsgDocTag)
			}
		}
	}
}

func (c *checker) checkCommentedCode(file SourceFile) {
	if !isUnder(file.Path, convCheckPathInternal) {
		return
	}
	for _, group := range file.File.Comments {
		for _, comment := range group.List {
			text := strings.TrimSpace(strings.TrimPrefix(comment.Text, convCheckPrefixComment))
			if strings.HasPrefix(text, convCheckPrefixAtSign) || strings.HasPrefix(text, convCheckPrefixPackage) || strings.HasPrefix(text, convCheckPrefixGoColon) || strings.HasPrefix(text, convCheckPrefixNolint) {
				continue
			}
			if isDocTag(text) {
				continue
			}
			if looksLikeCommentedCode(text) {
				c.report(file, comment, enum.SeverityWarning, ruleCommentedCode, convCheckMsgCommentedCode)
			}
		}
	}
}

func (c *checker) checkImplementationDetailNames(file SourceFile) {
	if !isUnder(file.Path, convCheckPathInternal) || strings.HasSuffix(file.Path, convCheckSuffixTestGo) {
		return
	}
	inspectFile(file, func(node ast.Node) {
		switch stmt := node.(type) {
		case *ast.AssignStmt:
			for _, lhs := range stmt.Lhs {
				ident, ok := lhs.(*ast.Ident)
				if ok && isImplementationDetailName(ident.Name) {
					c.report(file, ident, enum.SeverityWarning, ruleImplementation, convCheckMsgImplementation)
				}
			}
		case *ast.ValueSpec:
			return
		}
	})
}

func looksLikeCommentedCode(text string) bool {
	for _, prefix := range codePrefixes {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

func isDocTag(text string) bool {
	for _, prefix := range docTagPrefixes {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

func isImplementationDetailName(name string) bool {
	if !implementationNamePattern.MatchString(name) {
		return false
	}
	return !slices.Contains(allowedImplNames, name)
}

// checkLocalConst 扫描 internal/ 与 cmd/ 下导出的本地 const：跨包共享的常量统一放 constant/enum，包内私有常量可就近定义。
// cmd/ 早期被遗漏：仅扫 internal/ 时 `cmd/lint` 的 lintFailedMessage 这类常量不会被拦，
// 只能靠评审；常量统一归位 internal/common/constant（或 enum）。
func (c *checker) checkLocalConst(file SourceFile) {
	if strings.HasSuffix(file.Path, convCheckSuffixTestGo) {
		return
	}
	if !isUnder(file.Path, convCheckPathInternal) && !isUnder(file.Path, convCheckPathCMD) {
		return
	}
	if isUnder(file.Path, convCheckPathConstant) || isUnder(file.Path, convCheckPathEnum) || isUnder(file.Path, convCheckPathCommonEnum) {
		return
	}
	inspectFile(file, func(node ast.Node) {
		decl, ok := node.(*ast.GenDecl)
		if !ok || decl.Tok != token.CONST || !hasExportedName(decl) {
			return
		}
		c.report(file, decl, enum.SeverityError, ruleLocalConst, convCheckMsgLocalConst)
	})
}

// hasExportedName 判断 const 声明是否导出标识符；未导出常量只在本包可见，允许就近定义。
func hasExportedName(decl *ast.GenDecl) bool {
	for _, spec := range decl.Specs {
		valueSpec, ok := spec.(*ast.ValueSpec)
		if ok && slices.ContainsFunc(valueSpec.Names, (*ast.Ident).IsExported) {
			return true
		}
	}
	return false
}

func isEnumPackage(path string) bool {
	return isUnder(path, convCheckPathEnum) || isUnder(path, convCheckPathCommonEnum)
}

func isVOPackage(path string) bool {
	return strings.Contains(slashPath(path), convCheckVOSep)
}

func (c *checker) checkTypeAlias(file SourceFile) {
	if !isUnder(file.Path, convCheckPathInternal) || strings.HasSuffix(file.Path, convCheckSuffixTestGo) {
		return
	}
	if isEnumPackage(file.Path) || isVOPackage(file.Path) || isUnder(file.Path, convCheckPathDTO) {
		return
	}
	for _, decl := range file.File.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.TYPE {
			continue
		}
		for _, spec := range gen.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			if ts.Assign != 0 {
				c.report(file, ts, enum.SeverityError, ruleTypeAlias, convCheckMsgTypeAlias)
				continue
			}
			switch ts.Type.(type) {
			case *ast.StructType, *ast.InterfaceType:
				continue
			}
			c.report(file, ts, enum.SeverityError, ruleTypeAlias, convCheckMsgTypeDef)
		}
	}
}
