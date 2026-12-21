// Package netfs tells whether magpie's folders are on a network filesystem
// (NFS, SMB…). SQLite's locks don't hold there, so the databases magpie
// keeps in them can be corrupted: kitemoon_X on X ran the container in
// Kubernetes with /config on an NFS-backed volume and its SQLite files went
// bad. magpie says so when it starts (`magpie serve`, `magpie web`) and in
// the window; it never refuses to start.
//
// Only Linux reads it (netfs_linux.go). Elsewhere statfs is nil and no
// folder is ever on one.
package netfs

import (
	"bufio"
	"bytes"
	"errors"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/appdir"
)

// Mount is one of magpie's folders on a network filesystem.
type Mount struct {
	Dir string `json:"dir"` // magpie's folder
	FS  string `json:"fs"`  // the filesystem as its users name it: NFS, SMB, sshfs…
}

// statfs is the filesystem type of path (statfs(2)'s f_type), set on Linux;
// nil elsewhere. mountinfo is /proc/self/mountinfo, read for a FUSE
// filesystem's own name.
var (
	statfs    func(path string) (uint32, error)
	mountinfo func() ([]byte, error)
)

// folders are the folders magpie keeps its SQLite files in: Artifacts'
// data (artifacts/<id>/data.db) under Config, the Sessions search index
// (said-v3.db) under Cache. Config holds everything else of magpie's too.
var folders = func() []string { return []string{appdir.Config(), appdir.Cache()} }

var magpie = sync.OnceValue(func() []Mount { return find(folders()) })

// Magpie is magpie's folders on a network filesystem, read once a run
// (the folders don't move while it runs): none on a local disk, on a
// filesystem that can't be told, and on every system but Linux.
func Magpie() []Mount { return magpie() }

func find(dirs []string) []Mount {
	var out []Mount
	seen := map[string]bool{}
	for _, d := range dirs {
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		if name := Of(d); name != "" {
			out = append(out, Mount{Dir: d, FS: name})
		}
	}
	return out
}

// Of is the network filesystem dir is on, "" for a local one. A folder not
// made yet is judged by the nearest one above it that is there; a statfs
// that fails otherwise is unknown, and unknown is "" (no warning).
func Of(dir string) string {
	if statfs == nil || dir == "" {
		return ""
	}
	p := filepath.Clean(dir)
	for {
		t, err := statfs(p)
		if err == nil {
			return named(t, p)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return ""
		}
		up := filepath.Dir(p)
		if up == p {
			return ""
		}
		p = up
	}
}

// network are the f_type magics of network filesystems (linux/magic.h and
// each filesystem's own header). A cluster filesystem on shared block
// storage (GFS2, OCFS2) has a lock manager of its own and isn't here, nor
// is 9p (a VM's or WSL's shared folder) or virtiofs (Docker Desktop's).
var network = map[uint32]string{
	0x6969:     "NFS",
	0x517b:     "SMB", // smbfs, before CIFS
	0xff534d42: "SMB", // CIFS
	0xfe534d42: "SMB", // SMB2 and later (cifs.ko)
	0x00c36400: "CephFS",
	0x5346414f: "AFS",
	0x6b414653: "AFS", // kAFS
	0x0bd00bd0: "Lustre",
	0x73757245: "Coda",
	0x564c:     "NCP",
}

// fuseMagic is FUSE's f_type, which a local filesystem (ntfs-3g, mergerfs,
// Docker Desktop's grpcfuse) has as well as a network one: mountinfo's
// subtype tells them apart.
const fuseMagic = 0x65735546

// networkFUSE are FUSE subtypes (mountinfo's "fuse.<subtype>") that keep
// their files on another machine or in object storage. Any other FUSE
// filesystem isn't warned about.
var networkFUSE = map[string]bool{
	"sshfs": true, "s3fs": true, "gcsfuse": true, "rclone": true,
	"juicefs": true, "glusterfs": true, "goofys": true, "mountpoint-s3": true,
	"ceph-fuse": true, "blobfuse": true, "blobfuse2": true, "davfs": true,
	"curlftpfs": true, "seaweedfs": true, "geesefs": true,
}

func named(t uint32, path string) string {
	if n, ok := network[t]; ok {
		return n
	}
	if t == fuseMagic {
		return fuseNamed(path)
	}
	return ""
}

// fuseNamed is the network FUSE filesystem path is on, by the subtype of
// the mount that holds it; "" for another FUSE filesystem or a mountinfo
// that can't be read.
func fuseNamed(path string) string {
	if mountinfo == nil {
		return ""
	}
	b, err := mountinfo()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	best, kind := -1, ""
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		point, fstype, ok := mountLine(sc.Text())
		if !ok || !under(path, point) || len(point) < best {
			continue
		}
		// a later mount on the same point covers an earlier one
		best, kind = len(point), fstype
	}
	sub, ok := strings.CutPrefix(kind, "fuse.")
	if ok && networkFUSE[sub] {
		return sub
	}
	return ""
}

// mountLine is a mountinfo line's mount point and filesystem type:
// "36 35 98:0 /mnt1 /mnt2 rw,noatime master:1 - fuse.sshfs host:/x rw".
func mountLine(l string) (point, fstype string, ok bool) {
	pre, post, found := strings.Cut(l, " - ")
	if !found {
		return "", "", false
	}
	f := strings.Fields(pre)
	p := strings.Fields(post)
	if len(f) < 5 || len(p) < 1 {
		return "", "", false
	}
	return unescape(f[4]), p[0], true
}

// unescape undoes mountinfo's octal escapes (\040 for a space).
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func under(path, point string) bool {
	if point == "/" {
		return strings.HasPrefix(path, "/")
	}
	return path == point || strings.HasPrefix(path, point+"/")
}

// Warning is what magpie says of ms, in one line for the log, or "" for
// none: which folder, on what, what can go wrong and what to do.
func Warning(ms []Mount) string {
	if len(ms) == 0 {
		return ""
	}
	dirs := make([]string, len(ms))
	for i, m := range ms {
		dirs[i] = m.Dir
	}
	which := "magpie's folder " + dirs[0] + " is"
	if len(dirs) > 1 {
		which = "magpie's folders " + strings.Join(dirs, " and ") + " are"
	}
	return which + " on " + ms[0].FS + ", a network filesystem, whose locks SQLite can't rely on: the databases magpie keeps there (Artifacts' data, the Sessions search index) can be corrupted. Keep magpie's folder on a local disk or block storage (a cloud disk, a ReadWriteOnce volume), not NFS or SMB · https://usemagpie.ai/docs/docker#block-storage"
}
