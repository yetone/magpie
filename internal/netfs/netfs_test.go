package netfs

import (
	"errors"
	"io/fs"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

// fake puts a statfs answering by path in place, and a mountinfo, for the
// length of the test.
func fake(t *testing.T, types map[string]uint32, errs map[string]error, info string, infoErr error) {
	t.Helper()
	st, mi := statfs, mountinfo
	t.Cleanup(func() { statfs, mountinfo = st, mi })
	statfs = func(p string) (uint32, error) {
		if err, ok := errs[p]; ok {
			return 0, err
		}
		if v, ok := types[p]; ok {
			return v, nil
		}
		return 0, &fs.PathError{Op: "statfs", Path: p, Err: syscall.ENOENT}
	}
	mountinfo = func() ([]byte, error) { return []byte(info), infoErr }
}

// kitemoon_X on X: /config on a Kubernetes volume backed by NFS, and the
// SQLite files in it corrupted. Each network filesystem by its magic is
// named; the local ones a container or a server has (overlayfs, ext4,
// xfs, btrfs, tmpfs, zfs) are not.
func TestNetworkFilesystemsAreNamed(t *testing.T) {
	for _, c := range []struct {
		name  string
		magic uint32
		want  string
	}{
		{"nfs", 0x6969, "NFS"},
		{"cifs", 0xFF534D42, "SMB"},
		{"smb2", 0xFE534D42, "SMB"},
		{"smbfs", 0x517B, "SMB"},
		{"cephfs", 0x00C36400, "CephFS"},
		{"afs", 0x5346414F, "AFS"},
		{"overlayfs", 0x794C7630, ""},
		{"ext4", 0xEF53, ""},
		{"xfs", 0x58465342, ""},
		{"btrfs", 0x9123683E, ""},
		{"tmpfs", 0x01021994, ""},
		{"zfs", 0x2FC12FC1, ""},
		{"9p", 0x01021997, ""},
		{"virtiofs", 0x6A656A63, ""},
	} {
		fake(t, map[string]uint32{"/config/magpie": c.magic}, nil, "", nil)
		if got := Of("/config/magpie"); got != c.want {
			t.Errorf("%s (%#x): Of = %q, want %q", c.name, c.magic, got, c.want)
		}
	}
}

// A folder not made yet (the first start) is judged by the folder above it
// that is there, the volume itself; any other failure is unknown, and
// unknown warns of nothing.
func TestUnreadableFilesystemIsNoWarning(t *testing.T) {
	fake(t, map[string]uint32{"/config": 0x6969}, nil, "", nil)
	if got := Of("/config/cache/magpie"); got != "NFS" {
		t.Errorf("a folder not made yet on an NFS volume: Of = %q, want NFS", got)
	}
	fake(t, map[string]uint32{"/config": 0x6969}, map[string]error{
		"/config/magpie": &fs.PathError{Op: "statfs", Path: "/config/magpie", Err: syscall.EACCES},
	}, "", nil)
	if got := Of("/config/magpie"); got != "" {
		t.Errorf("a statfs that failed (EACCES): Of = %q, want none", got)
	}
	fake(t, nil, map[string]error{"/x": errors.New("EIO")}, "", nil)
	if got := Of("/x"); got != "" {
		t.Errorf("a statfs that failed (EIO): Of = %q, want none", got)
	}
	fake(t, nil, nil, "", nil)
	if got := Of("/nowhere/at/all"); got != "" {
		t.Errorf("nothing there up to /: Of = %q, want none", got)
	}
}

const mounts = `22 1 0:21 / / rw,relatime - overlay overlay rw,lowerdir=/l
36 22 0:45 / /config rw,nosuid,nodev,relatime shared:9 - fuse.sshfs user@nas:/magpie rw,user_id=0
37 22 0:46 / /data rw,relatime - fuse.grpcfuse grpcfuse rw
38 22 0:47 / /my\040disk rw,relatime - fuse.s3fs s3fs rw
39 36 0:48 / /config/cache rw,relatime - fuse.mergerfs local:a:b rw
1903 1894 0:36 /Volumes/x/magpie /host rw,relatime - virtiofs mac rw
`

// FUSE is a network filesystem only for a subtype that is one (sshfs,
// s3fs…); Docker Desktop's grpcfuse or mergerfs is a local disk, and a
// mountinfo that can't be read is unknown. A folder of the Mac's bound into
// an OrbStack container (`-v ~/x:/host`) answers statfs with FUSE's magic
// and is virtiofs in mountinfo (the line is a real one's).
func TestFUSEByItsSubtype(t *testing.T) {
	fuse := uint32(fuseMagic)
	types := map[string]uint32{"/config/magpie": fuse, "/data/magpie": fuse, "/my disk/magpie": fuse, "/config/cache/magpie": fuse, "/host/magpie": fuse}
	fake(t, types, nil, mounts, nil)
	for dir, want := range map[string]string{
		"/config/magpie":       "sshfs",
		"/data/magpie":         "",
		"/my disk/magpie":      "s3fs",
		"/config/cache/magpie": "", // mergerfs mounted over the sshfs one
		"/host/magpie":         "",
	} {
		if got := Of(dir); got != want {
			t.Errorf("%s: Of = %q, want %q", dir, got, want)
		}
	}
	fake(t, types, nil, "", errors.New("no /proc"))
	if got := Of("/config/magpie"); got != "" {
		t.Errorf("mountinfo unreadable: Of = %q, want none", got)
	}
}

// The folders are read once each, the same folder once, and the line
// names each folder, the filesystem and what to do.
func TestMagpieFoldersAndTheWarning(t *testing.T) {
	fake(t, map[string]uint32{"/config": 0x6969, "/home/u/.cache/magpie": 0xEF53}, nil, "", nil)
	ms := find([]string{"/config/magpie", "/config/magpie", "", "/home/u/.cache/magpie", "/config/cache/magpie"})
	if len(ms) != 2 || ms[0] != (Mount{"/config/magpie", "NFS"}) || ms[1] != (Mount{"/config/cache/magpie", "NFS"}) {
		t.Fatalf("find = %+v", ms)
	}
	w := Warning(ms)
	for _, s := range []string{"/config/magpie and /config/cache/magpie are on NFS", "SQLite", "corrupted", "block storage", "ReadWriteOnce", "usemagpie.ai/docs/docker#block-storage"} {
		if !strings.Contains(w, s) {
			t.Errorf("Warning lacks %q: %s", s, w)
		}
	}
	if w := Warning(ms[:1]); !strings.HasPrefix(w, "magpie's folder /config/magpie is on NFS") {
		t.Errorf("one folder: %s", w)
	}
	if Warning(nil) != "" {
		t.Error("no folder on a network filesystem says something")
	}
}

// Only Linux reads the filesystem: every other system is left as it was.
func TestOnlyLinuxReads(t *testing.T) {
	if (statfs != nil) != (runtime.GOOS == "linux") {
		t.Fatalf("statfs set on %s: %v", runtime.GOOS, statfs != nil)
	}
	if runtime.GOOS != "linux" {
		if got := Of(t.TempDir()); got != "" {
			t.Errorf("Of = %q off Linux", got)
		}
		return
	}
	// the real statfs: /proc is procfs, never a network filesystem
	if got := Of("/proc"); got != "" {
		t.Errorf("/proc is on %q", got)
	}
}
