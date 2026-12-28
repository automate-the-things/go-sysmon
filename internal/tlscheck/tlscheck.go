// Package tlscheck reads the module's Go source and reports what would let a
// TLS connection be made at a version below 1.3, or outside the one package
// that builds TLS configurations.
//
// It reads syntax, not types, and every file whatever its build tags. A test
// file may name an older version, to prove one is refused, on a line that
// carries an annotation with the reason:
//
//	MaxVersion: tls.VersionTLS12, //tlscheck:allow the client the server must refuse
//
// Production code may make an HTTP client of its own on the same terms, when
// the client never speaks TLS or ships in no binary. An annotation covers its
// own line and the one below it. One that gives no reason, or that covers
// nothing, is reported.
package tlscheck

import (
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	// configPackage is the only one that may build a tls.Config.
	configPackage = "internal/tlsconf"
	// clientPackage is the only one that may build an HTTP client freely.
	clientPackage = "pkg/outbound"
	// serverPackage is the only one that may serve TLS. Its tests prove that
	// the configuration served is one from configPackage.
	serverPackage = "pkg/server"
	// testTree holds the integration suites, whose helpers are not all in
	// _test.go files.
	testTree = "test/"

	annotation = "//tlscheck:allow"
)

// Rule is one of the things the check refuses.
type Rule string

// The rules, each worded as what was found.
const (
	RuleVersion    Rule = "names a TLS version below 1.3"
	RuleConfig     Rule = "makes a TLS configuration or connection outside " + configPackage
	RuleSetting    Rule = "selects a TLS version"
	RuleGroups     Rule = "replaces the default key-exchange groups"
	RuleResumption Rule = "allows session resumption where a client certificate may be checked"
	RuleClient     Rule = "makes an HTTP client outside " + clientPackage
	RuleAnnotation Rule = "is a " + annotation + " that gives no reason or covers nothing"
)

// Violation is one place that breaks a rule.
type Violation struct {
	File string
	Line int
	Rule Rule
	// What is the source that broke it.
	What string
}

// Check reads every Go file of the module under root. It returns how many it
// read, and a *ViolationError when any of them breaks a rule.
//
// It walks root the way the go command expands root/...: directories named
// testdata or vendor, names beginning with "." or "_", and nested modules are
// skipped.
func Check(root string) (int, error) {
	files := 0
	var found []Violation
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return &SourceError{Path: path, Cause: walkErr}
		}
		if d.IsDir() {
			if path != root && skipDir(path, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") || hidden(d.Name()) {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return &SourceError{Path: path, Cause: err}
		}
		files++
		more, err := checkFile(path, filepath.ToSlash(rel))
		found = append(found, more...)
		return err
	})
	switch {
	case err != nil:
		return files, err
	case files == 0:
		return 0, &NoSourceError{Root: root}
	case len(found) > 0:
		return files, &ViolationError{Violations: found}
	}
	return files, nil
}

func skipDir(path, name string) bool {
	if name == "testdata" || name == "vendor" || hidden(name) {
		return true
	}
	_, err := os.Stat(filepath.Join(path, "go.mod"))
	return err == nil
}

func hidden(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

// checker holds what is known about the file being read.
type checker struct {
	fset     *token.FileSet
	file     string
	dir      string
	test     bool
	packages map[string]string // local name of an import to its path
	allowed  map[int]*allowance
	pointed  map[ast.Expr]bool // the X of every *X seen so far
	found    []Violation
}

// allowance is one annotation and whether it was needed.
type allowance struct {
	line   int
	reason string
	used   bool
}

func checkFile(path, rel string) ([]Violation, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return nil, &SourceError{Path: path, Cause: err}
	}
	c := &checker{
		fset:     fset,
		file:     rel,
		dir:      strings.TrimSuffix(rel, "/"+filepath.Base(rel)),
		test:     strings.HasSuffix(rel, "_test.go") || strings.HasPrefix(rel, testTree),
		packages: make(map[string]string),
		allowed:  make(map[int]*allowance),
		pointed:  make(map[ast.Expr]bool),
	}
	c.comments(f)
	c.imports(f)
	ast.Inspect(f, c.node)
	c.clientAuth(f)
	for _, a := range c.allowed {
		if !a.used || a.reason == "" {
			c.found = append(c.found, Violation{File: rel, Line: a.line, Rule: RuleAnnotation, What: annotation})
		}
	}
	slices.SortStableFunc(c.found, func(a, b Violation) int { return a.Line - b.Line })
	return c.found, nil
}

