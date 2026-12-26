// Package deafthread injects what hung a Mac's restart to update (#6244):
// a preemption signal Go sent and macOS refused. Only tests import it; it
// is a package of its own because a _test.go file can't use cgo.
package deafthread
