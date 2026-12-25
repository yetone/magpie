// Package site is the part of usemagpie.ai's worker that magpie serves
// itself: a page shared on the local network is commented on with the same
// words and the same code as one shared on the site.
package site

import _ "embed"

// Comments is linkcomments.js, the comments of a shared page
// (docs/subsystems/artifacts.md, "Comments on a link").
//
//go:embed linkcomments.js
var Comments string
