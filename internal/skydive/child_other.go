//go:build !(darwin && cgo && !nogui)

package skydive

// Available says this build has the engine.
const Available = false

// Main is the engine's process, which only the Mac's app has.
func Main() int { return 1 }

// Own is Main for the engine's own app.
func Own() int { return 1 }
