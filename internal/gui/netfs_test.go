package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/netfs"
)

// kitemoon_X on X: /config on an NFS-backed Kubernetes volume, its SQLite
// files corrupted and nothing said. /api/state names magpie's folders on a
// network filesystem for the page to tell (netfs-warning.test.cjs), and
// none on a local disk.
func TestStateNamesFoldersOnNetworkFilesystems(t *testing.T) {
	sandboxHome(t)
	old := netfsMounts
	t.Cleanup(func() { netfsMounts = old })
	h := webPageHandler(t, webHost{}, nil)
	read := func() stateJSON {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/state", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("/api/state: %d %s", rec.Code, rec.Body)
		}
		var st stateJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		return st
	}

	netfsMounts = func() []netfs.Mount { return []netfs.Mount{{Dir: "/config/magpie", FS: "NFS"}} }
	if st := read(); len(st.NetFS) != 1 || st.NetFS[0] != (netfs.Mount{Dir: "/config/magpie", FS: "NFS"}) {
		t.Fatalf("netfs = %+v, want /config/magpie on NFS", st.NetFS)
	}
	netfsMounts = func() []netfs.Mount { return nil }
	if st := read(); len(st.NetFS) != 0 {
		t.Fatalf("netfs on a local disk = %+v", st.NetFS)
	}
}
