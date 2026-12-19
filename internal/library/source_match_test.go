package library_test

import (
	"archive/zip"
	"path/filepath"
	"strings"
	"testing"
)

func TestSourceMustMatchEveryArchiveEntryBeforeReconnecting(t *testing.T) {
	for _, tc := range []struct {
		name, first, last string
		reversed          bool
	}{
		{"same", "two", "notes", false},
		{"page", "new", "notes", false},
		{"sidecar", "two", "other", false},
		{"order", "two", "notes", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, p := packSetup(t)
			entries := []oldEntry{{"ComicInfo.xml", currentXML, zip.Deflate}, {"2.jpg", tc.first, zip.Store}, {"10.jpg", "ten", zip.Store}, {"Z.txt", tc.last, zip.Store}}
			if tc.reversed {
				entries[1], entries[2] = entries[2], entries[1]
			}
			writeLegacy(t, filepath.Join(p.Kavita, ordinary), entries...)
			editPack(t, s, "UPDATE manga SET source_path='',packed_path=?,title='',final_title='Book',notes='我的备注'", ordinary)
			for _, start := range []bool{false, true} {
				phase, fn := "scanning", s.StartScan
				if start {
					phase, fn = "deep_scanning", s.StartDeepScan
				}
				done := runScan(t, s, phase, fn)
				d, err := s.Detail("ehv:42")
				if err != nil || done.Status != "completed" || d.Notes != "我的备注" || d.FinalTitle != "Book" || d.Status != "organized" {
					t.Fatal(d, done, err)
				}
				if tc.name == "same" {
					if d.SourcePath != filepath.Join(p.Download, "42-Book") {
						t.Fatal(d)
					}
					break
				}
				if d.SourcePath != "" || !strings.Contains(strings.Join(done.Result.Warnings, "\n"), "42-Book") {
					t.Fatalf("接回了不同来源或未提示差异 %+v %+v", d, done.Result)
				}
			}
		})
	}
}
