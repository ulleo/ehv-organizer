package library

import (
	"database/sql"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
)

// BenchmarkBatchPackLargePages measures the first pack of 160 MiB of
// deterministic page data, including file sync and database commits.
func BenchmarkBatchPackLargePages(b *testing.B) {
	const books, pages, pageSize = 32, 10, 512 << 10
	download := b.TempDir()
	gids := make([]string, books)
	page := make([]byte, pageSize)
	data := rand.NewChaCha8([32]byte{})
	for i := range books {
		gids[i] = fmt.Sprintf("ehv:%d", i+1)
		dir := filepath.Join(download, fmt.Sprintf("%d-Book%d", i+1, i+1))
		if err := os.Mkdir(dir, 0700); err != nil {
			b.Fatal(err)
		}
		for j := range pages {
			data.Read(page)
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%d.jpg", j+1)), page, 0600); err != nil {
				b.Fatal(err)
			}
		}
	}

	b.SetBytes(books * pages * pageSize)
	for b.Loop() {
		b.StopTimer()
		s := benchmarkLibrary(b, download, books)
		if err := Write(s, func(tx *sql.Tx, _ Paths) error {
			_, err := tx.Exec("UPDATE manga SET target_folder='Group'||(rowid%8)")
			return err
		}); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		id, err := s.StartBatchPack(gids)
		if err != nil {
			b.Fatal(err)
		}
		s.tasks.Wait()
		b.StopTimer()
		p, err := s.TaskProgress(id)
		if err != nil || p.Result == nil || p.Result.Success != books || p.Result.Skipped != 0 || p.Result.Failed != 0 {
			b.Fatal(p.Message, p.Result, err)
		}
		// Release this iteration's temporary CBZs before creating the next set.
		if err := os.RemoveAll(s.current.Kavita); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
	}
}
