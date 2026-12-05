package docparser

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/infrastructure/docparser/anydoc"
	"github.com/Tencent/WeKnora/internal/types"
)

// TestNewReaderRoutesLocalFormats pins the KB-only routing table: with no
// docreader connected, simple formats and PDF are parsed in process, while
// complex office formats must surface a connection error instead of a nil
// reader.
func TestNewReaderRoutesLocalFormats(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		name     string
		fileType string
		isURL    bool
		kbOnly   bool
		want     any
	}{
		{name: "pdf stays local", fileType: "pdf", want: &SimpleFormatReader{}},
		{name: "md stays local", fileType: "md", want: &SimpleFormatReader{}},
		{name: "docx needs the docreader", fileType: "docx", want: errNotConnected},
		{name: "URL without docreader is local", fileType: "html", isURL: true, want: localURLReader{}},
		{name: "URL in KB-only build is local", fileType: "md", isURL: true, kbOnly: true, want: localURLReader{}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.kbOnly {
				t.Setenv("WEKNORA_KB_ONLY", "true")
			}
			reader, err := NewReader(ctx, "", tc.fileType, tc.isURL, ReaderDeps{})
			switch want := tc.want.(type) {
			case *SimpleFormatReader:
				if err != nil {
					t.Fatalf("NewReader: %v", err)
				}
				if _, ok := reader.(*SimpleFormatReader); !ok {
					t.Fatalf("reader = %T, want *SimpleFormatReader", reader)
				}
			case error:
				if err == nil || err.Error() != want.Error() {
					t.Fatalf("err = %v, want %v", err, want)
				}
			case localURLReader:
				if err != nil {
					t.Fatalf("NewReader: %v", err)
				}
				if reader == nil {
					t.Fatal("NewReader returned a nil URL reader")
				}
			}
		})
	}
}

// localURLReader is a test marker: any non-nil reader that is not the shared
// docreader client satisfies the local URL branch.
type localURLReader struct{}

// TestNewReaderKeepsDocreaderURLLast checks that a connected docreader still
// owns URL ingestion outside KB-only builds, while the KB-only flag forces the
// in-process URL reader even when a docreader exists.
func TestNewReaderKeepsDocreaderURLLast(t *testing.T) {
	ctx := context.Background()
	remote := &stubRemote{}

	reader, err := NewReader(ctx, "", "html", true, ReaderDeps{Remote: remote})
	if err != nil {
		t.Fatalf("NewReader: %v", err)
	}
	if reader != remote {
		t.Fatalf("reader = %T, want the docreader client", reader)
	}

	t.Setenv("WEKNORA_KB_ONLY", "true")
	reader, err = NewReader(ctx, "", "html", true, ReaderDeps{Remote: remote})
	if err != nil {
		t.Fatalf("NewReader in KB-only mode: %v", err)
	}
	if reader == remote {
		t.Fatal("reader is the docreader client, want the local URL reader")
	}
}

// KB-only builds must not hand PDFs to anydoc even when the binding is
// linked; the local converter owns the type in every build.
func TestPreferAnydocNeverTakesPDF(t *testing.T) {
	t.Setenv("WEKNORA_KB_ONLY", "true")
	for _, ft := range []string{"pdf", ".PDF", " Pdf "} {
		if got := preferAnydocWhenAvailable(ft); got != "" {
			t.Errorf("preferAnydocWhenAvailable(%q) = %q, want empty", ft, got)
		}
	}

	if !anydoc.Available() {
		t.Skip("anydoc binding not linked; office preference is inert")
	}
	if got := preferAnydocWhenAvailable("docx"); got != AnydocEngineName {
		t.Errorf("preferAnydocWhenAvailable(docx) = %q, want %q", got, AnydocEngineName)
	}
	for _, ft := range []string{"epub", "rtf", "odt", "ods", "odp"} {
		if got := preferAnydocWhenAvailable(ft); got != AnydocEngineName {
			t.Errorf("preferAnydocWhenAvailable(%q) = %q, want %q", ft, got, AnydocEngineName)
		}
	}
}

func TestSimpleEngineAdvertisesLocalFormats(t *testing.T) {
	fileTypes := make(map[string]bool)
	for _, ft := range (&simpleEngine{}).FileTypes(false) {
		fileTypes[ft] = true
	}
	for _, want := range []string{"pdf", "html", "htm", "mhtml", "mht", "xmind", "tsv", "jsonl", "ndjson", "log", "go", "ts", "sql", "yaml", "dockerfile"} {
		if !fileTypes[want] {
			t.Errorf("simple engine file types do not include %q", want)
		}
	}
	// Office formats stay on anydoc when it is linked; the Go reader must not
	// advertise a competing default.
	for _, unwanted := range []string{"epub", "rtf", "odt", "ods", "odp"} {
		if fileTypes[unwanted] {
			t.Errorf("simple engine must not advertise office format %q", unwanted)
		}
	}
}

// When anydoc is linked it keeps the office formats it models, and the reader
// actually returned for the resolved engine is AnydocReader. PDF never takes
// that route.
func TestNewReaderRoutesOfficeFormatsToAnydoc(t *testing.T) {
	if !anydoc.Available() {
		t.Skip("anydoc binding not linked; office formats fall back to simple")
	}
	for _, ft := range []string{"epub", "rtf", "odt", "ods", "odp"} {
		engine := types.DefaultParserEngine(ft)
		if engine != AnydocEngineName {
			t.Fatalf("DefaultParserEngine(%q) = %q, want %q", ft, engine, AnydocEngineName)
		}
		reader, err := NewReader(context.Background(), engine, ft, false, ReaderDeps{})
		if err != nil {
			t.Fatalf("NewReader(%q): %v", ft, err)
		}
		if _, ok := reader.(*AnydocReader); !ok {
			t.Fatalf("reader = %T, want *AnydocReader", reader)
		}
	}
}
