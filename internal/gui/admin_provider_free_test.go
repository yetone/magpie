package gui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// adminProviderFree lets a field of a saved provider change through the
// management API, so each one is a field the provider actions read (a
// name misspelt frees nothing and hides the one meant), and none says
// where a request goes, what goes with it or a saved secret.
func TestAdminProviderFreeFieldsAreSafe(t *testing.T) {
	fields := map[string]bool{}
	for _, f := range reflect.VisibleFields(reflect.TypeFor[provider.Provider]()) {
		if name, _, _ := strings.Cut(f.Tag.Get("json"), ","); name != "" && name != "-" {
			fields[strings.ToLower(name)] = true
		}
	}
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, "providers.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	ast.Inspect(file, func(n ast.Node) bool {
		fn, ok := n.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "providerRoutes" {
			return true
		}
		ast.Inspect(fn, func(n ast.Node) bool {
			vs, ok := n.(*ast.ValueSpec)
			if !ok || len(vs.Names) != 1 || vs.Names[0].Name != "req" {
				return true
			}
			st, ok := vs.Type.(*ast.StructType)
			if !ok {
				return true
			}
			found = true
			for _, f := range st.Fields.List {
				if f.Tag == nil {
					continue
				}
				tag, _ := strconv.Unquote(f.Tag.Value)
				if name, _, _ := strings.Cut(reflect.StructTag(tag).Get("json"), ","); name != "" && name != "-" {
					fields[strings.ToLower(name)] = true
				}
			}
			return false
		})
		return false
	})
	if !found {
		t.Fatal("providerRoutes has no req struct to read the fields of")
	}
	steer := []string{
		"chat", "responses", "decisions", "anthropic", "gemini", "decide", "base", "baseapi",
		"mediaapi", "mediaurl", "modelsurl", "balanceurl", "balancepath", "balancemethod",
		"balancetoken", "keysurl", "iconurl", "headers", "passheaders", "authheader", "extrabody",
		"proxy", "accountproxies", "insecuretls", "http1", "clientcert", "clientkey", "serverca",
		"serverpin", "resolve", "addresses", "socket", "vertex", "keys", "accesskeyid",
		"secretaccesskey", "sessiontoken", "keyaccesskeys", "keybalanceauth", "preset", "type",
		"unredacted", "upstreamproviders", "nativefetch", "magpieuseragent", "passuseragent",
	}
	for _, k := range steer {
		if adminProviderFree[k] {
			t.Errorf("adminProviderFree frees %q, which steers a saved provider's requests or holds its secret", k)
		}
	}
	for k := range adminProviderFree {
		if !fields[k] {
			t.Errorf("adminProviderFree lists %q, which is no field of provider.Provider or the provider actions' request", k)
		}
	}
}
