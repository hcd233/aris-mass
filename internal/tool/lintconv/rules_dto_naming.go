package lintconv

import (
	"go/ast"
	"strings"

	"github.com/hcd233/aris-mass/internal/common/constant"
	"github.com/hcd233/aris-mass/internal/common/enum"
)

func (c *checker) checkDTONaming() {
	for _, file := range c.files {
		c.checkDTONamingInFile(file)
	}
}

func (c *checker) checkDTONamingInFile(file SourceFile) {
	if isDTONamingSkippablePath(file.Path) {
		return
	}
	for _, decl := range file.File.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok.String() != convCheckTokType {
			continue
		}
		for _, spec := range gen.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			if _, ok = typeSpec.Type.(*ast.StructType); !ok {
				continue
			}
			if isDTOSuffix(typeSpec.Name.Name) {
				c.report(file, typeSpec, enum.SeverityError, constant.RuleDTONaming, convCheckMsgDTONaming)
			}
		}
	}
}

func isDTONamingSkippablePath(path string) bool {
	return isUnder(path, convCheckPathDTO) ||
		strings.HasSuffix(path, convCheckSuffixTestGo) ||
		isUnder(path, convCheckPathTest) ||
		isUnder(path, convCheckPathLintconv)
}

func isDTOSuffix(name string) bool {
	upper := strings.ToUpper(name)
	return strings.HasSuffix(upper, convCheckSuffixREQ) ||
		strings.HasSuffix(upper, convCheckSuffixRSP) ||
		strings.HasSuffix(upper, convCheckSuffixREQUEST) ||
		strings.HasSuffix(upper, convCheckSuffixRESPONSE)
}
