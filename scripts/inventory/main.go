// Inventory checks the pinned SDK source without invoking Telegram.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

const sdk = "github.com/go-telegram/bot"

type Symbol struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Signature string `json:"signature"`
}
type Matrix struct {
	SDKVersion string   `json:"sdk_version"`
	Rows       []Symbol `json:"rows"`
}

func command(args ...string) []byte {
	c := exec.Command("go", args...) //nolint:gosec // Fixed Go toolchain queries; arguments are defined by this command.
	c.Env = append(os.Environ(), "GOWORK=off")
	b, e := c.Output()
	if e != nil {
		panic(fmt.Errorf("go %v: %w", args, e))
	}
	return b
}
func render(fs *token.FileSet, n ast.Node) string {
	var b bytes.Buffer
	if e := format.Node(&b, fs, n); e != nil {
		panic(e)
	}
	return b.String()
}
func receiver(e ast.Expr) string {
	if s, ok := e.(*ast.StarExpr); ok {
		e = s.X
	}
	if i, ok := e.(*ast.Ident); ok {
		return i.Name
	}
	return ""
}
func collect(dir, pkg string) []Symbol {
	fs := token.NewFileSet()
	entries, e := os.ReadDir(dir)
	if e != nil {
		panic(e)
	}
	out := []Symbol{}
	add := func(id, kind, sig string) { out = append(out, Symbol{pkg + "." + id, kind, sig}) }
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, e := parser.ParseFile(fs, filepath.Join(dir, name), nil, parser.SkipObjectResolution|parser.ParseComments)
		if e != nil {
			panic(e)
		}
		for _, c := range f.Comments {
			for _, line := range c.List {
				if strings.HasPrefix(line.Text, "//go:build") || strings.HasPrefix(line.Text, "// +build") {
					panic("review build constraints in " + name)
				}
			}
		}
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if !d.Name.IsExported() {
					continue
				}
				id := d.Name.Name
				kind := "func"
				if d.Recv != nil {
					r := receiver(d.Recv.List[0].Type)
					if !ast.IsExported(r) {
						continue
					}
					id = r + "." + id
					kind = "method"
				}
				sig := render(fs, d.Type)
				if d.Recv != nil {
					sig = render(fs, d.Recv.List[0].Type) + " " + sig
				}
				add(id, kind, sig)
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch s := spec.(type) {
					case *ast.TypeSpec:
						if !s.Name.IsExported() {
							continue
						}
						kind := "type"
						switch s.Type.(type) {
						case *ast.StructType:
							kind = "struct"
						case *ast.InterfaceType:
							kind = "interface"
						}
						// Keep source shape without copying model definitions into runtime code.
						add(s.Name.Name, kind, fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(render(fs, s.Type)))))
						if pkg == "models" && s.Name.Name == "Update" {
							st, ok := s.Type.(*ast.StructType)
							if !ok {
								panic("SDK Update is not a struct; review inventory scope")
							}
							for _, field := range st.Fields.List {
								for _, n := range field.Names {
									if n.IsExported() {
										add("Update."+n.Name, "update", render(fs, field.Type))
									}
								}
							}
						}
					case *ast.ValueSpec:
						for _, n := range s.Names {
							if n.IsExported() {
								sig := d.Tok.String()
								if s.Type != nil {
									sig += " " + render(fs, s.Type)
								}
								add(n.Name, d.Tok.String(), sig)
							}
						}
					}
				}
			}
		}
	}
	return out
}
func snapshot() (string, []Symbol) {
	var m struct {
		Version, Dir string
		Replace      *struct{}
	}
	if e := json.Unmarshal(command("list", "-m", "-json", sdk), &m); e != nil {
		panic(e)
	}
	if m.Version == "" || m.Dir == "" || m.Replace != nil {
		panic("SDK module not resolved or replaced")
	}
	for _, pkg := range strings.Fields(string(command("list", sdk+"/..."))) {
		if pkg != sdk && pkg != sdk+"/models" && !strings.HasPrefix(pkg, sdk+"/examples/") {
			panic("review new SDK package " + pkg)
		}
	}
	symbols := append(collect(m.Dir, "bot"), collect(filepath.Join(m.Dir, "models"), "models")...)
	sort.Slice(symbols, func(i, j int) bool { return symbols[i].ID < symbols[j].ID })
	return m.Version, symbols
}
func validate(m Matrix, version string, symbols []Symbol) error {
	if m.SDKVersion != version {
		return fmt.Errorf("SDK pin drift")
	}
	expected := map[string]Symbol{}
	for _, s := range symbols {
		if _, ok := expected[s.ID]; ok {
			return fmt.Errorf("duplicate source symbol %s", s.ID)
		}
		expected[s.ID] = s
	}
	seen := map[string]bool{}
	for _, r := range m.Rows {
		s, ok := expected[r.ID]
		if !ok || seen[r.ID] || s != r {
			return fmt.Errorf("unexpected/duplicate/changed symbol %s", r.ID)
		}
		seen[r.ID] = true
	}
	if len(seen) != len(expected) {
		return fmt.Errorf("missing %d source symbols", len(expected)-len(seen))
	}
	return nil
}

func main() {
	version, symbols := snapshot()
	if len(os.Args) == 2 && os.Args[1] == "snapshot" {
		e := json.NewEncoder(os.Stdout)
		e.SetIndent("", "  ")
		if err := e.Encode(struct {
			SDKVersion string   `json:"sdk_version"`
			Symbols    []Symbol `json:"symbols"`
		}{version, symbols}); err != nil {
			panic(err)
		}
		return
	}
	b, e := os.ReadFile("docs/sdk-inventory.json")
	if e != nil {
		panic(e)
	}
	var m Matrix
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.DisallowUnknownFields()
	if e = decoder.Decode(&m); e != nil {
		panic(e)
	}
	if e = validate(m, version, symbols); e != nil {
		panic(e)
	}
	fmt.Printf("SDK inventory: %d symbols, %s; source completeness PASS\n", len(symbols), version)
}
