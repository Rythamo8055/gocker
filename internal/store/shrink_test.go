package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileGetsSmaller(t *testing.T) {
	was := shrinkFrom
	shrinkFrom = 1 << 20
	t.Cleanup(func() { shrinkFrom = was })
	path := filepath.Join(t.TempDir(), "gocker.db")
	size := func() int64 {
		i, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return i.Size()
	}
	s, err := Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`CREATE TABLE heap (x)`, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<3000) INSERT INTO heap SELECT randomblob(1000) FROM n`, `DELETE FROM heap WHERE rowid>5`} {
		if _, err := s.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	before := size()
	if s, err = Open(path, nil); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := s.DB.QueryRow(`SELECT count(*) FROM heap`).Scan(&left); err != nil || left != 5 {
		t.Errorf("%d rows are left, %v", left, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if after := size(); before < 3<<20 || after > before/2 {
		t.Errorf("%d bytes before, %d after", before, after)
	}
}