// comments collects the annotations, and reads the two kinds of comment the
// toolchain acts on.
func (c *checker) comments(f *ast.File) {
	for _, group := range f.Comments {
		for _, comment := range group.List {
			text := comment.Text
			if reason, ok := strings.CutPrefix(text, annotation); ok {
				line := c.line(comment)
				c.allowed[line] = &allowance{line: line, reason: strings.TrimSpace(reason)}
			}
			if comment.Pos() > f.Package {
				continue
			}
			if setting, ok := strings.CutPrefix(text, "//go:debug "); ok && strings.HasPrefix(setting, "tls") {
				c.report(comment, RuleSetting, text)
			}
			if !constraint.IsGoBuild(text) {
				continue
			}
			// A constraint that does not parse is check-build-tags' to report.
			if expr, err := constraint.Parse(text); err == nil {
				expr.Eval(func(tag string) bool {
					if tlsWord.MatchString(tag) {
						c.report(comment, RuleSetting, "build tag "+tag)
					}
					return true
				})
			}
		}
	}
}

func (c *checker) imports(f *ast.File) {
	for _, spec := range f.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		name := path[strings.LastIndex(path, "/")+1:]
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if name == "." && path == "crypto/tls" {
			// Nothing below could tell the package's names from the file's own.
			c.report(spec, RuleConfig, `import . "crypto/tls"`)
		}
		c.packages[name] = path
	}
}

// oldVersions are the names crypto/tls has for what is refused.
var oldVersions = []string{"VersionSSL30", "VersionTLS10", "VersionTLS11", "VersionTLS12"}

// byValue are the types that make a configuration or a client when used as
// anything but the target of a pointer: a literal, new(T), a variable or a
// field.
var byValue = map[string]Rule{
	"crypto/tls.Config":                           RuleConfig,
	"crypto/tls.Dialer":                           RuleConfig,
	"net/http.Client":                             RuleClient,
	"net/http.Transport":                          RuleClient,
	"net/http/httputil.ReverseProxy":              RuleClient,
	"net/http.DefaultClient":                      RuleClient,
	"net/http.DefaultTransport":                   RuleClient,
	"net/http.Get":                                RuleClient,
	"net/http.Head":                               RuleClient,
	"net/http.Post":                               RuleClient,
	"net/http.PostForm":                           RuleClient,
	"net/http.ListenAndServeTLS":                  RuleConfig,
	"net/http.ServeTLS":                           RuleConfig,
	"crypto/tls.Client":                           RuleConfig,
	"crypto/tls.Server":                           RuleConfig,
	"crypto/tls.Dial":                             RuleConfig,
	"crypto/tls.DialWithDialer":                   RuleConfig,
	"crypto/tls.Listen":                           RuleConfig,
	"crypto/tls.NewListener":                      RuleConfig,
	"crypto/tls.QUICClient":                       RuleConfig,
	"crypto/tls.QUICServer":                       RuleConfig,
	"net/http/httputil.NewSingleHostReverseProxy": RuleClient,
}

func (c *checker) node(n ast.Node) bool {
	switch n := n.(type) {
	case *ast.StarExpr:
		c.pointed[n.X] = true
	case *ast.SelectorExpr:
		c.selector(n)
	case *ast.CompositeLit:
		c.elided(n)
	case *ast.KeyValueExpr:
		if key, ok := n.Key.(*ast.Ident); ok {
			c.set(n, key.Name, n.Value)
		}
	case *ast.AssignStmt:
		for i, lhs := range n.Lhs {
			if sel, ok := lhs.(*ast.SelectorExpr); ok {
				var value ast.Expr
				if len(n.Rhs) == len(n.Lhs) {
					value = n.Rhs[i]
				}
				c.set(sel, sel.Sel.Name, value)
			}
		}
	case *ast.CallExpr:
		if sel, ok := n.Fun.(*ast.SelectorExpr); ok {
			c.method(sel)
		}
	case *ast.Field:
		c.field(n)
	case *ast.BasicLit:
		if n.Kind == token.STRING {
			if s, err := strconv.Unquote(n.Value); err == nil && settingWord.MatchString(s) && !goName.MatchString(s) && versionSetting(s) {
				c.production(n, RuleSetting, n.Value)
			}
		}
	}
	return true
}

// selector checks a use of another package's name.
func (c *checker) selector(sel *ast.SelectorExpr) {
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return
	}
	path, ok := c.packages[pkg.Name]
	if !ok {
		return
	}
	what := pkg.Name + "." + sel.Sel.Name
	if path == "crypto/tls" && slices.Contains(oldVersions, sel.Sel.Name) {
		if !c.allow(sel) || !c.test {
			c.report(sel, RuleVersion, what)
		}
		return
	}
	rule, ok := byValue[path+"."+sel.Sel.Name]
	if !ok || c.pointed[sel] {
		return
	}
	switch rule {
	case RuleConfig:
		if c.dir != configPackage {
			c.production(sel, rule, what)
		}
	case RuleClient:
		if c.dir != clientPackage && !c.test && !c.allow(sel) {
			c.report(sel, rule, what)
		}
	}
}

