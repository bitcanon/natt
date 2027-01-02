package model

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const (
	readmePath = "../../docs/wiki/Terminal-Colors-and-Themes.md"
	themesGlob = "../../themes/*.txt"
)

func TestRolesAreUniqueAndDescribed(t *testing.T) {
	seen := map[string]bool{}
	for _, group := range RoleGroups() {
		for _, role := range group.Roles {
			if seen[role.Name] {
				t.Errorf("role %q is listed twice", role.Name)
			}
			seen[role.Name] = true
			if strings.TrimSpace(role.Description) == "" {
				t.Errorf("role %q has no description", role.Name)
			}
		}
	}
	if len(ColorRoles()) != len(seen) {
		t.Errorf("ColorRoles has %d roles, catalog has %d", len(ColorRoles()), len(seen))
	}
}

func TestBundledThemesDefineExactlyTheCatalogRoles(t *testing.T) {
	files, err := filepath.Glob(themesGlob)
	if err != nil || len(files) == 0 {
		t.Fatalf("no bundled themes: %v", err)
	}
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		defined := map[string]bool{}
		for _, line := range strings.Split(string(content), "\n") {
			fields := strings.Fields(line)
			if len(fields) == 3 && fields[0] == "color" {
				if defined[fields[1]] {
					t.Errorf("%s defines %s twice", file, fields[1])
				}
				defined[fields[1]] = true
			}
		}
		for _, role := range ColorRoles() {
			if !defined[role] {
				t.Errorf("%s is missing role %s", file, role)
			}
			delete(defined, role)
		}
		for role := range defined {
			t.Errorf("%s defines unknown role %s", file, role)
		}
	}
}

func rolesReadmeBlock() string {
	var out strings.Builder
	for _, group := range RoleGroups() {
		fmt.Fprintf(&out, "**%s**\n\n", group.Title)
		for _, role := range group.Roles {
			fmt.Fprintf(&out, "- `%s`: %s\n", role.Name, role.Description)
		}
		out.WriteString("\n")
	}
	return strings.TrimRight(out.String(), "\n")
}

func TestReadmeListsEveryRole(t *testing.T) {
	content, err := os.ReadFile(readmePath)
	if err != nil {
		t.Fatal(err)
	}
	const start, end = "<!-- roles:start -->\n", "\n<!-- roles:end -->"
	text := string(content)
	a, b := strings.Index(text, start), strings.Index(text, end)
	if a < 0 || b < a {
		t.Fatal("Themes wiki page is missing the roles markers")
	}
	want := rolesReadmeBlock()
	if os.Getenv("NATT_UPDATE_README") != "" {
		updated := text[:a+len(start)] + want + text[b:]
		if err := os.WriteFile(readmePath, []byte(updated), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if got := text[a+len(start) : b]; got != want {
		t.Fatal("Themes wiki page role list is stale; run NATT_UPDATE_README=1 go test ./internal/model")
	}
}

func parseGoFiles(t *testing.T) map[string]*ast.File {
	t.Helper()
	fset := token.NewFileSet()
	files := map[string]*ast.File{}
	err := filepath.WalkDir("../..", func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(path)] = file
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestEveryRoleConstantIsUsed(t *testing.T) {
	declared := map[string]string{}
	used := map[string]bool{}
	for path, file := range parseGoFiles(t) {
		isRoles := strings.HasSuffix(path, "internal/model/roles.go")
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.ValueSpec:
				if isRoles {
					for _, name := range n.Names {
						if strings.HasPrefix(name.Name, "Role") {
							declared[name.Name] = path
						}
					}
				}
			case *ast.Ident:
				if !isRoles && strings.HasPrefix(n.Name, "Role") {
					used[n.Name] = true
				}
			}
			return true
		})
	}
	// Constants referenced only inside roles.go (the catalog) must also be
	// used by the code that renders the element.
	for name := range declared {
		if !used[name] {
			t.Errorf("%s is never used outside the role catalog", name)
		}
	}
}

func TestEveryRoleConstantIsInCatalog(t *testing.T) {
	file := parseGoFiles(t)["../../internal/model/roles.go"]
	if file == nil {
		t.Fatal("roles.go not found")
	}
	catalog := map[string]bool{}
	for _, role := range ColorRoles() {
		catalog[role] = true
	}
	count := 0
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			value := spec.(*ast.ValueSpec)
			for i, name := range value.Names {
				if !strings.HasPrefix(name.Name, "Role") || i >= len(value.Values) {
					continue
				}
				lit, ok := value.Values[i].(*ast.BasicLit)
				if !ok {
					continue
				}
				count++
				if role := strings.Trim(lit.Value, `"`); !catalog[role] {
					t.Errorf("%s = %s is not in the catalog", name.Name, lit.Value)
				}
			}
		}
	}
	if count != len(catalog) {
		t.Errorf("%d role constants but %d catalog roles", count, len(catalog))
	}
}

func TestOnlyColorRendererEmitsStyles(t *testing.T) {
	raw := regexp.MustCompile(`\\x1b\[|\\033\[|lipgloss\.Color\(`)
	for path := range parseGoFiles(t) {
		if strings.HasSuffix(path, "cmd/colors.go") {
			continue
		}
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if raw.Match(content) {
			t.Errorf("%s emits raw styling; use a theme role through cmd/colors.go", path)
		}
	}
}
