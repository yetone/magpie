package proc

// ExePaths is the file each process runs, every user's, where it lies
// now: a program moved since it was started is given where it was moved
// to. An error says they can't be told. Only macOS tells.
func ExePaths() ([]string, error) { return exePaths() }
