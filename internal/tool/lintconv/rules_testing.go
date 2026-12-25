package lintconv

import (
	"go/ast"
	"path"
	"strconv"
	"strings"

	"github.com/hcd233/aris-mass/internal/common/enum"
)

func (c *checker) checkTesting() {
	for _, file := range c.files {
		isTestFile := strings.HasSuffix(file.Path, convCheckSuffixTestGo)
		if isTestFile {
			c.checkTestLocation(file)
		}
		for _, imp := range file.File.Imports {
			importPath, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue
			}
			switch {
			case isPackageOrSubpackage(importPath, convCheckImportTestify):
				c.report(file, imp, enum.SeverityError, ruleTestingTestify, convCheckMsgTestingTestify)
			case isPackageOrSubpackage(importPath, convCheckImportGoMock),
				isPackageOrSubpackage(importPath, convCheckImportUberGoMock):
				c.report(file, imp, enum.SeverityError, ruleTestingGoMock, convCheckMsgTestingGoMock)
			}
		}
		if !isTestFile && !isUnder(file.Path, convCheckPathTest) {
			continue
		}
		inspectFile(file, func(node ast.Node) {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return
			}
			receiver, method, ok := selectorName(call.Fun)
			if ok && receiver == convCheckRecvTime && method == convCheckMethodSleep {
				c.report(file, call, enum.SeverityError, ruleTestingSleep, convCheckMsgTestingSleep)
			}
		})
	}
}

func (c *checker) checkTestLocation(file SourceFile) {
	dir := path.Dir(file.Path)
	rule := ruleTestingLocation
	switch {
	case isUnder(dir, convCheckPathTestUnit), isUnder(dir, convCheckPathTestE2E):
		return
	case isUnder(file.Path, convCheckPathInternal):
		rule = ruleTestingInternalFile
	case dir == convCheckPathTest, dir == convCheckPathTestUnit, dir == convCheckPathTestE2E:
		rule = ruleTestingRootFile
	}
	c.report(file, file.File, enum.SeverityError, rule, convCheckMsgTestingLocation)
}
