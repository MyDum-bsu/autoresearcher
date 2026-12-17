// Package testdb owns the second SQLite connection used only by regression tests.
package testdb

/*
#cgo LDFLAGS: -lsqlite3
#include <sqlite3.h>
#include <stdlib.h>
*/
import "C"

import (
	"testing"
	"unsafe"
)

type Writer struct{ db *C.sqlite3 }

func Open(t *testing.T, path string) *Writer {
	t.Helper()
	c := C.CString(path)
	defer C.free(unsafe.Pointer(c))
	w := &Writer{}
	if C.sqlite3_open(c, &w.db) != C.SQLITE_OK {
		t.Fatal("fixture open failed")
	}
	t.Cleanup(w.Close)
	return w
}

func (w *Writer) Exec(t *testing.T, sql string) {
	t.Helper()
	c := C.CString(sql)
	defer C.free(unsafe.Pointer(c))
	if C.sqlite3_exec(w.db, c, nil, nil, nil) != C.SQLITE_OK {
		t.Fatal(C.GoString(C.sqlite3_errmsg(w.db)))
	}
}

func (w *Writer) Close() {
	if w.db != nil {
		C.sqlite3_close(w.db)
		w.db = nil
	}
}
