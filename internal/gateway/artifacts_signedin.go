package gateway

import (
	"context"
	"log"
	"net/http"
	"strings"

	"github.com/yetone/magpie/internal/artifact"
)

// An artifact's runtime (its _api: the store, publish, assets, Claude,
// comments, room…) is served by the gateway to a browser on this
// computer, at its own name (artifactViewerOK). magpie web serves it, as
// the same handlers, to a browser signed in to it too (Norcleeh on Discord): the
// owner who reaches magpie in a container, or on a server, by its LAN
// address or a proxy's name. A browser that holds only the link, with no
// sign-in, still reads the page as a shared copy, every capability null
// (artifactPageAsked, ServeArtifactElsewhere).
//
// magpie web judges the sign-in, and calls ServeArtifactSignedIn only
// for a request at its artifact token's folder (gui's webArtifactPages):
// that token, of this run, is handed only to a browser that passed its
// sign-in, and the page's own requests carry it in their path, since a
// sandboxed frame's carry no cookie. The page's and the shell's tokens
// are asked of each call as on this computer, so a call needs both.
// Nothing here reads a header to decide it: the mark is a context value
// set by that call alone, which no request on the gateway's own port can
// carry.

// ArtifactViewer is where magpie web serves an artifact to a browser
// signed in to it.
type ArtifactViewer struct {
	// Base is the path the artifact's folders are served under, as
	// magpie web routes it: <Base><ref>/<file>
	Base string
	// At is Base as the browser names it, behind a proxy's mount path
	At string
	// Origin is the origin the browser opened magpie web at, which the
	// viewer shell runs at and the page posts its messages to
	Origin string
	// ref is the artifact the request is at, set by ServeArtifactSignedIn
	ref string
}

// artifactAssetDir is where, in an artifact's folder, a browser signed in
// to magpie web is served the artifact's assets: <ref>/_api/blob/<id>.
// Its frame's requests carry the token folder in their path, as they
// carry no cookie in Chrome, so an <img> of an asset is there too.
const artifactAssetDir = artifactAPIDir + "blob/"

// artifactAssetAt is where r's page is told its assets are: BlobPath on
// this computer, its token folder's artifactAssetDir for a browser
// signed in to magpie web.
func artifactAssetAt(r *http.Request) string {
	if v := signedInViewer(r); v != nil && v.ref != "" {
		return v.At + v.ref + "/" + artifactAssetDir
	}
	return artifactBlobPath
}

type artifactViewerKey struct{}

// signedInViewer is the viewer ServeArtifactSignedIn marked r with, nil
// for any other request.
func signedInViewer(r *http.Request) *ArtifactViewer {
	v, _ := r.Context().Value(artifactViewerKey{}).(*ArtifactViewer)
	return v
}

// artifactViewerOK: r may reach an artifact's runtime, its assets and its
// viewer's calls: it is from a browser on this computer, at its own name
// (a page rebound to 127.0.0.1 by its DNS has another Host), or from one
// magpie web let in through its sign-in (ServeArtifactSignedIn). Every
// route of the runtime asks this, and then the page's or the shell's
// token.
func artifactViewerOK(r *http.Request) bool {
	return local(r) && loopbackHost(r.Host) || signedInViewer(r) != nil
}

// artifactViewerWhere is where a refused call's runtime is reached, for
// its message.
func artifactViewerWhere() string {
	return "a browser on this computer, at " + URL() + ", or one signed in to magpie web"
}

// ServeArtifactSignedIn serves artifact ref's file name to a browser
// signed in to magpie web, with what this computer's browser gets: the
// viewer shell in a tab, the page with its runtime and token in its
// frame, and the runtime's calls under <ref>/_api/. Its app (a manifest
// and a service worker to install it) is this computer's alone.
func (s *Server) ServeArtifactSignedIn(w http.ResponseWriter, r *http.Request, v ArtifactViewer, ref, name string) {
	v.ref = ref
	r = r.WithContext(context.WithValue(r.Context(), artifactViewerKey{}, &v))
	if aid, ok := strings.CutPrefix(name, artifactAssetDir); ok {
		serveArtifactAssetSignedIn(w, r, ref, aid)
		return
	}
	if !strings.HasPrefix(name, artifactAPIDir) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "an artifact's files are read only", http.StatusMethodNotAllowed)
			return
		}
		serveArtifact(s, w, r, v.Base, ref, name, false)
		return
	}
	// the call, at the address the gateway's own routes have it, so
	// each is the handler and pattern this computer's browser reaches
	in := r.Clone(r.Context())
	in.URL.Path = ArtifactPagePath + ref + "/" + name
	in.URL.RawPath = ""
	in.RequestURI = ""
	s.signedInOnce.Do(func() {
		mux := http.NewServeMux()
		s.artifactAPIRoutes(mux)
		s.signedIn = mux
	})
	// from the shell at magpie web's own origin, or with no Origin (a
	// same-origin read); from the page's sandbox (Origin: null) the calls
	// and reads corsGuard lets through from it on this computer
	// (artifactAPICall, artifactPageRead), not the shell's; any other page
	// is refused, whatever tokens it holds
	o := in.Header.Get("Origin")
	own := o == "" || o == v.Origin || o == requestOrigin(in)
	if !own && !(o == "null" && (artifactAPICall(in) || artifactPageRead(in))) {
		log.Printf("refused %s %s from the web page %s: an artifact's runtime answers its own page and viewer", in.Method, in.URL.Path, o)
		artifactAPIError(w, http.StatusForbidden, "not_granted", "an artifact's runtime answers its own page and viewer only")
		return
	}
	s.signedIn.ServeHTTP(w, in)
}

// ServeArtifactBlobSignedIn serves the asset at artifact.BlobPath<id> to a
// browser signed in to magpie web (its cookie judged there), as
// artifactBlob serves this computer's: a tab opening one, and a frame
// whose browser sends the sign-in with its images (Safari does; Chrome
// sends a sandboxed frame's requests without it, so its frame shows no
// asset).
func (s *Server) ServeArtifactBlobSignedIn(w http.ResponseWriter, r *http.Request, v ArtifactViewer) {
	id, ok := strings.CutPrefix(r.URL.Path, artifactBlobPath)
	if !ok || id == "" || strings.Contains(id, "/") {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "an asset is read only", http.StatusMethodNotAllowed)
		return
	}
	r = r.WithContext(context.WithValue(r.Context(), artifactViewerKey{}, &v))
	r.SetPathValue("id", id)
	s.artifactBlob(w, r)
}

// serveArtifactAssetSignedIn serves asset aid of the artifact ref names,
// at its token folder (artifactAssetDir): the token opens that artifact
// alone, so another artifact's asset is not found here.
func serveArtifactAssetSignedIn(w http.ResponseWriter, r *http.Request, ref, aid string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "an asset is read only", http.StatusMethodNotAllowed)
		return
	}
	id, _, ok := ArtifactRef(ref)
	if !ok {
		http.NotFound(w, r)
		return
	}
	p, a, err := artifact.AssetFile(id, aid)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	serveAsset(w, r, p, a)
}