// method checks a call by the method's name, because the check has no types.
func (c *checker) method(sel *ast.SelectorExpr) {
	if pkg, ok := sel.X.(*ast.Ident); ok && c.packages[pkg.Name] != "" {
		return // a function of a package, which selector checks
	}
	switch sel.Sel.Name {
	case "SetSessionTicketKeys":
		c.production(sel, RuleResumption, sel.Sel.Name)
	case "ListenAndServeTLS", "ServeTLS":
		// net/http fills in a configuration that accepts TLS 1.2 for a server
		// that has none.
		if c.dir != serverPackage {
			c.production(sel, RuleConfig, sel.Sel.Name)
		}
	}
}

// elided catches the elements of a []*tls.Config or map[K]*tls.Config literal,
// which are configurations written without the type's name.
func (c *checker) elided(lit *ast.CompositeLit) {
	var elem ast.Expr
	switch t := lit.Type.(type) {
	case *ast.ArrayType:
		elem = t.Elt
	case *ast.MapType:
		elem = t.Value
	}
	star, ok := elem.(*ast.StarExpr)
	if !ok || !c.isTLS(star.X, "Config") || c.dir == configPackage {
		return
	}
	for _, e := range lit.Elts {
		if kv, ok := e.(*ast.KeyValueExpr); ok {
			e = kv.Value
		}
		if inner, ok := e.(*ast.CompositeLit); ok && inner.Type == nil {
			c.production(inner, RuleConfig, "an element of a literal of *tls.Config")
		}
	}
}

// set checks a value given to a field, by name because the check has no types.
func (c *checker) set(at ast.Node, field string, value ast.Expr) {
	switch field {
	case "MinVersion", "MaxVersion":
		if n, ok := value.(*ast.BasicLit); ok && c.test {
			if v, err := strconv.ParseUint(n.Value, 0, 16); err == nil && v != 0 && v < 0x0304 && !c.allow(at) {
				c.report(at, RuleVersion, field+" "+n.Value)
			}
			return
		}
		if c.dir == configPackage && (c.isTLS(value, "VersionTLS13") || field == "MaxVersion" && isLiteral(value, "0")) {
			return
		}
		c.production(at, RuleSetting, field)
	case "CurvePreferences":
		c.production(at, RuleGroups, field)
	case "SessionTicketKey", "WrapSession", "UnwrapSession":
		c.production(at, RuleResumption, field)
	case "SessionTicketsDisabled":
		if !isLiteral(value, "true") {
			c.production(at, RuleResumption, field+" not set to true")
		}
	}
}

// clientAuth reports a configuration that asks for client certificates without
// disabling session tickets in the same place. A literal must carry both fields
// itself. A field set on a name must be paired: see paired. Nothing set further
// away counts, because without types the check cannot tell that a name still
// means the same configuration.
func (c *checker) clientAuth(f *ast.File) {
	const what = "ClientAuth without SessionTicketsDisabled"
	covered := make(map[ast.Stmt]bool)
	pairs := func(list []ast.Stmt) {
		for i := range list {
			for _, run := range [][]ast.Stmt{list[i : i+1], list[i:min(i+2, len(list))]} {
				if paired(run) {
					for _, stmt := range run {
						covered[stmt] = true
					}
				}
			}
		}
	}
	// written reports at, once, when a target it writes to is a ClientAuth.
	written := func(at ast.Node, targets ...ast.Expr) {
		for _, target := range targets {
			if sel, ok := target.(*ast.SelectorExpr); ok && sel.Sel.Name == "ClientAuth" {
				c.production(at, RuleResumption, what)
				return
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BlockStmt:
			pairs(n.List)
		case *ast.CaseClause:
			pairs(n.Body)
		case *ast.CommClause:
			pairs(n.Body)
		case *ast.CompositeLit:
			var asks ast.Node
			disabled := false
			for _, e := range n.Elts {
				kv, ok := e.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				switch {
				case isLiteral(kv.Key, "ClientAuth") && !c.isTLS(kv.Value, "NoClientCert"):
					asks = kv
				case isLiteral(kv.Key, "SessionTicketsDisabled"):
					disabled = isLiteral(kv.Value, "true")
				}
			}
			if asks != nil && !disabled {
				c.production(asks, RuleResumption, what)
			}
		case *ast.AssignStmt:
			if covered[n] {
				return true
			}
			var targets []ast.Expr
			for i, target := range n.Lhs {
				if len(n.Rhs) != len(n.Lhs) || !c.isTLS(n.Rhs[i], "NoClientCert") {
					targets = append(targets, target)
				}
			}
			written(n, targets...)
		case *ast.IncDecStmt:
			written(n, n.X)
		case *ast.RangeStmt:
			written(n, n.Key, n.Value)
		case *ast.UnaryExpr:
			if n.Op == token.AND {
				written(n, n.X)
			}
		}
		return true
	})
}

