// Package termfmt is fmt for the command line: the same functions, whose
// output is kept to what termsafe.Frame keeps. Text from outside magpie (a
// relay's model names, a link's provider name, a skill's own lines) reaches
// a command by hundreds of prints, and one that forgets to clean it lets
// its ESC set the clipboard (OSC 52) or the title, or clear the lines
// before a question. So internal/cli imports this as fmt, and a sequence
// magpie writes itself goes out by io.WriteString.
//
// Each one calls fmt's own, so vet still checks the formats.
package termfmt

import (
	"fmt"
	"io"
	"os"

	"github.com/yetone/magpie/internal/termsafe"
)

func put(w io.Writer, s string) (int, error) { return io.WriteString(w, termsafe.Frame(s)) }

func Print(a ...any) (int, error)                 { return put(os.Stdout, fmt.Sprint(a...)) }
func Printf(format string, a ...any) (int, error) { return put(os.Stdout, fmt.Sprintf(format, a...)) }
func Println(a ...any) (int, error)               { return put(os.Stdout, fmt.Sprintln(a...)) }

func Fprint(w io.Writer, a ...any) (int, error) { return put(w, fmt.Sprint(a...)) }
func Fprintf(w io.Writer, format string, a ...any) (int, error) {
	return put(w, fmt.Sprintf(format, a...))
}
func Fprintln(w io.Writer, a ...any) (int, error) { return put(w, fmt.Sprintln(a...)) }

func Sprint(a ...any) string                 { return fmt.Sprint(a...) }
func Sprintf(format string, a ...any) string { return fmt.Sprintf(format, a...) }
func Errorf(format string, a ...any) error   { return fmt.Errorf(format, a...) }

func Scanln(a ...any) (int, error)          { return fmt.Scanln(a...) }
func Sscan(s string, a ...any) (int, error) { return fmt.Sscan(s, a...) }
func Sscanf(s, format string, a ...any) (int, error) {
	return fmt.Sscanf(s, format, a...)
}
