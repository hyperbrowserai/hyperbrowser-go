// Package contract checks the SDK against openapi.json, a pinned copy of the
// API's specification in hyperbrowserai/docs. It reads the types of the SDK's
// source, so a new method is covered without being listed here.
package contract

import (
	"bufio"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/build"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const packageDir = "../.."

// agents are the services whose path and params depend on the agent.
var agents = map[string]string{
	"hyper-agent":         "HyperAgentStartParams",
	"browser-use":         "BrowserUseStartParams",
	"claude-computer-use": "ClaudeComputerUseStartParams",
	"cua":                 "CUAStartParams",
	"gemini-computer-use": "GeminiComputerUseStartParams",
	"grok-computer-use":   "GrokComputerUseStartParams",
	"meta-computer-use":   "MetaComputerUseStartParams",
	"jev":                 "JevComputerUseStartParams",
}

// operation is a request that the SDK can make.
type operation struct {
	// key is a method and a path, such as "GET /session/{}".
	key      string
	query    types.Type
	body     types.Type
	form     bool
	response types.Type
}

type sdk struct {
	pkg        *types.Package
	info       *types.Info
	operations []operation
}

func loadSDK(t *testing.T) *sdk {
	t.Helper()
	fset := token.NewFileSet()
	source, err := build.ImportDir(packageDir, 0)
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, name := range source.GoFiles {
		file, err := parser.ParseFile(fset, packageDir+"/"+name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
	}
	s := &sdk{info: &types.Info{
		Types:     map[ast.Expr]types.TypeAndValue{},
		Instances: map[*ast.Ident]types.Instance{},
	}}
	config := types.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	if s.pkg, err = config.Check("github.com/hyperbrowserai/hyperbrowser-go", fset, files, s.info); err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		ast.Inspect(file, func(node ast.Node) bool {
			if call, ok := node.(*ast.CallExpr); ok {
				s.addCall(call)
			}
			return true
		})
	}
	return s
}

var methods = map[string]string{
	"get": "GET", "post": "POST", "put": "PUT", "patch": "PATCH", "del": "DELETE", "postForm": "POST", "request": "",
}

// addCall records a call such as get[Volume](ctx, s.core, pathf("/volume/%s", id), nil).
func (s *sdk) addCall(call *ast.CallExpr) {
	index, ok := call.Fun.(*ast.IndexExpr)
	if !ok {
		return
	}
	name, ok := index.X.(*ast.Ident)
	if !ok {
		return
	}
	method, ok := methods[name.Name]
	if !ok {
		return
	}
	args := call.Args[2:]
	if name.Name == "request" {
		method = s.text(args[0])
		args = args[1:]
	}
	path, ok := args[0].(*ast.CallExpr)
	if !ok || len(path.Args) == 0 {
		return
	}
	op := operation{response: s.info.Instances[name].TypeArgs.At(0)}
	format := s.text(path.Args[0])
	argument := args[1]
	switch name.Name {
	case "get":
		op.query = s.typeOf(argument)
	case "postForm":
		op.form = true
	case "request":
		for _, element := range argument.(*ast.CompositeLit).Elts {
			field := element.(*ast.KeyValueExpr)
			switch field.Key.(*ast.Ident).Name {
			case "query":
				op.query = s.typeOf(field.Value)
			case "body":
				op.body = s.typeOf(field.Value)
			}
		}
	default:
		op.body = s.typeOf(argument)
	}
	if !strings.HasPrefix(format, "/task/%s") {
		op.key = method + " " + strings.ReplaceAll(format, "%s", "{}")
		s.operations = append(s.operations, op)
		return
	}
	for agent, params := range agents {
		op := op
		op.key = method + " " + strings.ReplaceAll(strings.Replace(format, "%s", agent, 1), "%s", "{}")
		if op.body != nil {
			op.body = s.pkg.Scope().Lookup(params).Type()
		}
		s.operations = append(s.operations, op)
	}
}

func (s *sdk) text(expr ast.Expr) string { return constant.StringVal(s.info.Types[expr].Value) }

func (s *sdk) typeOf(expr ast.Expr) types.Type {
	if value := s.info.Types[expr]; !value.IsNil() {
		return value.Type
	}
	return nil
}

// constants returns the values of the constants of a named type.
func (s *sdk) constants(named *types.Named) []string {
	var values []string
	for _, name := range named.Obj().Pkg().Scope().Names() {
		if c, ok := named.Obj().Pkg().Scope().Lookup(name).(*types.Const); ok && types.Identical(c.Type(), named) {
			values = append(values, constant.StringVal(c.Val()))
		}
	}
	return values
}

type field struct {
	name string
	typ  types.Type
}

// fields returns the members of a struct under the names of a tag.
func fields(structure *types.Struct, tag string) []field {
	var result []field
	for i := range structure.NumFields() {
		member := structure.Field(i)
		name, _, _ := strings.Cut(reflect.StructTag(structure.Tag(i)).Get(tag), ",")
		switch {
		case name != "":
			result = append(result, field{name, member.Type()})
		case member.Embedded():
			if inner, ok := member.Type().Underlying().(*types.Struct); ok {
				result = append(result, fields(inner, tag)...)
			}
		}
	}
	return result
}

// schema is the part of an OpenAPI schema that the checks use.
type schema struct {
	Ref                  string             `json:"$ref"`
	Type                 string             `json:"type"`
	Enum                 []any              `json:"enum"`
	Properties           map[string]*schema `json:"properties"`
	AdditionalProperties json.RawMessage    `json:"additionalProperties"`
	Items                *schema            `json:"items"`
	AllOf                []*schema          `json:"allOf"`
	OneOf                []*schema          `json:"oneOf"`
	AnyOf                []*schema          `json:"anyOf"`
}

type content map[string]struct {
	Schema *schema `json:"schema"`
}

type parameter struct {
	Name   string  `json:"name"`
	In     string  `json:"in"`
	Schema *schema `json:"schema"`
}

type specification struct {
	Paths      map[string]map[string]json.RawMessage `json:"paths"`
	Components struct {
		Schemas map[string]*schema `json:"schemas"`
	} `json:"components"`
}

type endpoint struct {
	Parameters  []parameter `json:"parameters"`
	RequestBody struct {
		Content content `json:"content"`
	} `json:"requestBody"`
	Responses map[string]struct {
		Content content `json:"content"`
	} `json:"responses"`
}

var pathParameter = regexp.MustCompile(`\{[^}]*\}`)

func loadSpec(t *testing.T) (*specification, map[string]*endpoint) {
	t.Helper()
	data, err := os.ReadFile("openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	spec := new(specification)
	if err := json.Unmarshal(data, spec); err != nil {
		t.Fatal(err)
	}
	endpoints := map[string]*endpoint{}
	for path, item := range spec.Paths {
		for method, raw := range item {
			if method == "parameters" {
				continue
			}
			parsed := new(endpoint)
			if err := json.Unmarshal(raw, parsed); err != nil {
				t.Fatalf("%s %s: %v", method, path, err)
			}
			path := pathParameter.ReplaceAllString(strings.TrimPrefix(path, "/api"), "{}")
			endpoints[strings.ToUpper(method)+" "+path] = parsed
		}
	}
	return spec, endpoints
}

// checker compares Go types with schemas and collects the differences.
type checker struct {
	sdk         *sdk
	spec        *specification
	differences map[string]bool
	seen        map[string]bool
	// set and unset are the query parameters that some request does or does not
	// have, since several can use the same path.
	set, unset map[string]bool
}

func (c *checker) report(where, format string, args ...any) {
	c.differences[where+": "+fmt.Sprintf(format, args...)] = true
}

// variants resolves references and compositions into plain schemas.
func (c *checker) variants(s *schema) []*schema {
	if s == nil {
		return nil
	}
	if s.Ref != "" {
		return c.variants(c.spec.Components.Schemas[s.Ref[strings.LastIndex(s.Ref, "/")+1:]])
	}
	result := []*schema{s}
	for _, group := range [][]*schema{s.AllOf, s.OneOf, s.AnyOf} {
		for _, part := range group {
			result = append(result, c.variants(part)...)
		}
	}
	return result
}

// describe names a type in messages.
func describe(t types.Type) string {
	return types.TypeString(t, func(*types.Package) string { return "" })
}

func (c *checker) check(where string, goType types.Type, s *schema) {
	if pointer, ok := goType.(*types.Pointer); ok {
		goType = pointer.Elem()
	}
	name := describe(goType)
	goType = types.Unalias(goType)
	key := where + name
	if c.seen[key] || strings.Count(where, ".") > 12 {
		return
	}
	c.seen[key] = true

	switch name {
	case "Time", "Timestamp", "ByteCount", "Credits", "RawMessage", "any", "VaultReference", "map[string]any", "[]byte", "WebBotAuthParams":
		return
	}
	variants := c.variants(s)
	properties := map[string]*schema{}
	var enum []string
	var items, values []*schema
	kinds := map[string]bool{}
	for _, variant := range variants {
		if variant.Type != "" {
			kinds[variant.Type] = true
		}
		for name, property := range variant.Properties {
			if existing := properties[name]; existing != nil {
				property = &schema{AnyOf: []*schema{existing, property}}
			}
			properties[name] = property
		}
		for _, value := range variant.Enum {
			if text, ok := value.(string); ok && !slices.Contains(enum, text) {
				enum = append(enum, text)
			}
		}
		if variant.Items != nil {
			items = append(items, variant.Items)
		}
		var additional *schema
		if json.Unmarshal(variant.AdditionalProperties, &additional) == nil && additional != nil {
			values = append(values, additional)
		}
	}

	switch underlying := goType.Underlying().(type) {
	case *types.Struct:
		if len(properties) == 0 {
			if len(kinds) > 0 && !kinds["object"] {
				c.report(where, "Go has an object, the spec has %v", slices.Sorted(maps.Keys(kinds)))
			}
			return
		}
		members := map[string]types.Type{}
		for _, member := range fields(underlying, "json") {
			members[member.name] = member.typ
		}
		for _, name := range slices.Sorted(maps.Keys(properties)) {
			if member, ok := members[name]; ok {
				c.check(where+"."+name, member, properties[name])
			} else {
				c.report(where+"."+name, "missing in Go")
			}
		}
		for name := range members {
			if properties[name] == nil {
				c.report(where+"."+name, "missing in the spec")
			}
		}
	case *types.Slice:
		if len(kinds) > 0 && !kinds["array"] {
			c.report(where, "Go has a list, the spec has %v", slices.Sorted(maps.Keys(kinds)))
		}
		if len(items) > 0 {
			c.check(where+"[]", underlying.Elem(), &schema{AnyOf: items})
		}
	case *types.Map:
		if len(kinds) > 0 && !kinds["object"] {
			c.report(where, "Go has a map, the spec has %v", slices.Sorted(maps.Keys(kinds)))
		}
		if len(values) > 0 {
			c.check(where+"{}", underlying.Elem(), &schema{AnyOf: values})
		}
	case *types.Basic:
		want := []string{"integer", "number"}
		switch {
		case underlying.Info()&types.IsString != 0:
			want = []string{"string"}
		case underlying.Info()&types.IsBoolean != 0:
			want = []string{"boolean"}
		}
		if len(kinds) > 0 && !kinds[want[0]] && !kinds[want[len(want)-1]] {
			c.report(where, "Go has a %s, the spec has %v", underlying, slices.Sorted(maps.Keys(kinds)))
		}
		if len(enum) == 0 {
			return
		}
		named, ok := goType.(*types.Named)
		if !ok {
			c.report(where, "Go has a plain string, the spec has the values %s", strings.Join(enum, ", "))
			return
		}
		for _, value := range enum {
			if !slices.Contains(c.sdk.constants(named), value) {
				c.report(where, "%s has no constant for %q", name, value)
			}
		}
	}
}

func (c *checker) checkOperation(op operation, e *endpoint) {
	parameters := map[string]*schema{}
	for _, p := range e.Parameters {
		if p.In == "query" {
			parameters[p.Name] = p.Schema
		}
	}
	members := map[string]types.Type{}
	if op.query != nil {
		for _, member := range fields(op.query.Underlying().(*types.Struct), "query") {
			members[member.name] = member.typ
		}
	}
	for name, s := range parameters {
		if _, ok := members[name]; ok {
			c.set[op.key+" query."+name] = true
		}
		if member, ok := members[name]; !ok {
			c.unset[op.key+" query."+name] = true
		} else if slice, ok := member.Underlying().(*types.Slice); ok {
			// Lists are sent as a repeated parameter, which one value also is.
			variants := c.variants(s)
			if variants[0].Items != nil {
				s = variants[0].Items
			}
			c.check(op.key+" query."+name, slice.Elem(), s)
		} else {
			c.check(op.key+" query."+name, member, s)
		}
	}
	for name := range members {
		if parameters[name] == nil {
			c.report(op.key+" query."+name, "missing in the spec")
		}
	}

	if body := e.RequestBody.Content["application/json"].Schema; body != nil {
		if op.body == nil {
			if len(c.variants(body)[0].Properties) > 0 {
				c.report(op.key+" body", "missing in Go")
			}
		} else {
			c.check(op.key+" body", op.body, body)
		}
	} else if op.body != nil && !op.form {
		c.report(op.key+" body", "missing in the spec")
	}
	for status, response := range e.Responses {
		if s := response.Content["application/json"].Schema; s != nil && strings.HasPrefix(status, "2") {
			c.check(op.key+" response", op.response, s)
		}
	}
}

// allowlist reads the known differences. Each line is a difference as this test
// prints it, a "#" and the reason. A "*" stands for any text.
func allowlist(t *testing.T) map[string]*regexp.Regexp {
	t.Helper()
	file, err := os.Open("allowlist.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	result := map[string]*regexp.Regexp{}
	lines := bufio.NewScanner(file)
	for number := 1; lines.Scan(); number++ {
		line := strings.TrimSpace(lines.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		difference, reason, _ := strings.Cut(line, " # ")
		if strings.TrimSpace(reason) == "" {
			t.Errorf("allowlist.txt:%d has no reason", number)
		}
		pattern := strings.ReplaceAll(regexp.QuoteMeta(strings.TrimSpace(difference)), `\*`, ".*")
		result[strconv.Itoa(number)+": "+difference] = regexp.MustCompile("^" + pattern + "$")
	}
	return result
}

func TestSDKMatchesSpec(t *testing.T) {
	sdk := loadSDK(t)
	spec, endpoints := loadSpec(t)
	c := &checker{
		sdk: sdk, spec: spec, differences: map[string]bool{}, seen: map[string]bool{},
		set: map[string]bool{}, unset: map[string]bool{},
	}

	covered := map[string]bool{}
	for _, op := range sdk.operations {
		if e := endpoints[op.key]; e == nil {
			c.report(op.key, "missing in the spec")
		} else {
			covered[op.key] = true
			c.checkOperation(op, e)
		}
	}
	for name := range c.unset {
		if !c.set[name] {
			c.report(name, "missing in Go")
		}
	}
	for key := range endpoints {
		if !covered[key] {
			c.report(key, "missing in Go")
		}
	}

	allowed := allowlist(t)
	used := map[string]bool{}
	for _, difference := range slices.Sorted(maps.Keys(c.differences)) {
		known := false
		for entry, pattern := range allowed {
			if pattern.MatchString(difference) {
				known, used[entry] = true, true
			}
		}
		if !known {
			t.Error(difference)
		}
	}
	for entry := range allowed {
		if !used[entry] {
			t.Errorf("allowlist.txt:%s no longer applies", entry)
		}
	}
	if len(covered) < 100 {
		t.Errorf("only %d operations were found, so this test is broken", len(covered))
	}
}
