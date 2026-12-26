package sqlitedb

import (
	"database/sql"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"

	"github.com/yetone/magpie/internal/appdir"
)

// WAL is which of the files SQLite keeps beside a WAL database are there:
// the WAL itself and its shared-memory index.
type WAL struct{ WAL, SHM bool }

// WALState is what is beside the database at path now.
func WALState(path string) WAL {
	_, werr := os.Stat(path + "-wal")
	_, serr := os.Stat(path + "-shm")
	return WAL{WAL: werr == nil, SHM: serr == nil}
}

// OpenReadOnly opens another app's database so that nothing in its folder
// is written or added. A read-only SQLite connection still makes the -wal
// and -shm files of a WAL database when they aren't there, so how it is
// opened follows what is there (wal, as WALState gave it):
//
//   - no WAL: the app has no connection open and everything is in the
//     database file; it is opened immutable, which takes no locks and
//     makes no file.
//   - a WAL and its index: the app is running. It is opened read-only and
//     reads what the app wrote last, through the index, as any reader of
//     the app's does.
//   - a WAL with no index (the app stopped mid-write): the database and
//     its WAL are copied to a folder of magpie's and the copy is read.
//
// done closes it and removes the copy.
func OpenReadOnly(path string, wal WAL) (db *sql.DB, done func(), err error) {
	query := "mode=ro&_pragma=busy_timeout(3000)"
	src, tmp := path, ""
	switch {
	case !wal.WAL:
		query = "mode=ro&immutable=1"
	case !wal.SHM:
		if tmp, err = appdir.MkdirTemp("", "magpie-sqlite-"); err != nil {
			return nil, nil, err
		}
		src = filepath.Join(tmp, filepath.Base(path))
		if err = copyFile(path, src); err == nil {
			err = copyFile(path+"-wal", src+"-wal")
		}
		if err != nil {
			os.RemoveAll(tmp)
			return nil, nil, fmt.Errorf("can't copy %s to read it: %w", path, err)
		}
		query = "_pragma=busy_timeout(3000)"
	}
	p := filepath.ToSlash(src)
	if len(p) >= 2 && p[1] == ':' {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: query}
	rm := func() {
		if tmp != "" {
			os.RemoveAll(tmp)
		}
	}
	db, err = sql.Open("sqlite", u.String())
	if err != nil {
		rm()
		return nil, nil, err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		rm()
		return nil, nil, fmt.Errorf("can't open %s: %w", path, err)
	}
	return db, func() { db.Close(); rm() }, nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
