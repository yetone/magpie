#!/bin/sh
# leandeps.sh <dir>: copies Wails and go-toast into <dir> with one change
# each, writes <dir>/go.mod that builds magpie with those copies, and
# prints the -modfile flag for it. The desktop app's release builds use it.
#
# The linker drops an exported method nothing calls, unless a reachable
# function calls reflect's Method, or MethodByName with a name it can't
# know: then it keeps every exported method of every reachable type
# (TestNothingKeepsEveryMethod). Two such calls are in the desktop app:
#
#   - Wails binds each service's methods through reflect (getMethods in
#     pkg/application/bindings.go), and App.Run reaches it. magpie binds
#     no services (TestGUIBindsNoServices), so the copy's getMethods
#     says so and the upstream one is getMethodsReflect, linked by
#     nothing.
#   - go-toast writes the PowerShell script Windows' notifications fall
#     back to with text/template's Execute, which reaches MethodByName
#     for {{.AppID}}. The copy's tmpl.ExecuteScript writes the same
#     bytes with a strings.Replacer, and wintoast calls it instead.
#
# Together they take ~9MB from the Windows and macOS apps. The Linux app
# keeps every method anyway: godbus exports Wails' tray menu through
# reflect.
set -eu
# The modules go.mod names, not a go.work of the caller's.
export GOWORK=off
dir=$1
root=$(pwd)
mkdir -p "$dir"
dir=$(cd "$dir" && pwd)

copy() { # copy <module> <name>: a writable copy of the module go.mod uses
	src=$(go list -m -f '{{.Dir}}' "$1")
	if [ -z "$src" ] || [ ! -d "$src" ]; then
		# go-toast is Windows' only, so a mac or Linux build never
		# fetched it (#9823).
		go mod download "$1" >&2 || true
		src=$(go list -m -f '{{.Dir}}' "$1")
	fi
	if [ -z "$src" ] || [ ! -d "$src" ]; then
		echo "leandeps.sh: $1 is not downloaded (go mod download)" >&2
		exit 1
	fi
	rm -rf "${dir:?}/$2"
	cp -R "$src" "$dir/$2"
	chmod -R u+w "$dir/$2"
}

# patch <file> <awk program>: rewrites file, failing when the program
# didn't find what it changes (it exits 3).
patch() {
	awk "$2" "$1" > "$1.new" || {
		echo "leandeps.sh: $1 is not as this script expects; check the upstream change" >&2
		exit 1
	}
	mv "$1.new" "$1"
}

copy github.com/wailsapp/wails/v3 wails
patch "$dir/wails/pkg/application/bindings.go" '
/^func getMethods\(value any\) \(\[\]\*BoundMethod, error\) \{$/ {
	print "// magpie (build/leandeps.sh): magpie binds no services, and reflect"
	print "// here keeps every exported method of every type in the binary."
	print "func getMethods(value any) ([]*BoundMethod, error) {"
	print "\treturn nil, fmt.Errorf(\"this build of magpie binds no services: %T\", value)"
	print "}"
	print ""
	print "func getMethodsReflect(value any) ([]*BoundMethod, error) {"
	done = 1; next
}
{ print }
END { if (!done) exit 3 }'

copy git.sr.ht/~jackmordaunt/go-toast/v2 go-toast
patch "$dir/go-toast/wintoast/bind_windows.go" '
$0 == "\treturn tmpl.ScriptTemplate.Execute(w, scriptData{AppID: appData.AppID, XML: xml})" {
	print "\treturn tmpl.ExecuteScript(w, appData.AppID, xml) // magpie (build/leandeps.sh)"
	done = 1; next
}
{ print }
END { if (!done) exit 3 }'
patch "$dir/go-toast/tmpl/tmpl.go" '
$0 == "\t\"text/template\"" { print "\t\"io\""; print "\t\"strings\""; print; imp = 1; next }
$0 == "var ScriptTemplate = template.Must(template.New(\"script\").Parse(powershell))" { found = 1 }
{ print }
END {
	if (!imp || !found) exit 3
	print ""
	print "// ExecuteScript writes what ScriptTemplate.Execute writes for {AppID, XML}"
	print "// without text/template'"'"'s Execute: it reaches reflect'"'"'s MethodByName, which"
	print "// keeps every exported method of every type in magpie (build/leandeps.sh)."
	print "// The template'"'"'s two actions are its only ones, and a value goes in as"
	print "// written, as template does."
	print "func ExecuteScript(w io.Writer, appID, xml string) error {"
	print "\tif appID == \"\" {"
	print "\t\tappID = \"Windows App\""
	print "\t}"
	print "\tr := strings.NewReplacer(\"{{if .AppID}}{{.AppID}}{{else}}Windows App{{end}}\", appID, \"{{.XML}}\", xml)"
	print "\t_, err := io.WriteString(w, r.Replace(powershell))"
	print "\treturn err"
	print "}"
}'

# go.mod with the two replaces, beside a copy of go.sum: -modfile keeps
# the build in module mode, so it resolves every module as any other
# build does. A replace is relative to magpie's root when the copies
# are under it, which keeps the builder's folders out of the binary.
at=$dir
case $dir in "$root"/*) at=./${dir#"$root"/} ;; esac
cp "$root/go.mod" "$dir/go.mod"
cp "$root/go.sum" "$dir/go.sum"
{
	echo
	echo "replace github.com/wailsapp/wails/v3 => $at/wails"
	echo
	echo "replace git.sr.ht/~jackmordaunt/go-toast/v2 => $at/go-toast"
} >> "$dir/go.mod"
echo "-modfile=$dir/go.mod"
