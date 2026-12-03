package lintconv

import (
	"go/ast"
	"path"
	"strings"

	"github.com/hcd233/aris-mass/internal/common/enum"
)

type dtoFieldTypes struct {
	decls map[string]*ast.TypeSpec
}

func (c *checker) checkDTOFields() {
	packages := map[string]*dtoFieldTypes{}
	for _, file := range c.files {
		if !isUnder(file.Path, convCheckPathDTO) || strings.HasSuffix(file.Path, convCheckSuffixTestGo) {
			continue
		}
		dir := path.Dir(file.Path)
		if packages[dir] == nil {
			packages[dir] = &dtoFieldTypes{decls: map[string]*ast.TypeSpec{}}
		}
		for _, spec := range dtoPackageTypes(file) {
			packages[dir].decls[spec.Name.Name] = spec
		}
	}
	for _, file := range c.files {
		types := packages[path.Dir(file.Path)]
		if types != nil && !strings.HasSuffix(file.Path, convCheckSuffixTestGo) {
			c.checkDTOFieldsInFile(file, types)
		}
	}
}

func dtoPackageTypes(file SourceFile) []*ast.TypeSpec {
	var specs []*ast.TypeSpec
	for _, decl := range file.File.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, s := range gen.Specs {
			if spec, ok := s.(*ast.TypeSpec); ok {
				specs = append(specs, spec)
			}
		}
	}
	return specs
}

func (c *checker) checkDTOFieldsInFile(file SourceFile, types *dtoFieldTypes) {
	for _, spec := range dtoPackageTypes(file) {
		// 只遍历包级类型本身，不把泛型约束、辅助函数的局部值当成 DTO 字段。
		for node := range ast.Preorder(spec.Type) {
			st, ok := node.(*ast.StructType)
			if !ok {
				continue
			}
			for _, field := range st.Fields.List {
				if types.containsUntyped(field.Type, spec.TypeParams, map[*ast.TypeSpec]bool{}) {
					c.report(
						file,
						field,
						enum.SeverityError,
						ruleDTOUntypedField,
						convCheckMsgUntypedField,
					)
				}
			}
		}
	}
}

func (t *dtoFieldTypes) containsUntyped(expr ast.Expr, params *ast.FieldList, seen map[*ast.TypeSpec]bool) bool {
	found := false
	ast.Inspect(expr, func(node ast.Node) bool {
		if found {
			return false
		}
		switch n := node.(type) {
		case *ast.StructType, *ast.SelectorExpr:
			// 匿名结构体由自己的字段报告。限定名来自其他包，不猜测其定义。
			return false
		case *ast.ArrayType:
			// 数组长度是值表达式，不是字段类型。
			found = t.containsUntyped(n.Elt, params, seen)
		case *ast.Field:
			found = t.containsUntyped(n.Type, params, seen)
		case *ast.InterfaceType:
			found = t.isEmptyInterface(n, map[*ast.TypeSpec]bool{})
		case *ast.Ident:
			found = t.isUntypedName(n.Name, params, seen)
		default:
			return true
		}
		return false
	})
	return found
}

// 接口只有在全部嵌入项都是空接口时才等价于 any，方法签名中的 any 不算。
func (t *dtoFieldTypes) isEmptyInterface(expr ast.Expr, memo map[*ast.TypeSpec]bool) bool {
	switch n := ast.Unparen(expr).(type) {
	case *ast.IndexExpr:
		return t.isEmptyInterface(n.X, memo)
	case *ast.IndexListExpr:
		return t.isEmptyInterface(n.X, memo)
	case *ast.InterfaceType:
		for _, field := range n.Methods.List {
			if len(field.Names) > 0 || !t.isEmptyInterface(field.Type, memo) {
				return false
			}
		}
		return true
	case *ast.Ident:
		spec := t.decls[n.Name]
		if spec == nil {
			return n.Name == convCheckAnyIdent
		}
		if empty, ok := memo[spec]; ok {
			return empty
		}
		memo[spec] = false // 未完成的声明若被再次访问，表示非法的循环嵌入。
		memo[spec] = t.isEmptyInterface(spec.Type, memo)
		return memo[spec]
	default:
		return false
	}
}

func (t *dtoFieldTypes) isUntypedName(name string, params *ast.FieldList, seen map[*ast.TypeSpec]bool) bool {
	if params != nil {
		for _, param := range params.List {
			for _, ident := range param.Names {
				if ident.Name == name {
					return false
				}
			}
		}
	}
	spec := t.decls[name]
	if spec == nil {
		return name == convCheckAnyIdent
	}
	if seen[spec] {
		return false
	}
	seen[spec] = true
	return t.containsUntyped(spec.Type, spec.TypeParams, seen)
}
