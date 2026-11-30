package lintconv

import (
	"go/ast"
	"strconv"
	"strings"

	"github.com/hcd233/aris-mass/internal/common/enum"
)

func (c *checker) checkTesting() {
	for _, file := range c.files {
		if strings.HasSuffix(file.Path, convCheckSuffixTestGo) && isUnder(file.Path, convCheckPathInternal) {
			c.report(file, file.File, enum.SeverityError, ruleTestingInternalFile, convCheckMsgTestingInternal)
		}
		if strings.HasSuffix(file.Path, convCheckSuffixTestGo) && strings.HasPrefix(file.Path, convCheckPrefixTest) && strings.Count(strings.TrimPrefix(file.Path, convCheckPrefixTest), convCheckSeparatorSlash) == 0 {
			c.report(file, file.File, enum.SeverityError, ruleTestingRootFile, convCheckMsgTestingRoot)
		}
		for _, imp := range file.File.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue
			}
			if strings.HasPrefix(path, convCheckPrefixTestify) {
				c.report(file, imp, enum.SeverityError, ruleTestingTestify, convCheckMsgTestingTestify)
			}
		}
		if !strings.HasPrefix(file.Path, convCheckPrefixTest) {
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
