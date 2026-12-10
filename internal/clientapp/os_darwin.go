package clientapp

// appOfExe on a Mac: the app bundle exe is in.
func appOfExe(exe string) (App, bool) { return bundleApp(bundleOf(exe)) }