// paired reports whether the statements do nothing but set ClientAuth and
// SessionTicketsDisabled = true, once each, on one name. With no other
// statement, target or call among them, nothing can give the name another
// configuration, or return, in between.
func paired(stmts []ast.Stmt) bool {
	var on, fields []string
	for _, stmt := range stmts {
		n, ok := stmt.(*ast.AssignStmt)
		if !ok || n.Tok != token.ASSIGN || len(n.Rhs) != len(n.Lhs) {
			return false
		}
		for i, target := range n.Lhs {
			sel, ok := target.(*ast.SelectorExpr)
			if !ok || !isName(sel.X) || !isName(n.Rhs[i]) {
				return false
			}
			if sel.Sel.Name == "SessionTicketsDisabled" && !isLiteral(n.Rhs[i], "true") {
				return false
			}
			on = append(on, types.ExprString(sel.X))
			fields = append(fields, sel.Sel.Name)
		}
	}
	slices.Sort(fields)
	return slices.Equal(fields, []string{"ClientAuth", "SessionTicketsDisabled"}) && on[0] == on[1]
}

// isName reports whether e is a name or a chain of them, such as a.b.c.
func isName(e ast.Expr) bool {
	for {
		sel, ok := e.(*ast.SelectorExpr)
		if !ok {
			break
		}
		e = sel.X
	}
	_, ok := e.(*ast.Ident)
	return ok
}

// field checks a struct field or a parameter, by its name and its tag's keys.
func (c *checker) field(f *ast.Field) {
	for _, name := range f.Names {
		if versionSetting(name.Name) || versionBound.MatchString(name.Name) {
			c.production(name, RuleSetting, name.Name)
		}
	}
	if f.Tag == nil {
		return
	}
	for _, key := range tagValue.FindAllStringSubmatch(f.Tag.Value, -1) {
		if versionSetting(key[1]) || versionBound.MatchString(key[1]) {
			c.production(f.Tag, RuleSetting, key[1])
		}
	}
}

var (
	// settingWord is a string that could be the name of a flag, a key or an
	// environment variable, as opposed to a message.
	settingWord = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]*$`)
	// goName is crypto/tls' own name for a version, as this package writes it.
	goName = regexp.MustCompile(`^Version(SSL|TLS)\d\d$`)
	// tagValue is the name a struct tag gives a field, for any encoding.
	tagValue = regexp.MustCompile(`:"([^",]+)`)
	// versionBound is a name that chooses a version without saying of what.
	versionBound = regexp.MustCompile(`(?i)^(min|max)(imum)?[_.-]?version$`)
	tlsWord      = regexp.MustCompile(`(?i)tls|ssl`)
	versionWord  = regexp.MustCompile(`(?i)version`)
	// boundWord is "min" or "max" as a word of its own, not part of one such
	// as "terminated" or "minutes".
	boundWord = regexp.MustCompile(`(^|[_.-]|(?i:tls|ssl))(?i:min|max)(imum)?([A-Z_.-]|(?i:tls|ssl)|$)|M(in|ax)(imum)?([A-Z_.-]|$)|MIN|MAX`)
)

// versionSetting reports whether name reads as the choice of a TLS version.
func versionSetting(name string) bool {
	return tlsWord.MatchString(name) && (versionWord.MatchString(name) || boundWord.MatchString(name))
}

func (c *checker) isTLS(e ast.Expr, name string) bool {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && c.packages[pkg.Name] == "crypto/tls"
}

// isLiteral reports whether e is written exactly as text.
func isLiteral(e ast.Expr, text string) bool {
	switch e := e.(type) {
	case *ast.BasicLit:
		return e.Value == text
	case *ast.Ident:
		return e.Name == text
	}
	return false
}

// production reports what only production code may not do.
func (c *checker) production(at ast.Node, rule Rule, what string) {
	if !c.test {
		c.report(at, rule, what)
	}
}

func (c *checker) report(at ast.Node, rule Rule, what string) {
	c.found = append(c.found, Violation{File: c.file, Line: c.line(at), Rule: rule, What: what})
}

func (c *checker) line(at ast.Node) int { return c.fset.Position(at.Pos()).Line }

// allow reports whether an annotation covers at, and marks it as needed.
func (c *checker) allow(at ast.Node) bool {
	line := c.line(at)
	for _, l := range []int{line, line - 1} {
		if a, ok := c.allowed[l]; ok {
			a.used = true
			return true
		}
	}
	return false
}
