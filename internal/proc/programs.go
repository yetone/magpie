package proc

// A Program is a process by its program's file name, as the kernel keeps
// it: its first 16 bytes on a Mac.
type Program struct {
	Kin
	Name string
}

// Programs lists this user's processes whose program's name begins with
// prefix, each with its parent and its command line. It asks the kernel and
// no other program, in about a millisecond, so it can be asked again before
// each of many writes, where ps takes 30 and longer on a busy Mac. An error
// says that one couldn't be read, never that none runs. macOS only.
func Programs(prefix string) ([]Program, error) { return programs(prefix) }
