package helperexe

import "io/fs"

func ownedByMe(fs.FileInfo) bool { return false }
