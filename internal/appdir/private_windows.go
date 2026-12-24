package appdir

// KeepPrivate has nothing to do on Windows: a profile's folder is its
// user's alone by its ACL.
func KeepPrivate() {}
