package iteminfo

import (
	"testing"

	"golang.org/x/text/unicode/norm"
)

func TestContainsSearchTermUnicodeNormalization(t *testing.T) {
	const (
		nfc = "\u30c9\u30f3\u30b1\u30c4"       // ドンケツ (NFC)
		nfd = "\u30c8\u3099\u30f3\u30b1\u30c4" // ト + combining voiced sound mark + ンケツ (NFD)
	)
	if norm.NFC.String(nfd) != nfc {
		t.Fatalf("test fixture mismatch: NFC(NFD) = %q, want %q", norm.NFC.String(nfd), nfc)
	}
	tests := []struct {
		name  string
		item  string
		term  string
		exact bool
		want  bool
	}{
		{"NFC name, NFC query", nfc, nfc, false, true},
		{"NFD name, NFC query", nfd, nfc, false, true},
		{"NFC name, NFD query", nfc, nfd, false, true},
		{"NFD name, NFD query", nfd, nfd, false, true},
		{"NFD name, partial NFC query", nfd, "\u30f3\u30b1\u30c4", false, true},
		{"NFD name, case:exact NFC query", nfd, nfc, true, true},
		{"NFD name, unvoiced query does not match", nfd, "\u30c8\u30f3\u30b1\u30c4", false, false},
		{"NFC name, different query does not match", nfc, "\u30c9\u30f3\u30b1\u30bf", false, false},
		{"accented NFD name, lowercase query", "E\u0301cole.txt", "\u00e9cole", false, true},
		{"accented NFC name, NFD uppercase query", "\u00c9cole.txt", "E\u0301cole", false, true},
		{"accented NFD name, case:exact lowercase query does not match", "E\u0301cole.txt", "\u00e9cole", true, false},
		{"accented NFD name, case:exact NFC query", "E\u0301cole.txt", "\u00c9cole", true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			item := ItemInfo{Name: tt.item, Type: "directory"}
			opts := SearchOptions{Conditions: map[string]bool{"exact": tt.exact}}
			if got := item.ContainsSearchTerm(tt.term, opts); got != tt.want {
				t.Fatalf("ContainsSearchTerm(%q, %q) = %v, want %v", tt.item, tt.term, got, tt.want)
			}
		})
	}
}

func TestShouldBubbleUpToFolderPreview(t *testing.T) {
	tests := []struct {
		name string
		item ItemInfo
		want bool
	}{
		{
			name: "directory type never bubbles",
			item: ItemInfo{Name: "sub", Type: "directory"},
			want: false,
		},
		{
			name: "text markdown does not bubble",
			item: ItemInfo{Name: "README.md", Type: "text/markdown"},
			want: false,
		},
		{
			name: "plain text does not bubble",
			item: ItemInfo{Name: "LICENSE", Type: "text/plain; charset=utf-8"},
			want: false,
		},
		{
			name: "image does not bubble without HasPreview",
			item: ItemInfo{Name: "a.png", Type: "image/png", HasPreview: false},
			want: false,
		},
		{
			name: "image bubbles when HasPreview",
			item: ItemInfo{Name: "a.png", Type: "image/png", HasPreview: true},
			want: true,
		},
		{
			name: "video bubbles when HasPreview",
			item: ItemInfo{Name: "clip.mp4", Type: "video/mp4", HasPreview: true},
			want: true,
		},
		{
			name: "audio bubbles when HasPreview (e.g. album art)",
			item: ItemInfo{Name: "track.mp3", Type: "audio/mpeg", HasPreview: true},
			want: true,
		},
		{
			name: "OnlyOffice-backed extension does not bubble",
			item: ItemInfo{Name: "report.docx", Type: "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
			want: false,
		},
		{
			name: "unknown blob type does not bubble",
			item: ItemInfo{Name: "data.bin", Type: "application/octet-stream"},
			want: false,
		},
		{
			name: "empty type does not bubble",
			item: ItemInfo{Name: "weird", Type: ""},
			want: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ShouldBubbleUpToFolderPreview(tt.item); got != tt.want {
				t.Fatalf("ShouldBubbleUpToFolderPreview() = %v, want %v", got, tt.want)
			}
		})
	}
}
